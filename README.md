![syno-restic](docs/cover.jpg)

# syno-restic

A Synology DSM 7 package that replaces Hyper Backup with [restic]: backup plans, schedule, destinations and
restores set up from its own interface, with DSM's Task Scheduler running the jobs and sending the notifications.
The repository stays a plain restic repository, readable with the restic CLI and no app.

Work in progress, built one milestone at a time: see the [design](docs/superpowers/specs/2026-11-30-syno-restic-design.md)
and the [milestones](https://github.com/vjt/syno-restic/issues). What works today: Google Drive and SFTP
destinations, backup plans made in the package's page and run as root by Task Scheduler on the schedule set there,
and each plan's history, with the runs Hyper Backup made before it imported from Hyper Backup's own log. Not yet:
the repository's size (milestone 3), browsing and restoring snapshots (milestone 4). Until then a restore is done
with restic itself, from the recovery kit.

Developed on DSM 7.2.2 with an Intel NAS (`x86_64`). The ARM package (`armv8`) is built, but has never been
installed on a NAS.

[restic]: https://restic.net

## Install

You need DSM 7.2, a local administrator account, and a Google account or an SFTP server to keep the backups.

1. Download the package for your NAS: `syno-restic-<version>-x86_64.spk` for an Intel or AMD NAS,
   `syno-restic-<version>-armv8.spk` for a 64-bit ARM one (`uname -m` says `x86_64` or `aarch64`). Releases go on
   the [releases page](https://github.com/vjt/syno-restic/releases); none is published yet. Until then the
   packages are the `spk-amd64` and `spk-arm64` artifacts of a CI run of `main` (event «push» in the repository's
   Actions; a GitHub login downloads them), which expire after 7 days. Never install the artifacts of a pull
   request's run: anyone can open one, and the digests its package shows vouch only for its own code.
2. In DSM: **Package Center → Manual Install**, pick the file. The package is not signed by Synology, so DSM may
   warn about a third-party package: confirm to go on.
3. Open **syno-restic** from DSM's main menu, logged in as a local administrator. Nobody else gets in: users of a
   domain or LDAP directory, administrators included, get the message «Local administrators only» (see «Trust»).

### Installing needs internet

The `.spk` carries the engine (`syno-restic`) and the interface, not restic and rclone. When DSM installs or upgrades
the package, the package's scripts download restic 0.20.0-syno.3 and rclone 1.76.0 for the NAS's architecture from
their GitHub releases and check each against two SHA-256 digests the package carries: the release archive's (the
one the release publishes, committed in `tools/bins.sha256`), then the program's (the one `ui/engine.json` names).
That restic is [restic-synology]'s build, restic 0.20.0 with one patch that restores DSM's ACLs (see «DSM's ACLs»);
rclone is upstream's. The NAS must therefore reach github.com to install or upgrade the package; it needs internet
anyway to back up to Google Drive. An upgrade that keeps the same restic and rclone reuses the installed ones and
downloads nothing.

[restic-synology]: https://github.com/vjt/restic-synology

When a download fails or does not match, the script that ran it fails and DSM shows its message: an upgrade stops
before the installed version is touched, and an install never leaves an unchecked program in place. Install again
once the NAS is online. The scripts use DSM's own `curl`, `sha256sum`, `bzip2` and `unzip` (or `7z` for either).

## Approve the engine

The backups run as root, and root never runs anything from the package's own directories: DSM lets the package's
user rewrite them (see «Trust»). So after an install, or an upgrade that brings a new engine, the page shows a
banner: «The engine is not installed», or that the package carries a new engine. **Review and install** opens a
dialog with:

- the package version and the three programs the backups run, `syno-restic`, `restic` and `rclone`, each with its
  SHA-256 digest as the package was built;
- a link to the project's releases;
- under «The script that runs as root», the whole script.

**Install** asks your DSM password: a task that runs as root changes only with it, as in DSM's own Task Scheduler.
The page then creates a one-off root task with the script, runs it, and deletes it when it is done. The script
copies the three programs from the package into `/volumeN/@syno-restic/bin` (`/volumeN`: the volume the package is
installed on), makes them root's, checks each copy against the digest shown (`sha256sum -c`), and only then swaps it
in. If the script fails, the page says so with its exit code as soon as Task Scheduler records the end of the run;
if the engine is still not installed after two minutes, it says that. Either way it keeps the script on screen: run
it as root over SSH to see why. A script still running after two minutes keeps its task in Task Scheduler, since
deleting the task would stop the script: delete it there once it has ended. While that task is there, the page
refuses to install or remove the engine again.

Until the engine is current, no plan can be created, saved or approved. After an upgrade the scheduled backups keep
running the previous engine until you approve the new one. The page loads the new version's files on its own:
no hard reload is needed.

### Comparing the digests with a release

The digests in the dialog come from the package: they are as trustworthy as the package you installed. A release
publishes, next to each `.spk`, a `SHA256SUMS-amd64` and a `SHA256SUMS-arm64`. Their first line is the engine
tarball's, then one line per program:

```
<sha256>  syno-restic
<sha256>  restic
<sha256>  rclone
```

Open the file for your NAS's architecture, from the release whose version the dialog shows, and check that each of
the three digests is the same. **No release has been published yet**: until one with `SHA256SUMS-<arch>` exists,
there is nothing published to compare the digests with.

Here and below, `/volumeN` is the volume the package is installed on: `readlink /var/packages/syno-restic/target`
prints `/volumeN/@appstore/syno-restic`. Replace N in any command you copy. Once installed, root can check the
copies at any time: `cd /volumeN/@syno-restic/bin && sha256sum -c SHA256SUMS`.

## Add a destination

A destination is where the repositories live: a Google Drive or an SFTP account. Under **Destinations**:

- **Add Google Drive.** It needs a Google OAuth client of your own: [docs/google-drive.md](docs/google-drive.md)
  says how to make one, which access to choose (`drive.file` or `drive`) and how to authorize. In the form: a name,
  the client ID and secret, the access, and the shared drive's ID if the backups go to one. **Show the
  authorization command**, run it on any computer with a web browser and rclone, paste everything it prints into
  «What rclone printed», **Save**. Without a refresh token from Google the backups would stop within the hour, so
  the page refuses such a token.
- **Add SFTP.** A name, the host, the port, the user, and a password or «A key made here». With a key, after **Save**
  the page shows its public line: add it to `~/.ssh/authorized_keys` of that user on the server. The server's host
  key is not checked (see «Trust»).

**Test** lists the destination's top folders with rclone. Each plan carries its own copy of its destination: saving
a destination again with a change (a new token, a new password) makes the plans whose copy changes wait for
approval, and the page names them. A destination cannot be deleted while plans use it; deleting one removes the
connection, never the backups.

## Create a plan

Under **Plans**, **New plan** opens a wizard of five steps:

1. **Name and destination.** The plan's name; its ID, made from the name, which you can change until the plan is
   saved (every snapshot is tagged `plan:<id>`); the destination; the folder in it that holds the repository.
2. **Repository.** **Check** looks in that folder. With no repository there, the page proposes a random password
   (you can type your own) and **Create the repository** makes it. With one there, type its password. Then
   **Download the recovery kit**: Next stays disabled until you have it.
3. **What to back up.** Shared folders, a folder inside one, or a path typed in; DSM's configuration; the system
   database (PostgreSQL); the data of every installed package, or of the ones you choose.
4. **Rules.** Exclude patterns, one a line, as restic reads them; how many daily, weekly, monthly and yearly
   snapshots to keep, or all; an upload limit; under «Advanced», how much data a prune may rewrite.
5. **Schedule.** The days and the time, and whether to email the run details: always, or only when a run fails.
   DSM sends that mail with the email settings of Control Panel → Notification.

**Save** writes the plan and asks your DSM password: with it the page creates the plan's task in Task Scheduler,
`syno-restic <id>` (the ID, not the name: DSM's own task editor refuses a colon and most punctuation), run as root,
whose command is

```
/volumeN/@syno-restic/bin/syno-restic run backup <id> --sha256 <digest>
```

where `<digest>` is the SHA-256 of the plan as saved. From then on Task Scheduler runs the plan: the list shows it
«Approved» with its next run, and **Run now** starts it at once.

### What a run does

A run backs up the sources, then forgets the snapshots beyond the plan's retention and prunes the repository.

- Sources are paths under a shared folder (`/volumeN/<share>/...`) or under `/volumeN/@appconf`, `@appdata` or
  `@apphome`; nothing else is accepted. A run fails without saving a snapshot when a shared folder source is
  missing or empty: a locked encrypted share looks empty. A package's data folder may be empty, not missing.
- Always left out, whatever the plan says: `@eaDir`, `#recycle`, `#snapshot`, `@tmp`, syno-restic's own data, and
  any directory holding a `CACHEDIR.TAG`. Container Manager's data (`@appdata/ContainerManager`) holds image layers
  and is usually better left out.
- Only this NAS's snapshots tagged with this plan are ever forgotten, so several plans, or several NASes, can share
  one repository.
- DSM's configuration, the PostgreSQL dump and the ACL dump (below) are written to
  `/volumeN/@syno-restic/dumps/<id>/` before the backup and backed up with the sources.

### DSM's ACLs

restic keeps each file's data, owner, POSIX mode, times and extended attributes. On DSM the extended attributes
include a path's own ACL entries (`system.syno_acl_self`), but two things DSM's ACLs depend on are not among them:

- **the archive bits**: whether a path inherits its parent's entries, and whether it has entries of its own
  (`synoacltool -get-archive`);
- **which paths are in Linux mode**: no ACL, only the POSIX mode, as a `chmod` over SSH leaves them.

Upstream restic does not keep them. The package's restic, [restic-synology], does: at backup it records the ACL
group of each file's and folder's archive bits (`is_read_only`, `is_inherit`, `is_owner_group`, `has_ACL`,
`is_support_ACL`) in the snapshot, as the generic attribute `synology.archive_bits`. A path in Linux mode has none
of those bits and gets no attribute, so its entry in the snapshot is the same as upstream restic writes. The
repository format does not change: upstream restic reads these snapshots and restores their data (see «Restoring»).
Tested on DSM 7.2 with an Intel NAS; on ARM its DSM system calls are taken from Synology's GPL kernel source and
have never run.

A path with a DSM ACL has no POSIX mode of its own either: the mode `stat` shows is what DSM computes from the ACL,
and it is `000` for a shared folder whose ACL names users and groups other than its owner, and for everything in it
that only inherits. Since syno-restic 0.2.8 the backup reads the ACL DSM applies to each such path, inherited
entries included, and stores a mode that says what the ACL allows: the owner part what at least one of the users
and groups it names gets, the group part what the path's group gets, the other part what everyone gets. That is
`0700` where somebody can read and write, `0500` where they can only read, `000` where the ACL allows nobody
anything; a path in Linux mode keeps its mode. On the NAS this changes nothing, since a restore puts the ACL back
after the mode and the ACL decides; anywhere else, whoever restores the files can open them. (0.2.8, with
restic-synology 0.20.0-syno.2, stored the group and other parts as DSM shows them, which is `777` for a path
whose ACL names only root, and counted for a folder the entries its parent folders have as «this folder only»;
0.2.9, with 0.20.0-syno.3, does neither.)

The engine still writes its own record too, kept for one release: the snapshots syno-restic 0.2.6 and earlier took
with upstream restic have only that one. Before each backup the engine walks the sources, leaving out what restic
leaves out, and writes `dumps/<id>/syno-acl.txt`, which the backup carries. It holds, one line each, with paths in
Go's quoted form:

- `share "<path>" acl|linux`: the shared folder (or `@appconf`, `@appdata`, `@apphome`) of each source, and its mode;
- `linux "<path>"` or `acl "<path>"`: a path whose mode differs from its parent's. The paths under it have its
  mode unless they have a line of their own: a tree copied in over SSH takes one line, not one per file;
- `archive "<path>" <bits>`: the archive bits of a path with ACL entries of its own, or with none at all
  (inheritance turned off);
- `error "<path>" "<message>"`: a path the walk could not read. The run's log names it too; the backup goes on.

The walk reads the metadata of every path once more, as restic does after it: on a two-core NAS with 1.2 million
paths it takes 21 to 23 minutes, mostly waiting on the disk.

Inherited entries need no record: DSM computes them from the parent. `syno-acl.txt` leaves out the archive bits of
any other path, such as `is_read_only` on a file with no entries of its own, since reading them takes a
`synoacltool` per path; restic-synology records them.

**Restoring.** `restic restore` writes the extended attributes, then calls `chmod`, and on DSM a `chmod` puts the
path in Linux mode: it clears the ACL bits and deletes `system.syno_acl_self`. restic-synology then writes
`system.syno_acl_self` back and sets the recorded ACL bits again, keeping the path's other archive bits: each file
and folder comes back with the ACL it had, as `synoacltool`, SMB clients and File Station read it, and a path that
was in Linux mode comes back in Linux mode. That takes restic-synology run as root on a DSM NAS, restoring into a
shared folder, and a snapshot it took (syno-restic 0.2.7 and later). Elsewhere it says so once and restores as
upstream restic does: on a computer that is not a DSM NAS («not a Synology DSM kernel»), and into a folder whose
file system has no DSM ACLs.

Without restic-synology, or from an older snapshot, every restored file and folder comes back without its ACL and
with its recorded POSIX mode. In a snapshot taken by syno-restic 0.2.8 or later that mode lets the owner of the
restored files open them (see above). In an older one it is the mode DSM showed, in a shared folder often `000`:
only root can open such a file, and a restore run by anybody else with `--verify` fails on it. Upstream restic also
prints one warning about the unrecognized generic attribute `synology.archive_bits`, and restores the data all the
same.
Putting the ACLs back from `syno-acl.txt` is not done; such a path needs its permissions set again in File Station.

**Restoring in place.** The package's snapshots hold absolute paths (`/volumeN/<share>/...`), so a restore in place
is `--target /`. A restore also writes back every folder above what it restores, as the snapshot has it: the
shared folder's root and `/volumeN` included, with their owner, mode, times and extended attributes, and with
restic-synology their ACL. With restic-synology, run as root on the NAS, and a snapshot it took, restoring in place
is safe. Tested on DSM 7.2.2 (Intel), on a test shared folder whose every path, root included, a `chmod` had first
put in Linux mode: a restore of the whole snapshot, of one folder with `--include`, and of a snapshot of two
subfolders each brought back every path's ACL entries, archive bits, mode, owner and mtime, the root's included,
and left `/volume1`'s own metadata as it was. Two things to know:

- the folders above the restored paths get the ACL they had in the snapshot, so a permission changed on the share
  since then is undone. To leave `/volumeN` itself alone, restore the snapshot's volume folder onto the volume:
  `restic restore <snapshot>:/volumeN --target /volumeN --include /<share>/<folder>`;
- name what to restore with `--include`: a whole snapshot also holds the packages' folders (`@appconf`,
  `@appdata`, `@apphome`) and syno-restic's dumps, and writes them over the live ones.

With upstream restic, or from a snapshot taken before syno-restic 0.2.7, never restore in place: in the same test
the share's root came back in Linux mode with its recorded mode, `000` as DSM creates a shared folder, and no ACL,
and every path below it without its ACL: nobody but root can open the share. Restore into a separate folder instead.

## The recovery kit

A text file, `syno-restic-recovery-<id>.txt`, with what it takes to read the backups from any computer, without
the NAS: the repository, its password, the destination's rclone configuration with its credentials, and the two
restic commands that list the snapshots and restore the latest one. Without the password nobody can read the
backups and nothing can recover it: keep the kit off the NAS (a password manager, a printed copy). The wizard asks
for it before a new plan is saved, and again whenever the destination, the folder or the password change;
**Recovery kit** in the plan list downloads it again. Until milestone 4 brings restores to the page, the kit's
commands are the way back.

Any restic reads the backups and restores their data, but only restic-synology, run as root on a DSM NAS, puts
DSM's ACLs back (see «Restoring»). On the NAS, run the kit's commands with the package's copy,
`/volumeN/@syno-restic/bin/restic`; on a new NAS, take the `.bz2` for its architecture from the [restic-synology
releases](https://github.com/vjt/restic-synology/releases). restic from restic.net, or a restore on any other
computer, gives the files back without their DSM ACLs. The kit says the same below its commands, and that a restore
in place (`--target /`) takes restic-synology and a snapshot it took (see «Restoring in place»).

## The plan list and «Waiting for approval»

Each plan shows its destination and folder, its state and its next run.

- **Approved**: its task runs the plan as saved. **Run now**, **Edit**, **Recovery kit**, **Delete**.
- **Waiting for approval**: the plan was saved, but its task still carries the digest of an earlier version. That
  happens when you cancel the password at Save, when DSM refuses the password, and when a destination the plan uses
  is saved again. The new version does not run until you press **Approve**, which asks the password, or save the
  plan again. Meanwhile the task runs root's copy of the version approved before; if it never ran that version, it
  has no copy, and the run is refused (exit 2, mailed if the plan emails its failures).
- **Not scheduled**: Task Scheduler has no task for the plan (a new plan whose password was cancelled, or a task
  deleted in Task Scheduler). **Edit** and **Save** create it.

Every Save asks the password, even for one more exclude pattern: the password is the approval. The page finds a
plan's task by its command, so a task renamed in Task Scheduler is still the plan's; two tasks for one plan get a
warning. A schedule set in Task Scheduler that is not days and a time shows as a custom schedule, and saving the
plan keeps it as it is. A task disabled in Task Scheduler says so in the list; enabling it again is done there.

**Delete** deletes the plan's tasks and the plan. The backups stay in the destination, and root's copy of the plan
stays in the state dir until «Prepare for uninstall».

## The history

Below the plans, each plan's history:

- **Now**: the last backup (its outcome, when it ended, how long it took, its error), the last successful one when
  the last failed, a run going now (from Task Scheduler), the next run, and the snapshots: how many the plan has in
  its repository and the latest. The snapshots are read when the page opens, with `restic snapshots` without a lock
  (a backup or a prune going on does not make it wait), counting this NAS's snapshots with the plan's tag: the ones
  its retention applies to.
- **Figures**: the runs and how many did not succeed, since when, the typical backup's length (the median of the
  last 10 that succeeded), the data added in the last 30 days (out of the backups whose record says it), and the
  size of the sources the last backup read.
- **Charts**: backups per month (succeeded, and failed or with no outcome), and the data added per month from the
  first month whose records say it.
- **Runs**: every run, newest first, ten at a time: when, by restic or by Hyper Backup (with its task's name), the
  outcome, how long, the files new and changed, the data added, the size. A value the run's record does not have is
  a dash, never a zero.

The history is root's (`runs/<id>/` in the state dir). Since 0.3.0 the engine lets the package's group read it,
never write it: an upgrade from an earlier release shows «not readable yet» until the plan's next run.

## Importing Hyper Backup's history

Hyper Backup keeps a log of every run of every task, and for each task a database of what its versions stored.
`import-hyperbackup` turns both into runs of a plan, so the history goes back to before syno-restic. It runs as root
over ssh, on the NAS whose log it is (the log's times are the NAS's local time), into a plan this NAS has approved:

```
sudo /volume1/@syno-restic/bin/syno-restic import-hyperbackup <plan id> \
  --log /var/log/synolog/synobackup.log \
  --log /volume1/@appdata/HyperBackup/log/synolog/synobackup.log \
  --stats '/volume1/@img_bkp_cache/<task's cache>/<target>.hbk/storage_statistics.db' \
  --task 'My backup'
```

- `--log`: Hyper Backup's `synobackup.log` (DSM writes it in English). Give every copy you have: on DSM 7 the log
  moved from `/var/log/synolog/` to Hyper Backup's own folder, and a run in two logs counts once. A log line that
  ends a run gives its outcome: finished successfully, partially completed, failed, cancelled or suspended (a run
  resumed later is a run of its own); the line before it says why it failed. A run whose log has no end (the next
  one started first) has no outcome.
- `--stats` and `--task`: the database of one task, and that task's name as Hyper Backup shows it. It holds the
  versions the task still keeps (on the NAS this was developed on, its last year): each one's bytes go to the run
  that made it, the first run that made a version after the version's start (a run suspended and resumed makes its
  version in the run that resumed it). Where the log and the database both count a version's files they must agree,
  or nothing is imported. Optional: without it the runs have their times, outcome and files, and no bytes.
- The records are `runs/<id>/<UTC start>.hyperbackup.json`, `"source": "hyperbackup"`, with restic's names for what
  means the same (`files_new`, `files_changed`, `files_unmodified`, and `data_added`: the version's data before
  compression), and the rest under `hyperbackup` with Hyper Backup's own names and units (the task, its result,
  `files_scanned`, `files_removed`, the version, `data_added_compressed`, `source_size_kb`, `target_size_kb`). A
  value neither source has is absent. They have no exit code: Hyper Backup had none.
- Importing again writes only what changed: the same logs give the same records. The engine's retention (its last
  60 runs) neither counts nor removes them. The engine's own records are never touched.
- It reads the database with DSM's `sqlite3`, read-only, and reads the logs: Hyper Backup, its tasks and its data
  are left alone, so it can run before Hyper Backup is uninstalled, and again after a last Hyper Backup run.

## Uninstall

1. In syno-restic, under «Before you uninstall», press **Prepare for uninstall**. It lists what goes and asks for
   confirmation. Then it deletes every task of syno-restic from Task Scheduler (every root task whose command is
   `/volumeN/@syno-restic/bin/syno-restic run backup <id>`, with or without `--sha256`), asks your DSM password,
   and runs a one-off root task that removes `/volumeN/@syno-restic`: the engine, root's copies of the plans with
   their passwords and credentials, the cache, the run records and the logs. A backup running at that moment
   fails. Tasks made by hand for `run check` or `run prune` are not touched: delete them in Task Scheduler.
2. Uninstall the package in Package Center. The package carries a note for DSM to show first, saying to do step 1.

Skipping step 1 leaves the tasks and the engine behind, and the engine lives outside the package: after the
package is gone, a task left behind keeps running root's copy of its plan, as root, with the plan's password and
credentials. Only a task approved and not run since fails (exit 2): root has no copy of the version it names.

**What stays.** Uninstalling keeps the package's data directories and its user `syno-restic`, from Package Center
(which shows the package's note and asks nothing about the data) as with `synopkg uninstall` from a root shell.
`/volumeN/@appdata/syno-restic` then still holds the destinations, with their tokens, keys and passwords, and the
plans as last saved, with their repository passwords, readable by that user. To remove that data, as root, once the
package is uninstalled (`/var/packages/syno-restic` is gone by then, so the commands look on every volume):

```sh
rm -rf /volume*/@appconf/syno-restic /volume*/@appdata/syno-restic /volume*/@apphome/syno-restic \
  /volume*/@appshare/syno-restic
ls -d /volume*/@app*/syno-restic      # «No such file or directory» once nothing is left
```

The backups stay in their destinations either way.

## Trust

**What root runs.** Task Scheduler runs one command per plan as root:
`/volumeN/@syno-restic/bin/syno-restic run backup <id> --sha256 <digest>`. A local administrator approved both
halves of it by typing the DSM password:

- the engine in `/volumeN/@syno-restic/bin`: root's own copy, installed by the approval script after checking each
  program against the digest the page showed;
- the plan, by its digest in the task's command, which only an administrator with the password can change. Root
  takes the plan the package wrote only when its bytes hash to that digest, keeps its own copy, and runs that
  copy. An edit nobody approved waits; a plan changed behind the administrator's back, with no approved copy left,
  is refused (exit 2) without restic ever starting, and the error shows nothing of its content.

With the package's user compromised and no administrator at the keyboard, root keeps doing what was approved. Root
also checks every plan it takes: sources only in shared folders and package data folders; destinations only Google
Drive and SFTP, with a fixed set of options and nothing that runs a local command or names a local file. Root never
runs or writes anything in a directory the package's user can write.

**What it does not cover.**

- **The page belongs to the package's user.** DSM installs a package's files owned by the package's own user, and
  every upgrade sets them back. A compromised package process could alter the page an administrator opens next,
  and read the DSM password typed into it. That holds for every DSM 7 third-party package with a web page; the
  approvals make sure root does nothing new without an administrator's visit. The digests the page shows are as
  trustworthy as the page: compare them with a release's.
- **The package's user holds the secrets**: the destinations' credentials (Drive tokens and client secrets, SFTP
  keys and passwords) and the repository passwords, to test destinations and check repositories for the page.
  Whoever takes over that user can read the backups already taken and, with the destinations' credentials, delete
  them.
- **SFTP host keys are not verified** (rclone's default): a machine that poses as the server receives the uploads,
  which restic has encrypted, and the password if the destination logs in with one. Prefer «A key made here».
- **Local administrators only.** The page and its API refuse whoever is not in DSM's local `administrators` group,
  domain and LDAP administrators included.
- **DSM's CSRF protection must stay on** (Control Panel → Security). The API refuses forgeable requests on its own,
  but what DSM's session check accepts with that option off has never been measured.
- **«Prepare for uninstall» has never been run on a NAS with live plans.** Its root script is tested as root in CI,
  and the page runs it the way it runs the engine approval.

## Where things live

```
/var/packages/syno-restic/var/      the package's user, 700
  remotes/<name>.conf               one destination, as rclone reads it
  plans/<id>.json                   each plan as last saved: what root takes once approved
  cache/                            restic's cache for the page's own checks

/volumeN/@syno-restic/              root, 711: the state dir, on the package's volume
  bin/                              755   syno-restic, restic, rclone, SHA256SUMS: the approved engine
  etc/<id>/bundle.json              600   root's copy of the plan
  etc/<id>/rclone.conf              600   written from it; rclone refreshes Drive's token here
  etc/<id>/rclone.sha256            600   which copy rclone.conf was written from
  cache/  tmp/                      700   restic's cache, TMPDIR of restic and rclone
  run/                              700   <id>.lock, <id>.progress
  dumps/<id>/                       700   DSM configuration, PostgreSQL and ACL dumps, staged before a backup
  runs/<id>/                        750   group syno-restic: the package's page reads the history
  runs/<id>/<UTC>.json              640   one record per run (the last 60 are kept)
  runs/<id>/<UTC>.hyperbackup.json  640   one record per Hyper Backup run, imported (all are kept)
  logs/<id>/<UTC>.log               600   one log per run (the last 60 are kept)
```

The engine refuses to run (exit 2) when root's copy of the plan or its `rclone.conf` is not owned by root or is
group- or world-writable. The engine, restic and rclone write nowhere outside the state dir.

### Exit codes, records and logs

| Exit | Meaning |
| ---- | ------- |
| 0 | Done: a snapshot was saved (also when some files were unreadable, restic's exit 3, noted in the record), or `prune`/`check` succeeded, or the run was skipped because another run of the plan holds the lock and made progress in the last 24 hours. |
| 1 | Anything else that failed: restic, rclone or a dump failed, or another run holds the lock and has not moved for 24 hours. |
| 2 | Refused before any work: the plan is not the approved one, or is missing, invalid, or written for a newer engine; root's copy is not root's or is writable by others; a source is unacceptable, missing or empty; an encrypted share is locked. |

Every run that gets the plan's lock writes `runs/<id>/<UTC timestamp>.json` (plan, operation, start and finish
times, exit code, error, restic's summary) and `logs/<id>/<UTC timestamp>.log` (restic's and rclone's output), also
when the plan or its sources are refused. A run refused before it takes the lock (a malformed command), or skipped
behind another run of the plan, leaves only its line on stderr, which is what Task Scheduler mails.

## Plans by hand

The engine also runs a plan no page wrote: root's copy written by root itself, in
`/volumeN/@syno-restic/etc/<id>/bundle.json`, and a task without `--sha256`. That is how a milestone 1 plan keeps
running across the upgrade. The engine comes from the page's approval, as above.

### The bundle

`etc/<id>/bundle.json` holds the plan, its repository password and its destination. Write it as root, then
`chown root:root` it and `chmod 600` it, in a directory `etc/<id>/` of mode 700. Unknown keys are refused, so a typo
cannot silently turn a rule off.

```json
{
  "version": 2,
  "plan": {
    "id": "docs",
    "name": "Documents",
    "repository": "rclone:offsite:backups/nas",
    "sources": ["/volume1/docs", "/volume1/@appdata/notes"],
    "excludes": ["*.tmp", "/volume1/docs/scratch"],
    "retention": {"daily": 7, "weekly": 4, "monthly": 12, "yearly": 3, "keep_all": false},
    "upload_limit_kib": 0,
    "prune_max_repack": "50G",
    "dsm_config": true,
    "postgres": false,
    "check_subset": "1/20"
  },
  "password": "correct horse battery staple",
  "remote": {
    "name": "offsite",
    "type": "sftp",
    "options": {
      "host": "backup.example",
      "port": "22",
      "user": "nas",
      "shell_type": "none",
      "key_pem": "-----BEGIN PRIVATE KEY-----\\n...\\n-----END PRIVATE KEY-----\\n"
    }
  }
}
```

- `version`: `2`; an engine refuses any other.
- `plan.id`: `[a-z0-9-]`, 1 to 32 characters; it names `etc/<id>/`, the lock, the records and the logs, and tags
  every snapshot `plan:<id>`. `plan.name`: 1 to 64 characters.
- `plan.repository`: `rclone:<remote name>:<path>`, the only kind accepted.
- `plan.sources`, `plan.excludes`: what to back up and extra restic `--exclude` patterns, as in «What a run does».
- `plan.retention`: how many `daily`, `weekly`, `monthly` and `yearly` snapshots `forget` keeps (0 = none, -1 = no
  limit); `keep_all: true` keeps everything and must then be the only setting; otherwise at least one count is not
  0.
- `plan.upload_limit_kib`: upload cap in KiB/s for backup and prune, 0 for none.
- `plan.prune_max_repack`: restic's `--max-repack-size` for the prune after `forget` and for `run prune` (digits
  with an optional `k`, `M`, `G` or `T`; empty for no cap).
- `plan.dsm_config`: also back up DSM's configuration export and the list of installed packages.
  `plan.postgres`: also back up a dump of the system PostgreSQL (`pg_dumpall`).
- `plan.check_subset`: restic's `--read-data-subset` for `run check` (`"1/20"`, `"5%"`); empty checks the
  repository's structure only.
- `password`: the repository's password.
- `remote`: `name` (1 to 32 of `a-z0-9-`, not starting or ending with `-`; the name in `repository`), `type`, and
  `options`, each on one line:

  | type | required | optional |
  |---|---|---|
  | `drive` | `client_id`, `client_secret`, `scope` (`drive.file` or `drive`), `token` (rclone's JSON, with a `refresh_token`) | `team_drive`, `root_folder_id` |
  | `sftp` | `host`, `user`, `shell_type` = `none`, and `pass` (as `rclone obscure` writes it) or `key_pem` (the PEM key with each line break written as `\n`) | `port` |

  Every option value is a JSON string: a token's quotes go in as `\"`, and `key_pem`'s `\n` as `\\n`.

The engine writes `etc/<id>/rclone.conf` from the bundle by itself, and writes it again only when the bundle
changes. The engine never creates a repository. To make one, put the same remote in a scratch rclone config and
let restic ask the new password:

```sh
ROOT=/volumeN/@syno-restic     # N: the package's volume
umask 077
RCLONE_CONFIG="$ROOT/tmp/setup.conf" "$ROOT/bin/rclone" config      # see rclone.org/docs for your provider
RCLONE_CONFIG="$ROOT/tmp/setup.conf" TMPDIR="$ROOT/tmp" "$ROOT/bin/restic" init \
  -r rclone:offsite:backups/nas --cache-dir "$ROOT/cache" -o rclone.program="$ROOT/bin/rclone"
rm "$ROOT/tmp/setup.conf"     # once its options are in the bundle
```

### The task

In DSM: Control Panel, Task Scheduler, Create, Scheduled Task, User-defined script. General: user **root**.
Task Settings, Run command:

```
/volumeN/@syno-restic/bin/syno-restic run backup docs
```

Without `--sha256` the engine runs root's copy as it is, never reads what the package saved, and refuses (exit 2)
when there is no copy. Tick **Send run details by email** and **Send run details only when the script terminates
abnormally**: a failed run then mails you. `run prune docs` and `run check docs` take the same form; the page
schedules only backups, which already forget and prune. A `check` or `prune` that finds the plan busy is skipped
with exit 0, so schedule them away from the backup.

The page does not list a plan it did not save. A plan made in the page with the same ID adopts the task: Save puts
`--sha256` in its command, and the next run replaces root's copy with the approved one. «Prepare for uninstall»
deletes the task and root's copy like any other.

`run <backup|prune|check> <id> [--root DIR] [--staged DIR] [--sha256 HEX]`: `--root` is the state dir (by default
the parent of the directory holding the engine), `--staged` where the package saves its plans
(`/var/packages/syno-restic/var/plans`). Run it by hand the same way to try a plan; it prints one result line on
stderr.

### From milestone 1

The 0.2 engine reads none of milestone 1's `etc/config.json`, `etc/rclone.conf` and `etc/<id>/password`: a
milestone 1 task is refused (exit 2) until `etc/<id>/bundle.json` exists. Write the bundle from those three files
before approving the new engine, and the task misses no run: the plan's entry in `config.json` plus a `name`, the
password file's content as `password`, and the plan's section of `rclone.conf` as `remote`, with only the options of
the table above. A milestone 1 repository that is a local path or an `sftp:` URL cannot go in a bundle. Once a run
has worked with the bundle, delete the three old files.

Milestone 1 tagged its backups `plan:<id>`: they are already the plan's. Snapshots taken by a restic script of your
own can be adopted, so that the plan's first run reads only what changed. Once, as root, before the plan's first
run and with nothing else using the repository, with the plan's repository, password and rclone config: list them
with `restic snapshots --host <host>`, then tag only the snapshots of the data the plan backs up, by ID: `restic
tag --set plan:<id> <snapshot>…` (for a plan `docs`: `--set plan:docs 1a2b3c4d 5e6f7a8b`). Every snapshot you tag
becomes the plan's: its runs take their parent from the newest one, and its retention thins and prunes them like
its own runs (`--set` replaces the tags they had; a snapshot with another tag as well would be a retention group of
its own). restic takes an exclusive lock and stores each tagged snapshot again under a new ID; `restic snapshots
--json` shows its first ID as `original`.

## Development

The engine is a Go binary (`cmd/syno-restic`), also the package's API (a CGI); the page is plain ES modules in
`ui/`, with no dependencies and no build step. Tests run in GitHub Actions: `tools/ci-test.sh` pushes the current
branch and waits for the run on that commit. `node tools/preview.mjs` serves the page with fixture data on
`http://127.0.0.1:8765/webman/3rdparty/syno-restic/index.html`. CI keeps the packages of a run on `main` (7 days)
or on a tag (1 day) as the artifacts `spk-amd64` and `spk-arm64`; any other branch or pull request builds and
checks them and uploads nothing. `tools/fetch-bins.sh <amd64|arm64> <dir>` downloads the pinned restic and rclone,
checked, for local use.

MIT licensed.
