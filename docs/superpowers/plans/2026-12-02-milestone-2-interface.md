# Milestone 2: plans from the interface — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Too big for one branch: two parts, each reviewed and merged on its own.** Part 2a (Tasks 1-9, branch
`milestone-2a`) is the package's API and the engine side: testable in CI end to end, no page. Part 2b (Tasks 10-19,
branch `milestone-2b`) is the interface and the two sessions on the reference NAS. 2b starts when 2a is on main.
Written 2026-12-02 against `milestone-1` at d5ba523 (its Tasks 1-6 closed, 7 in review, 8-9 open): where main
differs when 2a starts, main wins on names and this plan on behaviour.

## Open questions for the owner (a default is taken for each; nothing waits)

**Owner's answers (2026-12-02): all seven defaults accepted** — keep the pin; temporary admin + plain user created by the owner; CSRF stays on; no uninstall on the reference NAS; cleanup removes everything; no tag in the plan; Google consent in one session with the owner after milestone 1 Task 9.

1. **Config pin: keep it or drop it?** Decision 1 lays out both. Default: **keep** (one flag, the bundle's bytes).
2. **Temporary DSM users on the reference NAS** for Tasks 9 and 18: one local administrator and one plain user, no
   2-step verification, created by the owner as in milestone 0, deleted at the end. Default: **yes**.
3. **May a task switch DSM's CSRF protection off for a few minutes to measure what breaks** (review 6)? Default:
   **no**: the CGI refuses forgeable requests whatever that setting says (Decision 8) and the README asks to leave
   it on.
4. **May Task 18 run «Prepare for uninstall» on the reference NAS?** It deletes the nightly task and the whole
   state dir (engine, cache, logs). Default: **no**: its script runs as root in CI, its DSM half is the engine
   approval's code path, and the README says it was never run on a NAS with live plans.
5. **Uninstall cleanup removes everything root owns** (engine, approved plans with their secrets, cache, run
   summaries, logs), with no «keep the data» choice. Default: **yes**.
6. **A release tag at the end of 2b?** The engine approval shows digests and links the releases page; until a tag
   exists there is no published `SHA256SUMS-<goarch>` to compare them with. Default: **no tag in this plan**.
7. **Task 19 replaces the nightly task and wants the owner at a browser** for Google's consent screen. Default:
   one session, after milestone 1's Task 9, with no run in progress; if the owner is away, the existing remote's
   token is pasted instead and the consent flow is recorded as not verified on a NAS.

**Goal:** An administrator installs the package, approves the engine, connects a Google Drive or SFTP destination,
builds a backup plan in a wizard and saves it with a schedule: from then on Task Scheduler runs it as root, with no
shell involved.

**Architecture:** The package's API is the engine binary run as a CGI by the package user: it refuses everything
that is not a local administrator's DSM session, then manages destinations (one rclone file each) and plans (one
JSON bundle each: plan, repository password, a copy of the remote). The page is static ES modules: it talks to
that CGI and, with the admin's own session, to DSM's Task Scheduler, where each plan is a root task whose command
names the plan and the SHA-256 of its bundle. The root-owned engine (milestone 1) copies a bundle into its own
state dir only when the bytes match that digest, and runs its own copy; the engine itself gets there through a
root task the admin approves, whose script carries the binaries' digests.

**Tech Stack:** Go stdlib (version from `go.mod`), restic 0.20.0 and rclone 1.76.0 (pinned in `tools/bins.sha256`),
plain HTML/CSS/JavaScript ES modules with no build step, Node's `node:test` (CI only), POSIX sh, GitHub Actions,
DSM 7.2 (Task Scheduler, File Station and session APIs).

**Spec:** `docs/superpowers/specs/2026-11-30-syno-restic-design.md` («Trust», «Where things live», «Scheduling and
notifications», «Destinations and accounts», «Repository password», «Uninstall», and «What the spike changes»,
which overrides the rest); review `docs/superpowers/reviews/2026-12-01-milestone-0-review.md`, findings 6 and 9
(2, 7 and 8 finish here); milestone 1's plan for what the engine already does; GitHub issue #3.

## Decisions this plan takes (spec deviations, for review)

1. **The config pin: keep it, as one flag (the owner's call, question 1).** From this milestone the package user
   writes what root runs.
   - **A, pin (recommended).** `plans.save` writes the plan's bundle and returns the SHA-256 of the bytes on disk;
     the page puts it in the task's command (`… run backup <id> --sha256 <hex>`), which only an admin typing the
     password can change. The engine copies the bundle into its state dir only when its bytes hash to that
     digest, then runs its own copy. No canonical JSON, no hashing in the browser, nothing package-writable read
     at run time once imported. *Costs:* a flag and a comparison in the engine; a «waiting for approval» state in
     the plan list (a saved edit takes effect once the password is typed; cancelling leaves root on the previous
     version); every edit asks the password, not only schedule changes; re-authorising a destination makes its
     plans wait for approval. *Buys:* with the package user compromised and no admin at the keyboard, root keeps
     doing what was approved.
   - **B, no pin.** The engine imports whatever bundle is staged, after the same validation. *Saves:* the flag,
     the «waiting» state, the password on edits that leave the schedule alone. *Costs:* whoever writes as the
     package user points the next scheduled run at any shared folder and at a Drive or SFTP repository of their
     own, with their own password: every share, unattended, including the ones no plan backs up. Validation
     limits what root can be told (paths, remote types and options), not whose repository it is.
   - *What neither buys:* the page is package-writable, so a compromised package can wait for the admin's next
     save and read the password typed into it (the spike's residual risk); and the package user holds the
     repository password and the cloud credentials, so backups already taken are exposed either way. The pin is
     the difference between an escalation that needs an admin's visit and one that needs nothing.
   - *Recommendation:* A. It is the design's rule and issue #3's wording for an estimated thirty lines of Go; B makes
     «writes as the package user» mean «reads whatever root reads» in a package meant for strangers. Steps that
     exist only for the pin are tagged **[pin]**: under B they go, `approved.Open` imports whenever the staged
     bytes differ from the installed ones, and the README's trust section says so.
2. **One bundle per plan, on both sides**, replacing the design's `config.json` + `secrets/` and milestone 1's
   `etc/config.json`, shared `etc/rclone.conf` and password files. No merging of shared files, no lock but the
   plan's. Destinations are one rclone file each; saving one rewrites the bundles that use it.
3. **Root pulls; nothing pushes into root's dir.** The engine reads one package-writable file per run (the staged
   bundle: no symlink, regular file, at most 1 MiB) and validates it with milestone 1's rules plus a remote
   allowlist: `drive` and `sftp`, fixed option names, nothing that runs a local command or names a local file.
4. **Remotes are written by our code, not by `rclone config create`**: its arguments (client secret, token,
   password) show in `ps` to every local user. The SFTP password goes through `rclone obscure -` on stdin; SFTP
   remotes carry `shell_type = none`, so rclone neither probes the server nor rewrites the file.
5. **The repository password travels in `RESTIC_PASSWORD`**, from the bundle: no password files on either side.
6. **State dir = `/volumeN/@syno-restic` on the package's volume, mode 0711 with `bin/` 0755** (milestone 1: 0700,
   `/volume1` fixed): the CGI tells whether the engine is current by hashing the installed files. The engine
   takes its root from its own path, so task commands carry no `--root`.
7. **Engine approval** (review 2): `build-spk.sh` bakes the binaries' digests into `ui/engine.json`; the page
   builds a script that uses only DSM's own tools (copy into a root-owned `bin.new`, `sha256sum -c` on the copy,
   rename), shows it with the digests and the releases link, asks the password, runs it as a one-off disabled root
   task and deletes that task whatever happens. The digests are as trustworthy as the page (Decision 1).
8. **The gate does not lean on DSM's CSRF setting** (review 6): 105 unless the request is a POST with
   `Content-Type: application/json` and a non-empty `X-SYNO-TOKEN` (a cross-site page cannot send those without
   a preflight), then `authenticate.cgi`, then `/etc/group`. Local administrators only; no login form of ours.
9. **Plan ↔ task by command**, read from Task Scheduler on every load: no task id stored (ids are reused), a task
   renamed in Task Scheduler is still found, a hand-made task for the same plan is adopted, two are a warning.
10. **Schedule editor: weekdays and a time.** Any other schedule set in Task Scheduler is shown as «custom» and
    written back untouched. Not here: scheduling `check`, enabling or disabling a plan, run state and history
    (milestone 3), anything that reads snapshots (milestone 4).
11. **SFTP key: Ed25519 from the stdlib**, PKCS#8 PEM in `key_pem`; host keys are not verified (rclone's default,
    stated in the README). **Drive:** the user's own OAuth client is mandatory, scope `drive.file` or `drive`,
    the authorize command in rclone's base64 form so the scope is the chosen one; a token without
    `refresh_token` is refused.
12. **App-data sources may be empty** (`@appconf|@appdata|@apphome`): «empty means not mounted» is about shares,
    and choosing packages one by one would otherwise fail on every package with an empty home.
13. **Cleanup for uninstall** (review 7) deletes every task of ours and, with the password, runs a one-off root
    task that removes the state dir. A deleted plan's approved copy stays there until then, readable by root only.
14. **CI grows two checks**: `node --test` for the page's modules, and an end-to-end job with the real restic and
    rclone against a local sshd (destination → repository → bundle → pinned import → backup; the root scripts run
    as root on the runner): fakes cannot see a wrong file format, and the NAS is not a test bench.

## Global Constraints

- Go stdlib only, module `github.com/vjt/syno-restic`. JavaScript: no dependencies, no bundler, ES modules;
  `package.json` only for `"type": "module"` and the test script. The page works over plain HTTP: no
  `crypto.subtle`, clipboard only when `window.isSecureContext`.
- Tests run in CI only (`tools/ci-test.sh` pushes and waits); locally nothing but `node --check` on changed files.
  Commit the failing tests (RED), then the code (GREEN); no squash. Every action in `ci.yml` pinned by commit SHA.
- English everywhere in the repo; the page's strings in English and Italian. Nothing of the reference NAS in
  tracked files: fixtures say `docs`, `photo`, `backup.example`, `admin@example.com`.
- Implementers never ssh to the NAS. Tasks 9, 18 and 19 are the controller's, over `ssh root@<nas>` and in a
  browser session of a temporary admin.
- Root never executes or writes anything under a directory the package user can write.
- The CGI does nothing before the gate passes: no file read or written, no body parsed (a refused request's body is discarded unread up to 1 MiB, Task 9 ruling T9-C1), no subprocess but
  `authenticate.cgi`. Every refusal there is `{"success":false,"error":{"code":105}}`.
- Secrets (repository password, `client_secret`, `token`, `pass`, `key_pem`) never appear in an API reply other
  than `kit`, in an error's `detail`, in a log line, or in a process's arguments. One exception:
  `destinations.authorize` returns the `client_secret` the admin just sent, base64 inside the `rclone authorize`
  command they run on their own computer (rclone needs it there); it is never stored or logged on the way.
- Files the CGI writes: mode 0600 in directories 0700, written to a temporary name in the same directory and
  renamed.
- Exit codes of `run` as milestone 1: 0, 2 = refused before any work (now also: bundle not the approved one,
  bundle invalid), 1 = anything else.
- Calls to DSM from the page: every parameter value JSON-encoded, header `X-SYNO-TOKEN`. The admin's password is
  asked on every save and neither it nor the confirmation token is kept after the call that needed it (review 9).
- Task name `syno-restic <id>` (not the plan's name: DSM's own task editor refuses a colon and most punctuation);
  command exactly `<state dir>/bin/syno-restic run backup <id> --sha256 <hex>`.

## Review Focus

1. **The DSM session ends while a form is open** (authorising Drive on another computer takes longer than DSM's
   idle timeout): the next call gets 105; the page fetches the session token again and retries once, and if that
   fails says «session expired», keeping what was typed. Test in Task 10.
2. **The password prompt is cancelled, or DSM refuses the password, after the bundle was written**: the plan shows
   «waiting for approval», the task still carries the old digest, and the engine keeps running the copy it has.
   Tests in Task 5 (engine) and Task 11 (`approve`, `matchPlans`).
3. **What gets pasted as the Drive token**: rclone's base64 block, the bare JSON, either with the «--->» marker
   lines around it, cut short, or carrying no refresh token (the backup would die within the hour). Tests in
   Task 2.
4. **The package is upgraded and the engine not approved again**: saving a plan is blocked with the reason, the
   existing tasks keep running the old engine, and an engine older than a bundle's `version` refuses it with
   exit 2. Tests in Task 3 (version), Task 12 (`isCurrent`) and Task 14 (`validateDraft`).
5. **The staged bundle is not the approved one** (edited behind the admin's back, replaced by a symlink, cut short
   by a full disk) while root holds no matching copy: exit 2, restic never started, none of the file's content
   in the error. Tests in Task 5.

## Shared contracts (every task's brief carries this section)

**Where things live.**

```
/var/packages/syno-restic/var/      package user, 0700
  remotes/<name>.conf   one rclone section: a destination (rclone refreshes its token in place)
  plans/<id>.json       the plan's bundle, as last saved: what root imports
  cache/                restic cache of the CGI's own restic calls
<state dir>/                         root, 0711   (= /volumeN/@syno-restic, N from the package's volume)
  bin/{syno-restic,restic,rclone}    0755
  etc/<id>/bundle.json               0600  the approved bundle, byte for byte
  etc/<id>/rclone.conf               0600  written from the bundle; root's rclone refreshes its token here
  etc/<id>/rclone.sha256             0600  digest of the bundle rclone.conf was written from
  cache/ tmp/ run/ dumps/ runs/ logs/      as milestone 1, 0700
```

**Bundle** (`"version": 2`; the plan object is milestone 1's `config.Plan` plus `name`):

```json
{
  "version": 2,
  "plan": {"id": "docs", "name": "Documents", "repository": "rclone:offsite:backups/nas",
           "sources": ["/volume1/docs"], "excludes": ["*.tmp"],
           "retention": {"daily": 7, "weekly": 4, "monthly": -1, "yearly": 0, "keep_all": false},
           "upload_limit_kib": 0, "prune_max_repack": "50G", "dsm_config": true, "postgres": false,
           "check_subset": ""},
  "password": "correct horse battery staple",
  "remote": {"name": "offsite", "type": "sftp",
             "options": {"host": "backup.example", "port": "22", "user": "nas", "shell_type": "none",
                         "key_pem": "-----BEGIN PRIVATE KEY-----\\n…\\n-----END PRIVATE KEY-----\\n"}}
}
```

**Remote allowlist** (anything else in a bundle is refused; values are single-line, at most 16 KiB):

| type | required | optional |
|---|---|---|
| `drive` | `client_id`, `client_secret`, `scope` (`drive.file` or `drive`), `token` (JSON with non-empty `access_token` and `refresh_token`) | `team_drive`, `root_folder_id` (both `[A-Za-z0-9_-]*`; rclone writes the second back by itself) |
| `sftp` | `host` (`[A-Za-z0-9.:-]{1,253}`), `user` (1-64 characters, none of space `:` `@` `/`), `shell_type` = `none`, at least one of `pass`, `key_pem` | `port` (1-65535) |

**The package API.** `POST /webman/3rdparty/syno-restic/api.cgi?method=<name>`, body = the parameters as one JSON
object, headers `Content-Type: application/json` and `X-SYNO-TOKEN`. Always HTTP 200 with
`{"success":true,"data":{…}}` or `{"success":false,"error":{"code":N,"key":"…","detail":"…"}}`. Codes: 101 body is
not a JSON object or over 1 MiB, 103 unknown method, 105 not a local administrator's session, 400 invalid input
(`key` names the field or the problem), 404 no such plan or destination, 409 conflict, 500 internal, 502 rclone or
restic failed (`detail` = the last five lines of its stderr), 504 it took more than 60 s.

| method | parameters | data | error keys |
|---|---|---|---|
| `status` | – | `{version, user, state_dir, engine: {"syno-restic": hex or "", "restic": …, "rclone": …}}` | |
| `destinations.list` | – | `{destinations: [{name, type, options, public_key, plans: [id]}]}`, `options` without secrets | |
| `destinations.authorize` | `{client_id, client_secret, scope}` | `{command}` | 400 `client_id`, `client_secret`, `scope` |
| `destinations.save` | drive: `{name, type, client_id, client_secret, scope, team_drive, token}`; sftp: `{name, type, host, port, user, auth: "password" or "key", password}`. On an existing destination an empty `client_secret`, `token` or `password` keeps the stored one | `{name, public_key, plans_changed: [id]}` | 400 field name, `token_invalid`, `token_no_refresh`; 409 `type_changed` |
| `destinations.test` | `{name}` | `{}` | 404; 502 `remote_failed`; 504 `timeout` |
| `destinations.delete` | `{name}` | `{}` | 404; 409 `in_use` (`detail` = plan ids) |
| `repo.probe` | `{destination, path, password}` | `{state: "absent", "ok" or "locked"}` (`locked` = a repository is there and the password does not open it) | 404; 502; 504 |
| `repo.init` | `{destination, path, password}` | `{}` | 400 `password`; 404; 502; 504 |
| `packages.list` | – | `{packages: [{name, dirs: [path]}]}` | |
| `plans.list` | – | `{plans: [{plan, destination, path, sha256}]}`, never the password or the remote's options | |
| `plans.save` | `{create, plan: {id, name, sources, excludes, retention, upload_limit_kib, prune_max_repack, dsm_config, postgres, check_subset}, destination, path, password}`. With `create: false`, empty `destination`, `path` and `password` keep the stored ones; changing destination or path wants the password | `{sha256}` | 400 field name; 404; 409 `exists` |
| `plans.delete` | `{id}` | `{}` | 404 |
| `kit` | `{id}` for a saved plan, or `{id, name, destination, path, password}` for one not saved yet | `{filename, text}` | 404 |

**DSM calls the page makes** (DSM 7.2.2. From the design's spike results: `login.cgi`, `PasswordConfirm`, which
calls want the confirmation token, `run` and `delete`. Measured from a root shell on 2026-12-01: `list` v3, `get`
v4 and the `create` parameters. Recorded by Task 9: the exact `login.cgi` reply and the File Station shapes):
`GET /webman/login.cgi` → `{"SynoToken": …}`; `SYNO.Core.User.PasswordConfirm` `auth` v2 `{password}` →
`{SynoConfirmPWToken}`; `SYNO.Core.TaskScheduler.Root` `create` and `set` v4 (`set` adds `id`) with `name`,
`owner: "root"`, `enable`, `type: "script"`, `schedule`, `extra: {script, notify_enable, notify_if_error,
notify_mail}`, `SynoConfirmPWToken` → `{id}`; `SYNO.Core.TaskScheduler` `list` v3 → `{tasks: [{id, name, owner,
real_owner, type, enable, action: "Run: <script>", next_trigger_time: "2026-12-03 03:00", can_run, can_edit,
can_delete}]}`, `get` v4 `{id}` → `{id, name, owner, type, enable, action, schedule, extra}`, `run` and `delete` v2
`{tasks: [{id, real_owner: "root"}]}`; `SYNO.FileStation.List` `list_share` and `list` v2 with
`additional: ["real_path"]` (from Synology's File Station guide, not tried). A daily schedule as created:

```json
{"date_type":0,"date":"2026/12/1","week_day":"0,1,2,3,4,5,6","repeat_date":1001,"hour":3,"minute":0,
 "repeat_hour":0,"repeat_min":0,"last_work_hour":3,"monthly_week":[]}
```

As `get` returns it: the same plus `"version":4`, `"repeat_hour_store_config":[1,…,23]` and
`"repeat_min_store_config":[1,5,10,15,20,30]`.

---

# Part 2a — the API and the engine (branch `milestone-2a`)

### Task 1: API skeleton and the admin gate

**Files:**
- Create: `internal/dsmauth/dsmauth.go`, `internal/dsmauth/dsmauth_test.go`, `internal/api/api.go`,
  `internal/api/api_test.go`, `ui/api.cgi` (mode 755)
- Modify: `cmd/syno-restic/main.go`, `cmd/syno-restic/main_test.go`, `tools/check-spk.sh`

**Interfaces:**
- Produces:
  - `dsmauth.Gate{ Authenticate func() (user string, rc int); Group func() ([]byte, error) }`,
    `dsmauth.New() *Gate`, `(*Gate).Admin() (user string, err error)`, `dsmauth.ErrDenied`. `New` runs
    `/usr/syno/synoman/webman/modules/authenticate.cgi` with the inherited environment minus `CONTENT_LENGTH`
    and `CONTENT_TYPE`, with `REQUEST_METHOD=GET` and no stdin (the shape the spike measured), and reads
    `/etc/group`.
  - `api.Server{ Gate interface{ Admin() (string, error) }; Version, Var, Bin, StateDir, PackagesDir string;
    Timeout time.Duration }`, `(*Server).ServeCGI(env func(string) string, body io.Reader, w io.Writer)`,
    `api.Error{ Code int; Key, Detail string }` (an `error`), handlers of type
    `func(ctx context.Context, s *Server, params json.RawMessage) (any, error)` in one package-level map.
  - `ServeCGI` order: `REQUEST_METHOD` is `POST`, `CONTENT_TYPE` is `application/json` (parameters after `;`
    ignored), `HTTP_X_SYNO_TOKEN` non-empty, `Gate.Admin()`; only then the method name from `QUERY_STRING`
    (`^[a-z]+(\.[a-z]+)*$`, else 103), `CONTENT_LENGTH` at most 1 MiB and a JSON object (else 101), the handler.
    Output: `Status: 200 OK`, `Content-Type: application/json`, `Cache-Control: no-store`, blank line, envelope.
  - Method `status` (contract above): `engine` = the digests recorded in `<StateDir>/bin/SHA256SUMS` (written
    and verified by the root install script, Task 12), read at most 4 KiB, one `^[0-9a-f]{64}  (syno-restic|restic|rclone)$`
    line per binary; `""` for a name with no valid line, and all `""` when the file is missing, unreadable or
    larger. **No hashing at page load** (owner, 2026-12-02: hashing ~90 MB of binaries on every load is
    excessive): the manifest sits in the same root-owned 755 directory as the binaries, so whoever could change
    a binary could change the manifest too — reading it costs no trust.
  - `syno-restic api`: `Server{Gate: dsmauth.New(), Var: "/var/packages/syno-restic/var", Bin: <dir of the
    running binary>, StateDir: stateDir(readlink of /var/packages/syno-restic/target), PackagesDir:
    "/var/packages", Timeout: 60 s}`; `stateDir("/volume2/@appstore/syno-restic") == "/volume2/@syno-restic"`.
  - `ui/api.cgi`: `#!/bin/sh` + `exec /var/packages/syno-restic/target/bin/syno-restic api`.

- [ ] **Step 1: Failing tests.** `dsmauth` (table, fakes for both funcs): rc 0, user `alice\n`, group line
  `administrators:x:101:admin,alice` → `alice`; user `ali` with that line → `ErrDenied`; rc 5, rc 7, rc -1 →
  denied; rc 0 with empty user → denied; no `administrators` line → denied; `Group` error → denied.
  `api` (a gate that counts calls): `GET` → 105 and the gate not called; `POST` with `text/plain` → 105, gate not
  called; no `HTTP_X_SYNO_TOKEN` → 105, gate not called; gate denies → 105 and no handler runs; admin +
  `method=nope` → 103; `method=../x` → 103; body `[1]` → 101; `CONTENT_LENGTH` 2097152 → 101 and zero bytes read
  from the body; `status` → `success`, `user` from the gate; with `<StateDir>/bin/SHA256SUMS` holding a valid
  `restic` line, that hex for `restic` and `""` for the missing two; a malformed line (63 hex, upper case, one
  space, a path in the name) → `""`; no `SHA256SUMS` → all three `""`; a `SHA256SUMS` over 4 KiB → all three
  `""`; the engine binaries are never opened (a `restic` file whose bytes do not match the manifest's hex still
  reports the manifest's hex); a handler returning `&Error{409, "exists", ""}` → that envelope; a handler that
  panics → 500 and a well-formed response; output begins with the three headers and a blank line.
  `main`: `stateDir` for `/volume2/@appstore/syno-restic`, and an error for `/opt/x`.
- [ ] **Step 2-4:** FAIL in CI, implement, PASS. `check-spk.sh` also wants `ui/api.cgi` in `package.tgz`.
- [ ] **Step 5:** Commit.

### Task 2: Remotes

**Files:** Create `internal/remote/remote.go`, `internal/remote/drive.go`, `internal/remote/sftp.go` and their
`_test.go` files.

**Interfaces:**
- Produces:
  - `type Remote struct { Name string; Type string; Options map[string]string }` (JSON `name`, `type`, `options`)
  - `(*Remote).Validate() error` — name `^[a-z0-9](?:[a-z0-9-]{0,30}[a-z0-9])?$` (no leading or trailing `-`:
    rclone refuses those, and restic passes the name to rclone's argv) and the allowlist above
  - `(*Remote).Approved() *Remote` — a copy with only allowlisted options (what a bundle carries)
  - `(*Remote).Public() map[string]string` — `host`, `port`, `user`, `client_id`, `scope`, `team_drive` only
  - `ReadConf(path string) (*Remote, error)` — exactly one `[section]`, `key = value` lines, every key kept
    (rclone adds its own); `WriteConf(path string, r *Remote) error` — 0600, temporary file + rename, keys sorted,
    refuses a value containing `\r` or `\n`
  - `ParseDriveToken(pasted string) (token string, err error)` — errors `ErrTokenInvalid`, `ErrTokenNoRefresh`
  - `AuthorizeCommand(clientID, clientSecret, scope string) string` — `rclone authorize "drive" "<blob>"`, blob =
    `base64.RawStdEncoding` of the JSON object `{"client_id","client_secret","scope"}` (rclone's
    `configmap.Simple.Encode`: from its source, measured by Task 8)
  - `NewSFTPKey() (keyPEM, authorizedKey string, err error)` and `AuthorizedKey(keyPEM string) (string, error)` —
    Ed25519, PKCS#8 block `PRIVATE KEY`, stored on one line with each newline written as the two characters
    `\n` (what rclone's `key_pem` wants: from its docs, measured by Task 8); `ssh-ed25519 <base64> syno-restic`,
    the base64 being the wire form (length-prefixed `ssh-ed25519`, then the 32-byte key).

- [ ] **Step 1: Failing tests.** `Validate`: the bundle example's remote → ok; `type: "local"` → error; sftp with
  `ssh`, `key_file`, `known_hosts_file` or `server_command` → error naming the option; sftp with neither `pass`
  nor `key_pem` → error; `shell_type: "unix"` → error; drive with `scope: "drive.readonly"` → error; drive token
  `{"access_token":"a"}` → error; a value with a newline → error; name `My Drive` → error. `Approved` drops
  `md5sum_command` and keeps `root_folder_id`. `Public` of a drive remote has no `token` and no `client_secret`.
  `WriteConf` then `ReadConf` gives the same remote, the file is 0600; `ReadConf` keeps an unknown key; a file with
  two sections → error. Review Focus 3, `ParseDriveToken`: the bare token JSON → itself on one line; the base64
  block of `{"token":"<that JSON>","team_drive":""}` → the same token; either wrapped in lines
  `Paste the following into your remote machine --->` and `<---End paste` → the same; `eyJ0b2tlbiI6` (cut short) →
  `ErrTokenInvalid`; `hello` → `ErrTokenInvalid`; token JSON without `refresh_token` → `ErrTokenNoRefresh`.
  `AuthorizeCommand("id", "secret", "drive.file")`: the quoted blob decodes (RawStdEncoding) to exactly those
  three keys. `NewSFTPKey`: the PEM, newlines restored, parses with `x509.ParsePKCS8PrivateKey` to an
  `ed25519.PrivateKey`; `AuthorizedKey(keyPEM)` equals the returned line; its base64 decodes to 51 bytes starting
  with `\x00\x00\x00\x0bssh-ed25519`.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 3: The bundle

**Files:** Modify `internal/config/config.go`, `internal/config/config_test.go`; create
`internal/config/bundle.go`, `internal/config/bundle_test.go`, `internal/config/testdata/bundle.json` (the example
above as it is: the allowlist checks option names and shapes, not key material).

**Interfaces:**
- Consumes: `remote.Remote`, `(*Remote).Validate` (Task 2).
- Produces:
  - `config.Plan` gains `Name string` (`json:"name"`): 1-64 characters, no control characters.
  - `type Bundle struct { Version int; Plan Plan; Password string; Remote remote.Remote }` (JSON `version`,
    `plan`, `password`, `remote`), `const BundleVersion = 2`
  - `ParseBundle(data []byte) (*Bundle, error)` — strict as `Load` (unknown field, trailing data refused);
    `version` 2; the plan valid; the remote valid; password non-empty, at most 1024 bytes, no control
    characters; `plan.repository` equal to `rclone:<remote.name>:<path>` with a non-empty path of at most 255
    bytes and no control characters. Every error wraps `ErrRefused`.
  - `(*Bundle).Marshal() ([]byte, error)` — two-space indented JSON and a final newline: the bytes that get staged
  - `Digest(data []byte) string` — lower-case hex SHA-256
  - `ValidPlanID(id string) bool`
  - Plan validation also refuses, now that the input comes from a form: `prune_max_repack` not matching
    `^([0-9]+[kKmMgGtT]?)?$`; `check_subset` not matching `^([0-9]+(\.[0-9]+)?%|[0-9]+/[0-9]+|[0-9]+[kKmMgGtT])?$`;
    a source or exclude with a control character; a retention with every count 0 and `keep_all` false.
  - `Load`, `Config` and `(*Config).Plan` stay until Task 5 removes them.

- [ ] **Step 1: Failing tests** (table over the fixture, one field changed each): the fixture → ok and
  `Marshal` of the result parses back equal; Review Focus 4, `"version": 3` → refused, `"version": 1` → refused;
  unknown top-level field → refused; `password: ""` → refused; password with a newline → refused; repository
  `rclone:other:backups/nas` → refused; `/volume1/backup` → refused; `rclone:offsite:` → refused; remote
  `type: "local"` → refused; source `/etc` → refused; `name: ""` → refused; `prune_max_repack: "50G; reboot"` →
  refused; `check_subset: "5%"`, `"1/10"`, `"2G"` → ok; retention all zero → refused; `Digest([]byte("abc"))` =
  `ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad`; `ValidPlanID("../x")` false.
- [ ] **Step 2-4:** FAIL, implement, PASS (milestone 1's tests still green: its fixtures get `"name"`).
- [ ] **Step 5:** Commit.

### Task 4: restic wrapper — password in the environment, init, cat config

**Files:** Modify `internal/restic/restic.go`, `internal/restic/restic_test.go`.

**Interfaces:**
- Produces: `Restic.Password string` — when set, `RESTIC_PASSWORD=<it>` in the child's environment and no
  `--password-file` (`PasswordFile` stays until Task 5); `(*Restic).Init(ctx) error` (`init`),
  `(*Restic).CatConfig(ctx) error` (`cat config`, stdout discarded); `ErrNoRepository` (restic exit 10),
  `ErrWrongPassword` (exit 12), matched with `errors.Is`; any other failure is an error carrying the last five
  stderr lines.

- [ ] **Step 1: Failing tests** with `testdata/fake-restic`: `Password: "pw"` → the dumped environment has
  `RESTIC_PASSWORD=pw` and the arguments have no `--password-file`; `CatConfig` with `FAKE_RESTIC_EXIT=10` →
  `ErrNoRepository`, `=12` → `ErrWrongPassword`, `=1` with stderr `boom` → an error containing `boom` that is
  neither; `Init` arguments end with `init`; `Init` with exit 1 → error.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 5: The engine runs the approved bundle

**Files:**
- Create: `internal/approved/approved.go`, `internal/approved/approved_test.go`
- Modify: `internal/run/run.go`, `internal/run/run_test.go`, `internal/precheck/precheck.go`,
  `internal/precheck/precheck_test.go`, `internal/restic/restic.go` and its test (drop `PasswordFile`),
  `internal/config/config.go` and its test (drop `Load`, `Config`, `(*Config).Plan`, their fixtures),
  `cmd/syno-restic/main.go`, `cmd/syno-restic/main_test.go`

**Interfaces:**
- Consumes: `config.ParseBundle`, `config.Digest`, `config.CheckSecret`, `config.ValidPlanID`, `remote.WriteConf`,
  `Restic.Password`.
- Produces:
  - `approved.Open(etcDir, stagedDir, planID, wantSHA256 string) (b *config.Bundle, rcloneConf string, err error)`:
    1. `planID` not valid → refused before any path is built.
    2. `installed` = `<etcDir>/<id>/bundle.json`, read after `CheckSecret` when it exists.
    3. **[pin]** `wantSHA256` empty: `installed` must exist. Otherwise, when there is no `installed` or its digest
       differs: open `<stagedDir>/<id>.json` with `O_NOFOLLOW|O_NONBLOCK`, require a regular file of at most
       1 MiB, require `Digest(bytes) == wantSHA256` (the error says «the plan on disk is not the one approved in
       Task Scheduler: open syno-restic and approve it», never the content), `ParseBundle`, then write the bytes
       to `<etcDir>/<id>/bundle.json` (0600, temporary file + rename, directory 0700).
    4. Always: `ParseBundle` of the installed bytes; its plan id must be `planID`.
    5. When `<etcDir>/<id>/rclone.sha256` does not hold the installed digest: `remote.WriteConf` of the bundle's
       remote to `<etcDir>/<id>/rclone.conf`, then write the digest. Otherwise leave `rclone.conf` alone.
    Every refusal wraps `config.ErrRefused`.
  - `run.Backup|Prune|Check(ctx, env Env, planID string) int`; `Env` gains
    `Open func(planID string) (*config.Bundle, string, error)`, and `Env.Restic` is a template without `Repo`,
    `Password`, `RcloneConfig`. In `execute`: directories → `lock.Acquire` (busy: as today, nothing imported) →
    log file → `env.Open` → `CheckSecret` on `bundle.json` and `rclone.conf` → restic built from the template
    with the bundle's repository, password and that `rclone.conf` → body. A refusal from `Open` gets a run record
    and exit 2.
  - `syno-restic run backup|prune|check <plan> [--root DIR] [--staged DIR] [--sha256 HEX]`: `--root` defaults to
    `rootOf(<running binary, symlinks resolved>)`, the parent of the directory holding it, `--staged` to
    `/var/packages/syno-restic/var/plans`; `--sha256` must be 64 lower-case hex digits, else usage and exit 2.
  - `precheck.Sources`: a source under `/volumeN/@appconf`, `@appdata` or `@apphome` must exist and may be empty.

- [ ] **Step 1: Failing tests.** `approved` (temp dirs, `config.StatOwner` faked to 0; `B1`, `B2` two valid
  bundles for plan `docs`): nothing installed, staged `B1`, want `Digest(B1)` → installed file equals `B1` byte for
  byte, `rclone.conf` holds the remote, `rclone.sha256` holds the digest; Review Focus 2: installed `B1`, staged
  `B2`, want `Digest(B1)` → `B1`'s plan returned, both files untouched; installed `B1`, staged `B2`, want
  `Digest(B2)` → installed becomes `B2`, `rclone.conf` rewritten; Review Focus 5: installed `B1`, staged `B2`, want
  a third digest → refused, installed still `B1`, the error text contains none of `B2`'s password; staged is a
  symlink to a file with `B1`'s bytes, want `Digest(B1)`, nothing installed → refused; staged `B1` cut to half,
  want `Digest(B1)` → refused; staged of 1 MiB + 1 byte → refused; staged with matching digest but `"version": 3`
  → refused and nothing installed; staged valid with matching digest but plan id `photos` → refused; want empty
  with `B1` installed → ok; want empty with nothing installed → refused; `rclone.conf` edited after the import (a
  refreshed token) and `Open` again with the same digest → the edit survives; installed `bundle.json` mode 0664 →
  refused; plan id `../x` → refused and no directory created.
  `run`: milestone 1's tests adapted to `Env.Open` (a fake returning a bundle); `RESTIC_PASSWORD` in the fake's
  environment and no `--password-file`; `Open` refusing → exit 2, restic never called, a run record with the
  error; lock busy → `Open` not called. `precheck`: empty `/volume1/@apphome/app` → ok; missing → refused; empty
  share still refused. `main`: `--sha256 xyz` → 2;
  `rootOf("/volume2/@syno-restic/bin/syno-restic")` = `/volume2/@syno-restic`.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 6: Destinations and repositories in the API

**Files:** Create `internal/api/destinations.go`, `internal/api/repo.go`, their `_test.go` files,
`internal/api/testdata/fake-rclone`, `internal/api/testdata/fake-restic`.

**Interfaces:**
- Consumes: `api.Server`, `api.Error` (Task 1); Task 2's `remote` package; `Restic.Init`, `CatConfig`,
  `ErrNoRepository`, `ErrWrongPassword` (Task 4).
- Produces: the methods `destinations.list`, `.authorize`, `.save`, `.test`, `.delete`, `repo.probe`, `repo.init`
  of the contract, and for Task 7 `(*Server).remote(name string) (*remote.Remote, error)` (404 when missing) and
  `(*Server).restic(dest, path, password string) *restic.Restic`.
  - rclone runs as `<Bin>/rclone` with `RCLONE_CONFIG=<Var>/remotes/<name>.conf`; restic as `<Bin>/restic` with
    `-o rclone.program=<Bin>/rclone`, that `RCLONE_CONFIG`, cache `<Var>/cache`, repository
    `rclone:<name>:<path>`; both under `Server.Timeout` (→ 504).
  - `destinations.save`, sftp: `password` → `rclone obscure -` with the password on stdin → `pass`;
    `auth: "key"` keeps the stored `key_pem` or makes one with `NewSFTPKey`; `shell_type` always `none`. Drive:
    `token` through `ParseDriveToken`. Then `Validate`, `WriteConf`, and every bundle in `<Var>/plans` whose
    remote has this name is rewritten with the new `Approved()` copy (its id goes in `plans_changed`).
  - `destinations.test`: `rclone lsd <name>: --max-depth 1`. `repo.probe`: `CatConfig` with the given password,
    or `-` when empty → `ok`, `absent` (`ErrNoRepository`) or `locked` (`ErrWrongPassword`).

- [ ] **Step 1: Failing tests** (temp `Var`, `Bin` holding the fakes, handlers called directly): save an sftp
  destination with a password → the file has `pass = obscured:<password>` (the fake echoes its stdin with that
  prefix), the fake's argument dump holds only `obscure` and `-`, and `shell_type = none`; save with `auth: "key"`
  → `public_key` starts with `ssh-ed25519 `, saving it again without changes keeps the same key; `list` → the
  destination with `host`, `user`, `public_key` and no `pass` or `key_pem` anywhere in the JSON; save a drive
  destination with the bare token → file has the five required options; again with empty `client_secret` and
  `token` → both kept; junk token → 400 `token_invalid`; saving name `x` as drive when `x` is sftp → 409
  `type_changed`; name `My Drive` → 400 `name`; `authorize` → a command whose blob decodes to the three keys;
  `test` with the fake exiting 1 and stderr `auth failed` → 502 `remote_failed`, `detail` containing `auth failed`;
  `test` of a missing name → 404; a fake that sleeps past a 50 ms `Timeout` → 504 `timeout`; `delete` → file gone;
  `probe` with the fake restic exiting 10 → `absent`, 12 → `locked`, 0 → `ok`, and `RESTIC_PASSWORD` in its
  environment; `init` with an empty password → 400 `password`; `init` ok → the fake saw `init`.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 7: Plans, packages and the recovery kit in the API

**Files:** Create `internal/api/plans.go`, `internal/api/plans_test.go`, `internal/kit/kit.go`,
`internal/kit/kit_test.go`.

**Interfaces:**
- Consumes: `config.Bundle`, `ParseBundle`, `Marshal`, `Digest` (Task 3); `(*Server).remote` (Task 6).
- Produces: the methods `plans.list`, `plans.save`, `plans.delete`, `packages.list`, `kit`.
  - `plans.save` builds `Bundle{2, plan with repository rclone:<destination>:<path>, password,
    remote(destination).Approved()}`, runs `ParseBundle(Marshal())` on it (root's own validation: a refusal is a
    400 whose `key` is the offending field) and writes `<Var>/plans/<id>.json`; `sha256` is the digest of the
    bytes written.
  - `packages.list`: for each directory `P` in `PackagesDir` except `syno-restic`, the targets of the symlinks
    `P/etc`, `P/var`, `P/home` that match `^/volume[0-9]+/@app(conf|data|home)/[^/]+$`; packages with none are
    left out; sorted by name.
  - `kit.Text(b *config.Bundle, version string, now time.Time) string`, plain English text holding, in this
    order: a line saying to keep the file off the NAS; `Repository: <plan.repository>`; `Password: <password>`;
    between the lines `----- rclone.conf -----` and `----- end -----` the remote exactly as `WriteConf` writes
    it; and the two commands `RCLONE_CONFIG=rclone.conf restic -r <repository> snapshots` and
    `RCLONE_CONFIG=rclone.conf restic -r <repository> restore latest --target ./restored`. `filename` =
    `syno-restic-recovery-<id>.txt`.

- [ ] **Step 1: Failing tests:** `save` with `create: true` → the file parses with `ParseBundle`, is 0600, and
  `sha256` equals `Digest` of its bytes; again with `create: true` → 409 `exists`; `create: false` on a missing id
  → 404; update with empty `destination`, `path`, `password` and a new exclude → repository and password kept, the
  digest changed; update with a new `path` and no password → 400 `password`; source `/etc` → 400 `sources`;
  unknown destination → 404; `list` → the plan, `destination`, `path`, `sha256`, and neither the password nor
  `key_pem` anywhere in the JSON; Task 6's `destinations.save` on the plan's destination → `plans_changed` names
  it and its `sha256` in `list` differs; `destinations.delete` of that destination → 409 `in_use` with the id in
  `detail`; `delete` → file gone, again → 404; `packages.list` over a temp dir with `app/etc →
  /volume1/@appconf/app`, `app/home → /volume1/@apphome/app`, `other/var → /tmp/x`, `syno-restic/var → …` → one
  package `app` with those two dirs; `kit` with `{id}` alone, and with a draft (`destination` present: nothing
  is read from `plans/`) → text containing the repository, the password, `[offsite]`, `key_pem = ` and both
  commands; `kit.Text` puts the password line before the
  `rclone.conf` block.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 8: Package build and the end-to-end job

**Files:**
- Modify: `tools/build-spk.sh`, `tools/check-spk.sh`, `.github/workflows/ci.yml`, `VERSION` (`0.2.0`)
- Create: `internal/e2e/e2e_test.go` (build tag `e2e`), `tools/e2e-sshd.sh`

**Interfaces:**
- Produces:
  - `ui/engine.json` inside the package (not in the repo):
    `{"version":"<VERSION>","arch":"<dsm arch>","files":{"syno-restic":"<sha256>","restic":"…","rclone":"…"}}`,
    written by `build-spk.sh` from the binaries it packs. `check-spk.sh` recomputes the three digests from
    `package.tgz` and compares, and wants `ui/api.cgi` executable.
  - CI job `e2e` (after `test`): `tools/fetch-bins.sh amd64`, the engine built with `go build`, `tools/e2e-sshd.sh
    <dir>` (an sshd on 127.0.0.1:2222 that accepts only the keys in `<dir>/authorized_keys`, for the runner's
    user, with the sftp subsystem), a source tree at `/volume1/e2e/data` made with `sudo`, then
    `go test -tags e2e ./internal/e2e/`.

- [ ] **Step 1: The test, which fails until the job exists** (handlers called through `api.Server` with a gate
  that always allows; the engine run as `sudo <engine> run backup e2e --root <tmp> --staged <Var>/plans …`):
  1. `destinations.save` sftp with `auth: "key"` → append `public_key` to `authorized_keys` → `destinations.test`
     succeeds (this is the measure of the `key_pem` form and of the file our code writes).
  2. `repo.probe` → `absent`; `repo.init`; `probe` with the password → `ok`; with another → `locked`.
  3. `plans.save` (source `/volume1/e2e/data`, `dsm_config` and `postgres` false) → digest `D1`; the engine with
     `--sha256 D1` exits 0, `<root>/etc/e2e/bundle.json` hashes to `D1`, one record in `<root>/runs/e2e/` has a
     snapshot id.
  4. `plans.save` with one more exclude → `D2`; the engine with `--sha256 D1` exits 0 and the installed digest is
     still `D1`; with `--sha256 D2` exits 0 and it is `D2`.
  5. A byte appended to the staged file and the installed bundle removed → the engine with `--sha256 D2` exits 2.
  6. `rclone authorize drive <blob from AuthorizeCommand("e2e-client","e2e-secret","drive.file")>
     --auth-no-open-browser` started in the background: the `http://127.0.0.1:53682/auth?state=…` link it prints,
     fetched without following redirects, answers with a `Location` holding `client_id=e2e-client` and
     `drive.file`; then the process is killed.
- [ ] **Step 2:** CI: `e2e` red for the missing pieces, then green; `package` green with the new checks.
- [ ] **Step 3:** If step 1.1 shows rclone refusing the PKCS#8 key: write the OpenSSH `openssh-key-v1` form by
  hand in `internal/remote/sftp.go` (still stdlib), same interface, and say so in the report. If 1.6 shows another
  redirect shape, report it with the output: the blob form is an assumption until this step passes.
- [ ] **Step 4:** Commit.

### Task 9: On the NAS — the gate with a real non-admin, and what the page needs to know

Manual, by the controller. Nothing here writes to the state dir or starts a backup: record
`ls -la --time-style=full-iso <state dir>/bin` before step 1 and after step 9; it must not change.

- [ ] **Step 1:** Install the `spk-amd64` artifact of 2a's head: `ssh root@<nas> 'cat > /tmp/syno-restic.spk' <
  file`, then `synopkg install /tmp/syno-restic.spk`.
- [ ] **Step 2:** With the two temporary users (question 2), log each in from the dev machine:
  `curl -c <jar> -d 'api=SYNO.API.Auth&version=6&method=login&account=…&passwd=…&format=cookie&enable_syno_token=yes'
  https://<nas>:5001/webapi/entry.cgi` → cookie jar and `synotoken`.
- [ ] **Step 3 (review 6):** `touch /tmp/mark` on the NAS, then `api.cgi?method=status`, expecting: (a) no cookie
  → 105; (b) admin cookie, no `X-SYNO-TOKEN` → 105; (c) admin cookie, wrong token → 105; (d) plain user's cookie
  and its own valid token → 105; (e) admin cookie and token, `GET` → 105; (f) admin cookie and token, `POST`
  with `Content-Type: text/plain` → 105; (g) admin cookie and token, `POST` JSON → success, `user` = the admin,
  `state_dir` on the package's volume. After (a)-(f): `find /var/packages/syno-restic/var/ -newer /tmp/mark`
  prints nothing.
- [ ] **Step 4:** As the admin: `destinations.save` (sftp, key) → `ls -ln` of `var/remotes/` shows the package
  user's uid, mode 600, directory 700; `destinations.list` has no `key_pem`; `destinations.delete`.
  `packages.list`: every `dirs` entry passes `test -d` as root.
- [ ] **Step 5:** File Station shapes, as root: `synowebapi --exec api=SYNO.FileStation.List method=list_share
  version=2 additional='["real_path"]'`, and `method=list version=2 folder_path='"/<a share>"' filetype='"dir"'
  additional='["real_path"]'`. Save both as `test/fixtures/dsm/shares.json` and `dirs.json` with share and folder
  names replaced by `docs`, `photo`, `2026`.
- [ ] **Step 6:** `curl -b <jar> https://<nas>:5001/webman/login.cgi` with the admin's session and with no cookie
  → `test/fixtures/dsm/login.json` (token replaced by `TOKEN`) and `login-nosession.json`.
- [ ] **Step 7:** One-off root tasks, from the root shell (`synowebapi --exec api=SYNO.Core.TaskScheduler.Root
  method=create version=4 name='"syno-restic: recon"' owner='"root"' enable=false type='"script"'` with the daily
  schedule of the contract and `extra` without notification): task A with the two-line script
  `/bin/touch /tmp/sr-recon-1` + `/bin/touch /tmp/sr-recon-2`; task B with a single line of 160 characters
  (`/bin/true #` padded). Record: does `list` v3 show B's `action` whole after `Run: `? Does `run` v2 start the
  disabled task A, and do both files appear? Then `delete` v2 both and remove the files.
- [ ] **Step 8:** Write `docs/dsm-api.md`: the calls of «DSM calls the page makes» with these measurements, field
  names and shapes only. If step 7 disagrees with a default, write the ruling there: `action` cut short → the page
  reads each root script task with `get`; a disabled task cannot be run → one-off tasks are created enabled, on
  one weekday at the current hour minus one, and deleted right after; a multi-line script refused → lines joined
  with ` && `.
- [ ] **Step 9:** `synopkg uninstall syno-restic`; delete the temporary users unless Task 18 runs the same day.
- [ ] **Step 10:** Append «Milestone 2 measurements» to the design's spike results (the seven cases of step 3, the
  CSRF option left untouched and why, step 7's answers). Commit with the fixtures; merge 2a.

---

# Part 2b — the interface (branch `milestone-2b`)

### Task 10: Interface foundations — tests in CI, the two clients, strings

**Files:**
- Create: `package.json`, `ui/lib/dsm.js`, `ui/lib/api.js`, `ui/lib/i18n.js`, `test/dsm.test.mjs`,
  `test/api.test.mjs`, `test/i18n.test.mjs`, `test/fixtures/dsm/tasks-list.json`, `test/fixtures/dsm/task-get.json`
- Modify: `.github/workflows/ci.yml` (job `test`: `node --version`, `node --test test/`), `tools/ci-test.sh` (its
  filter also keeps `^not ok` and `^# (pass|fail)` lines)

**Interfaces:**
- Consumes: `docs/dsm-api.md` and Task 9's fixtures; the two contracts above.
- Produces:
  - `createDsm({fetch}) → dsm` and `DsmError` (`code`): `start()` (reads `SynoToken` from `/webman/login.cgi`;
    `DsmError(119)` when there is none), `token()`, `call(api, method, version, params)` (POST `/webapi/entry.cgi`,
    form body, values JSON-encoded, `X-SYNO-TOKEN`, `credentials: "same-origin"`; on 105, 106, 107 or 119 it
    runs `start()` once and repeats the call once), `confirmPassword(password) →
    confirmToken`, `planTasks() → [{id, name, enable, nextRun, script}]` (root tasks of type `script`; `script` =
    `action` without `Run: `), `getTask(id) → {id, name, enable, schedule, script, notify: {enable, mail,
    onlyOnError}}`, `createTask(spec, confirmToken) → id`, `setTask(id, spec, confirmToken)`, `runTask(id)`,
    `deleteTask(id)`, `listShares() → [{name, path}]` (`path` = `real_path`), `listDirs(virtualPath) →
    [{name, virtual, path}]`. `spec` = `{name, enable, schedule, script, notify}`.
  - `createApi({fetch, token, renew}) → {call(method, params = {})}` and `ApiError` (`code`, `key`, `detail`): on
    105 it awaits `renew()` once and repeats the call once.
  - `ui/lib/i18n.js` as the sibling project dsmagnet has it: `STRINGS = {en, it}`, `t(key, vars)`, `setLang`,
    `pickLang(languages)`.
  - Fixtures: `tasks-list.json` = three tasks in the measured shape: id 6 `syno-restic docs`, root, script,
    `action` `Run: /volume1/@syno-restic/bin/syno-restic run backup docs --sha256 ` + 64 × `a`; id 1 a root task
    of type `custom`; id 8 a script owned by `admin`. `task-get.json` = task 6 with the contract's schedule as
    `get` returns it and `extra` `{notify_enable: true, notify_if_error: true, notify_mail: "admin@example.com",
    script: <that command>}`.

- [ ] **Step 1: Failing tests.** `dsm`: `start()` then any call sends `X-SYNO-TOKEN: TOKEN`; `start()` on
  `login-nosession.json` → `DsmError` 119; `call` JSON-encodes values (`owner=%22root%22`) and leaves `api`,
  `method`, `version` plain; `confirmPassword("pw")` posts `SYNO.Core.User.PasswordConfirm`, `auth`, version 2 and
  returns `SynoConfirmPWToken`; `createTask` posts `SYNO.Core.TaskScheduler.Root`, `create`, 4 with `type="script"`,
  `owner="root"`, `extra` holding `script`, `notify_enable`, `notify_if_error`, `notify_mail`, and
  `SynoConfirmPWToken`; `setTask(6, …)` the same with `method=set` and `id=6`; `runTask(6)` and `deleteTask(6)`
  post version 2 with `tasks=[{"id":6,"real_owner":"root"}]`; `{success:false,error:{code:152}}` → `DsmError`
  152, after one request; Review Focus 1: a reply 119, then `login.json`, then success → the data, three requests,
  the last with the new token; 119 and then `login-nosession.json` → `DsmError` 119; `planTasks()` on the
  fixture → only task 6, `script` without the prefix, `nextRun` `2026-12-03 03:00`;
  `getTask` on the fixture → `notify` `{enable: true, mail: "admin@example.com", onlyOnError: true}`;
  `listShares()` and `listDirs("/docs")` on Task 9's fixtures → real paths starting with `/volume`.
  `api`: a call is a POST to `api.cgi?method=plans.list` with `Content-Type: application/json`, the token header
  and the parameters as body; an error envelope → `ApiError` with `code`, `key`, `detail`; HTTP 500 → `ApiError`
  code 0; Review Focus 1: first reply 105, `renew` resolves, second reply success → the data, `renew` called
  once, the second request carries the new token; 105 twice → `ApiError` 105 after exactly two requests.
  `i18n`: every key of `en` is in `it` and back; `t("x {n}", {n: 2})` fills the variable.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 11: Tasks, schedules and the approval flow

**Files:** Create `ui/lib/tasks.js`, `ui/lib/schedule.js`, `ui/lib/approve.js`, `test/tasks.test.mjs`,
`test/schedule.test.mjs`, `test/approve.test.mjs`.

**Interfaces:**
- Consumes: `dsm` (Task 10).
- Produces:
  - `taskName(plan) → "syno-restic " + plan.id` (DSM's own task editor refuses a colon in a task name)
  - `backupCommand(stateDir, planId, sha256) → string`, throwing unless `stateDir` matches
    `^/volume[0-9]+/@syno-restic$`, `planId` `^[a-z0-9-]{1,32}$`, `sha256` `^[0-9a-f]{64}$`
  - `parseCommand(script) → {planId, sha256} | null` — the trimmed script must be one line matching
    `^/volume[0-9]+/@syno-restic/bin/syno-restic run backup ([a-z0-9-]{1,32})( --sha256 ([0-9a-f]{64}))?$`;
    `sha256` is `null` without the flag
  - `matchPlans(plans, tasks) → Map(planId → {task, duplicates, state})`, `plans` from `plans.list`, `tasks` from
    `planTasks()`: `state` is `"unscheduled"` (no task), `"approved"` (the task's digest equals the plan's
    `sha256`), else `"pending"` **[pin]**; `task` is the lowest id, the others go in `duplicates`
  - schedule model `{kind: "weekly", days: [0-6, 0 = Sunday], hour, minute}` or `{kind: "custom", raw}`;
    `fromTask(schedule) → model` (weekly when `date_type` is 0 and `repeat_hour` and `repeat_min` are 0);
    `toTask(model, now) → schedule` (weekly: the contract's shape with `date` = `now` as `Y/n/j` and
    `last_work_hour` = `hour`; custom: `raw` unchanged); `describe(model, t) → string`; `idleSchedule(now)` (the
    daily shape at 00:00, for one-off tasks)
  - `approve({dsm, stateDir, plan, task, schedule, notify, askPassword, now}) → "approved" | "cancelled"` with
    `plan` = `{id, name, sha256}`, `task` = the matched task or `null`, `schedule` = a model (sent as
    `toTask(schedule, now)`), `askPassword() → Promise<string | null>`
  - `runOnce({dsm, name, script, askPassword, done, now, sleep, timeoutMs = 120000}) → "done" | "timeout" |
    "cancelled"`: confirm, create a task with `enable: false`, `idleSchedule`, no notification; `runTask`; await
    `done()` every 2 s; delete the task in a `finally`.

- [ ] **Step 1: Failing tests.** `tasks`: `backupCommand("/volume1/@syno-restic", "docs", "a"×64)` is the
  fixture's script; it throws for `/tmp/x`, for `Docs`, for a 63-character digest; `parseCommand` of that script →
  `{planId: "docs", sha256: "a"×64}`; without `--sha256` → `sha256: null`; with `; rm -rf /` appended → `null`;
  with a second line → `null`; `/volume2/…` accepted; `matchPlans`: a plan whose `sha256` is `a`×64 and the fixture
  task → `approved`; Review Focus 2: the same with `sha256` `b`×64 → `pending`; a task without the flag →
  `pending`; no task → `unscheduled`; tasks 6 and 9 for one plan → `task.id` 6 and `duplicates` `[9]`; a task for
  an unknown plan is ignored. `schedule`: `fromTask` of `task-get.json`'s schedule → `{kind: "weekly", days:
  [0,1,2,3,4,5,6], hour: 3, minute: 0}`; `toTask` of that with `now` = 1 December 2026 deep-equals the contract's
  created shape; a schedule with `repeat_hour: 2` → `custom`, and `toTask` of it returns the same object;
  `describe` → `Every day at 03:00` and, for days `[1,3]` at 22:05, `Mon, Wed at 22:05`. `approve` (a fake `dsm`
  that records calls): no task → `confirmPassword`, then `createTask` whose spec has `taskName`, the command with
  the plan's digest, `enable: true`; with a task → `setTask` on its id; Review Focus 2: `askPassword` resolving
  `null` → `"cancelled"` and no call at all; `confirmPassword` rejecting → the error propagates, nothing created;
  two approvals in a row ask the password twice (review 9). `runOnce` (fake `sleep`): `done` true on the third poll
  → `"done"` and `deleteTask` called; never true → `"timeout"` and `deleteTask` called; `runTask` rejecting →
  the error propagates and `deleteTask` was still called; cancelled → no call.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 12: Page shell, preview server, engine approval

**Files:**
- Create: `ui/app.js`, `ui/app.css`, `ui/lib/engine.js`, `test/engine.test.mjs`, `tools/preview.mjs`,
  `test/fixtures/preview/{dsm,api,engine}.json`
- Modify: `ui/index.html`, `ui/lib/i18n.js`, `tools/check-spk.sh` (wants `ui/app.js`, `ui/app.css`, `ui/lib/`),
  `.github/workflows/ci.yml` (job `e2e`: the two scripts run as root)

**Interfaces:**
- Consumes: `createDsm`, `createApi`, `t` (Task 10); `runOnce` (Task 11); `status`; `engine.json` (Task 8).
- Produces:
  - `isCurrent(engine, status) → boolean` (all three digests of `engine.files` equal `status.engine`'s);
    `engineState(engine, status) → "missing" | "outdated" | "current"` (`missing` = all three empty)
  - `installScript(engine, stateDir) → string`, exactly this with the values filled in, throwing unless
    `stateDir` matches `^/volume[0-9]+/@syno-restic$` and each digest `^[0-9a-f]{64}$`:

    ```sh
    #!/bin/sh
    set -eu
    PATH=/sbin:/bin:/usr/sbin:/usr/bin
    umask 022
    root='<stateDir>'
    src=/var/packages/syno-restic/target/bin
    mkdir -p "$root"
    chown root:root "$root"
    chmod 711 "$root"
    rm -rf "$root/bin.new"
    mkdir "$root/bin.new"
    for f in syno-restic restic rclone; do
      if [ ! -f "$src/$f" ] || [ -L "$src/$f" ]; then exit 1; fi
      cp "$src/$f" "$root/bin.new/$f"
    done
    chown -R root:root "$root/bin.new"
    chmod 755 "$root/bin.new" "$root/bin.new"/*
    cd "$root/bin.new"
    cat > SHA256SUMS <<'EOF'
    <sha256>  syno-restic
    <sha256>  restic
    <sha256>  rclone
    EOF
    chmod 644 SHA256SUMS
    sha256sum -c SHA256SUMS || { cd /; rm -rf "$root/bin.new"; exit 1; }
    cd "$root"
    rm -rf bin.old
    if [ -d bin ]; then mv bin bin.old; fi
    mv bin.new bin
    rm -rf bin.old
    ```
  - `removeScript(stateDir) → string`: the first three lines above, then `rm -rf '<stateDir>'`; same check.
  - The page: `dsm = createDsm({fetch})`, `api = createApi({fetch, token: dsm.token, renew: dsm.start})`;
    `ctx = {api, dsm, t, status, engine, stateDir, engineCurrent, askPassword, refresh}` handed to the views;
    `askPassword() → Promise<string | null>` (a dialog with one password field,
    `autocomplete="current-password"`; `null` on cancel); views mount into `<section id="plans">`,
    `<section id="destinations">`, `<section id="maintenance">`.
  - Start: `dsm.start()` fails → the text «Open syno-restic from DSM's main menu, logged in as an administrator»
    and nothing else; `status` answers 105 → «Local administrators only»; else fetch `engine.json` and show the
    engine banner unless `current`. The banner's button opens a dialog with the package version, the three
    digests, a link to `https://github.com/vjt/syno-restic/releases`, the script in a `<details>`, then
    `runOnce` with `done` = `status` says current. On `timeout` the script stays on screen with «run it as root
    to see why».
  - `node tools/preview.mjs [port]` (default 8765): serves `ui/` at `/webman/3rdparty/syno-restic/`, answers
    `/webman/login.cgi`, `/webapi/entry.cgi` (by `api` + `method`) and `api.cgi` (by `method`) from the three
    fixture files, and `engine.json` from the third. Not packaged.

- [ ] **Step 1: Failing tests** (`engine`): `isCurrent` true for equal digests, false when one differs or is
  empty (Review Focus 4: an upgraded package's `engine.json` against the old engine's `status`); `engineState`
  for the three cases; `installScript` contains the three `<digest>  <name>` lines in that order and the quoted
  state dir; it throws for `/volume1/@syno-restic; reboot`, for `/`, for a digest of 63 characters or with an
  upper-case letter; `removeScript("/volume1/@syno-restic")` ends with `rm -rf '/volume1/@syno-restic'` and throws
  for `/volume1`.
- [ ] **Step 2:** FAIL, implement, PASS.
- [ ] **Step 3: The scripts as root, in CI** (job `e2e`): with `sudo`, a fake `/var/packages/syno-restic/target/bin`
  holding three small files; `installScript` printed by `node` with their real digests, run with `sudo sh` →
  `/volume1/@syno-restic/bin/` holds the three files, root-owned, 755, the directory 711, no `bin.new`; the same
  script with one digest changed → exit 1, `bin/` unchanged, no `bin.new`; with the fake `restic` replaced by a
  symlink to another file → exit 1, `bin/` unchanged; `removeScript` → the directory is gone.
- [ ] **Step 4: Preview** (controller): `node tools/preview.mjs`, open the page: with the fixture's `status`
  the banner says the engine needs approval; the dialog shows digests and script; cancelling the password leaves
  no dialog open; with `engine.json` equal to `status` no banner; with `login.cgi` answering without a token only
  the «open from DSM» text shows. `node --check` on every file under `ui/`.
- [ ] **Step 5:** Commit.

### Task 13: Destinations view and the Drive guide

**Files:** Create `ui/views/destinations.js`, `docs/google-drive.md`; modify `ui/app.js`, `ui/lib/i18n.js`,
`test/fixtures/preview/api.json`.

**Interfaces:**
- Consumes: `ctx` (Task 12); `destinations.*`.
- Produces: `mountDestinations(el, ctx)`. A list (name, type, the public options, the plans using it) with Test and
  Delete; «Add Google Drive»: name, client ID, client secret, scope (`drive.file` «only what this client
  created» / `drive` «everything: needed to open a repository another client created»), shared drive ID
  (optional), a link to the guide, a button that shows `destinations.authorize`'s command in a `<pre>` (with Copy
  when `isSecureContext`), a textarea for what rclone printed, Save → `destinations.save` then `destinations.test`.
  «Add SFTP»: name, host, port (22), user, password or «a key made here»; after Save with a key the public line is
  shown with «add this line to ~/.ssh/authorized_keys on the server», then Test. Error keys map to strings:
  `token_invalid`, `token_no_refresh` («Google gave no refresh token: run the command again and grant the
  access it asks for»), `remote_failed` (with `detail`), `restic_failed` (with `detail`: restic's stderr,
  from `repo.probe`/`repo.init`), `timeout`, `in_use`, `type_changed`.
  When `plans_changed` is not empty: «these plans now wait for approval: …» **[pin]**.
- `docs/google-drive.md`, in this order: create a Google Cloud project; enable the Google Drive API; consent
  screen «External» and **published to «In production»** (in «Testing» Google expires the refresh token after
  seven days and the backups stop); create an OAuth client ID of type «Desktop app»; the two scopes and when
  `drive` is needed; run the command the interface shows on any computer with a browser and rclone, paste back
  what it prints; Drive's 750 GB a day upload limit and the plan's upload limit.

- [ ] **Step 1:** Implement; strings in both languages (the parity test of Task 10 holds).
- [ ] **Step 2: Preview** (controller): the list renders the fixture's two destinations; both forms open, the
  authorize command appears, an API error from the fixture shows its text next to the form and the fields keep
  their values; no secret field is ever pre-filled. `node --check` on changed files; CI green.
- [ ] **Step 3:** Commit.

### Task 14: The plan model

**Files:** Create `ui/lib/plan.js`, `test/plan.test.mjs`.

**Interfaces:**
- Consumes: the `plans.save` contract; schedule model (Task 11).
- Produces:
  - `slug(name) → id` (lower-case, runs of anything outside `[a-z0-9]` → `-`, trimmed, 32 at most, `plan` when
    empty); `newPassword(randomBytes) → string` (32 characters of `A-Za-z0-9`, bytes ≥ 248 discarded so no value
    is favoured; `randomBytes(n) → Uint8Array`)
  - draft: `{id, name, destination, path, password, repoState, kit, sources, packages: {mode: "none" | "all" |
    "some", chosen}, dsmConfig, postgres, excludes (text, one pattern a line), retention: {keepAll, daily, weekly,
    monthly, yearly}, uploadLimitKiB, pruneMaxRepack, schedule, notify: {enable, mail, onlyOnError}}`
  - `emptyDraft(now) → draft` (retention 7/4/12/0, `pruneMaxRepack` `50G`, daily at 03:00, notify on errors only,
    `repoState: "unknown"`, `kit: false`)
  - `packageSources(packages, mode, chosen) → [path]` — `all`: the distinct parents of every `dirs` entry
    (`/volume1/@appconf`, …); `some`: the `dirs` of the chosen packages
  - `toSaveParams(draft, packages, isNew) → plans.save parameters` (sources = the draft's, then the package
    sources, without duplicates; excludes = non-empty trimmed lines)
  - `draftFromPlan(entry, packages, taskDetail) → draft` (the reverse; whole app dirs → `all`, per-package dirs →
    `some`; schedule and notify from the task, `emptyDraft`'s when `taskDetail` is `null`; password empty, `kit`
    true, `repoState: "ok"`)
  - `validateDraft(draft, {isNew, engineCurrent, original}) → [key]` among `err.engine`, `err.name`, `err.id`,
    `err.destination`, `err.path`, `err.repo` (`repoState` not `ok`), `err.password`, `err.kit`, `err.sources`,
    `err.retention`, `err.email`. `err.kit`: a new plan, or one whose destination, path or password differ from
    `original`, needs `kit` true. `err.engine` when `engineCurrent` is false.

- [ ] **Step 1: Failing tests:** `slug("My Photos 2026!")` = `my-photos-2026`, `slug("***")` = `plan`, a
  40-character name → 32; `newPassword` with a fake generator: 32 characters, all in the alphabet, a byte 250 in
  the stream is skipped; `emptyDraft` passes `validateDraft` only once name, destination, path, password,
  `repoState: "ok"`, `kit` and a source are set; Review Focus 4: `engineCurrent: false` → `err.engine` first;
  new plan with `kit: false` → `err.kit`; an edit that changes only an exclude with `kit: false` → no `err.kit`;
  an edit that changes `path` → `err.kit`; retention all zero and not `keepAll` → `err.retention`; notify
  enabled with mail `x` → `err.email`; `packageSources` for `all` over two packages on `/volume1` → the three
  parents, once each; `some` with one chosen → its dirs; `toSaveParams` then `draftFromPlan` of the result gives
  back the draft's sources, package mode, excludes and retention; `toSaveParams` with `isNew` false and an
  untouched repository sends empty `destination`, `path`, `password`.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 15: The plan wizard

**Files:** Create `ui/views/wizard.js`; modify `ui/app.js`, `ui/lib/i18n.js`, `test/fixtures/preview/*.json`.

**Interfaces:**
- Consumes: `ctx`; Task 14's functions; `approve`, `matchPlans`, `fromTask`/`toTask`/`describe` (Task 11);
  `dsm.listShares`, `listDirs`, `getTask`; `repo.probe`, `repo.init`, `kit`, `packages.list`, `plans.save`.
- Produces: `openWizard(ctx, entry | null, task | null) → Promise<"saved" | "pending" | "closed">`. Five steps,
  Back and Next, Next disabled while `validateDraft` reports an error of the current step (shown as text):
  1. **Name and destination**: name; plan ID (prefilled with `slug(name)`, editable only for a new plan, with the
     hint «use the ID of an existing plan to keep its snapshots under the same retention»); destination (select;
     «add one first» when empty); folder in the destination.
  2. **Repository**: «Check» → `repo.probe`. `absent` → password field prefilled with `newPassword`, editable,
     and «Create the repository» → `repo.init`. `locked` → «a repository is there: type its password» → probe
     again. `ok` → «Download the recovery kit» (`kit` → a `Blob` saved as `filename`) sets `draft.kit`. When
     editing, the step shows the repository and «Download the recovery kit again» (`kit` with the id), and
     nothing else unless «Change repository» is pressed.
  3. **What to back up**: shared folders as checkboxes (`listShares`), «a folder inside…» (pick a share, descend
     with `listDirs`, «use this folder»), a free path field, the chosen sources as a removable list; «DSM
     configuration», «system database (PostgreSQL)»; package data: none / all packages / choose (from
     `packages.list`).
  4. **Rules**: excludes (textarea); retention (keep all, or the four counts); upload limit in KiB/s (0 = none);
     under «Advanced», the prune repack cap.
  5. **Schedule**: weekday checkboxes and a time, or, for a `custom` model, «custom schedule, set in Task
     Scheduler: kept as it is»; «email the run details» with the address and «only when it fails». Save →
     `plans.save` → `approve` → `"saved"`, or `"pending"` when the password was cancelled **[pin]**.
  A new plan's Save adopts an existing task whose command names the same plan id (`matchPlans` over
  `dsm.planTasks()`); on reaching step 5 such a task supplies the schedule and notification shown. Errors of
  `plans.save` (400 with a field key) send the wizard to that field's step.

- [ ] **Step 1:** Implement; strings in both languages.
- [ ] **Step 2: Preview** (controller): a new plan end to end against the fixtures: Next stays disabled on step 2
  until the kit was downloaded (the file's text is the fixture's); step 3 lists the fixture's shares with real
  paths and the packages; Save shows the password dialog, and cancelling it closes the wizard with the plan
  «waiting for approval» in the list; editing the fixture plan opens with its values, the schedule from the
  fixture task, and no kit demanded for a changed exclude. `node --check`; CI green.
- [ ] **Step 3:** Commit.

### Task 16: Plan list, approval of pending plans, cleanup for uninstall

**Files:** Create `ui/views/plans.js`, `spk/WIZARD_UIFILES/uninstall_uifile`; modify `ui/app.js`,
`ui/lib/i18n.js`, `tools/build-spk.sh` (the wizard directory goes in the `.spk`), `tools/check-spk.sh` (wants it,
valid JSON).

**Interfaces:**
- Consumes: `ctx`; `matchPlans`, `approve`, `runOnce`, `parseCommand` (Task 11); `removeScript`, `engineState`
  (Task 12); `openWizard` (Task 15); `plans.list`, `plans.delete`, `kit`.
- Produces:
  - `mountPlans(el, ctx)`: one row per plan — name, destination and folder, state, next run (`nextRun` of its
    task) — and the buttons: `approved` → «Run now» (`runTask`), Edit, Recovery kit, Delete; `pending` →
    «Waiting for approval» and «Approve» (`getTask` for its schedule and notification, then `approve`), Edit,
    Delete **[pin]**; `unscheduled` → «Not scheduled» and Edit (which ends in a Save that creates the task),
    Delete. `duplicates` → a warning naming the tasks. Delete: confirm, `deleteTask` for the task and its
    duplicates, then `plans.delete`; if a task cannot be deleted the plan stays. «New plan» is disabled with the
    reason while the engine is not current.
  - `mountMaintenance(el, ctx)`: «Prepare for uninstall» → a confirmation that says what goes (every scheduled
    task of syno-restic, the engine, root's copies of the plans, cache and logs; a running backup fails) → delete
    every root task whose script `parseCommand` accepts → `runOnce` with `removeScript`, `done` = `engineState` is
    `missing` → «you can uninstall the package now; DSM asks whether to keep the plans and destinations».
  - `uninstall_uifile` (format from Synology's developer guide, checked in Task 18):
    `[{"step_title": "Before you uninstall", "items": [{"desc": "Open syno-restic and use «Prepare for uninstall»
    first: it removes the scheduled tasks and the root-owned engine. Tasks left behind fail and DSM mails you."}]}]`

- [ ] **Step 1:** Implement; strings in both languages.
- [ ] **Step 2: Preview** (controller): the fixture's three plans show the three states; «Approve» on the pending
  one asks the password; «Run now» only on the approved one; a fixture with two tasks for one plan shows the
  warning; the cleanup confirmation lists what goes and cancelling changes nothing. `check-spk.sh` green in CI.
- [ ] **Step 3:** Commit.

### Task 17: README and the design's addendum

**Files:** Modify `README.md`, `docs/superpowers/specs/2026-11-30-syno-restic-design.md`, `VERSION` (`0.2.1`).

- [ ] **Step 1:** README: install (Package Center → manual install), open from the main menu, approve the engine
  (what the dialog shows, how to compare the digests with a release's `SHA256SUMS-<goarch>`), add a destination
  (link to `docs/google-drive.md`), create a plan, the recovery kit, what «waiting for approval» means, uninstall.
  A «Trust» section in plain words: what root runs and who approved it; the residual risks (the page is the
  package user's and asks the admin's password; the package user holds the repository password and the cloud
  credentials; SFTP host keys are not verified; local administrators only; DSM's CSRF protection must stay on;
  «Prepare for uninstall» was never run on a NAS with live plans, if question 4 stays at its default). The
  milestone 1 «by hand» section becomes: a bundle written by root in `etc/<id>/bundle.json` and a task without
  `--sha256`.
- [ ] **Step 2:** Design: a section «What milestone 2 changes», overriding the earlier ones as the spike's did:
  Decisions 1-13, each in a line or two, and the new «Where things live».
- [ ] **Step 3:** A fresh reader can install and reach a saved plan from the README alone (controller reads it
  against the preview). Commit.

### Task 18: On the NAS — the whole flow with a throwaway plan

Manual, by the controller, in a browser session of the temporary admin. **Only after milestone 1's Task 9, with no
run in progress.** It replaces the engine the nightly task uses: if something fails and cannot be fixed in the
session, reinstall milestone 1's engine from its tarball before leaving.

- [ ] **Step 1: Keep the nightly plan alive under the new engine.** As root, write
  `<state dir>/etc/<id>/bundle.json` (600) for the reference NAS's plan from milestone 1's `etc/config.json`, its
  password and its remote (allowlisted options only); the existing task (no `--sha256`) will run that copy.
- [ ] **Step 2:** Install the 2b artifact; uninstall it once from Package Center, keeping the data, and check the
  dialog shows Task 16's note; install again.
- [ ] **Step 3:** Open the app from DSM's menu: the banner says the engine needs approval. With a wrong password
  DSM's error is shown and `list` has no new task.
- [ ] **Step 4:** As the package user (`su -s /bin/sh syno-restic -c …`), keep a copy of
  `/var/packages/syno-restic/target/bin/restic` and append a byte to it; approve → failure reported,
  `<state dir>/bin` unchanged, no `bin.new`, no one-off task left in `list`. Put the copy back the same way.
- [ ] **Step 5:** Approve: `cd <state dir>/bin && sha256sum -c SHA256SUMS` passes and `SHA256SUMS` equals
  `engine.json`'s digests; binaries root-owned 755, `SHA256SUMS` root-owned 644, state dir 711,
  `etc/` still 700; no banner; no one-off task left.
- [ ] **Step 6:** Add an SFTP destination with a key made by the app, towards an account on a machine the
  controller controls; append the public line there; Test passes; `var/remotes/*.conf` is 600, package user.
- [ ] **Step 7:** New plan `m2-check`: a scratch folder of a share as source, a new repository in a scratch path.
  Next is disabled until the kit is downloaded; on the dev machine the kit's `rclone.conf` block and its two
  commands list the (empty) repository. Save with a daily schedule: `list` shows `syno-restic m2-check`, root,
  and the digest in its command equals `sha256sum` of `var/plans/m2-check.json`.
- [ ] **Step 8:** Run now: `cmp` of `<state dir>/etc/m2-check/bundle.json` and the staged file; a record in
  `runs/m2-check/` with a snapshot id and exit code 0.
- [ ] **Step 9 [pin]:** Edit an exclude, Save, cancel the password: the list says «waiting for approval»; the
  task's command, run by hand as root, exits 0 on the old copy. Approve, run: the installed digest is the new one.
- [ ] **Step 10 [pin]:** As the package user (`su -s /bin/sh syno-restic -c …`) append a space to the staged
  bundle; as root remove `etc/m2-check/bundle.json`; run the task: exit 2, no restic process, a run record with
  the refusal. Save and approve again from the app to recover.
- [ ] **Step 11:** In Task Scheduler set the task to repeat every two hours: the app shows «custom»; an edit of an
  exclude saved from the app leaves `get`'s schedule as it was.
- [ ] **Step 12:** Upgrade to a build with a higher `VERSION` (a branch that only bumps it): banner again, «New
  plan» and Save blocked with the reason, the task still exits 0 on the old engine; approve → current.
- [ ] **Step 13:** The plain user opens the app's URL: «Local administrators only», no data. The page left open
  past DSM's idle timeout: the next action recovers or says «session expired» with the form intact.
- [ ] **Step 14:** Delete the plan: its task and its staged bundle are gone; remove `etc/m2-check/`, the scratch
  repository and the SFTP account by hand. Record every step's outcome in issue #3.

### Task 19: On the NAS — the reference plan moves under the interface

Manual, by the controller, with the owner for step 1 (question 7). The owner's limits on the live repository hold:
no `check` or `prune` by hand.

- [ ] **Step 1:** Add the Drive destination with the owner's OAuth client: the scope the repository was created
  with (`drive.file` shows it only to the client that created it; otherwise `drive`), the shared drive ID if
  there is one, the authorize command run on the owner's computer, the result pasted; Test passes. Fallback
  without the owner: paste the existing remote's token, and write in issue #3 that the consent flow was not
  exercised.
- [ ] **Step 2:** New plan with **the ID milestone 1 used** (tags `plan:<id>`, `dumps/<id>` and the lock keep
  matching): «Check» finds the repository, the existing password opens it, no «Create»; the kit is downloaded and
  filed by the owner; sources, excludes, retention, limits and options as in milestone 1's `config.json` (app
  dirs through the free path field or «all packages»); schedule and notification as the existing task has them.
- [ ] **Step 3:** Save: the existing nightly task is adopted (same id in `list`, renamed, its command now with
  `--sha256`), no second task.
- [ ] **Step 4:** Run now, or wait for the night: exit 0; the record shows mostly unmodified files (a parent
  snapshot was found) and a duration in line with the previous nights; `sha256sum` of `etc/<id>/bundle.json`
  equals the digest in the task.
- [ ] **Step 5:** Remove milestone 1's leftovers (`etc/config.json`, `etc/rclone.conf`, `etc/<id>/password`) and
  the temporary users. Close issue #3 with the summary of Tasks 9, 18 and 19; merge 2b.
