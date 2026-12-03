package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/fsutil"
	"github.com/vjt/syno-restic/internal/remote"
)

func init() {
	handlers["destinations.list"] = destinationsList
	handlers["destinations.authorize"] = destinationsAuthorize
	handlers["destinations.save"] = destinationsSave
	handlers["destinations.test"] = destinationsTest
	handlers["destinations.delete"] = destinationsDelete
}

func (s *Server) confPath(name string) string { return filepath.Join(s.Var, "remotes", name+".conf") }

// remote loads a destination; 404 when there is none (a name that could not name one included).
func (s *Server) remote(name string) (*remote.Remote, error) {
	if remote.ValidName(name) {
		r, err := remote.ReadConf(s.confPath(name))
		if err == nil {
			return r, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return nil, &Error{Code: 404}
}

// deadline bounds a subprocess by the server's timeout; handlers called without ServeCGI get it too.
func (s *Server) deadline(ctx context.Context) (context.Context, context.CancelFunc) {
	if s.Timeout > 0 {
		return context.WithTimeout(ctx, s.Timeout)
	}
	return context.WithCancel(ctx)
}

func timedOut(ctx context.Context) bool { return errors.Is(ctx.Err(), context.DeadlineExceeded) }

// decode reads a handler's parameters.
func decode(params json.RawMessage, v any) error {
	if json.Unmarshal(params, v) != nil {
		return &Error{Code: 400, Key: "params"}
	}
	return nil
}

// lastLines is the last n lines of b, which is what an error's detail shows of a process's stderr.
func lastLines(b []byte, n int) string {
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// tailBuf keeps the last 8 KiB written to it: a process's stderr, bounded.
type tailBuf struct{ b []byte }

func (t *tailBuf) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 8<<10 {
		t.b = t.b[len(t.b)-8<<10:]
	}
	return len(p), nil
}

// rclone runs <Bin>/rclone against the destination's conf (none for an empty name), stdin as given.
// A failure is a 502 `remote_failed` carrying the last five stderr lines, a timeout a 504.
func (s *Server) rclone(ctx context.Context, name, stdin string, args ...string) (string, error) {
	ctx, cancel := s.deadline(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(s.Bin, "rclone"), args...)
	cmd.Env = os.Environ()
	if name != "" {
		cmd.Env = append(cmd.Env, "RCLONE_CONFIG="+s.confPath(name))
	}
	var out bytes.Buffer
	var errs tailBuf
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &out, &errs
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if timedOut(ctx) {
			return "", &Error{Code: 504, Key: "timeout"}
		}
		detail := lastLines(errs.b, 5)
		if detail == "" {
			detail = err.Error()
		}
		return "", &Error{Code: 502, Key: "remote_failed", Detail: detail}
	}
	return strings.TrimSpace(out.String()), nil
}

// port accepts the number or the string the page may send.
type port string

func (p *port) UnmarshalJSON(b []byte) error {
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		var s string
		if json.Unmarshal(b, &s) != nil {
			return err
		}
		n = json.Number(s)
	}
	*p = port(n)
	return nil
}

// planFile is a saved plan's bundle, read loosely: it only has to tell which remote it names. raw is the file.
type planFile struct {
	id, path string
	raw      []byte
	bundle   config.Bundle
}

// plans lists every saved bundle that parses as JSON, by plan id. No plans directory is no plans; any other
// failure to read one is an error, so that callers neither delete a destination in use nor leave a bundle on old
// credentials.
func (s *Server) plans() ([]planFile, error) {
	dir := filepath.Join(s.Var, "plans")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []planFile
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !config.ValidPlanID(id) || !e.Type().IsRegular() {
			continue
		}
		pf := planFile{id: id, path: filepath.Join(dir, e.Name())}
		if pf.raw, err = os.ReadFile(pf.path); err != nil {
			return nil, err
		}
		if json.Unmarshal(pf.raw, &pf.bundle) != nil {
			continue
		}
		out = append(out, pf)
	}
	return out, nil
}

// plansOn is plans, keeping those whose remote has this name.
func (s *Server) plansOn(name string) ([]planFile, error) {
	all, err := s.plans()
	var out []planFile
	for _, pf := range all {
		if pf.bundle.Remote.Name == name {
			out = append(out, pf)
		}
	}
	return out, err
}

func destinationsList(_ context.Context, s *Server, _ json.RawMessage) (any, error) {
	type dest struct {
		Name      string            `json:"name"`
		Type      string            `json:"type"`
		Options   map[string]string `json:"options"`
		PublicKey string            `json:"public_key"`
		Plans     []string          `json:"plans"`
	}
	list := []dest{}
	entries, _ := os.ReadDir(filepath.Join(s.Var, "remotes"))
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".conf")
		if !ok || !remote.ValidName(name) {
			continue
		}
		r, err := remote.ReadConf(s.confPath(name))
		if err != nil || r.Name != name {
			continue
		}
		d := dest{Name: name, Type: r.Type, Options: r.Public(), Plans: []string{}}
		if k := r.Options["key_pem"]; k != "" {
			d.PublicKey, _ = remote.AuthorizedKey(k)
		}
		plans, err := s.plansOn(name)
		if err != nil {
			return nil, err
		}
		for _, pf := range plans {
			d.Plans = append(d.Plans, pf.id)
		}
		list = append(list, d)
	}
	return map[string]any{"destinations": list}, nil
}

func destinationsAuthorize(_ context.Context, _ *Server, params json.RawMessage) (any, error) {
	var p struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Scope        string `json:"scope"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	switch {
	case p.ClientID == "" || strings.ContainsAny(p.ClientID, "\r\n"):
		return nil, &Error{Code: 400, Key: "client_id"}
	case p.ClientSecret == "" || strings.ContainsAny(p.ClientSecret, "\r\n"):
		return nil, &Error{Code: 400, Key: "client_secret"}
	case p.Scope != "drive.file" && p.Scope != "drive":
		return nil, &Error{Code: 400, Key: "scope"}
	}
	return map[string]string{"command": remote.AuthorizeCommand(p.ClientID, p.ClientSecret, p.Scope)}, nil
}

type saveParams struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Scope        string `json:"scope"`
	TeamDrive    string `json:"team_drive"`
	Token        string `json:"token"`
	Host         string `json:"host"`
	Port         port   `json:"port"`
	User         string `json:"user"`
	Auth         string `json:"auth"`
	Password     string `json:"password"`
}

var optionRE = regexp.MustCompile(`option "([a-z_]+)"`)

// invalid turns a remote.Validate refusal into a 400 keyed by the option it names.
func invalid(err error) error {
	key := "auth"
	if m := optionRE.FindStringSubmatch(err.Error()); m != nil {
		key = m[1]
	}
	return &Error{Code: 400, Key: key, Detail: err.Error()}
}

// driveRemote builds the drive remote; an empty client_secret or token keeps the stored one.
func driveRemote(p *saveParams, old *remote.Remote) (*remote.Remote, error) {
	r := &remote.Remote{Name: p.Name, Type: "drive", Options: map[string]string{
		"client_id": p.ClientID, "client_secret": p.ClientSecret, "scope": p.Scope}}
	if old != nil && p.ClientSecret == "" {
		r.Options["client_secret"] = old.Options["client_secret"]
	}
	if old != nil && strings.TrimSpace(p.Token) == "" {
		r.Options["token"] = old.Options["token"]
	} else {
		tok, err := remote.ParseDriveToken(p.Token)
		switch {
		case errors.Is(err, remote.ErrTokenInvalid):
			return nil, &Error{Code: 400, Key: "token_invalid"}
		case errors.Is(err, remote.ErrTokenNoRefresh):
			return nil, &Error{Code: 400, Key: "token_no_refresh"}
		case err != nil:
			return nil, err
		}
		r.Options["token"] = tok
	}
	if p.TeamDrive != "" {
		r.Options["team_drive"] = p.TeamDrive
	}
	// rclone writes root_folder_id back by itself; it belongs to the drive it was found on.
	if old != nil && old.Options["team_drive"] == p.TeamDrive && old.Options["root_folder_id"] != "" {
		r.Options["root_folder_id"] = old.Options["root_folder_id"]
	}
	return r, nil
}

// sftpRemote builds the sftp remote. A password goes through `rclone obscure -` on stdin; with auth "key" the
// stored key is kept or a new one made; an empty password keeps the stored one.
func (s *Server) sftpRemote(ctx context.Context, p *saveParams, old *remote.Remote) (*remote.Remote, error) {
	r := &remote.Remote{Name: p.Name, Type: "sftp", Options: map[string]string{
		"host": p.Host, "user": p.User, "shell_type": "none"}}
	if p.Port != "" {
		r.Options["port"] = string(p.Port)
	}
	switch p.Auth {
	case "password":
		switch {
		case p.Password != "":
			if strings.ContainsAny(p.Password, "\r\n") {
				return nil, &Error{Code: 400, Key: "password"}
			}
			obscured, err := s.rclone(ctx, "", p.Password, "obscure", "-")
			if err != nil {
				return nil, err
			}
			r.Options["pass"] = obscured
		case old != nil && old.Options["pass"] != "":
			r.Options["pass"] = old.Options["pass"]
		default:
			return nil, &Error{Code: 400, Key: "password"}
		}
	case "key":
		if old != nil && old.Options["key_pem"] != "" {
			r.Options["key_pem"] = old.Options["key_pem"]
		} else {
			key, _, err := remote.NewSFTPKey()
			if err != nil {
				return nil, err
			}
			r.Options["key_pem"] = key
		}
	default:
		return nil, &Error{Code: 400, Key: "auth"}
	}
	return r, nil
}

func destinationsSave(ctx context.Context, s *Server, params json.RawMessage) (any, error) {
	var p saveParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if !remote.ValidName(p.Name) {
		return nil, &Error{Code: 400, Key: "name"}
	}
	if p.Type != "drive" && p.Type != "sftp" {
		return nil, &Error{Code: 400, Key: "type"}
	}
	old, err := s.remote(p.Name)
	var e *Error
	if errors.As(err, &e) && e.Code == 404 {
		old, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	if old != nil && old.Type != p.Type {
		return nil, &Error{Code: 409, Key: "type_changed"}
	}
	var r *remote.Remote
	if p.Type == "drive" {
		r, err = driveRemote(&p, old)
	} else {
		r, err = s.sftpRemote(ctx, &p, old)
	}
	if err != nil {
		return nil, err
	}
	if err := r.Validate(); err != nil {
		return nil, invalid(err)
	}
	plans, err := s.plansOn(p.Name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(s.confPath(p.Name)), 0o700); err != nil {
		return nil, err
	}
	if err := remote.WriteConf(s.confPath(p.Name), r); err != nil {
		return nil, err
	}
	changed := []string{}
	for _, pf := range plans {
		pf.bundle.Remote = *r.Approved()
		b, err := pf.bundle.Marshal()
		if err != nil {
			return nil, err
		}
		if bytes.Equal(b, pf.raw) {
			continue // the same bytes: the digest an admin approved still holds
		}
		if err := fsutil.WriteFileAtomic(pf.path, b, 0o600); err != nil {
			return nil, err
		}
		changed = append(changed, pf.id)
	}
	pub := ""
	if k := r.Options["key_pem"]; k != "" {
		pub, _ = remote.AuthorizedKey(k)
	}
	return map[string]any{"name": p.Name, "public_key": pub, "plans_changed": changed}, nil
}

type nameParams struct {
	Name string `json:"name"`
}

func destinationsTest(ctx context.Context, s *Server, params json.RawMessage) (any, error) {
	var p nameParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if _, err := s.remote(p.Name); err != nil {
		return nil, err
	}
	if _, err := s.rclone(ctx, p.Name, "", "lsd", p.Name+":", "--max-depth", "1"); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}

func destinationsDelete(_ context.Context, s *Server, params json.RawMessage) (any, error) {
	var p nameParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if _, err := s.remote(p.Name); err != nil {
		return nil, err
	}
	used, err := s.plansOn(p.Name)
	if err != nil {
		return nil, err
	}
	if len(used) > 0 {
		ids := make([]string, len(used))
		for i, pf := range used {
			ids[i] = pf.id
		}
		return nil, &Error{Code: 409, Key: "in_use", Detail: strings.Join(ids, ",")}
	}
	if err := os.Remove(s.confPath(p.Name)); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
}
