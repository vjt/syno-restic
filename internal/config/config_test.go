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
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// planJSON is a valid plan plus extra members; the default retention is dropped when extra sets its own.
func planJSON(extra string) string {
	ret := `,"retention":{"daily":7}`
	if strings.Contains(extra, `"retention"`) {
		ret = ""
	}
	return `{"version":1,"plans":[{"id":"docs","name":"Documents","repository":"r","sources":["/volume1/docs"]` + ret + extra + `}]}`
}

func TestLoadValid(t *testing.T) {
	fakeOwner(t, 0)
	data, err := os.ReadFile("testdata/valid.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Load(writeFile(t, 0o600, string(data)))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	p, err := c.Plan("docs")
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if p.Repository != "rclone:remote:docs" || len(p.Sources) != 2 || p.Excludes[0] != "*.tmp" ||
		p.Retention.Daily != 7 || p.Retention.Monthly != -1 || p.UploadLimitKiB != 1024 ||
		p.PruneMaxRepack != "10G" || !p.DSMConfig || p.Postgres || p.CheckSubset != "5%" {
		t.Errorf("unexpected plan: %+v", p)
	}
	if _, err := c.Plan("photos-2"); err != nil {
		t.Errorf("Plan photos-2: %v", err)
	}
	if _, err := c.Plan("nope"); !errors.Is(err, ErrRefused) {
		t.Errorf("unknown plan: want ErrRefused, got %v", err)
	}
}

func TestLoadRefused(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"version 2", `{"version":2,"plans":[]}`, "version"},
		{"version missing", `{"plans":[]}`, "version"},
		{"syntax error", `{"version":`, ""},
		{"trailing data", `{"version":1,"plans":[]} {}`, ""},
		{"unknown field", planJSON(`,"bogus":1`), "bogus"},
		{"id uppercase", strings.Replace(planJSON(""), `"docs"`, `"Docs"`, 1), "Docs"},
		{"id empty", strings.Replace(planJSON(""), `"docs"`, `""`, 1), "id"},
		{"id slash", strings.Replace(planJSON(""), `"docs"`, `"a/b"`, 1), "a/b"},
		{"id too long", strings.Replace(planJSON(""), `"docs"`, `"`+strings.Repeat("a", 33)+`"`, 1), "id"},
		{"empty repository", strings.Replace(planJSON(""), `"r"`, `""`, 1), "repository"},
		{"no sources", `{"version":1,"plans":[{"id":"docs","name":"Documents","repository":"r","sources":[]}]}`, "sources"},
		{"empty source", strings.Replace(planJSON(""), `"/volume1/docs"`, `""`, 1), "source"},
		{"relative source", strings.Replace(planJSON(""), `/volume1/docs`, `volume1/docs`, 1), "volume1/docs"},
		{"empty exclude", planJSON(`,"excludes":["a",""]`), "exclude"},
		{"negative upload limit", planJSON(`,"upload_limit_kib":-1`), "upload_limit_kib"},
		{"retention below -1", planJSON(`,"retention":{"daily":-2}`), "daily"},
		{"all-zero retention", planJSON(`,"retention":{}`), "keep_all"},
		{"bad max repack", planJSON(`,"prune_max_repack":"5 gigs"`), "prune_max_repack"},
		{"max repack sign", planJSON(`,"prune_max_repack":"-5G"`), "prune_max_repack"},
		{"keep_all with count", planJSON(`,"retention":{"keep_all":true,"daily":3}`), "keep_all"},
		{"duplicate ids", `{"version":1,"plans":[` +
			`{"id":"docs","name":"Documents","repository":"r","sources":["/volume1/docs"]},` +
			`{"id":"docs","name":"Documents","repository":"r","sources":["/volume1/docs"]}]}`, "docs"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fakeOwner(t, 0)
			_, err := Load(writeFile(t, 0o600, tc.body))
			if !errors.Is(err, ErrRefused) {
				t.Fatalf("want ErrRefused, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not name %q", err, tc.want)
			}
		})
	}
}

func TestLoadKeepAllAlone(t *testing.T) {
	fakeOwner(t, 0)
	if _, err := Load(writeFile(t, 0o600, planJSON(`,"retention":{"keep_all":true}`))); err != nil {
		t.Errorf("keep_all alone must be valid: %v", err)
	}
}

func TestLoadUnknownFieldFixture(t *testing.T) {
	fakeOwner(t, 0)
	data, err := os.ReadFile("testdata/unknown_field.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(writeFile(t, 0o600, string(data))); !errors.Is(err, ErrRefused) {
		t.Errorf("want ErrRefused, got %v", err)
	}
}

func TestLoadMissingFile(t *testing.T) {
	fakeOwner(t, 0)
	_, err := Load(filepath.Join(t.TempDir(), "absent.json"))
	if !errors.Is(err, ErrRefused) {
		t.Errorf("want ErrRefused, got %v", err)
	}
}

func TestLoadNotRootOwned(t *testing.T) {
	fakeOwner(t, 1000)
	_, err := Load(writeFile(t, 0o600, planJSON("")))
	if !errors.Is(err, ErrRefused) {
		t.Errorf("want ErrRefused, got %v", err)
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
			fakeOwner(t, 0)
			body := strings.Replace(planJSON(""), `/volume1/docs`, tc.src, 1)
			_, err := Load(writeFile(t, 0o600, body))
			if tc.ok && err != nil {
				t.Errorf("want ok, got %v", err)
			}
			if !tc.ok {
				if !errors.Is(err, ErrRefused) {
					t.Errorf("want ErrRefused, got %v", err)
				} else if !strings.Contains(err.Error(), "source") {
					t.Errorf("error %q does not name the source field", err)
				}
			}
		})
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

func TestPruneMaxRepackAccepted(t *testing.T) {
	fakeOwner(t, 0)
	for _, v := range []string{"", "500", "500k", "5G", "1t", "10M"} {
		if _, err := Load(writeFile(t, 0o600, planJSON(`,"prune_max_repack":"`+v+`"`))); err != nil {
			t.Errorf("prune_max_repack %q: %v", v, err)
		}
	}
}

func TestSourcesStoredClean(t *testing.T) {
	fakeOwner(t, 0)
	for src, want := range map[string]string{
		"/volume1/docs/":           "/volume1/docs",
		"/volume1//docs":           "/volume1/docs",
		"/volume1/x/../docs":       "/volume1/docs",
		"/volume1/@appdata/app/./": "/volume1/@appdata/app",
	} {
		body := strings.Replace(planJSON(""), `/volume1/docs`, src, 1)
		c, err := Load(writeFile(t, 0o600, body))
		if err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if got := c.Plans[0].Sources[0]; got != want {
			t.Errorf("%q loaded as %q, want %q", src, got, want)
		}
	}
}

func TestPlanFormRules(t *testing.T) {
	fakeOwner(t, 0)
	cases := []struct {
		name, extra, field string
	}{
		{"name empty", `,"name":""`, "name"},
		{"name control", `,"name":"a\nb"`, "name"},
		{"name too long", `,"name":"` + strings.Repeat("a", 65) + `"`, "name"},
		{"max repack injection", `,"prune_max_repack":"50G; reboot"`, "prune_max_repack"},
		{"check subset junk", `,"check_subset":"all"`, "check_subset"},
		{"source control", `,"sources":["/volume1/docs\u0001"]`, "sources"},
		{"exclude control", `,"excludes":["a\nb"]`, "excludes"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// a repeated member overrides the earlier one in encoding/json
			body := planJSON(tc.extra)
			_, err := Load(writeFile(t, 0o600, body))
			var fe *FieldError
			if !errors.Is(err, ErrRefused) || !errors.As(err, &fe) || fe.Field != tc.field {
				t.Fatalf("want a FieldError for %q wrapping ErrRefused, got %v", tc.field, err)
			}
		})
	}
}

func TestCheckSubsetAccepted(t *testing.T) {
	fakeOwner(t, 0)
	for _, v := range []string{"", "5%", "2.5%", "1/10", "2G", "500k"} {
		if _, err := Load(writeFile(t, 0o600, planJSON(`,"check_subset":"`+v+`"`))); err != nil {
			t.Errorf("check_subset %q: %v", v, err)
		}
	}
}
