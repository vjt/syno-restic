package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

func TestVersion(t *testing.T) {
	version = "1.2.3"
	var out, errb bytes.Buffer
	if rc := run([]string{"version"}, &out, &errb); rc != 0 || out.String() != "1.2.3\n" {
		t.Fatalf("version: rc=%d out=%q", rc, out.String())
	}
}

func TestUnknownCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if rc := run([]string{"nope"}, &out, &errb); rc != 2 || errb.Len() == 0 {
		t.Fatalf("nope: rc=%d stderr=%q", rc, errb.String())
	}
}

func TestRunUsage(t *testing.T) {
	for _, args := range [][]string{
		{"run"},
		{"run", "backup"},
		{"run", "frobnicate", "p1"},
		{"run", "backup", "p1", "extra"},
		{"run", "backup", "p1", "--nonsense"},
		{"run", "backup", "p1", "--sha256", "xyz"},
		{"run", "backup", "p1", "--sha256", strings.Repeat("A", 64)},
		{"run", "backup", "p1", "--sha256", strings.Repeat("a", 63)},
		{"run", "backup", "p1", "--sha256", strings.Repeat("a", 65)},
		{"run", "backup", "p1", "--sha256", ""},
	} {
		var out, errb bytes.Buffer
		if rc := run(args, &out, &errb); rc != 2 || !strings.Contains(errb.String(), "usage: syno-restic run") {
			t.Errorf("%v: rc=%d stderr=%q", args, rc, errb.String())
		}
	}
}

func TestRunRefusesBadPlanID(t *testing.T) {
	root := t.TempDir()
	var out, errb bytes.Buffer
	if rc := run([]string{"run", "backup", "../x", "--root", root, "--staged", t.TempDir()}, &out, &errb); rc != 2 {
		t.Fatalf("rc=%d stderr=%q", rc, errb.String())
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("state dir written: %v", entries)
	}
}

func TestRunRefusesWritableBundle(t *testing.T) {
	old := config.StatOwner
	config.StatOwner = func(os.FileInfo) (uint32, bool) { return 0, true }
	t.Cleanup(func() { config.StatOwner = old })
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc", "p1"), 0o700); err != nil {
		t.Fatal(err)
	}
	installed := filepath.Join(root, "etc", "p1", "bundle.json")
	if err := os.WriteFile(installed, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(installed, 0o664); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if rc := run([]string{"run", "backup", "p1", "--root", root, "--staged", t.TempDir()}, &out, &errb); rc != 2 || !strings.Contains(errb.String(), "0664") {
		t.Fatalf("rc=%d stderr=%q", rc, errb.String())
	}
}

func TestRunRefusesAStagedPlanNotApproved(t *testing.T) {
	old := config.StatOwner
	config.StatOwner = func(os.FileInfo) (uint32, bool) { return 0, true }
	t.Cleanup(func() { config.StatOwner = old })
	root, staged := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(staged, "p1.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	args := []string{"run", "backup", "p1", "--root", root, "--staged", staged, "--sha256", strings.Repeat("a", 64)}
	if rc := run(args, &out, &errb); rc != 2 || !strings.Contains(errb.String(), "not the one approved") {
		t.Fatalf("rc=%d stderr=%q", rc, errb.String())
	}
	if _, err := os.Stat(filepath.Join(root, "etc", "p1")); !os.IsNotExist(err) {
		t.Errorf("something was installed: %v", err)
	}
}

func TestRootOf(t *testing.T) {
	for in, want := range map[string]string{
		"/volume2/@syno-restic/bin/syno-restic": "/volume2/@syno-restic",
		"/volume1/@syno-restic/bin/syno-restic": "/volume1/@syno-restic",
		"/tmp/e2e/bin/syno-restic":              "/tmp/e2e",
	} {
		if got := rootOf(in); got != want {
			t.Errorf("rootOf(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestHelperNice is not a test: a child process runs it. It does what main does, then reports
// the niceness (field 19 of /proc/self/stat) of a process it starts.
func TestHelperNice(t *testing.T) {
	if os.Getenv("NICE_HELPER") == "" {
		return
	}
	runtime.LockOSThread()
	lowerPriority()
	out, err := exec.Command("cut", "-d", " ", "-f", "19", "/proc/self/stat").Output()
	if err != nil {
		fmt.Printf("error: %v\n", err)
		return
	}
	fmt.Printf("nice=%s", out)
}

func TestChildInheritsNice19(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperNice$")
	cmd.Env = append(os.Environ(), "NICE_HELPER=1")
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "nice=19\n") {
		t.Fatalf("helper: %q, %v", out, err)
	}
}

func TestStateDir(t *testing.T) {
	for in, want := range map[string]string{
		"/volume2/@appstore/syno-restic":  "/volume2/@syno-restic",
		"/volume1/@appstore/syno-restic":  "/volume1/@syno-restic",
		"/volume10/@appstore/syno-restic": "/volume10/@syno-restic",
	} {
		if got, err := stateDir(in); err != nil || got != want {
			t.Errorf("stateDir(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"/opt/x", "", "/volume2/@appstore/other", "/volume2/@appstore/syno-restic/x", "volume2/@appstore/syno-restic", "/volumeX/@appstore/syno-restic"} {
		if got, err := stateDir(in); err == nil {
			t.Errorf("stateDir(%q) = %q, want an error", in, got)
		}
	}
}
