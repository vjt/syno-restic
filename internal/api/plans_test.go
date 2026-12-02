package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

// planSetup returns a server with an sftp destination called offsite, authenticated by key.
func planSetup(t *testing.T) *Server {
	t.Helper()
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "key", ""))
	return s
}

func savePlan(create bool, id string) map[string]any {
	return map[string]any{
		"create": create,
		"plan": map[string]any{
			"id": id, "name": "Documents", "sources": []string{"/volume1/docs/"}, "excludes": []string{"*.tmp"},
			"retention":        map[string]any{"daily": 7, "weekly": 4, "monthly": -1, "yearly": 0, "keep_all": false},
			"upload_limit_kib": 0, "prune_max_repack": "50G", "dsm_config": true, "postgres": false, "check_subset": "",
		},
		"destination": "offsite", "path": "backups/nas", "password": "correct horse",
	}
}

func planFilePath(s *Server, id string) string { return filepath.Join(s.Var, "plans", id+".json") }

func readBundle(t *testing.T, s *Server, id string) (*config.Bundle, []byte) {
	t.Helper()
	b, err := os.ReadFile(planFilePath(s, id))
	if err != nil {
		t.Fatal(err)
	}
	bun, err := config.ParseBundle(b)
	if err != nil {
		t.Fatal(err)
	}
	return bun, b
}

func TestPlansSaveCreate(t *testing.T) {
	s := planSetup(t)
	out := mustOK(t, s, "plans.save", savePlan(true, "docs"))
	bun, raw := readBundle(t, s, "docs")
	fi, err := os.Stat(planFilePath(s, "docs"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode: %v %v", fi, err)
	}
	if out["sha256"] != config.Digest(raw) {
		t.Fatalf("sha256 %v, digest of the file %s", out["sha256"], config.Digest(raw))
	}
	if bun.Plan.Repository != "rclone:offsite:backups/nas" || bun.Password != "correct horse" || bun.Remote.Name != "offsite" {
		t.Fatalf("bundle %+v", bun)
	}
	if bun.Plan.Sources[0] != "/volume1/docs" {
		t.Fatalf("staged what was not validated: %q", bun.Plan.Sources)
	}
	if again, _ := bun.Marshal(); !bytes.Equal(again, raw) {
		t.Fatal("the file is not the Marshal of the parsed bundle")
	}
	mustFail(t, s, "plans.save", savePlan(true, "docs"), 409, "exists")
}

func TestPlansSaveUpdate(t *testing.T) {
	s := planSetup(t)
	mustFail(t, s, "plans.save", savePlan(false, "docs"), 404, "")
	first := mustOK(t, s, "plans.save", savePlan(true, "docs"))

	p := savePlan(false, "docs")
	p["destination"], p["path"], p["password"] = "", "", ""
	p["plan"].(map[string]any)["excludes"] = []string{"*.tmp", "*.bak"}
	second := mustOK(t, s, "plans.save", p)
	bun, _ := readBundle(t, s, "docs")
	if bun.Plan.Repository != "rclone:offsite:backups/nas" || bun.Password != "correct horse" {
		t.Fatalf("stored values lost: %+v", bun)
	}
	if len(bun.Plan.Excludes) != 2 || first["sha256"] == second["sha256"] {
		t.Fatalf("excludes %v, digests %v %v", bun.Plan.Excludes, first["sha256"], second["sha256"])
	}

	p = savePlan(false, "docs")
	p["destination"], p["password"] = "", ""
	p["path"] = "elsewhere"
	mustFail(t, s, "plans.save", p, 400, "password")
	p["password"] = "new one"
	mustOK(t, s, "plans.save", p)
	bun, _ = readBundle(t, s, "docs")
	if bun.Plan.Repository != "rclone:offsite:elsewhere" || bun.Password != "new one" {
		t.Fatalf("%+v", bun)
	}
}

func TestPlansSaveRefusals(t *testing.T) {
	s := planSetup(t)
	p := savePlan(true, "docs")
	p["plan"].(map[string]any)["sources"] = []string{"/etc"}
	e := mustFail(t, s, "plans.save", p, 400, "sources")
	if strings.Contains(e.Detail, "correct horse") {
		t.Fatal("the password is in the detail")
	}
	p = savePlan(true, "docs")
	p["destination"] = "nowhere"
	mustFail(t, s, "plans.save", p, 404, "")
	p = savePlan(true, "docs")
	p["password"] = ""
	mustFail(t, s, "plans.save", p, 400, "password")
	mustFail(t, s, "plans.save", savePlan(true, "../x"), 400, "id")
	p = savePlan(true, "docs")
	p["path"] = ""
	mustFail(t, s, "plans.save", p, 400, "path")
	if _, err := os.Stat(planFilePath(s, "docs")); !os.IsNotExist(err) {
		t.Fatal("a refused save left a file")
	}
}

func TestPlansList(t *testing.T) {
	s := planSetup(t)
	if out := mustOK(t, s, "plans.list", map[string]any{}); string(mustJSON(t, out["plans"])) != "[]" {
		t.Fatalf("empty list: %v", out)
	}
	saved := mustOK(t, s, "plans.save", savePlan(true, "docs"))
	data, e := invoke(t, s, "plans.list", map[string]any{})
	if e != nil {
		t.Fatal(e)
	}
	for _, secret := range []string{"correct horse", "key_pem", "PRIVATE KEY", "password"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("list shows %q: %s", secret, data)
		}
	}
	var got struct {
		Plans []struct {
			Plan        config.Plan `json:"plan"`
			Destination string      `json:"destination"`
			Path        string      `json:"path"`
			SHA256      string      `json:"sha256"`
		} `json:"plans"`
	}
	if err := json.Unmarshal(data, &got); err != nil || len(got.Plans) != 1 {
		t.Fatalf("%v %s", err, data)
	}
	p := got.Plans[0]
	if p.Plan.ID != "docs" || p.Destination != "offsite" || p.Path != "backups/nas" || p.SHA256 != saved["sha256"] {
		t.Fatalf("%+v", p)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPlansFollowTheirDestination(t *testing.T) {
	s := planSetup(t)
	before := mustOK(t, s, "plans.save", savePlan(true, "docs"))["sha256"]
	save := sftpParams("offsite", "key", "")
	save["host"] = "other.example"
	out := mustOK(t, s, "destinations.save", save)
	if got := string(mustJSON(t, out["plans_changed"])); got != `["docs"]` {
		t.Fatalf("plans_changed %s", got)
	}
	list := mustOK(t, s, "plans.list", map[string]any{})["plans"].([]any)
	if after := list[0].(map[string]any)["sha256"]; after == before {
		t.Fatal("the plan's digest did not change with its destination")
	}
	e := mustFail(t, s, "destinations.delete", map[string]any{"name": "offsite"}, 409, "in_use")
	if e.Detail != "docs" {
		t.Fatalf("detail %q", e.Detail)
	}
}

func TestPlansDelete(t *testing.T) {
	s := planSetup(t)
	mustOK(t, s, "plans.save", savePlan(true, "docs"))
	mustOK(t, s, "plans.delete", map[string]any{"id": "docs"})
	if _, err := os.Stat(planFilePath(s, "docs")); !os.IsNotExist(err) {
		t.Fatal("file still there")
	}
	mustFail(t, s, "plans.delete", map[string]any{"id": "docs"}, 404, "")
	mustFail(t, s, "plans.delete", map[string]any{"id": "../docs"}, 404, "")
	mustOK(t, s, "destinations.delete", map[string]any{"name": "offsite"})
}

func TestPackagesList(t *testing.T) {
	s := newServer(t)
	s.PackagesDir = t.TempDir()
	link := func(pkg, dir, target string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(s.PackagesDir, pkg), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(s.PackagesDir, pkg, dir)); err != nil {
			t.Fatal(err)
		}
	}
	link("app", "etc", "/volume1/@appconf/app")
	link("app", "home", "/volume1/@apphome/app")
	link("app", "var", "/tmp/x")
	link("other", "var", "/tmp/x")
	link("syno-restic", "var", "/volume1/@appdata/syno-restic")
	link("zeta", "var", "/volume2/@appdata/zeta")
	if err := os.MkdirAll(filepath.Join(s.PackagesDir, "bare"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, e := invoke(t, s, "packages.list", map[string]any{})
	if e != nil {
		t.Fatal(e)
	}
	want := `{"packages":[{"name":"app","dirs":["/volume1/@appconf/app","/volume1/@apphome/app"]},` +
		`{"name":"zeta","dirs":["/volume2/@appdata/zeta"]}]}`
	if string(data) != want {
		t.Fatalf("got %s", data)
	}
	s.PackagesDir = filepath.Join(t.TempDir(), "missing")
	if data, _ := invoke(t, s, "packages.list", map[string]any{}); string(data) != `{"packages":[]}` {
		t.Fatalf("missing dir: %s", data)
	}
}

func kitText(t *testing.T, s *Server, params map[string]any) (string, string) {
	t.Helper()
	out := mustOK(t, s, "kit", params)
	return out["filename"].(string), out["text"].(string)
}

func TestKitSaved(t *testing.T) {
	s := planSetup(t)
	mustFail(t, s, "kit", map[string]any{"id": "docs"}, 404, "")
	mustOK(t, s, "plans.save", savePlan(true, "docs"))
	name, text := kitText(t, s, map[string]any{"id": "docs"})
	if name != "syno-restic-recovery-docs.txt" {
		t.Fatalf("filename %q", name)
	}
	for _, want := range []string{"Repository: rclone:offsite:backups/nas", "Password: correct horse", "[offsite]", "key_pem = ",
		"RCLONE_CONFIG=rclone.conf restic -r rclone:offsite:backups/nas snapshots",
		"RCLONE_CONFIG=rclone.conf restic -r rclone:offsite:backups/nas restore latest --target ./restored"} {
		if !strings.Contains(text, want) {
			t.Errorf("kit lacks %q", want)
		}
	}
	if strings.Index(text, "Password: ") > strings.Index(text, "----- rclone.conf -----") {
		t.Error("the password must come before the rclone.conf block")
	}
}

func TestKitDraft(t *testing.T) {
	s := planSetup(t)
	// Nothing in plans/: a draft is built from its own parameters, with no sources and no validation of the plan.
	_, text := kitText(t, s, map[string]any{"id": "new", "name": "", "destination": "offsite", "path": "backups/new",
		"password": "pw one"})
	for _, want := range []string{"Repository: rclone:offsite:backups/new", "Password: pw one", "[offsite]", "key_pem = ",
		"RCLONE_CONFIG=rclone.conf restic -r rclone:offsite:backups/new snapshots",
		"RCLONE_CONFIG=rclone.conf restic -r rclone:offsite:backups/new restore latest --target ./restored"} {
		if !strings.Contains(text, want) {
			t.Errorf("kit lacks %q", want)
		}
	}
	mustFail(t, s, "kit", map[string]any{"id": "new", "destination": "nowhere", "path": "p", "password": "x"}, 404, "")
	mustFail(t, s, "kit", map[string]any{"id": "new", "destination": "offsite", "path": "p", "password": "a\nb"}, 400, "password")
	mustFail(t, s, "kit", map[string]any{"id": "../new", "destination": "offsite", "path": "p", "password": "x"}, 400, "id")
}
