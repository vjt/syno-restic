// The history: for each plan, what it is doing now (its latest backup, a run going, the next one, its snapshots), a
// few figures, its runs per month and the data they added, and the runs themselves, newest first, the engine's and
// those imported from Hyper Backup. The logic is ui/lib/history.js's. Read once when the page is drawn.

import { button, errorText, h, note } from "../lib/dom.js";
import {
  PAGE,
  duration,
  figures,
  formatBytes,
  formatCount,
  formatDay,
  formatDuration,
  formatMonth,
  formatWhen,
  months,
  nowState,
} from "../lib/history.js";
import { matchPlans } from "../lib/tasks.js";

const lang = () => document.documentElement.lang || "en";

/** Draws the section: a part per plan, each filled as its own reads come back. */
export function mountHistory(el, ctx) {
  const { api, dsm, t } = ctx;
  const body = h("div", {}, note(t("history.loading")));
  el.replaceChildren(h("h2", {}, t("history.title")), body);
  load();

  async function load() {
    const [plans, tasks] = await Promise.allSettled([api.call("plans.list"), dsm.planTasks()]);
    if (plans.status === "rejected") {
      body.replaceChildren(note(t("history.load_failed", { error: errorText(plans.reason) }), "error"));
      return;
    }
    const entries = plans.value.plans ?? [];
    if (entries.length === 0) {
      body.replaceChildren(note(t("history.no_plans"), "empty"));
      return;
    }
    // Without Task Scheduler the history still shows; the next run says why it is missing.
    const matches = tasks.status === "fulfilled" ? matchPlans(entries, tasks.value) : null;
    const taskError = tasks.status === "rejected" ? errorText(tasks.reason) : "";
    body.replaceChildren(...entries.map((entry) => planPart(ctx, entry, matches?.get(entry.plan.id).task, taskError)));
  }
}

/** One plan's part: its name, then each piece as its read comes back. */
function planPart(ctx, entry, task, taskError) {
  const { api, dsm, t } = ctx;
  const { id, name } = entry.plan;
  const now = h("dl", { class: "now" }, h("dt", {}, t("history.last")), h("dd", {}, t("history.loading")));
  const snapshots = h("dd", { role: "status" }, t("history.snapshots_reading"));
  const rest = h("div");
  const part = h(
    "article",
    { class: "history" },
    h("h3", {}, name),
    h("div", { class: "now-panel" }, now, h("dl", { class: "now" }, h("dt", {}, t("history.snapshots")), snapshots)),
    rest,
  );
  readRuns();
  readSnapshots();
  return part;

  async function readRuns() {
    let runs;
    try {
      ({ runs = [] } = await api.call("runs.list", { id }));
    } catch (err) {
      now.replaceChildren(h("dt", {}, t("history.last")), h("dd", {}, note(errorText(err), "error")));
      return;
    }
    let taskRuns = [];
    if (task) {
      try {
        taskRuns = await dsm.taskHistory(task.id);
      } catch {
        // Whether a run is going is Task Scheduler's to say: without it the panel says nothing of one.
      }
    }
    now.replaceChildren(...nowRows(t, nowState(runs, task, taskRuns), taskError));
    if (runs.length === 0) return;
    const date = new Date();
    rest.replaceChildren(figureTiles(t, figures(runs, date)), ...charts(t, months(runs, date)), runList(t, runs));
  }

  async function readSnapshots() {
    try {
      const { count, latest } = await api.call("plans.snapshots", { id });
      snapshots.replaceChildren(
        latest
          ? t("history.snapshots_latest", {
              count: formatCount(count, lang()),
              id: latest.short_id,
              when: formatWhen(new Date(latest.time), lang()),
            })
          : t("history.snapshots_none"),
      );
    } catch (err) {
      snapshots.replaceChildren(note(t("history.snapshots_failed", { error: errorText(err) }), "error"));
    }
  }
}

/** An outcome as a coloured mark with its word: the colour never says it alone. */
const outcomeMark = (t, outcome) => h("span", { class: `state ${outcome}` }, t(`history.outcome.${outcome}`));

const sourceText = (t, run) =>
  run.source === "hyperbackup" ? t("history.source.hyperbackup", { task: run.task ?? "" }) : t("history.source.restic");

/** The «now» panel's rows: the latest backup, the latest success when that one failed, a run going, the next. */
function nowRows(t, state, taskError) {
  const rows = [];
  const row = (label, ...value) => rows.push(h("dt", {}, label), h("dd", {}, ...value));
  const { last, lastSuccess, running, next, schedule } = state;
  if (last) {
    const length = duration(last);
    const when = formatWhen(new Date(last.finished ?? last.started), lang());
    row(
      t("history.last"),
      outcomeMark(t, last.outcome),
      " ",
      length === null ? when : t("history.when_took", { when, took: formatDuration(length, t) }),
      last.source === "hyperbackup" && h("small", { class: "source" }, sourceText(t, last)),
      last.error && h("small", { class: "error-text" }, last.error),
    );
  } else {
    row(t("history.last"), t("history.no_runs"));
  }
  if (lastSuccess) row(t("history.last_success"), formatWhen(new Date(lastSuccess.finished), lang()));
  if (running) row(t("history.running"), h("span", { class: "state running" }, t("history.running_since", {
    when: formatWhen(running, lang()),
  })));
  if (taskError) row(t("history.next"), note(t("history.tasks_failed", { error: taskError }), "error"));
  else row(t("history.next"), schedule === "ok" ? next || "—" : t(`history.schedule.${schedule}`));
  return rows;
}

/** The figures above the charts, a tile each. */
function figureTiles(t, f) {
  const tile = (label, value, detail) =>
    h("div", { class: "figure" }, h("span", { class: "label" }, label), h("strong", {}, value), detail && h("small", {}, detail));
  const bytes = (n) => formatBytes(n, lang());
  return h(
    "div",
    { class: "figures" },
    tile(
      t("history.fig.runs"),
      formatCount(f.total, lang()),
      t("history.fig.runs_detail", { failed: formatCount(f.failed, lang()), imported: formatCount(f.imported, lang()) }),
    ),
    tile(t("history.fig.since"), f.since ? formatDay(f.since, lang()) : "—"),
    tile(
      t("history.fig.typical"),
      f.typical === null ? "—" : formatDuration(f.typical, t),
      f.lastLength !== null && t("history.fig.typical_detail", { last: formatDuration(f.lastLength, t) }),
    ),
    tile(
      t("history.fig.added"),
      f.addedRuns > 0 ? bytes(f.added) : "—",
      t("history.fig.added_detail", { n: f.addedRuns, of: f.recentRuns }),
    ),
    tile(
      t("history.fig.size"),
      f.size === null ? "—" : bytes(f.size),
      f.sizeAt && t("history.fig.size_detail", { when: formatDay(f.sizeAt, lang()) }),
    ),
  );
}

/**
 * The two charts: backups per month (succeeded, and failed or with no outcome, stacked), and the data they added per
 * month from the first month a record says it. Bars are columns of a flex row, as tall as their share of the highest
 * month; each says its month and numbers on hover, and the list below has every run.
 */
function charts(t, { months: all, addedFrom }) {
  const out = [];
  if (all.length === 0) return out; // runs, but no backup among them: prune and check only
  const maxRuns = Math.max(...all.map((m) => m.ok + m.failed));
  out.push(
    chart({
      title: t("history.chart.runs"),
      legend: [
        ["ok", t("history.chart.ok")],
        ["failed", t("history.chart.failed")],
      ],
      top: t("history.chart.runs_top", { n: maxRuns }),
      months: all,
      label: t("history.chart.runs_label", { from: formatMonth(all[0].key, lang()), to: formatMonth(all.at(-1).key, lang()) }),
      column: (m) => ({
        title: t("history.chart.runs_bar", { month: formatMonth(m.key, lang()), ok: m.ok, failed: m.failed }),
        parts: [
          ["ok", m.ok / maxRuns],
          ["failed", m.failed / maxRuns],
        ],
      }),
    }),
  );
  if (addedFrom) {
    const shown = all.slice(all.findIndex((m) => m.key === addedFrom));
    const maxAdded = Math.max(...shown.map((m) => m.added ?? 0));
    out.push(
      chart({
        title: t("history.chart.added"),
        top: formatBytes(maxAdded, lang()),
        months: shown,
        label: t("history.chart.added_label", {
          from: formatMonth(shown[0].key, lang()),
          to: formatMonth(shown.at(-1).key, lang()),
        }),
        column: (m) => ({
          title:
            m.added === null
              ? t("history.chart.added_unknown", { month: formatMonth(m.key, lang()) })
              : t("history.chart.added_bar", { month: formatMonth(m.key, lang()), bytes: formatBytes(m.added, lang()) }),
          parts: [["added", maxAdded > 0 && m.added !== null ? m.added / maxAdded : 0]],
        }),
      }),
    );
  }
  return out;
}

function chart({ title, legend = [], top, months: shown, label, column }) {
  const bars = shown.map((m) => {
    const { title: tip, parts } = column(m);
    return h(
      "div",
      { class: "bar", title: tip },
      parts.filter(([, share]) => share > 0).map(([kind, share]) => h("span", { class: kind, style: `height: ${share * 100}%` })),
    );
  });
  return h(
    "figure",
    { class: "chart" },
    h(
      "figcaption",
      {},
      h("span", {}, title),
      legend.length > 0 &&
        h("span", { class: "legend" }, legend.map(([kind, text]) => h("span", {}, h("i", { class: kind }), text))),
    ),
    h("div", { class: "plot", role: "img", "aria-label": label }, h("span", { class: "top" }, top), h("div", { class: "bars" }, bars)),
    h("div", { class: "axis" }, h("span", {}, formatMonth(shown[0].key, lang())), h("span", {}, formatMonth(shown.at(-1).key, lang()))),
  );
}

const COLUMNS = ["when", "source", "outcome", "took", "files", "added", "size"];

/** The runs, newest first, PAGE at a time. */
function runList(t, runs) {
  const newest = [...runs].reverse();
  const tbody = h("tbody");
  const more = button("", () => show(shown + PAGE), { class: "more" });
  let shown = 0;
  const wrap = h(
    "div",
    { class: "list runs" },
    h("h4", {}, t("history.runs_title", { n: formatCount(runs.length, lang()) })),
    h("table", { class: "list runs" }, h("thead", {}, h("tr", {}, COLUMNS.map((c) => h("th", {}, t(`history.col.${c}`))))), tbody),
    h("div", { class: "buttons start" }, more),
  );
  show(PAGE);
  return wrap;

  function show(n) {
    tbody.append(...newest.slice(shown, n).map((run) => row(t, run)));
    shown = Math.min(n, newest.length);
    const left = newest.length - shown;
    more.hidden = left === 0;
    more.textContent = t("history.more", { n: Math.min(PAGE, left), left });
  }
}

function row(t, run) {
  const dash = "—";
  const bytes = (n) => (n == null ? dash : formatBytes(n, lang()));
  const length = duration(run);
  const cell = (col, attrs, ...children) => h("td", { "data-label": t(`history.col.${col}`), ...attrs }, ...children);
  const files =
    run.files_new == null && run.files_changed == null
      ? dash
      : t("history.files", {
          new: run.files_new == null ? "?" : formatCount(run.files_new, lang()),
          changed: run.files_changed == null ? "?" : formatCount(run.files_changed, lang()),
        });
  return h(
    "tr",
    {},
    cell("when", { class: "when" }, formatWhen(new Date(run.started), lang())),
    cell("source", {}, sourceText(t, run), run.op !== "backup" && h("small", {}, ` ${t(`history.op.${run.op}`)}`)),
    cell(
      "outcome",
      {},
      outcomeMark(t, run.outcome),
      run.error && h("small", { class: "error-text" }, run.error),
      run.forget_error && h("small", { class: "error-text" }, t("history.forget_failed", { error: run.forget_error })),
    ),
    cell("took", { class: "num" }, length === null ? dash : formatDuration(length, t)),
    cell("files", { class: "num" }, files),
    cell("added", { class: "num" }, bytes(run.data_added)),
    cell("size", { class: "num" }, bytes(run.size)),
  );
}
