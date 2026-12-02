package remote

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const tok = `{"access_token":"a","token_type":"Bearer","refresh_token":"r","expiry":"2026-01-01T00:00:00Z"}`

func sftpRemote() *Remote {
	return &Remote{Name: "offsite", Type: "sftp", Options: map[string]string{
		"host": "backup.example", "port": "22", "user": "nas", "shell_type": "none",
		"key_pem": `-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n`,
	}}
}

func driveRemote() *Remote {
	return &Remote{Name: "gdrive", Type: "drive", Options: map[string]string{
		"client_id": "id", "client_secret": "secret", "scope": "drive.file", "token": tok,
		"team_drive": "", "root_folder_id": "abc_-1", "md5sum_command": "x",
	}}
}

func with(r *Remote, k, v string) *Remote {
	c := &Remote{Name: r.Name, Type: r.Type, Options: map[string]string{}}
	for a, b := range r.Options {
		c.Options[a] = b
	}
	if v == "\x00" {
		delete(c.Options, k)
	} else {
		c.Options[k] = v
	}
	return c
}

func TestValidate(t *testing.T) {
	d, s := driveRemote(), sftpRemote()
	d = with(d, "md5sum_command", "\x00")
	cases := []struct {
		name string
		r    *Remote
		want string // substring of the error; "" = ok
	}{
		{"sftp ok", s, ""},
		{"drive ok", d, ""},
		{"sftp pass only", with(with(s, "key_pem", "\x00"), "pass", "obscured"), ""},
		{"type local", &Remote{Name: "x", Type: "local", Options: map[string]string{}}, "type"},
		{"sftp ssh", with(s, "ssh", "ssh -o x"), "ssh"},
		{"sftp key_file", with(s, "key_file", "/root/k"), "key_file"},
		{"sftp known_hosts_file", with(s, "known_hosts_file", "/x"), "known_hosts_file"},
		{"sftp server_command", with(s, "server_command", "sh"), "server_command"},
		{"sftp no auth", with(s, "key_pem", "\x00"), "pass"},
		{"sftp shell unix", with(s, "shell_type", "unix"), "shell_type"},
		{"sftp no shell", with(s, "shell_type", "\x00"), "shell_type"},
		{"sftp bad host", with(s, "host", "a b"), "host"},
		{"sftp no host", with(s, "host", "\x00"), "host"},
		{"sftp port 0", with(s, "port", "0"), "port"},
		{"sftp port big", with(s, "port", "65536"), "port"},
		{"sftp port text", with(s, "port", "ssh"), "port"},
		{"sftp user colon", with(s, "user", "a:b"), "user"},
		{"sftp user empty", with(s, "user", ""), "user"},
		{"sftp user long", with(s, "user", strings.Repeat("a", 65)), "user"},
		{"drive scope readonly", with(d, "scope", "drive.readonly"), "scope"},
		{"drive scope full", with(d, "scope", "drive"), ""},
		{"drive token no refresh", with(d, "token", `{"access_token":"a"}`), "token"},
		{"drive token garbage", with(d, "token", "nope"), "token"},
		{"drive no secret", with(d, "client_secret", ""), "client_secret"},
		{"drive no id", with(d, "client_id", "\x00"), "client_id"},
		{"drive team_drive bad", with(d, "team_drive", "a/b"), "team_drive"},
		{"drive root_folder_id bad", with(d, "root_folder_id", "a b"), "root_folder_id"},
		{"newline value", with(s, "user", "a\nb"), "user"},
		{"cr value", with(s, "host", "a\rb"), "host"},
		{"value too long", with(s, "pass", strings.Repeat("a", 16*1024+1)), "pass"},
		{"name with space", &Remote{Name: "My Drive", Type: d.Type, Options: d.Options}, "name"},
		{"name empty", &Remote{Name: "", Type: d.Type, Options: d.Options}, "name"},
		{"name too long", &Remote{Name: strings.Repeat("a", 33), Type: d.Type, Options: d.Options}, "name"},
		{"name leading dash", &Remote{Name: "-x", Type: d.Type, Options: d.Options}, "name"},
		{"name trailing dash", &Remote{Name: "x-", Type: d.Type, Options: d.Options}, "name"},
		{"name one char", &Remote{Name: "a", Type: d.Type, Options: d.Options}, ""},
		{"name inner dash", &Remote{Name: "a-b", Type: d.Type, Options: d.Options}, ""},
		{"name 32 chars", &Remote{Name: strings.Repeat("a", 32), Type: d.Type, Options: d.Options}, ""},
		{"name upper", &Remote{Name: "Off", Type: d.Type, Options: d.Options}, "name"},
	}
	for _, c := range cases {
		err := c.r.Validate()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && err == nil:
			t.Errorf("%s: no error, want one naming %q", c.name, c.want)
		case c.want != "" && !strings.Contains(err.Error(), c.want):
			t.Errorf("%s: error %q does not name %q", c.name, err, c.want)
		}
	}
}

func TestApproved(t *testing.T) {
	r := driveRemote()
	a := r.Approved()
	if _, ok := a.Options["md5sum_command"]; ok {
		t.Error("md5sum_command kept")
	}
	if a.Options["root_folder_id"] != "abc_-1" {
		t.Error("root_folder_id dropped")
	}
	if _, ok := r.Options["md5sum_command"]; !ok {
		t.Error("Approved changed the receiver")
	}
	a.Options["scope"] = "x"
	if r.Options["scope"] != "drive.file" {
		t.Error("Approved shares the map with the receiver")
	}
	if a.Name != r.Name || a.Type != r.Type {
		t.Error("name or type lost")
	}
}

func TestPublic(t *testing.T) {
	p := driveRemote().Public()
	want := map[string]string{"client_id": "id", "scope": "drive.file", "team_drive": ""}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("drive public = %v, want %v", p, want)
	}
	p = sftpRemote().Public()
	want = map[string]string{"host": "backup.example", "port": "22", "user": "nas"}
	if !reflect.DeepEqual(p, want) {
		t.Errorf("sftp public = %v, want %v", p, want)
	}
}

func TestJSONShape(t *testing.T) {
	b, _ := json.Marshal(&Remote{Name: "a", Type: "sftp", Options: map[string]string{"host": "h"}})
	if string(b) != `{"name":"a","type":"sftp","options":{"host":"h"}}` {
		t.Errorf("json = %s", b)
	}
}

func TestWriteReadConfRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "offsite.conf")
	r := driveRemote()
	r.Name = "gdrive"
	if err := WriteConf(p, r); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", st.Mode().Perm())
	}
	got, err := ReadConf(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, r) {
		t.Errorf("round trip: got %+v, want %+v", got, r)
	}
}

func TestConfFormat(t *testing.T) {
	b, err := sftpRemote().Conf()
	if err != nil {
		t.Fatal(err)
	}
	want := "[offsite]\n" +
		"host = backup.example\n" +
		`key_pem = -----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n` + "\n" +
		"port = 22\nshell_type = none\ntype = sftp\nuser = nas\n"
	if string(b) != want {
		t.Errorf("conf =\n%s\nwant\n%s", b, want)
	}
}

func TestConfRefusesLineBreaks(t *testing.T) {
	for _, k := range []string{"pass", "host"} {
		for _, v := range []string{"a\nb", "a\rb"} {
			r := with(sftpRemote(), k, v)
			if _, err := r.Conf(); err == nil {
				t.Errorf("%s=%q accepted", k, v)
			}
			p := filepath.Join(t.TempDir(), "x.conf")
			if err := WriteConf(p, r); err == nil {
				t.Errorf("WriteConf %s=%q accepted", k, v)
			}
			if _, err := os.Stat(p); err == nil {
				t.Errorf("WriteConf left a file for %s=%q", k, v)
			}
		}
	}
}

func TestReadConfKeepsUnknownKeys(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.conf")
	os.WriteFile(p, []byte("# c\n[offsite]\ntype = sftp\nhost = h\nsome_new_key = v = w\n\n"), 0o600)
	r, err := ReadConf(p)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "offsite" || r.Type != "sftp" || r.Options["host"] != "h" || r.Options["some_new_key"] != "v = w" {
		t.Errorf("got %+v", r)
	}
	if _, ok := r.Options["type"]; ok {
		t.Error("type kept in options")
	}
}

func TestReadConfErrors(t *testing.T) {
	for name, content := range map[string]string{
		"two sections": "[a]\ntype = sftp\n[b]\ntype = sftp\n",
		"none":         "# nothing\n",
		"key first":    "type = sftp\n[a]\n",
		"no equals":    "[a]\nnonsense\n",
	} {
		p := filepath.Join(t.TempDir(), "x.conf")
		os.WriteFile(p, []byte(content), 0o600)
		if _, err := ReadConf(p); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := ReadConf(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing file: no error")
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{"offsite": true, "a": true, "my-drive2": true, "My Drive": false, "": false,
		"-a": false, "a-": false, "../x": false, strings.Repeat("a", 33): false} {
		if got := ValidName(name); got != want {
			t.Errorf("ValidName(%q) = %v", name, got)
		}
	}
}
