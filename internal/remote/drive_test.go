package remote

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestParseDriveToken(t *testing.T) {
	wrapped := func(s string) string {
		return "Paste the following into your remote machine --->\n" + s + "\n<---End paste\n"
	}
	inner, _ := json.Marshal(map[string]string{"token": tok, "team_drive": ""})
	block := b64(string(inner))
	// wrap the base64 at 20 columns, as a terminal would
	var lines []string
	for s := block; s != ""; {
		n := min(20, len(s))
		lines = append(lines, s[:n])
		s = s[n:]
	}
	pretty := "{\n  \"access_token\": \"a\",\n  \"token_type\": \"Bearer\",\n  \"refresh_token\": \"r\",\n  \"expiry\": \"2026-01-01T00:00:00Z\"\n}\n"

	ok := map[string]string{
		"bare":            tok,
		"bare newline":    tok + "\n",
		"bare pretty":     pretty,
		"bare wrapped":    wrapped(tok),
		"base64":          block,
		"base64 wrapped":  wrapped(block),
		"base64 in lines": strings.Join(lines, "\n") + "\n",
		"base64 raw":      strings.TrimRight(block, "="),
	}
	for name, in := range ok {
		got, err := ParseDriveToken(in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got != tok {
			t.Errorf("%s: got %q, want %q", name, got, tok)
		}
	}

	for name, in := range map[string]string{
		"cut short": "eyJ0b2tlbiI6",
		"hello":     "hello",
		"empty":     "",
		"no access": `{"refresh_token":"r"}`,
		"array":     `[1]`,
	} {
		if _, err := ParseDriveToken(in); !errors.Is(err, ErrTokenInvalid) {
			t.Errorf("%s: err = %v, want ErrTokenInvalid", name, err)
		}
	}
	if _, err := ParseDriveToken(`{"access_token":"a","token_type":"Bearer"}`); !errors.Is(err, ErrTokenNoRefresh) {
		t.Errorf("no refresh: err = %v, want ErrTokenNoRefresh", err)
	}
	if _, err := ParseDriveToken(`{"access_token":"a","refresh_token":""}`); !errors.Is(err, ErrTokenNoRefresh) {
		t.Errorf("empty refresh: err = %v, want ErrTokenNoRefresh", err)
	}
}

func TestAuthorizeCommand(t *testing.T) {
	cmd := AuthorizeCommand("id", "secret", "drive.file")
	const pre = `rclone authorize "drive" "`
	if !strings.HasPrefix(cmd, pre) || !strings.HasSuffix(cmd, `"`) {
		t.Fatalf("command = %q", cmd)
	}
	blob := strings.TrimSuffix(strings.TrimPrefix(cmd, pre), `"`)
	raw, err := base64.RawStdEncoding.DecodeString(blob)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"client_id": "id", "client_secret": "secret", "scope": "drive.file"}
	if len(got) != 3 || got["client_id"] != "id" || got["client_secret"] != "secret" || got["scope"] != "drive.file" {
		t.Errorf("blob = %v, want %v", got, want)
	}
}
