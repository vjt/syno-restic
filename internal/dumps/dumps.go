// Package dumps stages the files a backup carries besides the user's data:
// the DSM configuration export, a Postgres dump, the package list and what
// upstream restic does not keep of DSM's ACLs.
package dumps

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vjt/syno-restic/internal/config"
)

// Tools locates the programs and directories Stage reads from.
type Tools struct {
	Synoconfbkp, Su, PackagesDir, Synoacltool string
	// Probe reads a path's ACL state; nil reads the xattrs (probeXattr).
	Probe func(path string) (ACL, error)
}

const (
	dssFile = "dsm-config.dss"
	sqlFile = "postgres.sql"
	pkgFile = "packages.txt"
)

// Stage writes into dir the dumps the plan asks for and removes the ones it
// does not, so a plan that stopped asking never ships an old dump. The ACL dump
// is always written; the plan's sources are read under fsRoot. It returns the
// paths whose ACL state could not be read, which the dump records as errors.
func Stage(ctx context.Context, dir, fsRoot string, plan *config.Plan, t Tools) ([]string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("dumps: %w", err)
	}
	wanted := map[string]bool{dssFile: plan.DSMConfig, sqlFile: plan.Postgres, pkgFile: plan.DSMConfig}
	for name, want := range wanted {
		if want {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("dumps: %w", err)
		}
	}
	if plan.DSMConfig {
		if err := stageDSMConfig(ctx, dir, t); err != nil {
			return nil, err
		}
		if err := stagePackages(dir, t); err != nil {
			return nil, err
		}
	}
	if plan.Postgres {
		if err := stagePostgres(ctx, dir, t); err != nil {
			return nil, err
		}
	}
	return stageACL(ctx, dir, fsRoot, plan, t)
}

func stageDSMConfig(ctx context.Context, dir string, t Tools) error {
	tmp := filepath.Join(dir, ".tmp.dss")
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("dumps: %w", err)
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, t.Synoconfbkp, "export", "--filepath="+tmp)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("dumps: synoconfbkp export: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return fmt.Errorf("dumps: %w", err)
	}
	return rename(tmp, filepath.Join(dir, dssFile))
}

func stagePostgres(ctx context.Context, dir string, t Tools) error {
	tmp := filepath.Join(dir, ".tmp.sql")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("dumps: %w", err)
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, t.Su, "-s", "/bin/sh", "postgres", "-c", "pg_dumpall")
	cmd.Dir = "/" // the postgres user cannot enter the caller's directory
	cmd.Stdout = f
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	closeErr := f.Close()
	if runErr != nil {
		os.Remove(tmp)
		return fmt.Errorf("dumps: pg_dumpall: %w: %s", runErr, strings.TrimSpace(stderr.String()))
	}
	if closeErr != nil {
		os.Remove(tmp)
		return fmt.Errorf("dumps: %w", closeErr)
	}
	return rename(tmp, filepath.Join(dir, sqlFile))
}

func stagePackages(dir string, t Tools) error {
	entries, err := os.ReadDir(t.PackagesDir)
	if err != nil {
		return fmt.Errorf("dumps: packages: %w", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		b.WriteString(n + "\n")
	}
	tmp := filepath.Join(dir, ".tmp.txt")
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return fmt.Errorf("dumps: %w", err)
	}
	return rename(tmp, filepath.Join(dir, pkgFile))
}

func rename(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return fmt.Errorf("dumps: %w", err)
	}
	return nil
}
