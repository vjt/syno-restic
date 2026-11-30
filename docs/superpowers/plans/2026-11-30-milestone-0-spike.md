# Milestone 0 (spike) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Answer, on a real DSM 7.2 NAS, the questions the design leaves to the spike, using a minimal installable package as the probe, and write the answers into the design.

**Architecture:** Recon first (what DSM already does, read from the NAS and from DSM's own UI traffic), then a thin package: a Go binary that only reports `version`, built per architecture with restic and rclone bundled, installed on the reference NAS to measure ownership, sealing, the API path and root tasks. The skeleton, build and CI are kept for milestone 1; the probe page is not.

**Tech Stack:** Go (stdlib only), POSIX sh for SPK scripts and tools, plain HTML/JS for the probe page, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-11-30-syno-restic-design.md`

**Revised 2026-12-01** after a Fable review: recon before code, sealing and upgrades measured, the password confirmation built in, `armv8`, digests committed, probe commands that never run package-writable code as root.

## Global Constraints

- DSM 7 only; reference NAS: DS216+II (braswell, x86_64), DSM 7.2.2-72806.
- `conf/privilege`: `{"defaults": {"run-as": "package"}}`.
- restic 0.20.0 and rclone v1.76.0, verified against SHA-256 digests **committed in the repo** (`tools/bins.sha256`), with `sha256sum -c`.
- INFO `arch` values: `x86_64` and `armv8` (DSM family names; Go `amd64` / `arm64`). The armv8 package is built in CI and never installed in this milestone: record it as such.
- Package `syno-restic`, maintainer vjt, MIT. `dsmappname` and the `ui/config` key: `com.github.vjt.syno-restic`.
- Tests run in CI only. DSM behaviour is checked by hand on the reference NAS.
- Root never executes a file the package user can write and never writes into a directory the package user can write (a symlink there lets the package user aim root's write anywhere).
- The probe logs redact passwords, `SynoConfirmPWToken`, session ids and `SynoToken`. Raw logs stay out of the repo.
- Nothing nas-specific in tracked files from now on (the repo goes public later: see Task 2).

## Review Focus

- DSM resets ownership of package files on start, upgrade or repair: the seal must be measured across all of them (Task 4).
- A request with no DSM session reaches our binary: must be refused before doing anything (Task 5).
- `SynoConfirmPWToken` expiring between plan saves: what milestone 2 must do (Task 6).
- A failed probe leaves a root task behind: every exit path deletes it, and the findings say how to list leftovers (Task 6).
- Long requests (snapshot listings, downloads) cut by DSM's CGI time limit: measured (Task 5).

---

### Task 1: Recon, no code

On the reference NAS (`ssh root@<nas>`) and in DSM's web UI (browser DevTools network panel).

- [ ] **Step 1:** Third-party API registration: `grep -l webapi-desc /var/packages/*/conf/resource`; for each hit, read the `webapi-desc` block and the `.api`/`.lib` files it names. Record the descriptor format, whether any non-Synology package uses it, and whether `.lib` entries bind a `.so` (unusable from a static Go binary) or a CGI.
- [ ] **Step 2:** In DSM, as an admin, create a «user-defined script» task owned by root by hand, with the network panel open. Record every call: `SYNO.Core.User.PasswordConfirm` (method, version, parameters, the token it returns), `SYNO.Core.TaskScheduler.Root` `create` (all parameters), then `run`, `get_history_status_list`, `get_history_log`, `delete`. Redact the password and tokens. Delete the task.
- [ ] **Step 3:** How DSM launches a third-party app page: open an installed third-party app (dsmagnet) from the main menu, record the URL and parameters, and whether the page can read the DSM session's `SynoToken` (URL parameter, `GET /webman/login.cgi`, or nothing: then the app logs in itself with `SYNO.API.Auth`, as dsmagnet does).
- [ ] **Step 4:** Write the findings into a new «Spike results» section of the design. Commit: `Spike: recon of DSM's API registration, root tasks and app launch`.

### Task 2: Skeleton and CI

**Files:**
- Remove from the tracked tree: `bin/`, `etc/`, `deploy.sh` (the shell version). They move, unchanged, to the private deploy repo that already holds this host's files; nas keeps running them until milestone 1. Before the repo goes public its history is rewritten without them (milestone 1's issue).
- Create: `go.mod` (`github.com/vjt/syno-restic`, Go 1.27), `cmd/syno-restic/main.go` (`version` only; anything else: usage on stderr, exit 2), `cmd/syno-restic/main_test.go`
- Create: `VERSION` (`0.0.1`), `LICENSE` (MIT), `.gitignore` (`dist/`, `build/`)
- Create: `.github/workflows/ci.yml` (job `test`: `go vet ./...`, `go test ./...`)
- Modify: `README.md` (what the project is, link to the design; no hostnames)

- [ ] **Step 1:** `TestVersion`: running `main` with `version` prints the `-X main.version` value and exits 0; with `nope` exits 2.
- [ ] **Step 2:** Implement; CI green.
- [ ] **Step 3:** Commit: `Go skeleton and CI; shell version moved out of the public tree`.

### Task 3: SPK build

**Files:**
- Create: `tools/bins.sha256` (four lines: the restic `.bz2` and rclone `.zip` assets for amd64 and arm64, digests from the releases' `SHA256SUMS`, checked by hand once against the release page)
- Create: `tools/fetch-bins.sh <goarch> <outdir>` (downloads the two assets, `sha256sum -c` against `tools/bins.sha256`, unpacks `restic` and `rclone` into `<outdir>`, mode 755; `set -eu`)
- Create: `spk/INFO.in` (`package`, `version`, `arch`, `os_min_ver="7.0-40000"`, `displayname`, `maintainer`, `description`, `dsmuidir="ui"`, `dsmappname="com.github.vjt.syno-restic"`), `spk/conf/privilege`, `spk/conf/resource` (`{}`), `spk/scripts/*` (every lifecycle script appends `$(date) <script> $(id)` to `/var/packages/syno-restic/var/lifecycle.log`, then exits 0)
- Create: `ui/config` (key `com.github.vjt.syno-restic`, admin only, `allUsers: false`), `ui/index.html` (a stub that says «syno-restic probe»), `ui/images/` icons (reuse dsmagnet's `tools/make-icons.sh` approach)
- Create: `tools/build-spk.sh <goarch>`, `tools/check-spk.sh <spk>` (INFO present and `arch` matches the ELF machine of all three binaries; `package.tgz` holds `bin/{syno-restic,restic,rclone}` and `ui/`)
- Modify: `.github/workflows/ci.yml` (matrix amd64/arm64: build, check, upload `dist/syno-restic-<version>-<arch>.spk`)

- [ ] **Step 1:** Implement; CI builds both packages and `check-spk.sh` passes.
- [ ] **Step 2:** Commit: `SPK build for x86_64 and armv8`.

### Task 4: Install, ownership and sealing

Manual on the reference NAS (`ssh … 'cat > /tmp/x.spk' < file`: `scp` does not work there).

- [ ] **Step 1:** `synopkg install` 0.0.1 (x86_64). If DSM rejects the `arch`, record what it accepts, fix, rebuild.
- [ ] **Step 2:** Record: `id syno-restic`; owner and mode of every file **and directory** under `target/`, `var/` and the `ui/` path DSM serves; `lifecycle.log` (which user each script ran as).
- [ ] **Step 3:** Seal as root: `chown -R root:root target && chmod -R go-w target`. Check the UI page still loads and `synopkg stop/start` work. Record ownership after each of: stop/start, a reboot of the package service, an upgrade to 0.0.2 (bump `VERSION`, CI build), `synopkg repair` if offered, uninstall.
- [ ] **Step 4:** Record the verdict in «Spike results»: can root keep a sealed copy across the package's life, and how (for example: a root task re-seals after every upgrade, or the root tasks run a root-owned copy outside `target/` installed by an admin-confirmed root task). If nothing holds, say so: the design's trust section changes. Commit: `Spike: package ownership and sealing`.

### Task 5: The package's API

Following Task 1 step 1: the `webapi-desc` CGI path if third parties can use it, else a CGI under `/webman/3rdparty/syno-restic/`.

**Files:**
- Create: `ui/api.cgi` (or the `webapi-desc` files): runs `bin/syno-restic api`, which answers `{"success":true,"data":{"version":…,"user":…}}` for an admin session and `{"success":false,"error":{"code":105}}` otherwise.
- Create: `internal/dsmauth/` — `Check(env map[string]string) (user string, err error)`: runs `/usr/syno/synoman/webman/modules/authenticate.cgi` with the inherited CGI environment, then checks admin membership with DSM's own tool (`synogroup --get administrators`, which also covers domain and LDAP admins if DSM lists them there: measure).
- Modify: `cmd/syno-restic/main.go` (`api` subcommand)

- [ ] **Step 1:** Unit test the response shape only (`TestAPIRefusedShape`, `TestAPIOKShape`), with `Check` replaced by a function value.
- [ ] **Step 2:** CI green; install 0.0.3 on the NAS.
- [ ] **Step 3:** Manual, record each: no cookie; cookie without `X-SYNO-TOKEN`; non-admin user; admin. Expected: only the last succeeds. Record whether our binary runs at all for the unauthenticated requests (if DSM's WebAPI path does not stop them first, it adds nothing over CGI).
- [ ] **Step 4:** Time limit: a hidden `api?sleep=N` that streams one line per second for N seconds (removed in Task 7); record where DSM cuts it (decides CGI vs a daemon for milestone 4's browsing and downloads).
- [ ] **Step 5:** Record the decision in «Spike results». Commit: `Spike: package API on DSM 7.2`.

### Task 6: Root task from the app

**Files:**
- Modify: `ui/index.html`, create `ui/probe.js`: one button, «root task probe». It asks for the admin password, calls `SYNO.Core.User.PasswordConfirm`, then `SYNO.Core.TaskScheduler.Root` `create` with the parameters recorded in Task 1 (name `syno-restic: spike`, owner root, command `/usr/bin/id; /usr/bin/env`, no schedule), `run`, polls `get_history_status_list`, reads `get_history_log`, `delete`. A `finally` deletes the task whenever a task id exists. The page log redacts the password and tokens.

- [ ] **Step 1:** Run it as admin. Record: the history log shows `uid=0`; whether `run`, `set` and `delete` also need the confirmation token; how long the token lasts (retry `set` after 1, 5, 15 minutes); the task is gone at the end (`list`).
- [ ] **Step 2:** Run as non-admin: refused by DSM.
- [ ] **Step 3:** Record in «Spike results», including what milestone 2 must ask the admin on each plan save. Commit: `Spike: root tasks from the app`.

### Task 7: Close the spike

- [ ] **Step 1:** Update the design with every answer: rewrite «Trust» with the measured ownership and sealing, the token flow under «Scheduling», the API path, the CGI time limit, and milestone 1's adjusted scope. List what is thrown away (probe page, `api?sleep`).
- [ ] **Step 2:** Uninstall the probe from the NAS, confirm no `syno-restic:` task is left.
- [ ] **Step 3:** Commit: `Spike closed: answers in the design`; close issue #1 with a link to the commit.
