package precheck

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

func mkdir(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, rel), 0o755); err != nil {
		t.Fatal(err)
	}
}

func touch(t *testing.T, root, rel string) {
	t.Helper()
	mkdir(t, root, filepath.Dir(rel))
	if err := os.WriteFile(filepath.Join(root, rel), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func refused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want refusal containing %q, got nil", want)
	}
	if !errors.Is(err, config.ErrRefused) {
		t.Fatalf("error does not wrap ErrRefused: %v", err)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not contain %q", err, want)
	}
}

func TestMissingSource(t *testing.T) {
	root := t.TempDir()
	err := Sources(root, []string{"/volume1/docs"}, strings.NewReader(""))
	refused(t, err, "/volume1/docs")
}

func TestEmptySource(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "volume1/docs")
	err := Sources(root, []string{"/volume1/docs"}, strings.NewReader(""))
	refused(t, err, "share not mounted?")
}

func TestRegularFileSourceOK(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "volume1/docs/a.txt")
	if err := Sources(root, []string{"/volume1/docs/a.txt"}, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
}

func TestPlainShareOK(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "volume1/docs/a.txt")
	if err := Sources(root, []string{"/volume1/docs"}, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedShareNotMounted(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "volume1/@docs@")
	mkdir(t, root, "volume1/docs") // locked share: empty mount point
	mounts := "/dev/vg1/volume_1 /volume1 btrfs rw 0 0\n"
	err := Sources(root, []string{"/volume1/docs/a/b"}, strings.NewReader(mounts))
	refused(t, err, "encrypted share docs not mounted")
}

func TestEncryptedShareWrongFstype(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "volume1/@docs@")
	touch(t, root, "volume1/docs/a.txt")
	mounts := "/volume1/@docs@ /volume1/docs btrfs rw 0 0\n"
	err := Sources(root, []string{"/volume1/docs"}, strings.NewReader(mounts))
	refused(t, err, "encrypted share docs not mounted")
}

func TestEncryptedShareMounted(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "volume1/@docs@")
	touch(t, root, "volume1/docs/a.txt")
	mounts := "/volume1/@docs@ /volume1/docs ecryptfs rw 0 0\n"
	if err := Sources(root, []string{"/volume1/docs"}, strings.NewReader(mounts)); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedShareMountedEscapedSpace(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "volume1/@my docs@")
	touch(t, root, "volume1/my docs/a.txt")
	mounts := "/volume1/@my\\040docs@ /volume1/my\\040docs ecryptfs rw 0 0\n"
	if err := Sources(root, []string{"/volume1/my docs/a.txt"}, strings.NewReader(mounts)); err != nil {
		t.Fatal(err)
	}
}

func TestEncryptedCheckBeforeEmpty(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root, "volume1/@docs@")
	mkdir(t, root, "volume1/docs")
	err := Sources(root, []string{"/volume1/docs"}, strings.NewReader(""))
	refused(t, err, "not mounted")
	if strings.Contains(err.Error(), "empty") {
		t.Fatalf("locked share reported as empty: %v", err)
	}
}

func TestAppDirNoEncryptionCheck(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "volume1/@appconf/x/y.conf")
	if err := Sources(root, []string{"/volume1/@appconf"}, strings.NewReader("")); err != nil {
		t.Fatal(err)
	}
}

func TestFirstRefusalInSourceOrder(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "volume1/docs/a.txt")
	err := Sources(root, []string{"/volume1/docs", "/volume1/gone", "/volume1/gone2"}, strings.NewReader(""))
	refused(t, err, "/volume1/gone")
	if strings.Contains(err.Error(), "gone2") {
		t.Fatalf("not the first refusal: %v", err)
	}
}

// App-data sources may be empty: «empty means not mounted» is about shares, and a package's home often is empty.
func TestEmptyAppDirOK(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"volume1/@apphome/app", "volume1/@appdata/app", "volume2/@appconf/app"} {
		mkdir(t, root, d)
		if err := Sources(root, []string{"/" + d}, strings.NewReader("")); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
}

func TestMissingAppDirRefused(t *testing.T) {
	root := t.TempDir()
	err := Sources(root, []string{"/volume1/@apphome/app"}, strings.NewReader(""))
	refused(t, err, "/volume1/@apphome/app")
}
