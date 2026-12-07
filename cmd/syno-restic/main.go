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
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"time"

	"github.com/vjt/syno-restic/internal/api"
	"github.com/vjt/syno-restic/internal/approved"
	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/dsmauth"
	"github.com/vjt/syno-restic/internal/dumps"
	"github.com/vjt/syno-restic/internal/restic"
	runner "github.com/vjt/syno-restic/internal/run"
)

// version is set at build time: -ldflags "-X main.version=<VERSION>".
var version = "dev"

const runUsage = "usage: syno-restic run <backup|prune|check> <plan> [--root DIR] [--staged DIR] [--sha256 HEX]"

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
	fmt.Fprintln(stderr, "usage: syno-restic version | api | "+runUsage[len("usage: syno-restic "):])
	return 2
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
	s := &api.Server{
		Gate: dsmauth.New(), Version: version, Var: packageVar, Bin: bin, StateDir: state,
		PackagesDir: "/var/packages", Timeout: 60 * time.Second,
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
		exe, err := os.Executable()
		if err == nil {
			exe, err = filepath.EvalSymlinks(exe)
		}
		if err != nil {
			fmt.Fprintf(stderr, "syno-restic: state dir: %v\n", err)
			return 1
		}
		*root = rootOf(exe)
	}

	host, err := os.Hostname()
	if err != nil {
		fmt.Fprintf(stderr, "syno-restic: hostname: %v\n", err)
		return 1
	}
	etc := filepath.Join(*root, "etc")
	env := runner.Env{
		Root: *root, Host: host, Now: time.Now, FSRoot: "/", Stderr: stderr,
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
