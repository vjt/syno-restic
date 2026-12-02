package api

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/vjt/syno-restic/internal/restic"
)

func init() {
	handlers["repo.probe"] = repoProbe
	handlers["repo.init"] = repoInit
}

// restic is the restic invocation for a repository on a destination: rclone as the program, the destination's
// conf, the package's own cache; the password goes in the environment.
func (s *Server) restic(dest, path, password string) *restic.Restic {
	return &restic.Restic{
		Bin:          filepath.Join(s.Bin, "restic"),
		Rclone:       filepath.Join(s.Bin, "rclone"),
		Repo:         "rclone:" + dest + ":" + path,
		RcloneConfig: s.confPath(dest),
		CacheDir:     filepath.Join(s.Var, "cache"),
		Password:     password,
		WaitDelay:    5 * time.Second, // DSM cuts the CGI off; a restic ignoring SIGINT must not outlive it
	}
}

type repoCall struct {
	Destination string `json:"destination"`
	Path        string `json:"path"`
	Password    string `json:"password"`
}

// readRepoParams decodes and checks a repository call: the destination must exist, the path be usable.
func (s *Server) readRepoParams(params json.RawMessage) (*repoCall, error) {
	var p repoCall
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if _, err := s.remote(p.Destination); err != nil {
		return nil, err
	}
	if p.Path == "" || len(p.Path) > 255 || hasControl(p.Path) {
		return nil, &Error{Code: 400, Key: "path"}
	}
	if len(p.Password) > 1024 || hasControl(p.Password) {
		return nil, &Error{Code: 400, Key: "password"}
	}
	return &p, nil
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

// resticError is a restic failure as the API tells it.
func resticError(ctx context.Context, err error) error {
	if timedOut(ctx) {
		return &Error{Code: 504, Key: "timeout"}
	}
	return &Error{Code: 502, Key: "restic_failed", Detail: err.Error()}
}

func repoProbe(ctx context.Context, s *Server, params json.RawMessage) (any, error) {
	p, err := s.readRepoParams(params)
	if err != nil {
		return nil, err
	}
	password := p.Password
	if password == "" {
		password = "-"
	}
	ctx, cancel := s.deadline(ctx)
	defer cancel()
	err = s.restic(p.Destination, p.Path, password).CatConfig(ctx)
	state := "ok"
	switch {
	case err == nil:
	case errors.Is(err, restic.ErrNoRepository):
		state = "absent"
	case errors.Is(err, restic.ErrWrongPassword):
		state = "locked"
	default:
		return nil, resticError(ctx, err)
	}
	return map[string]string{"state": state}, nil
}

func repoInit(ctx context.Context, s *Server, params json.RawMessage) (any, error) {
	p, err := s.readRepoParams(params)
	if err != nil {
		return nil, err
	}
	if p.Password == "" {
		return nil, &Error{Code: 400, Key: "password"}
	}
	ctx, cancel := s.deadline(ctx)
	defer cancel()
	if err := s.restic(p.Destination, p.Path, p.Password).Init(ctx); err != nil {
		return nil, resticError(ctx, err)
	}
	return map[string]any{}, nil
}
