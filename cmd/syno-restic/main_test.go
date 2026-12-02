package main

import (
	"bytes"
	"os"
	"path/filepath"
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
	} {
		var out, errb bytes.Buffer
		if rc := run(args, &out, &errb); rc != 2 || !strings.Contains(errb.String(), "usage: syno-restic run") {
			t.Errorf("%v: rc=%d stderr=%q", args, rc, errb.String())
		}
	}
}

func TestRunRefusesWritableConfig(t *testing.T) {
	old := config.StatOwner
	config.StatOwner = func(os.FileInfo) (uint32, bool) { return 0, true }
	t.Cleanup(func() { config.StatOwner = old })
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(root, "etc", "config.json")
	if err := os.WriteFile(cfg, []byte(`{"version":1,"plans":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cfg, 0o664); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if rc := run([]string{"run", "backup", "p1", "--root", root}, &out, &errb); rc != 2 {
		t.Fatalf("rc=%d stderr=%q", rc, errb.String())
	}
}
