// Package dsmauth answers one question for the CGI: is this request's DSM session a local administrator's.
package dsmauth

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	authenticateCGI = "/usr/syno/synoman/webman/modules/authenticate.cgi"
	groupFile       = "/etc/group"
)

// ErrDenied is every refusal: no session, an unknown user, not in the administrators group, anything unreadable.
var ErrDenied = errors.New("not a local administrator")

// Gate holds the two lookups so tests can replace them. Authenticate returns DSM's user name for the request
// (as authenticate.cgi prints it) and its exit status; Group returns the contents of /etc/group.
type Gate struct {
	Authenticate func() (user string, rc int)
	Group        func() ([]byte, error)
}

// New returns the gate that asks DSM.
func New() *Gate {
	return &Gate{Authenticate: authenticate, Group: func() ([]byte, error) { return os.ReadFile(groupFile) }}
}

// authenticate runs authenticate.cgi the way the spike measured on DSM 7.2.2: the CGI environment we were given
// (cookies, X-SYNO-TOKEN) minus the body headers, REQUEST_METHOD=GET, no stdin.
func authenticate() (string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, authenticateCGI)
	for _, kv := range os.Environ() {
		switch {
		case strings.HasPrefix(kv, "CONTENT_LENGTH="), strings.HasPrefix(kv, "CONTENT_TYPE="),
			strings.HasPrefix(kv, "REQUEST_METHOD="):
		default:
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "REQUEST_METHOD=GET")
	out, err := cmd.Output()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return strings.TrimSpace(string(out)), 0
	case errors.As(err, &ee):
		return strings.TrimSpace(string(out)), ee.ExitCode()
	}
	return "", -1
}

// Admin returns the session's user when it is listed in the local administrators group, ErrDenied otherwise.
func (g *Gate) Admin() (string, error) {
	user, rc := g.Authenticate()
	user = strings.TrimSpace(user)
	if rc != 0 || user == "" {
		return "", ErrDenied
	}
	groups, err := g.Group()
	if err != nil {
		return "", ErrDenied
	}
	for _, line := range bytes.Split(groups, []byte("\n")) {
		f := strings.Split(string(line), ":")
		if len(f) != 4 || f[0] != "administrators" {
			continue
		}
		for _, m := range strings.Split(f[3], ",") {
			if m == user {
				return user, nil
			}
		}
	}
	return "", ErrDenied
}
