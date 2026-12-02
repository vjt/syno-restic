// Package kit writes the recovery kit: everything needed to read a repository back with plain restic and rclone,
// on a computer that has never seen the NAS.
package kit

import (
	"fmt"
	"strings"
	"time"

	"github.com/vjt/syno-restic/internal/config"
)

// Text is the kit for a plan: the repository, its password, the rclone.conf of its destination exactly as the
// engine writes it, and the two commands that list and restore. version and now only head the file. The caller
// has checked that the remote has a conf (Remote.Conf does not fail); a remote that has none leaves the block empty.
func Text(b *config.Bundle, version string, now time.Time) string {
	conf, _ := b.Remote.Conf()
	repo := b.Plan.Repository
	var w strings.Builder
	fmt.Fprintf(&w, "syno-restic recovery kit for %q, version %s, written %s\n", b.Plan.ID, version, now.UTC().Format(time.RFC3339))
	w.WriteString("Keep this file off the NAS: whoever holds it can read every backup in the repository.\n\n")
	fmt.Fprintf(&w, "Repository: %s\n", repo)
	fmt.Fprintf(&w, "Password: %s\n\n", b.Password)
	w.WriteString("----- rclone.conf -----\n")
	w.Write(conf)
	w.WriteString("----- end -----\n\n")
	w.WriteString("Save the block above as rclone.conf next to where you run these (restic and rclone installed), then:\n\n")
	fmt.Fprintf(&w, "RCLONE_CONFIG=rclone.conf restic -r %s snapshots\n", repo)
	fmt.Fprintf(&w, "RCLONE_CONFIG=rclone.conf restic -r %s restore latest --target ./restored\n", repo)
	return w.String()
}
