# syno-restic

A Synology DSM 7 package that replaces Hyper Backup with [restic]: backup plans, schedule, destinations and
restores set up from its own interface, with DSM's Task Scheduler running the jobs and sending the notifications.
The repository stays a plain restic repository, readable with the restic CLI and no app.

Work in progress, built one milestone at a time: see the [design](docs/superpowers/specs/2026-11-30-syno-restic-design.md)
and the [milestones](https://github.com/vjt/syno-restic/issues). Milestone 0 is a spike on a real NAS.

[restic]: https://restic.net

## Development

The engine is a Go binary (`cmd/syno-restic`). Tests run in GitHub Actions: `tools/ci-test.sh` pushes the current
branch and waits for the run on that commit.

MIT licensed.
