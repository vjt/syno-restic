// Package run is the engine's `run` command: one backup, prune or check of a
// plan, as DSM Task Scheduler runs it. It holds the plan's lock, writes a log
// and a run record under the state dir, and maps every outcome to an exit code.
//
// Exit codes: 0 = done (a snapshot saved, also with unreadable files; or the
// run was skipped because another one is making progress), 2 = refused before
// any work (an error wrapping config.ErrRefused), 1 = anything else.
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
)

// Env is everything a run depends on, so tests can fake all of it.
type Env struct {
	Root   string // the state dir
	Host   string // restic host name, for forget
	Now    func() time.Time
	Restic *restic.Restic // Log is set per run
	Tools  dumps.Tools
	FSRoot string // prefix of the source paths ("/" on the NAS)
	Mounts func() (io.Reader, error)
	Stderr io.Writer // the final result line; os.Stderr if nil
}

// keepRuns is how many run records and logs a plan keeps.
const keepRuns = 60

const tsLayout = "20060102T150405Z"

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
func Backup(ctx context.Context, env Env, plan *config.Plan) int {
	return execute(ctx, env, plan, "backup", backup)
}

// Prune prunes the plan's repository.
func Prune(ctx context.Context, env Env, plan *config.Plan) int {
	return execute(ctx, env, plan, "prune", func(ctx context.Context, j *job) (*restic.Summary, error) {
		if err := j.restic.Unlock(ctx); err != nil {
			return nil, err
		}
		return nil, j.restic.Prune(ctx, j.plan)
	})
}

// Check verifies the plan's repository.
func Check(ctx context.Context, env Env, plan *config.Plan) int {
	return execute(ctx, env, plan, "check", func(ctx context.Context, j *job) (*restic.Summary, error) {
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
	if err := dumps.Stage(ctx, dumpDir, j.plan, j.env.Tools); err != nil {
		return nil, err
	}
	var extra []string
	if j.plan.DSMConfig || j.plan.Postgres {
		extra = []string{dumpDir}
	}
	if err := j.restic.Unlock(ctx); err != nil {
		return nil, err
	}
	sum, err := j.restic.Backup(ctx, j.plan, extra, func() {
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

func execute(ctx context.Context, env Env, plan *config.Plan, op string,
	body func(context.Context, *job) (*restic.Summary, error)) int {
	stderr := env.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	say := func(format string, args ...any) {
		fmt.Fprintf(stderr, "syno-restic: %s %s: %s\n", plan.ID, op, fmt.Sprintf(format, args...))
	}
	fail := func(err error) int {
		say("%v", err)
		return exitCodeOf(err)
	}

	for _, secret := range []string{env.Restic.PasswordFile, env.Restic.RcloneConfig} {
		if err := config.CheckSecret(secret); err != nil {
			return fail(err)
		}
	}
	runDir := filepath.Join(env.Root, "run")
	logDir := filepath.Join(env.Root, "logs", plan.ID)
	recDir := filepath.Join(env.Root, "runs", plan.ID)
	for _, d := range []string{runDir, env.Restic.CacheDir, filepath.Join(env.Root, "tmp"), filepath.Join(env.Root, "dumps", plan.ID), recDir, logDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return fail(err)
		}
	}

	lk, err := lock.Acquire(runDir, plan.ID)
	if errors.Is(err, lock.ErrBusy) {
		// No run record and no log: the run that holds the lock owns them.
		now := env.Now()
		age, perr := lock.ProgressAge(runDir, plan.ID, now)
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
	r := *env.Restic
	r.Log = lf
	j := &job{env: env, plan: plan, restic: &r, lock: lk, logf: logf}

	logf("%s %s start", op, plan.ID)
	sum, err := body(ctx, j)

	rec := Record{
		Plan: plan.ID, Op: op, Started: started.UTC(), Finished: env.Now().UTC(),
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

// trim removes the oldest files of dir ending in suffix, keeping the newest
// keep. Names are UTC timestamps, so they sort by time.
func trim(dir, suffix string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), suffix) {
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
