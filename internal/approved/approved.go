// Package approved gives the engine the bundle an admin approved, as root's
// own copy.
//
// The package user stages a plan's bundle; the Task Scheduler command that
// runs the plan carries the SHA-256 of the bytes an admin approved. The
// engine copies the staged file into its state dir only when it hashes to
// that digest, and otherwise keeps running the copy it has: an edit nobody
// approved never runs. The staged file is the only package-writable file the
// engine reads.
package approved

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/fsutil"
	"github.com/vjt/syno-restic/internal/remote"
)

// maxStaged is the largest staged bundle read, in bytes.
const maxStaged = 1 << 20

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{config.ErrRefused}, args...)...)
}

// Open returns the approved bundle of the plan and the path of its rclone.conf.
//
// etcDir is the engine's <state dir>/etc, stagedDir the package's plans dir.
// With wantSHA256 empty Open uses the installed copy. Otherwise, when the
// installed copy is missing or does not hash to wantSHA256, it installs
// <stagedDir>/<planID>.json if that hashes to wantSHA256, and refuses if not.
// rclone.conf is rewritten from the bundle only when the installed bundle
// changed: rclone refreshes tokens in it. Every refusal wraps
// config.ErrRefused; nothing of a staged file that is not the approved one
// shows in an error.
func Open(etcDir, stagedDir, planID, wantSHA256 string) (*config.Bundle, string, error) {
	if !config.ValidPlanID(planID) {
		return nil, "", refuse("plan id %q: must match [a-z0-9-]{1,32}", planID)
	}
	dir := filepath.Join(etcDir, planID)
	bundlePath := filepath.Join(dir, "bundle.json")
	data, found, err := readInstalled(bundlePath)
	if err != nil {
		return nil, "", err
	}

	var b *config.Bundle
	switch {
	case wantSHA256 == "" && !found:
		return nil, "", refuse("plan %s: no approved copy installed, and the task command carries no --sha256", planID)
	case wantSHA256 == "" || (found && config.Digest(data) == wantSHA256):
		if b, err = parse(data, planID); err != nil {
			return nil, "", err
		}
	default:
		if data, err = readStaged(filepath.Join(stagedDir, planID+".json")); err != nil {
			return nil, "", err
		}
		if config.Digest(data) != wantSHA256 {
			return nil, "", refuse("plan %s: the plan on disk is not the one approved in Task Scheduler: open syno-restic and approve it", planID)
		}
		if b, err = parse(data, planID); err != nil {
			return nil, "", err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, "", err
		}
		if err := fsutil.WriteFileAtomic(bundlePath, data, 0o600); err != nil {
			return nil, "", err
		}
	}

	conf := filepath.Join(dir, "rclone.conf")
	if err := writeConf(dir, conf, b, config.Digest(data)); err != nil {
		return nil, "", err
	}
	return b, conf, nil
}

// readInstalled reads root's copy of the bundle; found is false if there is none.
func readInstalled(path string) (data []byte, found bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err := config.CheckSecret(path); err != nil {
		return nil, false, err
	}
	if data, err = os.ReadFile(path); err != nil {
		return nil, false, refuse("%v", err)
	}
	return data, true, nil
}

// readStaged reads the package-writable bundle: no symlink, no FIFO or
// device (O_NONBLOCK keeps a FIFO from blocking the open), a regular file of
// at most maxStaged bytes.
func readStaged(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, refuse("staged plan %s is a symbolic link", path)
	}
	if err != nil {
		return nil, refuse("staged plan: %v", err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, refuse("staged plan: %v", err)
	}
	if !fi.Mode().IsRegular() {
		return nil, refuse("staged plan %s is not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStaged+1))
	if err != nil {
		return nil, refuse("staged plan: %v", err)
	}
	if len(data) > maxStaged {
		return nil, refuse("staged plan %s is over %d bytes", path, maxStaged)
	}
	return data, nil
}

// parse parses a bundle and checks that it is the plan's.
func parse(data []byte, planID string) (*config.Bundle, error) {
	b, err := config.ParseBundle(data)
	if err != nil {
		return nil, err
	}
	if b.Plan.ID != planID {
		return nil, refuse("plan %s: the bundle is for plan %q", planID, b.Plan.ID)
	}
	return b, nil
}

// writeConf writes the bundle's remote to conf unless rclone.sha256 says conf
// was already written from the bundle with this digest. The digest goes last,
// so a run cut short between the two rewrites conf next time.
func writeConf(dir, conf string, b *config.Bundle, digest string) error {
	sumPath := filepath.Join(dir, "rclone.sha256")
	if cur, err := os.ReadFile(sumPath); err == nil && strings.TrimSpace(string(cur)) == digest {
		return nil
	}
	if err := remote.WriteConf(conf, &b.Remote); err != nil {
		return fmt.Errorf("rclone.conf: %w", err)
	}
	return fsutil.WriteFileAtomic(sumPath, []byte(digest+"\n"), 0o600)
}
