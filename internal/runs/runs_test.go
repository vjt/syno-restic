package runs

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestNames(t *testing.T) {
	for name, want := range map[string][2]bool{
		"20261206T132818Z.json":             {true, true},
		"20261206T132818Z.hyperbackup.json": {false, true},
		"20261206T132818Z.log":              {false, false},
		".20261206T132818Z.json.tmp-1":      {false, false},
		"20261206T132818Z.other.json":       {false, false},
		"latest.json":                       {false, false},
	} {
		if IsNative(name) != want[0] || IsRecord(name) != want[1] {
			t.Errorf("%s: native %v record %v, want %v", name, IsNative(name), IsRecord(name), want)
		}
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func gidOf(t *testing.T, path string) int {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return int(fi.Sys().(*syscall.Stat_t).Gid)
}

// Share lets the group read the history and nothing else: the directories 0750, the records 0640, other files left.
func TestShare(t *testing.T) {
	gid := os.Getgid()
	if gid == 0 {
		t.Skip("running as group root: sharing with it is a no-op")
	}
	root := t.TempDir()
	dir := Dir(root, "nas")
	write(t, filepath.Join(dir, "20261206T132818Z.json"), "{}")
	write(t, filepath.Join(dir, "20200105T100020Z.hyperbackup.json"), "{}")
	write(t, filepath.Join(dir, "notes.txt"), "x")
	if err := Share(root, "nas", gid); err != nil {
		t.Fatal(err)
	}
	for path, perm := range map[string]os.FileMode{
		filepath.Join(root, "runs"): 0o750,
		dir:                         0o750,
		filepath.Join(dir, "20261206T132818Z.json"):             0o640,
		filepath.Join(dir, "20200105T100020Z.hyperbackup.json"): 0o640,
		filepath.Join(dir, "notes.txt"):                         0o600,
	} {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != perm {
			t.Errorf("%s: %v, %v, want %o", path, fi.Mode(), err, perm)
		}
		if perm != 0o600 && gidOf(t, path) != gid {
			t.Errorf("%s: group %d, want %d", path, gidOf(t, path), gid)
		}
	}
}

// No group (or root's): the history stays root's alone, as before this release.
func TestShareNoGroup(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(Dir(root, "nas"), "20261206T132818Z.json"), "{}")
	for _, gid := range []int{-1, 0} {
		if err := Share(root, "nas", gid); err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Stat(filepath.Join(Dir(root, "nas"), "20261206T132818Z.json"))
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("gid %d: %v", gid, fi.Mode())
		}
	}
}

func TestSharePassesOverALink(t *testing.T) {
	root := t.TempDir()
	dir := Dir(root, "nas")
	write(t, filepath.Join(root, "elsewhere"), "{}")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "elsewhere"), filepath.Join(dir, "20261206T132818Z.json")); err != nil {
		t.Fatal(err)
	}
	gid := os.Getgid()
	if gid == 0 {
		t.Skip("running as group root")
	}
	// A link is not a regular entry: Share passes over it, and the file it points to keeps its mode.
	if err := Share(root, "nas", gid); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(root, "elsewhere")); fi.Mode().Perm() != 0o600 {
		t.Errorf("followed the link: %v", fi.Mode())
	}
}

const (
	// As the engine writes them.
	resticOK = `{"plan":"nas","op":"backup","started":"2026-12-12T02:00:02.8Z","finished":"2026-12-12T04:12:50.3Z",
	"exit_code":0,"error":"","forget_error":"","summary":{"snapshot_id":"784e25d9","files_new":128,"files_changed":24,
	"files_unmodified":1036134,"data_added":2138834560,"total_bytes_processed":2663616193220,
	"total_duration":4249.18,"errors":null,"exit_code":0}}`
	resticPartial = `{"plan":"nas","op":"backup","started":"2026-12-10T02:00:01Z","finished":"2026-12-10T03:00:00Z",
	"exit_code":0,"error":"","forget_error":"restic forget: exit code 1","summary":{"snapshot_id":"aa11",
	"files_new":1,"files_changed":0,"files_unmodified":5,"data_added":10,"total_bytes_processed":20,
	"total_duration":1,"errors":["/volume1/share/x: permission denied"],"exit_code":3}}`
	resticFailed = `{"plan":"nas","op":"backup","started":"2026-12-11T02:00:01Z","finished":"2026-12-11T02:00:09Z",
	"exit_code":1,"error":"restic backup: exit code 1: Fatal: unable to open repository","forget_error":"",
	"summary":{"snapshot_id":"","files_new":0,"files_changed":0,"files_unmodified":0,"data_added":0,
	"total_bytes_processed":0,"total_duration":0,"errors":null,"exit_code":1}}`
	resticPrune = `{"plan":"nas","op":"prune","started":"2026-12-11T09:00:00Z","finished":"2026-12-11T09:30:00Z",
	"exit_code":0,"error":"","forget_error":""}`
	// As import-hyperbackup writes them.
	hbBytes = `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2026-12-06T04:00:05Z",
	"finished":"2026-12-06T11:29:09Z","summary":{"files_new":2529,"files_changed":15,"files_unmodified":1800914,
	"data_added":35317563387},"hyperbackup":{"task":"Cloud A","result":"success","files_scanned":1803458,
	"version":168,"source_size_kb":2763348336,"target_size_kb":3386678510}}`
	hbFailed = `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2019-03-01T02:00:00Z",
	"finished":"2019-03-01T02:01:00Z","error":"Failed to run backup task.",
	"hyperbackup":{"task":"Cloud B","result":"suspended"}}`
	hbNoEnd = `{"plan":"nas","op":"backup","source":"hyperbackup","started":"2019-12-01T02:30:03Z",
	"hyperbackup":{"task":"Cloud B"}}`
)

func TestList(t *testing.T) {
	root := t.TempDir()
	dir := Dir(root, "nas")
	for name, body := range map[string]string{
		"20261212T020002Z.json":             resticOK,
		"20261210T020001Z.json":             resticPartial,
		"20261211T020001Z.json":             resticFailed,
		"20261211T090000Z.json":             resticPrune,
		"20261206T040005Z.hyperbackup.json": hbBytes,
		"20190301T020000Z.hyperbackup.json": hbFailed,
		"20191201T023003Z.hyperbackup.json": hbNoEnd,
		"20261211T090000Z.log":              "not a record",
	} {
		write(t, filepath.Join(dir, name), body)
	}
	list, err := List(root, "nas")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`{"op":"backup","outcome":"failed","source":"hyperbackup","started":"2019-03-01T02:00:00Z","task":"Cloud B",
		"finished":"2019-03-01T02:01:00Z","error":"Failed to run backup task."}`,
		`{"op":"backup","outcome":"unknown","source":"hyperbackup","started":"2019-12-01T02:30:03Z","task":"Cloud B"}`,
		`{"op":"backup","outcome":"ok","source":"hyperbackup","started":"2026-12-06T04:00:05Z","task":"Cloud A",
		"finished":"2026-12-06T11:29:09Z","files_new":2529,"files_changed":15,"files_unmodified":1800914,
		"data_added":35317563387,"size":2829668696064}`,
		`{"op":"backup","outcome":"partial","source":"restic","started":"2026-12-10T02:00:01Z",
		"finished":"2026-12-10T03:00:00Z","forget_error":"restic forget: exit code 1","snapshot":"aa11","files_new":1,
		"files_changed":0,"files_unmodified":5,"data_added":10,"size":20}`,
		`{"op":"backup","outcome":"failed","source":"restic","started":"2026-12-11T02:00:01Z",
		"finished":"2026-12-11T02:00:09Z","error":"restic backup: exit code 1: Fatal: unable to open repository",
		"files_new":0,"files_changed":0,"files_unmodified":0,"data_added":0,"size":0}`,
		`{"op":"prune","outcome":"ok","source":"restic","started":"2026-12-11T09:00:00Z",
		"finished":"2026-12-11T09:30:00Z"}`,
		`{"op":"backup","outcome":"ok","source":"restic","started":"2026-12-12T02:00:02.8Z",
		"finished":"2026-12-12T04:12:50.3Z","snapshot":"784e25d9","files_new":128,"files_changed":24,
		"files_unmodified":1036134,"data_added":2138834560,"size":2663616193220}`,
	}
	if len(got) != len(want) {
		t.Fatalf("%d runs, want %d: %s", len(got), len(want), b)
	}
	for i, w := range want {
		var wm map[string]any
		if err := json.Unmarshal([]byte(w), &wm); err != nil {
			t.Fatal(err)
		}
		gb, _ := json.Marshal(got[i])
		wb, _ := json.Marshal(wm)
		if string(gb) != string(wb) {
			t.Errorf("run %d:\n got %s\nwant %s", i, gb, wb)
		}
	}
}

func TestListNoHistory(t *testing.T) {
	list, err := List(t.TempDir(), "nas")
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("%v, %v", list, err)
	}
}

func TestListUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads anything")
	}
	root := t.TempDir()
	write(t, filepath.Join(Dir(root, "nas"), "20261212T020002Z.json"), resticOK)
	if err := os.Chmod(filepath.Join(root, "runs"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(root, "runs"), 0o700) })
	if _, err := List(root, "nas"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("err = %v", err)
	}
}

func TestListBadRecord(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON": "{",
		"no start": `{"op":"backup"}`,
		"too big":  `{"op":"` + strings.Repeat("x", 70<<10) + `"}`,
	} {
		root := t.TempDir()
		write(t, filepath.Join(Dir(root, "nas"), "20261212T020002Z.json"), body)
		if _, err := List(root, "nas"); err == nil || !strings.Contains(err.Error(), "20261212T020002Z.json") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
