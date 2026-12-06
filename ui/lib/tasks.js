// The root tasks: their names, a plan's command, and which plan a root task runs. [pin] The command carries the
// digest of the bundle the admin approved; root imports the staged bundle only when its bytes hash to it.

const STATE_DIR = /^\/volume[0-9]+\/@syno-restic$/;
const PLAN_ID = /^[a-z0-9-]{1,32}$/;
const SHA256 = /^[0-9a-f]{64}$/;
const COMMAND =
  /^\/volume[0-9]+\/@syno-restic\/bin\/syno-restic run backup ([a-z0-9-]{1,32})( --sha256 ([0-9a-f]{64}))?$/;

// Task names stay within what DSM's own Task Scheduler editor accepts (ASCII letters, digits, `_ . -` and inner
// spaces: no colon), or the admin could not save any change to the task there. Hence the plan's id, never its name.
export const INSTALL_TASK = "syno-restic install the engine";
export const REMOVE_TASK = "syno-restic remove the engine";

export function taskName(plan) {
  return `syno-restic ${plan.id}`;
}

/**
 * The one-off task of ours among `tasks` (dsm.planTasks()'s), or null. runOnce deletes it on every path but a run
 * still going at its timeout: while it is there, a run of it may be going, and no other one-off script may start.
 */
export function oneOffTask(tasks) {
  return tasks.find((task) => task.name === INSTALL_TASK || task.name === REMOVE_TASK) ?? null;
}

/** The task's command; throws unless each value matches its pattern, since it is what root runs. */
export function backupCommand(stateDir, planId, sha256) {
  if (!STATE_DIR.test(stateDir)) throw new Error(`state dir ${JSON.stringify(stateDir)}: not /volumeN/@syno-restic`);
  if (!PLAN_ID.test(planId)) throw new Error(`plan id ${JSON.stringify(planId)}: not [a-z0-9-]{1,32}`);
  if (!SHA256.test(sha256)) throw new Error("bundle digest: not 64 lower-case hex digits");
  return `${stateDir}/bin/syno-restic run backup ${planId} --sha256 ${sha256}`;
}

/** The plan and the digest of a one-line backup command (`sha256` null without the flag); null for anything else. */
export function parseCommand(script) {
  if (typeof script !== "string") return null;
  const m = COMMAND.exec(script.trim());
  return m ? { planId: m[1], sha256: m[3] ?? null } : null;
}

/**
 * The root tasks that run a plan's backup, as `dsm.planTasks()` lists them plus `stored`: the script as `get`
 * returns it. `list` shows a newline as a space, so a two-line script can list as a plan's one-line command.
 */
export async function readPlanTasks(dsm) {
  const tasks = [];
  for (const task of await dsm.planTasks()) {
    if (!parseCommand(task.script)) continue;
    const { script } = await dsm.getTask(task.id);
    tasks.push({ ...task, stored: script });
  }
  return tasks;
}

/**
 * Each plan of `plans.list` with its task: the lowest id among the tasks whose listed script names the plan, the
 * others in `duplicates`. `state`: "unscheduled" without a task; "approved" when the task's stored script is the
 * one-line command for the plan with the plan's digest; else "pending" [pin].
 */
export function matchPlans(plans, tasks) {
  const found = new Map(plans.map((entry) => [entry.plan.id, []]));
  for (const task of tasks) found.get(parseCommand(task.script)?.planId)?.push(task);
  const out = new Map();
  for (const entry of plans) {
    const [task = null, ...duplicates] = found.get(entry.plan.id).sort((a, b) => a.id - b.id);
    out.set(entry.plan.id, { task, duplicates, state: taskState(entry, task) });
  }
  return out;
}

/**
 * The root task whose command runs plan `id` (the lowest id), and the others that do: matchPlans over planTasks,
 * Task Scheduler as it is now. Read again before a task is written or deleted: its ids are reused.
 */
export async function findTask(dsm, id) {
  const { task, duplicates } = matchPlans([{ plan: { id } }], await dsm.planTasks()).get(id);
  return { task, duplicates };
}

function taskState(entry, task) {
  if (!task) return "unscheduled";
  const stored = parseCommand(task.stored);
  const approved = stored?.planId === entry.plan.id && stored.sha256 !== null && stored.sha256 === entry.sha256;
  return approved ? "approved" : "pending";
}
