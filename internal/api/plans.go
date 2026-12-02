package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/fsutil"
	"github.com/vjt/syno-restic/internal/kit"
)

func init() {
	handlers["plans.list"] = plansList
	handlers["plans.save"] = plansSave
	handlers["plans.delete"] = plansDelete
	handlers["packages.list"] = packagesList
	handlers["kit"] = kitMethod
}

// repoParts splits a plan's repository into its destination and path.
func repoParts(repo string) (dest, path string) {
	rest, _ := strings.CutPrefix(repo, "rclone:")
	dest, path, _ = strings.Cut(rest, ":")
	return dest, path
}

// loadPlan reads a saved plan's bundle; 404 when there is none (an id that could not name one included).
func (s *Server) loadPlan(id string) (*config.Bundle, error) {
	if config.ValidPlanID(id) {
		raw, err := os.ReadFile(filepath.Join(s.Var, "plans", id+".json"))
		if err == nil {
			return config.ParseBundle(raw)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return nil, &Error{Code: 404}
}

func plansList(_ context.Context, s *Server, _ json.RawMessage) (any, error) {
	type item struct {
		Plan        config.Plan `json:"plan"`
		Destination string      `json:"destination"`
		Path        string      `json:"path"`
		SHA256      string      `json:"sha256"`
	}
	saved, err := s.plans()
	if err != nil {
		return nil, err
	}
	list := []item{}
	for _, pf := range saved {
		dest, path := repoParts(pf.bundle.Plan.Repository)
		list = append(list, item{pf.bundle.Plan, dest, path, config.Digest(pf.raw)})
	}
	return map[string]any{"plans": list}, nil
}

// fieldError answers a bundle refusal that names a form field with a 400 keyed by it.
func fieldError(err error) error {
	var fe *config.FieldError
	if errors.As(err, &fe) {
		return &Error{Code: 400, Key: fe.Field, Detail: fe.Error()}
	}
	return err
}

func plansSave(_ context.Context, s *Server, params json.RawMessage) (any, error) {
	var p struct {
		Create      bool        `json:"create"`
		Plan        config.Plan `json:"plan"`
		Destination string      `json:"destination"`
		Path        string      `json:"path"`
		Password    string      `json:"password"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	id := p.Plan.ID
	if !config.ValidPlanID(id) {
		return nil, &Error{Code: 400, Key: "id"}
	}
	old, err := s.loadPlan(id)
	var e *Error
	missing := errors.As(err, &e) && e.Code == 404
	switch {
	case err != nil && !missing:
		return nil, err
	case p.Create && !missing:
		return nil, &Error{Code: 409, Key: "exists"}
	case !p.Create && missing:
		return nil, err
	}
	if missing && p.Destination == "" {
		return nil, &Error{Code: 400, Key: "destination"}
	}
	dest, path, password := p.Destination, p.Path, p.Password
	if old != nil {
		oldDest, oldPath := repoParts(old.Plan.Repository)
		moved := (dest != "" && dest != oldDest) || (path != "" && path != oldPath)
		if moved && password == "" {
			return nil, &Error{Code: 400, Key: "password"}
		}
		dest, path, password = orElse(dest, oldDest), orElse(path, oldPath), orElse(password, old.Password)
	}
	r, err := s.remote(dest)
	if err != nil {
		return nil, err
	}
	plan := p.Plan
	plan.Repository = "rclone:" + dest + ":" + path
	if plan.Excludes == nil {
		plan.Excludes = []string{}
	}
	staged := config.Bundle{Version: config.BundleVersion, Plan: plan, Password: password, Remote: *r.Approved()}
	raw, err := staged.Marshal()
	if err != nil {
		return nil, err
	}
	// What gets written is root's own reading of it: validated, cleaned, then staged and digested.
	bundle, err := config.ParseBundle(raw)
	if err != nil {
		return nil, fieldError(err)
	}
	if raw, err = bundle.Marshal(); err != nil {
		return nil, err
	}
	dir := filepath.Join(s.Var, "plans")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := fsutil.WriteFileAtomic(filepath.Join(dir, id+".json"), raw, 0o600); err != nil {
		return nil, err
	}
	return map[string]string{"sha256": config.Digest(raw)}, nil
}

func orElse(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func plansDelete(_ context.Context, s *Server, params json.RawMessage) (any, error) {
	var p struct {
		ID string `json:"id"`
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if !config.ValidPlanID(p.ID) {
		return nil, &Error{Code: 404}
	}
	if err := os.Remove(filepath.Join(s.Var, "plans", p.ID+".json")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &Error{Code: 404}
		}
		return nil, err
	}
	return map[string]any{}, nil
}

var appDirRe = regexp.MustCompile(`^/volume[0-9]+/@app(conf|data|home)/[^/]+$`)

// packagesList names the packages whose data can be backed up: each one's etc, var and home links, where they
// point at an app directory of a volume. Our own package is not offered.
func packagesList(_ context.Context, s *Server, _ json.RawMessage) (any, error) {
	type pkg struct {
		Name string   `json:"name"`
		Dirs []string `json:"dirs"`
	}
	list := []pkg{}
	entries, err := os.ReadDir(s.PackagesDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "syno-restic" {
			continue
		}
		var dirs []string
		for _, d := range []string{"etc", "var", "home"} {
			if target, err := os.Readlink(filepath.Join(s.PackagesDir, e.Name(), d)); err == nil && appDirRe.MatchString(target) {
				dirs = append(dirs, target)
			}
		}
		if len(dirs) > 0 {
			list = append(list, pkg{e.Name(), dirs})
		}
	}
	return map[string]any{"packages": list}, nil
}

// kitMethod makes the recovery kit of a saved plan (`{id}`), or of one not saved yet (`destination` given): the
// draft is taken as it stands, with no plan validation, since the wizard asks for the kit before it asks for sources.
func kitMethod(_ context.Context, s *Server, params json.RawMessage) (any, error) {
	var p struct {
		ID, Name, Destination, Path, Password string
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if !config.ValidPlanID(p.ID) {
		return nil, &Error{Code: 400, Key: "id"}
	}
	var b *config.Bundle
	if p.Destination == "" {
		var err error
		if b, err = s.loadPlan(p.ID); err != nil {
			return nil, err
		}
	} else {
		r, err := s.remote(p.Destination)
		if err != nil {
			return nil, err
		}
		if p.Path == "" || len(p.Path) > 255 || hasControl(p.Path) {
			return nil, &Error{Code: 400, Key: "path"}
		}
		if p.Password == "" || len(p.Password) > 1024 || hasControl(p.Password) {
			return nil, &Error{Code: 400, Key: "password"}
		}
		b = &config.Bundle{Version: config.BundleVersion, Password: p.Password, Remote: *r.Approved(),
			Plan: config.Plan{ID: p.ID, Name: p.Name, Repository: "rclone:" + p.Destination + ":" + p.Path}}
	}
	if _, err := b.Remote.Conf(); err != nil {
		return nil, err
	}
	return map[string]string{
		"filename": "syno-restic-recovery-" + p.ID + ".txt",
		"text":     kit.Text(b, s.Version, time.Now()),
	}, nil
}
