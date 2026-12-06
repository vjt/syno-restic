//go:build e2e

// Package e2e runs the API and the engine against the real restic and rclone and a local sshd, the engine as
// root: what only the real programs can judge (the key and the conf file our code writes, the password through
// `rclone obscure -`, RCLONE_CONFIG, RESTIC_PASSWORD, the authorize blob) and the pinned import from a staged
// bundle to a snapshot. The e2e job in .github/workflows/ci.yml prepares the machine and sets E2E_BINS (restic
// and rclone), E2E_ENGINE (syno-restic) and E2E_SSHD (the directory tools/e2e-sshd.sh set up).
package e2e

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vjt/syno-restic/internal/api"
	"github.com/vjt/syno-restic/internal/remote"
	"github.com/vjt/syno-restic/internal/run"
)

const (
	planID   = "e2e"
	source   = "/volume1/e2e/data"
	source2  = "/volume1/e2e/more"
	password = "correct horse battery staple"
)

// allow is a gate that lets every request through: the gate is not what this test measures.
type allow struct{}

func (allow) Admin() (string, error) { return "e2e", nil }

func mustEnv(t *testing.T, k string) string {
	t.Helper()
	v := os.Getenv(k)
	if v == "" {
		t.Fatalf("%s is not set: the e2e job in .github/workflows/ci.yml sets it", k)
	}
	return v
}

type apiError struct {
	Code   int    `json:"code"`
	Key    string `json:"key"`
	Detail string `json:"detail"`
}

// request sends one call through the CGI entry point, as DSM would, and returns the envelope's data or its error.
func request(t *testing.T, s *api.Server, method string, params any) (json.RawMessage, *apiError) {
	t.Helper()
	body, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"REQUEST_METHOD":    "POST",
		"CONTENT_TYPE":      "application/json",
		"HTTP_X_SYNO_TOKEN": "e2e",
		"QUERY_STRING":      "method=" + method,
		"CONTENT_LENGTH":    strconv.Itoa(len(body)),
	}
	var out bytes.Buffer
	s.ServeCGI(func(k string) string { return env[k] }, bytes.NewReader(body), &out)
	_, payload, ok := strings.Cut(out.String(), "\r\n\r\n")
	if !ok {
		t.Fatalf("%s: no end of headers in %q", method, out.String())
	}
	var reply struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
		Error   *apiError       `json:"error"`
	}
	if err := json.Unmarshal([]byte(payload), &reply); err != nil {
		t.Fatalf("%s: %v: %q", method, err, payload)
	}
	if !reply.Success {
		if reply.Error == nil {
			t.Fatalf("%s: a failure with no error: %q", method, payload)
		}
		return nil, reply.Error
	}
	return reply.Data, nil
}

// call is a request that must succeed; its data is decoded into out unless out is nil.
func call(t *testing.T, s *api.Server, method string, params, out any) {
	t.Helper()
	data, e := request(t, s, method, params)
	if e != nil {
		t.Fatalf("%s: error %d %s: %s", method, e.Code, e.Key, e.Detail)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s: %v: %s", method, err, data)
		}
	}
}

// sudo runs a command as root and returns its stdout: what the engine writes is root's, mode 0600 in 0700.
func sudo(t *testing.T, args ...string) string {
	t.Helper()
	var stderr bytes.Buffer
	cmd := exec.Command("sudo", append([]string{"-n"}, args...)...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("sudo %s: %v: %s", strings.Join(args, " "), err, stderr.String())
	}
	return string(out)
}

// stateDir makes a state dir as the install script leaves it: root's, 0711, the engine, restic and rclone copied
// into bin/ (0755), so that root executes nothing the test's user can write. It goes with sudo rm: the engine
// fills it with root's 0700 directories.
func stateDir(t *testing.T, engine, bins string) string {
	t.Helper()
	root, err := os.MkdirTemp("", "e2e-state-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if out, err := exec.Command("sudo", "-n", "rm", "-rf", root).CombinedOutput(); err != nil {
			t.Errorf("remove %s: %v: %s", root, err, out)
		}
	})
	sudo(t, "chown", "root:root", root)
	sudo(t, "chmod", "0711", root)
	sudo(t, "install", "-d", "-m", "0755", "-o", "root", "-g", "root", filepath.Join(root, "bin"))
	for name, src := range map[string]string{
		"syno-restic": engine,
		"restic":      filepath.Join(bins, "restic"),
		"rclone":      filepath.Join(bins, "rclone"),
	} {
		sudo(t, "install", "-m", "0755", "-o", "root", "-g", "root", src, filepath.Join(root, "bin", name))
	}
	return root
}

// backup runs the plan's backup as its task would, as root, and wants the exit code want. On another code it
// fails with the engine's log of that run.
func backup(t *testing.T, root, staged, sha string, want int) {
	t.Helper()
	cmd := exec.Command("sudo", "-n", filepath.Join(root, "bin", "syno-restic"), "run", "backup", planID,
		"--root", root, "--staged", staged, "--sha256", sha)
	out, err := cmd.CombinedOutput()
	t.Logf("engine --sha256 %.12s: %s", sha, bytes.TrimSpace(out))
	got := 0
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		got = ee.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("engine --sha256 %s: exit %d, want %d; its log:\n%s", sha, got, want, newestLog(t, root))
	}
}

// newestLog is the engine's log of its latest run.
func newestLog(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "logs", planID)
	names := strings.Fields(sudo(t, "ls", dir))
	if len(names) == 0 {
		return "(none)"
	}
	return sudo(t, "cat", filepath.Join(dir, names[len(names)-1]))
}

// installed is the digest of root's approved copy of the plan's bundle.
func installed(t *testing.T, root string) string {
	t.Helper()
	f := strings.Fields(sudo(t, "sha256sum", filepath.Join(root, "etc", planID, "bundle.json")))
	if len(f) == 0 {
		t.Fatal("sha256sum printed nothing")
	}
	return f[0]
}

// records reads the plan's run records.
func records(t *testing.T, root string) []run.Record {
	t.Helper()
	dir := filepath.Join(root, "runs", planID)
	var recs []run.Record
	for _, name := range strings.Fields(sudo(t, "ls", dir)) {
		var r run.Record
		if err := json.Unmarshal([]byte(sudo(t, "cat", filepath.Join(dir, name))), &r); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		recs = append(recs, r)
	}
	return recs
}

// trustKey adds a public key to the keys the sshd accepts.
func trustKey(t *testing.T, sshd, key string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(sshd, "authorized_keys"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(key + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// authorizeLink runs the authorize command as an admin pastes it into a shell, with --auth-no-open-browser added
// and the fetched rclone first in PATH, and returns the local link it prints. rclone is killed when the test ends.
func authorizeLink(t *testing.T, bins, command string) string {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exec "+command+" --auth-no-open-browser")
	cmd.Env = append(os.Environ(), "PATH="+bins+":"+os.Getenv("PATH"),
		"RCLONE_CONFIG="+filepath.Join(t.TempDir(), "rclone.conf"))
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		pr.Close()
	})
	lines := make(chan string)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	linkRE := regexp.MustCompile(`http://127\.0\.0\.1:53682/auth\?state=\S+`)
	var seen []string
	deadline := time.After(30 * time.Second)
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("rclone authorize ended without printing the link:\n%s", strings.Join(seen, "\n"))
			}
			seen = append(seen, line)
			if link := linkRE.FindString(line); link != "" {
				t.Logf("rclone authorize:\n%s", strings.Join(seen, "\n"))
				go func() {
					for range lines {
					}
				}()
				return link
			}
		case <-deadline:
			t.Fatalf("rclone authorize printed no link in 30 s:\n%s", strings.Join(seen, "\n"))
		}
	}
}

func TestEndToEnd(t *testing.T) {
	bins, engine, sshd := mustEnv(t, "E2E_BINS"), mustEnv(t, "E2E_ENGINE"), mustEnv(t, "E2E_SSHD")
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	s := &api.Server{Gate: allow{}, Version: "e2e", Var: t.TempDir(), Bin: bins, PackagesDir: t.TempDir(),
		Timeout: 60 * time.Second}
	root := stateDir(t, engine, bins)
	staged := filepath.Join(s.Var, "plans")
	repo := filepath.Join(t.TempDir(), "repo")
	plan := map[string]any{
		"id": planID, "name": "End to end", "sources": []string{source}, "excludes": []string{"*.tmp"},
		"retention": map[string]int{"daily": 7}, "upload_limit_kib": 0, "prune_max_repack": "",
		"dsm_config": false, "postgres": false, "check_subset": "",
	}
	var d1, d2, d3 string

	// Each step builds on the ones before it: the first failure ends the test.
	step := func(name string, f func(t *testing.T)) {
		if !t.Failed() {
			t.Run(name, f)
		}
	}

	step("sftp destination with a key", func(t *testing.T) {
		var saved struct {
			PublicKey string `json:"public_key"`
		}
		call(t, s, "destinations.save", map[string]any{"name": "e2e", "type": "sftp", "host": "127.0.0.1",
			"port": 2222, "user": me.Username, "auth": "key"}, &saved)
		if _, e := request(t, s, "destinations.test", map[string]string{"name": "e2e"}); e == nil || e.Code != 502 {
			t.Fatalf("destinations.test before the key is authorized: %+v, want a 502", e)
		}
		trustKey(t, sshd, saved.PublicKey)
		if _, e := request(t, s, "destinations.test", map[string]string{"name": "e2e"}); e != nil {
			t.Fatalf("destinations.test: %d %s: %s\nsshd log:\n%s", e.Code, e.Key, e.Detail,
				sudo(t, "cat", filepath.Join(sshd, "sshd.log")))
		}
	})

	step("sftp password through rclone obscure", func(t *testing.T) {
		const secret = "e2e sftp pässword"
		call(t, s, "destinations.save", map[string]any{"name": "e2e-pass", "type": "sftp", "host": "127.0.0.1",
			"port": 2222, "user": me.Username, "auth": "password", "password": secret}, nil)
		r, err := remote.ReadConf(filepath.Join(s.Var, "remotes", "e2e-pass.conf"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(filepath.Join(bins, "rclone"), "reveal", r.Options["pass"]).Output()
		if err != nil {
			t.Fatalf("rclone reveal: %v", err)
		}
		if got := strings.TrimSuffix(string(out), "\n"); got != secret {
			t.Fatalf("the stored pass reveals %q, want %q", got, secret)
		}
	})

	step("repository", func(t *testing.T) {
		probe := func(pw string) string {
			var r struct {
				State string `json:"state"`
			}
			call(t, s, "repo.probe", map[string]string{"destination": "e2e", "path": repo, "password": pw}, &r)
			return r.State
		}
		if got := probe(password); got != "absent" {
			t.Fatalf("probe before init: %q, want absent", got)
		}
		call(t, s, "repo.init", map[string]string{"destination": "e2e", "path": repo, "password": password}, nil)
		if got := probe(password); got != "ok" {
			t.Fatalf("probe with the password: %q, want ok", got)
		}
		if got := probe("not the password"); got != "locked" {
			t.Fatalf("probe with another password: %q, want locked", got)
		}
	})

	step("approved plan backs up", func(t *testing.T) {
		var r struct {
			SHA256 string `json:"sha256"`
		}
		call(t, s, "plans.save", map[string]any{"create": true, "plan": plan, "destination": "e2e", "path": repo,
			"password": password}, &r)
		d1 = r.SHA256
		backup(t, root, staged, d1, 0)
		if got := installed(t, root); got != d1 {
			t.Fatalf("installed bundle %s, want D1 %s", got, d1)
		}
		recs := records(t, root)
		if len(recs) != 1 || recs[0].Summary == nil || recs[0].Summary.SnapshotID == "" {
			t.Fatalf("run records %+v, want one with a snapshot id", recs)
		}
	})

	step("an edit runs once approved", func(t *testing.T) {
		plan["excludes"] = []string{"*.tmp", "*.bak"}
		var r struct {
			SHA256 string `json:"sha256"`
		}
		call(t, s, "plans.save", map[string]any{"create": false, "plan": plan, "destination": "", "path": "",
			"password": ""}, &r)
		d2 = r.SHA256
		if d2 == d1 {
			t.Fatalf("the edit kept the digest %s", d1)
		}
		backup(t, root, staged, d1, 0)
		if got := installed(t, root); got != d1 {
			t.Fatalf("--sha256 D1 with D2 staged: installed %s, want D1 %s", got, d1)
		}
		backup(t, root, staged, d2, 0)
		if got := installed(t, root); got != d2 {
			t.Fatalf("--sha256 D2: installed %s, want D2 %s", got, d2)
		}
	})

	step("a changed source list keeps the parent snapshot", func(t *testing.T) {
		plan["sources"] = []string{source, source2}
		var r struct {
			SHA256 string `json:"sha256"`
		}
		call(t, s, "plans.save", map[string]any{"create": false, "plan": plan, "destination": "", "path": "",
			"password": ""}, &r)
		d3 = r.SHA256
		backup(t, root, staged, d3, 0)
		recs := records(t, root)
		sum := recs[len(recs)-1].Summary
		if sum == nil || sum.FilesNew != 1 || sum.FilesUnmodified != 2 {
			t.Fatalf("newest run summary %+v, want files_new 1 and files_unmodified 2: no parent snapshot", sum)
		}
	})

	step("a staged file that is not the approved one is refused", func(t *testing.T) {
		f, err := os.OpenFile(filepath.Join(staged, planID+".json"), os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(" "); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		bundle := filepath.Join(root, "etc", planID, "bundle.json")
		sudo(t, "rm", bundle)
		backup(t, root, staged, d3, 2)
		if exec.Command("sudo", "-n", "test", "-e", bundle).Run() == nil {
			t.Fatal("the refused bundle was installed")
		}
	})

	step("drive authorize command", func(t *testing.T) {
		var r struct {
			Command string `json:"command"`
		}
		call(t, s, "destinations.authorize", map[string]string{"client_id": "e2e-client",
			"client_secret": "e2e-secret", "scope": "drive.file"}, &r)
		link := authorizeLink(t, bins, r.Command)
		client := &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		resp, err := client.Get(link)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		loc := resp.Header.Get("Location")
		t.Logf("%s answers %d, Location: %s", link, resp.StatusCode, loc)
		if resp.StatusCode/100 != 3 || !strings.Contains(loc, "client_id=e2e-client") || !strings.Contains(loc, "drive.file") {
			t.Fatal("want a redirect to an authorization URL carrying client_id=e2e-client and the drive.file scope")
		}
	})
}
