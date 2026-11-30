# Milestone 0 (spike) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Answer, on a real DSM 7.2 NAS, the four questions the design leaves to the spike, with a minimal installable package as the probe, and write the answers into the design.

**Architecture:** A throwaway-thin Go binary (`syno-restic`) with three subcommands (`version`, `whoami`, `api`), packaged as a DSM 7 `.spk` per architecture with restic and rclone bundled, plus a one-page probe UI that, from an admin's DSM session, calls the package's API and creates, runs and deletes a root task through Task Scheduler's API. The package skeleton, the build and the CI are kept for milestone 1; the probe page and the probe API are not.

**Tech Stack:** Go (stdlib only), POSIX sh for the SPK scripts, plain HTML/JS modules for the probe page, GitHub Actions.

**Spec:** `docs/superpowers/specs/2026-11-30-syno-restic-design.md`

## Global Constraints

- DSM 7 only; reference NAS: DS216+II (platform braswell, x86_64), DSM 7.2.2-72806.
- `conf/privilege`: `{"defaults": {"run-as": "package"}}`. Never root, never `run-as: system`.
- Bundled versions pinned: restic 0.20.0 (`restic_0.20.0_linux_<arch>.bz2`), rclone v1.76.0 (`rclone-v1.76.0-linux-<arch>.zip`); the build verifies both against the releases' `SHA256SUMS` and fails on mismatch.
- Architectures: x86_64 (Go/restic `amd64`) and aarch64 (`arm64`).
- Package name `syno-restic`, display name «syno-restic», maintainer vjt, MIT.
- Tests run in CI (GitHub Actions), not on the NAS and not on the Pi. DSM behaviour is checked by hand on the reference NAS.
- No secrets, hostnames or personal data in the public repo (the current `bin/` shell version moves out of the way in Task 1).
- Mirror dsmagnet's layout and tools (`spk/`, `tools/build-spk.sh`, `tools/check-spk.sh`, `tools/ci-test.sh`, `.github/workflows/ci.yml`) unless this plan says otherwise.

## Review Focus

- The SPK installs on a model whose platform is not literally `x86_64` (braswell): DSM must accept the INFO `arch` value. Pinned by the install check in Task 4.
- A tampered or truncated download of restic/rclone: the build must fail, not ship it. Pinned by `TestVerifySHA256Mismatch` in Task 2.
- A non-admin DSM user calling the package API: must be refused. Pinned by the manual check in Task 5.
- The root task created by the probe is left behind after a failure: the probe must delete it in every path, and the findings record how to find leftovers. Pinned by the manual check in Task 6.
- Package files writable by the package user (the design's trust rule): measured in Task 4; if writable, the fix (postinst) is part of the findings, not left for later.

---

### Task 1: Repository layout and the Go binary

**Files:**
- Move: `bin/backup`, `bin/syno-restic`, `etc/*`, `deploy.sh` → `legacy/` (unchanged; nas keeps running it until milestone 1)
- Create: `go.mod` (module `github.com/vjt/syno-restic`, Go 1.27)
- Create: `cmd/syno-restic/main.go`
- Create: `internal/probe/probe.go`, `internal/probe/probe_test.go`
- Create: `LICENSE` (MIT), `.gitignore` (`dist/`, `build/`)
- Modify: `README.md` (what the project is, link to the design, «legacy/ is the shell version running today»; no hostnames)

**Interfaces:**
- Produces: `probe.Version() string` (from `-ldflags -X main.version`), `probe.WhoAmI() WhoAmI` where `type WhoAmI struct { UID, EUID, GID int; User string; Groups []int }`, `probe.ServeCGI(w io.Writer, env map[string]string) error` writing a CGI response (`Content-Type: application/json`, blank line, body `{"success":true,"data":{"version":...,"whoami":...}}`).
- CLI: `syno-restic version`, `syno-restic whoami` (JSON on stdout), `syno-restic api` (CGI: reads env, writes response to stdout). Unknown subcommand: usage on stderr, exit 2.

- [ ] **Step 1:** Write `TestServeCGIShape`: output starts with `Content-Type: application/json\r\n\r\n` and the body unmarshals to `success == true` with `data.version` equal to `Version()`.
- [ ] **Step 2:** Write `TestWhoAmIMatchesOS`: `WhoAmI().UID == os.Getuid()`, `EUID == os.Geteuid()`.
- [ ] **Step 3:** Push and run CI (`tools/ci-test.sh`, Task 3 adds it; until then `go test ./...` in the workflow): both FAIL (undefined).
- [ ] **Step 4:** Implement `internal/probe` and `cmd/syno-restic/main.go`.
- [ ] **Step 5:** CI: `go vet ./... && go test ./...` PASS.
- [ ] **Step 6:** Commit: `Go probe binary; shell version moved to legacy/`.

### Task 2: Fetch and verify restic and rclone

**Files:**
- Create: `tools/fetch-bins.sh` (args: `<goarch>` `<outdir>`; downloads the two pinned release assets and their `SHA256SUMS`, verifies, unpacks to `<outdir>/restic` and `<outdir>/rclone`, mode 755)
- Create: `tools/versions.env` (`RESTIC_VERSION=0.20.0`, `RCLONE_VERSION=v1.76.0`)
- Create: `internal/build/verify.go`, `internal/build/verify_test.go` (the checksum check, in Go so it is tested; `tools/fetch-bins.sh` calls `go run ./internal/build/cmd/verify`)
- Create: `internal/build/cmd/verify/main.go`

**Interfaces:**
- Produces: `build.VerifySHA256(file string, sums io.Reader, name string) error` — finds `name` in a `SHA256SUMS` listing, compares with the file's digest; errors: `ErrNotListed`, `ErrMismatch`.

- [ ] **Step 1:** Tests `TestVerifySHA256OK`, `TestVerifySHA256Mismatch` (one byte changed → `ErrMismatch`), `TestVerifySHA256NotListed` (→ `ErrNotListed`), with a fixture file and a hand-made sums listing.
- [ ] **Step 2:** CI: FAIL.
- [ ] **Step 3:** Implement `VerifySHA256` and the `verify` command (exit 1 with the error on stderr).
- [ ] **Step 4:** Implement `tools/fetch-bins.sh` (`set -eu`, `curl -fsSL`, release URLs `https://github.com/restic/restic/releases/download/v${RESTIC_VERSION}/…` and `https://github.com/rclone/rclone/releases/download/${RCLONE_VERSION}/…`).
- [ ] **Step 5:** CI: tests PASS; a workflow step runs `tools/fetch-bins.sh amd64 build/bin-amd64` and `arm64`, then `file` shows static ELF for each arch.
- [ ] **Step 6:** Commit: `Fetch pinned restic and rclone, verified against SHA256SUMS`.

### Task 3: SPK build, check and CI

**Files:**
- Create: `spk/INFO.in` (`package="syno-restic"`, `version="@VERSION@"`, `arch="@ARCH@"`, `os_min_ver="7.0-40000"`, `displayname="syno-restic"`, `maintainer="vjt"`, `description=…`, `dsmuidir="ui"`, `dsmappname="SYNO.SDS.SynoRestic"`), `spk/conf/privilege`, `spk/conf/resource` (`{}` for now; Task 5 adds to it), `spk/scripts/*` (copy dsmagnet's minimal set: start-stop-status exits 0, the rest exit 0)
- Create: `tools/build-spk.sh` (args `<goarch>`; builds `syno-restic` with `CGO_ENABLED=0 GOOS=linux GOARCH=<goarch>`, fetches bins, assembles `package.tgz` with `bin/{syno-restic,restic,rclone}` and `ui/`, writes `dist/syno-restic-<version>-<dsm-arch>.spk`)
- Create: `tools/check-spk.sh` (asserts the `.spk` contains INFO, `package.tgz`, conf, scripts; `package.tgz` contains the three binaries for the right ELF machine; INFO `arch` matches)
- Create: `tools/ci-test.sh` (as in dsmagnet: push, wait for the run, print the result)
- Create: `.github/workflows/ci.yml` (jobs: `test` = vet + test; `spk` matrix amd64/arm64 = build + check, upload the `.spk` as artifacts)
- Create: `VERSION` (`0.0.1`), the single source of the package version

**Interfaces:**
- Consumes: Task 1 binary, Task 2 `tools/fetch-bins.sh`.
- Produces: `dist/syno-restic-0.0.1-x86_64.spk`, `dist/syno-restic-0.0.1-aarch64.spk` as CI artifacts.

- [ ] **Step 1:** Write `tools/check-spk.sh` first and run it in CI against a missing file: FAIL.
- [ ] **Step 2:** Implement `tools/build-spk.sh`, the `spk/` files and the workflow.
- [ ] **Step 3:** CI: both matrix legs build and `check-spk.sh` PASS; artifacts attached.
- [ ] **Step 4:** Commit: `SPK build for x86_64 and aarch64, checked in CI`.

### Task 4: Install on the reference NAS and measure ownership

Manual, on the reference NAS (`ssh root@<nas>`; `scp` does not work there, pipe through `ssh … 'cat > /tmp/x.spk'`).

- [ ] **Step 1:** `/usr/syno/bin/synopkg install /tmp/syno-restic-0.0.1-x86_64.spk`. Expected: installs. If DSM rejects `arch="x86_64"`, try the platform list SynoCommunity uses for its x64 group, record which value works, fix `spk/INFO.in` and rebuild.
- [ ] **Step 2:** Record: the package user and group (`id syno-restic`), owner and mode of every file under `/var/packages/syno-restic/target/` and of `/var/packages/syno-restic/var/`, and whether the package user can write `target/bin/syno-restic` (`su -s /bin/sh syno-restic -c 'test -w …'`).
- [ ] **Step 3:** If the package user can write `target/`, find a fix in the install scripts that keeps working across upgrades (e.g. postinst cannot chown as the package user: check what user the scripts run as with `whoami` into a log) and record it. If no fix exists, record that, because it changes the design's trust rule.
- [ ] **Step 4:** Commit the findings so far to the design doc's new «Spike results» section: `Spike: install and ownership on DSM 7.2`.

### Task 5: The package's API: WebAPI or CGI

**Files:**
- Create: `spk/webapi/SYNO.SynoRestic.Info.lib` (one API, `SYNO.SynoRestic.Info`, method `get`, `authLevel: 1`, `allowUser: ["admin.local", "admin.domain", "admin.ldap"]`, pointing at `syno-restic api`)
- Modify: `spk/conf/resource` (register it, in DSM 7's `webapi` resource worker format)
- Create: `ui/cgi/api.cgi` (fallback: execs `../../bin/syno-restic api`)
- Modify: `internal/probe/probe.go`: `ServeCGI` checks the session in the fallback path by calling `/usr/syno/synoman/webman/modules/authenticate.cgi` with the request's cookies and `X-SYNO-TOKEN`, and refuses (`success:false`, error 105) unless the user is in `administrators`.

**Interfaces:**
- Produces: the probe page (Task 6) calls `GET /webapi/entry.cgi?api=SYNO.SynoRestic.Info&method=get&version=1` (WebAPI) or `GET /webman/3rdparty/syno-restic/cgi/api.cgi` (fallback). Both answer `{"success":true,"data":{"version":…,"whoami":…}}`.

- [ ] **Step 1:** Test `TestServeCGIRefusesNonAdmin`: with an injected authenticator returning user `bob`, groups `users` → `success:false`, error 105. `TestServeCGIAdmin`: groups include `administrators` → `success:true`. (The authenticator is an interface so the test does not need DSM.)
- [ ] **Step 2:** CI: FAIL; implement; CI: PASS.
- [ ] **Step 3:** Manual, NAS: install, log in to DSM as an admin, call the WebAPI URL with the session's `SynoToken`. Record: does DSM load the package's API, does it run as the package user, does a non-admin user get refused?
- [ ] **Step 4:** Same for the fallback CGI.
- [ ] **Step 5:** Record the decision (WebAPI or CGI) in «Spike results», with the evidence. Commit: `Spike: package API on DSM 7.2`.

### Task 6: Root task from the admin's session

**Files:**
- Create: `ui/index.html`, `ui/probe.js` (a single page, admin only, shown in DSM's main menu; buttons «Check API», «Create, run and delete a root task»; prints every request and response)
- Create: `ui/config` (DSM app entry, as dsmagnet's `ui/config`, `allUsers: false`)

**Interfaces:**
- Consumes: Task 5 API URL.
- The probe calls, in order: `SYNO.Core.TaskScheduler.Root` `create` (owner root, type user-defined script, command `/var/packages/syno-restic/target/bin/syno-restic whoami > /var/packages/syno-restic/var/whoami.json`, name `syno-restic: spike`, disabled schedule), `SYNO.Core.TaskScheduler` `run`, then `get_history_status_list` until it ends, then the API again to read `whoami.json`, then `delete`. Every exit path (including errors) calls `delete` when a task id exists.

- [ ] **Step 1:** Manual, NAS: open the page as admin, run the probe. Record the exact request parameters `create` needed (read them from DSM's own Task Scheduler UI requests in the browser's network panel if the first try fails), whether DSM asked for the password again (and how: an extra parameter, a separate call), the `whoami.json` result (expected `uid 0`), and that the task is gone afterwards (`SYNO.Core.TaskScheduler` `list`).
- [ ] **Step 2:** Run it as a non-admin user: expected refused by DSM.
- [ ] **Step 3:** Record in «Spike results»: the working parameter set for create/run/delete, the password behaviour, and what milestone 2 must do if `create` is refused (the hand-made task path from the design).
- [ ] **Step 4:** Commit: `Spike: root tasks from the admin session`.

### Task 7: Close the spike

- [ ] **Step 1:** Update the design: replace each spike question with its answer, adjust milestone 1's scope if an answer changes it, and list what is thrown away (probe page, `whoami`, `api` probe body).
- [ ] **Step 2:** Uninstall the probe package from the NAS (`synopkg uninstall syno-restic`), confirm no `syno-restic:` task is left in Task Scheduler.
- [ ] **Step 3:** Commit: `Spike closed: answers in the design`; close the milestone 0 issue with a link to the commit.
