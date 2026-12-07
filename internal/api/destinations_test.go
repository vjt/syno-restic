package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vjt/syno-restic/internal/remote"
)

const goodToken = `{"access_token":"at","token_type":"Bearer","refresh_token":"rt","expiry":"2026-12-01T00:00:00Z"}`

// newServer returns a server whose Var and Bin are temporary, Bin holding copies of the fakes.
func newServer(t *testing.T) *Server {
	t.Helper()
	s := &Server{Gate: &fakeGate{user: "alice"}, Var: t.TempDir(), Bin: t.TempDir(), Timeout: 10 * time.Second}
	for _, n := range []string{"rclone", "restic"} {
		b, err := os.ReadFile("testdata/fake-" + n)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.Bin, n), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// invoke calls the named handler directly and returns its data as JSON, or the *Error it returned.
func invoke(t *testing.T, s *Server, method string, params any) (json.RawMessage, *Error) {
	t.Helper()
	h, ok := handlers[method]
	if !ok {
		t.Fatalf("no handler %q", method)
	}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	data, err := h(context.Background(), s, raw)
	if err != nil {
		var e *Error
		if !errors.As(err, &e) {
			e = &Error{Code: 500} // what ServeCGI answers for a plain error
		}
		return nil, e
	}
	out, _ := json.Marshal(data)
	return out, nil
}

func mustOK(t *testing.T, s *Server, method string, params any) map[string]any {
	t.Helper()
	data, e := invoke(t, s, method, params)
	if e != nil {
		t.Fatalf("%s: %+v", method, e)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func mustFail(t *testing.T, s *Server, method string, params any, code int, key string) *Error {
	t.Helper()
	_, e := invoke(t, s, method, params)
	if e == nil || e.Code != code || e.Key != key {
		t.Fatalf("%s: want %d %q, got %+v", method, code, key, e)
	}
	return e
}

func sftpParams(name, auth, password string) map[string]any {
	return map[string]any{"name": name, "type": "sftp", "host": "backup.example", "port": "22", "user": "nas",
		"auth": auth, "password": password}
}

func driveParams(name, secret, token string) map[string]any {
	return map[string]any{"name": name, "type": "drive", "client_id": "cid", "client_secret": secret,
		"scope": "drive.file", "team_drive": "", "token": token}
}

func readRemote(t *testing.T, s *Server, name string) *remote.Remote {
	t.Helper()
	r, err := remote.ReadConf(filepath.Join(s.Var, "remotes", name+".conf"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func setenv(t *testing.T, kv ...string) {
	t.Helper()
	for i := 0; i < len(kv); i += 2 {
		t.Setenv(kv[i], kv[i+1])
	}
}

func TestSaveSFTPPassword(t *testing.T) {
	s := newServer(t)
	args := filepath.Join(t.TempDir(), "args")
	setenv(t, "FAKE_RCLONE_ARGS", args)
	out := mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	if out["name"] != "offsite" || out["public_key"] != "" {
		t.Fatalf("reply %v", out)
	}
	r := readRemote(t, s, "offsite")
	if r.Type != "sftp" || r.Options["pass"] != "obscured:hunter2" || r.Options["shell_type"] != "none" ||
		r.Options["host"] != "backup.example" || r.Options["user"] != "nas" || r.Options["port"] != "22" {
		t.Fatalf("remote %+v", r)
	}
	if _, ok := r.Options["key_pem"]; ok {
		t.Fatal("password auth stored a key")
	}
	got, _ := os.ReadFile(args)
	if string(got) != "obscure\n-\n" {
		t.Fatalf("rclone was run with %q: the password must come on stdin", got)
	}
	if fi, err := os.Stat(filepath.Join(s.Var, "remotes", "offsite.conf")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("conf mode: %v %v", fi, err)
	}
}

func TestSaveSFTPKeyIsKept(t *testing.T) {
	s := newServer(t)
	first := mustOK(t, s, "destinations.save", sftpParams("offsite", "key", ""))
	pub, _ := first["public_key"].(string)
	if !strings.HasPrefix(pub, "ssh-ed25519 ") {
		t.Fatalf("public_key %q", pub)
	}
	pem1 := readRemote(t, s, "offsite").Options["key_pem"]
	p := sftpParams("offsite", "key", "")
	p["host"] = "other.example"
	second := mustOK(t, s, "destinations.save", p)
	if second["public_key"] != pub || readRemote(t, s, "offsite").Options["key_pem"] != pem1 {
		t.Fatal("saving again changed the key")
	}
	if _, ok := readRemote(t, s, "offsite").Options["pass"]; ok {
		t.Fatal("key auth stored a password")
	}
}

func TestSFTPNeedsAPasswordOnCreate(t *testing.T) {
	s := newServer(t)
	mustFail(t, s, "destinations.save", sftpParams("offsite", "password", ""), 400, "password")
	mustFail(t, s, "destinations.save", sftpParams("offsite", "sorcery", ""), 400, "auth")
	if _, err := os.Stat(filepath.Join(s.Var, "remotes", "offsite.conf")); err == nil {
		t.Fatal("a refused save left a file")
	}
}

func TestSFTPEmptyPasswordKeepsTheStoredOne(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	p := sftpParams("offsite", "password", "")
	p["host"] = "other.example"
	mustOK(t, s, "destinations.save", p)
	r := readRemote(t, s, "offsite")
	if r.Options["pass"] != "obscured:hunter2" || r.Options["host"] != "other.example" {
		t.Fatalf("remote %+v", r)
	}
}

func TestListShowsNoSecret(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "key", ""))
	mustOK(t, s, "destinations.save", sftpParams("nas2", "password", "hunter2"))
	mustOK(t, s, "destinations.save", driveParams("cloud", "sekrit", goodToken))
	data, e := invoke(t, s, "destinations.list", map[string]any{})
	if e != nil {
		t.Fatal(e)
	}
	text := string(data)
	for _, bad := range []string{`"pass"`, "key_pem", "obscured", "hunter2", "sekrit", "access_token", "BEGIN"} {
		if strings.Contains(text, bad) {
			t.Fatalf("list leaks %q: %s", bad, text)
		}
	}
	var out struct {
		Destinations []struct {
			Name, Type string
			PublicKey  string `json:"public_key"`
			Options    map[string]string
			Plans      []string
		} `json:"destinations"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Destinations) != 3 || out.Destinations[0].Name != "cloud" || out.Destinations[1].Name != "nas2" {
		t.Fatalf("destinations %+v", out.Destinations)
	}
	off := out.Destinations[2]
	if off.Options["host"] != "backup.example" || off.Options["user"] != "nas" ||
		!strings.HasPrefix(off.PublicKey, "ssh-ed25519 ") || off.Plans == nil || len(off.Plans) != 0 {
		t.Fatalf("offsite %+v", off)
	}
}

func TestListWithNoRemotesDir(t *testing.T) {
	s := newServer(t)
	if data, e := invoke(t, s, "destinations.list", map[string]any{}); e != nil || string(data) != `{"destinations":[]}` {
		t.Fatalf("%s %+v", data, e)
	}
}

func TestSaveDrive(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", driveParams("cloud", "sekrit", goodToken))
	r := readRemote(t, s, "cloud")
	o := r.Options
	if r.Type != "drive" || o["client_id"] != "cid" || o["client_secret"] != "sekrit" || o["scope"] != "drive.file" ||
		o["token"] != goodToken {
		t.Fatalf("remote %+v", r)
	}
	p := driveParams("cloud", "", "")
	p["team_drive"] = "td-1"
	mustOK(t, s, "destinations.save", p)
	o = readRemote(t, s, "cloud").Options
	if o["client_secret"] != "sekrit" || o["token"] != goodToken || o["team_drive"] != "td-1" {
		t.Fatalf("empty secret and token must keep the stored ones: %+v", o)
	}
}

func TestSaveDriveAcceptsRclonesBlock(t *testing.T) {
	s := newServer(t)
	inner, _ := json.Marshal(map[string]string{"token": goodToken})
	block := "Paste the following into your remote machine --->\n" + base64.RawStdEncoding.EncodeToString(inner) +
		"\n<---End paste\n"
	mustOK(t, s, "destinations.save", driveParams("cloud", "sekrit", block))
	if readRemote(t, s, "cloud").Options["token"] != goodToken {
		t.Fatal("token not unwrapped")
	}
}

func TestSaveDriveRefusals(t *testing.T) {
	s := newServer(t)
	mustFail(t, s, "destinations.save", driveParams("cloud", "sekrit", "junk"), 400, "token_invalid")
	mustFail(t, s, "destinations.save", driveParams("cloud", "sekrit", ""), 400, "token_invalid")
	mustFail(t, s, "destinations.save", driveParams("cloud", "sekrit", `{"access_token":"a"}`), 400, "token_no_refresh")
	mustFail(t, s, "destinations.save", driveParams("cloud", "", goodToken), 400, "client_secret")
	p := driveParams("cloud", "sekrit", goodToken)
	p["scope"] = "everything"
	mustFail(t, s, "destinations.save", p, 400, "scope")
	p = driveParams("cloud", "sekrit", goodToken)
	p["team_drive"] = "a b"
	mustFail(t, s, "destinations.save", p, 400, "team_drive")
	if _, err := os.Stat(filepath.Join(s.Var, "remotes", "cloud.conf")); err == nil {
		t.Fatal("a refused save left a file")
	}
}

func TestNameAndType(t *testing.T) {
	s := newServer(t)
	mustFail(t, s, "destinations.save", sftpParams("My Drive", "password", "x"), 400, "name")
	mustFail(t, s, "destinations.save", sftpParams("../x", "password", "x"), 400, "name")
	p := sftpParams("x", "password", "x")
	p["type"] = "ftp"
	mustFail(t, s, "destinations.save", p, 400, "type")
	mustOK(t, s, "destinations.save", sftpParams("x", "password", "x"))
	mustFail(t, s, "destinations.save", driveParams("x", "sekrit", goodToken), 409, "type_changed")
	if readRemote(t, s, "x").Type != "sftp" {
		t.Fatal("a refused change rewrote the destination")
	}
}

func TestSFTPFieldErrors(t *testing.T) {
	s := newServer(t)
	for field, bad := range map[string]string{"host": "bad host", "user": "a@b", "port": "99999"} {
		p := sftpParams("x", "password", "x")
		p[field] = bad
		mustFail(t, s, "destinations.save", p, 400, field)
	}
}

func TestAuthorize(t *testing.T) {
	s := newServer(t)
	out := mustOK(t, s, "destinations.authorize", map[string]any{"client_id": "cid", "client_secret": "sekrit", "scope": "drive"})
	cmd, _ := out["command"].(string)
	parts := strings.Split(cmd, `"`)
	if len(parts) < 4 || parts[0] != "rclone authorize " || parts[1] != "drive" {
		t.Fatalf("command %q", cmd)
	}
	raw, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil || len(m) != 3 || m["client_id"] != "cid" ||
		m["client_secret"] != "sekrit" || m["scope"] != "drive" {
		t.Fatalf("blob %s: %v", raw, err)
	}
	mustFail(t, s, "destinations.authorize", map[string]any{"client_id": "", "client_secret": "s", "scope": "drive"}, 400, "client_id")
	mustFail(t, s, "destinations.authorize", map[string]any{"client_id": "c", "client_secret": "", "scope": "drive"}, 400, "client_secret")
	mustFail(t, s, "destinations.authorize", map[string]any{"client_id": "c", "client_secret": "s", "scope": "x"}, 400, "scope")
}

func TestTest(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	args := filepath.Join(t.TempDir(), "args")
	setenv(t, "FAKE_RCLONE_ARGS", args)
	mustOK(t, s, "destinations.test", map[string]any{"name": "offsite"})
	got, _ := os.ReadFile(args)
	if string(got) != "lsd\noffsite:\n--max-depth\n1\n" {
		t.Fatalf("rclone was run with %q", got)
	}
}

func TestTestFailure(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	setenv(t, "FAKE_RCLONE_EXIT", "1", "FAKE_RCLONE_STDERR", "auth failed")
	e := mustFail(t, s, "destinations.test", map[string]any{"name": "offsite"}, 502, "remote_failed")
	if !strings.Contains(e.Detail, "auth failed") {
		t.Fatalf("detail %q", e.Detail)
	}
}

func TestTestMissing(t *testing.T) {
	s := newServer(t)
	mustFail(t, s, "destinations.test", map[string]any{"name": "nope"}, 404, "")
	mustFail(t, s, "destinations.test", map[string]any{"name": "../x"}, 404, "")
}

func TestTestTimeout(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	s.Timeout = 50 * time.Millisecond
	setenv(t, "FAKE_RCLONE_SLEEP", "5")
	start := time.Now()
	mustFail(t, s, "destinations.test", map[string]any{"name": "offsite"}, 504, "timeout")
	if time.Since(start) > 3*time.Second {
		t.Fatal("the timeout did not stop the process")
	}
}

const bundleOn = `{"version":2,"plan":{"id":"docs"},"password":"pw","remote":{"name":"offsite","type":"sftp",` +
	`"options":{"host":"old.example","user":"nas","shell_type":"none","pass":"obscured:old"}}}`

func writePlan(t *testing.T, s *Server, id, body string) string {
	t.Helper()
	dir := filepath.Join(s.Var, "plans")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, id+".json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSaveRewritesThePlansOnIt(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	mustOK(t, s, "destinations.save", sftpParams("other", "password", "x"))
	docs := writePlan(t, s, "docs", bundleOn)
	photo := writePlan(t, s, "photo", strings.ReplaceAll(bundleOn, `"id":"docs"`, `"id":"photo"`))
	elsewhere := writePlan(t, s, "misc", strings.ReplaceAll(bundleOn, `"name":"offsite"`, `"name":"other"`))
	before, _ := os.ReadFile(elsewhere)

	p := sftpParams("offsite", "password", "")
	p["host"] = "new.example"
	out := mustOK(t, s, "destinations.save", p)
	changed, _ := json.Marshal(out["plans_changed"])
	if string(changed) != `["docs","photo"]` {
		t.Fatalf("plans_changed %s", changed)
	}
	for _, f := range []string{docs, photo} {
		b, _ := os.ReadFile(f)
		var got struct {
			Remote remote.Remote
			Plan   struct{ ID string }
		}
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if got.Remote.Options["host"] != "new.example" || got.Remote.Options["pass"] != "obscured:hunter2" {
			t.Fatalf("%s: remote %+v", f, got.Remote)
		}
		if got.Plan.ID == "" || !strings.Contains(string(b), `"password": "pw"`) {
			t.Fatalf("%s lost the rest of the bundle: %s", f, b)
		}
		if fi, _ := os.Stat(f); fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", f, fi.Mode())
		}
	}
	if after, _ := os.ReadFile(elsewhere); string(after) != string(before) {
		t.Fatal("a plan on another destination was rewritten")
	}
	if out := mustOK(t, s, "destinations.save", sftpParams("nobody", "key", "")); len(out["plans_changed"].([]any)) != 0 {
		t.Fatalf("plans_changed %v", out["plans_changed"])
	}
}

// A save that leaves a plan's bundle as it was neither rewrites it nor names it: its approved digest still holds, so
// the page must not say that it waits for approval.
func TestSaveLeavesUnchangedPlansAlone(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	docs := writePlan(t, s, "docs", bundleOn)
	keep := sftpParams("offsite", "password", "")
	if out := mustOK(t, s, "destinations.save", keep); len(out["plans_changed"].([]any)) != 1 {
		t.Fatalf("first save: plans_changed %v", out["plans_changed"])
	}
	before, _ := os.ReadFile(docs)
	fiBefore, err := os.Stat(docs)
	if err != nil {
		t.Fatal(err)
	}

	out := mustOK(t, s, "destinations.save", keep)
	if changed, _ := json.Marshal(out["plans_changed"]); string(changed) != `[]` {
		t.Fatalf("a save that changes nothing: plans_changed %s", changed)
	}
	after, _ := os.ReadFile(docs)
	fiAfter, err := os.Stat(docs)
	if err != nil {
		t.Fatal(err)
	}
	// WriteFileAtomic renames a new file in: the same file means that nothing was written.
	if string(after) != string(before) || !os.SameFile(fiBefore, fiAfter) {
		t.Fatal("a plan whose bundle did not change was rewritten")
	}
}

func TestListNamesThePlans(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	writePlan(t, s, "docs", bundleOn)
	out := mustOK(t, s, "destinations.list", map[string]any{})
	d := out["destinations"].([]any)[0].(map[string]any)
	if p, _ := json.Marshal(d["plans"]); string(p) != `["docs"]` {
		t.Fatalf("plans %s", p)
	}
}

func TestDelete(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	writePlan(t, s, "docs", bundleOn)
	e := mustFail(t, s, "destinations.delete", map[string]any{"name": "offsite"}, 409, "in_use")
	if e.Detail != "docs" {
		t.Fatalf("detail %q", e.Detail)
	}
	if err := os.Remove(filepath.Join(s.Var, "plans", "docs.json")); err != nil {
		t.Fatal(err)
	}
	mustOK(t, s, "destinations.delete", map[string]any{"name": "offsite"})
	if _, err := os.Stat(filepath.Join(s.Var, "remotes", "offsite.conf")); err == nil {
		t.Fatal("conf still there")
	}
	mustFail(t, s, "destinations.delete", map[string]any{"name": "offsite"}, 404, "")
}

func TestRemoteLookup(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	r, err := s.remote("offsite")
	if err != nil || r.Name != "offsite" || r.Type != "sftp" {
		t.Fatalf("%+v %v", r, err)
	}
	var e *Error
	if _, err := s.remote("nope"); !errors.As(err, &e) || e.Code != 404 {
		t.Fatalf("missing: %v", err)
	}
}

// breakPlans makes the plans path a regular file, so reading the directory fails even for root.
func breakPlans(t *testing.T, s *Server) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.Var, "plans"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteFailsClosedWhenPlansCannotBeRead(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	breakPlans(t, s)
	mustFail(t, s, "destinations.delete", map[string]any{"name": "offsite"}, 500, "")
	if _, err := os.Stat(filepath.Join(s.Var, "remotes", "offsite.conf")); err != nil {
		t.Fatalf("the destination was deleted: %v", err)
	}
}

func TestSaveFailsWhenPlansCannotBeRead(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	breakPlans(t, s)
	p := sftpParams("offsite", "password", "")
	p["host"] = "new.example"
	mustFail(t, s, "destinations.save", p, 500, "")
}

func TestNoPlansDirIsNoPlans(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	mustOK(t, s, "destinations.delete", map[string]any{"name": "offsite"})
}
