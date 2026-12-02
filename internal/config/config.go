// Package config loads, validates and refuses the engine's config.json.
//
// Every error this package returns wraps ErrRefused: the caller maps it to
// exit code 2 (refused before any work).
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"
)

// ErrRefused is wrapped by every error returned from this package.
var ErrRefused = errors.New("refused")

// Config is the parsed config.json.
type Config struct {
	Version int    `json:"version"`
	Plans   []Plan `json:"plans"`
}

// Plan describes one backup plan.
type Plan struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Repository     string    `json:"repository"`
	Sources        []string  `json:"sources"`
	Excludes       []string  `json:"excludes"`
	Retention      Retention `json:"retention"`
	UploadLimitKiB int       `json:"upload_limit_kib"`
	PruneMaxRepack string    `json:"prune_max_repack"`
	DSMConfig      bool      `json:"dsm_config"`
	Postgres       bool      `json:"postgres"`
	CheckSubset    string    `json:"check_subset"`
}

// Retention holds restic keep counts. Zero means "not kept", -1 unlimited.
type Retention struct {
	Daily   int  `json:"daily"`
	Weekly  int  `json:"weekly"`
	Monthly int  `json:"monthly"`
	Yearly  int  `json:"yearly"`
	KeepAll bool `json:"keep_all"`
}

// StatOwner returns the owning uid of a file. It is a test seam: tests replace it, as CI does not run as root.
var StatOwner = func(fi os.FileInfo) (uint32, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}

var (
	planIDRe = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
	volumeRe = regexp.MustCompile(`^volume[0-9]+$`)
	// sizeRe is restic's size syntax (ui.ParseBytes): digits, then an optional unit.
	sizeRe = regexp.MustCompile(`^[0-9]+[bBkKmMgGtT]?$`)
	// checkSubsetRe is restic check's --read-data-subset syntax: a percentage, n/t or a size.
	checkSubsetRe = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?%|[0-9]+/[0-9]+|[0-9]+[kKmMgGtT])?$`)
)

// FieldError is a refusal that names the form field at fault: Field is the
// key plans.save uses for it. It wraps ErrRefused.
type FieldError struct {
	Field string
	Err   error
}

func (e *FieldError) Error() string { return e.Err.Error() }
func (e *FieldError) Unwrap() error { return e.Err }

// refuseField is refuse, naming the field.
func refuseField(field, format string, args ...any) error {
	return &FieldError{Field: field, Err: refuse(format, args...)}
}

// ValidPlanID reports whether id may name a plan (and so a file and a task).
func ValidPlanID(id string) bool { return planIDRe.MatchString(id) }

func hasControl(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0
}

// decodeStrict parses one JSON object into v: unknown fields and trailing
// data are refused. what names the document in the error.
func decodeStrict(data []byte, v any, what string) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return refuse("%s: %v", what, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return refuse("%s: trailing data after the JSON object", what)
	}
	return nil
}

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrRefused}, args...)...)
}

// CheckSecret refuses a file not owned by uid 0 or writable by group/world.
func CheckSecret(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return refuse("%s: %v", path, err)
	}
	uid, ok := StatOwner(fi)
	if !ok {
		return refuse("%s: cannot determine owner", path)
	}
	if uid != 0 {
		return refuse("%s: owned by uid %d, must be root", path, uid)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return refuse("%s: mode %04o is group or world writable", path, fi.Mode().Perm())
	}
	return nil
}

// Load checks the file's ownership and mode, parses it strictly and validates it.
func Load(path string) (*Config, error) {
	if err := CheckSecret(path); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, refuse("%s: %v", path, err)
	}
	var c Config
	if err := decodeStrict(data, &c, path); err != nil {
		return nil, err
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Plan returns the plan with the given id.
func (c *Config) Plan(id string) (*Plan, error) {
	for i := range c.Plans {
		if c.Plans[i].ID == id {
			return &c.Plans[i], nil
		}
	}
	return nil, refuse("plan %q: not in the config", id)
}

// Validate refuses a config the engine must not act on.
func (c *Config) Validate() error {
	if c.Version != 1 {
		return refuse("version %d: only version 1 is supported", c.Version)
	}
	seen := map[string]bool{}
	for i := range c.Plans {
		p := &c.Plans[i]
		if err := p.validate(); err != nil {
			return err
		}
		if seen[p.ID] {
			return refuse("plan %q: duplicate plan id", p.ID)
		}
		seen[p.ID] = true
	}
	return nil
}

func (p *Plan) validate() error {
	if !ValidPlanID(p.ID) {
		return refuseField("id", "plan id %q: must match [a-z0-9-]{1,32}", p.ID)
	}
	if n := utf8.RuneCountInString(p.Name); n < 1 || n > 64 || hasControl(p.Name) {
		return refuseField("name", "plan %q: name must be 1-64 characters, no control characters", p.ID)
	}
	if p.Repository == "" {
		return refuseField("path", "plan %q: repository is empty", p.ID)
	}
	if len(p.Sources) == 0 {
		return refuseField("sources", "plan %q: sources is empty", p.ID)
	}
	for i, s := range p.Sources {
		if hasControl(s) {
			return refuseField("sources", "plan %q: source has a control character", p.ID)
		}
		if err := checkSource(s); err != nil {
			return refuseField("sources", "plan %q: source %q: %v", p.ID, s, err)
		}
		p.Sources[i] = filepath.Clean(s) // what was validated is what is used
	}
	for _, e := range p.Excludes {
		if e == "" {
			return refuseField("excludes", "plan %q: empty exclude pattern", p.ID)
		}
		if hasControl(e) {
			return refuseField("excludes", "plan %q: exclude pattern has a control character", p.ID)
		}
	}
	if p.UploadLimitKiB < 0 {
		return refuseField("upload_limit_kib", "plan %q: upload_limit_kib %d is negative", p.ID, p.UploadLimitKiB)
	}
	if p.PruneMaxRepack != "" && !sizeRe.MatchString(p.PruneMaxRepack) {
		return refuseField("prune_max_repack", "plan %q: prune_max_repack %q: want a size such as 500M or 5G", p.ID, p.PruneMaxRepack)
	}
	if !checkSubsetRe.MatchString(p.CheckSubset) {
		return refuseField("check_subset", "plan %q: check_subset %q: want a percentage (5%%), a fraction (1/10) or a size (2G)", p.ID, p.CheckSubset)
	}
	r := p.Retention
	counts := []struct {
		name string
		n    int
	}{{"daily", r.Daily}, {"weekly", r.Weekly}, {"monthly", r.Monthly}, {"yearly", r.Yearly}}
	kept := false
	for _, c := range counts {
		if c.n < -1 {
			return refuseField("retention", "plan %q: retention.%s %d is below -1", p.ID, c.name, c.n)
		}
		if r.KeepAll && c.n != 0 {
			return refuseField("retention", "plan %q: retention.keep_all is ambiguous with retention.%s %d", p.ID, c.name, c.n)
		}
		if c.n != 0 {
			kept = true
		}
	}
	if !kept && !r.KeepAll {
		return refuseField("retention", "plan %q: retention keeps nothing: set a keep count (daily, weekly, monthly, yearly) or keep_all", p.ID)
	}
	return nil
}

// checkSource accepts a path under a shared folder (/volumeN/<share>, share
// not starting with @ or #) or under /volumeN/@appconf, @appdata, @apphome.
// The package's own data under those app dirs is refused.
func checkSource(src string) error {
	clean := filepath.Clean(src)
	if !filepath.IsAbs(clean) {
		return errors.New("not an absolute path")
	}
	parts := strings.Split(clean, "/") // "", "volumeN", share, ...
	if len(parts) < 3 || !volumeRe.MatchString(parts[1]) {
		return errors.New("not under a /volumeN shared folder or app directory")
	}
	switch share := parts[2]; share {
	case "@appconf", "@appdata", "@apphome":
		if len(parts) > 3 && parts[3] == "syno-restic" {
			return errors.New("the package's own data cannot be a source")
		}
	default:
		if strings.HasPrefix(share, "@") || strings.HasPrefix(share, "#") {
			return errors.New("not a shared folder")
		}
	}
	return nil
}
