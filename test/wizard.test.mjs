import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  findTask,
  keyStep,
  probed,
  refusalStep,
  refusalText,
  savePlan,
  setRepository,
  stepKeys,
} from "../ui/views/wizard.js";
import { draftFromPlan, emptyDraft, toSaveParams, validateDraft } from "../ui/lib/plan.js";
import { toTask } from "../ui/lib/schedule.js";
import { ApiError } from "../ui/lib/api.js";
import { createDsm, DsmError } from "../ui/lib/dsm.js";
import { STRINGS, setLang, t } from "../ui/lib/i18n.js";
import { fakeFetch } from "./fake-fetch.mjs";

const read = (path) => JSON.parse(readFileSync(new URL(`fixtures/${path}`, import.meta.url), "utf8"));

// The preview's API replies: the plans the wizard edits and the packages it offers.
const api = read("preview/api.json");
const packages = api["packages.list"].data.packages;
const [docs, photos] = api["plans.list"].data.plans;

// Task Scheduler's root script tasks as dsm.planTasks() lists them: task 6 runs the plan docs.
const listed = await (async () => {
  const { fetch } = fakeFetch(read("dsm/login.json"), read("dsm/tasks-list.json"));
  const dsm = createDsm({ fetch });
  await dsm.start();
  return dsm.planTasks();
})();

const STATE_DIR = "/volume1/@syno-restic";
const B = "b".repeat(64);
const now = new Date(2026, 11, 4, 10, 0);
const steps = [1, 2, 3, 4, 5];

// A new plan's draft with everything set that a save needs.
function newDraft() {
  return {
    ...emptyDraft(),
    id: "documents",
    name: "Documents",
    destination: "offsite",
    path: "backups/documents",
    password: "correct horse",
    repoState: "ok",
    kit: true,
    sources: ["/volume1/docs"],
  };
}

/**
 * A ctx whose API and DSM record each call in `trace` as [name, ...arguments] and answer from `replies` (an Error
 * is thrown); askPassword gives `password` (null = cancelled).
 */
function fakeCtx({ replies = {}, password = "pw", engineCurrent = true } = {}) {
  const trace = [];
  const answers = {
    "plans.save": { sha256: B },
    planTasks: listed,
    confirmPassword: "CONFIRM",
    createTask: 42,
    ...replies,
  };
  const answer = async (name, ...args) => {
    trace.push([name, ...args]);
    if (answers[name] instanceof Error) throw answers[name];
    return answers[name];
  };
  const dsm = {};
  for (const name of ["planTasks", "getTask", "confirmPassword", "createTask", "setTask"]) {
    dsm[name] = (...args) => answer(name, ...args);
  }
  const ctx = {
    api: { call: (method, params) => answer(method, params) },
    dsm,
    engineCurrent,
    stateDir: STATE_DIR,
    askPassword: () => answer("askPassword").then(() => password),
  };
  return { ctx, trace };
}

const names = (trace) => trace.map(([name]) => name);

test("each key of validateDraft belongs to a step and has its text in both languages", () => {
  const owner = {
    "err.name": 1,
    "err.id": 1,
    "err.destination": 1,
    "err.path": 1,
    "err.repo": 2,
    "err.password": 2,
    "err.kit": 2,
    "err.sources": 3,
    "err.retention": 4,
    "err.upload": 4,
    "err.schedule": 5,
    "err.email": 5,
    "err.engine": 5,
  };
  for (const [key, step] of Object.entries(owner)) {
    assert.equal(keyStep(key), step, key);
    assert.equal(typeof STRINGS.en[key], "string", `en ${key}`);
    assert.equal(typeof STRINGS.it[key], "string", `it ${key}`);
  }
});

test("stepKeys: a step is held back by its own keys only; the last step, where Save is, by all of them", () => {
  const keys = ["err.name", "err.kit", "err.sources", "err.retention"];
  assert.deepEqual(stepKeys(keys, 1), ["err.name"]);
  assert.deepEqual(stepKeys(keys, 2), ["err.kit"]);
  assert.deepEqual(stepKeys(keys, 3), ["err.sources"]);
  assert.deepEqual(stepKeys(keys, 4), ["err.retention"]);
  assert.deepEqual(stepKeys(keys, 5), keys);
  assert.deepEqual(stepKeys(["err.engine"], 4), []);
  assert.deepEqual(stepKeys(["err.engine"], 5), ["err.engine"]);
});

test("a new plan's Next on step 2 waits for the repository, its password and the recovery kit", () => {
  const opts = { isNew: true, engineCurrent: true };
  const named = {
    ...emptyDraft(),
    name: "Documents",
    id: "documents",
    destination: "offsite",
    path: "backups/documents",
  };
  assert.deepEqual(stepKeys(validateDraft(named, opts), 1), []);
  assert.deepEqual(stepKeys(validateDraft(named, opts), 2), ["err.repo", "err.password", "err.kit"]);
  const absent = probed(named, "absent", (n) => Uint8Array.from({ length: n }, (_, i) => i));
  assert.deepEqual(stepKeys(validateDraft(absent, opts), 2), ["err.repo", "err.kit"]);
  const created = { ...absent, repoState: "ok" }; // repo.init went through
  assert.deepEqual(stepKeys(validateDraft(created, opts), 2), ["err.kit"]);
  assert.deepEqual(stepKeys(validateDraft({ ...created, kit: true }, opts), 2), []);
});

test("an edit that changes only an exclude asks neither kit nor password: no step is held back", () => {
  const original = draftFromPlan(docs, packages, null);
  const draft = { ...original, excludes: `${original.excludes}\n*.bak` };
  const keys = validateDraft(draft, { isNew: false, engineCurrent: true, original });
  for (const step of steps) assert.deepEqual(stepKeys(keys, step), [], `step ${step}`);
});

test("probed: a place with no repository gets a new password of 32 characters, unless one was typed", () => {
  const draft = { ...newDraft(), password: "", repoState: "unknown", kit: false };
  const bytes = (n) => Uint8Array.from({ length: n }, (_, i) => i);
  const absent = probed(draft, "absent", bytes);
  assert.equal(absent.repoState, "absent");
  assert.equal(absent.password, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdef");
  assert.equal(probed({ ...draft, password: "typed" }, "absent", bytes).password, "typed");
  const locked = probed(draft, "locked", bytes);
  assert.deepEqual([locked.repoState, locked.password], ["locked", ""]);
  const ok = probed({ ...draft, password: "right" }, "ok", bytes);
  assert.deepEqual([ok.repoState, ok.password, ok.kit], ["ok", "right", false]);
});

test("setRepository: another destination or folder is checked again and its kit downloaded again", () => {
  const ready = newDraft();
  for (const change of [{ destination: "cloud" }, { path: "elsewhere" }]) {
    assert.deepEqual(setRepository(ready, change), { ...ready, ...change, repoState: "unknown", kit: false });
  }
});

test("setRepository: a new password asks the kit again, and a check again once the old one opened the repository", () => {
  const ok = setRepository(newDraft(), { password: "other" });
  assert.deepEqual([ok.repoState, ok.kit, ok.password], ["unknown", false, "other"]);
  for (const state of ["absent", "locked"]) {
    const next = setRepository({ ...newDraft(), repoState: state, kit: false }, { password: "other" });
    assert.deepEqual([next.repoState, next.kit], [state, false]);
  }
});

test("setRepository: a value set again as it was changes nothing", () => {
  const ready = newDraft();
  assert.equal(setRepository(ready, { path: ready.path, password: ready.password }), ready);
});

test("setRepository on an edit: moved, it wants a check, a password and the kit; back, it is as stored", () => {
  const original = draftFromPlan(docs, packages, null);
  const edit = { isNew: false, engineCurrent: true, original };
  const moved = setRepository(original, { path: "elsewhere" }, original);
  assert.deepEqual(validateDraft(moved, edit), ["err.repo", "err.password", "err.kit"]);
  const back = setRepository(moved, { path: original.path }, original);
  assert.deepEqual([back.repoState, back.kit], ["ok", true]);
  assert.deepEqual(validateDraft(back, edit), []);
});

test("refusalStep: a 400 of plans.save goes back to the step of the field it names", () => {
  const fields = {
    name: 1,
    id: 1,
    destination: 1,
    path: 1,
    password: 2,
    sources: 3,
    excludes: 4,
    retention: 4,
    upload_limit_kib: 4,
    prune_max_repack: 4,
    check_subset: 4,
  };
  for (const [key, step] of Object.entries(fields)) {
    assert.equal(refusalStep(new ApiError(400, key, "refused")), step, key);
    assert.equal(typeof STRINGS.en[`wizard.field.${key}`], "string", `en ${key}`);
    assert.equal(typeof STRINGS.it[`wizard.field.${key}`], "string", `it ${key}`);
  }
  assert.equal(refusalStep(new ApiError(409, "exists")), 1);
  assert.equal(refusalStep(new ApiError(400, "something_else")), 0);
  assert.equal(refusalStep(new ApiError(404)), 0);
  assert.equal(refusalStep(new ApiError(502, "restic_failed", "boom")), 0);
  assert.equal(refusalStep(new DsmError(105)), 0);
  assert.equal(refusalStep(new Error("x")), 0);
});

test("refusalText: the field by its label with the API's reason; an existing id; anything else as errorText", () => {
  setLang("en");
  const detail = 'refused: plan "docs": exclude pattern has a control character';
  assert.equal(refusalText(new ApiError(400, "excludes", detail), t), `${t("wizard.field.excludes")}: not accepted (${detail})`);
  assert.equal(refusalText(new ApiError(400, "password"), t), `${t("wizard.field.password")}: not accepted`);
  assert.equal(refusalText(new ApiError(409, "exists"), t), t("wizard.exists"));
  assert.equal(refusalText(new ApiError(502, "restic_failed", "boom"), t), "restic failed: boom");
  setLang("it");
  assert.match(refusalText(new ApiError(400, "sources"), t), /valore non accettato$/);
  setLang("en");
});

test("findTask: the task whose command names the plan, the others that do as duplicates; none for another plan", async () => {
  const again = { ...listed[0], id: 9, name: "docs, again" };
  const dsm = { planTasks: async () => [again, ...listed] };
  assert.deepEqual(await findTask(dsm, "docs"), { task: listed[0], duplicates: [again] });
  assert.deepEqual(await findTask(dsm, "photo"), { task: null, duplicates: [] });
});

// Task 14 R4: plans.save would take a moved repository without a password only if validateDraft let it through.
test("savePlan calls nothing while validateDraft reports a key: a moved repository with no password stops here", async () => {
  const original = draftFromPlan(docs, packages, null);
  const moved = { ...original, path: "elsewhere", kit: true };
  const { ctx, trace } = fakeCtx();
  const reply = await savePlan(ctx, moved, { isNew: false, original, packages, task: listed[0], now });
  assert.deepEqual(reply, { outcome: "invalid", keys: ["err.password"] });
  assert.deepEqual(trace, []);
});

test("savePlan calls nothing while the engine is not the package's", async () => {
  const { ctx, trace } = fakeCtx({ engineCurrent: false });
  assert.deepEqual(await savePlan(ctx, newDraft(), { isNew: true, packages, now }), {
    outcome: "invalid",
    keys: ["err.engine"],
  });
  assert.deepEqual(trace, []);
});

test("savePlan, a new plan no task runs: plans.save creates it, then its task is created with the digest", async () => {
  const { ctx, trace } = fakeCtx();
  const draft = newDraft();
  assert.deepEqual(await savePlan(ctx, draft, { isNew: true, packages, now }), { outcome: "saved" });
  assert.deepEqual(trace, [
    ["planTasks"],
    ["plans.save", toSaveParams(draft, packages, true)],
    ["askPassword"],
    ["confirmPassword", "pw"],
    [
      "createTask",
      {
        name: "syno-restic: Documents",
        enable: true,
        schedule: toTask(draft.schedule, now),
        script: `${STATE_DIR}/bin/syno-restic run backup documents --sha256 ${B}`,
        notify: draft.notify,
      },
      "CONFIRM",
    ],
  ]);
});

test("savePlan, a new plan whose id a task already runs: that task is adopted, no second one made", async () => {
  const { ctx, trace } = fakeCtx();
  const draft = { ...newDraft(), id: "docs" };
  assert.deepEqual(await savePlan(ctx, draft, { isNew: true, packages, now }), { outcome: "saved" });
  assert.deepEqual(names(trace), ["planTasks", "plans.save", "askPassword", "confirmPassword", "setTask"]);
  const [, id, spec] = trace.at(-1);
  assert.equal(id, 6);
  assert.equal(spec.script, `${STATE_DIR}/bin/syno-restic run backup docs --sha256 ${B}`);
});

test("savePlan, an edit with its task: that task is set, none looked up", async () => {
  const { ctx, trace } = fakeCtx();
  const original = draftFromPlan(docs, packages, null);
  const draft = { ...original, excludes: "*.tmp" };
  assert.deepEqual(await savePlan(ctx, draft, { isNew: false, original, packages, task: listed[0], now }), {
    outcome: "saved",
  });
  assert.deepEqual(names(trace), ["plans.save", "askPassword", "confirmPassword", "setTask"]);
  assert.equal(trace.at(-1)[1], 6);
});

test("savePlan: the DSM password cancelled leaves the plan written and its task as it was: pending", async () => {
  const { ctx, trace } = fakeCtx({ password: null });
  assert.deepEqual(await savePlan(ctx, newDraft(), { isNew: true, packages, now }), { outcome: "pending" });
  assert.deepEqual(names(trace), ["planTasks", "plans.save", "askPassword"]);
});

test("savePlan: a refused plans.save writes nothing and comes back with the error, for its field's step", async () => {
  const refusal = new ApiError(400, "excludes", 'refused: plan "documents": exclude pattern has a control character');
  const { ctx, trace } = fakeCtx({ replies: { "plans.save": refusal } });
  const draft = { ...newDraft(), excludes: "*.tmp\t\n" };
  const reply = await savePlan(ctx, draft, { isNew: true, packages, now });
  assert.deepEqual(reply, { outcome: "refused", error: refusal });
  assert.equal(refusalStep(reply.error), 4);
  assert.deepEqual(names(trace), ["planTasks", "plans.save"]);
  assert.deepEqual(trace[1][1].plan.excludes, ["*.tmp\t"]);
});

test("savePlan: a task list that cannot be read writes nothing", async () => {
  const failure = new DsmError(0, "Task Scheduler listed 1 of 2 tasks");
  const { ctx, trace } = fakeCtx({ replies: { planTasks: failure } });
  assert.deepEqual(await savePlan(ctx, newDraft(), { isNew: true, packages, now }), {
    outcome: "refused",
    error: failure,
  });
  assert.deepEqual(names(trace), ["planTasks"]);
});

test("savePlan: an approval that fails leaves the plan written, with the error", async () => {
  const failure = new DsmError(402);
  const { ctx, trace } = fakeCtx({ replies: { confirmPassword: failure } });
  assert.deepEqual(await savePlan(ctx, newDraft(), { isNew: true, packages, now }), {
    outcome: "unapproved",
    error: failure,
  });
  assert.deepEqual(names(trace), ["planTasks", "plans.save", "askPassword", "confirmPassword"]);
});

test("savePlan after a save that went through replaces the plan: create false, the repository whole", async () => {
  const { ctx, trace } = fakeCtx();
  const draft = newDraft();
  await savePlan(ctx, draft, { isNew: true, packages, written: true, now });
  assert.deepEqual(trace[1], ["plans.save", { ...toSaveParams(draft, packages, true), create: false }]);
});

test("savePlan, an untouched edit of each preview plan: the plan goes back as stored, the name with its spaces", async () => {
  assert.equal(photos.plan.name, "  Photos ");
  for (const entry of [docs, photos]) {
    const { ctx, trace } = fakeCtx();
    const original = draftFromPlan(entry, packages, null);
    const reply = await savePlan(ctx, original, { isNew: false, original, packages, task: null, now });
    assert.deepEqual(reply, { outcome: "saved" }, entry.plan.id);
    const { repository, ...stored } = entry.plan;
    const [, params] = trace.find(([name]) => name === "plans.save");
    assert.deepEqual(params, { create: false, plan: stored, destination: "", path: "", password: "" }, entry.plan.id);
    const spec = trace.at(-1).find((arg) => typeof arg === "object");
    assert.equal(spec.name, `syno-restic: ${entry.plan.name}`);
  }
});
