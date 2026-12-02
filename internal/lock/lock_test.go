package lock

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestHelperHold is not a test: the tests below run it in a child process,
// which takes the lock, prints a ready line and holds it until stdin closes.
func TestHelperHold(t *testing.T) {
	dir := os.Getenv("LOCK_HELPER_DIR")
	if dir == "" {
		return
	}
	l, err := Acquire(dir, os.Getenv("LOCK_HELPER_PLAN"))
	if err != nil {
		fmt.Printf("error: %v\n", err)
		return
	}
	fmt.Println("ready")
	_, _ = bufio.NewReader(os.Stdin).ReadByte()
	_ = l.Release()
}

// startHolder runs the helper and returns once it holds the lock. The
// returned func closes its stdin and waits for it to exit.
func startHolder(t *testing.T, dir, plan string) (stop func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHold$")
	cmd.Env = append(os.Environ(), "LOCK_HELPER_DIR="+dir, "LOCK_HELPER_PLAN="+plan)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || line != "ready\n" {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatalf("helper not ready: %q, %v", line, err)
	}
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		_ = stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("helper: %v", err)
		}
	}
	t.Cleanup(stop)
	return stop
}

func TestAcquireBusyThenFree(t *testing.T) {
	dir := t.TempDir()
	stop := startHolder(t, dir, "p1")

	if l, err := Acquire(dir, "p1"); !errors.Is(err, ErrBusy) {
		if l != nil {
			_ = l.Release()
		}
		t.Fatalf("Acquire while held: err = %v, want ErrBusy", err)
	}

	// A different plan is independent.
	other, err := Acquire(dir, "p2")
	if err != nil {
		t.Fatalf("Acquire other plan: %v", err)
	}
	if err := other.Release(); err != nil {
		t.Fatal(err)
	}

	stop()
	l, err := Acquire(dir, "p1")
	if err != nil {
		t.Fatalf("Acquire after holder exit: %v", err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestAcquireAfterRelease(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	l2, err := Acquire(dir, "p")
	if err != nil {
		t.Fatalf("second Acquire after Release: %v", err)
	}
	_ = l2.Release()
}

func TestProgressAgeAfterTouch(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if err := l.Touch(); err != nil {
		t.Fatal(err)
	}
	age, err := ProgressAge(dir, "p", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if age < 0 || age >= time.Second {
		t.Fatalf("age = %v, want < 1s", age)
	}
}

func TestProgressAgeStalled(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "p.progress"), old, old); err != nil {
		t.Fatal(err)
	}
	age, err := ProgressAge(dir, "p", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if age <= StallAfter {
		t.Fatalf("age = %v, want > %v", age, StallAfter)
	}
}

func TestProgressAgeFallsBackToLockFile(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	if err := os.Remove(filepath.Join(dir, "p.progress")); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "p.lock"), old, old); err != nil {
		t.Fatal(err)
	}
	age, err := ProgressAge(dir, "p", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if age < 3*time.Hour || age > 3*time.Hour+time.Minute {
		t.Fatalf("age = %v, want about 3h", age)
	}
}

func TestProgressAgeBothMissing(t *testing.T) {
	if _, err := ProgressAge(t.TempDir(), "p", time.Now()); err == nil {
		t.Fatal("want an error when neither file exists")
	}
}

func TestTouchRateLimited(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	prog := filepath.Join(dir, "p.progress")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(prog, old, old); err != nil {
		t.Fatal(err)
	}
	// Acquire already touched, so within the minute this must be a no-op.
	if err := l.Touch(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(prog)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(old.Truncate(time.Nanosecond)) && time.Since(fi.ModTime()) < 30*time.Minute {
		t.Fatalf("Touch within a minute of the last one changed mtime to %v", fi.ModTime())
	}
}

func TestFilesAre0600(t *testing.T) {
	dir := t.TempDir()
	l, err := Acquire(dir, "p")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	for _, n := range []string{"p.lock", "p.progress"} {
		fi, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, want 0600", n, fi.Mode().Perm())
		}
	}
}
