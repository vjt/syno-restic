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
 * Runs `script` once as root: a disabled task with no mail, run, `done()` asked every 2 s for up to `timeoutMs`,
 * and the task deleted whatever happens. "cancelled" when `askPassword()` gives null: nothing is called.
 */
export async function runOnce({ dsm, name, script, askPassword, done, now, sleep, timeoutMs = 120000 }) {
  const spec = { name, enable: false, schedule: idleSchedule(now), script, notify: NO_MAIL };
  const password = await askPassword();
  if (password == null) return "cancelled";
  const id = await dsm.createTask(spec, await dsm.confirmPassword(password));
  try {
    await dsm.runTask(id);
    for (let waited = 0; waited < timeoutMs; waited += POLL_MS) {
      await sleep(POLL_MS);
      if (await done()) return "done";
    }
    return "timeout";
  } finally {
    await dsm.deleteTask(id);
  }
}
