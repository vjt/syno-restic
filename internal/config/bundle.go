package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/vjt/syno-restic/internal/remote"
)

// BundleVersion is the bundle format this engine reads. An engine older than
// a bundle's version refuses it.
const BundleVersion = 2

const (
	maxPassword = 1024
	maxPath     = 255
)

// Bundle is everything one plan needs to run: the plan, the repository
// password and the remote its repository lives on. The page stages it; the
// root engine approves it and runs its own copy.
type Bundle struct {
	Version  int           `json:"version"`
	Plan     Plan          `json:"plan"`
	Password string        `json:"password"`
	Remote   remote.Remote `json:"remote"`
}

// ParseBundle parses and validates a bundle. Every error wraps ErrRefused; the
// ones about a form field are a *FieldError.
func ParseBundle(data []byte) (*Bundle, error) {
	var b Bundle
	if err := decodeStrict(data, &b, "bundle"); err != nil {
		return nil, err
	}
	if b.Version != BundleVersion {
		return nil, refuse("bundle version %d: only version %d is supported", b.Version, BundleVersion)
	}
	if err := b.Plan.validate(); err != nil {
		return nil, err
	}
	if err := b.Remote.Validate(); err != nil {
		return nil, refuseField("destination", "remote: %v", err)
	}
	if b.Password == "" || len(b.Password) > maxPassword || hasControl(b.Password) {
		return nil, refuseField("password", "password: want 1-%d bytes, no control characters", maxPassword)
	}
	path, ok := strings.CutPrefix(b.Plan.Repository, "rclone:"+b.Remote.Name+":")
	if !ok {
		return nil, refuseField("destination", "plan %q: repository must be rclone:%s:<path>", b.Plan.ID, b.Remote.Name)
	}
	if path == "" || len(path) > maxPath || hasControl(path) {
		return nil, refuseField("path", "plan %q: repository path: want 1-%d bytes, no control characters", b.Plan.ID, maxPath)
	}
	return &b, nil
}

// Marshal returns the bytes that get staged: two-space indented JSON and a
// final newline.
func (b *Bundle) Marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(b); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Digest is the lower-case hex SHA-256 of data.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
