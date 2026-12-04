import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  approvePlan,
  deletePlan,
  loadPlans,
  planRow,
  prepareUninstall,
  taskIds,
  uninstallTasks,
  whatGoes,
} from "../ui/lib/plans.js";
import { idleSchedule } from "../ui/lib/schedule.js";
import { removeScript } from "../ui/lib/engine.js";
import { matchPlans } from "../ui/lib/tasks.js";
import { createDsm, DsmError } from "../ui/lib/dsm.js";
import { STRINGS, setLang, t } from "../ui/lib/i18n.js";
import { fakeFetch } from "./fake-fetch.mjs";

const read = (path) => JSON.parse(readFileSync(new URL(`fixtures/${path}`, import.meta.url), "utf8"));

const STATE_DIR = "/volume1/@syno-restic";
const ENGINE = `${STATE_DIR}/bin/syno-restic`;
const C = "c".repeat(64);
const now = new Date(2026, 11, 4, 10, 0);

// The preview's plans (docs, photo, homes), its Task Scheduler (task 6 runs docs with docs's digest, task 7 runs
// photo with another digest, nothing runs homes) and the package's engine.
const api = read("preview/api.json");
const previewDsm = read("preview/dsm.json");
const engine = read("preview/engine.json");
const plans = api["plans.list"].data.plans;
const [docs, photo] = plans;
const listReply = previewDsm["SYNO.Core.TaskScheduler list"];
const get6 = previewDsm["SYNO.Core.TaskScheduler get"];
const listed7 = listReply.data.tasks.find((task) => task.id === 7);
// Task 7 as get returns it: the preview answers every get with task 6, a test reads each task as itself.
const get7 = {
  success: true,
  data: {
    ...get6.data,
    id: 7,
    name: listed7.name,
    action: listed7.action,
    extra: { ...get6.data.extra, script: listed7.action.replace(/^Run: /, "") },
  },
};

// A dsm answering, after login, `replies` (DSM's raw replies) in order; `calls` without the login.
async function dsmAnswering(...replies) {
  const { fetch, calls } = fakeFetch(read("dsm/login.json"), ...replies);
  const dsm = createDsm({ fetch });
  await dsm.start();
  calls.length = 0;
  return { dsm, calls };
}

// Task Scheduler's root script tasks as dsm.planTasks() lists them, and task 7 as dsm.getTask() reads it.
const listed = await (await dsmAnswering(listReply)).dsm.planTasks();
const [task6, task7] = listed;
const detail7 = await (await dsmAnswering(get7)).dsm.getTask(7);
const task = (id, name, script) => ({ id, name, enable: true, nextRun: "2026-12-05 03:00", script });

// status once the state dir is gone, and while the package's engine is installed.
const gone = { state_dir: STATE_DIR, engine: { "syno-restic": "", restic: "", rclone: "" } };
const installed = { state_dir: STATE_DIR, engine: engine.files };

/**
 * A ctx whose API and DSM record each call in `trace` as [name, ...arguments] and answer from `replies`: an Error is
 * thrown, a function is called with the arguments. askPassword gives `password` (null = cancelled).
 */
function fakeCtx({ replies = {}, password = "pw", stateDir = STATE_DIR } = {}) {
  const trace = [];
  const answers = {
    planTasks: listed,
    getTask: detail7,
    confirmPassword: "CONFIRM",
    createTask: 42,
    status: gone,
    ...replies,
  };
  const answer = async (name, ...args) => {
    trace.push([name, ...args]);
    const reply = answers[name];
    if (reply instanceof Error) throw reply;
    return typeof reply === "function" ? reply(...args) : reply;
  };
  const dsm = {};
  for (const name of ["planTasks", "getTask", "confirmPassword", "createTask", "setTask", "runTask", "deleteTask"]) {
    dsm[name] = (...args) => answer(name, ...args);
  }
  const ctx = {
    api: { call: (method, ...params) => answer(method, ...params) },
    dsm,
    engine,
    stateDir,
    engineCurrent: true,
    askPassword: () => answer("askPassword").then(() => password),
  };
  return { ctx, trace };
}

const names = (trace) => trace.map(([name]) => name);
const actionNames = (row) => row.actions.map((action) => action.name);
const yes = async () => true;
const no = async () => false;
const instantly = async () => {};

test("the preview's three plans: approved, waiting for approval, not scheduled, each with its buttons", async () => {
  const { dsm, calls } = await dsmAnswering(listReply, get6, get7);
  const fakeApi = { call: async (method) => api[method].data };
  const rows = await loadPlans({ api: fakeApi, dsm });
  assert.deepEqual(
    rows.map(({ entry, match }) => [entry.plan.id, match.state]),
    [
      ["docs", "approved"],
      ["photo", "pending"],
      ["homes", "unscheduled"],
    ],
  );
  // readPlanTasks, not planTasks: a plan is approved only on the script get returns (Task 11).
  assert.deepEqual(
    calls.map((call) => [call.form.get("method"), call.form.get("id")]),
    [
      ["list", null],
      ["get", "6"],
      ["get", "7"],
    ],
  );
  const shown = rows.map((row) => planRow(row, true));
  // Run now only on the approved plan, Approve only on the waiting one [pin].
  assert.deepEqual(shown.map(actionNames), [
    ["run", "edit", "kit", "delete"],
    ["approve", "edit", "delete"],
    ["edit", "delete"],
  ]);
  assert.deepEqual(
    shown.map((row) => row.state),
    [["plans.state.approved"], ["plans.state.pending"], ["plans.state.unscheduled"]],
  );
  assert.deepEqual(
    shown.map((row) => row.nextRun),
    ["2026-12-04 22:30", "2026-12-05 01:00", ""],
  );
  assert.deepEqual(
    shown.map((row) => row.where),
    ["offsite:backups/nas", "cloud:photo", "offsite:backups/homes"],
  );
  assert.deepEqual(
    shown.map((row) => row.duplicates),
    [[], [], []],
  );
  assert.ok(shown.every((row) => row.actions.every((action) => !action.disabled)));
});

test("a plan not scheduled says that Edit schedules it", () => {
  setLang("en");
  assert.equal(t("plans.state.unscheduled"), "Not scheduled: Edit it and Save to schedule it.");
});

test("every state and button of the list has its text in both languages", () => {
  const rows = [
    { entry: docs, match: matchPlans([docs], [{ ...task6, stored: task6.script, enable: false }]).get("docs") },
    { entry: photo, match: matchPlans([photo], [{ ...task7, stored: detail7.script }]).get("photo") },
    { entry: plans[2], match: matchPlans([plans[2]], []).get("homes") },
  ];
  const keys = rows.flatMap((row) => {
    const shown = planRow(row, true);
    return [...shown.state, ...shown.actions.map((action) => action.label)];
  });
  assert.equal(new Set(keys).size, 9);
  for (const key of keys) {
    assert.equal(typeof STRINGS.en[key], "string", `en ${key}`);
    assert.equal(typeof STRINGS.it[key], "string", `it ${key}`);
  }
});

test("a plan whose task is disabled in Task Scheduler says so, and shows no next run", () => {
  const disabled = { ...task6, stored: task6.script, enable: false };
  const shown = planRow({ entry: docs, match: matchPlans([docs], [disabled]).get("docs") }, true);
  assert.deepEqual(shown.state, ["plans.state.approved", "plans.state.disabled"]);
  assert.equal(shown.nextRun, "");
  assert.deepEqual(actionNames(shown), ["run", "edit", "kit", "delete"]);
  const waiting = planRow({ entry: photo, match: { task: { ...task7, enable: false }, duplicates: [], state: "pending" } });
  assert.deepEqual(waiting.state, ["plans.state.pending", "plans.state.disabled"]);
});

test("Approve waits for the engine: disabled until it is the package's, the rest of the row as it is", () => {
  const pending = { entry: photo, match: { task: task7, duplicates: [], state: "pending" } };
  assert.deepEqual(planRow(pending, false).actions, [
    { name: "approve", label: "plans.approve", disabled: true },
    { name: "edit", label: "button.edit", disabled: false },
    { name: "delete", label: "button.delete", disabled: false },
  ]);
  const approved = { entry: docs, match: { task: task6, duplicates: [], state: "approved" } };
  assert.ok(planRow(approved, false).actions.every((action) => !action.disabled));
});

test("two tasks for one plan: the row names the other one, and Delete takes both", () => {
  const copy = task(9, "docs by hand", `${ENGINE} run backup docs`);
  const match = matchPlans([docs], [{ ...copy, stored: copy.script }, { ...task6, stored: task6.script }]).get("docs");
  assert.equal(match.task.id, 6);
  assert.deepEqual(planRow({ entry: docs, match }, true).duplicates, ["docs by hand"]);
  assert.deepEqual(taskIds(match), [6, 9]);
  assert.deepEqual(taskIds({ task: null, duplicates: [] }), []);
});

test("approvePlan reads the task's own schedule and notification, then asks the password, then sets the digest", async () => {
  // A schedule set in Task Scheduler (every two hours) and a task disabled there: both stay as they are.
  const custom = { ...detail7.schedule, repeat_hour: 2, repeat_hour_store_config: [1, 2, 3] };
  const { ctx, trace } = fakeCtx({ replies: { getTask: { ...detail7, enable: false, schedule: custom } } });
  assert.equal(await approvePlan(ctx, photo, task7, now), "approved");
  assert.deepEqual(trace, [
    ["getTask", 7],
    ["askPassword"],
    ["confirmPassword", "pw"],
    [
      "setTask",
      7,
      {
        name: "syno-restic:   Photos ",
        enable: false,
        schedule: custom,
        script: `${ENGINE} run backup photo --sha256 ${C}`,
        notify: { enable: true, mail: "admin@example.com", onlyOnError: true },
      },
      "CONFIRM",
    ],
  ]);
});

test("approvePlan: the password cancelled, the task stays as it was", async () => {
  const { ctx, trace } = fakeCtx({ password: null });
  assert.equal(await approvePlan(ctx, photo, task7, now), "cancelled");
  assert.deepEqual(names(trace), ["getTask", "askPassword"]);
});

test("deletePlan: cancelled at the confirmation, nothing is called", async () => {
  const { ctx, trace } = fakeCtx();
  assert.equal(await deletePlan(ctx, "docs", no), "cancelled");
  assert.deepEqual(trace, []);
});

test("deletePlan: the tasks Task Scheduler lists for the plan now go, then the plan", async () => {
  const copy = task(9, "docs by hand", `${ENGINE} run backup docs`);
  const { ctx, trace } = fakeCtx({ replies: { planTasks: [...listed, copy] } });
  assert.equal(await deletePlan(ctx, "docs", yes), "deleted");
  assert.deepEqual(trace, [["planTasks"], ["deleteTask", 6], ["deleteTask", 9], ["plans.delete", { id: "docs" }]]);
});

test("deletePlan: a task that cannot be deleted keeps the plan", async () => {
  const failure = new DsmError(4800);
  const copy = task(9, "docs by hand", `${ENGINE} run backup docs`);
  const deleteTask = (id) => {
    if (id === 9) throw failure;
  };
  const { ctx, trace } = fakeCtx({ replies: { planTasks: [...listed, copy], deleteTask } });
  await assert.rejects(deletePlan(ctx, "docs", yes), failure);
  assert.deepEqual(names(trace), ["planTasks", "deleteTask", "deleteTask"]);
});

test("uninstallTasks: the tasks whose script is a plan's command, never another", () => {
  const others = [
    task(2, "tidy", "/volume1/docs/tidy.sh"),
    task(3, "echo", `echo ${ENGINE} run backup docs`),
    task(4, "prune", `${ENGINE} run prune docs`),
    task(5, "elsewhere", `/volume1/docs/@syno-restic/bin/syno-restic run backup docs`),
  ];
  const plain = task(9, "docs by hand", `${ENGINE} run backup docs`);
  assert.deepEqual(
    uninstallTasks([...others, task6, plain, task7]).map((each) => each.id),
    [6, 9, 7],
  );
});

test("whatGoes names the tasks that go, the engine, and root's copies of the plans", () => {
  setLang("en");
  assert.deepEqual(whatGoes([task6, task7], STATE_DIR, t), [
    "Every scheduled task of syno-restic: «syno-restic: Documents», «syno-restic:   Photos ».",
    "The engine, in /volume1/@syno-restic/bin.",
    "Root's copies of the plans, its cache and its logs, in /volume1/@syno-restic.",
  ]);
  assert.equal(whatGoes([], STATE_DIR, t)[0], "Every scheduled task of syno-restic: there is none now.");
});

test("prepareUninstall: the confirmation gets the tasks that would go; cancelled, nothing changes", async () => {
  const others = [task(2, "tidy", "/volume1/docs/tidy.sh"), task(3, "echo", `echo ${ENGINE} run backup docs`)];
  const { ctx, trace } = fakeCtx({ replies: { planTasks: [...others, ...listed] } });
  const shown = [];
  const confirm = async (tasks) => {
    shown.push(...tasks);
    return false;
  };
  assert.equal(await prepareUninstall(ctx, { confirm, now, sleep: instantly }), "cancelled");
  assert.deepEqual(
    shown.map((each) => each.id),
    [6, 7],
  );
  assert.deepEqual(trace, [["planTasks"]]);
});

test("prepareUninstall: every plan task goes, then a one-off root task removes the state dir until no engine is left", async () => {
  const others = [task(2, "tidy", "/volume1/docs/tidy.sh")];
  let polls = 0;
  const status = () => (++polls < 3 ? installed : gone);
  const { ctx, trace } = fakeCtx({ replies: { planTasks: [...others, ...listed], status } });
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, sleep: instantly }), "done");
  assert.deepEqual(trace, [
    ["planTasks"],
    ["deleteTask", 6],
    ["deleteTask", 7],
    ["askPassword"],
    ["confirmPassword", "pw"],
    [
      "createTask",
      {
        name: "syno-restic: remove the engine",
        enable: false,
        schedule: idleSchedule(now),
        script: removeScript(STATE_DIR),
        notify: { enable: false, mail: "", onlyOnError: false },
      },
      "CONFIRM",
    ],
    ["runTask", 42],
    ["status"],
    ["status"],
    ["status"],
    ["deleteTask", 42],
  ]);
});

test("prepareUninstall: the password cancelled once the tasks went, the engine stays", async () => {
  const { ctx, trace } = fakeCtx({ password: null });
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, sleep: instantly }), "no_password");
  assert.deepEqual(names(trace), ["planTasks", "deleteTask", "deleteTask", "askPassword"]);
});

test("prepareUninstall: the engine still there after the wait, the one-off task deleted all the same", async () => {
  const { ctx, trace } = fakeCtx({ replies: { status: installed } });
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, sleep: instantly }), "timeout");
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
});

test("prepareUninstall: a task that cannot be deleted stops it before the engine", async () => {
  const failure = new DsmError(4800);
  const deleteTask = (id) => {
    if (id === 7) throw failure;
  };
  const { ctx, trace } = fakeCtx({ replies: { deleteTask } });
  await assert.rejects(prepareUninstall(ctx, { confirm: yes, now, sleep: instantly }), failure);
  assert.deepEqual(names(trace), ["planTasks", "deleteTask", "deleteTask"]);
});

test("prepareUninstall: a state dir that is not /volumeN/@syno-restic stops it before anything", async () => {
  const { ctx, trace } = fakeCtx({ stateDir: "" });
  await assert.rejects(prepareUninstall(ctx, { confirm: yes, now, sleep: instantly }), /state dir/);
  assert.deepEqual(trace, []);
});

test("the uninstall texts say that kept destinations keep their credentials, in both languages", () => {
  for (const lang of ["en", "it"]) {
    setLang(lang);
    for (const key of ["cleanup.kept", "cleanup.done"]) {
      assert.match(t(key), lang === "en" ? /credentials/ : /credenziali/, `${lang} ${key}`);
    }
  }
  setLang("en");
});
