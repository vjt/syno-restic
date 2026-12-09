package dumps

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

// aclFixture is a tree under a fake filesystem root, and the ACL state the fake
// probe reports for each path (by its path on the NAS). A path not in states is
// in ACL mode, inheriting, in a shared folder, and in Linux mode under @appdata.
type aclFixture struct {
	root   string
	states map[string]ACL
	errs   map[string]error
	probed []string
}

func newACLFixture(t *testing.T, files, dirs []string, links map[string]string) *aclFixture {
	t.Helper()
	f := &aclFixture{root: t.TempDir(), states: map[string]ACL{}, errs: map[string]error{}}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(f.root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(f.root, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "x"
		if filepath.Base(p) == "CACHEDIR.TAG" {
			body = "Signature: 8a477f597d28d172789f06886806bc55\n"
		}
		if err := os.WriteFile(filepath.Join(f.root, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range links {
		if err := os.Symlink(target, filepath.Join(f.root, link)); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *aclFixture) probe(disk string) (ACL, error) {
	p := strings.TrimPrefix(disk, f.root)
	f.probed = append(f.probed, p)
	if err, ok := f.errs[p]; ok {
		return ACL{}, err
	}
	if a, ok := f.states[p]; ok {
		return a, nil
	}
	return ACL{Linux: strings.HasPrefix(p, "/volume1/@appdata")}, nil
}

func (f *aclFixture) stage(t *testing.T, ctx context.Context, plan *config.Plan) (string, []string, error) {
	t.Helper()
	dir := t.TempDir()
	tl := Tools{Synoacltool: abs(t, "testdata/fake-synoacltool"), Probe: f.probe}
	warn, err := stageACL(ctx, dir, f.root, plan, tl)
	if _, serr := os.Stat(filepath.Join(dir, ".tmp.acl")); serr == nil {
		t.Error(".tmp.acl left behind")
	}
	b, rerr := os.ReadFile(filepath.Join(dir, aclFile))
	if err == nil {
		if rerr != nil {
			t.Fatal(rerr)
		}
		if fi, _ := os.Stat(filepath.Join(dir, aclFile)); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, want 0600", aclFile, fi.Mode().Perm())
		}
	}
	return string(b), warn, err
}

func abs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const odd = "odd\nname\xff"

func TestStageACL(t *testing.T) {
	f := newACLFixture(t,
		[]string{
			"volume1/share/a/f", "volume1/share/a/own", "volume1/share/broken", "volume1/share/gone",
			"volume1/share/cache/CACHEDIR.TAG", "volume1/share/cache/junk", "volume1/share/lin/back/deep",
			"volume1/share/lin/bad/inner", "volume1/share/lin/vanished/inner", "volume1/share/lin/g", "volume1/share/skip.tmp", "volume1/share/@eaDir/x", "volume1/share/" + odd,
			"volume1/@appdata/pkg/x", "volume1/@appdata/pkg/y", "volume1/@appdata/other/z",
		},
		[]string{"volume1/share/empty"},
		map[string]string{"volume1/share/link": "a"},
	)
	linux := ACL{Linux: true}
	f.states = map[string]ACL{
		"/volume1/share":                    {Own: true},
		"/volume1/share/a/own":              {Own: true},
		"/volume1/share/gone":               {Own: true},
		"/volume1/share/empty":              {Empty: true},
		"/volume1/share/cache":              linux,
		"/volume1/share/cache/CACHEDIR.TAG": linux,
		"/volume1/share/cache/junk":         linux,
		"/volume1/share/lin":                linux,
		"/volume1/share/lin/g":              linux,
		"/volume1/share/lin/back/deep":      linux,
		"/volume1/share/lin/bad/inner":      linux,
		"/volume1/share/lin/vanished/inner": linux,
		"/volume1/share/skip.tmp":           linux,
		"/volume1/share/link":               linux,
		"/volume1/share/" + odd:             linux,
		"/volume1/@appdata/pkg/y":           {},
	}
	// An unreadable or vanished folder: what is under it is judged against the folder above it.
	f.errs = map[string]error{
		"/volume1/share/broken": syscall.EIO, "/volume1/share/lin/bad": syscall.EIO,
		"/volume1/share/lin/vanished": syscall.ENOENT,
	}
	plan := &config.Plan{
		ID:       "p1",
		Sources:  []string{"/volume1/share", "/volume1/@appdata/pkg", "/volume1/share"},
		Excludes: []string{"*.tmp"},
	}
	got, warn, err := f.stage(t, context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	want := `# syno-restic ACL dump, format 1
share "/volume1/share" acl
share "/volume1/@appdata" linux
archive "/volume1/share" has_ACL,is_support_ACL
archive "/volume1/share/a/own" is_inherit,has_ACL,is_support_ACL
error "/volume1/share/broken" "input/output error"
linux "/volume1/share/cache"
archive "/volume1/share/empty" is_support_ACL
error "/volume1/share/gone" "synoacltool: \"(synoacltool.c, 145)Path not found\""
linux "/volume1/share/lin"
acl "/volume1/share/lin/back"
linux "/volume1/share/lin/back/deep"
error "/volume1/share/lin/bad" "input/output error"
linux "/volume1/share/odd\nname\xff"
acl "/volume1/@appdata/pkg/y"
`
	if got != want {
		t.Errorf("dump:\n%s\nwant:\n%s", got, want)
	}
	if len(warn) != 3 || !strings.HasPrefix(warn[0], "/volume1/share/broken: ") ||
		!strings.HasPrefix(warn[1], "/volume1/share/gone: ") || !strings.HasPrefix(warn[2], "/volume1/share/lin/bad: ") {
		t.Errorf("warnings = %q", warn)
	}
	if !slices.Contains(f.probed, "/volume1/share/cache/CACHEDIR.TAG") {
		t.Error("a cache directory's tag is stored by the backup, and must be read")
	}
	// What the backup leaves out is not read at all.
	for _, p := range f.probed {
		for _, out := range []string{"@eaDir", "skip.tmp", "cache/junk", "/link", "@appdata/other"} {
			if strings.Contains(p, out) {
				t.Errorf("probed %s, which the backup leaves out", p)
			}
		}
	}
}

// restic stores a source whatever the excludes say (but not what they match
// under it), and the folders above a source as nodes of its tree, whose entries
// it judges one by one; the outer source's walk leaves the inner one alone.
func TestStageACLNestedSources(t *testing.T) {
	f := newACLFixture(t, []string{
		"volume1/share/ex/other", "volume1/share/ex/keep", "volume1/share/ex/in/z", "volume1/share/k/y",
	}, nil, nil)
	linux := ACL{Linux: true}
	f.states = map[string]ACL{
		"/volume1/share/ex":  linux,
		"/volume1/share/k/y": linux,
	}
	plan := &config.Plan{
		ID:       "p1",
		Sources:  []string{"/volume1/share/ex/in", "/volume1/share", "/volume1/share/k"},
		Excludes: []string{"ex", "!ex/keep"},
	}
	got, warn, err := f.stage(t, context.Background(), plan)
	if err != nil || len(warn) != 0 {
		t.Fatal(err, warn)
	}
	want := `# syno-restic ACL dump, format 1
share "/volume1/share" acl
linux "/volume1/share/ex"
acl "/volume1/share/ex/in"
acl "/volume1/share/ex/keep"
linux "/volume1/share/k/y"
`
	if got != want {
		t.Errorf("dump:\n%s\nwant:\n%s", got, want)
	}
	n := map[string]int{}
	for _, p := range f.probed {
		n[p]++
	}
	for _, p := range []string{"/volume1/share/ex", "/volume1/share/ex/in", "/volume1/share/ex/keep", "/volume1/share/k", "/volume1/share/k/y"} {
		if n[p] != 1 {
			t.Errorf("%s probed %d times, want 1", p, n[p])
		}
	}
	for _, p := range []string{"/volume1/share/ex/other", "/volume1/share/ex/in/z"} {
		if n[p] != 0 {
			t.Errorf("probed %s, which «ex» excludes", p)
		}
	}
}

func TestStageACLCancelled(t *testing.T) {
	f := newACLFixture(t, []string{"volume1/share/a"}, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := f.stage(t, ctx, &config.Plan{ID: "p1", Sources: []string{"/volume1/share"}})
	if err == nil {
		t.Fatal("a cancelled walk must fail")
	}
}

func TestStageACLShareUnreadable(t *testing.T) {
	f := newACLFixture(t, []string{"volume1/share/a"}, nil, nil)
	f.errs["/volume1/share"] = syscall.EIO
	_, _, err := f.stage(t, context.Background(), &config.Plan{ID: "p1", Sources: []string{"/volume1/share/a"}})
	if err == nil || !strings.Contains(err.Error(), "/volume1/share") {
		t.Fatalf("err = %v, want the shared folder's error", err)
	}
}

// Off DSM no file system knows the system.syno_acl_* xattrs: every path reads as Linux mode.
func TestProbeXattrOffDSM(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a, err := probeXattr(p)
	if err != nil || a != (ACL{Linux: true}) {
		t.Errorf("probeXattr = %+v, %v; want Linux mode", a, err)
	}
	if _, err := probeXattr(filepath.Join(t.TempDir(), "missing")); !os.IsNotExist(err) {
		t.Errorf("missing path: err = %v, want not-exist", err)
	}
}
