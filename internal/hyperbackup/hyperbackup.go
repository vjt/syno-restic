// Package hyperbackup reads what Hyper Backup knew of its runs, so that a plan's history goes back to before
// syno-restic: its backup log (synobackup.log, every run of every task, with start, end, result and file counts),
// and a task's storage_statistics.db (bytes and sizes, for the versions the task still keeps). Nothing is guessed: a
// value neither of them recorded is not written.
package hyperbackup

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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vjt/syno-restic/internal/fsutil"
	"github.com/vjt/syno-restic/internal/runs"
)

// Result is how a Hyper Backup run ended, in its log's words: "success" (finished successfully), "partial" (partially
// completed), "failed", "cancelled", "suspended"; "" when the log has no end for it (the next one started first).
type Result string

// Run is one run of one Hyper Backup task: from «Backup task started.» (or «Started to resume backup task.») to the
// first line that ends it. Finished is zero when the log has no end for it.
type Run struct {
	Task                              string
	Started                           time.Time
	Finished                          time.Time
	Result                            Result
	Error                             string // the line that says why it did not end well
	Scanned, New, Modified, Unchanged *int64 // the counts of «finished successfully», those it has
}

// Version is a row of storage_statistics.db: one backup version of the task, with what it stored.
type Version struct {
	Start, End                       int64 // unix seconds: the version's data phase
	ID                               *int64
	SourceSizeKB, TargetSizeKB       *int64
	Total, Modified, New, Unchanged  *int64
	Removed                          *int64
	CompressedSize, UncompressedSize *int64
}

var (
	lineRe   = regexp.MustCompile(`^[a-z]+\t([0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2})\t[^\t]*\t\[[^\]]*\]\[([^\]]*)\] (.*)$`)
	countRes = map[string]*regexp.Regexp{
		"scanned":   regexp.MustCompile(`\[([0-9]+) files scanned\]`),
		"new":       regexp.MustCompile(`\[([0-9]+) new files\]`),
		"modified":  regexp.MustCompile(`\[([0-9]+) files modified\]`),
		"unchanged": regexp.MustCompile(`\[([0-9]+) files unchanged\]`),
	}
)

const logTime = "2006/01/02 15:04:05"

// ends maps the start of a line that ends a run to the run's result.
var ends = []struct {
	prefix string
	result Result
}{
	{"Backup task finished successfully.", "success"},
	{"Backup task was partially completed.", "partial"},
	{"Failed to backup data.", "failed"},
	{"Failed to run backup task.", "failed"},
	{"Backup data was cancelled.", "cancelled"},
	{"Backup task was cancelled.", "cancelled"},
	{"Backup task was suspended", "suspended"},
}

// ParseLog reads a synobackup.log (DSM writes it in English, in the NAS's local time, loc) into the runs it ends,
// in the order they started. open counts the runs still going at the end of the log: they are not returned.
func ParseLog(r io.Reader, loc *time.Location) (done []Run, open int, err error) {
	current := map[string]*Run{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		m := lineRe.FindStringSubmatch(sc.Text())
		if m == nil {
			continue // a line of another kind: a task's setting, a rotation, an integrity check
		}
		at, err := time.ParseInLocation(logTime, m[1], loc)
		if err != nil {
			return nil, 0, fmt.Errorf("line %d: %w", n, err)
		}
		task, msg := m[2], m[3]
		if strings.HasPrefix(msg, "Backup task started.") || strings.HasPrefix(msg, "Started to resume backup task.") {
			if prev := current[task]; prev != nil {
				done = append(done, *prev) // no end in the log: its result stays unknown
			}
			current[task] = &Run{Task: task, Started: at}
			continue
		}
		run := current[task]
		if run == nil {
			continue
		}
		if strings.HasPrefix(msg, "Exception occurred while backing up data.") {
			run.Error = msg
			continue
		}
		for _, e := range ends {
			if !strings.HasPrefix(msg, e.prefix) {
				continue
			}
			run.Finished, run.Result = at, e.result
			switch e.result {
			case "success":
				run.Error = ""
				run.Scanned, run.New = count(msg, "scanned"), count(msg, "new")
				run.Modified, run.Unchanged = count(msg, "modified"), count(msg, "unchanged")
			case "partial":
				run.Error = ""
			default:
				if run.Error == "" {
					run.Error = msg
				}
			}
			done = append(done, *run)
			delete(current, task)
			break
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	sort.SliceStable(done, func(i, j int) bool { return done[i].Started.Before(done[j].Started) })
	return done, len(current), nil
}

func count(msg, what string) *int64 {
	m := countRes[what].FindStringSubmatch(msg)
	if m == nil {
		return nil
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return nil
	}
	return &n
}

// versionsQuery reads each version under the table's own column names, with the target's size after the backup that
// made it (action_type 1 in target_table; 2 are rotations, with no version). Sizes are in KB, bytes are bytes.
const versionsQuery = `SELECT s.start_time, s.end_time, s.version_id, s.source_size, s.total_count, s.modify_count,
 s.new_count, s.unchange_count, s.remove_count, s.compress_size, s.uncompress_size,
 (SELECT t.target_size FROM target_table t WHERE t.version_id = s.version_id AND t.action_type = 1) AS target_size
 FROM source_table s ORDER BY s.start_time`

// ReadVersions reads storage_statistics.db with the sqlite3 program (DSM's /usr/bin/sqlite3), read-only.
func ReadVersions(ctx context.Context, sqlite3, db string) ([]Version, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, sqlite3, "-readonly", "-json", db, versionsQuery)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("sqlite3 %s: %w: %s", db, err, strings.TrimSpace(stderr.String()))
	}
	if len(bytes.TrimSpace(stdout.Bytes())) == 0 {
		return nil, nil // no rows: sqlite3 prints nothing
	}
	var rows []struct {
		Start        *int64 `json:"start_time"`
		End          *int64 `json:"end_time"`
		ID           *int64 `json:"version_id"`
		SourceSize   *int64 `json:"source_size"`
		TargetSize   *int64 `json:"target_size"`
		Total        *int64 `json:"total_count"`
		Modified     *int64 `json:"modify_count"`
		New          *int64 `json:"new_count"`
		Unchanged    *int64 `json:"unchange_count"`
		Removed      *int64 `json:"remove_count"`
		Compressed   *int64 `json:"compress_size"`
		Uncompressed *int64 `json:"uncompress_size"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		return nil, fmt.Errorf("sqlite3 %s: %w", db, err)
	}
	out := make([]Version, 0, len(rows))
	for i, r := range rows {
		if r.Start == nil || r.End == nil {
			return nil, fmt.Errorf("%s: version row %d has no start or end time", db, i+1)
		}
		out = append(out, Version{
			Start: *r.Start, End: *r.End, ID: r.ID, SourceSizeKB: r.SourceSize, TargetSizeKB: r.TargetSize,
			Total: r.Total, Modified: r.Modified, New: r.New, Unchanged: r.Unchanged, Removed: r.Removed,
			CompressedSize: r.Compressed, UncompressedSize: r.Uncompressed,
		})
	}
	return out, nil
}

// Record is the run record written for a Hyper Backup run, runs/<plan>/<start>.hyperbackup.json. summary carries
// restic's keys for what means the same; the rest of what Hyper Backup said is under hyperbackup, in its units.
// There is no exit code: Hyper Backup had none.
type Record struct {
	Plan        string     `json:"plan"`
	Op          string     `json:"op"`
	Source      string     `json:"source"`
	Started     time.Time  `json:"started"`
	Finished    *time.Time `json:"finished,omitempty"`
	Error       string     `json:"error,omitempty"`
	Summary     *Summary   `json:"summary,omitempty"`
	HyperBackup Detail     `json:"hyperbackup"`
}

// Summary: files_* from the log's counts (or the version's, when the log line has none); data_added is the
// version's uncompress_size, the data it stored before compression, as restic's data_added.
type Summary struct {
	FilesNew        *int64 `json:"files_new,omitempty"`
	FilesChanged    *int64 `json:"files_changed,omitempty"`
	FilesUnmodified *int64 `json:"files_unmodified,omitempty"`
	DataAdded       *int64 `json:"data_added,omitempty"`
}

// Detail is the rest, under Hyper Backup's own names: the task, its result, and the version's statistics.
type Detail struct {
	Task                string `json:"task"`
	Result              Result `json:"result,omitempty"`
	FilesScanned        *int64 `json:"files_scanned,omitempty"`
	FilesRemoved        *int64 `json:"files_removed,omitempty"`
	Version             *int64 `json:"version,omitempty"`
	DataAddedCompressed *int64 `json:"data_added_compressed,omitempty"`
	SourceSizeKB        *int64 `json:"source_size_kb,omitempty"`
	TargetSizeKB        *int64 `json:"target_size_kb,omitempty"`
}

// Records joins the runs of every task with the versions of task (none: no statistics) and returns one record
// per run of plan. A version belongs to the first run of task that started at or after its start, and before the
// next version's start, and made a version (success or partial): a run suspended and resumed makes its version in
// the run that resumed it. A version no run made is a record of its own, its times from the database. Where the
// log and the database both count the files of a version, they must agree.
func Records(plan string, logRuns []Run, task string, versions []Version) ([]Record, error) {
	byRun := map[int]*Version{}
	var orphans []*Version
	sorted := append([]Version(nil), versions...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	for i := range sorted {
		v := &sorted[i]
		from := time.Unix(v.Start, 0)
		var until time.Time
		if i+1 < len(sorted) {
			until = time.Unix(sorted[i+1].Start, 0)
		}
		found := -1
		for j, r := range logRuns {
			if r.Task != task || r.Started.Before(from) || (!until.IsZero() && !r.Started.Before(until)) {
				continue
			}
			if r.Result == "success" || r.Result == "partial" {
				found = j
				break
			}
		}
		if found < 0 {
			orphans = append(orphans, v)
			continue
		}
		if err := agree(logRuns[found], v); err != nil {
			return nil, err
		}
		byRun[found] = v
	}

	out := make([]Record, 0, len(logRuns)+len(orphans))
	for i, r := range logRuns {
		rec := Record{
			Plan: plan, Op: "backup", Source: "hyperbackup", Started: r.Started.UTC(), Error: r.Error,
			HyperBackup: Detail{Task: r.Task, Result: r.Result, FilesScanned: r.Scanned},
		}
		if !r.Finished.IsZero() {
			fin := r.Finished.UTC()
			rec.Finished = &fin
		}
		sum := Summary{FilesNew: r.New, FilesChanged: r.Modified, FilesUnmodified: r.Unchanged}
		if v := byRun[i]; v != nil {
			withVersion(&rec, &sum, v)
		}
		if sum != (Summary{}) {
			rec.Summary = &sum
		}
		out = append(out, rec)
	}
	for _, v := range orphans {
		start, end := time.Unix(v.Start, 0).UTC(), time.Unix(v.End, 0).UTC()
		rec := Record{Plan: plan, Op: "backup", Source: "hyperbackup", Started: start, Finished: &end,
			HyperBackup: Detail{Task: task}}
		var sum Summary
		withVersion(&rec, &sum, v)
		if sum != (Summary{}) {
			rec.Summary = &sum
		}
		out = append(out, rec)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out, nil
}

// withVersion adds a version's statistics; the log's counts stay where it has them.
func withVersion(rec *Record, sum *Summary, v *Version) {
	or := func(have, from *int64) *int64 {
		if have != nil {
			return have
		}
		return from
	}
	sum.FilesNew, sum.FilesChanged, sum.FilesUnmodified = or(sum.FilesNew, v.New), or(sum.FilesChanged, v.Modified),
		or(sum.FilesUnmodified, v.Unchanged)
	sum.DataAdded = v.UncompressedSize
	d := &rec.HyperBackup
	d.FilesScanned, d.FilesRemoved, d.Version = or(d.FilesScanned, v.Total), v.Removed, v.ID
	d.DataAddedCompressed, d.SourceSizeKB, d.TargetSizeKB = v.CompressedSize, v.SourceSizeKB, v.TargetSizeKB
}

// agree checks the counts the log and the database both have for one version.
func agree(r Run, v *Version) error {
	for _, c := range []struct {
		name    string
		log, db *int64
	}{
		{"scanned", r.Scanned, v.Total}, {"new", r.New, v.New},
		{"modified", r.Modified, v.Modified}, {"unchanged", r.Unchanged, v.Unchanged},
	} {
		if c.log != nil && c.db != nil && *c.log != *c.db {
			return fmt.Errorf("the run of %s started %s and version %s disagree on files %s: %d in the log, %d in the "+
				"database", r.Task, r.Started.Format(time.RFC3339), idText(v.ID), c.name, *c.log, *c.db)
		}
	}
	return nil
}

func idText(id *int64) string {
	if id == nil {
		return "(no id)"
	}
	return strconv.FormatInt(*id, 10)
}

// Merge joins the runs of several logs (the same log at two places, an old copy and the current one). A run is
// known by its task and start; two logs that tell the same run differently are an error.
func Merge(logs ...[]Run) ([]Run, error) {
	type key struct {
		task  string
		start int64
	}
	seen := map[key]Run{}
	var out []Run
	for _, l := range logs {
		for _, r := range l {
			k := key{r.Task, r.Started.Unix()}
			if prev, ok := seen[k]; ok {
				if !sameRun(prev, r) {
					return nil, fmt.Errorf("the logs disagree on the run of %s started %s", r.Task,
						r.Started.Format(time.RFC3339))
				}
				continue
			}
			seen[k] = r
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out, nil
}

func sameRun(a, b Run) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return bytes.Equal(ja, jb)
}

// Outcome of Write: how many records were written (new or changed) and how many were already there as they are.
type Outcome struct{ Written, Unchanged int }

// Write puts the records into root's runs/<plan>/ as <start>.hyperbackup.json, shared with group gid as runs.Share
// does (0 or below: root's alone). A record already there with the same bytes is left alone, so importing again adds nothing; one
// with other bytes is replaced. Two runs with the same start (two tasks in the same second) are refused before
// anything is written. Nothing else in the directory is touched.
func Write(root, plan string, recs []Record, gid int) (Outcome, error) {
	var o Outcome
	names := map[string]Record{}
	for _, rec := range recs {
		name := rec.Started.UTC().Format(runs.TimeLayout) + runs.ImportedSuffix
		if prev, ok := names[name]; ok {
			return o, fmt.Errorf("two runs start at %s: %s and %s", rec.Started.Format(time.RFC3339),
				prev.HyperBackup.Task, rec.HyperBackup.Task)
		}
		names[name] = rec
	}
	dir := runs.Dir(root, plan)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return o, err
	}
	for name, rec := range names {
		b, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			return o, err
		}
		b = append(b, '\n')
		path := filepath.Join(dir, name)
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, b) {
			o.Unchanged++
			continue
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return o, err
		}
		if err := fsutil.WriteFileAtomic(path, b, 0o600); err != nil {
			return o, err
		}
		o.Written++
	}
	return o, runs.Share(root, plan, gid)
}
