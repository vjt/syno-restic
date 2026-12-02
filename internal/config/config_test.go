package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeOwner makes every file appear owned by uid for the duration of the test.
func fakeOwner(t *testing.T, uid uint32) {
	t.Helper()
	old := StatOwner
	StatOwner = func(os.FileInfo) (uint32, bool) { return uid, true }
	t.Cleanup(func() { StatOwner = old })
}

func writeFile(t *testing.T, mode os.FileMode, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "bundle.json")
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// withPlan parses the bundle fixture after change edited its plan.
func withPlan(t *testing.T, change func(p map[string]any)) (*Bundle, error) {
	t.Helper()
	return with(t, func(m map[string]any) { change(sub(m, "plan")) })
}

func TestPlanRefused(t *testing.T) {
	cases := []struct {
		name   string
		change func(p map[string]any)
		field  string
	}{
		{"id uppercase", func(p map[string]any) { p["id"] = "Docs" }, "id"},
		{"id empty", func(p map[string]any) { p["id"] = "" }, "id"},
		{"id slash", func(p map[string]any) { p["id"] = "a/b" }, "id"},
		{"id too long", func(p map[string]any) { p["id"] = strings.Repeat("a", 33) }, "id"},
		{"name empty", func(p map[string]any) { p["name"] = "" }, "name"},
		{"name control", func(p map[string]any) { p["name"] = "a\nb" }, "name"},
		{"name too long", func(p map[string]any) { p["name"] = strings.Repeat("a", 65) }, "name"},
		{"empty repository", func(p map[string]any) { p["repository"] = "" }, "path"},
		{"no sources", func(p map[string]any) { p["sources"] = []string{} }, "sources"},
		{"empty source", func(p map[string]any) { p["sources"] = []string{""} }, "sources"},
		{"relative source", func(p map[string]any) { p["sources"] = []string{"volume1/docs"} }, "sources"},
		{"source control", func(p map[string]any) { p["sources"] = []string{"/volume1/docs\u0001"} }, "sources"},
		{"empty exclude", func(p map[string]any) { p["excludes"] = []string{"a", ""} }, "excludes"},
		{"exclude control", func(p map[string]any) { p["excludes"] = []string{"a\nb"} }, "excludes"},
		{"negative upload limit", func(p map[string]any) { p["upload_limit_kib"] = -1 }, "upload_limit_kib"},
		{"retention below -1", func(p map[string]any) { p["retention"] = map[string]any{"daily": -2} }, "retention"},
		{"keep_all with count", func(p map[string]any) { p["retention"] = map[string]any{"keep_all": true, "daily": 3} }, "retention"},
		{"bad max repack", func(p map[string]any) { p["prune_max_repack"] = "5 gigs" }, "prune_max_repack"},
		{"max repack sign", func(p map[string]any) { p["prune_max_repack"] = "-5G" }, "prune_max_repack"},
		{"max repack injection", func(p map[string]any) { p["prune_max_repack"] = "50G; reboot" }, "prune_max_repack"},
		{"check subset junk", func(p map[string]any) { p["check_subset"] = "all" }, "check_subset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := withPlan(t, tc.change)
			var fe *FieldError
			if !errors.Is(err, ErrRefused) || !errors.As(err, &fe) || fe.Field != tc.field {
				t.Fatalf("want a FieldError for %q wrapping ErrRefused, got %v", tc.field, err)
			}
		})
	}
}

func TestKeepAllAlone(t *testing.T) {
	if _, err := withPlan(t, func(p map[string]any) { p["retention"] = map[string]any{"keep_all": true} }); err != nil {
		t.Errorf("keep_all alone must be valid: %v", err)
	}
}

func TestSources(t *testing.T) {
	cases := []struct {
		src string
		ok  bool
	}{
		{"/volume1/docs", true},
		{"/volume1/docs/x", true},
		{"/volume12/docs/x", true},
		{"/volume1/docs/", true},
		{"/volume1/@appconf", true},
		{"/volume1/@appdata", true},
		{"/volume1/@apphome", true},
		{"/volume1/@appdata/x", true},
		{"/volume1/@appdata/other/deep", true},
		{"/volume1/@appdata/syno-restic", false},
		{"/volume1/@appdata/syno-restic/etc", false},
		{"/volume2/@apphome/syno-restic", false},
		{"/volume1/@appconf/syno-restic/x", false},
		{"/etc", false},
		{"/", false},
		{"/volume1", false},
		{"/volume/docs", false},
		{"/volumeX/docs", false},
		{"/volume1/@syno-restic", false},
		{"/volume1/@syno-restic/etc", false},
		{"/volume1/@eaDir/x", false},
		{"/volume1/#recycle/x", false},
		{"/volume1/#snapshot", false},
		{"/volume1/docs/../../etc", false},
		{"/volume1/docs/../@syno-restic", false},
		{"/volume1/docs/../docs2", true},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			_, err := withPlan(t, func(p map[string]any) { p["sources"] = []string{tc.src} })
			if tc.ok && err != nil {
				t.Errorf("want ok, got %v", err)
			}
			if !tc.ok {
				var fe *FieldError
				if !errors.Is(err, ErrRefused) || !errors.As(err, &fe) || fe.Field != "sources" {
					t.Errorf("want a FieldError for sources wrapping ErrRefused, got %v", err)
				}
			}
		})
	}
}

func TestSourcesStoredClean(t *testing.T) {
	for src, want := range map[string]string{
		"/volume1/docs/":           "/volume1/docs",
		"/volume1//docs":           "/volume1/docs",
		"/volume1/x/../docs":       "/volume1/docs",
		"/volume1/@appdata/app/./": "/volume1/@appdata/app",
	} {
		b, err := withPlan(t, func(p map[string]any) { p["sources"] = []string{src} })
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if got := b.Plan.Sources[0]; got != want {
			t.Errorf("%q parsed as %q, want %q", src, got, want)
		}
	}
}

func TestPruneMaxRepackAccepted(t *testing.T) {
	for _, v := range []string{"", "500", "500k", "5G", "1t", "10M"} {
		if _, err := withPlan(t, func(p map[string]any) { p["prune_max_repack"] = v }); err != nil {
			t.Errorf("prune_max_repack %q: %v", v, err)
		}
	}
}

func TestCheckSubsetAccepted(t *testing.T) {
	for _, v := range []string{"", "5%", "2.5%", "1/10", "2G", "500k"} {
		if _, err := withPlan(t, func(p map[string]any) { p["check_subset"] = v }); err != nil {
			t.Errorf("check_subset %q: %v", v, err)
		}
	}
}

func TestCheckSecret(t *testing.T) {
	cases := []struct {
		name string
		uid  uint32
		mode os.FileMode
		ok   bool
	}{
		{"root 0600", 0, 0o600, true},
		{"root 0644", 0, 0o644, true},
		{"owner 1000", 1000, 0o600, false},
		{"mode 0664", 0, 0o664, false},
		{"mode 0602", 0, 0o602, false},
		{"mode 0620", 0, 0o620, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeOwner(t, tc.uid)
			err := CheckSecret(writeFile(t, tc.mode, "x"))
			if tc.ok && err != nil {
				t.Errorf("want ok, got %v", err)
			}
			if !tc.ok && !errors.Is(err, ErrRefused) {
				t.Errorf("want ErrRefused, got %v", err)
			}
		})
	}
}

func TestCheckSecretUnknownOwner(t *testing.T) {
	old := StatOwner
	StatOwner = func(os.FileInfo) (uint32, bool) { return 0, false }
	t.Cleanup(func() { StatOwner = old })
	if err := CheckSecret(writeFile(t, 0o600, "x")); !errors.Is(err, ErrRefused) {
		t.Errorf("want ErrRefused, got %v", err)
	}
}

func TestCheckSecretMissing(t *testing.T) {
	fakeOwner(t, 0)
	if err := CheckSecret(filepath.Join(t.TempDir(), "absent")); !errors.Is(err, ErrRefused) {
		t.Errorf("want ErrRefused, got %v", err)
	}
}
