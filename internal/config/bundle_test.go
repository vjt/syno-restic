package config

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func fixture(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("testdata/bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// with parses the fixture after change edited it.
func with(t *testing.T, change func(m map[string]any)) (*Bundle, error) {
	t.Helper()
	m := fixture(t)
	change(m)
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return ParseBundle(data)
}

func sub(m map[string]any, k string) map[string]any { return m[k].(map[string]any) }

func TestParseBundleFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBundle(data)
	if err != nil {
		t.Fatalf("ParseBundle: %v", err)
	}
	if b.Plan.ID != "docs" || b.Plan.Name != "Documents" || b.Remote.Name != "offsite" || b.Password == "" {
		t.Errorf("unexpected bundle: %+v", b)
	}
	out, err := b.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "}\n") || !strings.HasPrefix(string(out), "{\n  \"version\": 2,\n") {
		t.Errorf("Marshal is not two-space indented with a final newline: %q", out)
	}
	back, err := ParseBundle(out)
	if err != nil {
		t.Fatalf("Marshal output does not parse: %v", err)
	}
	if !reflect.DeepEqual(b, back) {
		t.Errorf("round trip differs:\n%+v\n%+v", b, back)
	}
}

func TestParseBundleRefused(t *testing.T) {
	plan := func(m map[string]any) map[string]any { return sub(m, "plan") }
	cases := []struct {
		name   string
		change func(m map[string]any)
		field  string // wanted FieldError.Field, "" for a plain refusal
	}{
		{"version 3", func(m map[string]any) { m["version"] = 3 }, ""},
		{"version 1", func(m map[string]any) { m["version"] = 1 }, ""},
		{"unknown top-level field", func(m map[string]any) { m["extra"] = 1 }, ""},
		{"unknown plan field", func(m map[string]any) { plan(m)["extra"] = 1 }, ""},
		{"password empty", func(m map[string]any) { m["password"] = "" }, "password"},
		{"password newline", func(m map[string]any) { m["password"] = "a\nb" }, "password"},
		{"password too long", func(m map[string]any) { m["password"] = strings.Repeat("a", 1025) }, "password"},
		{"repository other remote", func(m map[string]any) { plan(m)["repository"] = "rclone:other:backups/nas" }, "destination"},
		{"repository connection string", func(m map[string]any) { plan(m)["repository"] = "rclone:offsite,ssh=x:backups/nas" }, "destination"},
		{"repository local", func(m map[string]any) { plan(m)["repository"] = "/volume1/backup" }, "destination"},
		{"repository empty path", func(m map[string]any) { plan(m)["repository"] = "rclone:offsite:" }, "path"},
		{"repository path too long", func(m map[string]any) { plan(m)["repository"] = "rclone:offsite:" + strings.Repeat("a", 256) }, "path"},
		{"repository path control", func(m map[string]any) { plan(m)["repository"] = "rclone:offsite:a\tb" }, "path"},
		{"remote local", func(m map[string]any) { sub(m, "remote")["type"] = "local" }, "destination"},
		{"remote option not allowed", func(m map[string]any) { sub(sub(m, "remote"), "options")["cmd"] = "x" }, "destination"},
		{"source /etc", func(m map[string]any) { plan(m)["sources"] = []string{"/etc"} }, "sources"},
		{"name empty", func(m map[string]any) { plan(m)["name"] = "" }, "name"},
		{"id bad", func(m map[string]any) { plan(m)["id"] = "../x" }, "id"},
		{"prune_max_repack injection", func(m map[string]any) { plan(m)["prune_max_repack"] = "50G; reboot" }, "prune_max_repack"},
		{"retention all zero", func(m map[string]any) {
			plan(m)["retention"] = map[string]any{"daily": 0, "weekly": 0, "monthly": 0, "yearly": 0, "keep_all": false}
		}, "retention"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := with(t, tc.change)
			if !errors.Is(err, ErrRefused) {
				t.Fatalf("want ErrRefused, got %v", err)
			}
			var fe *FieldError
			if errors.As(err, &fe) != (tc.field != "") || (fe != nil && fe.Field != tc.field) {
				t.Errorf("want field %q, got %+v", tc.field, fe)
			}
		})
	}
}

func TestParseBundleStrictJSON(t *testing.T) {
	data, err := os.ReadFile("testdata/bundle.json")
	if err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]string{
		"trailing object": string(data) + "{}",
		"trailing junk":   string(data) + "x",
		"truncated":       string(data)[:len(data)/2],
		"empty":           "",
	} {
		if _, err := ParseBundle([]byte(in)); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: want ErrRefused, got %v", name, err)
		}
	}
}

func TestParseBundleCheckSubset(t *testing.T) {
	for _, v := range []string{"5%", "1/10", "2G"} {
		if _, err := with(t, func(m map[string]any) { sub(m, "plan")["check_subset"] = v }); err != nil {
			t.Errorf("check_subset %q: %v", v, err)
		}
	}
}

func TestDigest(t *testing.T) {
	if got, want := Digest([]byte("abc")), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; got != want {
		t.Errorf("Digest = %s, want %s", got, want)
	}
}

func TestValidPlanID(t *testing.T) {
	for id, want := range map[string]bool{"docs": true, "photo-2": true, "../x": false, "": false, "A": false, strings.Repeat("a", 33): false} {
		if got := ValidPlanID(id); got != want {
			t.Errorf("ValidPlanID(%q) = %v, want %v", id, got, want)
		}
	}
}
