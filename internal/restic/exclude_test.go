package restic

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

// Vectors from restic 0.20.0's internal/filter tests: the port must agree with restic.
func TestMatchAsRestic(t *testing.T) {
	for _, tc := range []struct {
		pattern, path string
		want          bool
	}{
		{"*.go", "/foo/bar/test.go", true},
		{"*.c", "/foo/bar/test.go", false},
		{"**", "/foo/bar/test.go", true},
		{"/bar*", "/foo/bar/test.go", false},
		{"bar/*", "/foo/bar/test.go", true},
		{"bar", "/foo/bar", true},
		{"/foo/bar/", "/foo/bar", true},
		{"/foo/bar", "/foo/baz", false},
		{"/foo///bar", "/foo/bar", true},
		{"/foo/../bar", "/bar", true},
		{"/foo", "/foo/baz", true},
		{"/foo/*", "/foo", false},
		{"bar", "/foo/bar/baz", true},
		{"/foo/*test.*", "/foo/bar/test.go", false},
		{"/*/*/baz/test.*", "/foo/bar/baz/test.go", true},
		{"tesT.*", "/foo/bar/test.go", false},
		{"foo/**/bar/*.go", "/home/user/foo/work/special/project/bar/test.go", true},
		{"foo/**/bar/*.go", "/home/user/foo/test.c", false},
		{"foo/**/bar/**/x", "/home/user/foo/blaaa/blaz/bar/shared/work/x", true},
		{"user/**/important*", "/home/user/work/x/y/hidden/x", false},
	} {
		got, err := match(preparePattern(tc.pattern), splitPath(tc.path))
		if err != nil || got != tc.want {
			t.Errorf("match(%q, %q) = %v, %v; want %v", tc.pattern, tc.path, got, err, tc.want)
		}
	}
}

func TestListAsRestic(t *testing.T) {
	for _, tc := range []struct {
		patterns []string
		path     string
		want     bool
	}{
		{[]string{"*.go", "!secret.go"}, "/foo/bar/main.go", true},
		{[]string{"*.go", "!secret.go"}, "/foo/bar/secret.go", false},
		{[]string{"!secret.go", "*.go"}, "/foo/bar/secret.go", true},
		{[]string{"/foo/*", "!/foo/bar"}, "/foo/bar", false},
		{[]string{"/foo/*", "!/foo/bar"}, "/foo/baz", true},
		{[]string{"*.c"}, "/foo/bar/test.go", false},
	} {
		var ps []pattern
		for _, p := range tc.patterns {
			ps = append(ps, preparePattern(p))
		}
		got, err := list(ps, tc.path)
		if err != nil || got != tc.want {
			t.Errorf("list(%q, %q) = %v, %v; want %v", tc.patterns, tc.path, got, err, tc.want)
		}
	}
}

func TestExcluderFixedAndPlan(t *testing.T) {
	e := NewExcluder(&config.Plan{Excludes: []string{"*.tmp", "/volume1/share/skip", "[bad"}})
	for path, want := range map[string]bool{
		"/volume1/share/@eaDir":                    true,
		"/volume1/share/a/b/#recycle":              true,
		"/volume1/share/#snapshot":                 true,
		"/volume1/share/x/@tmp":                    true,
		"/volume2/@appdata/syno-restic":            true,
		"/volume2/@appdata/syno-restic-other":      false,
		"/volume1/share/a/f.tmp":                   true,
		"/volume1/share/skip":                      true,
		"/volume1/share/skipped":                   false,
		"/volume1/share/a/eaDir":                   false,
		"/volume1/share/a/b":                       false,
		"/volume1/@appconf/syno-restic/etc/x.json": true,
	} {
		if got := e.Excluded(path); got != want {
			t.Errorf("Excluded(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestCacheTagged(t *testing.T) {
	dir := t.TempDir()
	tagged := map[string]string{
		"good":  cacheSignature + "\n# a cache\n",
		"bad":   "Signature: 0000",
		"short": "Signa",
	}
	for name, body := range tagged {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, cacheTag), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "none"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"good": true, "bad": false, "short": false, "none": false} {
		if got := CacheTagged(filepath.Join(dir, name)); got != want {
			t.Errorf("CacheTagged(%s) = %v, want %v", name, got, want)
		}
	}
}
