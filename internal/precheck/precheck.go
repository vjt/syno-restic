// Package precheck runs the checks that precede a backup: every source exists,
// a source in a shared folder is non-empty, and every encrypted shared folder
// holding a source is mounted. Every error wraps config.ErrRefused.
package precheck

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vjt/syno-restic/internal/config"
)

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{config.ErrRefused}, args...)...)
}

// Sources checks every path (already validated by config) under root, using
// mounts (the content of /proc/mounts) to tell whether encrypted shares are
// mounted. It returns the first refusal, in source order.
func Sources(root string, paths []string, mounts io.Reader) error {
	ecryptfs, err := ecryptfsMountPoints(mounts)
	if err != nil {
		return fmt.Errorf("read mounts: %w", err)
	}
	for _, p := range paths {
		if err := checkSource(root, p, ecryptfs); err != nil {
			return err
		}
	}
	return nil
}

func checkSource(root, p string, ecryptfs map[string]bool) error {
	// p is /volumeN/<share>[/...]; app dirs (@appconf, ...) are not shares.
	parts := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 3)
	if len(parts) >= 2 && !strings.HasPrefix(parts[1], "@") {
		share := "/" + parts[0] + "/" + parts[1]
		if _, err := os.Stat(filepath.Join(root, parts[0], "@"+parts[1]+"@")); err == nil && !ecryptfs[share] {
			return refuse("encrypted share %s not mounted (source %s)", parts[1], p)
		}
	}
	fi, err := os.Stat(filepath.Join(root, p))
	if err != nil {
		return refuse("source %s: %v", p, err)
	}
	// «Empty means not mounted» is about shared folders: an app's data or home dir may well be empty.
	appDir := len(parts) >= 2 && (parts[1] == "@appconf" || parts[1] == "@appdata" || parts[1] == "@apphome")
	if fi.IsDir() && !appDir {
		d, err := os.Open(filepath.Join(root, p))
		if err != nil {
			return refuse("source %s: %v", p, err)
		}
		defer d.Close()
		if _, err := d.Readdirnames(1); err == io.EOF {
			return refuse("source %s is empty: share not mounted?", p)
		} else if err != nil {
			return refuse("source %s: %v", p, err)
		}
	}
	return nil
}

// ecryptfsMountPoints returns the mount points of ecryptfs lines in a
// /proc/mounts stream.
func ecryptfsMountPoints(r io.Reader) (map[string]bool, error) {
	out := map[string]bool{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 3 && f[2] == "ecryptfs" {
			out[unescape(f[1])] = true
		}
	}
	return out, sc.Err()
}

// unescape decodes the \NNN octal escapes /proc/mounts uses (\040 is a space).
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
