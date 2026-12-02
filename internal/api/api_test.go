package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vjt/syno-restic/internal/dsmauth"
)

type fakeGate struct {
	user  string
	deny  bool
	calls int
}

func (g *fakeGate) Admin() (string, error) {
	g.calls++
	if g.deny {
		return "", dsmauth.ErrDenied
	}
	return g.user, nil
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

type request struct {
	method, ctype, token, query, length, body string
}

func goodRequest(query, body string) request {
	return request{"POST", "application/json", "tok", "method=" + query, "", body}
}

func (r request) env(k string) string {
	switch k {
	case "REQUEST_METHOD":
		return r.method
	case "CONTENT_TYPE":
		return r.ctype
	case "HTTP_X_SYNO_TOKEN":
		return r.token
	case "QUERY_STRING":
		return r.query
	case "CONTENT_LENGTH":
		return r.length
	}
	return ""
}

type envelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code   int    `json:"code"`
		Key    string `json:"key"`
		Detail string `json:"detail"`
	} `json:"error"`
}

// serve runs one request and returns the parsed envelope, the raw output and how many body bytes were read.
func serve(t *testing.T, s *Server, r request) (envelope, string, int) {
	t.Helper()
	if r.length == "" {
		r.length = itoa(len(r.body))
	}
	body := &countingReader{r: strings.NewReader(r.body)}
	var out strings.Builder
	s.ServeCGI(r.env, body, &out)
	head, rest, ok := strings.Cut(out.String(), "\r\n\r\n")
	if !ok {
		t.Fatalf("no blank line after headers: %q", out.String())
	}
	if head != "Status: 200 OK\r\nContent-Type: application/json\r\nCache-Control: no-store" {
		t.Fatalf("headers: %q", head)
	}
	var e envelope
	if err := json.Unmarshal([]byte(rest), &e); err != nil {
		t.Fatalf("envelope %q: %v", rest, err)
	}
	return e, out.String(), body.n
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func wantCode(t *testing.T, e envelope, code int) {
	t.Helper()
	if e.Success || e.Error == nil || e.Error.Code != code {
		t.Fatalf("want error %d, got %+v", code, e)
	}
}

func testServer(g *fakeGate) *Server {
	return &Server{Gate: g, Version: "9.9", StateDir: "/nonexistent"}
}

func TestRefusalsBeforeTheGate(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(*request)
	}{
		{"GET", func(r *request) { r.method = "GET" }},
		{"no method", func(r *request) { r.method = "" }},
		{"text/plain", func(r *request) { r.ctype = "text/plain" }},
		{"no content type", func(r *request) { r.ctype = "" }},
		{"form", func(r *request) { r.ctype = "application/x-www-form-urlencoded" }},
		{"no token", func(r *request) { r.token = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &fakeGate{user: "alice"}
			r := goodRequest("status", "{}")
			tc.mut(&r)
			e, out, read := serve(t, testServer(g), r)
			wantCode(t, e, 105)
			if g.calls != 0 || read != 0 {
				t.Fatalf("gate calls %d, body bytes read %d", g.calls, read)
			}
			if strings.Contains(out, `"key"`) || strings.Contains(out, `"detail"`) {
				t.Fatalf("a refusal says more than the code: %q", out)
			}
		})
	}
}

func TestContentTypeParametersIgnored(t *testing.T) {
	g := &fakeGate{user: "alice"}
	r := goodRequest("status", "{}")
	r.ctype = "application/json; charset=UTF-8"
	e, _, _ := serve(t, testServer(g), r)
	if !e.Success {
		t.Fatalf("%+v", e)
	}
}

func TestGateDenies(t *testing.T) {
	called := 0
	handlers["probe"] = func(context.Context, *Server, json.RawMessage) (any, error) { called++; return nil, nil }
	defer delete(handlers, "probe")
	g := &fakeGate{deny: true}
	e, _, read := serve(t, testServer(g), goodRequest("probe", "{}"))
	wantCode(t, e, 105)
	if called != 0 || read != 0 || g.calls != 1 {
		t.Fatalf("handler calls %d, body read %d, gate calls %d", called, read, g.calls)
	}
}

func TestMethodName(t *testing.T) {
	for _, q := range []string{"nope", "../x", "", "Status", "status.", ".status", "a..b", "status%0A", "a_b", "x y"} {
		g := &fakeGate{user: "alice"}
		e, _, _ := serve(t, testServer(g), goodRequest(q, "{}"))
		wantCode(t, e, 103)
	}
}

func TestBody(t *testing.T) {
	for _, tc := range []struct{ name, body, length string }{
		{"array", "[1]", ""},
		{"null", "null", ""},
		{"string", `"x"`, ""},
		{"empty", "", ""},
		{"truncated", `{"a":`, ""},
		{"trailing", `{} {}`, ""},
		{"no length", "{}", "-"},
		{"bad length", "{}", "abc"},
		{"negative length", "{}", "-5"},
		{"over a megabyte", "{}", "2097152"},
		{"one over", "{}", "1048577"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &fakeGate{user: "alice"}
			r := goodRequest("status", tc.body)
			r.length = tc.length
			if tc.length == "-" {
				r.length = ""
			}
			var e envelope
			var read int
			if tc.length == "-" {
				e, _, read = serveNoLength(t, testServer(g), r)
			} else {
				e, _, read = serve(t, testServer(g), r)
			}
			wantCode(t, e, 101)
			if tc.length == "2097152" || tc.length == "1048577" {
				if read != 0 {
					t.Fatalf("read %d bytes of an oversized body", read)
				}
			}
		})
	}
}

// serveNoLength is serve with CONTENT_LENGTH left empty.
func serveNoLength(t *testing.T, s *Server, r request) (envelope, string, int) {
	t.Helper()
	body := &countingReader{r: strings.NewReader(r.body)}
	var out strings.Builder
	s.ServeCGI(r.env, body, &out)
	_, rest, _ := strings.Cut(out.String(), "\r\n\r\n")
	var e envelope
	if err := json.Unmarshal([]byte(rest), &e); err != nil {
		t.Fatalf("%q: %v", rest, err)
	}
	return e, out.String(), body.n
}

const hexA = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

// statusEngine serves `status` with sums as bin/SHA256SUMS (nil: no file) and returns the engine map.
func statusEngine(t *testing.T, sums []byte, binaries map[string]string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if sums != nil {
		if err := os.WriteFile(filepath.Join(dir, "bin", "SHA256SUMS"), sums, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for n, c := range binaries {
		if err := os.WriteFile(filepath.Join(dir, "bin", n), []byte(c), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{Gate: &fakeGate{user: "alice"}, Version: "9.9", StateDir: dir}
	e, _, _ := serve(t, s, goodRequest("status", "{}"))
	if !e.Success {
		t.Fatalf("%+v", e)
	}
	var d struct {
		Version  string            `json:"version"`
		User     string            `json:"user"`
		StateDir string            `json:"state_dir"`
		Engine   map[string]string `json:"engine"`
	}
	if err := json.Unmarshal(e.Data, &d); err != nil {
		t.Fatal(err)
	}
	if d.Version != "9.9" || d.User != "alice" || d.StateDir != dir || len(d.Engine) != 3 {
		t.Fatalf("%+v", d)
	}
	return d.Engine
}

func wantEngine(t *testing.T, got map[string]string, syno, restic, rclone string) {
	t.Helper()
	if got["syno-restic"] != syno || got["restic"] != restic || got["rclone"] != rclone {
		t.Fatalf("engine %v, want %q %q %q", got, syno, restic, rclone)
	}
}

func TestStatusReadsManifest(t *testing.T) {
	wantEngine(t, statusEngine(t, []byte(hexA+"  restic\n"), nil), "", hexA, "")
}

func TestStatusManifestNeverHashesBinaries(t *testing.T) {
	wantEngine(t, statusEngine(t, []byte(hexA+"  restic\n"), map[string]string{"restic": "not hello"}), "", hexA, "")
}

func TestStatusMalformedLines(t *testing.T) {
	for name, line := range map[string]string{
		"63 hex":    hexA[:63] + "  restic\n",
		"upper":     strings.ToUpper(hexA) + "  restic\n",
		"one space": hexA + " restic\n",
		"path":      hexA + "  bin/restic\n",
		"unknown":   hexA + "  other\n",
	} {
		t.Run(name, func(t *testing.T) {
			wantEngine(t, statusEngine(t, []byte(line), nil), "", "", "")
		})
	}
}

func TestStatusNoManifest(t *testing.T) {
	wantEngine(t, statusEngine(t, nil, nil), "", "", "")
}

func TestStatusManifestOver4KiB(t *testing.T) {
	big := hexA + "  restic\n" + strings.Repeat("#", 4096)
	wantEngine(t, statusEngine(t, []byte(big), nil), "", "", "")
}

func TestHandlerErrorAndSuccess(t *testing.T) {
	handlers["exists"] = func(context.Context, *Server, json.RawMessage) (any, error) {
		return nil, &Error{Code: 409, Key: "exists"}
	}
	handlers["wrapped"] = func(context.Context, *Server, json.RawMessage) (any, error) {
		return nil, errors.Join(errors.New("x"), &Error{Code: 404, Key: "gone", Detail: "d"})
	}
	handlers["plain"] = func(context.Context, *Server, json.RawMessage) (any, error) {
		return nil, errors.New("secret-looking internal detail")
	}
	handlers["echo"] = func(_ context.Context, _ *Server, p json.RawMessage) (any, error) {
		return map[string]any{"got": p}, nil
	}
	defer func() {
		for _, k := range []string{"exists", "wrapped", "plain", "echo"} {
			delete(handlers, k)
		}
	}()
	s := testServer(&fakeGate{user: "alice"})

	e, _, _ := serve(t, s, goodRequest("exists", "{}"))
	wantCode(t, e, 409)
	if e.Error.Key != "exists" {
		t.Fatalf("%+v", e.Error)
	}
	e, _, _ = serve(t, s, goodRequest("wrapped", "{}"))
	wantCode(t, e, 404)
	if e.Error.Key != "gone" || e.Error.Detail != "d" {
		t.Fatalf("%+v", e.Error)
	}
	e, out, _ := serve(t, s, goodRequest("plain", "{}"))
	wantCode(t, e, 500)
	if strings.Contains(out, "secret-looking") {
		t.Fatalf("an unclassified error leaked: %q", out)
	}
	e, _, _ = serve(t, s, goodRequest("echo", `{"a": 1}`))
	if !e.Success || string(e.Data) != `{"got":{"a":1}}` {
		t.Fatalf("%+v %s", e, e.Data)
	}
}

func TestHandlerPanic(t *testing.T) {
	handlers["boom"] = func(context.Context, *Server, json.RawMessage) (any, error) { panic("kaboom") }
	defer delete(handlers, "boom")
	e, out, _ := serve(t, testServer(&fakeGate{user: "alice"}), goodRequest("boom", "{}"))
	wantCode(t, e, 500)
	if strings.Contains(out, "kaboom") {
		t.Fatalf("panic value leaked: %q", out)
	}
}

func TestHandlerContextHasUserAndDeadline(t *testing.T) {
	handlers["ctx"] = func(ctx context.Context, _ *Server, _ json.RawMessage) (any, error) {
		_, hasDeadline := ctx.Deadline()
		return map[string]any{"user": User(ctx), "deadline": hasDeadline}, nil
	}
	defer delete(handlers, "ctx")
	s := testServer(&fakeGate{user: "alice"})
	s.Timeout = 1e9
	e, _, _ := serve(t, s, goodRequest("ctx", "{}"))
	if string(e.Data) != `{"deadline":true,"user":"alice"}` {
		t.Fatalf("%s", e.Data)
	}
}
