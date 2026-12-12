import { test } from "node:test";
import assert from "node:assert/strict";
import {
  PAGE,
  backups,
  duration,
  figures,
  formatBytes,
  formatDuration,
  monthKey,
  months,
  nowState,
} from "../ui/lib/history.js";
import { setLang, t } from "../ui/lib/i18n.js";

process.env.TZ = "UTC";

// A plan's history as runs.list gives it, oldest first: two Hyper Backup runs without bytes (one failed), one with,
// a run with no outcome in its log, then the engine's: a backup, a prune, a failure, a backup with unreadable files.
const RUNS = [
  { source: "hyperbackup", task: "Cloud A", op: "backup", outcome: "ok", started: "2025-10-05T03:00:00Z",
    finished: "2025-10-05T05:00:00Z", files_new: 3, files_changed: 1 },
  { source: "hyperbackup", task: "Cloud A", op: "backup", outcome: "failed", started: "2025-10-12T03:00:00Z",
    finished: "2025-10-12T03:01:00Z", error: "Failed to backup data." },
  { source: "hyperbackup", task: "Cloud A", op: "backup", outcome: "unknown", started: "2025-11-02T03:00:00Z" },
  { source: "hyperbackup", task: "Cloud A", op: "backup", outcome: "ok", started: "2026-01-04T03:00:00Z",
    finished: "2026-01-04T07:00:00Z", files_new: 9, files_changed: 0, data_added: 4000, size: 2000 * 1024 },
  { source: "restic", op: "backup", outcome: "ok", started: "2026-12-01T02:00:00Z", finished: "2026-12-01T03:00:00Z",
    snapshot: "aaaa", files_new: 5, files_changed: 2, data_added: 100, size: 5000 },
  { source: "restic", op: "prune", outcome: "ok", started: "2026-12-02T09:00:00Z", finished: "2026-12-02T09:30:00Z" },
  { source: "restic", op: "backup", outcome: "failed", started: "2026-12-03T02:00:00Z",
    finished: "2026-12-03T02:00:09Z", error: "restic backup: exit code 1" },
  { source: "restic", op: "backup", outcome: "partial", started: "2026-12-04T02:00:00Z",
    finished: "2026-12-04T04:00:00Z", snapshot: "bbbb", files_new: 1, files_changed: 0, data_added: 50, size: 5100 },
];
const NOW = new Date("2026-12-05T10:00:00Z");

test("a run's length comes from its start and end; a record with no end has none", () => {
  assert.equal(duration(RUNS[0]), 7200);
  assert.equal(duration(RUNS[2]), null);
});

test("prune and check are runs, not backups", () => {
  assert.equal(backups(RUNS).length, 7);
});

test("now: the latest backup; the latest success when it failed; the task's next run; a run going", () => {
  const task = { id: 6, enable: true, nextRun: "2026-12-06 03:00" };
  const state = nowState(RUNS, task, [{ timestamp: "1796461200", ended: false }]);
  assert.equal(state.last, RUNS[7]);
  assert.equal(state.lastSuccess, null, "a partial backup saved its snapshot");
  assert.equal(state.next, "2026-12-06 03:00");
  assert.equal(state.schedule, "ok");
  assert.equal(state.running.toISOString(), "2026-12-05T09:00:00.000Z");

  const failed = nowState(RUNS.slice(0, 7), task, [{ timestamp: "1796461200", ended: true, exitCode: 1 }]);
  assert.equal(failed.last, RUNS[6]);
  assert.equal(failed.lastSuccess, RUNS[4]);
  assert.equal(failed.running, null);

  assert.deepEqual(nowState([], null), { last: null, lastSuccess: null, running: null, next: "", schedule: "none" });
  assert.equal(nowState(RUNS, { ...task, enable: false }).schedule, "disabled");
  assert.equal(nowState(RUNS, { ...task, enable: false }).next, "");
});

test("figures: runs and failures, the typical backup, what the last 30 days added out of what is known, the size", () => {
  const f = figures(RUNS, NOW);
  assert.equal(f.total, 8);
  assert.equal(f.failed, 3, "failed, and the run with no outcome");
  assert.equal(f.imported, 4);
  assert.equal(f.since.toISOString(), "2025-10-05T03:00:00.000Z");
  // Finished backups that succeeded: 2 h, 4 h, 1 h, 2 h; the median of four is the mean of the middle two.
  assert.equal(f.typical, 7200);
  assert.equal(f.lastLength, 7200);
  assert.equal(f.added, 150);
  assert.equal(f.addedRuns, 2);
  assert.equal(f.recentRuns, 3, "the failure has no bytes and counts among the recent backups");
  assert.equal(f.size, 5100);
  assert.equal(f.sizeAt.toISOString(), "2026-12-04T02:00:00.000Z");
});

test("figures of a history without bytes or sizes say so with nulls and zeros, not invented numbers", () => {
  const f = figures(RUNS.slice(0, 3), NOW);
  assert.equal(f.added, 0);
  assert.equal(f.addedRuns, 0);
  assert.equal(f.size, null);
  assert.equal(f.sizeAt, null);
});

test("months: every month from the first run to now, gaps included; bytes only where a record has them", () => {
  const { months: all, addedFrom } = months(RUNS, NOW);
  assert.equal(all.length, 15);
  assert.equal(all[0].key, "2025-10");
  assert.equal(all.at(-1).key, "2026-12");
  assert.deepEqual(all[0], { key: "2025-10", ok: 1, failed: 1, added: null });
  assert.deepEqual(all[1], { key: "2025-11", ok: 0, failed: 1, added: null });
  assert.deepEqual(all[2], { key: "2025-12", ok: 0, failed: 0, added: null });
  assert.deepEqual(all[3], { key: "2026-01", ok: 1, failed: 0, added: 4000 });
  assert.deepEqual(all.at(-1), { key: "2026-12", ok: 2, failed: 1, added: 150 });
  assert.equal(addedFrom, "2026-01");
  assert.deepEqual(months([], NOW), { months: [], addedFrom: null });
});

test("month keys are the browser's months", () => {
  assert.equal(monthKey(new Date(2026, 0, 31)), "2026-01");
});

test("sizes in binary units, three significant digits, in the page's language, never cut inside", () => {
  assert.equal(formatBytes(512, "en"), "512\u00a0B");
  assert.equal(formatBytes(2138834560, "en"), "1.99\u00a0GiB");
  assert.equal(formatBytes(2663616193220, "en"), "2.42\u00a0TiB");
  assert.equal(formatBytes(2663616193220, "it"), "2,42\u00a0TiB");
  assert.equal(formatBytes(1024, "en"), "1\u00a0KiB");
});

test("durations: seconds, minutes, hours and minutes, days and hours, a number never apart from its unit", () => {
  setLang("en");
  assert.equal(formatDuration(42, t), "42\u00a0s");
  assert.equal(formatDuration(59.6, t), "1\u00a0min");
  assert.equal(formatDuration(25 * 60, t), "25\u00a0min");
  assert.equal(formatDuration(4249.18, t), "1\u00a0h 10\u00a0min");
  assert.equal(formatDuration(30 * 3600, t), "30\u00a0h 0\u00a0min");
  assert.equal(formatDuration(57 * 3600, t), "2\u00a0d 9\u00a0h");
  setLang("it");
  assert.equal(formatDuration(57 * 3600, t), "2\u00a0g 9\u00a0h");
  setLang("en");
});

test("the list shows a page of runs at a time", () => {
  assert.ok(PAGE > 0);
});
