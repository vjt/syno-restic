// Command syno-restic is the engine of the syno-restic DSM package: the command that DSM Task Scheduler's root
// tasks run (`run`), and the package's CGI (`api`).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"github.com/vjt/syno-restic/internal/api"
	"github.com/vjt/syno-restic/internal/approved"
	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/dsmauth"
	"github.com/vjt/syno-restic/internal/dumps"
	"github.com/vjt/syno-restic/internal/hyperbackup"
	"github.com/vjt/syno-restic/internal/restic"
	runner "github.com/vjt/syno-restic/internal/run"
)

// version is set at build time: -ldflags "-X main.version=<VERSION>".
var version = "dev"

const runUsage = "usage: syno-restic run <backup|prune|check> <plan> [--root DIR] [--staged DIR] [--sha256 HEX]"

const importUsage = "usage: syno-restic import-hyperbackup <plan> --log FILE [--log FILE]... [--stats DB --task NAME] " +
	"[--root DIR] [--sqlite3 PATH]"

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Fprintln(stdout, version)
		return 0
	}
	if len(args) >= 1 && args[0] == "run" {
		return runPlan(args[1:], stderr)
	}
	if len(args) == 1 && args[0] == "api" {
		return serveAPI(os.Stdin, stdout)
	}
	if len(args) >= 1 && args[0] == "import-hyperbackup" {
		return importHyperBackup(args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, "usage: syno-restic version | api | "+runUsage[len("usage: syno-restic "):]+" | "+
		importUsage[len("usage: syno-restic "):])
	return 2
}

// packageGroup is the package user's group, which may read the run history (runs.Share); -1 when there is none.
const packageGroup = "syno-restic"

func shareGID() int {
	g, err := user.LookupGroup(packageGroup)
	if err != nil {
		return -1
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return -1
	}
	return gid
}

// defaultRoot is the state dir of the running binary: <state dir>/bin/syno-restic.
func defaultRoot() (string, error) {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return "", err
	}
	return rootOf(exe), nil
}

const (
	packageVar    = "/var/packages/syno-restic/var"
	packageTarget = "/var/packages/syno-restic/target"
)

var (
	appstoreRe = regexp.MustCompile(`^(/volume[0-9]+)/@appstore/syno-restic$`)
	sha256Re   = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// stateDir maps the package's install directory to its state directory on the same volume.
func stateDir(target string) (string, error) {
	m := appstoreRe.FindStringSubmatch(target)
	if m == nil {
		return "", fmt.Errorf("package target %q is not /volumeN/@appstore/syno-restic", target)
	}
	return m[1] + "/@syno-restic", nil
}

// serveAPI is `api`: one CGI request on the environment and stdin. The binary keeps nice 19 from main (the API
// competes with the backup at the same priority, and its Timeout bounds it). The state dir is resolved here, so a
// target that cannot be read leaves StateDir empty: status then reports no engine and later handlers refuse.
func serveAPI(stdin io.Reader, stdout io.Writer) int {
	var state string
	if target, err := os.Readlink(packageTarget); err == nil {
		state, _ = stateDir(target)
	}
	bin := ""
	if exe, err := os.Executable(); err == nil {
		bin = filepath.Dir(exe)
	}
	host, _ := os.Hostname() // none: the methods that need it fail
	s := &api.Server{
		Gate: dsmauth.New(), Version: version, Var: packageVar, Bin: bin, StateDir: state,
		PackagesDir: "/var/packages", Host: host, Timeout: 60 * time.Second,
	}
	s.ServeCGI(os.Getenv, stdin, stdout)
	return 0
}

// rootOf is the state dir of the engine binary at bin: the parent of the directory holding it
// (<state dir>/bin/syno-restic).
func rootOf(bin string) string { return filepath.Dir(filepath.Dir(bin)) }

// runPlan is `run <op> <plan> [--root DIR] [--staged DIR] [--sha256 HEX]`. The op and the plan id are positional
// and read before the flags, so a plan id is never taken for a flag value.
func runPlan(args []string, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, runUsage)
		return 2
	}
	if len(args) < 2 {
		return usage()
	}
	op, planID := args[0], args[1]
	if op != "backup" && op != "prune" && op != "check" {
		return usage()
	}
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	root := fs.String("root", "", "state directory (default: the parent of the directory holding this binary)")
	staged := fs.String("staged", packageVar+"/plans", "directory of the bundles the package stages")
	sha := ""
	fs.Func("sha256", "SHA-256 of the approved bundle (64 lower-case hex digits)", func(v string) error {
		if !sha256Re.MatchString(v) {
			return errors.New("want 64 lower-case hex digits")
		}
		sha = v
		return nil
	})
	if fs.Parse(args[2:]) != nil || fs.NArg() != 0 {
		return usage()
	}
	if !config.ValidPlanID(planID) {
		fmt.Fprintf(stderr, "syno-restic: plan id %q: must match [a-z0-9-]{1,32}\n", planID)
		return 2
	}
	if *root == "" {
		r, err := defaultRoot()
		if err != nil {
			fmt.Fprintf(stderr, "syno-restic: state dir: %v\n", err)
			return 1
		}
		*root = r
	}

	host, err := os.Hostname()
	if err != nil {
		fmt.Fprintf(stderr, "syno-restic: hostname: %v\n", err)
		return 1
	}
	etc := filepath.Join(*root, "etc")
	env := runner.Env{
		Root: *root, Host: host, Now: time.Now, FSRoot: "/", Stderr: stderr, ShareGID: shareGID(),
		Open: func(id string) (*config.Bundle, string, error) {
			return approved.Open(etc, *staged, id, sha)
		},
		Restic: &restic.Restic{
			Bin:      filepath.Join(*root, "bin", "restic"),
			Rclone:   filepath.Join(*root, "bin", "rclone"),
			CacheDir: filepath.Join(*root, "cache"),
			TmpDir:   filepath.Join(*root, "tmp"),
		},
		Tools: dumps.Tools{
			Synoconfbkp: "/usr/syno/bin/synoconfbkp",
			Su:          "/bin/su",
			PackagesDir: "/var/packages",
			Synoacltool: "/usr/syno/bin/synoacltool",
		},
		Mounts: func() (io.Reader, error) {
			f, err := os.Open("/proc/mounts")
			if err != nil {
				return nil, err
			}
			return f, nil
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch op {
	case "backup":
		return runner.Backup(ctx, env, planID)
	case "prune":
		return runner.Prune(ctx, env, planID)
	}
	return runner.Check(ctx, env, planID)
}

// importHyperBackup is `import-hyperbackup <plan> --log FILE... [--stats DB --task NAME]`: Hyper Backup's runs into
// the plan's history, as root, on the NAS whose log it is (its times are in the NAS's local time). The plan must be
// approved: its history is under the state dir, next to the plan's approved copy. Importing again writes nothing new.
func importHyperBackup(args []string, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, importUsage)
		return 2
	}
	if len(args) < 1 {
		return usage()
	}
	planID := args[0]
	fs := flag.NewFlagSet("import-hyperbackup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var logs []string
	fs.Func("log", "a Hyper Backup log, synobackup.log (repeat for more: a run in two of them counts once)",
		func(v string) error {
			logs = append(logs, v)
			return nil
		})
	stats := fs.String("stats", "", "the task's storage_statistics.db, in its .hbk directory")
	task := fs.String("task", "", "the name of the Hyper Backup task --stats belongs to")
	root := fs.String("root", "", "state directory (default: the parent of the directory holding this binary)")
	sqlite3 := fs.String("sqlite3", "/usr/bin/sqlite3", "the sqlite3 program that reads --stats")
	if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || len(logs) == 0 || (*stats == "") != (*task == "") {
		return usage()
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "syno-restic: import-hyperbackup: %v\n", err)
		return 1
	}
	if !config.ValidPlanID(planID) {
		fmt.Fprintf(stderr, "syno-restic: plan id %q: must match [a-z0-9-]{1,32}\n", planID)
		return 2
	}
	if *root == "" {
		r, err := defaultRoot()
		if err != nil {
			return fail(fmt.Errorf("state dir: %w", err))
		}
		*root = r
	}
	if _, err := os.Stat(filepath.Join(*root, "etc", planID, "bundle.json")); err != nil {
		return fail(fmt.Errorf("plan %s is not approved on this NAS: %w", planID, err))
	}

	var parsed [][]hyperbackup.Run
	open := 0
	for _, path := range logs {
		f, err := os.Open(path)
		if err != nil {
			return fail(err)
		}
		done, o, err := hyperbackup.ParseLog(f, time.Local)
		f.Close()
		if err != nil {
			return fail(fmt.Errorf("%s: %w", path, err))
		}
		parsed = append(parsed, done)
		open = max(open, o)
	}
	all, err := hyperbackup.Merge(parsed...)
	if err != nil {
		return fail(err)
	}
	var versions []hyperbackup.Version
	if *stats != "" {
		if versions, err = hyperbackup.ReadVersions(context.Background(), *sqlite3, *stats); err != nil {
			return fail(err)
		}
	}
	recs, err := hyperbackup.Records(planID, all, *task, versions)
	if err != nil {
		return fail(err)
	}
	out, err := hyperbackup.Write(*root, planID, recs, shareGID())
	if err != nil {
		return fail(err)
	}
	results := map[hyperbackup.Result]int{}
	withBytes := 0
	for _, r := range recs {
		results[r.HyperBackup.Result]++
		if r.Summary != nil && r.Summary.DataAdded != nil {
			withBytes++
		}
	}
	fmt.Fprintf(stdout, "%d runs: %d success, %d partial, %d failed, %d cancelled, %d suspended, %d with no end in "+
		"the log\n", len(recs), results["success"], results["partial"], results["failed"], results["cancelled"],
		results["suspended"], results[""])
	fmt.Fprintf(stdout, "%d versions in the statistics, %d runs with bytes\n", len(versions), withBytes)
	fmt.Fprintf(stdout, "%d records written, %d already there unchanged, into %s\n", out.Written, out.Unchanged,
		filepath.Join(*root, "runs", planID))
	if open > 0 {
		fmt.Fprintf(stdout, "%d runs still going at the end of a log, not imported: import again once they end\n", open)
	}
	return 0
}

// lowerPriority sets nice 19 on the calling OS thread, which Linux applies per thread: children inherit
// the nice of the thread that forks them, so the caller must have called runtime.LockOSThread first.
func lowerPriority() {
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, 0, 19); err != nil {
		fmt.Fprintf(os.Stderr, "syno-restic: setpriority: %v\n", err)
	}
}

func main() {
	// Every exec starts on the main goroutine: pin it to the thread that gets reniced, so
	// the NAS stays usable under restic, rclone and the dump tools.
	runtime.LockOSThread()
	lowerPriority()
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
