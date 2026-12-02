// Package lock serialises runs of one plan and records their progress.
//
// A run holds an exclusive flock on <runDir>/<plan>.lock for its whole life
// and touches <runDir>/<plan>.progress while it works. A second run that
// finds the lock busy reads the progress age to tell a live run from a
// stalled one.
package lock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// ErrBusy is returned by Acquire when another process holds the plan's lock.
var ErrBusy = errors.New("lock: plan is already running")

// StallAfter is the progress age beyond which a busy lock counts as stalled.
const StallAfter = 24 * time.Hour

// touchEvery is the minimum interval between two progress-file updates.
const touchEvery = time.Minute

// Lock is a held plan lock.
type Lock struct {
	f         *os.File
	progress  string
	mu        sync.Mutex
	lastTouch time.Time
}

func lockPath(runDir, plan string) string     { return filepath.Join(runDir, plan+".lock") }
func progressPath(runDir, plan string) string { return filepath.Join(runDir, plan+".progress") }

// Acquire takes the plan's lock without blocking. It returns ErrBusy when
// another process holds it. On success it also touches the progress file, so
// a run that has just started is never seen as stalled.
func Acquire(runDir, plan string) (*Lock, error) {
	f, err := os.OpenFile(lockPath(runDir, plan), os.O_CREATE|os.O_RDWR|syscall.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("lock: flock: %w", err)
	}
	l := &Lock{f: f, progress: progressPath(runDir, plan)}
	if err := l.Touch(); err != nil {
		_ = l.Release()
		return nil, err
	}
	return l, nil
}

// Touch records progress: it creates the progress file or bumps its mtime.
// It does nothing if the last successful touch was under a minute ago, so it
// is cheap to call on every status line.
func (l *Lock) Touch() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if !l.lastTouch.IsZero() && now.Sub(l.lastTouch) < touchEvery {
		return nil
	}
	if err := os.Chtimes(l.progress, now, now); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("lock: touch: %w", err)
		}
		f, err := os.OpenFile(l.progress, os.O_CREATE|os.O_WRONLY|syscall.O_CLOEXEC, 0o600)
		if err != nil {
			return fmt.Errorf("lock: touch: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("lock: touch: %w", err)
		}
	}
	l.lastTouch = now
	return nil
}

// Release drops the lock. The lock file stays: removing a flock'd file races
// with the next opener.
func (l *Lock) Release() error {
	return l.f.Close()
}

// ProgressAge returns how long ago the plan last made progress: now minus the
// progress file's mtime, or the lock file's mtime if there is no progress
// file. It errors if neither exists.
func ProgressAge(runDir, plan string, now time.Time) (time.Duration, error) {
	fi, err := os.Stat(progressPath(runDir, plan))
	if errors.Is(err, os.ErrNotExist) {
		fi, err = os.Stat(lockPath(runDir, plan))
	}
	if err != nil {
		return 0, fmt.Errorf("lock: progress age: %w", err)
	}
	return now.Sub(fi.ModTime()), nil
}
