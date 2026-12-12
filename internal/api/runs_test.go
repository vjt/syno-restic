package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRecord(t *testing.T, root, plan, name, body string) {
	t.Helper()
	dir := filepath.Join(root, "runs", plan)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// runs.list reads the plan's history under the state dir, both kinds, oldest first.
func TestRunsList(t *testing.T) {
	s := newServer(t)
	s.StateDir = t.TempDir()
	writeRecord(t, s.StateDir, "docs", "20261212T020002Z.json", `{"plan":"docs","op":"backup",
		"started":"2026-12-12T02:00:02Z","finished":"2026-12-12T03:00:00Z","exit_code":0,"error":"",
		"summary":{"snapshot_id":"abc","files_new":1,"data_added":5,"total_bytes_processed":9,"exit_code":0}}`)
	writeRecord(t, s.StateDir, "docs", "20201206T040005Z.hyperbackup.json", `{"plan":"docs","op":"backup",
		"source":"hyperbackup","started":"2020-12-06T04:00:05Z","hyperbackup":{"task":"Cloud A"}}`)
	writeRecord(t, s.StateDir, "photo", "20261212T020002Z.json", `{"op":"backup","started":"2026-12-12T02:00:02Z"}`)
	data, e := invoke(t, s, "runs.list", map[string]any{"id": "docs"})
	if e != nil {
		t.Fatalf("%+v", e)
	}
	var out struct {
		Runs []map[string]any `json:"runs"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Runs) != 2 || out.Runs[0]["source"] != "hyperbackup" || out.Runs[0]["outcome"] != "unknown" ||
		out.Runs[1]["snapshot"] != "abc" || out.Runs[1]["outcome"] != "ok" || out.Runs[1]["size"] != float64(9) {
		t.Fatalf("runs: %s", data)
	}
}

func TestRunsListEmptyAndRefused(t *testing.T) {
	s := newServer(t)
	if out := mustOK(t, s, "runs.list", map[string]any{"id": "docs"}); len(out["runs"].([]any)) != 0 {
		t.Fatalf("no state dir: %v", out)
	}
	s.StateDir = t.TempDir()
	if out := mustOK(t, s, "runs.list", map[string]any{"id": "docs"}); len(out["runs"].([]any)) != 0 {
		t.Fatalf("no history: %v", out)
	}
	for _, id := range []any{"../etc", "", "Docs", 7} {
		mustFail(t, s, "runs.list", map[string]any{"id": id}, 400, map[bool]string{true: "id", false: "params"}[id != 7])
	}
}

func TestRunsListUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads anything")
	}
	s := newServer(t)
	s.StateDir = t.TempDir()
	writeRecord(t, s.StateDir, "docs", "20261212T020002Z.json", `{"op":"backup","started":"2026-12-12T02:00:02Z"}`)
	if err := os.Chmod(filepath.Join(s.StateDir, "runs"), 0o700&^0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(s.StateDir, "runs"), 0o700) })
	mustFail(t, s, "runs.list", map[string]any{"id": "docs"}, 503, "runs_unreadable")
}

// plans.snapshots lists the plan's snapshots of this NAS with the plan's tag, without a lock, with the saved
// password in the environment; it counts them and names the latest.
func TestPlansSnapshots(t *testing.T) {
	s := planSetup(t)
	s.Host = "nas"
	mustOK(t, s, "plans.save", savePlan(true, "docs"))
	args := filepath.Join(t.TempDir(), "args")
	setenv(t, "FAKE_RESTIC_ARGS", args, "FAKE_RESTIC_STDOUT",
		`[{"id":"bbbb","short_id":"bb","time":"2026-12-12T02:00:02.5Z","paths":["/volume1/docs"]},`+
			`{"id":"aaaa","short_id":"aa","time":"2026-12-11T02:00:02Z","paths":["/volume1/docs"]}]`)
	out := mustOK(t, s, "plans.snapshots", map[string]any{"id": "docs"})
	latest, _ := out["latest"].(map[string]any)
	if out["count"] != float64(2) || latest["id"] != "bbbb" || latest["short_id"] != "bb" ||
		latest["time"] != "2026-12-12T02:00:02.5Z" {
		t.Fatalf("reply %v", out)
	}
	a, _ := os.ReadFile(args)
	argv := "\n" + string(a)
	for _, want := range []string{"\nrclone:offsite:backups/nas\n", "\n--no-lock\nsnapshots\n--json\n--host\nnas\n--tag\nplan:docs\n"} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv lacks %q: %s", want, a)
		}
	}
	env, _ := os.ReadFile(args + ".env")
	if !strings.Contains(string(env), "RESTIC_PASSWORD=correct horse\n") {
		t.Errorf("environment: %s", env)
	}
}

func TestPlansSnapshotsNone(t *testing.T) {
	s := planSetup(t)
	s.Host = "nas"
	mustOK(t, s, "plans.save", savePlan(true, "docs"))
	setenv(t, "FAKE_RESTIC_ARGS", filepath.Join(t.TempDir(), "args"), "FAKE_RESTIC_STDOUT", "[]")
	out := mustOK(t, s, "plans.snapshots", map[string]any{"id": "docs"})
	if out["count"] != float64(0) {
		t.Fatalf("reply %v", out)
	}
	if _, ok := out["latest"]; ok {
		t.Fatalf("a latest of none: %v", out)
	}
}

func TestPlansSnapshotsFailures(t *testing.T) {
	s := planSetup(t)
	s.Host = "nas"
	mustFail(t, s, "plans.snapshots", map[string]any{"id": "docs"}, 404, "")
	mustFail(t, s, "plans.snapshots", map[string]any{"id": "../x"}, 400, "id")
	mustOK(t, s, "plans.save", savePlan(true, "docs"))
	setenv(t, "FAKE_RESTIC_ARGS", filepath.Join(t.TempDir(), "args"), "FAKE_RESTIC_EXIT", "1",
		"FAKE_RESTIC_STDERR", "Fatal: unable to open repository")
	e := mustFail(t, s, "plans.snapshots", map[string]any{"id": "docs"}, 502, "restic_failed")
	if !strings.Contains(e.Detail, "unable to open repository") {
		t.Errorf("detail %q", e.Detail)
	}
	s.Host = ""
	if _, e := invoke(t, s, "plans.snapshots", map[string]any{"id": "docs"}); e == nil || e.Code != 500 {
		t.Errorf("no host name: %+v", e)
	}
}
