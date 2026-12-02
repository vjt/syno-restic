package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func repoParams(password string) map[string]any {
	return map[string]any{"destination": "offsite", "path": "backups/nas", "password": password}
}

func TestProbe(t *testing.T) {
	for exit, want := range map[string]string{"0": "ok", "10": "absent", "12": "locked"} {
		t.Run(want, func(t *testing.T) {
			s := newServer(t)
			mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
			args := filepath.Join(t.TempDir(), "args")
			setenv(t, "FAKE_RESTIC_ARGS", args, "FAKE_RESTIC_EXIT", exit)
			out := mustOK(t, s, "repo.probe", repoParams("s3cret"))
			if out["state"] != want {
				t.Fatalf("exit %s: %v", exit, out)
			}
			a, _ := os.ReadFile(args)
			env, _ := os.ReadFile(args + ".env")
			conf := filepath.Join(s.Var, "remotes", "offsite.conf")
			for _, line := range []string{"rclone:offsite:backups/nas", "rclone.program=" + filepath.Join(s.Bin, "rclone"),
				filepath.Join(s.Var, "cache"), "cat", "config"} {
				if !strings.Contains(string(a), line+"\n") && !strings.Contains(string(a), "="+line) {
					t.Errorf("argv lacks %q: %s", line, a)
				}
			}
			if strings.Contains(string(a), "s3cret") {
				t.Fatal("the password is in the arguments")
			}
			if !strings.Contains(string(env), "RESTIC_PASSWORD=s3cret\n") || !strings.Contains(string(env), "RCLONE_CONFIG="+conf+"\n") {
				t.Fatalf("environment: %s", env)
			}
		})
	}
}

func TestProbeWithoutPassword(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	args := filepath.Join(t.TempDir(), "args")
	setenv(t, "FAKE_RESTIC_ARGS", args, "FAKE_RESTIC_EXIT", "12")
	mustOK(t, s, "repo.probe", repoParams(""))
	env, _ := os.ReadFile(args + ".env")
	if !strings.Contains(string(env), "RESTIC_PASSWORD=-\n") {
		t.Fatalf("environment: %s", env)
	}
}

func TestProbeFailures(t *testing.T) {
	s := newServer(t)
	p := repoParams("pw")
	p["destination"] = "nope"
	mustFail(t, s, "repo.probe", p, 404, "")
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	p = repoParams("pw")
	p["path"] = ""
	mustFail(t, s, "repo.probe", p, 400, "path")
	setenv(t, "FAKE_RESTIC_ARGS", filepath.Join(t.TempDir(), "args"), "FAKE_RESTIC_EXIT", "1", "FAKE_RESTIC_STDERR", "no route to host")
	e := mustFail(t, s, "repo.probe", repoParams("pw"), 502, "restic_failed")
	if !strings.Contains(e.Detail, "no route to host") || strings.Contains(e.Detail, "pw\n") {
		t.Fatalf("detail %q", e.Detail)
	}
}

func TestInit(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	mustFail(t, s, "repo.init", repoParams(""), 400, "password")
	p := repoParams("pw")
	p["destination"] = "nope"
	mustFail(t, s, "repo.init", p, 404, "")
	args := filepath.Join(t.TempDir(), "args")
	setenv(t, "FAKE_RESTIC_ARGS", args)
	mustOK(t, s, "repo.init", repoParams("pw"))
	a, _ := os.ReadFile(args)
	if !strings.Contains(string(a), "\ninit\n") {
		t.Fatalf("argv %s", a)
	}
	env, _ := os.ReadFile(args + ".env")
	if !strings.Contains(string(env), "RESTIC_PASSWORD=pw\n") {
		t.Fatalf("environment: %s", env)
	}
}

func TestResticHelper(t *testing.T) {
	s := newServer(t)
	r := s.restic("offsite", "backups/nas", "pw")
	if r.Repo != "rclone:offsite:backups/nas" || r.Password != "pw" || r.Bin != filepath.Join(s.Bin, "restic") ||
		r.Rclone != filepath.Join(s.Bin, "rclone") || r.CacheDir != filepath.Join(s.Var, "cache") ||
		r.RcloneConfig != filepath.Join(s.Var, "remotes", "offsite.conf") {
		t.Fatalf("%+v", r)
	}
}

func TestProbeTimeoutIsPromptWhenResticIgnoresSIGINT(t *testing.T) {
	s := newServer(t)
	mustOK(t, s, "destinations.save", sftpParams("offsite", "password", "hunter2"))
	s.Timeout = 50 * time.Millisecond
	setenv(t, "FAKE_RESTIC_ARGS", filepath.Join(t.TempDir(), "args"), "FAKE_RESTIC_IGNORE_INT", "30")
	start := time.Now()
	mustFail(t, s, "repo.probe", repoParams("pw"), 504, "timeout")
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("answered after %v", d)
	}
}
