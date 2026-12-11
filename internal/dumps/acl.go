package dumps

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/restic"
)

// aclFile records what upstream restic does not keep of DSM's ACLs, for every path
// the backup stores (README, «DSM's ACLs»). Upstream restic stores a path's own
// ACL entries, the system.syno_acl_self xattr. It does not store:
//   - the archive bits (inheritance on or off, has_ACL), which synoacltool reads;
//   - which paths are in Linux mode (no ACL, only the POSIX mode bits).
//
// A restore needs both, as restic's chmod puts every path it restores in Linux mode.
// The package's restic, restic-synology, records and restores them itself (the
// synology.archive_bits generic attribute); this file is kept for one release, and
// is the only record in the snapshots taken with upstream restic.
//
// One record per line; paths and messages are quoted as Go quotes strings
// (strconv.Unquote reads them back, whatever bytes a name holds):
//
//	share "<path>" acl|linux    the shared folder (or @appconf, @appdata, @apphome) of a source, and its mode
//	linux "<path>"              a path in Linux mode whose parent is in ACL mode
//	acl "<path>"                a path in ACL mode whose parent is in Linux mode
//	archive "<path>" <bits>     the archive bits of a path with ACL entries of its own, or with no
//	                            effective entry at all (inheritance off)
//	error "<path>" "<message>"  a path whose state could not be read
//
// A path's mode is the one of its nearest linux or acl record, itself included,
// going up to its shared folder; without one, its shared folder's. Mode changes
// are recorded, not every path's mode: a tree copied in over SSH is in Linux mode
// down to its last file.
const aclFile = "syno-acl.txt"

const aclHeader = "# syno-restic ACL dump, format 1\n"

// ACL is what Probe reads of one path.
type ACL struct {
	Linux bool // Linux mode: no ACL
	Own   bool // ACL entries of its own (system.syno_acl_self)
	Empty bool // ACL mode with no effective entry: inheritance off and no entries of its own
}

// probeXattr reads a path's ACL state from its xattrs: getxattr of
// system.syno_acl_inherit fails with EOPNOTSUPP on a path in Linux mode, and
// returns 0 bytes on one whose ACL is empty (measured on DSM 7.2).
func probeXattr(path string) (ACL, error) {
	n, err := syscall.Getxattr(path, "system.syno_acl_inherit", nil)
	if errors.Is(err, syscall.EOPNOTSUPP) {
		return ACL{Linux: true}, nil
	}
	if err != nil {
		return ACL{}, err
	}
	_, err = syscall.Getxattr(path, "system.syno_acl_self", nil)
	if err == nil {
		return ACL{Own: true}, nil
	}
	if errors.Is(err, syscall.ENODATA) {
		return ACL{Empty: n == 0}, nil
	}
	return ACL{}, err
}

// aclWalk writes the ACL dump of a plan's sources.
type aclWalk struct {
	ctx    context.Context
	fsRoot string
	probe  func(string) (ACL, error)
	tool   string
	ex     *restic.Excluder
	w      *bufio.Writer
	// sources are the plan's sources; above are the folders from each source's
	// shared folder down to its parent. restic stores both whatever the excludes
	// say: a source because it is a target, the folders above as the tree's nodes.
	sources, above map[string]bool
	modes          map[string]bool // the mode (Linux or not) of each of sources and above, once read
	linux          map[string]bool // shared folder → in Linux mode
	warnings       []string
}

// stageACL writes the ACL dump of plan's sources (paths under fsRoot) into dir.
// A path it cannot read becomes an error record and a warning; only a failure to
// write the dump, or ctx being cancelled, fails it.
func stageACL(ctx context.Context, dir, fsRoot string, plan *config.Plan, t Tools) ([]string, error) {
	tmp := filepath.Join(dir, ".tmp.acl")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("dumps: %w", err)
	}
	w := &aclWalk{
		ctx: ctx, fsRoot: fsRoot, probe: t.Probe, tool: t.Synoacltool, ex: restic.NewExcluder(plan),
		w: bufio.NewWriter(f), sources: map[string]bool{}, above: map[string]bool{},
		modes: map[string]bool{}, linux: map[string]bool{},
	}
	if w.probe == nil {
		w.probe = probeXattr
	}
	w.w.WriteString(aclHeader)
	err = w.walk(plan.Sources)
	if err == nil {
		err = w.w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return w.warnings, fmt.Errorf("dumps: ACLs: %w", err)
	}
	return w.warnings, rename(tmp, filepath.Join(dir, aclFile))
}

func (w *aclWalk) disk(path string) string { return filepath.Join(w.fsRoot, path) }

// shareOf returns the shared folder (or @appconf, @appdata, @apphome) of a path
// /volumeN/<folder>[/...], as config validated the sources.
func shareOf(path string) string {
	parts := strings.SplitN(strings.TrimPrefix(path, "/"), "/", 3)
	return "/" + parts[0] + "/" + parts[1]
}

// walk records the shared folders of sources, the folders above each source,
// and each source's tree as the backup stores it.
func (w *aclWalk) walk(sources []string) error {
	var srcs []string
	for _, s := range sources {
		if w.sources[s] {
			continue // restic skips a repeated target
		}
		w.sources[s] = true
		srcs = append(srcs, s)
		for p := s; p != shareOf(s); {
			p = filepath.Dir(p)
			w.above[p] = true
		}
	}
	for _, s := range srcs {
		share := shareOf(s)
		if _, ok := w.linux[share]; ok {
			continue
		}
		a, err := w.probe(w.disk(share))
		if err != nil {
			return fmt.Errorf("%s: %w", share, err)
		}
		w.linux[share] = a.Linux
		mode := "acl"
		if a.Linux {
			mode = "linux"
		}
		fmt.Fprintf(w.w, "share %s %s\n", strconv.Quote(share), mode)
	}
	for _, s := range srcs {
		share := shareOf(s)
		parent := w.linux[share] // the shared folder's own record is the share line
		for p := share; p != s; p += "/" + strings.SplitN(strings.TrimPrefix(s, p+"/"), "/", 2)[0] {
			parent = w.visitOnce(p, parent)
		}
		fi, err := os.Lstat(w.disk(s))
		if err != nil {
			w.fail(s, err)
			continue
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		mode := w.visitOnce(s, parent)
		if fi.IsDir() {
			if err := w.dir(s, mode); err != nil {
				return err
			}
		}
	}
	return nil
}

// dir records the entries of the directory path, in mode, and the trees under
// them, leaving out what the backup leaves out: another source (it has its own
// walk), excluded paths, the content of a cache directory, and symlinks, which
// have no ACL of their own (getxattr on one fails as on a path in Linux mode,
// and synoacltool follows it: measured).
func (w *aclWalk) dir(path string, mode bool) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	dpath := w.disk(path)
	entries, err := os.ReadDir(dpath) // what it read before an error, sorted
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		w.fail(path, err)
	}
	tagged := slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == "CACHEDIR.TAG" }) &&
		restic.CacheTagged(dpath)
	for _, e := range entries {
		child := path + "/" + e.Name()
		switch {
		case w.sources[child]:
			continue
		case w.above[child]:
			// a node of the tree: stored, and its entries are judged one by one
		case tagged && e.Name() != "CACHEDIR.TAG", w.ex.Excluded(child):
			continue
		}
		if e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		var m bool
		if w.above[child] {
			m = w.visitOnce(child, mode)
		} else {
			m = w.visit(child, mode)
		}
		if e.IsDir() {
			if err := w.dir(child, m); err != nil {
				return err
			}
		}
	}
	return nil
}

// visitOnce visits one of sources or above the first time, and returns its mode.
func (w *aclWalk) visitOnce(path string, parent bool) bool {
	if m, ok := w.modes[path]; ok {
		return m
	}
	m := w.visit(path, parent)
	w.modes[path] = m
	return m
}

// visit records path when its mode differs from its parent's, and its archive
// bits when they are not what a restore would assume. It returns path's mode,
// or the parent's when path cannot be read, as a restore would take it.
func (w *aclWalk) visit(path string, parent bool) bool {
	a, err := w.probe(w.disk(path))
	if errors.Is(err, fs.ErrNotExist) {
		return parent // gone since the directory was read: not in the backup either
	}
	if err != nil {
		w.fail(path, err)
		return parent
	}
	switch {
	case a.Linux && !parent:
		fmt.Fprintf(w.w, "linux %s\n", strconv.Quote(path))
	case !a.Linux && parent:
		fmt.Fprintf(w.w, "acl %s\n", strconv.Quote(path))
	}
	if !a.Linux && (a.Own || a.Empty) {
		bits, err := w.archive(w.disk(path))
		if err != nil {
			w.fail(path, err)
		} else {
			fmt.Fprintf(w.w, "archive %s %s\n", strconv.Quote(path), bits)
		}
	}
	return a.Linux
}

// archive returns path's archive bits as synoacltool -get-archive prints them,
// such as «has_ACL,is_support_ACL».
func (w *aclWalk) archive(path string) (string, error) {
	out, err := exec.CommandContext(w.ctx, w.tool, "-get-archive", path).Output()
	if err != nil {
		return "", fmt.Errorf("synoacltool: %w", err)
	}
	// synoacltool exits 0 also when it fails (measured): only its «Archive: <bits>» line is an answer.
	s := strings.TrimSpace(string(out))
	bits, ok := strings.CutPrefix(s, "Archive: ")
	if !ok || bits == "" || strings.ContainsAny(bits, " \t\n") {
		return "", fmt.Errorf("synoacltool: %q", s)
	}
	return bits, nil
}

func (w *aclWalk) fail(path string, err error) {
	fmt.Fprintf(w.w, "error %s %s\n", strconv.Quote(path), strconv.Quote(err.Error()))
	w.warnings = append(w.warnings, fmt.Sprintf("%s: %v", path, err))
}
