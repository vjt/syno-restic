# syno-restic

restic backup of nas (Synology DS216+II, DSM 7.2) to Google Drive, in place of Hyper Backup.

Why: Hyper Backup reaches Drive through Synology's own OAuth app, whose API quota is shared by every Synology
customer (29/11/2026: 403 «Queries per minute», task suspended after 15 h). Here rclone uses vjt's own OAuth client,
the same one another machine's backup uses, and the repository is plain restic: readable from any machine.

Nothing ready-made covers the Synology part: restic and rclone do the backup, [resticprofile] or [Backrest] would only
replace the twenty lines of `bin/backup`. What is specific to DSM is here: the eCryptfs shares, `synoconfbkp`, the
system Postgres, the package dirs.

[resticprofile]: https://github.com/creativeprojects/resticprofile
[Backrest]: https://github.com/garethgeorge/backrest

## Layout on nas: `/volume1/@syno-restic` (root, 700)

| path | what | in git |
|---|---|---|
| `bin/restic`, `bin/rclone` | static binaries (restic 0.20.0, rclone 1.76.0, sha256 checked against the release) | no |
| `bin/syno-restic` | restic with the repository filled in | yes |
| `bin/backup` | one run: checks, dumps, backup, retention | yes |
| `etc/paths`, `etc/exclude` | what to back up | yes |
| `etc/env` | `LIMIT_UPLOAD` (KiB/s), from `etc/env.example` | no |
| `etc/rclone.conf` | remote `drive` (drive, scope `drive.file`, shared drive), copied from another machine | no, 600 |
| `etc/password` | restic repository password. **Keep a copy off the NAS**: without it the backup is noise | no, 600 |
| `dumps/` | `dsm-config.dss`, `postgres.sql`, `packages.txt`, rewritten each run | no |
| `cache/`, `log/`, `run/` | restic cache, logs, lock | no |

Repository: `rclone:drive:/nas`. Install or update the scripts with `./deploy.sh` from a machine with
`ssh root@nas.example`.

## What is backed up

a Hyper Backup task's folders (code, docs, homes, music, photo, video), plus `@appconf`,
`@appdata` (without Container Manager) and `@apphome`, plus the dumps. Not: `@docker` and the `docker` share
(reproducible), Synology thumbnails (`@eaDir`), recycle bins.

Retention: 28 daily, 52 weekly, every monthly.

## Schedule

DSM Control Panel → Task Scheduler → Create → Scheduled Task → User-defined script, user root, daily 03:00, «send
run details by email only when the script terminates abnormally», command:

    /volume1/@syno-restic/bin/backup >> /volume1/@syno-restic/log/backup.log 2>&1

A run still going (the first upload takes days) holds the lock and the next day's run skips.

## First upload

About 2.8 TB. Drive accepts 750 GB of uploads a day per user, and another machine uses the same user: `LIMIT_UPLOAD=8000`
(about 650 GB/day) leaves another machine room. Start after Hyper Backup's own run has finished. Until the first snapshot is
saved an interrupted run re-reads every file, but the packs already uploaded are not sent again.

## Restore (draft, not drilled yet)

1. Install DSM, create the volume and the shares (the encrypted ones with their keys), `restic`/`rclone` as above,
   `etc/rclone.conf` and `etc/password` from their off-NAS copies.
2. `syno-restic restore latest --target /volume1/restore --include /volume1/@syno-restic/dumps` and
   `synoconfbkp import` the `.dss` (users, groups, shares, network, services).
3. Reinstall the packages in `packages.txt`; stop each one, restore its `@appconf`/`@appdata`/`@apphome` dirs, load
   `postgres.sql` (`psql -U postgres -f`) for Photos and NoteStation, start it.
4. `syno-restic restore latest --target / --include /volume1/<share>` per share.

Hyper Backup and its data on Drive stay until a restore drill (one package plus a sample of a share) has worked.
