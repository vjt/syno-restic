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
	fmt.Fprintf(&w, "RCLONE_CONFIG=rclone.conf restic -r %s restore latest --target ./restored\n\n", repo)
	w.WriteString(aclNote)
	return w.String()
}

// aclNote says which restic brings DSM's ACLs back (README, «DSM's ACLs»). Upstream restic restores the data and
// then the recorded POSIX mode, which on DSM drops the path's ACL; the package's restic writes the ACL back.
const aclNote = `Any restic restores the files. Only restic-synology, run as root on a Synology NAS, also restores DSM's ACLs
(who may open what), from snapshots taken by syno-restic 0.2.7 or later. On the NAS it is the package's
/volumeN/@syno-restic/bin/restic; on a new NAS take the .bz2 for its architecture from
https://github.com/vjt/restic-synology/releases. Upstream restic (restic.net), or a restore on another computer,
gives the files back without their ACLs and with the POSIX mode recorded in the snapshot: in a shared folder
usually 000, which only root can open.

Restore in place (--target /) only with restic-synology and a snapshot it took: a restore also writes back the
folders above what it restores, each shared folder's root included, and any other restic leaves them without
their ACL, usually with mode 000: then no user can open the share.
`
