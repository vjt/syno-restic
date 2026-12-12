// The run history's logic, apart from its page (ui/views/history.js): what the «now» panel says of a plan, the
// figures above its runs, the months of its charts, and how a size, a duration and a date read. `runs` are
// runs.list's, oldest first: the engine's own and those imported from Hyper Backup, where a value a run's record does
// not have is absent, never 0.

/** How many runs the list shows at first, and how many more each «Show more» adds. */
export const PAGE = 10;

/** How many of the latest finished backups the typical duration is taken from. */
const TYPICAL_OF = 10;

const DAY_MS = 24 * 60 * 60 * 1000;

const succeeded = (run) => run.outcome === "ok" || run.outcome === "partial";

/** The run's length in seconds, or null when its record has no end. */
export function duration(run) {
  if (!run.finished) return null;
  return Math.max(0, (Date.parse(run.finished) - Date.parse(run.started)) / 1000);
}

/** The backups among `runs` (prune and check are runs of the plan too, not backups). */
export const backups = (runs) => runs.filter((run) => run.op === "backup");

/**
 * What the «now» panel shows of a plan: `last`, its latest backup (or null); `lastSuccess`, its latest backup that
 * saved a snapshot when `last` did not (else null); `running`, when Task Scheduler shows a run of its task going (a
 * Date, or null); `next`, the task's next run as Task Scheduler gives it, "" when it has none; `schedule`, "ok",
 * "disabled" or "none" (no task).
 */
export function nowState(runs, task, taskRuns = []) {
  const all = backups(runs);
  const last = all.at(-1) ?? null;
  const lastSuccess = last && !succeeded(last) ? (all.findLast(succeeded) ?? null) : null;
  const going = taskRuns[0] && !taskRuns[0].ended ? taskRuns[0] : null;
  const running = going ? new Date(Number(going.timestamp) * 1000) : null;
  let schedule = "none";
  if (task) schedule = task.enable === false ? "disabled" : "ok";
  return { last, lastSuccess, running, next: schedule === "ok" ? (task.nextRun ?? "") : "", schedule };
}

/** The median of a list of numbers, or null for none. */
function median(values) {
  if (values.length === 0) return null;
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2;
}

/**
 * The figures above the list: `total` runs, of which `failed` (failed, or no outcome in their record) and
 * `imported` from Hyper Backup; `since`, the first run's start (a Date, or null); `typical`, the median length of the
 * latest finished backups that succeeded, and `lastLength`, the latest one's; `added`, the data the backups of the last
 * 30 days added, over the `addedRuns` of them whose record says it, out of `recentRuns`; `size`, the latest size of
 * the sources a backup read, with its run's start, `sizeAt` (null, null when no record has one).
 */
export function figures(runs, now) {
  const all = backups(runs);
  const done = all.filter((run) => succeeded(run) && run.finished);
  const lengths = done.slice(-TYPICAL_OF).map(duration);
  const recent = all.filter((run) => now - Date.parse(run.started) <= 30 * DAY_MS);
  const withAdded = recent.filter((run) => run.data_added != null);
  const sized = all.findLast((run) => run.size != null);
  return {
    total: runs.length,
    failed: runs.filter((run) => !succeeded(run)).length,
    imported: runs.filter((run) => run.source === "hyperbackup").length,
    since: runs.length > 0 ? new Date(runs[0].started) : null,
    typical: median(lengths),
    lastLength: lengths.at(-1) ?? null,
    added: withAdded.reduce((sum, run) => sum + run.data_added, 0),
    addedRuns: withAdded.length,
    recentRuns: recent.length,
    size: sized?.size ?? null,
    sizeAt: sized ? new Date(sized.started) : null,
  };
}

/** "2026-11": the month of a date, in the browser's time zone. */
export function monthKey(date) {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}`;
}

/**
 * Every month from the first run's to `now`'s, gaps included: `{key, ok, failed, added}`, ok and failed counting the
 * backups started in it as figures counts them, `added` the sum of the data added by those whose record has it, null
 * when none has. `addedFrom` is the first month with a known `added` (null when none).
 */
export function months(runs, now) {
  const all = backups(runs);
  if (all.length === 0) return { months: [], addedFrom: null };
  const first = new Date(all[0].started);
  const out = [];
  const index = new Map();
  for (let y = first.getFullYear(), m = first.getMonth(); ; m++) {
    const d = new Date(y, m, 1);
    if (d > now) break;
    const key = monthKey(d);
    index.set(key, out.length);
    out.push({ key, ok: 0, failed: 0, added: null });
  }
  for (const run of all) {
    const month = out[index.get(monthKey(new Date(run.started)))];
    if (!month) continue; // a start after now: a clock set wrong
    if (succeeded(run)) month.ok += 1;
    else month.failed += 1;
    if (run.data_added != null) month.added = (month.added ?? 0) + run.data_added;
  }
  return { months: out, addedFrom: out.find((m) => m.added !== null)?.key ?? null };
}

const UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];

/** A size in bytes, binary units, three significant digits in the page's language: "2.42 TiB", "512 B" (the space
 * a no-break one: a size never wraps inside). */
export function formatBytes(bytes, lang) {
  let value = bytes;
  let unit = 0;
  while (Math.abs(value) >= 1024 && unit < UNITS.length - 1) {
    value /= 1024;
    unit += 1;
  }
  const digits = unit === 0 ? { maximumFractionDigits: 0 } : { maximumSignificantDigits: 3 };
  return `${new Intl.NumberFormat(lang, digits).format(value)}\u00a0${UNITS[unit]}`;
}

/** A length in seconds as `t` words it: days and hours, hours and minutes, minutes, or seconds. */
export function formatDuration(seconds, t) {
  const s = Math.round(seconds);
  const m = Math.floor(s / 60);
  const h = Math.floor(m / 60);
  const d = Math.floor(h / 24);
  if (d >= 2) return t("duration.dh", { d, h: h % 24 });
  if (h >= 1) return t("duration.hm", { h, m: m % 60 });
  if (m >= 1) return t("duration.m", { m });
  return t("duration.s", { s });
}

/** A date and time in the page's language and the browser's time zone. */
export function formatWhen(date, lang) {
  return new Intl.DateTimeFormat(lang, { dateStyle: "medium", timeStyle: "short" }).format(date);
}

/** A date alone. */
export function formatDay(date, lang) {
  return new Intl.DateTimeFormat(lang, { dateStyle: "medium" }).format(date);
}

/** A month key ("2026-11") as a month and year. */
export function formatMonth(key, lang) {
  const [y, m] = key.split("-").map(Number);
  return new Intl.DateTimeFormat(lang, { month: "short", year: "numeric" }).format(new Date(y, m - 1, 1));
}

/** A count with the page language's grouping: "1,036,134". */
export function formatCount(n, lang) {
  return new Intl.NumberFormat(lang).format(n);
}
