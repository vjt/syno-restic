// Package restic drives the restic binary as a subprocess.
package restic

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vjt/syno-restic/internal/config"
)

// Restic is a configured restic invocation: binary, repository and secrets.
type Restic struct {
	Bin, Rclone, Repo, RcloneConfig, CacheDir string
	// Password is passed as RESTIC_PASSWORD: the environment is not visible to
	// other users, the arguments are.
	Password string
	// TmpDir, if set, is TMPDIR for restic and rclone, so their temp files stay in the state dir.
	TmpDir string
	// WaitDelay is how long a cancelled restic gets, after SIGINT, before it is killed; zero means 30 s.
	WaitDelay time.Duration
	// Log receives restic's stderr and any stdout line that is not JSON.
	Log io.Writer
}

// Summary is the outcome of a backup, with restic's summary message keys.
type Summary struct {
	SnapshotID      string   `json:"snapshot_id"`
	FilesNew        int      `json:"files_new"`
	FilesChanged    int      `json:"files_changed"`
	FilesUnmodified int      `json:"files_unmodified"`
	DataAdded       int64    `json:"data_added"`
	TotalBytes      int64    `json:"total_bytes_processed"`
	Duration        float64  `json:"total_duration"`
	Errors          []string `json:"errors"`
	ExitCode        int      `json:"exit_code"`
}

// packSizeMiB is the pack size of the repository the shell version seeded.
const packSizeMiB = "128"

// fixedExcludes are never backed up; restic has no brace syntax, so each
// alternative is its own pattern.
var fixedExcludes = []string{
	"@eaDir", "#recycle", "#snapshot", "@tmp",
	"/volume*/@appconf/syno-restic",
	"/volume*/@appdata/syno-restic",
	"/volume*/@apphome/syno-restic",
}

// syncWriter serializes writes: stderr and stdout lines share Log.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

func (r *Restic) log() io.Writer {
	if r.Log == nil {
		return io.Discard
	}
	return r.Log
}

func (r *Restic) command(ctx context.Context, args ...string) *exec.Cmd {
	full := []string{
		"-r", r.Repo,
		"--cache-dir", r.CacheDir,
		"-o", "rclone.program=" + r.Rclone,
		"--pack-size", packSizeMiB, // as the shell version: fewer, larger files on Google Drive
	}
	cmd := exec.CommandContext(ctx, r.Bin, append(full, args...)...)
	cmd.Env = append(os.Environ(),
		"RCLONE_CONFIG="+r.RcloneConfig,
		"RCLONE_DRIVE_STOP_ON_UPLOAD_LIMIT=true",
		"RESTIC_PASSWORD="+r.Password,
	)
	if r.TmpDir != "" {
		cmd.Env = append(cmd.Env, "TMPDIR="+r.TmpDir)
	}
	// SIGINT, not SIGKILL: restic exits cleanly and removes its repository lock.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = r.WaitDelay
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 30 * time.Second
	}
	return cmd
}

func limitArgs(plan *config.Plan) []string {
	if plan.UploadLimitKiB == 0 {
		return nil
	}
	return []string{"--limit-upload", strconv.Itoa(plan.UploadLimitKiB)}
}

func pruneArgs(plan *config.Plan) []string {
	args := []string{}
	if plan.PruneMaxRepack != "" {
		args = append(args, "--max-repack-size", plan.PruneMaxRepack)
	}
	return append(args, limitArgs(plan)...)
}

// message carries the fields of restic's JSON lines this package reads.
type message struct {
	MessageType string `json:"message_type"`
	Message     string `json:"message"` // exit_error
	Error       struct {
		Message string `json:"message"`
	} `json:"error"`
	Item string `json:"item"`
	// status: the counters that show restic is moving, not merely alive.
	TotalFiles  uint64 `json:"total_files"`
	FilesDone   uint64 `json:"files_done"`
	StatusBytes uint64 `json:"total_bytes"`
	BytesDone   uint64 `json:"bytes_done"`
	Summary
}

// progress is the part of a status line that advances while restic works.
type progress struct{ totalFiles, filesDone, totalBytes, bytesDone uint64 }

func newScanner(r io.Reader) *bufio.Scanner {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	return sc
}

// Backup runs `restic backup --json` for the plan's sources plus extra, calling
// onStatus (if not nil) on every status line whose counters differ from the previous one. Exit 0 or 3 with a summary
// returns it with a nil error; any other outcome returns the partial summary
// (never nil) and an error naming the exit code.
//
// restic writes status and summary lines to stdout, and error and exit_error
// lines to stderr.
func (r *Restic) Backup(ctx context.Context, plan *config.Plan, extra []string, onStatus func()) (*Summary, error) {
	// Group by host and tags, not restic's default host and paths: one parent chain
	// per plan, so a changed source list or staging dir does not re-read every file.
	args := []string{"backup", "--json", "--tag", "plan:" + plan.ID, "--group-by", "host,tags", "--exclude-caches"}
	for _, e := range excludes(plan) {
		args = append(args, "--exclude", e)
	}
	args = append(args, limitArgs(plan)...)
	args = append(args, plan.Sources...)
	args = append(args, extra...)

	sum := &Summary{ExitCode: -1}
	log := &syncWriter{w: r.log()}
	cmd := r.command(ctx, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return sum, fmt.Errorf("restic backup: %w", err)
	}
	errPipe, err := cmd.StderrPipe()
	if err != nil {
		return sum, fmt.Errorf("restic backup: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return sum, fmt.Errorf("restic backup: %w", err)
	}

	var (
		wg       sync.WaitGroup
		errLines []string
		exitMsg  string
	)
	wg.Add(1)
	go func() { // stderr: owns errLines and exitMsg until wg.Wait
		defer wg.Done()
		sc := newScanner(errPipe)
		for sc.Scan() {
			line := sc.Bytes()
			var m message
			if json.Unmarshal(line, &m) != nil || m.MessageType == "" {
				fmt.Fprintf(log, "%s\n", line)
				continue
			}
			switch m.MessageType {
			case "error":
				if m.Item != "" {
					errLines = append(errLines, m.Item+": "+m.Error.Message)
				} else {
					errLines = append(errLines, m.Error.Message)
				}
			case "exit_error":
				exitMsg = m.Message
			default:
				fmt.Fprintf(log, "%s\n", line)
			}
		}
		io.Copy(io.Discard, errPipe)
	}()

	gotSummary := false
	var last progress
	seenStatus := false
	sc := newScanner(out)
	for sc.Scan() {
		line := sc.Bytes()
		var m message
		if json.Unmarshal(line, &m) != nil || m.MessageType == "" {
			fmt.Fprintf(log, "%s\n", line)
			continue
		}
		switch m.MessageType {
		case "status":
			// restic prints a status line every ~100 ms, moving or not: only a
			// counter that advanced is progress (the first line counts).
			cur := progress{m.TotalFiles, m.FilesDone, m.StatusBytes, m.BytesDone}
			if onStatus != nil && (!seenStatus || cur != last) {
				onStatus()
			}
			last, seenStatus = cur, true
		case "summary":
			*sum = m.Summary
			gotSummary = true
		}
	}
	io.Copy(io.Discard, out) // a line over the buffer must not wedge restic on a full pipe
	wg.Wait()
	waitErr := cmd.Wait()

	sum.Errors = errLines
	sum.ExitCode = exitCode(waitErr)
	if (sum.ExitCode == 0 || sum.ExitCode == 3) && gotSummary {
		return sum, nil
	}
	cause := ""
	switch {
	case ctx.Err() != nil:
		cause = ": " + ctx.Err().Error()
	case exitMsg != "":
		cause = ": " + exitMsg
	case sum.ExitCode == 0 || sum.ExitCode == 3:
		cause = ": no summary"
	}
	return sum, fmt.Errorf("restic backup: exit code %d%s", sum.ExitCode, cause)
}

// exitCode is the process exit status, or -1 if it did not exit normally.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// run executes a subcommand with stdout and stderr to Log.
func (r *Restic) run(ctx context.Context, name string, args ...string) error {
	log := &syncWriter{w: r.log()}
	cmd := r.command(ctx, append([]string{name}, args...)...)
	cmd.Stdout = log
	cmd.Stderr = log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("restic %s: exit code %d: %w", name, exitCode(err), err)
	}
	return nil
}

// ErrNoRepository: restic exit 10, there is no repository at the location.
var ErrNoRepository = errors.New("restic: repository does not exist")

// ErrWrongPassword: restic exit 12, the password does not open the repository.
var ErrWrongPassword = errors.New("restic: wrong password")

// tail keeps the last n lines written to it.
type tail struct {
	n     int
	lines []string
	part  string
}

func (t *tail) Write(p []byte) (int, error) {
	t.part += string(p)
	for {
		i := strings.IndexByte(t.part, '\n')
		if i < 0 {
			return len(p), nil
		}
		t.lines = append(t.lines, t.part[:i])
		if len(t.lines) > t.n {
			t.lines = t.lines[1:]
		}
		t.part = t.part[i+1:]
	}
}

func (t *tail) String() string {
	lines := t.lines
	if t.part != "" {
		lines = append(append([]string{}, lines...), t.part)
		if len(lines) > t.n {
			lines = lines[1:]
		}
	}
	return strings.Join(lines, "\n")
}

// runQuiet executes a subcommand, discarding stdout. Exit 10 and 12 map to
// ErrNoRepository and ErrWrongPassword; any other failure carries the last five
// stderr lines.
func (r *Restic) runQuiet(ctx context.Context, name string, args ...string) error {
	stderr := &tail{n: 5}
	cmd := r.command(ctx, append([]string{name}, args...)...)
	cmd.Stderr = stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	switch code := exitCode(err); code {
	case 10:
		return fmt.Errorf("restic %s: %w", name, ErrNoRepository)
	case 12:
		return fmt.Errorf("restic %s: %w", name, ErrWrongPassword)
	default:
		return fmt.Errorf("restic %s: exit code %d: %w: %s", name, code, err, stderr)
	}
}

// Snapshot is a snapshot as `restic snapshots --json` lists it, the fields read here.
type Snapshot struct {
	ID      string    `json:"id"`
	ShortID string    `json:"short_id"`
	Time    time.Time `json:"time"`
}

// maxSnapshotsOutput bounds what Snapshots reads of restic's listing: a snapshot is a few hundred bytes plus its paths.
const maxSnapshotsOutput = 16 << 20

// Snapshots lists the snapshots of host with tag, without a lock: it only reads, and a running backup, forget or
// prune must not make it wait. Exit 10 and 12 map to ErrNoRepository and ErrWrongPassword, as runQuiet's.
func (r *Restic) Snapshots(ctx context.Context, host, tag string) ([]Snapshot, error) {
	stderr := &tail{n: 5}
	stdout := &limitBuffer{max: maxSnapshotsOutput}
	cmd := r.command(ctx, "--no-lock", "snapshots", "--json", "--host", host, "--tag", tag)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		switch code := exitCode(err); code {
		case 10:
			return nil, fmt.Errorf("restic snapshots: %w", ErrNoRepository)
		case 12:
			return nil, fmt.Errorf("restic snapshots: %w", ErrWrongPassword)
		default:
			return nil, fmt.Errorf("restic snapshots: exit code %d: %w: %s", code, err, stderr)
		}
	}
	if stdout.over {
		return nil, fmt.Errorf("restic snapshots: listing over %d bytes", maxSnapshotsOutput)
	}
	var list []Snapshot
	if err := json.Unmarshal(stdout.b, &list); err != nil {
		return nil, fmt.Errorf("restic snapshots: %w", err)
	}
	return list, nil
}

// limitBuffer keeps what is written to it up to max bytes, and says whether more came.
type limitBuffer struct {
	b    []byte
	max  int
	over bool
}

func (l *limitBuffer) Write(p []byte) (int, error) {
	if room := l.max - len(l.b); len(p) > room {
		l.b = append(l.b, p[:max(room, 0)]...)
		l.over = true
		return len(p), nil
	}
	l.b = append(l.b, p...)
	return len(p), nil
}

// Init creates the repository.
func (r *Restic) Init(ctx context.Context) error { return r.runQuiet(ctx, "init") }

// CatConfig reads the repository's config: it succeeds only if the repository
// exists and the password opens it.
func (r *Restic) CatConfig(ctx context.Context) error { return r.runQuiet(ctx, "cat", "config") }

// Forget applies the plan's retention to the snapshots of host tagged with
// the plan, and prunes. It does nothing for a keep-all plan.
func (r *Restic) Forget(ctx context.Context, plan *config.Plan, host string) error {
	if plan.Retention.KeepAll {
		return nil
	}
	// Group by host and tags, not restic's default host and paths: one group per
	// plan, so retention still applies to snapshots taken before the sources changed.
	args := []string{"--host", host, "--tag", "plan:" + plan.ID, "--group-by", "host,tags"}
	for _, k := range []struct {
		kind string
		n    int
	}{
		{"daily", plan.Retention.Daily},
		{"weekly", plan.Retention.Weekly},
		{"monthly", plan.Retention.Monthly},
		{"yearly", plan.Retention.Yearly},
	} {
		switch {
		case k.n == -1:
			args = append(args, "--keep-"+k.kind, "unlimited")
		case k.n != 0:
			args = append(args, "--keep-"+k.kind, strconv.Itoa(k.n))
		}
	}
	args = append(args, "--prune")
	args = append(args, pruneArgs(plan)...)
	return r.run(ctx, "forget", args...)
}

// Prune runs `restic prune`, repacking at most the plan's cap.
func (r *Restic) Prune(ctx context.Context, plan *config.Plan) error {
	return r.run(ctx, "prune", pruneArgs(plan)...)
}

// Check runs `restic check`, reading a subset of the data if subset is set.
func (r *Restic) Check(ctx context.Context, subset string) error {
	var args []string
	if subset != "" {
		args = append(args, "--read-data-subset", subset)
	}
	return r.run(ctx, "check", args...)
}

// Unlock removes stale locks (not `--remove-all`: a live run's lock stays).
func (r *Restic) Unlock(ctx context.Context) error {
	return r.run(ctx, "unlock")
}
