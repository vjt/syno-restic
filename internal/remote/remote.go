// Package remote models the rclone remotes a destination is made of: the
// allowlist of types and options, the conf file the package keeps, and the
// secrets-free view the page may see.
package remote

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/vjt/syno-restic/internal/fsutil"
)

// maxValue is the longest option value accepted, in bytes.
const maxValue = 16 * 1024

var nameRE = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$`)

// ValidName reports whether s may name a remote (and so a conf file).
func ValidName(s string) bool { return nameRE.MatchString(s) }

// Remote is one rclone remote: a name, a type (drive or sftp) and its options.
type Remote struct {
	Name    string            `json:"name"`
	Type    string            `json:"type"`
	Options map[string]string `json:"options"`
}

// spec says which options a type allows. check validates one option's value;
// required options must be present (checked in Validate, after the per-type
// rules that need several options at once).
type spec struct {
	required []string
	optional []string
	check    func(r *Remote) error
}

var specs = map[string]spec{
	"drive": {
		required: []string{"client_id", "client_secret", "scope", "token"},
		optional: []string{"team_drive", "root_folder_id"},
		check:    checkDrive,
	},
	"sftp": {
		required: []string{"host", "user", "shell_type"},
		optional: []string{"port", "pass", "key_pem"},
		check:    checkSFTP,
	},
}

func (s spec) allows(k string) bool {
	for _, l := range [][]string{s.required, s.optional} {
		for _, a := range l {
			if a == k {
				return true
			}
		}
	}
	return false
}

// Validate reports why the remote may not go in a bundle, naming the option.
func (r *Remote) Validate() error {
	if !nameRE.MatchString(r.Name) {
		return fmt.Errorf("remote name %q: want 1-32 of a-z 0-9 -, no leading or trailing -", r.Name)
	}
	s, ok := specs[r.Type]
	if !ok {
		return fmt.Errorf("remote type %q is not allowed", r.Type)
	}
	for k, v := range r.Options {
		if !s.allows(k) {
			return fmt.Errorf("option %q is not allowed on a %s remote", k, r.Type)
		}
		if strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("option %q: value has a line break", k)
		}
		if len(v) > maxValue {
			return fmt.Errorf("option %q: value over %d bytes", k, maxValue)
		}
	}
	for _, k := range s.required {
		if _, ok := r.Options[k]; !ok {
			return fmt.Errorf("option %q is required on a %s remote", k, r.Type)
		}
	}
	return s.check(r)
}

// Approved returns a copy keeping only the allowlisted options.
func (r *Remote) Approved() *Remote {
	c := &Remote{Name: r.Name, Type: r.Type, Options: map[string]string{}}
	s := specs[r.Type]
	for k, v := range r.Options {
		if s.allows(k) {
			c.Options[k] = v
		}
	}
	return c
}

// Public returns the options the page may show: no secret, no token.
func (r *Remote) Public() map[string]string {
	out := map[string]string{}
	for _, k := range []string{"host", "port", "user", "client_id", "scope", "team_drive"} {
		if v, ok := r.Options[k]; ok {
			out[k] = v
		}
	}
	return out
}

// Conf returns the remote as an rclone conf file: one section, the type and
// the options as sorted key = value lines. A name, key or value that would
// break the format is refused.
func (r *Remote) Conf() ([]byte, error) {
	if !nameRE.MatchString(r.Name) {
		return nil, fmt.Errorf("remote name %q: want 1-32 of a-z 0-9 -, no leading or trailing -", r.Name)
	}
	kv := map[string]string{"type": r.Type}
	for k, v := range r.Options {
		if k == "type" {
			return nil, errors.New(`option "type" is the remote type`)
		}
		kv[k] = v
	}
	keys := make([]string, 0, len(kv))
	for k, v := range kv {
		if k == "" || strings.ContainsAny(k, "=\r\n \t[]#;") {
			return nil, fmt.Errorf("option name %q is not valid", k)
		}
		if strings.ContainsAny(v, "\r\n") {
			return nil, fmt.Errorf("option %q: value has a line break", k)
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b bytes.Buffer
	fmt.Fprintf(&b, "[%s]\n", r.Name)
	for _, k := range keys {
		fmt.Fprintf(&b, "%s = %s\n", k, kv[k])
	}
	return b.Bytes(), nil
}

// WriteConf writes the remote's conf file atomically, mode 0600.
func WriteConf(path string, r *Remote) error {
	b, err := r.Conf()
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, b, 0o600)
}

// ReadConf reads a conf file holding exactly one section. Every key is kept
// (rclone adds its own); `type` becomes Type.
func ReadConf(path string) (*Remote, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r *Remote
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*maxValue)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "" || line[0] == '#' || line[0] == ';':
		case line[0] == '[':
			if !strings.HasSuffix(line, "]") {
				return nil, fmt.Errorf("%s:%d: bad section header", path, n)
			}
			if r != nil {
				return nil, fmt.Errorf("%s:%d: more than one section", path, n)
			}
			r = &Remote{Name: line[1 : len(line)-1], Options: map[string]string{}}
		default:
			if r == nil {
				return nil, fmt.Errorf("%s:%d: key before the section", path, n)
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				return nil, fmt.Errorf("%s:%d: not a key = value line", path, n)
			}
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if k == "type" {
				r.Type = v
			} else {
				r.Options[k] = v
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if r == nil {
		return nil, fmt.Errorf("%s: no section", path)
	}
	return r, nil
}
