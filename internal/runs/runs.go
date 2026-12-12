// Package runs is the run history of a plan as it lies in the state dir: runs/<plan>/, one JSON file per run. The
// engine writes one record per run of its own (<ts>.json) and keeps the newest 60; `import-hyperbackup` writes one
// per Hyper Backup run (<ts>.hyperbackup.json), which the engine's retention leaves alone. <ts> is the run's start,
// UTC, 20060102T150405Z. The engine runs as root and the page's API as the package user: Share lets the package's
// group read the history, never write it.
package runs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
)

// TimeLayout names a record by its run's start.
const TimeLayout = "20060102T150405Z"

// ImportedSuffix ends the name of a record that import-hyperbackup wrote.
const ImportedSuffix = ".hyperbackup.json"

var (
	nativeRe = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z\.json$`)
	recordRe = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z(\.hyperbackup)?\.json$`)
)

// IsNative says whether name is a record the engine wrote, the only ones its retention counts and removes.
func IsNative(name string) bool { return nativeRe.MatchString(name) }

// IsRecord says whether name is a record of either kind.
func IsRecord(name string) bool { return recordRe.MatchString(name) }

// Dir is plan's history under the state dir root.
func Dir(root, plan string) string { return filepath.Join(root, "runs", plan) }

// Share makes the history of plan readable by group gid: runs/ and runs/<plan>/ 0750, every record 0640, owner
// unchanged. A gid of 0 (root's own) or below leaves everything as it is: root's alone. Other files are not touched.
func Share(root, plan string, gid int) error {
	if gid <= 0 {
		return nil
	}
	dir := Dir(root, plan)
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := setMode(d, gid, 0o750); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && IsRecord(e.Name()) {
			if err := setMode(filepath.Join(dir, e.Name()), gid, 0o640); err != nil {
				return err
			}
		}
	}
	return nil
}

// setMode gives path group gid and mode perm. Lchown and a check that path is no link: a link in root's dir is not
// root's to follow.
func setMode(path string, gid int, perm os.FileMode) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s: a symbolic link", path)
	}
	if err := os.Lchown(path, -1, gid); err != nil {
		return err
	}
	return os.Chmod(path, perm)
}

// maxRecord bounds what the API reads of one record; the engine's are about 600 bytes.
const maxRecord = 64 << 10

// Run is one record as the page shows it, whichever kind it is. A pointer left nil is a value the run's record does
// not have: Hyper Backup's log has no bytes, its statistics only cover its last year.
type Run struct {
	Source          string     `json:"source"` // "restic" or "hyperbackup"
	Task            string     `json:"task,omitempty"`
	Op              string     `json:"op"`
	Started         time.Time  `json:"started"`
	Finished        *time.Time `json:"finished,omitempty"`
	Outcome         string     `json:"outcome"` // "ok", "partial" (saved, some files not), "failed", "unknown"
	Error           string     `json:"error,omitempty"`
	ForgetError     string     `json:"forget_error,omitempty"`
	Snapshot        string     `json:"snapshot,omitempty"`
	FilesNew        *int64     `json:"files_new,omitempty"`
	FilesChanged    *int64     `json:"files_changed,omitempty"`
	FilesUnmodified *int64     `json:"files_unmodified,omitempty"`
	DataAdded       *int64     `json:"data_added,omitempty"`
	Size            *int64     `json:"size,omitempty"` // bytes of the sources the run read
}

// record is the union of both kinds of record, as written.
type record struct {
	Op          string     `json:"op"`
	Source      string     `json:"source"`
	Started     time.Time  `json:"started"`
	Finished    *time.Time `json:"finished"`
	ExitCode    *int       `json:"exit_code"`
	Error       string     `json:"error"`
	ForgetError string     `json:"forget_error"`
	Summary     *struct {
		SnapshotID      string `json:"snapshot_id"`
		FilesNew        *int64 `json:"files_new"`
		FilesChanged    *int64 `json:"files_changed"`
		FilesUnmodified *int64 `json:"files_unmodified"`
		DataAdded       *int64 `json:"data_added"`
		TotalBytes      *int64 `json:"total_bytes_processed"`
		ExitCode        *int   `json:"exit_code"`
	} `json:"summary"`
	HyperBackup *struct {
		Task         string `json:"task"`
		Result       string `json:"result"`
		SourceSizeKB *int64 `json:"source_size_kb"`
	} `json:"hyperbackup"`
}

// ErrUnreadable: the history is there but this process may not read it (a release before Share, or no group).
var ErrUnreadable = errors.New("runs: the history is not readable")

// List reads plan's history, oldest first. No history yet is an empty list. A record that is not one (not JSON,
// over 64 KiB, no start) is an error naming it: the history is root's, so a bad record is a bug, not input to skip.
func List(root, plan string) ([]Run, error) {
	dir := Dir(root, plan)
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return []Run{}, nil
	case errors.Is(err, os.ErrPermission):
		return nil, ErrUnreadable
	case err != nil:
		return nil, err
	}
	out := []Run{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !IsRecord(e.Name()) {
			continue
		}
		r, err := read(filepath.Join(dir, e.Name()))
		if errors.Is(err, os.ErrPermission) {
			return nil, ErrUnreadable
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out, nil
}

func read(path string) (Run, error) {
	f, err := os.Open(path)
	if err != nil {
		return Run{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxRecord+1))
	if err != nil {
		return Run{}, err
	}
	if len(b) > maxRecord {
		return Run{}, errors.New("over 64 KiB")
	}
	var rec record
	if err := json.Unmarshal(b, &rec); err != nil {
		return Run{}, err
	}
	if rec.Started.IsZero() {
		return Run{}, errors.New("no start")
	}
	r := Run{
		Source: "restic", Op: rec.Op, Started: rec.Started, Finished: rec.Finished, Error: rec.Error,
		ForgetError: rec.ForgetError,
	}
	if s := rec.Summary; s != nil {
		r.Snapshot, r.FilesNew, r.FilesChanged, r.FilesUnmodified, r.DataAdded, r.Size =
			s.SnapshotID, s.FilesNew, s.FilesChanged, s.FilesUnmodified, s.DataAdded, s.TotalBytes
	}
	if rec.Source == "hyperbackup" && rec.HyperBackup != nil {
		hb := rec.HyperBackup
		r.Source, r.Task, r.Size = "hyperbackup", hb.Task, nil
		if hb.SourceSizeKB != nil {
			size := *hb.SourceSizeKB * 1024
			r.Size = &size
		}
		r.Outcome = hbOutcome(hb.Result)
		return r, nil
	}
	r.Outcome = resticOutcome(rec)
	return r, nil
}

// resticOutcome: the engine's exit code; a snapshot saved with files restic could not read (restic's exit 3) is
// "partial".
func resticOutcome(rec record) string {
	switch {
	case rec.ExitCode == nil:
		return "unknown"
	case *rec.ExitCode != 0:
		return "failed"
	case rec.Summary != nil && rec.Summary.ExitCode != nil && *rec.Summary.ExitCode == 3:
		return "partial"
	}
	return "ok"
}

// hbOutcome: Hyper Backup's own result, as import-hyperbackup recorded it.
func hbOutcome(result string) string {
	switch result {
	case "success":
		return "ok"
	case "partial":
		return "partial"
	case "failed", "cancelled", "suspended":
		return "failed"
	}
	return "unknown"
}
