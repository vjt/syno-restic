package remote

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	// ErrTokenInvalid: the pasted text is not a Drive token.
	ErrTokenInvalid = errors.New("not a drive token")
	// ErrTokenNoRefresh: a token without refresh_token would stop working within the hour.
	ErrTokenNoRefresh = errors.New("token has no refresh_token")
)

var folderRE = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)

func checkDrive(r *Remote) error {
	o := r.Options
	for _, k := range []string{"client_id", "client_secret"} {
		if o[k] == "" {
			return fmt.Errorf("option %q is empty", k)
		}
	}
	if o["scope"] != "drive.file" && o["scope"] != "drive" {
		return fmt.Errorf("option %q: want drive.file or drive", "scope")
	}
	for _, k := range []string{"team_drive", "root_folder_id"} {
		if !folderRE.MatchString(o[k]) {
			return fmt.Errorf("option %q: want only A-Z a-z 0-9 _ -", k)
		}
	}
	if err := checkToken(o["token"]); err != nil {
		return fmt.Errorf("option %q: %w", "token", err)
	}
	return nil
}

// checkToken wants a JSON object with non-empty access_token and refresh_token.
func checkToken(s string) error {
	var t struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	if json.Unmarshal([]byte(s), &t) != nil || t.Access == "" {
		return ErrTokenInvalid
	}
	if t.Refresh == "" {
		return ErrTokenNoRefresh
	}
	return nil
}

const (
	pasteBegin = "Paste the following into your remote machine --->"
	pasteEnd   = "<---End paste"
)

// ParseDriveToken takes what `rclone authorize` printed, however the admin
// pasted it, and returns the token JSON on one line. Accepted: the bare token
// JSON, or the base64 block of {"token":"<token JSON>",...}, either with the
// paste markers around it.
func ParseDriveToken(pasted string) (string, error) {
	var kept []string
	for _, l := range strings.Split(pasted, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || l == pasteBegin || l == pasteEnd {
			continue
		}
		kept = append(kept, l)
	}
	text := strings.Join(kept, "\n")
	if text == "" {
		return "", ErrTokenInvalid
	}
	if text[0] != '{' {
		raw, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(strings.Join(kept, ""), "="))
		if err != nil {
			return "", ErrTokenInvalid
		}
		var env struct {
			Token string `json:"token"`
		}
		if json.Unmarshal(raw, &env) != nil {
			return "", ErrTokenInvalid
		}
		text = env.Token
	}
	var one bytes.Buffer
	if json.Compact(&one, []byte(text)) != nil {
		return "", ErrTokenInvalid
	}
	if err := checkToken(one.String()); err != nil {
		return "", err
	}
	return one.String(), nil
}

// AuthorizeCommand is the command the admin runs on a machine with a browser.
// The blob is rclone's own encoding of a config map (JSON, raw base64), so the
// chosen scope and OAuth client reach the authorization.
func AuthorizeCommand(clientID, clientSecret, scope string) string {
	blob, _ := json.Marshal(struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Scope        string `json:"scope"`
	}{clientID, clientSecret, scope})
	return `rclone authorize "drive" "` + base64.RawStdEncoding.EncodeToString(blob) + `"`
}
