// Root tasks written with the admin's password. [pin] Writing a plan's task is the approval: the command names the
// digest of the bundle root may import. The password and DSM's confirmation token live only in the call that
// needs them (review 9): every approval asks again.

import { backupCommand, taskName } from "./tasks.js";
import { idleSchedule, toTask } from "./schedule.js";

const POLL_MS = 2000;
const NO_MAIL = { enable: false, mail: "", onlyOnError: false };

/**
 * Creates the plan's task, or sets `task` (the matched one) to the plan's command and `schedule` (a model). A task
 * the admin disabled stays disabled (Decision 10). "cancelled" when `askPassword()` gives null: nothing is called.
 */
export async function approve({ dsm, stateDir, plan, task, schedule, notify, askPassword, now }) {
  // Built first: a command or a schedule that cannot be written fails before the password is asked.
  const spec = {
    name: taskName(plan),
    enable: task ? task.enable !== false : true,
    schedule: toTask(schedule, now),
    script: backupCommand(stateDir, plan.id, plan.sha256),
    notify,
  };
  const password = await askPassword();
  if (password == null) return "cancelled";
  const confirmToken = await dsm.confirmPassword(password);
  if (task) await dsm.setTask(task.id, spec, confirmToken);
  else await dsm.createTask(spec, confirmToken);
  return "approved";
}

/**
 * Runs `script` once as root: a disabled task with no mail, run, and followed in Task Scheduler's history every 2 s
 * until its run ends, then `done()` asked every 2 s until true, for up to `timeoutMs` on `clock` (milliseconds).
 * The outcome: "done"; `{failed: true, code}` as soon as the run ends with a non-zero exit code or by a signal;
 * "timeout"; "running" when the run still goes at the timeout; "cancelled" when `askPassword()` gives null, nothing
 * called. The task is deleted whatever happens, except while its run goes: deleting it would kill the script.
 */
export async function runOnce({
  dsm,
  name,
  script,
  askPassword,
  done,
  now,
  sleep,
  clock = Date.now,
  timeoutMs = 120000,
}) {
  const spec = { name, enable: false, schedule: idleSchedule(now), script, notify: NO_MAIL };
  const password = await askPassword();
  if (password == null) return "cancelled";
  const id = await dsm.createTask(spec, await dsm.confirmPassword(password));
  let running = false;
  try {
    // Ids are reused, and a new task may list a deleted one's runs: those listed before the run are not its own.
    const before = new Set((await dsm.taskHistory(id)).map((run) => run.timestamp));
    await dsm.runTask(id);
    const deadline = clock() + timeoutMs;
    let run; // the newest run not listed before, as last read
    while (clock() < deadline) {
      await sleep(POLL_MS);
      if (!run?.ended) {
        run = (await dsm.taskHistory(id)).find((each) => !before.has(each.timestamp));
        if (run?.ended && (run.signalled || run.exitCode !== 0)) return { failed: true, code: run.exitCode };
      }
      if (run?.ended && (await done())) return "done";
    }
    running = run !== undefined && !run.ended;
    return running ? "running" : "timeout";
  } finally {
    if (!running) await dsm.deleteTask(id);
  }
}
