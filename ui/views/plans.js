// The plans: one row per plan with its state in Task Scheduler and what it offers (Run now, Approve [pin], Edit in the
// wizard, the recovery kit, Delete); and «Prepare for uninstall», which removes what the package cannot remove by
// itself. The logic is ui/lib/plans.js's. The list is read again once a wizard or a dialog over it closes, never
// while one is open.

import { button, errorText, h, keepOpenWhileBusy, note, saveFile, sleep } from "../lib/dom.js";
import {
  approvePlan,
  deletePlan,
  deleteQuestion,
  loadPlans,
  planRow,
  prepareUninstall,
  whatGoes,
} from "../lib/plans.js";
import { REMOVE_TASK } from "../lib/tasks.js";
import { openWizard } from "./wizard.js";

const COLUMNS = ["name", "where", "state", "next"];

/**
 * Draws the section: the list, read from the API and Task Scheduler; «New plan», disabled with the reason until the
 * engine is the package's; the place for outcomes. Sets `ctx.reloadPlans`, which reads the list again.
 */
export function mountPlans(el, ctx) {
  const { api, dsm, t } = ctx;
  const list = h("div", { class: "list" }, note(t("plans.loading")));
  const report = h("div", { class: "report", role: "status" });
  const create = button(t("plans.new"), () => edit(null, null), { class: "primary", disabled: !ctx.engineCurrent });
  el.replaceChildren(
    h("h2", {}, t("plans.title")),
    list,
    report,
    h("div", { class: "buttons start" }, create, !ctx.engineCurrent && h("small", {}, t("plans.engine_first"))),
  );
  let reads = 0;
  let open = 0; // wizards and dialogs open over the list
  // A read asked while one is open is the one made when it closes.
  ctx.reloadPlans = () => {
    if (open === 0) load();
  };
  load();

  /** Reads the list again; a failure, of the reads or of drawing them, shows in its place. The latest read wins. */
  async function load() {
    const read = ++reads;
    let shown;
    try {
      const rows = await loadPlans(ctx);
      shown = rows.length > 0 ? table(rows) : note(t("plans.none"), "empty");
    } catch (err) {
      shown = note(t("plans.load_failed", { error: errorText(err) }), "error");
    }
    if (read === reads) list.replaceChildren(shown);
  }

  /** A wizard or a dialog over the list (`work`); the list is read again once it has closed. */
  async function over(work) {
    open += 1;
    try {
      return await work();
    } finally {
      open -= 1;
      load();
    }
  }

  function say(text, kind = "") {
    report.replaceChildren(...(text ? [note(text, kind)] : []));
  }

  function table(rows) {
    const heads = COLUMNS.map((col) => h("th", {}, t(`plans.col.${col}`)));
    return h("table", { class: "list" }, h("thead", {}, h("tr", {}, heads, h("th"))), h("tbody", {}, rows.map(row)));
  }

  function row({ entry, match }) {
    const shown = planRow({ entry, match }, ctx.engineCurrent);
    const handlers = {
      run: (b) => onRun(entry, match.task, b),
      approve: (b) => onApprove(entry, match.task, b),
      edit: () => edit(entry, match.task),
      kit: (b) => onKit(entry, b),
      delete: (b) => onDelete({ entry, match }, b),
    };
    const actions = shown.actions.map(({ name, label, disabled }) => {
      const reason = disabled ? t("plans.engine_first") : null;
      // Approve is what a plan waiting for it needs; Delete cannot be undone.
      const kind = { approve: "primary", delete: "danger" }[name] ?? null;
      const b = button(t(label), () => handlers[name](b), { disabled, title: reason, class: kind });
      return b;
    });
    // Each cell names its column: a narrow screen shows the row as a card, the names above the values.
    const cell = (col, attrs, ...children) => h("td", { "data-label": t(`plans.col.${col}`), ...attrs }, ...children);
    const names = shown.duplicates.join(", ");
    return h(
      "tr",
      {},
      cell("name", {}, entry.plan.name),
      cell("where", {}, h("code", {}, shown.where)),
      cell(
        "state",
        {},
        // The state's class is its key's last part (approved, pending, unscheduled, disabled): its colour.
        shown.state.map((key) => h("div", { class: `state ${key.split(".").pop()}` }, t(key))),
        shown.duplicates.length > 0 && note(t("plans.duplicates", { names }), "warn"),
      ),
      cell("next", { class: "when" }, shown.nextRun || "—"),
      h("td", { class: "actions" }, h("div", {}, actions)),
    );
  }

  /** The wizard, for a new plan or for `entry` with its task (or null); whatever it did, the list is read again. */
  async function edit(entry, task) {
    say("");
    await over(() => openWizard(ctx, entry, task));
  }

  async function onRun(entry, task, b) {
    const name = entry.plan.name;
    b.disabled = true;
    try {
      await dsm.runTask(task.id);
      say(t("plans.started", { name }));
    } catch (err) {
      say(t("plans.run_failed", { name, error: errorText(err) }), "error");
    } finally {
      b.disabled = false;
    }
  }

  /**
   * [pin] The task set to the plan's digest, with the password, once Task Scheduler shows it is still the plan's; the
   * list is read again after, whatever came of it.
   */
  async function onApprove(entry, task, b) {
    const name = entry.plan.name;
    b.disabled = true;
    say("");
    try {
      const outcome = await over(() => approvePlan(ctx, entry, task, new Date()));
      if (outcome === "approved") say(t("plans.approved", { name }));
      if (outcome === "changed") say(t("plans.approve_changed", { name }), "error");
    } catch (err) {
      say(t("plans.approve_failed", { name, error: errorText(err) }), "error");
    }
  }

  /** The stored plan's recovery kit, as the file the API names. */
  async function onKit(entry, b) {
    const name = entry.plan.name;
    b.disabled = true;
    try {
      const { filename, text } = await api.call("kit", { id: entry.plan.id });
      saveFile(el, filename, text);
      say(t("plans.kit_done", { filename }));
    } catch (err) {
      say(t("plans.kit_failed", { name, error: errorText(err) }), "error");
    } finally {
      b.disabled = false;
    }
  }

  /** Confirmed, the plan's tasks then the plan; a task that cannot be deleted keeps the plan, as the list shows. */
  async function onDelete({ entry, match }, b) {
    const name = entry.plan.name;
    const confirm = () => window.confirm(deleteQuestion({ entry, match }, t));
    b.disabled = true;
    say("");
    try {
      const outcome = await over(() => deletePlan(ctx, entry.plan.id, confirm));
      if (outcome === "deleted") say(t("plans.deleted", { name }));
    } catch (err) {
      say(t("plans.delete_failed", { name, error: errorText(err) }), "error");
    }
  }
}

/** The section «Before you uninstall»: what it is for, and «Prepare for uninstall». */
export function mountMaintenance(el, ctx) {
  const { t } = ctx;
  el.replaceChildren(
    h("h2", {}, t("cleanup.title")),
    h("p", {}, t("cleanup.intro")),
    h("div", { class: "buttons start" }, button(t("cleanup.prepare"), () => openCleanup(ctx))),
  );
}

/**
 * The cleanup's dialog: what goes, from Task Scheduler as it is now, then Remove or Cancel (Cancel changes nothing).
 * Once Remove is pressed the outcome stays on screen until Close, and the page is drawn again when it closes.
 */
function openCleanup(ctx) {
  const { t } = ctx;
  const body = h("div", {}, note(t("cleanup.reading")));
  let answer = () => {}; // resolves the confirmation
  let busy = false;
  let started = false; // Remove was pressed: something may be gone
  const close = button(t("button.cancel"), () => closeDialog());
  const remove = button(t("cleanup.remove"), () => answer(true), { class: "primary danger", hidden: true });
  const dialog = h(
    "dialog",
    { class: "cleanup" },
    h("h2", {}, t("cleanup.title")),
    body,
    h("div", { class: "buttons" }, close, remove),
  );
  // While it removes the dialog stays open: the outcome is shown here.
  const closeDialog = keepOpenWhileBusy(
    dialog,
    () => busy,
    () => {
      answer(false);
      dialog.remove();
      if (started) ctx.refresh();
    },
  );
  document.body.append(dialog);
  dialog.showModal();
  run();

  /** What goes, and Remove; true once it is pressed, false once the dialog closes. */
  async function confirm(tasks) {
    if (!dialog.open) return false;
    body.replaceChildren(
      h("p", {}, t("cleanup.goes")),
      h("ul", {}, whatGoes(tasks, ctx.stateDir, t).map((line) => h("li", {}, line))),
      note(t("cleanup.running"), "warn"),
      h("p", {}, t("cleanup.kept")),
    );
    remove.hidden = false;
    const yes = await new Promise((resolve) => {
      answer = resolve;
    });
    if (yes) removing();
    return yes;
  }

  function removing() {
    started = busy = true;
    close.disabled = remove.disabled = true;
    body.replaceChildren(note(t("cleanup.removing")));
  }

  /** The cleanup's outcome, as prepareUninstall gives it, in a line. */
  function outcomeNote(outcome) {
    if (outcome === "done") return note(t("cleanup.done"));
    if (outcome.failed) return note(t("cleanup.script_failed", { code: outcome.code, dir: ctx.stateDir }), "error");
    if (outcome === "running") return note(t("cleanup.still_running", { name: REMOVE_TASK }), "warn");
    if (outcome.blocked) return note(t("cleanup.blocked", { name: outcome.blocked }), "warn");
    return note(t(`cleanup.${outcome}`), "warn");
  }

  async function run() {
    let shown;
    try {
      const outcome = await prepareUninstall(ctx, { confirm, now: new Date(), sleep });
      if (outcome === "cancelled") return;
      shown = outcomeNote(outcome);
    } catch (err) {
      shown = note(t("cleanup.failed", { error: errorText(err) }), "error");
    }
    busy = false;
    body.replaceChildren(shown);
    remove.hidden = true;
    close.disabled = false;
    close.textContent = t("button.close");
  }
}
