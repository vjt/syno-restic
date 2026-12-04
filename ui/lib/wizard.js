// The plan wizard's logic, apart from its page (ui/views/wizard.js): which step each key holds back, what a refused
// save says and where it goes, the repository step's moves, the lookup of the task a plan with none adopts, the
// parsers of what is typed, and the save itself [pin].

import { ApiError } from "./api.js";
import { approve } from "./approve.js";
import { errorText } from "./dom.js";
import { newPassword, toSaveParams, validateDraft } from "./plan.js";
import { fromTask } from "./schedule.js";
import { matchPlans } from "./tasks.js";

export const STEPS = 5;
// The keys that hold back Save, by step: Next waits for its step's. err.engine and err.adopt hold back only Save.
const STEP_KEYS = [
  ["err.name", "err.id", "err.destination", "err.path"],
  ["err.repo", "err.password", "err.kit"],
  ["err.sources"],
  ["err.retention", "err.upload"],
  ["err.schedule", "err.email", "err.engine", "err.adopt"],
];
// The fields a 400 of plans.save names (internal/config's FieldError, and plans.go's own), by step.
const STEP_FIELDS = [
  ["name", "id", "destination", "path"],
  ["password"],
  ["sources"],
  ["excludes", "retention", "upload_limit_kib", "prune_max_repack", "check_subset"],
  [],
];
const REPOSITORY = ["destination", "path", "password"];

const stepIn = (lists, key) => lists.findIndex((keys) => keys.includes(key)) + 1;
const sameRepository = (a, b) => REPOSITORY.every((k) => a[k] === b[k]);

/** A whole number typed in a field; NaN for anything else (empty included), which validateDraft refuses. */
export function integer(text) {
  const n = /^\s*-?[0-9]+\s*$/.test(text) ? Number(text) : NaN;
  return Number.isSafeInteger(n) ? n : NaN;
}

/** `{hour, minute}` of a time field's "HH:MM" (seconds ignored); NaN for both when it holds no time of day. */
export function parseTime(text) {
  const m = /^([0-9]{2}):([0-9]{2})/.exec(text);
  const [hour, minute] = m ? [Number(m[1]), Number(m[2])] : [];
  return hour <= 23 && minute <= 59 ? { hour, minute } : { hour: NaN, minute: NaN };
}

/** The step a key that holds back Save belongs to; 0 for a key of no step. */
export function keyStep(key) {
  return stepIn(STEP_KEYS, key);
}

/** The keys that hold back `step`: its own; on the last step, where Save is, all of them. */
export function stepKeys(keys, step) {
  return step === STEPS ? keys : keys.filter((key) => keyStep(key) === step);
}

/**
 * What holds back Save: validateDraft's keys, then "err.adopt" while a plan with no task of its own (`task` null)
 * has not had its current id looked up in Task Scheduler (`adopted`, adoptTask's, names the id it looked up).
 */
export function saveKeys(draft, { isNew, engineCurrent, original = null, task = null, adopted = null }) {
  const keys = validateDraft(draft, { isNew, engineCurrent, original });
  if (!task && adopted?.id !== draft.id) keys.push("err.adopt");
  return keys;
}

/** The step a refused plans.save goes back to: the one of the field its 400 names, 1 for an existing id; else 0. */
export function refusalStep(err) {
  if (!(err instanceof ApiError)) return 0;
  if (err.code === 409 && err.key === "exists") return 1;
  return err.code === 400 ? stepIn(STEP_FIELDS, err.key) : 0;
}

/** What a refused plans.save says: the field by its label, with the API's reason; else errorText's. */
export function refusalText(err, t) {
  if (err instanceof ApiError && err.code === 409 && err.key === "exists") return t("wizard.exists");
  if (!(err instanceof ApiError) || err.code !== 400 || !stepIn(STEP_FIELDS, err.key)) return errorText(err);
  const text = t("wizard.err.field", { field: t(`wizard.field.${err.key}`) });
  return err.detail ? `${text} (${err.detail})` : text;
}

/**
 * The draft with its destination, folder or repository password changed: the recovery kit must be downloaded
 * again, another place checked again, and so must a new password once the old one had opened the repository (a
 * place with none, or locked, stays so). Values set as they were change nothing; on an edit, the repository as
 * stored (`original`) is the stored state again.
 */
export function setRepository(draft, changes, original = null) {
  const next = { ...draft, ...changes };
  if (sameRepository(next, draft)) return draft;
  if (original && sameRepository(next, original)) return { ...next, repoState: original.repoState, kit: original.kit };
  const moved = next.destination !== draft.destination || next.path !== draft.path;
  const recheck = moved || draft.repoState === "ok";
  return { ...next, kit: false, repoState: recheck ? "unknown" : draft.repoState };
}

/**
 * An edit's repository step after a change, `{draft, changing}` (changing: «Change repository» was pressed). A
 * change that brings the repository back to the stored one is no change: it shows as stored again.
 */
export function editRepository({ draft, changing }, changes, original) {
  const next = setRepository(draft, changes, original);
  const restored = next !== draft && original != null && sameRepository(next, original);
  return { draft: next, changing: changing && !restored };
}

/** What the repository step shows: "stored" (an edit's repository left as stored), else the probe's state. */
export function repositoryView(draft, original, changing) {
  return original && !changing && sameRepository(draft, original) ? "stored" : draft.repoState;
}

/** The kit's parameters: the stored plan's by its id, or those of the repository on screen, with its password. */
export function kitParams(draft, view) {
  if (view === "stored") return { id: draft.id };
  const { id, name, destination, path, password } = draft;
  return { id, name, destination, path, password };
}

/** The draft once repo.probe said `state`: a place with no repository gets a new password, unless one was typed. */
export function probed(draft, state, bytes) {
  const password = state === "absent" && draft.password === "" ? newPassword(bytes) : draft.password;
  return { ...draft, repoState: state, password };
}

/** The root task whose command runs plan `id` (the lowest id), and the others that do: matchPlans over planTasks. */
export async function findTask(dsm, id) {
  const { task, duplicates } = matchPlans([{ plan: { id } }], await dsm.planTasks()).get(id);
  return { task, duplicates };
}

/**
 * For a plan with no task of its own: the task that already runs its id, which Save adopts, and the draft with
 * that task's schedule and notification, which Save writes back. `adopted` = {id, task, duplicates}. Throws when
 * Task Scheduler cannot be read, the task found included: Save stays held (saveKeys) rather than overwrite it.
 */
export async function adoptTask(dsm, draft) {
  const found = await findTask(dsm, draft.id);
  const adopted = { id: draft.id, ...found };
  if (!found.task) return { adopted, draft };
  const detail = await dsm.getTask(found.task.id);
  return { adopted, draft: { ...draft, schedule: fromTask(detail.schedule), notify: { ...detail.notify } } };
}

/**
 * Saves the draft, then approves its task [pin]. Nothing is called while saveKeys reports a key: a moved repository
 * with no password, say, stops here, not at the API, and so does a plan whose adoption was not read. The task is
 * `task`, else `adopted`'s. `written`: an earlier save of this draft went through, so this one replaces the plan
 * instead of creating it. The outcome: "invalid" (`keys`) or "refused" (`error`), nothing written; "saved", "pending"
 * (the password cancelled) or "unapproved" (`error`), the plan written and, unless saved, its task as it was.
 */
export async function savePlan(ctx, draft, options) {
  const { isNew, original = null, packages, task = null, adopted = null, written = false, now } = options;
  const keys = saveKeys(draft, { isNew, engineCurrent: ctx.engineCurrent, original, task, adopted });
  if (keys.length > 0) return { outcome: "invalid", keys };
  let sha256;
  try {
    const params = { ...toSaveParams(draft, packages, isNew), create: isNew && !written };
    ({ sha256 } = await ctx.api.call("plans.save", params));
  } catch (error) {
    return { outcome: "refused", error };
  }
  try {
    const approved = await approve({
      dsm: ctx.dsm,
      stateDir: ctx.stateDir,
      plan: { id: draft.id, name: draft.name, sha256 },
      task: task ?? adopted.task,
      schedule: draft.schedule,
      notify: draft.notify,
      askPassword: ctx.askPassword,
      now: now ?? new Date(),
    });
    return { outcome: approved === "approved" ? "saved" : "pending" };
  } catch (error) {
    return { outcome: "unapproved", error };
  }
}
