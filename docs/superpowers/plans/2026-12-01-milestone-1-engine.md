# Milestone 1: engine and package — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `syno-restic run backup|prune|check <plan>`, run as root by Task Scheduler from a root-owned copy of the
engine, driven by a hand-written `config.json` pinned by its SHA-256; the reference NAS moves to it from the shell
version.

**Architecture:** One Go binary, stdlib only. Everything root reads or writes lives in a root-owned state dir
outside the package tree (`/volume1/@syno-restic`, 700): engine copy, config, secrets, cache, locks, progress,
staging, run summaries, logs. The package still ships the binaries (milestone 4 runs read-only restic as the
package user) but root never executes them: the engine is installed by hand from CI's verified tarball.
restic and rclone are driven as subprocesses; tests use fake `restic`/`synoconfbkp`/`su` scripts in `testdata/`.

**Tech Stack:** Go (version from `go.mod`), restic 0.20.0, rclone 1.76.0 (pinned in `tools/bins.sha256`), GitHub
Actions, DSM 7.2 Task Scheduler.

**Spec:** `docs/superpowers/specs/2026-11-30-syno-restic-design.md` («A backup run», «Trust», «What the spike
changes») and the review `docs/superpowers/reviews/2026-12-01-milestone-0-review.md`, whose findings 1-5, 7 and 8
this plan settles. Findings 6 and 9 belong to milestone 2 (API, plan saving); 10 was checked on the NAS
(2026-12-01: no probe package, no leftover task, no temporary admin); 11 is the publication step, not code.

## Decisions this plan takes (spec deviations, for review)

1. **State dir = root-owned, outside the package** (review 1). `--root` flag, default `/volume1/@syno-restic` (the
   path the shell version already uses on the reference NAS). Layout: `bin/` (engine), `etc/config.json`,
   `etc/<plan>/password`, `etc/rclone.conf`, `cache/`, `run/<plan>.lock`, `run/<plan>.progress`,
   `dumps/<plan>/`, `runs/<plan>/<UTC timestamp>.json`, `logs/<plan>/<UTC timestamp>.log`. Root writes nothing
   anywhere else. Handing summaries to the package user is milestone 3's job (it is the first reader).
2. **Engine install in milestone 1 is manual, as root** (review 2, 3): CI publishes
   `syno-restic-engine_<version>_<arch>.tar.gz` plus `SHA256SUMS` (one line per tarball and per file inside it);
   the admin verifies, extracts to `bin.new/`, `chown -R root:root`, then renames over `bin/`. No install script
   from the package tree. Milestone 2 automates the same steps in a root task whose command carries the digests.
3. **No config digest in milestone 1** (review 3; vjt 2026-12-01): root writes `config.json` into the root-owned
   state dir and nothing else can, so a digest pins nothing. The engine refuses a config that is not owned by uid 0
   or is group/world-writable, as the secrets. The `--sha256` pin moves to milestone 2, where the GUI (package
   user) proposes the config and the admin approves it in the task's command; to be reconsidered there.
4. **`config.json` carries `"version": 1`**; any other value is refused (review 7: engine N-1 never guesses at
   config N).
5. **Sources**: a path under a shared folder (`/volumeN/<share>/…`, share not starting with `@` or `#`) or under
   `/volumeN/@appconf`, `@appdata`, `@apphome` (package data in place, whole dir allowed, as the reference NAS
   does today). Anything else is refused. `/volume*/@app{conf,data,home}/syno-restic` is always excluded
   (review 8). Secrets files must be owned by uid 0 and not group/world-writable, else refuse (review 1).
6. **No separate «no-snapshot alarm»**: the spec's alarm only fires when no run makes progress, which is the stall
   rule (24 h) or a failed run, both already non-zero. When Task Scheduler stops running the task, none of our code
   runs; milestone 3's overview shows the last snapshot's age instead. (Less code; the gap that started the project
   was a silently suspended Hyper Backup task, which Task Scheduler's own failure mail covers.)
7. **First engine run on the reference NAS re-reads every file once**: the staging path changes
   (`dumps/` → `dumps/nas/`), so restic finds no parent snapshot. Uploads are deduplicated: cost is reading
   ~2.8 TB once, no re-upload. Accepted instead of a path-compat option.
8. **No per-repository prune lock of ours**: plans sharing a repository collide on restic's own exclusive lock;
   the losing prune is logged, the run still exits 0 on a saved snapshot, the next run prunes.

## Global Constraints

- Go stdlib only; module `github.com/vjt/syno-restic`.
- Tests run in CI (`tools/ci-test.sh`), never on the reference NAS; the dev machine has no Go.
- Exit codes of `run`: 0 = snapshot saved (also restic's 3, «some files unreadable»), or skipped because another
  run holds the lock and moved in the last 24 h; 2 = refused before any work (config, paths, secrets,
  sources, encrypted share); 1 = anything else that failed. Task Scheduler mails on non-zero.
- Every snapshot tagged `plan:<id>`; `forget` always `--host <hostname> --tag plan:<id>`.
- Always excluded: `@eaDir`, `#recycle`, `#snapshot`, `@tmp`, `/volume*/@app{conf,data,home}/syno-restic`.
- rclone env for every restic call: `RCLONE_CONFIG=<root>/etc/rclone.conf`,
  `RCLONE_DRIVE_STOP_ON_UPLOAD_LIMIT=true`; restic `-o rclone.program=<root>/bin/rclone`, `--cache-dir
  <root>/cache`, `--password-file <root>/etc/<plan>/password`.
- Process runs at nice 19 (`syscall.Setpriority`), as the shell version does (vjt 2026-12-01: the NAS stays usable).
- English everywhere in the repo (it goes public).

## Review Focus

1. **`config.json` writable by someone other than root** → refused with exit 2, restic never called. Test in
   Task 3.
2. **Encrypted share locked** (`/volume1/@docs@` exists, `/volume1/docs` not an ecryptfs mount) → exit 2, no
   snapshot. Test in Task 5.
3. **Drive's daily upload limit hit mid-backup** (rclone stops, restic exits 1) → exit 1, summary records restic's
   error, lock released, progress file left for the next run. Test in Task 7.
4. **Second run while the first upload is still going** → exit 0 if the progress file moved in the last 24 h,
   exit 1 if not. Test in Task 4 (lock) and Task 7 (exit code).
5. **restic exit 3** (unreadable files) → exit 0, then forget/prune still run, summary has the error count. Test in
   Task 7.

---

### Task 1: Remove the probe

**Files:**
- Delete: `cmd/syno-restic/api.go`, `ui/api.cgi`
- Modify: `cmd/syno-restic/main.go`, `cmd/syno-restic/main_test.go`, `ui/index.html`, `spk/scripts/start-stop-status`,
  `spk/conf/resource` (if it references the CGI)

**Interfaces:** Produces: `main.go` dispatching only `version` (and, from Task 7, `run`).

- [ ] **Step 1:** Delete the `api` subcommand, its tests and `ui/api.cgi`; `ui/index.html` becomes a static page:
  «syno-restic milestone 1: the engine is configured by hand, see the README».
- [ ] **Step 2:** `start-stop-status`: drop the lifecycle.log line (it appended on every status poll).
- [ ] **Step 3:** `grep -rn 'sleep\|probe\|lifecycle' cmd ui spk` → no hits. Push; CI green (build + `check-spk.sh`).
- [ ] **Step 4:** Commit `Remove the spike probe: no CGI ships until milestone 2`.

### Task 2: Binaries verified fail-closed; engine tarball in CI

**Files:**
- Modify: `tools/fetch-bins.sh`, `.github/workflows/ci.yml`, `tools/ci-test.sh`
- Create: `tools/engine-tarball.sh`

**Interfaces:** Produces: CI artifacts `engine-<goarch>` = `syno-restic-engine_<VERSION>_<goarch>.tar.gz` (entries
`syno-restic`, `restic`, `rclone`, mode 755) and `SHA256SUMS` (the tarball, plus `<file>` lines for the three
files). Tag pushes `v*` attach both to the GitHub release.

- [ ] **Step 1: Failing check in `tools/ci-test.sh`:** copy `tools/bins.sha256` without the rclone line into a temp
  file, run `fetch-bins.sh` with `SUMS=<that file>`; expect non-zero. (Today: exits 0, measured by the review.)
- [ ] **Step 2:** `fetch-bins.sh` takes the sums path from `SUMS` (default `tools/bins.sha256`) and requires
  exactly one matching line per downloaded file (`grep -c` = 1 for each) before `sha256sum -c`.
- [ ] **Step 3:** `tools/engine-tarball.sh <goarch>`: after `build-spk.sh`, packs `dist/` binaries into the tarball
  and writes `SHA256SUMS`; ci.yml uploads it as an artifact and, on tags, with `softprops/action-gh-release`
  (pin by commit digest, as the other actions).
- [ ] **Step 4:** CI green; download the artifact (`gh run download`), `sha256sum -c SHA256SUMS` passes.
- [ ] **Step 5:** Commit.

### Task 3: Config

**Files:**
- Create: `internal/config/config.go`, `internal/config/config_test.go`, `internal/config/testdata/*.json`

**Interfaces:**
- Produces:
  - `type Config struct { Version int; Plans []Plan }`
  - `type Plan struct { ID string; Repository string; Sources, Excludes []string; Retention Retention;
    UploadLimitKiB int; PruneMaxRepack string; DSMConfig, Postgres bool; CheckSubset string }`
    (JSON keys snake_case: `upload_limit_kib`, `prune_max_repack`, `dsm_config`, `check_subset`)
  - `type Retention struct { Daily, Weekly, Monthly, Yearly int; KeepAll bool }` (`keep_all`; a zero count means
    «not kept», `monthly: -1` means unlimited, as restic)
  - `func Load(path string) (*Config, error)` — `CheckSecret` on the file, then parse, then `Validate`
  - `func (c *Config) Plan(id string) (*Plan, error)`
  - `func CheckSecret(path string) error` — owner uid 0, mode `&0o022 == 0`; uses `var statOwner = …` so tests
    can fake the owner.
  - `var ErrRefused` — every error from this package wraps it (main maps it to exit 2).

- [ ] **Step 1: Failing tests** (table): config owned by non-root (faked `statOwner`) → refused; `version: 2` → refused;
  plan id not `[a-z0-9-]{1,32}` → refused; source `/volume1/docs/x` ok, `/volume1/@appdata` ok,
  `/volume1/@appdata/x` ok, `/etc`, `/volume1/@syno-restic`, `/volume1/#recycle/x`, `/volume1/docs/../../etc`
  (cleaned before checking) → refused; duplicate plan ids → refused; unknown JSON field → refused
  (`DisallowUnknownFields`); `CheckSecret` with owner 1000 or mode 0664 → refused, owner 0 mode 0600 → ok.
- [ ] **Step 2:** `go test ./internal/config/` → FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** PASS in CI.
- [ ] **Step 5:** Commit.

### Task 4: Plan lock and progress

**Files:** Create `internal/lock/lock.go`, `internal/lock/lock_test.go`

**Interfaces:** Produces:
- `func Acquire(runDir, plan string) (*Lock, error)` — `flock(LOCK_EX|LOCK_NB)` on `<runDir>/<plan>.lock`;
  `ErrBusy` when held.
- `func (l *Lock) Touch() error` — updates `<runDir>/<plan>.progress` mtime, at most once a minute (rate-limited
  inside).
- `func (l *Lock) Release() error`
- `func ProgressAge(runDir, plan string, now time.Time) (time.Duration, error)` — missing file = age since the lock
  file's mtime.
- `const StallAfter = 24 * time.Hour`

- [ ] **Step 1: Failing tests:** second `Acquire` in the same process via a child (`os/exec` of the test binary with
  `-test.run=TestHelperHold`) → `ErrBusy`; after `Release` → succeeds; `ProgressAge` after `Touch` < 1 s; with the
  progress file's mtime set to now-25h (`os.Chtimes`) → > `StallAfter`.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 5: Source checks

**Files:** Create `internal/precheck/precheck.go`, `internal/precheck/precheck_test.go`

**Interfaces:** Produces `func Sources(root string, paths []string, mounts io.Reader) error` — `root` prefixes every
path (tests pass a temp dir, production `/`); errors wrap `config.ErrRefused`.

- [ ] **Step 1: Failing tests:** missing source → refused; empty dir → refused («share not mounted?»);
  `/volume1/docs` with `<root>/volume1/@docs@` present and no `ecryptfs` line for `/volume1/docs` in `mounts` →
  refused naming the share; same with the line `/volume1/@docs@ /volume1/docs ecryptfs rw 0 0` → ok; plain share
  without `@<share>@` → ok.
- [ ] **Step 2-4:** FAIL, implement (encrypted = sibling `@<share>@` exists; mounted = a `/proc/mounts` line with
  that mount point and fstype `ecryptfs`), PASS.
- [ ] **Step 5:** Commit.

### Task 6: restic wrapper and staging

**Files:**
- Create: `internal/restic/restic.go`, `internal/restic/restic_test.go`, `internal/restic/testdata/fake-restic`
- Create: `internal/dumps/dumps.go`, `internal/dumps/dumps_test.go`, `internal/dumps/testdata/{fake-synoconfbkp,fake-su}`

**Interfaces:**
- Consumes: `config.Plan`.
- Produces:
  - `type Restic struct { Bin, Rclone, Repo, PasswordFile, RcloneConfig, CacheDir string; Log io.Writer }`
    (env and `-o rclone.program` per Global Constraints; stdout JSON parsed, stderr copied to `Log`)
  - `type Summary struct { SnapshotID string; FilesNew, FilesChanged, FilesUnmodified int; DataAdded, TotalBytes
    int64; Duration float64; Errors []string; ExitCode int }` (JSON keys of restic's `summary` message;
    `Errors` from `message_type: "error"` lines, `error.message` + `item`)
  - `func (r *Restic) Backup(ctx context.Context, plan *config.Plan, extra []string, onStatus func()) (*Summary, error)`
    — `backup --json --tag plan:<id> --exclude …(fixed + plan) --limit-upload <kib> <sources> <extra>`; `onStatus`
    on every `status` line; returns the summary also on exit 3; error on any other non-zero exit.
  - `func (r *Restic) Forget(ctx, plan *config.Plan, host string) error` — `forget --host --tag plan:<id>
    --keep-*` (`--keep-monthly unlimited` for -1; not called at all for `KeepAll`) `--prune
    --max-repack-size <PruneMaxRepack> --limit-upload <kib>`
  - `func (r *Restic) Prune(ctx, plan *config.Plan) error` — `prune --max-repack-size <PruneMaxRepack>
    --limit-upload <kib>` (for `run prune`)
  - `func (r *Restic) Check(ctx, subset string) error` — `check` (+ `--read-data-subset` if set)
  - `func Stage(ctx context.Context, dir string, plan *config.Plan, t Tools) error` with `type Tools struct {
    Synoconfbkp, Su, PackagesDir string }` — writes `dsm-config.dss` (export to `.tmp.dss`, rename: synoconfbkp
    refuses to overwrite, measured 2026-12-01), `postgres.sql` (`su -s /bin/sh postgres -c pg_dumpall`, tmp +
    rename), `packages.txt` (names in `PackagesDir`); each only if the plan asks; stale files removed first.
- [ ] **Step 1: Failing tests:** fake-restic prints canned JSON lines chosen by `FAKE_RESTIC_SCRIPT` and exits with
  `FAKE_RESTIC_EXIT`, and dumps its argv and env to `FAKE_RESTIC_ARGS`; assert: argv contains `--tag plan:p1`, every
  fixed exclude, `--limit-upload 8000`; env has `RCLONE_DRIVE_STOP_ON_UPLOAD_LIMIT=true`; exit 3 → summary with
  `ExitCode 3` and one error, no Go error; exit 1 → error; `onStatus` called once per status line;
  `Forget` argv for `monthly: -1` has `--keep-monthly unlimited`. Stage: existing `dsm-config.dss` is replaced
  (fake-synoconfbkp fails like the real one if the target exists); `Postgres: false` → no `postgres.sql`.
- [ ] **Step 2-4:** FAIL, implement, PASS.
- [ ] **Step 5:** Commit.

### Task 7: `run` command

**Files:**
- Create: `internal/run/run.go`, `internal/run/run_test.go`
- Modify: `cmd/syno-restic/main.go`

**Interfaces:**
- Consumes: everything above.
- Produces: `syno-restic run backup|prune|check <plan> [--root /volume1/@syno-restic]` (config at
  `<root>/etc/config.json`); `func Backup(ctx, env Env, plan *config.Plan) int` (and `Prune`, `Check`) returning the
  exit code; `type Env struct { Root, Host string; Now func() time.Time; Restic *restic.Restic; Tools dumps.Tools;
  FSRoot string; Mounts func() (io.Reader, error) }`.
- Order for backup: `CheckSecret` on password and rclone.conf → `Acquire` (busy: `ProgressAge` < `StallAfter` →
  0, else 1) → `precheck.Sources` → `Stage` into `<root>/dumps/<plan>` → `Backup` with `onStatus = lock.Touch` →
  on snapshot saved `Forget` (failure logged, exit stays 0) → summary JSON to `<root>/runs/<plan>/<ts>.json`
  (also on failure, with the error) → keep the newest 60 summaries and logs per plan. Log of the whole run (restic
  stderr included) to `<root>/logs/<plan>/<ts>.log`. Prune and check take the same plan lock.

- [ ] **Step 1: Failing tests** with a temp root, fake restic and fake tools: happy path → 0, one summary file with
  the snapshot id; Review Focus 3 (fake exit 1 after two status lines) → 1, summary has the error, lock file
  re-acquirable, progress file present; Review Focus 4 (lock held by a helper process, progress 1 h old → 0, 25 h
  old → 1); Review Focus 5 (exit 3 → 0 and `Forget` called, verified through `FAKE_RESTIC_ARGS`); group-writable
  `config.json` → 2 and restic never called; secret owned by non-root (faked `statOwner`) → 2; 61 old summaries →
  60 left.
- [ ] **Step 2-4:** FAIL, implement (`Setpriority(PRIO_PROCESS, 0, 19)` in main before dispatch), PASS.
- [ ] **Step 5:** Commit.

### Task 8: README — install and run by hand

**Files:** Modify `README.md`

- [ ] **Step 1:** Section «Milestone 1: running the engine by hand»: state-dir layout and modes (Decision 1), the
  install steps of Decision 2 as copy-paste commands, a `config.json` example with every field (root:root 600), the Task Scheduler
  command `/volume1/@syno-restic/bin/syno-restic run backup <plan>` (user root, «notify only on abnormal termination»), what each exit code means, and the residual risk of
  the spike section (the package's interface is package-writable).
- [ ] **Step 2:** A fresh reader can follow it: run the commands on a scratch dir on the reference NAS as root
  (install + `run check`), no edits needed.
- [ ] **Step 3:** Commit.

### Task 9: Move the reference NAS to the engine

Manual, on the NAS, as root over ssh. **Only after the shell version's first upload has finished** (a snapshot
exists and no `bin/backup` process runs): the engine replaces `bin/syno-restic`, which the running shell script
still calls for `forget`.

- [ ] **Step 1:** `restic snapshots` shows ≥ 1 snapshot by host `nas`; `ps` shows no `bin/backup`.
- [ ] **Step 2:** Write `etc/config.json` (plan `nas`: the shell's `etc/paths` as sources, `etc/exclude` as
  excludes, retention 28/52/-1, `upload_limit_kib` 8000, `prune_max_repack` `50G`, `dsm_config` and `postgres`
  true), move `etc/password` to `etc/nas/password`, keep `etc/rclone.conf`; all root:root 600.
- [ ] **Step 3:** Install the engine per README from the CI artifact of the merged commit; `bin/backup` kept as
  `legacy/backup` until Step 6.
- [ ] **Step 4:** `bin/restic tag --add plan:nas --host nas` (env as Global Constraints).
- [ ] **Step 5:** Task 6's command → the engine's, via `synowebapi --exec api=SYNO.Core.TaskScheduler.Root
  method=set version=4 id=6 …` (same schedule and notify fields as `get`); `synoschedtask --run id=6
  check_time=0`; follow `logs/nas/`; exit 0 and a summary with a new snapshot id.
- [ ] **Step 6:** Delete `legacy/`, `dumps/*.dss|sql|txt` at the top level, `log/`. Close issue #2 with the summary
  of Step 5.
