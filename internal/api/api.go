// Package api is the package's CGI: one POST per call, answered with DSM's WebAPI envelope. Nothing runs
// before the admin gate passes: no body parsed (a refusal only discards it), no file touched, no subprocess but
// the gate's own.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const maxBody = 1 << 20

var methodRe = regexp.MustCompile(`^[a-z]+(\.[a-z]+)*$`)

// Error is a handler's way to answer with a specific code and key; any other error is a 500 with no detail.
type Error struct {
	Code        int
	Key, Detail string
}

func (e *Error) Error() string {
	return fmt.Sprintf("api error %d %s %s", e.Code, e.Key, e.Detail)
}

// Handler serves one method. params is the request body, already known to be one JSON object.
type Handler func(ctx context.Context, s *Server, params json.RawMessage) (any, error)

// handlers maps method names to their handlers; each file that adds methods registers them in an init.
var handlers = map[string]Handler{"status": status}

// Server carries what the handlers need. Gate decides who may call; the rest is where things live, and Host is this
// NAS's name as restic records it in a snapshot.
type Server struct {
	Gate interface {
		Admin() (string, error)
	}
	Version, Var, Bin, StateDir, PackagesDir, Host string
	Timeout                                        time.Duration
}

type userKey struct{}

// User is the administrator the request was authorised as; handlers read it from their context.
func User(ctx context.Context) string {
	u, _ := ctx.Value(userKey{}).(string)
	return u
}

// ServeCGI answers one CGI request. env reads the CGI environment, body is stdin. Every reply sent before the body
// is read (105, 103) first discards it, as readObject does before its 101 for a body over maxBody.
func (s *Server) ServeCGI(env func(string) string, body io.Reader, w io.Writer) {
	refuse := func(e *Error) {
		discard(env("CONTENT_LENGTH"), body)
		reply(w, nil, e)
	}
	if env("REQUEST_METHOD") != "POST" || !isJSON(env("CONTENT_TYPE")) || env("HTTP_X_SYNO_TOKEN") == "" {
		refuse(&Error{Code: 105})
		return
	}
	user, err := s.Gate.Admin()
	if err != nil {
		refuse(&Error{Code: 105})
		return
	}
	q, _ := url.ParseQuery(env("QUERY_STRING"))
	name := q.Get("method")
	if !methodRe.MatchString(name) {
		refuse(&Error{Code: 103, Key: "method"})
		return
	}
	h, ok := handlers[name]
	if !ok {
		refuse(&Error{Code: 103, Key: "method"})
		return
	}
	params, err := readObject(env("CONTENT_LENGTH"), body)
	if err != nil {
		reply(w, nil, err)
		return
	}
	ctx := context.WithValue(context.Background(), userKey{}, user)
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	data, err := call(ctx, h, s, params)
	reply(w, data, err)
}

// isJSON accepts application/json with any parameters.
func isJSON(ct string) bool {
	base, _, _ := strings.Cut(ct, ";")
	return strings.TrimSpace(base) == "application/json"
}

// discard drops min(CONTENT_LENGTH, maxBody) bytes of the body unparsed; a missing, invalid or non-positive length
// drops nothing. DSM's web server cuts the reply to a request whose body the CGI left unread (HTTP/2 stream reset,
// HTTP/1.1 missing last chunk), which a browser may report as a network error instead of the reply.
func discard(length string, body io.Reader) {
	if n, err := strconv.Atoi(length); err == nil && n > 0 {
		io.CopyN(io.Discard, body, int64(min(n, maxBody)))
	}
}

// readObject reads exactly CONTENT_LENGTH bytes (at most maxBody) and requires one JSON object. A body over maxBody
// is discarded up to maxBody, unparsed, before the 101.
func readObject(length string, body io.Reader) (json.RawMessage, error) {
	bad := &Error{Code: 101, Key: "body"}
	n, err := strconv.Atoi(length)
	if err != nil || n <= 0 {
		return nil, bad
	}
	if n > maxBody {
		discard(length, body)
		return nil, bad
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(body, buf); err != nil {
		return nil, bad
	}
	if !bytes.HasPrefix(bytes.TrimSpace(buf), []byte("{")) {
		return nil, bad
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(buf, &obj) != nil {
		return nil, bad
	}
	return buf, nil
}

// call runs a handler, turning a panic into a 500.
func call(ctx context.Context, h Handler, s *Server, params json.RawMessage) (data any, err error) {
	defer func() {
		if recover() != nil {
			data, err = nil, &Error{Code: 500, Key: "internal"}
		}
	}()
	return h(ctx, s, params)
}

// reply writes the response: headers, a blank line, the envelope. An error that is not an *Error is a bare 500:
// its text never leaves the process.
func reply(w io.Writer, data any, err error) {
	var env struct {
		Success bool `json:"success"`
		Data    any  `json:"data,omitempty"`
		Error   *struct {
			Code   int    `json:"code"`
			Key    string `json:"key,omitempty"`
			Detail string `json:"detail,omitempty"`
		} `json:"error,omitempty"`
	}
	if err == nil {
		env.Success, env.Data = true, data
		if data == nil {
			env.Data = struct{}{}
		}
	} else {
		var e *Error
		if !errors.As(err, &e) {
			e = &Error{Code: 500, Key: "internal"}
		}
		env.Error = &struct {
			Code   int    `json:"code"`
			Key    string `json:"key,omitempty"`
			Detail string `json:"detail,omitempty"`
		}{e.Code, e.Key, e.Detail}
	}
	out, merr := json.Marshal(env)
	if merr != nil {
		out = []byte(`{"success":false,"error":{"code":500,"key":"internal"}}`)
	}
	fmt.Fprint(w, "Status: 200 OK\r\nContent-Type: application/json\r\nCache-Control: no-store\r\n\r\n")
	w.Write(out)
	fmt.Fprint(w, "\n")
}

// status says what is installed: the version, who is asking, where the state dir is, and the digest of each
// engine binary as recorded in <StateDir>/bin/SHA256SUMS (written by the install script; "" for a binary with
// no valid line), which is how the page knows whether the engine is current. The binaries are never opened.
func status(ctx context.Context, s *Server, _ json.RawMessage) (any, error) {
	engine := map[string]string{"syno-restic": "", "restic": "", "rclone": ""}
	if s.StateDir != "" {
		for name, sum := range readManifest(filepath.Join(s.StateDir, "bin", "SHA256SUMS")) {
			engine[name] = sum
		}
	}
	return map[string]any{"version": s.Version, "user": User(ctx), "state_dir": s.StateDir, "engine": engine}, nil
}

const maxManifest = 4 << 10

var manifestRe = regexp.MustCompile(`^([0-9a-f]{64})  (syno-restic|restic|rclone)$`)

// readManifest parses the manifest; a missing, unreadable or over-4 KiB file yields nothing.
func readManifest(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifest+1))
	if err != nil || len(b) > maxManifest {
		return nil
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if m := manifestRe.FindStringSubmatch(line); m != nil {
			out[m[2]] = m[1]
		}
	}
	return out
}
