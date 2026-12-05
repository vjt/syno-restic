# syno-restic

A Synology DSM 7 package that replaces Hyper Backup with [restic]: backup plans, schedule, destinations and
restores set up from its own interface, with DSM's Task Scheduler running the jobs and sending the notifications.
The repository stays a plain restic repository, readable with the restic CLI and no app.

Work in progress, built one milestone at a time: see the [design](docs/superpowers/specs/2026-11-30-syno-restic-design.md)
and the [milestones](https://github.com/vjt/syno-restic/issues). Milestone 0 is a spike on a real NAS.

[restic]: https://restic.net

## Installing needs internet

The `.spk` carries the engine (`syno-restic`) and the interface, not restic and rclone. When DSM installs or upgrades
the package, the package's scripts download restic 0.20.0 and rclone 1.76.0 for the NAS's architecture from their
GitHub releases and check each against two SHA-256 digests the package carries: the release archive's (the one
upstream publishes, committed in `tools/bins.sha256`), then the program's (the one `ui/engine.json` names). The NAS
must therefore reach github.com to install or upgrade the package; it needs internet anyway to back up to Google
Drive. An upgrade that keeps the same restic and rclone reuses the installed ones and downloads nothing.

When a download fails or does not match, the script that ran it fails and DSM shows its message: an upgrade stops
before the installed version is touched, and an install never leaves an unchecked program in place. Install again
once the NAS is online. The scripts use DSM's own `curl`, `sha256sum`, `bzip2` and `unzip` (or `7z` for either).

## Milestone 1: running the engine by hand

Milestone 1 ships the engine only: `syno-restic run backup|prune|check <plan>`, run as root by DSM's Task
Scheduler, driven by a `config.json` you write. There is no interface yet (milestone 2 adds it and automates the
install below). Everything is done as root over SSH; every block starts from the state directory, so you can point
it elsewhere (a scratch directory to try things) and change nothing else.

### Layout

```sh
ROOT=/volume1/@syno-restic
```

```
$ROOT/                       root:root  700
  bin/                       root:root  755   syno-restic, restic, rclone (the engine)
  etc/config.json            root:root  600   the plans
  etc/rclone.conf            root:root  600   the rclone remotes (cloud credentials)
  etc/<plan>/password        root:root  600   the repository password of plan <plan>
  cache/  tmp/               root:root  700   restic's cache, TMPDIR of restic and rclone
  run/                       root:root  700   <plan>.lock, <plan>.progress
  dumps/<plan>/              root:root  700   DSM config and PostgreSQL dumps, staged before a backup
  runs/<plan>/<UTC>.json     root:root  600   run record, one per run (the last 60 are kept)
  logs/<plan>/<UTC>.log      root:root  600   run log, one per run (the last 60 are kept)
```

The engine refuses to run (exit 2) when `config.json`, `rclone.conf` or a password file is not owned by root or is
group- or world-writable. The engine, restic and rclone write nowhere outside `$ROOT`.

### Install or upgrade the engine

CI publishes, for each release, `syno-restic-engine_<version>_<arch>.tar.gz` (`arch` is `amd64` for an Intel NAS,
`arm64` for an ARM one: `uname -m` says `x86_64` or `aarch64`) and `SHA256SUMS-<arch>`, which holds the tarball's
checksum and one line per extracted file. Download both from the release page into a directory of your own, then:

```sh
ROOT=/volume1/@syno-restic
ARCH=amd64        # or arm64
VERSION=0.0.5     # the release you downloaded
DL=/volume1/@syno-restic-download   # where the two files are
umask 077
mkdir -p "$ROOT"/etc "$ROOT"/cache "$ROOT"/tmp && chown root:root "$ROOT" && chmod 700 "$ROOT"

# 1. the download matches the published checksum
cd "$DL" && sha256sum -c --ignore-missing SHA256SUMS-$ARCH

# 2. extract next to bin/, and check each extracted file against the same sums
rm -rf "$ROOT/bin.new" && mkdir "$ROOT/bin.new"
tar -C "$ROOT/bin.new" -xzf "$DL/syno-restic-engine_${VERSION}_$ARCH.tar.gz"
(cd "$ROOT/bin.new" && sha256sum -c --ignore-missing "$DL/SHA256SUMS-$ARCH")

# 3. root-owned, then swapped in
chown -R root:root "$ROOT/bin.new" && chmod 755 "$ROOT/bin.new" "$ROOT"/bin.new/*
rm -rf "$ROOT/bin.old"; [ -d "$ROOT/bin" ] && mv "$ROOT/bin" "$ROOT/bin.old"
mv "$ROOT/bin.new" "$ROOT/bin"
"$ROOT/bin/syno-restic" version
```

The checksums come from the same place as the tarball, so they catch a damaged download, not a compromised
release: take the release from the project's GitHub page. CI builds the tarball for release tags only: no CI
artifact carries it. An upgrade is the same commands with the new `VERSION`; delete `bin.old` once the next
scheduled run has worked.

### Rclone remotes

`etc/rclone.conf` is rclone's own config file. Make it with the rclone you just installed, then lock it down:

```sh
ROOT=/volume1/@syno-restic
RCLONE_CONFIG="$ROOT/etc/rclone.conf" "$ROOT/bin/rclone" config   # see rclone.org/docs for your provider
chown root:root "$ROOT/etc/rclone.conf" && chmod 600 "$ROOT/etc/rclone.conf"
```

A plan whose repository is a local path or an SFTP/REST URL needs no remote, but the file must exist (it can be
empty: `: > "$ROOT/etc/rclone.conf"` before the chown/chmod above).

### Repository password and `restic init`

One password per plan. Generate it, and keep a copy off the NAS (a password manager, a printed sheet):
**without the password the backup is unreadable**, and nothing can recover it.

```sh
ROOT=/volume1/@syno-restic
PLAN=documents
umask 077
mkdir -p "$ROOT/etc/$PLAN"
head -c 32 /dev/urandom | base64 > "$ROOT/etc/$PLAN/password"
chown -R root:root "$ROOT/etc/$PLAN" && chmod 600 "$ROOT/etc/$PLAN/password"
cat "$ROOT/etc/$PLAN/password"        # copy it somewhere safe now
```

The engine never creates a repository: `run backup` fails on one that does not exist. Create it once, with the
same environment and options the engine uses (`REPO` is the plan's `repository`, for example `rclone:gdrive:backup`
or a local path):

```sh
ROOT=/volume1/@syno-restic
PLAN=documents
REPO=rclone:gdrive:backup
RCLONE_CONFIG="$ROOT/etc/rclone.conf" RCLONE_DRIVE_STOP_ON_UPLOAD_LIMIT=true TMPDIR="$ROOT/tmp" \
  "$ROOT/bin/restic" init -r "$REPO" --password-file "$ROOT/etc/$PLAN/password" \
  --cache-dir "$ROOT/cache" -o rclone.program="$ROOT/bin/rclone"
```

### `config.json`

`etc/config.json`, root:root 600 (`chown root:root "$ROOT/etc/config.json" && chmod 600 "$ROOT/etc/config.json"`
after writing it). Unknown keys are refused, so a typo cannot silently turn a rule off.

```json
{
  "version": 1,
  "plans": [
    {
      "id": "documents",
      "repository": "rclone:gdrive:backup",
      "sources": ["/volume1/documents", "/volume1/@appdata/notes"],
      "excludes": ["*.tmp", "/volume1/documents/scratch"],
      "retention": {"daily": 7, "weekly": 4, "monthly": 12, "yearly": 3, "keep_all": false},
      "upload_limit_kib": 0,
      "prune_max_repack": "5G",
      "dsm_config": true,
      "postgres": false,
      "check_subset": "1/20"
    }
  ]
}
```

- `version`: must be `1`; anything else is refused.
- `id`: the plan's name, `[a-z0-9-]`, 1 to 32 characters, unique; it names `etc/<id>/`, the lock, runs and logs, and
  tags every snapshot `plan:<id>`.
- `repository`: the restic repository (`-r`): a local path, `rclone:<remote>:<path>`, `sftp:...`.
- `sources`: what to back up. Each is a path under a shared folder (`/volumeN/<share>/...`) or under
  `/volumeN/@appconf`, `@appdata` or `@apphome`. Anything else is refused, and so is a package's `syno-restic` dir.
  The run fails, creating no snapshot, if a source is missing or empty (a locked encrypted share looks empty).
  Container Manager's data dir (`@appdata/ContainerManager`) holds image layers and is usually better left out.
- `excludes`: extra restic `--exclude` patterns. Always excluded, whatever you write: `@eaDir`, `#recycle`,
  `#snapshot`, `@tmp`, the package's own data dirs, and any directory holding a `CACHEDIR.TAG`
  (`--exclude-caches`).
- `retention`: how many `daily`, `weekly`, `monthly`, `yearly` snapshots `forget` keeps (0 = not kept, -1 =
  unlimited); `keep_all: true` keeps everything and must then be the only setting. Without `keep_all`, at least one
  count must be non-zero, or the config is refused. Only snapshots of this host
  tagged with this plan are ever forgotten.
- `upload_limit_kib`: upload cap in KiB/s for backup and prune, 0 for none.
- `prune_max_repack`: restic's `--max-repack-size` for the prune that follows `forget` and for `run prune` (empty
  for no cap; digits with an optional `k`, `M`, `G` or `T`, otherwise refused).
- `dsm_config`: also back up DSM's configuration export and the list of installed packages (staged in
  `dumps/<id>/`).
- `postgres`: also back up a dump of the system PostgreSQL (`pg_dumpall`).
- `check_subset`: restic's `--read-data-subset` for `run check` (`"1/20"`, `"5%"`); empty checks the repository
  structure only.

### Task Scheduler

In DSM: Control Panel, Task Scheduler, Create, Scheduled Task, User-defined script.

- General: user **root**.
- Schedule: as you like. Use another task for `prune` (for example weekly) and one for `check` (monthly).
- Task Settings, Run command (the literal path, the task does not see your shell's variables):

  ```
  /volume1/@syno-restic/bin/syno-restic run backup documents
  ```

- A `check` or `prune` that finds the plan busy (a backup is running) is skipped with exit 0 and no mail, so
  schedule them well away from the backup.
- Task Settings: tick **Send run details by email** and **Send run details only when the script terminates
  abnormally**. A non-zero exit then mails you; a quiet run costs nothing.

`run <op> <plan> --root DIR` takes a state directory other than `/volume1/@syno-restic`. Run it by hand the same
way to try a plan; it prints one result line on stderr.

### Exit codes, records and logs

| Exit | Meaning |
| ---- | ------- |
| 0 | Done: a snapshot was saved (also when some files were unreadable, restic's exit 3, noted in the record), or `prune`/`check` succeeded, or the run was skipped because another run of the plan holds the lock and made progress in the last 24 hours. |
| 1 | Anything else that failed: restic, rclone or a dump failed, or another run holds the lock and has not moved for 24 hours. |
| 2 | Refused before any work: bad config, unknown plan, a secret file not owned by root or group/world-writable, an unacceptable or empty source, a locked encrypted share. |

Every run that gets the lock writes `$ROOT/runs/<plan>/<UTC timestamp>.json` (plan, op, start and finish times,
exit code, error, restic's summary) and `$ROOT/logs/<plan>/<UTC timestamp>.log` (restic and rclone output). A run
refused before the lock, or skipped behind another run, leaves only its line on stderr, which Task Scheduler mails.

### Residual risk

DSM gives the package user ownership of the package's files, and an upgrade undoes any `chown` of them. Root
therefore never runs anything from the package: the engine above is a root-owned copy outside it, and the tasks
call that copy. What stays package-writable is the interface's files under the package directory: a compromised package process
could tamper with the page an admin opens next. That is true of every DSM 7 third-party package with a web
interface. Nothing root runs depends on those files; milestone 2 adds an engine install the admin approves and
that is checked against a digest.

## Development

The engine is a Go binary (`cmd/syno-restic`). Tests run in GitHub Actions: `tools/ci-test.sh` pushes the current
branch and waits for the run on that commit. CI keeps the packages of a run on `main` (7 days) or on a tag (1 day)
as the artifacts `spk-amd64` and `spk-arm64`; any other branch or pull request builds and checks them and uploads
nothing. `tools/fetch-bins.sh <amd64|arm64> <dir>` downloads the pinned restic and rclone, checked, for local use.

MIT licensed.
