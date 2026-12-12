// Package run is the engine's `run` command: one backup, prune or check of a
// plan, as DSM Task Scheduler runs it. It holds the plan's lock, opens the
// plan's approved bundle, writes a log and a run record under the state dir,
// and maps every outcome to an exit code.
//
// Exit codes: 0 = done (a snapshot saved, also with unreadable files; or the
// run was skipped because another one is making progress), 2 = refused before
// any work (an error wrapping config.ErrRefused: a bad plan id, a bundle that
// is not the approved one or not valid, a source missing), 1 = anything else.
package run

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/dumps"
	"github.com/vjt/syno-restic/internal/lock"
	"github.com/vjt/syno-restic/internal/precheck"
	"github.com/vjt/syno-restic/internal/restic"
	"github.com/vjt/syno-restic/internal/runs"
)

// Env is everything a run depends on, so tests can fake all of it.
type Env struct {
	Root string // the state dir
	Host string // restic host name, for forget
	Now  func() time.Time
	// Open returns the plan's approved bundle and the path of its rclone.conf
	// (approved.Open in production). Their files are <Root>/etc/<plan>/.
	Open func(planID string) (*config.Bundle, string, error)
	// Restic is a template: Repo, Password and RcloneConfig come from the
	// bundle, Log is set per run.
	Restic *restic.Restic
	Tools  dumps.Tools
	FSRoot string // prefix of the source paths ("/" on the NAS)
	Mounts func() (io.Reader, error)
	Stderr io.Writer // the final result line; os.Stderr if nil
	// ShareGID is the group that may read the plan's run records (the package's, so that its page shows them);
	// 0 or below: root only.
	ShareGID int
}

// keepRuns is how many run records and logs of its own a plan keeps; imported records are not counted.
const keepRuns = 60

const tsLayout = runs.TimeLayout

// Record is the run summary file, runs/<plan>/<ts>.json.
type Record struct {
	Plan        string          `json:"plan"`
	Op          string          `json:"op"`
	Started     time.Time       `json:"started"`
	Finished    time.Time       `json:"finished"`
	ExitCode    int             `json:"exit_code"`
	Error       string          `json:"error"`
	ForgetError string          `json:"forget_error"`
	Summary     *restic.Summary `json:"summary,omitempty"`
}

// job is what an operation's body works with.
type job struct {
	env         Env
	plan        *config.Plan
	restic      *restic.Restic
	lock        *lock.Lock
	logf        func(format string, args ...any)
	forgetError string
}

// Backup backs the plan up and applies its retention; it returns the exit code.
func Backup(ctx context.Context, env Env, planID string) int {
	return execute(ctx, env, planID, "backup", backup)
}

// Prune prunes the plan's repository.
func Prune(ctx context.Context, env Env, planID string) int {
	return execute(ctx, env, planID, "prune", func(ctx context.Context, j *job) (*restic.Summary, error) {
		if err := j.restic.Unlock(ctx); err != nil {
			return nil, err
		}
		return nil, j.restic.Prune(ctx, j.plan)
	})
}

// Check verifies the plan's repository.
func Check(ctx context.Context, env Env, planID string) int {
	return execute(ctx, env, planID, "check", func(ctx context.Context, j *job) (*restic.Summary, error) {
		if err := j.restic.Unlock(ctx); err != nil {
			return nil, err
		}
		return nil, j.restic.Check(ctx, j.plan.CheckSubset)
	})
}

func backup(ctx context.Context, j *job) (*restic.Summary, error) {
	mounts, err := j.env.Mounts()
	if err != nil {
		return nil, fmt.Errorf("read mounts: %w", err)
	}
	if c, ok := mounts.(io.Closer); ok {
		defer c.Close()
	}
	if err := precheck.Sources(j.env.FSRoot, j.plan.Sources, mounts); err != nil {
		return nil, err
	}
	dumpDir := filepath.Join(j.env.Root, "dumps", j.plan.ID)
	unread, err := dumps.Stage(ctx, dumpDir, j.env.FSRoot, j.plan, j.env.Tools)
	if err != nil {
		return nil, err
	}
	for _, u := range unread {
		j.logf("ACL dump: %s", u)
	}
	if err := j.restic.Unlock(ctx); err != nil {
		return nil, err
	}
	sum, err := j.restic.Backup(ctx, j.plan, []string{dumpDir}, func() {
		if err := j.lock.Touch(); err != nil {
			j.logf("progress: %v", err)
		}
	})
	if err != nil {
		return sum, err
	}
	if sum.SnapshotID == "" {
		return sum, nil
	}
	j.logf("snapshot %s saved, applying retention", sum.SnapshotID)
	if err := j.restic.Forget(ctx, j.plan, j.env.Host); err != nil {
		j.forgetError = err.Error()
		j.logf("forget failed, the next run tries again: %v", err)
	}
	return sum, nil
}

func exitCodeOf(err error) int {
	if errors.Is(err, config.ErrRefused) {
		return 2
	}
	return 1
}

// open opens the plan's approved bundle, checks that root's files are root's,
// and builds restic from the template with the bundle's repository and password.
func (j *job) open(planID string, log io.Writer) error {
	b, rcloneConf, err := j.env.Open(planID)
	if err != nil {
		return err
	}
	for _, secret := range []string{filepath.Join(j.env.Root, "etc", planID, "bundle.json"), rcloneConf} {
		if err := config.CheckSecret(secret); err != nil {
			return err
		}
	}
	r := *j.env.Restic
	r.Repo, r.Password, r.RcloneConfig, r.Log = b.Plan.Repository, b.Password, rcloneConf, log
	j.plan, j.restic = &b.Plan, &r
	return nil
}

func execute(ctx context.Context, env Env, planID, op string,
	body func(context.Context, *job) (*restic.Summary, error)) int {
	stderr := env.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	say := func(format string, args ...any) {
		fmt.Fprintf(stderr, "syno-restic: %s %s: %s\n", planID, op, fmt.Sprintf(format, args...))
	}
	fail := func(err error) int {
		say("%v", err)
		return exitCodeOf(err)
	}

	// The id comes from the task's command line: no path is built from it before it is valid.
	if !config.ValidPlanID(planID) {
		return fail(fmt.Errorf("%w: plan id %q: must match [a-z0-9-]{1,32}", config.ErrRefused, planID))
	}
	runDir := filepath.Join(env.Root, "run")
	logDir := filepath.Join(env.Root, "logs", planID)
	recDir := filepath.Join(env.Root, "runs", planID)
	for _, d := range []string{runDir, env.Restic.CacheDir, filepath.Join(env.Root, "tmp"), filepath.Join(env.Root, "dumps", planID), recDir, logDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fail(err)
		}
	}

	lk, err := lock.Acquire(runDir, planID)
	if errors.Is(err, lock.ErrBusy) {
		// No run record and no log, nothing imported: the run that holds the lock owns them.
		now := env.Now()
		age, perr := lock.ProgressAge(runDir, planID, now)
		switch {
		case perr != nil:
			return fail(perr)
		case age < lock.StallAfter:
			say("another run is making progress (last %s ago), skipping", age.Round(time.Second))
			return 0
		default:
			say("another run holds the lock and is stalled since %s", now.Add(-age).UTC().Format(time.RFC3339))
			return 1
		}
	}
	if err != nil {
		return fail(err)
	}
	defer lk.Release()

	started := env.Now()
	ts := started.UTC().Format(tsLayout)
	lf, err := os.OpenFile(filepath.Join(logDir, ts+".log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return fail(err)
	}
	defer lf.Close()
	logf := func(format string, args ...any) {
		fmt.Fprintf(lf, "%s syno-restic: %s\n", env.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	}
	j := &job{env: env, lock: lk, logf: logf}

	logf("%s %s start", op, planID)
	var sum *restic.Summary
	err = j.open(planID, lf)
	if err == nil {
		sum, err = body(ctx, j)
	}

	rec := Record{
		Plan: planID, Op: op, Started: started.UTC(), Finished: env.Now().UTC(),
		ForgetError: j.forgetError, Summary: sum,
	}
	code := 0
	result := "ok"
	if sum != nil && sum.SnapshotID != "" {
		result += ", snapshot " + sum.SnapshotID
		if sum.ExitCode == 3 {
			result += " (some files could not be read)"
		}
	}
	if j.forgetError != "" {
		result += "; forget failed: " + j.forgetError
	}
	if err != nil {
		code = exitCodeOf(err)
		rec.Error = err.Error()
		result = "failed: " + err.Error()
		logf("%s", result)
	} else {
		logf("%s", result)
	}
	rec.ExitCode = code

	if werr := writeRecord(filepath.Join(recDir, ts+".json"), &rec); werr != nil {
		say("run record: %v", werr)
	}
	for _, t := range []struct{ dir, suffix string }{{recDir, ".json"}, {logDir, ".log"}} {
		if terr := trim(t.dir, t.suffix, keepRuns); terr != nil {
			say("retention of %s: %v", t.dir, terr)
		}
	}
	if serr := runs.Share(env.Root, planID, env.ShareGID); serr != nil {
		say("run records: %v", serr)
	}
	say("%s (exit %d)", result, code)
	return code
}

func writeRecord(path string, rec *Record) error {
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// trim removes the oldest of the engine's own files of dir ending in suffix (<ts><suffix>), keeping the newest
// keep. Names are UTC timestamps, so they sort by time. Anything else, imported records included, stays.
func trim(dir, suffix string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		stamp, ok := strings.CutSuffix(e.Name(), suffix)
		if ok && runs.IsNative(stamp+".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for i := 0; i < len(names)-keep; i++ {
		if err := os.Remove(filepath.Join(dir, names[i])); err != nil {
			return err
		}
	}
	return nil
}
