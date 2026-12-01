# Milestone 0 — end-of-branch review (2026-12-01)

Fresh review of main at c924141 (all 17 commits) plus legacy-shell, read-only, by a reviewer that had not seen
the work. L = line in `docs/superpowers/specs/2026-11-30-syno-restic-design.md`. Not acted on yet: milestone 1's
plan has to fold these in.

1. **Root still consumes package-writable state.** «Where things live» (L96-108) vs spike override #2 (L339-343),
   which moves only summaries and logs. Root's restic/rclone still read `secrets/rclone.conf` (an sftp remote with
   `ssh = <cmd>` is root exec with no admin visit), write `cache/` and `run/` locks, and trust a progress file the
   package user can forge (root exits 0 forever). Root's token refresh also rewrites rclone.conf there, root-owned
   0600, unreadable by the CGI (rclone behaviour from its docs, not tried). So L285-286 is false, and milestone 1 is
   exactly this path. Fix: a root-owned state dir outside the tree for everything root reads or writes; the CGI
   gets its own conf and cache.
2. **Engine approval is circular.** L283 says digests «the release publishes»; L341 says «digests the interface
   carries», and L334 makes that win. The interface is package-writable (L284). «Copies after checking» is also a
   TOCTOU. CI publishes no digests (ci.yml:29-32). Fix: copy to a root-owned temp dir, verify the copy against
   digests in the task's own command, rename; CI emits per-file SHA-256.
3. **Milestone 1 scope never adjusted** (plan Task 7 step 1; L220-223, L235). Engine install and plan hash both come
   from the interface, which is milestone 2. As written, milestone 1 is a root task running `target/bin/syno-restic`
   on a package-writable config.json. Fix: define milestone 1's manual root install and a `--sha256` argument (hash
   the bytes parsed).
4. **The probe would ship in milestone 1's package**: ui/api.cgi:3, cmd/syno-restic/api.go:61-86, main.go:19. No
   refusal path (override #1 claims error 105; the plan's `dsmauth.Check` and its two tests were never written),
   unbounded pre-auth `sleep=N`, `admin` computed even when `auth_rc != 0` (api.go:74-78).
   spk/scripts/start-stop-status:3 appends to lifecycle.log on every status poll. Fix: delete before milestone 1;
   milestone 2 reintroduces deny-by-default with tests.
5. **tools/fetch-bins.sh:16 fails open.** Measured: with one of the two names present in the sums file,
   `sha256sum -c` exits 0. Bump one version, forget its digest, that binary ships unverified. Fix: require a line
   per file.
6. **Admin gate never tried on a non-admin** (L330), yet adopted (L337-338, L350); plan Task 5 step 3 and Task 6
   step 2 skipped. It is the only barrier between any DSM user and `restic dump`. DSM's CSRF option off: unmeasured.
   Fix: test with a throwaway non-admin.
7. **Uninstall (L170-172) contradicts override #2**: the root-owned engine survives, leftover tasks keep succeeding,
   nobody is mailed. After an upgrade, tasks run engine N-1 on config from UI N. Fix: version the config; add engine
   removal to the cleanup action.
8. **Self-backup**: `var/` is `/volume1/@appdata/syno-restic` (L275) and plans back up `@appdata` in place
   (L129-130). Fix: always exclude the package's own dirs.
9. **Token lifetime** («lasts minutes», L344) rests on two points: seconds OK, 8 minutes fails. Keep «ask on every
   save».
10. **Closure unrecorded**: probe uninstall, leftover tasks, the temporary admin's deletion (plan Task 7 step 2).
11. **Going public**: no secrets found by a pattern scan of all refs, but main's history (b2e1ab1, d1a366f, 119e1fb)
    and legacy-shell carry the reference NAS's hostname, ssh target, rclone remote name and share list. Fix:
    publish a fresh squashed repo, do not flip visibility.

Clean: CI workflow, build-spk.sh, check-spk.sh; green on all 10 CI runs; committed digests match upstream SHA256SUMS.
