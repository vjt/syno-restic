// The plan list's logic, apart from its page (ui/views/plans.js): each plan with its task and what its row shows and
// offers, the approval of a plan waiting for it [pin], the deletion of a plan with its tasks, and the cleanup before
// the package is uninstalled. Task Scheduler is read again before anything is deleted: its ids are reused.

import { approve, runOnce } from "./approve.js";
import { engineState, removeScript } from "./engine.js";
import { fromTask } from "./schedule.js";
import { REMOVE_TASK, findTask, matchPlans, oneOffTask, parseCommand, readPlanTasks } from "./tasks.js";

// What a row offers, by its state: [action, its button's text].
const ACTIONS = {
  approved: [
    ["run", "plans.run"],
    ["edit", "button.edit"],
    ["kit", "plans.kit"],
    ["delete", "button.delete"],
  ],
  pending: [
    ["approve", "plans.approve"],
    ["edit", "button.edit"],
    ["delete", "button.delete"],
  ],
  unscheduled: [
    ["edit", "button.edit"],
    ["delete", "button.delete"],
  ],
};

/**
 * Each plan of plans.list as `{entry, match}`, match being matchPlans's `{task, duplicates, state}` over the tasks
 * readPlanTasks reads: listed, then each one's script read again with get (Task 11).
 */
export async function loadPlans({ api, dsm }) {
  const [{ plans = [] }, tasks] = await Promise.all([api.call("plans.list"), readPlanTasks(dsm)]);
  const matches = matchPlans(plans, tasks);
  return plans.map((entry) => ({ entry, match: matches.get(entry.plan.id) }));
}

/**
 * What a plan's row shows: `where` (destination:folder); `state`, the texts of its state, with a second one when its
 * task is disabled in Task Scheduler (approve keeps that flag); `nextRun`, empty without a task that runs;
 * `duplicates`, the names of the other tasks that run the plan; `actions` [{name, label, disabled}], Approve
 * disabled until the engine is the package's (`engineCurrent`), as Save is.
 */
export function planRow({ entry, match }, engineCurrent) {
  const { task, duplicates, state } = match;
  const disabled = task?.enable === false;
  return {
    where: `${entry.destination}:${entry.path}`,
    state: disabled ? [`plans.state.${state}`, "plans.state.disabled"] : [`plans.state.${state}`],
    nextRun: task && !disabled ? (task.nextRun ?? "") : "",
    duplicates: duplicates.map((other) => other.name),
    actions: ACTIONS[state].map(([name, label]) => ({
      name,
      label,
      disabled: name === "approve" && engineCurrent !== true,
    })),
  };
}

/** The ids of a plan's task and of the others that run it, as matchPlans gives them. */
export function taskIds({ task, duplicates }) {
  return task ? [task.id, ...duplicates.map((other) => other.id)] : [];
}

/**
 * Delete's question for a plan's row: with the tasks Delete takes too, by name, when the plan has any (its task and
 * the others that run it); without, else.
 */
export function deleteQuestion({ entry, match }, t) {
  const name = entry.plan.name;
  const tasks = match.task ? [match.task, ...match.duplicates] : [];
  if (tasks.length === 0) return t("plans.delete_confirm", { name });
  return t("plans.delete_confirm_tasks", { name, tasks: tasks.map((task) => `«${task.name}»`).join(", ") });
}

/** The tasks the cleanup deletes: those whose script is a plan's backup command. Never a task not recognised. */
export function uninstallTasks(tasks) {
  return tasks.filter((task) => parseCommand(task.script) !== null);
}

/** What the cleanup removes, a line each: the tasks by name, the engine, root's copies of the plans. */
export function whatGoes(tasks, stateDir, t) {
  const names = tasks.map((task) => `«${task.name}»`).join(", ");
  return [
    tasks.length > 0 ? t("cleanup.tasks", { names }) : t("cleanup.tasks_none"),
    t("cleanup.engine", { dir: `${stateDir}/bin` }),
    t("cleanup.copies", { dir: stateDir }),
  ];
}

/**
 * Approves a plan waiting for it [pin]: its task (`task`, the row's) set to the command with the plan's digest, with
 * the schedule and notification getTask reads, the task's enable flag kept. "approved"; "cancelled" when the password
 * was not given; "changed", nothing written, when the task is no longer the plan's: Task Scheduler's ids are reused,
 * so the list is read again (the plan's task must still be this id) and get must read this task, its command no other
 * plan's. A task stored on two lines that lists as the plan's command is the plan's: approve makes it one line.
 */
export async function approvePlan(ctx, entry, task, now) {
  const { id } = entry.plan;
  if ((await findTask(ctx.dsm, id)).task?.id !== task.id) return "changed";
  const detail = await ctx.dsm.getTask(task.id);
  const stored = parseCommand(detail.script);
  if (detail.id !== task.id || (stored !== null && stored.planId !== id)) return "changed";
  return approve({
    dsm: ctx.dsm,
    stateDir: ctx.stateDir,
    plan: { id: entry.plan.id, name: entry.plan.name, sha256: entry.sha256 },
    task: detail,
    schedule: fromTask(detail.schedule),
    notify: detail.notify,
    askPassword: ctx.askPassword,
    now,
  });
}

/**
 * Deletes plan `id` once `confirm()` says yes ("cancelled" otherwise, nothing called): the tasks Task Scheduler lists
 * for it now, then the plan. A task that cannot be deleted throws and keeps the plan. "deleted".
 */
export async function deletePlan({ api, dsm }, id, confirm) {
  if (!(await confirm())) return "cancelled";
  for (const taskId of taskIds(await findTask(dsm, id))) await dsm.deleteTask(taskId);
  await api.call("plans.delete", { id });
  return "deleted";
}

/**
 * The cleanup before uninstalling: `confirm(tasks)` is handed the tasks that would go ("cancelled" if it says no:
 * only Task Scheduler was read); then each is deleted, and a one-off root task runs removeScript until status shows
 * no engine. Before the confirmation, `{blocked: name}` and nothing changed while a one-off task of ours is still in
 * Task Scheduler, as installEngine. Otherwise the outcome: "done"; "no_password" (the tasks gone, the password not
 * given, the engine still there); else runOnce's: `{failed: true, code}` (the script stopped with that exit code),
 * "timeout" (the state dir still there), "running" (the one-off task left in Task Scheduler, its run still going). A
 * failed call throws; what was deleted before it stays deleted. `sleep` and `clock` as runOnce's.
 */
export async function prepareUninstall(ctx, { confirm, now, sleep, clock }) {
  const { api, dsm, engine, askPassword } = ctx;
  // Built first: a state dir that cannot be removed fails before anything is read or deleted.
  const script = removeScript(ctx.stateDir);
  const listed = await dsm.planTasks();
  const other = oneOffTask(listed);
  if (other) return { blocked: other.name };
  const tasks = uninstallTasks(listed);
  if (!(await confirm(tasks))) return "cancelled";
  for (const task of tasks) await dsm.deleteTask(task.id);
  const outcome = await runOnce({
    dsm,
    name: REMOVE_TASK,
    script,
    askPassword,
    done: async () => engineState(engine, await api.call("status")) === "missing",
    now,
    sleep,
    clock,
  });
  return outcome === "cancelled" ? "no_password" : outcome;
}
