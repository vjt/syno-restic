package hyperbackup

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func n(v int64) *int64 { return &v }

func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC)
	if err != nil {
		panic(err)
	}
	return t
}

func parseFixture(t *testing.T) []Run {
	t.Helper()
	f, err := os.Open("testdata/synobackup.log")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	done, open, err := ParseLog(f, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if open != 1 {
		t.Errorf("open = %d, want 1 (the run started at the end of the log)", open)
	}
	return done
}

// The log's runs: each from its start (or resume) to the first line that ends it, the error from the exception
// line before it, the counts of «finished successfully» only where the line has them.
func TestParseLog(t *testing.T) {
	got := parseFixture(t)
	want := []Run{
		{Task: "Cloud A", Started: at("2020-01-05 10:00:20"), Finished: at("2020-01-05 11:00:00"), Result: "success"},
		{Task: "Cloud A", Started: at("2020-01-12 03:00:03"), Finished: at("2020-01-12 04:10:05"), Result: "failed",
			Error: "Exception occurred while backing up data. (The backup task was manually suspended.)"},
		{Task: "Cloud A", Started: at("2020-01-12 09:00:00"), Finished: at("2020-01-13 05:30:00"), Result: "success",
			Scanned: n(1000), New: n(1000)},
		{Task: "Cloud A", Started: at("2020-01-19 03:00:02"), Finished: at("2020-01-19 03:40:00"), Result: "success",
			Scanned: n(1010), New: n(12), Modified: n(3), Unchanged: n(995)},
		{Task: "Cloud B", Started: at("2020-01-19 03:00:04"), Finished: at("2020-01-19 03:41:04"), Result: "cancelled",
			Error: "Exception occurred while backing up data. (The backup task was cancelled.)"},
		{Task: "Cloud A", Started: at("2020-01-26 03:00:01"), Finished: at("2020-01-26 03:20:00"), Result: "partial"},
		{Task: "Cloud A", Started: at("2020-02-02 03:00:02")},
		{Task: "Cloud A", Started: at("2020-02-06 09:00:00"), Finished: at("2020-02-06 09:01:00"), Result: "failed",
			Error: "Failed to run backup task."},
	}
	if len(got) != len(want) {
		t.Fatalf("%d runs, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("run %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

// The log's times are the NAS's local time.
func TestParseLogLocalTime(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("no zoneinfo:", err)
	}
	log := "info\t2020/07/01 03:00:00\tSYSTEM:\t[Google Drive][Cloud A] Backup task started.\n" +
		"info\t2020/07/01 04:00:00\tSYSTEM:\t[Google Drive][Cloud A] Backup task finished successfully.\n"
	done, _, err := ParseLog(strings.NewReader(log), rome)
	if err != nil || len(done) != 1 {
		t.Fatalf("%v, %v", done, err)
	}
	if got := done[0].Started.UTC(); !got.Equal(at("2020-07-01 01:00:00")) {
		t.Errorf("started %v, want 01:00 UTC", got)
	}
}

func versions() []Version {
	return []Version{
		{Start: at("2020-01-12 03:00:00").Unix(), End: at("2020-01-12 04:05:00").Unix(), ID: n(1),
			SourceSizeKB: n(2000), TargetSizeKB: n(3000), Total: n(1000), Modified: n(0), New: n(1000), Unchanged: n(0),
			Removed: n(0), CompressedSize: n(4000), UncompressedSize: n(5000)},
		{Start: at("2020-01-19 03:00:00").Unix(), End: at("2020-01-19 03:39:00").Unix(), ID: n(2),
			SourceSizeKB: n(2010), TargetSizeKB: n(3010), Total: n(1010), Modified: n(3), New: n(12), Unchanged: n(995),
			Removed: n(2), CompressedSize: n(40), UncompressedSize: n(50)},
		{Start: at("2020-01-26 03:00:00").Unix(), End: at("2020-01-26 03:19:00").Unix(), ID: n(3),
			SourceSizeKB: n(2020), Total: n(1011), Modified: n(0), New: n(1), Unchanged: n(1010), Removed: n(0),
			CompressedSize: n(7), UncompressedSize: n(8)},
		{Start: at("2020-03-01 03:00:00").Unix(), End: at("2020-03-01 04:00:00").Unix(), ID: n(4),
			Total: n(1020), New: n(9)},
	}
}

func jsonOf(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// A version goes to the run that made it: the resumed run, not the one suspended; a partial run takes the version's
// counts; a version no run made is a record of its own; a run with no version has no bytes, and no zeros either.
func TestRecordsJoinVersions(t *testing.T) {
	recs, err := Records("nas", parseFixture(t), "Cloud A", versions())
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 9 {
		t.Fatalf("%d records, want 8 runs and 1 version alone", len(recs))
	}
	byStart := map[string]map[string]any{}
	for _, r := range recs {
		byStart[r.Started.Format("2006-01-02 15:04:05")] = jsonOf(t, r)
	}
	check := func(start, want string) {
		t.Helper()
		got, err := json.Marshal(byStart[start])
		if err != nil {
			t.Fatal(err)
		}
		var w map[string]any
		if err := json.Unmarshal([]byte(want), &w); err != nil {
			t.Fatal(err)
		}
		wb, _ := json.Marshal(w)
		if string(got) != string(wb) {
			t.Errorf("record started %s:\n got %s\nwant %s", start, got, wb)
		}
	}
	check("2020-01-05 10:00:20", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-01-05T10:00:20Z",
		"finished":"2020-01-05T11:00:00Z","hyperbackup":{"task":"Cloud A","result":"success"}}`)
	check("2020-01-12 03:00:03", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-01-12T03:00:03Z",
		"finished":"2020-01-12T04:10:05Z",
		"error":"Exception occurred while backing up data. (The backup task was manually suspended.)",
		"hyperbackup":{"task":"Cloud A","result":"failed"}}`)
	check("2020-01-12 09:00:00", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-01-12T09:00:00Z",
		"finished":"2020-01-13T05:30:00Z",
		"summary":{"files_new":1000,"files_changed":0,"files_unmodified":0,"data_added":5000},
		"hyperbackup":{"task":"Cloud A","result":"success","files_scanned":1000,"files_removed":0,"version":1,
		"data_added_compressed":4000,"source_size_kb":2000,"target_size_kb":3000}}`)
	check("2020-01-19 03:00:02", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-01-19T03:00:02Z",
		"finished":"2020-01-19T03:40:00Z",
		"summary":{"files_new":12,"files_changed":3,"files_unmodified":995,"data_added":50},
		"hyperbackup":{"task":"Cloud A","result":"success","files_scanned":1010,"files_removed":2,"version":2,
		"data_added_compressed":40,"source_size_kb":2010,"target_size_kb":3010}}`)
	check("2020-01-19 03:00:04", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-01-19T03:00:04Z",
		"finished":"2020-01-19T03:41:04Z",
		"error":"Exception occurred while backing up data. (The backup task was cancelled.)",
		"hyperbackup":{"task":"Cloud B","result":"cancelled"}}`)
	check("2020-01-26 03:00:01", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-01-26T03:00:01Z",
		"finished":"2020-01-26T03:20:00Z",
		"summary":{"files_new":1,"files_changed":0,"files_unmodified":1010,"data_added":8},
		"hyperbackup":{"task":"Cloud A","result":"partial","files_scanned":1011,"files_removed":0,"version":3,
		"data_added_compressed":7,"source_size_kb":2020}}`)
	check("2020-02-02 03:00:02", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-02-02T03:00:02Z",
		"hyperbackup":{"task":"Cloud A"}}`)
	check("2020-03-01 03:00:00", `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2020-03-01T03:00:00Z",
		"finished":"2020-03-01T04:00:00Z","summary":{"files_new":9},
		"hyperbackup":{"task":"Cloud A","files_scanned":1020,"version":4}}`)
}

// Without statistics every run is a record, with what the log says and nothing else.
func TestRecordsWithoutVersions(t *testing.T) {
	recs, err := Records("nas", parseFixture(t), "", nil)
	if err != nil || len(recs) != 8 {
		t.Fatalf("%d records, %v", len(recs), err)
	}
	for _, r := range recs {
		if r.Summary != nil && r.Summary.DataAdded != nil {
			t.Errorf("bytes without statistics: %+v", r)
		}
	}
}

// The log and the database counting one version differently is a contradiction, not something to pick from.
func TestRecordsRefuseDisagreement(t *testing.T) {
	v := versions()
	v[1].New = n(13)
	if _, err := Records("nas", parseFixture(t), "Cloud A", v); err == nil || !strings.Contains(err.Error(), "files new") {
		t.Fatalf("err = %v", err)
	}
}

// Statistics of another task are not joined to this one's runs.
func TestRecordsOnlyJoinTheTask(t *testing.T) {
	recs, err := Records("nas", parseFixture(t), "Cloud B", versions()[1:2])
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 9 {
		t.Fatalf("%d records, want the version alone besides the 8 runs", len(recs))
	}
	for _, r := range recs {
		if r.HyperBackup.Version != nil && r.HyperBackup.Result != "" {
			t.Errorf("version joined to a run: %+v", r)
		}
	}
}

// The same log at two places (an old copy and the current one) counts each run once; two logs telling one run
// differently are an error.
func TestMerge(t *testing.T) {
	runs := parseFixture(t)
	merged, err := Merge(runs[:3], runs)
	if err != nil || !reflect.DeepEqual(merged, runs) {
		t.Fatalf("merge: %v\n%+v", err, merged)
	}
	other := append([]Run(nil), runs...)
	other[0].Result = "failed"
	if _, err := Merge(runs, other); err == nil {
		t.Fatal("conflicting logs merged")
	}
}

func readDir(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// Writing is idempotent: the second time nothing is written; a record that changed is replaced; the engine's own
// records are never touched; the history is shared with the group.
func TestWrite(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "runs", "nas")
	native := filepath.Join(dir, "20200201T030000Z.json")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(native, []byte(`{"plan":"nas","op":"backup"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	recs, err := Records("nas", parseFixture(t), "Cloud A", versions())
	if err != nil {
		t.Fatal(err)
	}
	gid := os.Getgid()
	o, err := Write(root, "nas", recs, gid)
	if err != nil || o != (Outcome{Written: 9}) {
		t.Fatalf("first write: %+v, %v", o, err)
	}
	first := readDir(t, dir)
	if len(first) != 10 || first["20200112T090000Z.hyperbackup.json"] == "" {
		t.Fatalf("files: %v", first)
	}
	if first["20200201T030000Z.json"] != `{"plan":"nas","op":"backup"}`+"\n" {
		t.Errorf("native record changed: %q", first["20200201T030000Z.json"])
	}
	o, err = Write(root, "nas", recs, gid)
	if err != nil || o != (Outcome{Unchanged: 9}) {
		t.Fatalf("second write: %+v, %v", o, err)
	}
	if again := readDir(t, dir); !reflect.DeepEqual(again, first) {
		t.Error("the second write changed the directory")
	}
	recs[0].Error = "changed"
	if o, err = Write(root, "nas", recs, gid); err != nil || o != (Outcome{Written: 1, Unchanged: 8}) {
		t.Fatalf("third write: %+v, %v", o, err)
	}
	if gid > 0 {
		fi, err := os.Stat(filepath.Join(dir, "20200105T100020Z.hyperbackup.json"))
		if err != nil || fi.Mode().Perm() != 0o640 {
			t.Errorf("imported record: %v, %v", fi, err)
		}
	}
}

func TestWriteRefusesTwoRunsInOneSecond(t *testing.T) {
	root := t.TempDir()
	recs := []Record{
		{Plan: "nas", Op: "backup", Source: "hyperbackup", Started: at("2020-01-01 03:00:00"), HyperBackup: Detail{Task: "A"}},
		{Plan: "nas", Op: "backup", Source: "hyperbackup", Started: at("2020-01-01 03:00:00"), HyperBackup: Detail{Task: "B"}},
	}
	if _, err := Write(root, "nas", recs, -1); err == nil || !strings.Contains(err.Error(), "two runs") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "runs")); !os.IsNotExist(err) {
		t.Errorf("something was written: %v", err)
	}
}

// sqlite3 is called read-only, in JSON mode, on the database given.
func TestReadVersionsArgs(t *testing.T) {
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("FAKE_SQLITE3_ARGS", args)
	t.Setenv("FAKE_SQLITE3_STDOUT", `[{"start_time":100,"end_time":200,"version_id":7,"source_size":1,`+
		`"total_count":5,"modify_count":1,"new_count":2,"unchange_count":2,"remove_count":0,"compress_size":30,`+
		`"uncompress_size":40,"target_size":null}]`)
	fake, err := filepath.Abs("testdata/fake-sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadVersions(context.Background(), fake, "/x/storage_statistics.db")
	if err != nil {
		t.Fatal(err)
	}
	want := []Version{{Start: 100, End: 200, ID: n(7), SourceSizeKB: n(1), Total: n(5), Modified: n(1), New: n(2),
		Unchanged: n(2), Removed: n(0), CompressedSize: n(30), UncompressedSize: n(40)}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("versions %+v", got)
	}
	a, _ := os.ReadFile(args)
	if !strings.HasPrefix(string(a), "-readonly\n-json\n/x/storage_statistics.db\nSELECT ") {
		t.Errorf("argv: %q", a)
	}
}

func TestReadVersionsNoRowsAndFailure(t *testing.T) {
	fake, _ := filepath.Abs("testdata/fake-sqlite3")
	t.Setenv("FAKE_SQLITE3_ARGS", filepath.Join(t.TempDir(), "args"))
	t.Setenv("FAKE_SQLITE3_STDOUT", "")
	if got, err := ReadVersions(context.Background(), fake, "db"); err != nil || len(got) != 0 {
		t.Fatalf("no rows: %v, %v", got, err)
	}
	t.Setenv("FAKE_SQLITE3_EXIT", "1")
	t.Setenv("FAKE_SQLITE3_STDERR", "Error: no such table: source_table")
	if _, err := ReadVersions(context.Background(), fake, "db"); err == nil ||
		!strings.Contains(err.Error(), "no such table") {
		t.Fatalf("err = %v", err)
	}
}

// The query against Hyper Backup's own schema, where a sqlite3 program is there to run it.
func TestReadVersionsRealSchema(t *testing.T) {
	sqlite3, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("no sqlite3:", err)
	}
	db := filepath.Join(t.TempDir(), "storage_statistics.db")
	schema := `CREATE TABLE source_table (start_time INTEGER, end_time INTEGER, source_size INTEGER, total_count INTEGER,
 modify_count INTEGER, new_count INTEGER, unchange_count INTEGER, remove_count INTEGER, file_size_distribution TEXT,
 version_id INTEGER, compress_size INTEGER, uncompress_size INTEGER, PRIMARY KEY (end_time));
CREATE TABLE target_table (start_time INTEGER, end_time INTEGER, action_type INTEGER, target_size INTEGER,
 version_id INTEGER, PRIMARY KEY (end_time));
CREATE TABLE versions (version_number INTEGER, PRIMARY KEY (version_number));
INSERT INTO source_table VALUES (200, 300, 20, 6, 0, 1, 5, 0, '{}', 2, 3, 4);
INSERT INTO source_table VALUES (100, 150, 10, 5, 1, 2, 2, 0, '{}', 1, 30, 40);
INSERT INTO target_table VALUES (0, 0, 3, 0, 0);
INSERT INTO target_table VALUES (100, 160, 1, 1000, 1);
INSERT INTO target_table VALUES (170, 170, 2, 990, 0);`
	if out, err := exec.Command(sqlite3, db, schema).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got, err := ReadVersions(context.Background(), sqlite3, db)
	if err != nil {
		t.Fatal(err)
	}
	want := []Version{
		{Start: 100, End: 150, ID: n(1), SourceSizeKB: n(10), TargetSizeKB: n(1000), Total: n(5), Modified: n(1),
			New: n(2), Unchanged: n(2), Removed: n(0), CompressedSize: n(30), UncompressedSize: n(40)},
		{Start: 200, End: 300, ID: n(2), SourceSizeKB: n(20), Total: n(6), Modified: n(0), New: n(1), Unchanged: n(5),
			Removed: n(0), CompressedSize: n(3), UncompressedSize: n(4)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("versions\n got %+v\nwant %+v", got, want)
	}
}
