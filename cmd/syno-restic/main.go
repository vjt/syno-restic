// Command syno-restic is the engine of the syno-restic DSM package: the command that DSM Task Scheduler's root
// tasks run. Milestone 1: version, run.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/dumps"
	"github.com/vjt/syno-restic/internal/restic"
	runner "github.com/vjt/syno-restic/internal/run"
)

// version is set at build time: -ldflags "-X main.version=<VERSION>".
var version = "dev"

const (
	defaultRoot = "/volume1/@syno-restic"
	runUsage    = "usage: syno-restic run <backup|prune|check> <plan> [--root DIR]"
)

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Fprintln(stdout, version)
		return 0
	}
	if len(args) >= 1 && args[0] == "run" {
		return runPlan(args[1:], stderr)
	}
	fmt.Fprintln(stderr, "usage: syno-restic version | "+runUsage[len("usage: syno-restic "):])
	return 2
}

// runPlan is `run <op> <plan> [--root DIR]`.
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
	root := fs.String("root", defaultRoot, "state directory")
	if fs.Parse(args[2:]) != nil || fs.NArg() != 0 {
		return usage()
	}

	cfg, err := config.Load(filepath.Join(*root, "etc", "config.json"))
	if err != nil {
		fmt.Fprintf(stderr, "syno-restic: %v\n", err)
		return 2
	}
	plan, err := cfg.Plan(planID)
	if err != nil {
		fmt.Fprintf(stderr, "syno-restic: %v\n", err)
		return 2
	}
	host, err := os.Hostname()
	if err != nil {
		fmt.Fprintf(stderr, "syno-restic: hostname: %v\n", err)
		return 1
	}
	env := runner.Env{
		Root: *root, Host: host, Now: time.Now, FSRoot: "/", Stderr: stderr,
		Restic: &restic.Restic{
			Bin:          filepath.Join(*root, "bin", "restic"),
			Rclone:       filepath.Join(*root, "bin", "rclone"),
			Repo:         plan.Repository,
			PasswordFile: filepath.Join(*root, "etc", plan.ID, "password"),
			RcloneConfig: filepath.Join(*root, "etc", "rclone.conf"),
			CacheDir:     filepath.Join(*root, "cache"),
			TmpDir:       filepath.Join(*root, "tmp"),
		},
		Tools: dumps.Tools{
			Synoconfbkp: "/usr/syno/bin/synoconfbkp",
			Su:          "/bin/su",
			PackagesDir: "/var/packages",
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
		return runner.Backup(ctx, env, plan)
	case "prune":
		return runner.Prune(ctx, env, plan)
	}
	return runner.Check(ctx, env, plan)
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
