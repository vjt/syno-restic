package run

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/dumps"
	"github.com/vjt/syno-restic/internal/lock"
	"github.com/vjt/syno-restic/internal/restic"
)

// TestHelperHold is not a test: the tests below run it in a child process,
// which takes the lock, prints a ready line and holds it until stdin closes.
func TestHelperHold(t *testing.T) {
	dir := os.Getenv("RUN_HELPER_DIR")
	if dir == "" {
		return
	}
	l, err := lock.Acquire(dir, os.Getenv("RUN_HELPER_PLAN"))
	if err != nil {
		fmt.Printf("error: %v\n", err)
		return
	}
	fmt.Println("ready")
	_, _ = bufio.NewReader(os.Stdin).ReadByte()
	_ = l.Release()
}

func startHolder(t *testing.T, dir, plan string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperHold$")
	cmd.Env = append(os.Environ(), "RUN_HELPER_DIR="+dir, "RUN_HELPER_PLAN="+plan)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || line != "ready\n" {
		_ = stdin.Close()
		_ = cmd.Wait()
		t.Fatalf("helper not ready: %q, %v", line, err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	})
}

type fixture struct {
	env     Env
	bundle  *config.Bundle // what env.Open returns
	opened  int            // env.Open calls
	stderr  *bytes.Buffer
	resticL string // FAKE_RESTIC_LOG
}

const bundlePassword = "pw-from-the-bundle"

const summaryLine = `{"message_type":"summary","files_new":2,"files_changed":0,"files_unmodified":5,` +
	`"data_added":1234,"total_bytes_processed":5678,"total_duration":1.5,"snapshot_id":"abc123"}`

func abs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setOwner(t *testing.T, uid uint32) {
	t.Helper()
	old := config.StatOwner
	config.StatOwner = func(os.FileInfo) (uint32, bool) { return uid, true }
	t.Cleanup(func() { config.StatOwner = old })
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	setOwner(t, 0)
	root := t.TempDir()
	fsroot := t.TempDir()
	write(t, filepath.Join(fsroot, "volume1", "share", "file"), "data")
	write(t, filepath.Join(root, "etc", "p1", "bundle.json"), "{}")
	conf := filepath.Join(root, "etc", "p1", "rclone.conf")
	write(t, conf, "[remote]")
	pk := filepath.Join(t.TempDir(), "packages")
	if err := os.MkdirAll(filepath.Join(pk, "Alpha"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "backup.json")
	write(t, script, `{"message_type":"status","percent_done":0.1}`+"\n"+
		`{"message_type":"status","percent_done":0.9}`+"\n"+summaryLine+"\n")
	rlog := filepath.Join(t.TempDir(), "restic.log")
	t.Setenv("FAKE_RESTIC_LOG", rlog)
	t.Setenv("FAKE_RESTIC_SCRIPT", script)
	stderr := &bytes.Buffer{}
	f := &fixture{
		stderr:  stderr,
		resticL: rlog,
		bundle: &config.Bundle{
			Version: config.BundleVersion,
			Plan: config.Plan{
				ID: "p1", Repository: "rclone:remote:repo", Sources: []string{"/volume1/share"},
				Retention: config.Retention{Daily: 7}, DSMConfig: true,
			},
			Password: bundlePassword,
		},
		env: Env{
			Root: root, Host: "nas", Now: time.Now, FSRoot: fsroot, Stderr: stderr,
			Restic: &restic.Restic{ // a template: the bundle gives Repo, Password and RcloneConfig
				Bin: abs(t, "testdata/fake-restic"), Rclone: "rclone",
				CacheDir: filepath.Join(root, "cache"), TmpDir: filepath.Join(root, "tmp"),
			},
			Tools: dumps.Tools{
				Synoconfbkp: abs(t, "../dumps/testdata/fake-synoconfbkp"),
				Su:          abs(t, "../dumps/testdata/fake-su"),
				PackagesDir: pk,
			},
			Mounts: func() (io.Reader, error) { return strings.NewReader(""), nil },
		},
	}
	f.env.Open = func(id string) (*config.Bundle, string, error) {
		f.opened++
		if id != f.bundle.Plan.ID {
			t.Errorf("Open(%q), want %q", id, f.bundle.Plan.ID)
		}
		return f.bundle, conf, nil
	}
	return f
}

func (f *fixture) resticCalls(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(f.resticL)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func (f *fixture) called(t *testing.T, sub string) bool {
	t.Helper()
	for _, c := range f.resticCalls(t) {
		if strings.Contains(" "+c+" ", " "+sub+" ") {
			return true
		}
	}
	return false
}

func (f *fixture) records(t *testing.T) []map[string]any {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(f.env.Root, "runs", "p1", "*.json"))
	var out []map[string]any
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		out = append(out, m)
	}
	return out
}

func (f *fixture) onlyRecord(t *testing.T) map[string]any {
	t.Helper()
	recs := f.records(t)
	if len(recs) != 1 {
		t.Fatalf("%d run records, want 1", len(recs))
	}
	return recs[0]
}

func (f *fixture) logText(t *testing.T) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(f.env.Root, "logs", "p1", "*.log"))
	if len(files) != 1 {
		t.Fatalf("%d log files, want 1", len(files))
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) lockFree(t *testing.T) {
	t.Helper()
	l, err := lock.Acquire(filepath.Join(f.env.Root, "run"), "p1")
	if err != nil {
		t.Fatalf("lock not re-acquirable: %v", err)
	}
	_ = l.Release()
}

func TestBackupHappyPath(t *testing.T) {
	f := newFixture(t)
	if rc := Backup(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d, stderr %q", rc, f.stderr)
	}
	rec := f.onlyRecord(t)
	sum, _ := rec["summary"].(map[string]any)
	if rec["plan"] != "p1" || rec["op"] != "backup" || rec["exit_code"] != float64(0) || rec["error"] != "" ||
		sum["snapshot_id"] != "abc123" {
		t.Errorf("record = %v", rec)
	}
	for _, k := range []string{"started", "finished", "forget_error"} {
		if _, ok := rec[k]; !ok {
			t.Errorf("record has no %q: %v", k, rec)
		}
	}
	calls := f.resticCalls(t)
	if len(calls) != 3 || !strings.Contains(calls[0], " unlock") || !strings.Contains(calls[1], " backup ") ||
		!strings.Contains(calls[2], "forget --host nas --tag plan:p1") {
		t.Errorf("restic calls = %q", calls)
	}
	for _, c := range calls {
		if !strings.HasPrefix(c, "-r rclone:remote:repo ") {
			t.Errorf("restic call not on the bundle's repository: %q", c)
		}
	}
	if f.opened != 1 {
		t.Errorf("Open called %d times, want 1", f.opened)
	}
	if !strings.Contains(calls[1], filepath.Join(f.env.Root, "dumps", "p1")) {
		t.Errorf("backup call does not carry the dumps dir: %q", calls[1])
	}
	if _, err := os.Stat(filepath.Join(f.env.Root, "dumps", "p1", "dsm-config.dss")); err != nil {
		t.Errorf("dumps not staged: %v", err)
	}
	if got := f.logText(t); !strings.Contains(got, "fake forget output") {
		t.Errorf("log lacks restic's output: %q", got)
	}
	if !strings.Contains(f.stderr.String(), "abc123") {
		t.Errorf("stderr has no result line with the snapshot: %q", f.stderr)
	}
	if _, err := os.Stat(filepath.Join(f.env.Root, "run", "p1.progress")); err != nil {
		t.Errorf("progress file: %v", err)
	}
	if fi, err := os.Stat(filepath.Join(f.env.Root, "tmp")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("tmp dir: %v, %v", fi, err)
	}
	f.lockFree(t)
}

// The ACL dump is always staged and backed up, read under FSRoot; a path it
// cannot read is named in the log, and the backup goes on.
func TestBackupACLDump(t *testing.T) {
	f := newFixture(t)
	f.bundle.Plan.DSMConfig = false
	f.env.Tools.Probe = func(p string) (dumps.ACL, error) {
		if p == filepath.Join(f.env.FSRoot, "volume1", "share", "file") {
			return dumps.ACL{}, syscall.EIO
		}
		return dumps.ACL{Linux: true}, nil
	}
	if rc := Backup(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d, stderr %q", rc, f.stderr)
	}
	calls := f.resticCalls(t)
	if len(calls) != 3 || !strings.Contains(calls[1], filepath.Join(f.env.Root, "dumps", "p1")) {
		t.Errorf("backup call does not carry the dumps dir: %q", calls)
	}
	b, err := os.ReadFile(filepath.Join(f.env.Root, "dumps", "p1", "syno-acl.txt"))
	if err != nil || !strings.Contains(string(b), `share "/volume1/share" linux`) ||
		!strings.Contains(string(b), `error "/volume1/share/file"`) {
		t.Errorf("ACL dump = %q, %v", b, err)
	}
	if got := f.logText(t); !strings.Contains(got, "ACL dump: /volume1/share/file: input/output error") {
		t.Errorf("log does not name the unread path: %q", got)
	}
}

func TestBackupResticFailure(t *testing.T) {
	f := newFixture(t)
	script := filepath.Join(t.TempDir(), "two-status.json")
	write(t, script, `{"message_type":"status","percent_done":0.1}`+"\n"+`{"message_type":"status","percent_done":0.2}`+"\n")
	t.Setenv("FAKE_RESTIC_SCRIPT", script)
	t.Setenv("FAKE_RESTIC_EXIT", "1")
	t.Setenv("FAKE_RESTIC_STDERR", `{"message_type":"exit_error","code":1,"message":"boom"}`)
	if rc := Backup(context.Background(), f.env, "p1"); rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
	rec := f.onlyRecord(t)
	if e, _ := rec["error"].(string); !strings.Contains(e, "boom") || rec["exit_code"] != float64(1) {
		t.Errorf("record = %v", rec)
	}
	if sum, _ := rec["summary"].(map[string]any); sum["snapshot_id"] != "" {
		t.Errorf("failed backup has a snapshot id: %v", sum)
	}
	if f.called(t, "forget") {
		t.Error("forget ran after a failed backup")
	}
	if !strings.Contains(f.stderr.String(), "boom") {
		t.Errorf("stderr lacks the error: %q", f.stderr)
	}
	f.lockFree(t)
	if _, err := os.Stat(filepath.Join(f.env.Root, "run", "p1.progress")); err != nil {
		t.Errorf("progress file: %v", err)
	}
}

func TestBackupExit3IsSavedAndForgets(t *testing.T) {
	f := newFixture(t)
	t.Setenv("FAKE_RESTIC_EXIT", "3")
	t.Setenv("FAKE_RESTIC_STDERR", `{"message_type":"error","error":{"message":"permission denied"},"item":"/volume1/share/x"}`)
	if rc := Backup(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if !f.called(t, "forget") {
		t.Errorf("forget not called: %q", f.resticCalls(t))
	}
	sum, _ := f.onlyRecord(t)["summary"].(map[string]any)
	if errs, _ := sum["errors"].([]any); sum["exit_code"] != float64(3) || len(errs) != 1 {
		t.Errorf("summary = %v", sum)
	}
}

func TestForgetFailureKeepsExit0(t *testing.T) {
	f := newFixture(t)
	t.Setenv("FAKE_RESTIC_FORGET_EXIT", "1")
	if rc := Backup(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	rec := f.onlyRecord(t)
	if e, _ := rec["forget_error"].(string); e == "" {
		t.Errorf("record has no forget_error: %v", rec)
	}
	if rec["error"] != "" || rec["exit_code"] != float64(0) {
		t.Errorf("record = %v", rec)
	}
	if got := f.logText(t); !strings.Contains(got, "forget") {
		t.Errorf("log: %q", got)
	}
}

func TestBusyLock(t *testing.T) {
	for _, c := range []struct {
		name string
		age  time.Duration
		want int
		msg  string
	}{
		{"progressing", time.Hour, 0, "another run is making progress"},
		{"stalled", 25 * time.Hour, 1, "stalled since"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			runDir := filepath.Join(f.env.Root, "run")
			if err := os.MkdirAll(runDir, 0o700); err != nil {
				t.Fatal(err)
			}
			startHolder(t, runDir, "p1")
			old := time.Now().Add(-c.age)
			if err := os.Chtimes(filepath.Join(runDir, "p1.progress"), old, old); err != nil {
				t.Fatal(err)
			}
			if rc := Backup(context.Background(), f.env, "p1"); rc != c.want {
				t.Fatalf("rc = %d, want %d", rc, c.want)
			}
			if !strings.Contains(f.stderr.String(), c.msg) {
				t.Errorf("stderr = %q, want %q", f.stderr, c.msg)
			}
			if f.resticCalls(t) != nil {
				t.Errorf("restic ran against a held lock: %q", f.resticCalls(t))
			}
			if f.opened != 0 {
				t.Error("the bundle was opened with the lock held by another run")
			}
		})
	}
}

func TestSecretOwnedByNonRootRefused(t *testing.T) {
	f := newFixture(t)
	setOwner(t, 1000)
	if rc := Backup(context.Background(), f.env, "p1"); rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	if f.resticCalls(t) != nil {
		t.Error("restic ran")
	}
	if !strings.Contains(f.stderr.String(), "bundle.json") {
		t.Errorf("stderr = %q", f.stderr)
	}
	if e, _ := f.onlyRecord(t)["error"].(string); !strings.Contains(e, "bundle.json") {
		t.Errorf("record error = %q", e)
	}
}

func TestWritableRcloneConfRefused(t *testing.T) {
	f := newFixture(t)
	if err := os.Chmod(filepath.Join(f.env.Root, "etc", "p1", "rclone.conf"), 0o664); err != nil {
		t.Fatal(err)
	}
	if rc := Backup(context.Background(), f.env, "p1"); rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	if f.resticCalls(t) != nil {
		t.Error("restic ran")
	}
	if !strings.Contains(f.stderr.String(), "rclone.conf") {
		t.Errorf("stderr = %q", f.stderr)
	}
}

func TestOpenRefusedIsExit2(t *testing.T) {
	f := newFixture(t)
	f.env.Open = func(string) (*config.Bundle, string, error) {
		f.opened++
		return nil, "", fmt.Errorf("%w: not the approved plan", config.ErrRefused)
	}
	if rc := Backup(context.Background(), f.env, "p1"); rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	if f.resticCalls(t) != nil {
		t.Errorf("restic ran: %q", f.resticCalls(t))
	}
	rec := f.onlyRecord(t)
	if e, _ := rec["error"].(string); !strings.Contains(e, "not the approved plan") || rec["exit_code"] != float64(2) {
		t.Errorf("record = %v", rec)
	}
	if !strings.Contains(f.stderr.String(), "not the approved plan") {
		t.Errorf("stderr = %q", f.stderr)
	}
	f.lockFree(t)
}

// P8: the plan id comes from argv; no path is built from it before it is valid.
func TestBadPlanIDRefusedBeforeAnyPath(t *testing.T) {
	for _, id := range []string{"../x", "../../x", "", "P1", "a/b"} {
		f := newFixture(t)
		entries, err := os.ReadDir(f.env.Root)
		if err != nil {
			t.Fatal(err)
		}
		if rc := Backup(context.Background(), f.env, id); rc != 2 {
			t.Errorf("%q: rc = %d, want 2", id, rc)
		}
		after, err := os.ReadDir(f.env.Root)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(entries) {
			t.Errorf("%q: the state dir changed: %v", id, after)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(f.env.Root), "x")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%q: a path outside the state dir was created: %v", id, err)
		}
		if f.opened != 0 || f.resticCalls(t) != nil {
			t.Errorf("%q: Open called %d times, restic calls %q", id, f.opened, f.resticCalls(t))
		}
	}
}

// The repository password travels in RESTIC_PASSWORD, from the bundle, and shows in no argument and no log.
func TestPasswordFromTheBundleInTheEnvironment(t *testing.T) {
	f := newFixture(t)
	f.env.Restic.Bin = abs(t, "../restic/testdata/fake-restic") // dumps argv and the environment
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_RESTIC_ARGS", args)
	if rc := Check(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d, stderr %q", rc, f.stderr)
	}
	argv, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(argv), "--password-file") || strings.Contains(string(argv), bundlePassword) {
		t.Errorf("argv = %q", argv)
	}
	if !strings.HasPrefix(string(argv), "-r\nrclone:remote:repo\n") {
		t.Errorf("argv not on the bundle's repository: %q", argv)
	}
	env, err := os.ReadFile(args + ".env")
	if err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(f.env.Root, "etc", "p1", "rclone.conf")
	for _, w := range []string{"RESTIC_PASSWORD=" + bundlePassword, "RCLONE_CONFIG=" + conf} {
		if !strings.Contains("\n"+string(env), "\n"+w+"\n") {
			t.Errorf("environment lacks %s", w)
		}
	}
	if strings.Contains(f.logText(t), bundlePassword) || strings.Contains(f.stderr.String(), bundlePassword) {
		t.Error("the password shows in the log or on stderr")
	}
}

func TestSourceMissingRefused(t *testing.T) {
	f := newFixture(t)
	f.bundle.Plan.Sources = []string{"/volume1/gone"}
	if rc := Backup(context.Background(), f.env, "p1"); rc != 2 {
		t.Fatalf("rc = %d, want 2", rc)
	}
	if f.resticCalls(t) != nil {
		t.Errorf("restic ran: %q", f.resticCalls(t))
	}
	if e, _ := f.onlyRecord(t)["error"].(string); e == "" {
		t.Error("record has no error")
	}
	f.lockFree(t)
}

func TestMountsErrorIsExit1(t *testing.T) {
	f := newFixture(t)
	f.env.Mounts = func() (io.Reader, error) { return nil, errors.New("no proc") }
	if rc := Backup(context.Background(), f.env, "p1"); rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
}

func TestStageFailureAbortsBeforeBackup(t *testing.T) {
	f := newFixture(t)
	f.env.Tools.Synoconfbkp = "/nonexistent/synoconfbkp"
	if rc := Backup(context.Background(), f.env, "p1"); rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
	if f.called(t, "backup") {
		t.Error("backup ran with stale dumps")
	}
}

func TestUnlockFailureIsExit1(t *testing.T) {
	f := newFixture(t)
	f.env.Restic.Bin = "/bin/false"
	if rc := Backup(context.Background(), f.env, "p1"); rc != 1 {
		t.Fatalf("rc = %d, want 1", rc)
	}
}

// The engine keeps its newest 60 records and logs; the records imported from Hyper Backup, older than all of them,
// are not its own: they neither count nor go.
func TestKeepsNewest60(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 61; i++ {
		name := fmt.Sprintf("2020%04dT000000Z", i+1)
		write(t, filepath.Join(f.env.Root, "runs", "p1", name+".json"), "{}")
		write(t, filepath.Join(f.env.Root, "logs", "p1", name+".log"), "x")
	}
	for i := 0; i < 70; i++ {
		write(t, filepath.Join(f.env.Root, "runs", "p1", fmt.Sprintf("2018%04dT000000Z.hyperbackup.json", i+1)), "{}")
	}
	if rc := Backup(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	for _, g := range []string{"runs/p1/*Z.json", "runs/p1/*.hyperbackup.json", "logs/p1/*.log"} {
		files, _ := filepath.Glob(filepath.Join(f.env.Root, g))
		want := 60
		if strings.Contains(g, "hyperbackup") {
			want = 70
		}
		if len(files) != want {
			t.Errorf("%s: %d files, want %d", g, len(files), want)
		}
	}
	for _, p := range []string{"runs/p1/20200001T000000Z.json", "logs/p1/20200001T000000Z.log"} {
		if _, err := os.Stat(filepath.Join(f.env.Root, p)); err == nil {
			t.Errorf("%s: oldest survived", p)
		}
	}
}

// With a group to share with, the run's record is readable by it, and so are the records before it; the logs are
// not.
func TestRecordsSharedWithTheGroup(t *testing.T) {
	gid := os.Getgid()
	if gid == 0 {
		t.Skip("running as group root: sharing with it is a no-op")
	}
	f := newFixture(t)
	f.env.ShareGID = gid
	old := filepath.Join(f.env.Root, "runs", "p1", "20200101T000000Z.json")
	write(t, old, "{}")
	if rc := Backup(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("rc = %d, stderr %q", rc, f.stderr)
	}
	recs, _ := filepath.Glob(filepath.Join(f.env.Root, "runs", "p1", "*.json"))
	if len(recs) != 2 {
		t.Fatalf("records: %v", recs)
	}
	for _, p := range append(recs, filepath.Join(f.env.Root, "runs"), filepath.Join(f.env.Root, "runs", "p1")) {
		fi, err := os.Stat(p)
		want := os.FileMode(0o640)
		if fi != nil && fi.IsDir() {
			want = 0o750
		}
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v, want %o", p, fi, err, want)
		}
	}
	logs, _ := filepath.Glob(filepath.Join(f.env.Root, "logs", "p1", "*.log"))
	for _, p := range append(logs, filepath.Join(f.env.Root, "logs")) {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v, %v: not root's alone", p, fi, err)
		}
	}
}

func TestPruneAndCheck(t *testing.T) {
	f := newFixture(t)
	f.bundle.Plan.PruneMaxRepack = "50G"
	f.bundle.Plan.CheckSubset = "1/10"
	tick := time.Now()
	f.env.Now = func() time.Time { // records are named by second: two runs must not share one
		tick = tick.Add(time.Second)
		return tick
	}
	if rc := Prune(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("prune rc = %d", rc)
	}
	if rc := Check(context.Background(), f.env, "p1"); rc != 0 {
		t.Fatalf("check rc = %d", rc)
	}
	calls := f.resticCalls(t)
	if len(calls) != 4 || !strings.HasSuffix(calls[0], " unlock") ||
		!strings.Contains(calls[1], " prune --max-repack-size 50G") ||
		!strings.HasSuffix(calls[2], " unlock") || !strings.Contains(calls[3], " check --read-data-subset 1/10") {
		t.Errorf("restic calls = %q", calls)
	}
	ops := map[string]bool{}
	for _, r := range f.records(t) {
		ops[r["op"].(string)] = true
		if _, ok := r["summary"]; ok {
			t.Errorf("non-backup record has a summary: %v", r)
		}
	}
	if len(ops) != 2 || !ops["prune"] || !ops["check"] {
		t.Errorf("records = %v", ops)
	}
}
