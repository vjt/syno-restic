package kit

import (
	"strings"
	"testing"
	"time"

	"github.com/vjt/syno-restic/internal/config"
	"github.com/vjt/syno-restic/internal/remote"
)

func bundle() *config.Bundle {
	return &config.Bundle{
		Version:  config.BundleVersion,
		Plan:     config.Plan{ID: "docs", Name: "Documents", Repository: "rclone:offsite:backups/nas"},
		Password: "correct horse",
		Remote: remote.Remote{Name: "offsite", Type: "sftp", Options: map[string]string{
			"host": "backup.example", "user": "nas", "shell_type": "none", "key_pem": "KEY"}},
	}
}

func TestText(t *testing.T) {
	now := time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	text := Text(bundle(), "1.2.3", now)
	conf, err := bundle().Remote.Conf()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"1.2.3", "2026-12-02T09:30:00Z",
		"Repository: rclone:offsite:backups/nas\n",
		"Password: correct horse\n",
		"----- rclone.conf -----\n" + string(conf) + "----- end -----\n",
		"RCLONE_CONFIG=rclone.conf restic -r rclone:offsite:backups/nas snapshots\n",
		"RCLONE_CONFIG=rclone.conf restic -r rclone:offsite:backups/nas restore latest --target ./restored\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

// The kit says which restic brings DSM's ACLs back and which one leaves them out, and where to get the first.
func TestTextACLs(t *testing.T) {
	text := Text(bundle(), "v", time.Unix(0, 0))
	for _, want := range []string{
		"Only restic-synology, run as root on a Synology NAS, also restores DSM's ACLs",
		"syno-restic 0.2.7 or later",
		"/volumeN/@syno-restic/bin/restic",
		"https://github.com/vjt/restic-synology/releases",
		"Upstream restic (restic.net), or a restore on another computer,\ngives the files back without their ACLs",
		"Restore in place (--target /) only with restic-synology and a snapshot it took",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestTextOrder(t *testing.T) {
	text := Text(bundle(), "v", time.Unix(0, 0))
	at := func(s string) int {
		i := strings.Index(text, s)
		if i < 0 {
			t.Fatalf("text lacks %q", s)
		}
		return i
	}
	order := []string{"off the NAS", "Repository: ", "Password: ", "----- rclone.conf -----", "[offsite]", "----- end -----",
		" snapshots", " restore latest", "Only restic-synology", "Restore in place"}
	for i := 1; i < len(order); i++ {
		if at(order[i-1]) >= at(order[i]) {
			t.Errorf("%q must come before %q:\n%s", order[i-1], order[i], text)
		}
	}
	if !strings.HasPrefix(strings.ToLower(strings.SplitN(text, "\n", 3)[1]), "keep") {
		t.Errorf("the second line, after the header, must say to keep the file off the NAS:\n%s", text)
	}
}
