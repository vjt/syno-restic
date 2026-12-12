# syno-restic — design

Date: 2026-11-30. Status: approved by vjt, 2026-11-30.

## Intent

A DSM 7 package that replaces Hyper Backup with restic. It is a complete app, like Hyper Backup: the backup
plans, their schedule, the storage destinations and the restores are all set up from its own interface. Behind
the scenes the schedule, the run history and the notifications are DSM's Task Scheduler, so the app does not
reimplement them.

Why: Hyper Backup's repository format can only be read by Hyper Backup, and it reaches Google Drive through
Synology's own OAuth app, whose API quota every Synology customer shares (2026-11-29: «403 Queries per minute»,
the task was suspended after 15 h and the last good backup was two weeks old). restic is an open format, readable
from any machine, and rclone reaches the cloud with the user's own credentials.

Open source (MIT, like dsmagnet), aimed at SynoCommunity. It starts small, with rclone towards Google Drive and
SFTP, and lets the community add the rest.

## Goals

- Back up shared folders (and sub-folders) to a restic repository, on a schedule, with a retention policy.
- Destinations through rclone: Google Drive and SFTP first. Connecting an account happens in the interface.
- Schedule and notifications are Task Scheduler tasks, created and kept in sync by the app.
- Overview: per plan, last run (result, duration, data added), next run, repository size, snapshot count.
- Snapshot browser: pick a snapshot, walk its tree, restore files or folders to their original place or to
  another folder, or download a single file.
- Back up what Hyper Backup's «application» backup covers: DSM configuration and package data.
- Package without privileges (`run-as: package`).

## Non-goals (for now)

- Destinations other than Drive and SFTP (S3, B2, Storage Box, ... come later through rclone or restic's own
  backends, from the community).
- Bare-metal restore of a whole NAS from the interface. A written runbook is enough at first.
- Running on DSM 6.
- Backing up other machines to the NAS (that is Active Backup's job).
- Our own scheduler, our own mail or notification system.

## Anti-goals

- A package that needs root, or asks the user to edit privilege files. DSM blocks third-party packages that
  run as root, and the workarounds break DSM's security model.
- A backup that silently records an empty folder because an encrypted share was not mounted.
- Secrets (repository password, cloud tokens) readable by anyone but the package and root, or sent back to the
  browser after they are saved (the one exception: the recovery kit, on an explicit request).
- Root doing anything an admin did not ask for (see «Trust»).
- Lock-in of our own: the repository must stay a plain restic repository, usable with the restic CLI and no app.

## Constraints

- DSM 7 refuses third-party packages with `run-as: system`: the package runs as its own user. Reading every
  shared folder needs root.
- DSM's Task Scheduler API is admin-only: `SYNO.Core.TaskScheduler` (list, get, set, delete, run,
  set_enable, get_history_status_list, get_history_log) and `SYNO.Core.TaskScheduler.Root` (create and set
  tasks that run as root). Seen on DSM 7.2.2-72806.
- restic and rclone are native binaries: one package per architecture (x86_64 and aarch64 first).
- Encrypted shared folders are eCryptfs mounts: when locked, the folder exists and is empty.
- Google Drive accepts 750 GB of uploads a day per user, and rclone's default OAuth client is shared by every
  rclone user (the same trap as Hyper Backup's). The user needs their own Google OAuth client.
- A first upload can take days: runs must survive a missed day, never overlap, and resume from the packs already
  uploaded.
- Tests run in CI (as in dsmagnet), not on the NAS. DSM-specific behaviour is verified by hand on a real NAS.

## Approaches

1. **Go binary + an API registered with DSM (picked by vjt).** One Go binary is both the package's web API
   (authenticated by DSM: admin users only) and the command that Task Scheduler's root tasks run (backup,
   restore, prune). The interface is a page in DSM's main menu, like dsmagnet; it creates and updates the root
   tasks through DSM's own Task Scheduler API, inside the admin's session. Cost: a build per architecture and a
   Go toolchain; SynoCommunity's build system already works that way, and Go is what restic and rclone are
   written in. Risk: whether DSM 7 lets a third-party package register its own API. Fallback: the same binary
   as a CGI under `/webman/3rdparty/syno-restic/` that checks the DSM session itself.
2. **CGI scripts in shell or Python.** Faster to start, but it depends on DSM's system Python, the session check
   is ours to write, and JSON in shell is miserable. Rejected for an open-source project.
3. **Backrest in Container Manager, with Synology glue around it.** Rejected: Container Manager is missing on
   many ARM models, reading the shares means mounting `/volume1` into the container (root in all but name), and
   Backrest knows nothing of Task Scheduler.

## Design

### Pieces

- `syno-restic` — the Go binary, in the package's `bin/`, next to `restic` and `rclone` (pinned versions). Since
  2026-12-05 the package does not carry those two: its install and upgrade scripts download them from their
  releases and check them against the digests the package carries (the archive's and the program's), so
  installing needs internet; an upgrade reuses the installed ones when the pins have not changed. Why: carried,
  they made every push upload them twice per architecture as CI artifacts (package and engine tarball). Since
  2026-12-11 restic is vjt/restic-synology's build (restic 0.20.0 with one patch that records DSM's ACL archive bits
  and restores DSM's ACLs after chmod); rclone stays upstream's. Since 0.2.8 that build also stores, for a
  path with a DSM ACL, a POSIX mode that says what the ACL allows (README «DSM's ACLs»); 0.2.9 has 0.20.0-syno.3.
  - `syno-restic api` — answers the web API (DSM WebAPI worker or CGI, decided by the first milestone).
  - `syno-restic run backup <plan>` / `run restore <job>` / `run prune <plan>` / `run check <plan>` — what the
    root tasks execute.
- The interface — static HTML, CSS and JavaScript modules, no build step (as in dsmagnet), served by DSM from
  `/webman/3rdparty/syno-restic/`, listed in DSM's main menu for administrators. English and Italian.
- Task Scheduler tasks — user-defined scripts owned by root, one per backup plan, plus short-lived ones for
  restores. Named `syno-restic <plan id>` so the user can tell them apart in Task Scheduler (the id, not the
  plan's name: DSM's own task editor refuses a colon, and anything but ASCII letters, digits, `_ . -` and spaces).

### Where things live

`/var/packages/syno-restic/var/` (the package's own data dir, owned by the package user, mode 700):

| path | what |
|---|---|
| `config.json` | plans and destinations, without secrets |
| `secrets/` | repository passwords, `rclone.conf` (600) |
| `cache/` | restic cache |
| `runs/<plan>/<timestamp>.json` | one summary per run: result, duration, files and bytes new/changed/added, snapshot id, errors |
| `logs/` | full output of each run, rotated |
| `jobs/<id>.json` | restore requests |
| `run/` | locks |

The root tasks write here as root and hand the files back to the package user before they exit.

### Plans

A plan is: a destination (an rclone remote and a path, or an SFTP target), a restic repository password, a list
of sources (shared folders or folders inside them), excludes, retention (keep daily / weekly / monthly / yearly
counts, or keep-all), an upload limit, options («DSM configuration», «package data», per package), and a
schedule. The schedule is stored in Task Scheduler, not in `config.json`: the app reads it back from there, so
editing the task in Task Scheduler and editing it in the app cannot disagree.

### A backup run (root task)

1. Check the plan's integrity (see «Trust»), then take the plan's lock. If a previous run still holds it (a first
   upload lasting days), exit 0 while that run is making progress, and non-zero, so the user is mailed, when its
   progress file has not moved for 24 hours. Separately, a run fails when the plan's last snapshot is older than
   an alarm age (default: three times the schedule's interval) and no run is making progress. (My call: a run
   skipped in silence is the two-week gap that started this project.)
2. Check every source exists and is non-empty, and that every encrypted share in the plan is mounted; otherwise
   fail without creating a snapshot.
3. If asked: export the DSM configuration (`synoconfbkp export`), dump the system PostgreSQL (`pg_dumpall`, run
   as `postgres`) and list the installed packages, into a staging folder that is backed up with the sources. The
   package data dirs (`@appconf`, `@appdata`, `@apphome` of the chosen packages) are backed up in place, as extra
   sources: no copy. (My call: a copy costs disk and time, and in place keeps the reference NAS's snapshot paths.)
4. `restic backup` with the plan's sources, excludes, upload limit and `--json`; Synology thumbnails
   (`@eaDir`), recycle bins and temp folders are always excluded. The summary goes to `runs/`.
5. On success, `restic forget` with the retention and `prune` with a cap on how much it may repack (a prune
   re-uploads, and that counts against the destination's daily limits). Every snapshot carries the tag
   `plan:<id>`, and `forget` only touches this host's snapshots with this plan's tag, so several plans (or
   several NASes) can share one repository. Prune takes a per-repository lock, not a per-plan one. (My call.)
6. Exit code: 0 on a saved snapshot (also when some files were unreadable, which the summary records), non-zero
   otherwise, so Task Scheduler's «notify on abnormal termination» mails the user.

### Trust

**Open, settled by milestone 0** (Fable review, 2026-12-01): DSM gives the package user ownership of the package's
files, so the rules below need a root-owned copy of the code that survives upgrades, and root must not write into
directories the package user can write (the run summaries and logs go through the package user instead).

Root runs what the package user can write (`config.json`, `jobs/`), and a package process that reads data from
a cloud remote is attack surface. Root must never do more than an admin asked. (My call, the three rules below.)

- The package's code (binaries and the interface's files under `target/`) must not be writable by the package
  user; the spike checks how DSM installs it, and the install scripts fix it if needed. Otherwise a compromised
  package process rewrites the interface and acts with the admin's session.
- When the admin saves a plan or a restore, the interface (code the package user cannot change) computes the
  SHA-256 of its canonical JSON and writes it into the root task's command line through the admin-only Task
  Scheduler API. The root task refuses to run when the file no longer matches. The package user can write the
  file but cannot change the task.
- Root also checks that sources and restore targets are inside shared folders (or the package-data dirs the plan
  names), never elsewhere in the filesystem.

### Repository password

Generated by the app by default (the user can type their own). Before the plan is saved, the interface makes the
user download a recovery kit: password, repository location, and the rclone remote's settings, as a small text
file to keep off the NAS. After that the password never goes back to the browser, except through an explicit
«download the recovery kit again» action. (My call: without a copy off the NAS the backup is noise.) The password
is the repository's ordinary restic key, with nothing wrapped around it: the recovery kit opens the repository with
any restic client (vjt's condition, 2026-11-30). The kit says how, with the plain restic and rclone commands.

### Uninstall

DSM asks whether to keep the package's data. The Task Scheduler tasks stay behind, because package scripts have
no admin session to delete them: the app has a «remove from Task Scheduler» action, the uninstall notes say to
use it first, and a leftover task whose binary is gone fails, so the user is mailed. (My call.)

### Scheduling and notifications

The interface writes the schedule into the plan's Task Scheduler task with `SYNO.Core.TaskScheduler.Root`
(create/set), from the admin's browser session. Notifications are Task Scheduler's own setting on that task
(«send run details by email», always or only on failure), exposed as a checkbox in the plan. The run history in
the overview combines Task Scheduler's history (`get_history_status_list`) with our run summaries.

### Destinations and accounts

- Google Drive: the user enters their own OAuth client ID and secret (the interface links to a short guide),
  then authorises: the interface shows the `rclone authorize "drive" <id> <secret>` command to run on any
  computer with a browser, and the user pastes the resulting token. The backend writes the remote with
  `rclone config create` (non-interactive). Scope `drive.file` by default, optional shared drive.
- SFTP: host, port, user, path, and either a password or a key that the package generates (the public half is
  shown to be added on the server).
- Creating a repository (`restic init`) or connecting to an existing one (checked with `restic cat config`)
  happens in the destination step of the plan wizard.

### Snapshot browser and restore

- Snapshots per plan (`restic snapshots --json`), the tree of one snapshot listed folder by folder
  (`restic ls --json <snapshot> <folder>`), search by name (`restic find`). These run in the backend as the
  package user: they only read the repository.
- Download a single file: the backend streams `restic dump`.
- Restore files or folders: the interface writes a job (snapshot, paths, target: the original location or
  another folder, what to do with existing files), creates a one-off root task `syno-restic restore <id>`,
  runs it, follows its progress, and deletes the task when it ends.

### Overview

Per plan: state (idle, running, failed), last run with its summary, next run (from Task Scheduler), snapshot
count, repository size (`restic stats --mode raw-data`, cached), data added per run over time.

### Locks

Backups and restores of the same plan never run together (plan lock). Browsing works while a backup runs:
restic's read locks allow it. Prune takes restic's exclusive lock and runs only after a backup.

## Milestones (one GitHub issue each)

0. **Spike.** On DSM 7.2: can a third-party package register a WebAPI, or do we go CGI? Can the browser, in an
   admin session, create a root user-defined task with `SYNO.Core.TaskScheduler.Root`? If DSM wants the admin's
   password again, the interface asks for it; if it refuses outright, the app shows the exact task (command,
   schedule) for the user to create by hand once and finds it again with `list`. Who owns the package's files
   under `target/`. Build a package that bundles restic and rclone for x86_64 and aarch64. Answers go into this
   document.
1. **Engine and package.** `syno-restic run backup|prune|check` driven by `config.json`, written by hand; the
   package installs the binaries and the data dir; CI builds the packages and runs the tests. The reference NAS moves
   from the current shell script to it, on the same repository (same host and paths, so restic keeps finding the
   parent snapshot; the shell version's snapshots get the `plan:<id>` tag with `restic tag --add`).
2. **Plans from the interface.** Destinations (Drive, SFTP), plan wizard, schedule and notifications through Task
   Scheduler.
3. **Overview and stats.**
4. **Snapshot browser, download and restore.**
5. **System and apps.** Restore of the DSM configuration and of package data from the interface, plus the
   bare-metal runbook, drilled on a real NAS.
6. **SynoCommunity.** Port the build to spksrc and submit.

## Left to the builder

- Go layout, API shapes, the interface's look (close to dsmagnet's), the guide text.
- How the root tasks find the binary across package upgrades (a stable path under `/var/packages/syno-restic/`).
- Log rotation, how long run summaries are kept.
- How the interface follows a running restore (polling the job file is enough).

## Current state

A shell version (`bin/backup`, `bin/syno-restic`) runs the reference NAS's backup today with the paths and the
destination written into the scripts. It stays until milestone 1 replaces it.

## Spike results

Milestone 0, filled in as the spike goes. Reference NAS: DS216+II, DSM 7.2.2-72806.

### API registration (recon, 2026-12-01)

- `conf/resource` → `webapi-desc` → `apis[]` has two kinds of entries. Every package using it on the reference NAS
  is Synology-signed (Container Manager's maintainer field says Docker Inc., but it ships from Synology).
  - `"type": "webapi"` with `.lib` files: each API's `lib` points to a `.so` that DSM's API server loads
    (`/var/packages/ContainerManager/target/webapi/container/SYNO.Docker.Container.so`), with `authLevel`,
    `allowUser` (`admin.local`, `admin.domain`, `admin.ldap`), `runAs`. Unusable from a static Go binary.
  - `"type": "cgi"` with an `.api` file and an `.auth` file (Download Station, Audio Station, File Station, Note
    Station). The `.api` maps each API name to a CGI path, versions, methods and `runAs`
    (`"SYNO.DownloadStation.Info": {"path": "DownloadStation/info.cgi", "runAs": "DownloadStation", …}`); the
    `.auth` says who may call it (`{"allow_user": ["admin", "local"], "privilege": "…", "timeout": -2}`); the
    entry also carries `api-dir` and `link-name`. This is the shape a Go CGI could use, with DSM doing the session
    check, if DSM accepts it from a third-party package: Task 5 tests that.
- Third-party UIs are served through `/usr/syno/synoman/webman/3rdparty/<name>` → symlink to the package's `ui/`.

### Ownership (first look, 2026-12-01)

- An installed third-party package (dsmagnet, `run-as: package`): `/var/packages/dsmagnet/target/` and its `ui/`
  are owned by `dsmagnet:dsmagnet`. The package user can rewrite its own code, as the review said. Task 4 measures
  whether root can keep a sealed copy.

### Install and ownership (Task 4, 2026-12-01)

- `arch="x86_64"` installs on braswell. The armv8 package builds in CI and has never been installed.
- Package user `syno-restic` (uid 110444), groups `syno-restic`, `synopkgs`. Every lifecycle script (preinst,
  postinst, preupgrade, preuninst, postuninst, postupgrade, start-stop-status) runs as that user: none as root.
- `/var/packages/syno-restic/{target,var,etc,home,share,tmp}` are root-owned symlinks to
  `/volume1/@app{store,data,conf,home,share,temp}/syno-restic`, whose contents are all `syno-restic:syno-restic`.
  The package user can rewrite its own binaries (`test -w bin/syno-restic` as `syno-restic`: yes).
- DSM serves the UI through `/usr/syno/synoman/webman/3rdparty/syno-restic -> /var/packages/syno-restic/target/ui`.
- Sealing: `chown -R root:root target; chmod -R go-w target` as root keeps the UI working (HTTP 200) and survives
  `synopkg start`, `stop` and `restart`. **An upgrade undoes it**: after 0.0.1 → 0.0.2 every file is
  `syno-restic:syno-restic` again (an upgrade is preuninst, postuninst, postinst, postupgrade on a fresh tree).
- Verdict: root cannot execute anything from `target/`. The root tasks must run a root-owned copy of the engine
  outside the package tree, installed by a root task the admin approves (with the password confirmation) after
  every install or upgrade, checking the copy's SHA-256 against the one the release publishes. Residual risk, to
  state in the README: the interface is package-writable too, so a compromised package process could tamper with
  the page an admin opens next; that is true of every DSM 7 third-party package with a UI, and the sealed engine
  at least keeps root from acting without an admin's visit.

### Root tasks from an admin session (Task 1 steps 2-3 and Task 6, 2026-12-01)

Measured from a page in a temporary admin's DSM session (no DSM UI clicks: the parameters come from DSM's own
`webman/modules/TaskSchedulerUtils/TaskSchedulerUtils.js` and from `get` on an existing task). Every parameter
value is JSON-encoded in the form body, as DSM's client does; the header `X-SYNO-TOKEN` carries the session token.

- `SYNO.Core.User.PasswordConfirm` `auth` v2 `{password}` → `{SynoConfirmPWToken}`. DSM's own UI asks for it
  before saving any root «script» task.
- `SYNO.Core.TaskScheduler.Root` `create` v4 and `set` v4 **need** `SynoConfirmPWToken` (error 152 without it).
  `SYNO.Core.TaskScheduler` `run` v2 and `delete` v2 (`tasks: [{id, real_owner: "root"}]`) do not.
- The token is reusable: one token served create, set and a second create within seconds. Lifetime: see below.
- Parameters for create: `name`, `owner: "root"`, `enable`, `type: "script"`, `schedule` (`date_type` 0 = by
  weekday with `week_day` "0,1,…", 1 = by date with `date` "Y/n/j" and `repeat_date`; `hour`, `minute`,
  `repeat_hour`, `repeat_min`, `last_work_hour`, `monthly_week`, `version: 4`), `extra` (`script`,
  `notify_enable`, `notify_if_error`, `notify_mail`). Returns `{id}`.
- The task runs as root: a probe task wrote `uid=0(root)` into `/tmp`, read back over ssh. Exit code and times come
  back from `get_history_status_list` v1 `{id}`. `get_history_log` v1 needs `timestamp` as a JSON *string* (a number
  gives 4800) and returns empty `script_out` unless Task Scheduler's «save output» setting is on: our runs must
  write their own summaries, as the design says.
- **Task ids are reused and their history is not cleared**: a new task got id 6 and inherited the 2018 history of
  a deleted task 6. The overview must ignore history older than the task's own creation.
- A third-party page under `/webman/3rdparty/<pkg>/`, same origin as DSM: the session cookie alone is refused
  (error 119); a same-origin `GET /webman/login.cgi` from the page returns the session's `SynoToken`, and with it
  the call succeeds. The app needs no login of its own when opened from DSM. (A cross-origin page cannot read
  that response, so this does not weaken DSM's CSRF protection; the backend must never fetch it server-side.)
- Milestone 2 consequence: every plan save (create or set of its root task) asks the admin's password, as DSM's own
  Task Scheduler does. Running a backup now, or deleting a plan, does not.
- The confirmation token expires: reused after 8 minutes it gives error 152 again. Each plan save asks the password.

### The package's API (Task 5, 2026-12-01)

- **DSM refuses `webapi-desc` from an unsigned package**: installing 0.0.3 failed with error 320, «non-synology-signed
  package should not use internal worker», and left 0.0.2 running. The API is a plain CGI.
- DSM executes `*.cgi` under `/webman/3rdparty/syno-restic/` as the package user (uid 110444), and **with no session
  check at all**: an unauthenticated `curl` got a 200 from our binary. The binary must refuse before doing anything.
- `/usr/syno/synoman/webman/modules/authenticate.cgi`, run from our CGI with the inherited environment, prints the
  session's user and exits 0 only with the session cookie **and** a valid `X-SYNO-TOKEN`: cookie only → exit 7,
  wrong token → exit 7, no session → exit 5. That is the check, and it keeps DSM's CSRF protection.
- Admin check: `synogroup` is not executable by the package user; `/etc/group`'s `administrators` line is readable
  and lists local admins. Domain and LDAP admins are not there: milestone 2 accepts local admins only, and says so.
- Not cut by DSM: a CGI response streamed for 75 s arrived whole. Longer runs not measured; milestone 4 measures
  before relying on it for downloads.
- Not tested: a non-admin user's session (no such account on the reference NAS during the spike).

### What the spike changes (closed 2026-12-01)

These override the sections above where they disagree.

1. **API**: a CGI under `/webman/3rdparty/syno-restic/`, not a registered WebAPI (DSM refuses it for unsigned
   packages). Every request first runs `authenticate.cgi` and checks `/etc/group`'s `administrators`; anything else
   gets error 105 before any work. Local admins only for now.
2. **Root never runs code from the package tree.** Each install or upgrade, the interface asks the admin to approve
   the engine: a root task (password confirmation) copies `bin/` into a root-owned directory outside
   `/var/packages/syno-restic/` after checking each file's SHA-256 against digests the interface carries, and the
   plan tasks run that copy. Root writes run summaries and logs through the package user (`su -s /bin/sh
   syno-restic -c …`), never directly into package-writable directories.
3. **Scheduling**: plan save = `PasswordConfirm` + `TaskScheduler.Root` create/set (the token lasts minutes);
   run now and delete = no password. The page gets the session token from `/webman/login.cgi`.
4. **Overview**: Task Scheduler history is keyed by task id and ids are reused: ignore entries older than the plan's
   task creation; our own run summaries are the source of truth for results.
5. **Packages**: `x86_64` installs; `armv8` built but never installed.
6. Thrown away: the probe page, `api?sleep=N`, the probe fields of `api`. Kept: the skeleton, `tools/`, CI,
   `authenticate.cgi` + `/etc/group` check.

### Milestone 2 measurements (Task 9, 2026-12-02)

Package 0.2.0 (`x86_64`, the CI artifact of milestone 2a's head) installed with `synopkg install`, one temporary
local administrator and one temporary plain user (no 2-step verification), both logged in with `SYNO.API.Auth`
`login` v6 from another machine. The state dir's `bin/` listing was identical before the install and after the
uninstall.

- **The gate** (`api.cgi?method=status`, every reply HTTP 200): (a) no cookie → 105, also with the admin's token
  and no cookie; (b) admin's cookie, no `X-SYNO-TOKEN` → 105; (c) admin's cookie, wrong token → 105; (d) the plain
  user's cookie and its own valid token → 105; (e) admin's cookie and token, `GET` → 105; (f) the same, `POST` with
  `Content-Type: text/plain` → 105; (g) the same, `POST` JSON → success, `user` = the admin, `state_dir`
  `/volume1/@syno-restic`, the three engine digests `""` (milestone 1's state dir is 0700 and has no
  `SHA256SUMS`). `find /var/packages/syno-restic/var/ -newer <mark>` after (a)-(f), and again after (g): nothing.
  Review finding 6 is closed: a non-admin's valid session is refused.
- The admin logged in with the user name in other casing: `authenticate.cgi` prints the canonical lower-case name
  and the gate lets it through. After logout the same cookie and token get 105.
- **Replies cut at the HTTP layer.** Whenever the CGI answers without reading a request body it was sent (every 105
  above, 103 for an unknown method, 101 for a body over 1 MiB) the JSON arrives but the response does not end:
  HTTP/2 resets the stream (`INTERNAL_ERROR`) instead of closing it, HTTP/1.1 sends a chunked reply without its
  last chunk. An empty body, or a body the CGI has read (`[1]` → 101 after the gate), ends cleanly. Not measured
  in a browser; a `fetch` there may report a network error instead of the 105 the page retries on (Review Focus 1).
- **DSM's «Enable CSRF protection»** reads on (`SYNO.Core.Security.DSM` `get`: `enable_csrf_protection: true`) and
  was left untouched (owner's answer to question 3). The gate does not rest on it: (b) and (c) are refused because
  `authenticate.cgi` wants the cookie and a valid token, and the gate itself refuses anything but a `POST` with
  `Content-Type: application/json` and a non-empty `X-SYNO-TOKEN`, which a cross-site page cannot send without a
  preflight (Decision 8 of milestone 2's plan). Switching it off would expose every DSM API of a NAS in use to
  forged requests for the length of the test, to learn how DSM behaves, not the package: what `authenticate.cgi`
  accepts with the option off stays unmeasured.
- **The package user's files**: DSM creates `var/` (`/volume1/@appdata/syno-restic`) 0755 (since then the package scripts chmod it 0700 on install, upgrade and start: b040bc7, to re-measure in Task 18); the CGI's `remotes/` is
  0700 and `remotes/<name>.conf` 0600, both the package user's uid. `destinations.list` returns `host`, `port`,
  `user`, never `key_pem`. `packages.list` listed 19 packages, 57 directories, every one a directory to root; the
  packages left out are DSM's own (their links point under `/usr/local/packages` and `/usr/syno/etc`) and ours.
- **Root tasks** («syno-restic: recon», created disabled from a root shell, the contract's daily schedule, no
  notification): `list` v3 shows a 160-character one-line script whole after `Run: `; `run` v2 from the admin's
  session starts the disabled two-line task and both of its files appeared within a second; the two-line script is
  accepted and `get` returns it with its newline, but in `list`'s `action` the newline is a space. No fallback of
  the plan is needed: plan tasks are read from `list` (one line each), one-off tasks stay disabled, the engine
  approval script stays multi-line. Also measured: DSM replaces `schedule.date` with the creation day, and
  `repeat_hour_store_config` / `repeat_min_store_config` come back `null` on tasks created through the API.
- **File Station** (`docs/dsm-api.md`, fixtures in `test/fixtures/dsm/`): the admin's session and a root shell
  return the same shapes but not the same shares (17 against 14): the page lists with the admin's session.
  `list_share` includes `home`, an alias of the caller's own folder inside `homes`.
- **Uninstall**: `synopkg uninstall` removed `/var/packages/syno-restic`, `@appstore`, `@apptemp` and the
  `3rdparty` link, and kept `@appconf`, `@appdata`, `@apphome`, `@appshare` and the package user (three of those
  directories date from the spike's installs of 2026-12-01). The `var/remotes/` directory this test created (empty
  after `destinations.delete`) survived it until removed by hand, so destinations (tokens, keys) and staged bundles
  (repository passwords) left in `var/` by a package uninstalled this way would stay on disk, readable by the
  package user. DSM's own uninstall dialog was not tried.

## What milestone 2 changes

Milestone 2, plans from the interface (plan: `docs/superpowers/plans/2026-12-02-milestone-2-interface.md`). These
override the sections above, «What the spike changes» included, where they disagree.

1. **The plan is pinned by its bytes** (the owner kept the pin, 2026-12-02). `plans.save` returns the SHA-256 of
   the bundle as written; the page puts it in the task's command (`run backup <id> --sha256 <hex>`), which only an
   admin typing the password can change. The engine copies the staged bundle into its state dir only when its
   bytes hash to that digest, and runs its own copy. No canonical JSON, no hashing in the browser; an edit not yet
   approved leaves the plan «waiting for approval» and root on the copy it has. Replaces «Trust»'s second rule.
2. **One bundle per plan, on both sides**: the plan, its repository password and a copy of its destination in one
   JSON file, replacing `config.json` + `secrets/` above and milestone 1's `etc/config.json`, shared
   `etc/rclone.conf` and password files. Destinations are one rclone file each; saving one rewrites the bundles
   that use it.
3. **Root pulls; nothing pushes into root's dir.** Per run the engine reads one package-writable file, the staged
   bundle (no symlink, a regular file, at most 1 MiB), and validates it with milestone 1's rules plus a remote
   allowlist: `drive` and `sftp`, fixed option names, nothing that runs a local command or names a local file.
4. **Remotes are written by our code**, not by `rclone config create`, whose arguments (client secret, token,
   password) show in `ps`. The SFTP password goes through `rclone obscure -` on stdin; SFTP remotes carry
   `shell_type = none`, so rclone neither probes the server nor rewrites the file. Replaces «Destinations and
   accounts»' `rclone config create`.
5. **The repository password travels in `RESTIC_PASSWORD`**, from the bundle: no password files on either side.
6. **State dir `/volumeN/@syno-restic`** on the package's volume, mode 0711 with `bin/` 0755 (milestone 1: 0700,
   `/volume1` fixed), so the CGI tells whether the engine is current from `bin/SHA256SUMS`. The engine takes its
   root from its own path: task commands carry no `--root`.
7. **Engine approval**: `build-spk.sh` writes the binaries' digests into `ui/engine.json`; the page shows them, the
   releases link and a script using only DSM's own tools (copy into a root-owned `bin.new`, `sha256sum -c` on the
   copy, rename), asks the password, runs the script as a one-off disabled root task and follows its run in Task
   Scheduler's history: a non-zero exit is reported at once with its code. The task is deleted whatever happens,
   except while its run still goes at the two-minute timeout: deleting a task kills its running script. The digests
   are as trustworthy as the page.
8. **The API gate does not lean on DSM's CSRF setting**: 105 unless the request is a `POST` with `Content-Type:
   application/json` and a non-empty `X-SYNO-TOKEN` (which a cross-site page cannot send without a preflight),
   then `authenticate.cgi`, then `/etc/group`. Local administrators only, no login form of ours.
9. **Plan and task are matched by the command**, read from Task Scheduler on every load: no task id is stored (ids
   are reused), a task renamed in Task Scheduler is still found, a hand-made task for the same plan is adopted, two
   are a warning.
10. **Schedule editor: weekdays and a time.** Any other schedule set in Task Scheduler shows as «custom» and is
    written back untouched. Left for later: scheduling `check`, enabling or disabling a plan, run state and history
    (milestone 3), anything that reads snapshots (milestone 4).
11. **SFTP keys are Ed25519 from Go's standard library**, PKCS#8 PEM in `key_pem`; host keys are not verified
    (rclone's default, stated in the README). **Drive** needs the user's own OAuth client, scope `drive.file` or
    `drive`; the authorize command carries client and scope in rclone's base64 form; a token without
    `refresh_token` is refused.
12. **Package-data sources may be empty** (`@appconf`, `@appdata`, `@apphome`): «empty means not mounted» is about
    shares. They must still exist.
13. **Cleanup for uninstall**: the page deletes every task of ours and, with the password, runs a one-off root task
    that removes the state dir. A deleted plan's approved copy stays there until then, readable by root only.
    Replaces «Uninstall»'s «a leftover task whose binary is gone fails»: the engine lives outside the package, so a
    task left behind keeps running root's copy of its plan after an uninstall, as root, with the plan's credentials.
    Only a task approved and not run since fails (exit 2): root has no copy of the version it names. Package
    Center's uninstall shows the package's note as its only step and asks nothing about the data; like `synopkg
    uninstall`, it keeps the package's data and user (Milestone 2 measurements).

### Where things live (milestone 2)

Replaces «Where things live» above.

```
/var/packages/syno-restic/var/      package user, 0700
  remotes/<name>.conf   one rclone section: a destination (rclone refreshes its token in place)
  plans/<id>.json       the plan's bundle, as last saved: what root imports
  cache/                restic cache of the CGI's own restic calls
<state dir>/                         root, 0711   (= /volumeN/@syno-restic, N from the package's volume)
  bin/{syno-restic,restic,rclone}    0755   with SHA256SUMS 0644, written by the approval script
  etc/<id>/bundle.json               0600  the approved bundle, byte for byte
  etc/<id>/rclone.conf               0600  written from the bundle; root's rclone refreshes its token here
  etc/<id>/rclone.sha256             0600  digest of the bundle rclone.conf was written from
  cache/ tmp/ run/ dumps/ runs/ logs/      as milestone 1, 0700
```

Run records and logs stay in root's state dir, as in milestone 1; how the page reads them is milestone 3's.
Restore jobs come with milestone 4.

## What milestone 3 changes so far (0.3.0)

The run history in the page, and Hyper Backup's runs imported into it. These override the sections above where
they disagree.

1. **The page reads root's run records**: root keeps writing them in its state dir, and lets the package's group
   read them (`runs/` and `runs/<id>/` 0750 `root:syno-restic`, records 0640), never write them; the logs stay
   root's alone. No copy, no push into the package's dir. The API's `runs.list` returns a plan's records, both
   kinds, with an outcome each (`ok`, `partial`, `failed`, `unknown`) and the values a record has, none invented.
2. **Snapshots from the repository, read by the page**: `plans.snapshots` runs `restic snapshots --no-lock` with
   the plan's saved password and the package's copy of its destination, for this NAS's snapshots with the plan's
   tag. No count is stored by the engine: the page asks when it opens.
3. **Hyper Backup's history**: `syno-restic import-hyperbackup`, run by root over ssh, reads Hyper Backup's
   `synobackup.log` (runs, outcomes, file counts) and a task's `storage_statistics.db` through DSM's `sqlite3`
   (bytes and sizes of the versions it keeps), and writes one record per Hyper Backup run,
   `runs/<id>/<ts>.hyperbackup.json`. A version is joined to the first run of its task that started inside the
   version's window and made a version; counts both sources have must agree. Re-running writes nothing new. The
   engine's retention keeps its last 60 records of its own and ignores the imported ones.
4. **Run state from Task Scheduler**: a run going is the newest entry of the plan's task history with no end.
