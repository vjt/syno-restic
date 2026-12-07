package dumps

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

func tools(t *testing.T) Tools {
	t.Helper()
	abs := func(p string) string {
		a, err := filepath.Abs(p)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	pk := t.TempDir()
	for _, n := range []string{"Zeta", "Alpha", "Mid"} {
		if err := os.Mkdir(filepath.Join(pk, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return Tools{Synoconfbkp: abs("testdata/fake-synoconfbkp"), Su: abs("testdata/fake-su"), PackagesDir: pk}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestStageAll(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dumps", "p1")
	p := &config.Plan{ID: "p1", DSMConfig: true, Postgres: true}
	if _, err := Stage(context.Background(), dir, "/", p, tools(t)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "dsm-config.dss")); got != "dss-export\n" {
		t.Errorf("dsm-config.dss = %q", got)
	}
	if got := read(t, filepath.Join(dir, "postgres.sql")); got != "-- pg dump\n" {
		t.Errorf("postgres.sql = %q", got)
	}
	if got := read(t, filepath.Join(dir, "packages.txt")); got != "Alpha\nMid\nZeta\n" {
		t.Errorf("packages.txt = %q", got)
	}
	di, err := os.Stat(dir)
	if err != nil || di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode = %v, err %v, want 0700", di.Mode().Perm(), err)
	}
	for _, f := range []string{"dsm-config.dss", "postgres.sql", "packages.txt"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode = %v, err %v, want 0600", f, fi.Mode().Perm(), err)
		}
	}
	for _, f := range []string{".tmp.dss", ".tmp.sql", ".tmp.txt"} {
		if exists(filepath.Join(dir, f)) {
			t.Errorf("%s left behind", f)
		}
	}
}

func TestStageReplacesExistingDump(t *testing.T) {
	dir := t.TempDir()
	// the real synoconfbkp refuses to overwrite: a stale target or tmp must not break the export
	for _, f := range []string{"dsm-config.dss", ".tmp.dss"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := &config.Plan{ID: "p1", DSMConfig: true}
	if _, err := Stage(context.Background(), dir, "/", p, tools(t)); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "dsm-config.dss")); got != "dss-export\n" {
		t.Errorf("dsm-config.dss = %q, want the new export", got)
	}
}

func TestStageRemovesWhatThePlanDoesNotAsk(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"dsm-config.dss", "postgres.sql", "packages.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := &config.Plan{ID: "p1", DSMConfig: true, Postgres: false}
	if _, err := Stage(context.Background(), dir, "/", p, tools(t)); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(dir, "postgres.sql")) {
		t.Error("postgres.sql kept although the plan does not ask for it")
	}
	if !exists(filepath.Join(dir, "dsm-config.dss")) || !exists(filepath.Join(dir, "packages.txt")) {
		t.Error("wanted dumps missing")
	}

	// nothing asked: all three go
	if _, err := Stage(context.Background(), dir, "/", &config.Plan{ID: "p1"}, tools(t)); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"dsm-config.dss", "postgres.sql", "packages.txt"} {
		if exists(filepath.Join(dir, f)) {
			t.Errorf("%s kept for a plan asking for nothing", f)
		}
	}
}

func TestStageToolFailure(t *testing.T) {
	dir := t.TempDir()
	tl := tools(t)
	tl.Su = "/nonexistent/su"
	_, err := Stage(context.Background(), dir, "/", &config.Plan{ID: "p1", Postgres: true}, tl)
	if err == nil {
		t.Fatal("a failing pg_dumpall must fail Stage")
	}
	if exists(filepath.Join(dir, "postgres.sql")) || exists(filepath.Join(dir, ".tmp.sql")) {
		t.Error("partial postgres dump left behind")
	}
}
