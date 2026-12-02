package approved

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/remote"
)

// dirs fakes root ownership and returns an empty etc dir and staged dir.
func dirs(t *testing.T) (etc, staged string) {
	t.Helper()
	old := config.StatOwner
	config.StatOwner = func(os.FileInfo) (uint32, bool) { return 0, true }
	t.Cleanup(func() { config.StatOwner = old })
	return filepath.Join(t.TempDir(), "etc"), t.TempDir()
}

// bundle returns a valid bundle for plan id; password and host tell bundles apart.
func bundle(t *testing.T, id, password, host string) []byte {
	t.Helper()
	b := &config.Bundle{
		Version: config.BundleVersion,
		Plan: config.Plan{
			ID: id, Name: "Documents", Repository: "rclone:offsite:backups/nas",
			Sources: []string{"/volume1/docs"}, Retention: config.Retention{Daily: 7},
		},
		Password: password,
		Remote: remote.Remote{Name: "offsite", Type: "sftp", Options: map[string]string{
			"host": host, "user": "nas", "shell_type": "none", "pass": "obscured",
		}},
	}
	data, err := b.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

var (
	b1Password = "first-repository-password"
	b2Password = "second-repository-password"
)

func b1(t *testing.T) []byte { return bundle(t, "docs", b1Password, "one.backup.example") }
func b2(t *testing.T) []byte { return bundle(t, "docs", b2Password, "two.backup.example") }

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func stage(t *testing.T, staged string, data []byte) {
	t.Helper()
	writeFile(t, filepath.Join(staged, "docs.json"), data)
}

func confOf(t *testing.T, data []byte) []byte {
	t.Helper()
	b, err := config.ParseBundle(data)
	if err != nil {
		t.Fatal(err)
	}
	conf, err := b.Remote.Conf()
	if err != nil {
		t.Fatal(err)
	}
	return conf
}

func mustOpen(t *testing.T, etc, staged, want string) (*config.Bundle, string) {
	t.Helper()
	b, conf, err := Open(etc, staged, "docs", want)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return b, conf
}

func refused(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, config.ErrRefused) {
		t.Fatalf("want ErrRefused, got %v", err)
	}
}

func installed(etc string) string { return filepath.Join(etc, "docs", "bundle.json") }

func TestImportsTheApprovedStagedBundle(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	b, conf := mustOpen(t, etc, staged, config.Digest(b1(t)))
	if b.Plan.ID != "docs" || b.Password != b1Password {
		t.Errorf("bundle = %+v", b)
	}
	if conf != filepath.Join(etc, "docs", "rclone.conf") {
		t.Errorf("rclone.conf at %q", conf)
	}
	if got := readFile(t, installed(etc)); !bytes.Equal(got, b1(t)) {
		t.Errorf("installed bundle differs from the staged one:\n%s", got)
	}
	if got := readFile(t, conf); !bytes.Equal(got, confOf(t, b1(t))) {
		t.Errorf("rclone.conf = %q", got)
	}
	if got := strings.TrimSpace(string(readFile(t, filepath.Join(etc, "docs", "rclone.sha256")))); got != config.Digest(b1(t)) {
		t.Errorf("rclone.sha256 = %q", got)
	}
	for path, want := range map[string]os.FileMode{
		filepath.Join(etc, "docs"):                  0o700 | os.ModeDir,
		installed(etc):                              0o600,
		conf:                                        0o600,
		filepath.Join(etc, "docs", "rclone.sha256"): 0o600,
	} {
		if fi, err := os.Stat(path); err != nil || fi.Mode() != want {
			t.Errorf("%s: %v, %v; want mode %v", path, fi.Mode(), err, want)
		}
	}
}

// Review Focus 2: an edit staged but not approved leaves root on the copy it has.
func TestKeepsTheInstalledCopyWhileAnEditWaits(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	_, conf := mustOpen(t, etc, staged, config.Digest(b1(t)))
	stage(t, staged, b2(t))
	b, _ := mustOpen(t, etc, staged, config.Digest(b1(t)))
	if b.Password != b1Password || b.Remote.Options["host"] != "one.backup.example" {
		t.Errorf("bundle = %+v, want B1's", b)
	}
	if !bytes.Equal(readFile(t, installed(etc)), b1(t)) {
		t.Error("installed bundle changed")
	}
	if !bytes.Equal(readFile(t, conf), confOf(t, b1(t))) {
		t.Error("rclone.conf changed")
	}
	if !bytes.Equal(readFile(t, filepath.Join(staged, "docs.json")), b2(t)) {
		t.Error("staged bundle changed")
	}
}

func TestImportsAnApprovedEdit(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	mustOpen(t, etc, staged, config.Digest(b1(t)))
	stage(t, staged, b2(t))
	b, conf := mustOpen(t, etc, staged, config.Digest(b2(t)))
	if b.Password != b2Password {
		t.Errorf("bundle = %+v, want B2's", b)
	}
	if !bytes.Equal(readFile(t, installed(etc)), b2(t)) {
		t.Error("installed bundle is not B2")
	}
	if !bytes.Equal(readFile(t, conf), confOf(t, b2(t))) {
		t.Errorf("rclone.conf not rewritten: %q", readFile(t, conf))
	}
}

// Review Focus 5: a staged bundle that is not the approved one never runs and never shows.
func TestRefusesAStagedBundleThatIsNotApproved(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	mustOpen(t, etc, staged, config.Digest(b1(t)))
	stage(t, staged, b2(t))
	_, _, err := Open(etc, staged, "docs", config.Digest([]byte("a third bundle")))
	refused(t, err)
	if !strings.Contains(err.Error(), "the plan on disk is not the one approved in Task Scheduler: open syno-restic and approve it") {
		t.Errorf("error = %q", err)
	}
	if strings.Contains(err.Error(), b2Password) || strings.Contains(err.Error(), "two.backup.example") {
		t.Errorf("error carries the staged content: %q", err)
	}
	if !bytes.Equal(readFile(t, installed(etc)), b1(t)) {
		t.Error("installed bundle changed")
	}
}

func TestRefusesAStagedSymlink(t *testing.T) {
	etc, staged := dirs(t)
	target := filepath.Join(t.TempDir(), "b1.json")
	writeFile(t, target, b1(t))
	if err := os.Symlink(target, filepath.Join(staged, "docs.json")); err != nil {
		t.Fatal(err)
	}
	_, _, err := Open(etc, staged, "docs", config.Digest(b1(t)))
	refused(t, err)
	if _, err := os.Stat(installed(etc)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was installed: %v", err)
	}
}

func TestRefusesAStagedBundleCutShort(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t)[:len(b1(t))/2])
	_, _, err := Open(etc, staged, "docs", config.Digest(b1(t)))
	refused(t, err)
	if _, err := os.Stat(installed(etc)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was installed: %v", err)
	}
}

// padded is B1 followed by spaces up to size bytes: still a valid bundle.
func padded(t *testing.T, size int) []byte {
	t.Helper()
	b := b1(t)
	return append(b, bytes.Repeat([]byte(" "), size-len(b))...)
}

func TestRefusesAStagedFileOverOneMiB(t *testing.T) {
	etc, staged := dirs(t)
	big := padded(t, 1<<20+1)
	stage(t, staged, big)
	_, _, err := Open(etc, staged, "docs", config.Digest(big))
	refused(t, err)
	if _, err := os.Stat(installed(etc)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was installed: %v", err)
	}
}

func TestAcceptsAStagedFileOfOneMiB(t *testing.T) {
	etc, staged := dirs(t)
	full := padded(t, 1<<20)
	stage(t, staged, full)
	mustOpen(t, etc, staged, config.Digest(full))
}

func TestRefusesAStagedFIFO(t *testing.T) {
	etc, staged := dirs(t)
	if err := syscall.Mkfifo(filepath.Join(staged, "docs.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Open(etc, staged, "docs", config.Digest(b1(t)))
	refused(t, err)
}

func TestRefusesAnApprovedBundleThatDoesNotParse(t *testing.T) {
	etc, staged := dirs(t)
	v3 := bytes.Replace(b1(t), []byte(`"version": 2`), []byte(`"version": 3`), 1)
	stage(t, staged, v3)
	_, _, err := Open(etc, staged, "docs", config.Digest(v3))
	refused(t, err)
	if _, err := os.Stat(filepath.Join(etc, "docs")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was installed: %v", err)
	}
}

func TestRefusesABundleForAnotherPlan(t *testing.T) {
	etc, staged := dirs(t)
	photos := bundle(t, "photos", b1Password, "one.backup.example")
	stage(t, staged, photos)
	_, _, err := Open(etc, staged, "docs", config.Digest(photos))
	refused(t, err)
	if _, err := os.Stat(filepath.Join(etc, "docs")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was installed: %v", err)
	}
}

func TestNoDigestRunsTheInstalledCopy(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	mustOpen(t, etc, staged, config.Digest(b1(t)))
	stage(t, staged, b2(t))
	if b, _ := mustOpen(t, etc, staged, ""); b.Password != b1Password {
		t.Errorf("bundle = %+v, want B1's", b)
	}
}

func TestNoDigestAndNothingInstalledIsRefused(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	_, _, err := Open(etc, staged, "docs", "")
	refused(t, err)
	if _, err := os.Stat(installed(etc)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was installed: %v", err)
	}
}

// rclone refreshes the Drive token in rclone.conf: opening the same bundle again keeps that.
func TestRcloneConfEditSurvives(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	_, conf := mustOpen(t, etc, staged, config.Digest(b1(t)))
	refreshed := append(readFile(t, conf), []byte("token = refreshed\n")...)
	writeFile(t, conf, refreshed)
	mustOpen(t, etc, staged, config.Digest(b1(t)))
	mustOpen(t, etc, staged, "")
	if got := readFile(t, conf); !bytes.Equal(got, refreshed) {
		t.Errorf("rclone.conf rewritten: %q", got)
	}
}

func TestRefusesAWritableInstalledCopy(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	mustOpen(t, etc, staged, config.Digest(b1(t)))
	if err := os.Chmod(installed(etc), 0o664); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{config.Digest(b1(t)), ""} {
		_, _, err := Open(etc, staged, "docs", want)
		refused(t, err)
	}
}

func TestRefusesAnInstalledCopyNotOwnedByRoot(t *testing.T) {
	etc, staged := dirs(t)
	stage(t, staged, b1(t))
	mustOpen(t, etc, staged, config.Digest(b1(t)))
	config.StatOwner = func(os.FileInfo) (uint32, bool) { return 1000, true }
	_, _, err := Open(etc, staged, "docs", "")
	refused(t, err)
}

func TestRefusesABadPlanIDBeforeAnyPath(t *testing.T) {
	etc, staged := dirs(t)
	writeFile(t, filepath.Join(staged, "..", "x.json"), b1(t))
	for _, id := range []string{"../x", "", "Docs", "a/b"} {
		_, _, err := Open(etc, staged, id, config.Digest(b1(t)))
		refused(t, err)
		if !strings.Contains(err.Error(), "plan id") {
			t.Errorf("%q: error %q does not name the plan id", id, err)
		}
	}
	if _, err := os.Stat(etc); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("etc dir created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(etc), "x")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a directory was created outside etc: %v", err)
	}
}
