package restic

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vjt/syno-restic/internal/config"
)

func plan() *config.Plan {
	return &config.Plan{
		ID:             "p1",
		Sources:        []string{"/volume1/docs"},
		Excludes:       []string{"*.tmp"},
		UploadLimitKiB: 8000,
		PruneMaxRepack: "50G",
		Retention:      config.Retention{Daily: 28, Weekly: 52, Monthly: -1},
	}
}

// fake returns a Restic running testdata/fake-restic, the file its argv goes
// to, and a Log buffer. script is the fake's stdout.
func fake(t *testing.T, script string, exit string, stderr string) (*Restic, string, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	sc := filepath.Join(dir, "script")
	if err := os.WriteFile(sc, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_RESTIC_ARGS", args)
	t.Setenv("FAKE_RESTIC_SCRIPT", sc)
	t.Setenv("FAKE_RESTIC_EXIT", exit)
	t.Setenv("FAKE_RESTIC_STDERR", stderr)
	bin, err := filepath.Abs("testdata/fake-restic")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	return &Restic{
		Bin: bin, Rclone: "/nonexistent/rclone", Repo: "rclone:gd:repo",
		Password: "pw", RcloneConfig: "/root/etc/rclone.conf",
		CacheDir: "/root/cache", TmpDir: "/root/tmp", Log: &log,
	}, args, &log
}

func argv(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}

// hasSeq reports whether args contains want as consecutive elements.
func hasSeq(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		ok := true
		for j := range want {
			if args[i+j] != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

const okScript = `{"message_type":"status","percent_done":0.1,"bytes_done":10}
{"message_type":"status","percent_done":0.5,"bytes_done":50}
not json at all
{"message_type":"summary","files_new":3,"files_changed":2,"files_unmodified":10,"data_added":1234,"total_bytes_processed":99999,"total_duration":1.5,"snapshot_id":"abc123"}
`

func TestBackupOK(t *testing.T) {
	r, argsFile, log := fake(t, okScript, "0", "restic says hi")
	status := 0
	sum, err := r.Backup(context.Background(), plan(), []string{"/root/dumps/p1"}, func() { status++ })
	if err != nil {
		t.Fatal(err)
	}
	if status != 2 {
		t.Errorf("onStatus called %d times, want 2", status)
	}
	want := Summary{SnapshotID: "abc123", FilesNew: 3, FilesChanged: 2, FilesUnmodified: 10,
		DataAdded: 1234, TotalBytes: 99999, Duration: 1.5}
	if sum.SnapshotID != want.SnapshotID || sum.FilesNew != 3 || sum.FilesChanged != 2 || sum.FilesUnmodified != 10 ||
		sum.DataAdded != 1234 || sum.TotalBytes != 99999 || sum.Duration != 1.5 || sum.ExitCode != 0 || len(sum.Errors) != 0 {
		t.Errorf("summary = %+v, want %+v", sum, want)
	}
	if !strings.Contains(log.String(), "not json at all") || !strings.Contains(log.String(), "restic says hi") {
		t.Errorf("log = %q: want the non-JSON stdout line and stderr", log.String())
	}

	args := argv(t, argsFile)
	for _, w := range [][]string{
		{"-r", "rclone:gd:repo"}, {"--cache-dir", "/root/cache"},
		{"-o", "rclone.program=/nonexistent/rclone"},
		{"--pack-size", "128"}, {"backup", "--json"}, {"--exclude-caches"}, {"--tag", "plan:p1"}, {"--group-by", "host,tags"}, {"--limit-upload", "8000"},
		{"--exclude", "@eaDir"}, {"--exclude", "#recycle"}, {"--exclude", "#snapshot"}, {"--exclude", "@tmp"},
		{"--exclude", "/volume*/@appconf/syno-restic"}, {"--exclude", "/volume*/@appdata/syno-restic"},
		{"--exclude", "/volume*/@apphome/syno-restic"}, {"--exclude", "*.tmp"},
		{"/volume1/docs", "/root/dumps/p1"},
	} {
		if !hasSeq(args, w...) {
			t.Errorf("argv %q lacks %q", args, w)
		}
	}
	if args[0] != "-r" {
		t.Errorf("global flags must come first: %q", args)
	}
	env, err := os.ReadFile(argsFile + ".env")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"RCLONE_DRIVE_STOP_ON_UPLOAD_LIMIT=true", "RCLONE_CONFIG=/root/etc/rclone.conf", "TMPDIR=/root/tmp", "RESTIC_PASSWORD=pw"} {
		if !strings.Contains(string(env), w+"\n") {
			t.Errorf("env lacks %s", w)
		}
	}
}

func TestBackupNoLimitWhenZero(t *testing.T) {
	r, argsFile, _ := fake(t, okScript, "0", "")
	p := plan()
	p.UploadLimitKiB = 0
	if _, err := r.Backup(context.Background(), p, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, a := range argv(t, argsFile) {
		if a == "--limit-upload" {
			t.Fatal("--limit-upload passed for an unlimited plan")
		}
	}
}

const summaryOnly = `{"message_type":"summary","files_new":1,"snapshot_id":"def456"}
`

// restic writes error and exit_error lines to stderr, not stdout.
const unreadableStderr = `{"message_type":"error","error":{"message":"permission denied"},"during":"archival","item":"/volume1/docs/secret"}
plain stderr line
{"message_type":"exit_error","code":3,"message":"Warning: at least one source file could not be read"}`

func TestBackupExit3IsSavedSnapshot(t *testing.T) {
	r, _, log := fake(t, summaryOnly, "3", unreadableStderr)
	sum, err := r.Backup(context.Background(), plan(), nil, nil)
	if err != nil {
		t.Fatalf("exit 3 with a summary must not be an error: %v", err)
	}
	if sum.ExitCode != 3 || sum.SnapshotID != "def456" {
		t.Errorf("summary = %+v", sum)
	}
	if len(sum.Errors) != 1 || sum.Errors[0] != "/volume1/docs/secret: permission denied" {
		t.Errorf("errors = %q", sum.Errors)
	}
	if !strings.Contains(log.String(), "plain stderr line") || strings.Contains(log.String(), "permission denied") {
		t.Errorf("log = %q: want only the non-JSON stderr line", log.String())
	}
}

func TestBackupExit1IsError(t *testing.T) {
	stderr := `{"message_type":"error","error":{"message":"boom"},"item":"x"}
{"message_type":"exit_error","code":1,"message":"repository is locked"}`
	r, _, _ := fake(t, "", "1", stderr)
	sum, err := r.Backup(context.Background(), plan(), nil, nil)
	if err == nil || !strings.Contains(err.Error(), "exit code 1") || !strings.Contains(err.Error(), "repository is locked") {
		t.Fatalf("err = %v, want one naming exit code 1 and the exit_error message", err)
	}
	if sum == nil || sum.ExitCode != 1 || sum.SnapshotID != "" || len(sum.Errors) != 1 || sum.Errors[0] != "x: boom" {
		t.Errorf("partial summary = %+v", sum)
	}
}

func TestBackupExit0WithoutSummaryIsError(t *testing.T) {
	r, _, _ := fake(t, `{"message_type":"status"}`+"\n", "0", "")
	if _, err := r.Backup(context.Background(), plan(), nil, nil); err == nil {
		t.Fatal("exit 0 without a summary line must be an error")
	}
}

func TestBackupContextCancelled(t *testing.T) {
	r, _, _ := fake(t, okScript, "0", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sum, err := r.Backup(ctx, plan(), nil, nil)
	if err == nil {
		t.Fatal("cancelled context must fail the backup")
	}
	if sum == nil || sum.ExitCode != -1 {
		t.Errorf("summary = %+v, want non-nil with ExitCode -1", sum)
	}
}

func TestForgetMonthlyUnlimited(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	if err := r.Forget(context.Background(), plan(), "nas"); err != nil {
		t.Fatal(err)
	}
	args := argv(t, argsFile)
	for _, w := range [][]string{
		{"--pack-size", "128"}, {"forget", "--host", "nas", "--tag", "plan:p1"},
		{"--keep-daily", "28"}, {"--keep-weekly", "52"}, {"--keep-monthly", "unlimited"},
		{"--prune"}, {"--max-repack-size", "50G"}, {"--limit-upload", "8000"},
	} {
		if !hasSeq(args, w...) {
			t.Errorf("argv %q lacks %q", args, w)
		}
	}
	for _, a := range args {
		if a == "--keep-yearly" {
			t.Errorf("--keep-yearly passed for yearly 0: %q", args)
		}
	}
}

func TestForgetOmitsEmptyRepack(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	p := plan()
	p.PruneMaxRepack = ""
	if err := r.Forget(context.Background(), p, "nas"); err != nil {
		t.Fatal(err)
	}
	for _, a := range argv(t, argsFile) {
		if a == "--max-repack-size" {
			t.Fatal("--max-repack-size passed for an empty prune_max_repack")
		}
	}
}

func TestForgetKeepAllRunsNothing(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	p := plan()
	p.Retention = config.Retention{KeepAll: true}
	if err := r.Forget(context.Background(), p, "nas"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Fatalf("restic was run for a keep-all plan (stat err %v)", err)
	}
}

func TestForgetFailureNamesSubcommandAndExit(t *testing.T) {
	r, _, log := fake(t, "forget output\n", "7", "forget stderr")
	err := r.Forget(context.Background(), plan(), "nas")
	if err == nil || !strings.Contains(err.Error(), "forget") || !strings.Contains(err.Error(), "exit code 7") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(log.String(), "forget output") || !strings.Contains(log.String(), "forget stderr") {
		t.Errorf("log = %q: want stdout and stderr", log.String())
	}
}

func TestPrune(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	if err := r.Prune(context.Background(), plan()); err != nil {
		t.Fatal(err)
	}
	args := argv(t, argsFile)
	for _, w := range [][]string{{"--pack-size", "128"}, {"prune", "--max-repack-size", "50G", "--limit-upload", "8000"}} {
		if !hasSeq(args, w...) {
			t.Errorf("argv %q lacks %q", args, w)
		}
	}
}

func TestCheck(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	if err := r.Check(context.Background(), "5%"); err != nil {
		t.Fatal(err)
	}
	if !hasSeq(argv(t, argsFile), "check", "--read-data-subset", "5%") {
		t.Errorf("argv = %q", argv(t, argsFile))
	}
	if err := r.Check(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	for _, a := range argv(t, argsFile) {
		if a == "--read-data-subset" {
			t.Fatal("--read-data-subset passed for an empty subset")
		}
	}
}

func TestCheckFailure(t *testing.T) {
	r, _, _ := fake(t, "", "1", "")
	err := r.Check(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "check") || !strings.Contains(err.Error(), "exit code 1") {
		t.Fatalf("err = %v", err)
	}
}

func TestUnlockPlain(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	if err := r.Unlock(context.Background()); err != nil {
		t.Fatal(err)
	}
	args := argv(t, argsFile)
	if !hasSeq(args, "-r", "rclone:gd:repo") || args[len(args)-1] != "unlock" {
		t.Errorf("argv = %q, want global flags then plain unlock", args)
	}
	for _, a := range args {
		if a == "--remove-all" {
			t.Fatal("unlock must not remove live locks")
		}
	}
}

func TestUnlockFailure(t *testing.T) {
	r, _, _ := fake(t, "", "1", "")
	err := r.Unlock(context.Background())
	if err == nil || !strings.Contains(err.Error(), "unlock") || !strings.Contains(err.Error(), "exit code 1") {
		t.Fatalf("err = %v", err)
	}
}

func TestBackupCancelInterruptsRestic(t *testing.T) {
	r, _, _ := fake(t, `{"message_type":"status","percent_done":0.1}`+"\n", "0", "")
	r.Bin = abs(t, "testdata/fake-restic-int")
	marker := filepath.Join(t.TempDir(), "marker")
	t.Setenv("FAKE_RESTIC_MARKER", marker)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sum, err := r.Backup(ctx, plan(), nil, cancel)
	if err == nil || sum == nil {
		t.Fatalf("sum = %v, err = %v: cancelled backup must fail with a summary", sum, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("restic did not get SIGINT: %v", err)
	}
}

func abs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestBackupStatusOnlyOnProgress(t *testing.T) {
	same := `{"message_type":"status","percent_done":0.1,"total_files":5,"files_done":1,"total_bytes":100,"bytes_done":10}` + "\n"
	adv := `{"message_type":"status","percent_done":0.2,"total_files":5,"files_done":2,"total_bytes":100,"bytes_done":10}` + "\n"
	script := same + same + same + adv + `{"message_type":"summary","snapshot_id":"abc"}` + "\n"
	r, _, _ := fake(t, script, "0", "")
	n := 0
	if _, err := r.Backup(context.Background(), plan(), nil, func() { n++ }); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("onStatus called %d times, want 2 (first line, then the advance)", n)
	}
}

func TestForgetGroupsByHostAndTags(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	if err := r.Forget(context.Background(), plan(), "nas"); err != nil {
		t.Fatal(err)
	}
	if args := argv(t, argsFile); !hasSeq(args, "--group-by", "host,tags") {
		t.Errorf("argv %q lacks --group-by host,tags", args)
	}
}

func TestPasswordGoesInTheEnvironment(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	r.Password = "pw"
	if err := r.Unlock(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, a := range argv(t, argsFile) {
		if a == "--password-file" || a == "pw" {
			t.Errorf("argv carries %q", a)
		}
	}
	env, err := os.ReadFile(argsFile + ".env")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains("\n"+string(env), "\nRESTIC_PASSWORD=pw\n") {
		t.Errorf("environment lacks RESTIC_PASSWORD=pw")
	}
}

// The password only ever travels in the environment: there is no password file to fall back on.
func TestNoPasswordFile(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	r.Password = ""
	if err := r.Unlock(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, a := range argv(t, argsFile) {
		if a == "--password-file" {
			t.Errorf("argv %q carries --password-file", argv(t, argsFile))
		}
	}
}

func TestCatConfigExitCodes(t *testing.T) {
	for _, c := range []struct {
		exit   string
		stderr string
		is     error
		text   string
	}{
		{"10", "", ErrNoRepository, ""},
		{"12", "", ErrWrongPassword, ""},
		{"1", "boom", nil, "boom"},
	} {
		r, argsFile, _ := fake(t, "", c.exit, c.stderr)
		err := r.CatConfig(context.Background())
		if err == nil {
			t.Fatalf("exit %s: nil error", c.exit)
		}
		if c.is != nil && !errors.Is(err, c.is) {
			t.Errorf("exit %s: err = %v, want %v", c.exit, err, c.is)
		}
		if c.is == nil && (errors.Is(err, ErrNoRepository) || errors.Is(err, ErrWrongPassword)) {
			t.Errorf("exit %s: err = %v matches a sentinel", c.exit, err)
		}
		if !strings.Contains(err.Error(), c.text) {
			t.Errorf("exit %s: err = %v, want %q", c.exit, err, c.text)
		}
		if args := argv(t, argsFile); !hasSeq(args, "cat", "config") {
			t.Errorf("argv %q lacks cat config", args)
		}
	}
}

func TestCatConfigOK(t *testing.T) {
	r, _, log := fake(t, "{\"id\":\"x\"}\n", "0", "")
	if err := r.CatConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	if log.Len() != 0 {
		t.Errorf("log = %q: stdout must be discarded", log.String())
	}
}

func TestErrorCarriesLastFiveStderrLines(t *testing.T) {
	r, _, _ := fake(t, "", "1", "l1\nl2\nl3\nl4\nl5\nl6\nl7")
	err := r.CatConfig(context.Background())
	if err == nil || strings.Contains(err.Error(), "l2") || !strings.Contains(err.Error(), "l3") || !strings.Contains(err.Error(), "l7") {
		t.Fatalf("err = %v", err)
	}
}

func TestInit(t *testing.T) {
	r, argsFile, _ := fake(t, "", "0", "")
	if err := r.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	args := argv(t, argsFile)
	if args[len(args)-1] != "init" {
		t.Errorf("argv %q does not end with init", args)
	}
	r, _, _ = fake(t, "", "1", "no")
	if err := r.Init(context.Background()); err == nil {
		t.Fatal("init exit 1: nil error")
	}
}
