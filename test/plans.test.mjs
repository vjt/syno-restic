import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  approvePlan,
  deletePlan,
  deleteQuestion,
  loadPlans,
  planRow,
  prepareUninstall,
  taskIds,
  uninstallTasks,
  whatGoes,
} from "../ui/lib/plans.js";
import { idleSchedule } from "../ui/lib/schedule.js";
import { removeScript } from "../ui/lib/engine.js";
import { INSTALL_TASK, REMOVE_TASK, matchPlans } from "../ui/lib/tasks.js";
import { createDsm, DsmError } from "../ui/lib/dsm.js";
import { STRINGS, setLang, t } from "../ui/lib/i18n.js";
import { fakeFetch } from "./fake-fetch.mjs";

const read = (path) => JSON.parse(readFileSync(new URL(`fixtures/${path}`, import.meta.url), "utf8"));

const STATE_DIR = "/volume1/@syno-restic";
const ENGINE = `${STATE_DIR}/bin/syno-restic`;
const C = "c".repeat(64);
const now = new Date(2026, 11, 4, 10, 0);

// The preview's plans (docs, photo, homes), its Task Scheduler (task 6 runs docs with docs's digest, task 7 runs
// photo with another digest and keeps the name 0.2.1 gave it, nothing runs homes) and the package's engine.
const api = read("preview/api.json");
const previewDsm = read("preview/dsm.json");
const engine = read("preview/engine.json");
const plans = api["plans.list"].data.plans;
const [docs, photo] = plans;
const listReply = previewDsm["SYNO.Core.TaskScheduler list"];
const get6 = previewDsm["SYNO.Core.TaskScheduler get 6"];
const get7 = previewDsm["SYNO.Core.TaskScheduler get 7"];

// A dsm answering, after login, `replies` (DSM's raw replies) in order; `calls` without the login.
async function dsmAnswering(...replies) {
  const { fetch, calls } = fakeFetch(read("dsm/login.json"), ...replies);
  const dsm = createDsm({ fetch });
  await dsm.start();
  calls.length = 0;
  return { dsm, calls };
}

// Task Scheduler's root script tasks as dsm.planTasks() lists them, and tasks 6 and 7 as dsm.getTask() reads them.
const listed = await (await dsmAnswering(listReply)).dsm.planTasks();
const [task6, task7] = listed;
const detail6 = await (await dsmAnswering(get6)).dsm.getTask(6);
const detail7 = await (await dsmAnswering(get7)).dsm.getTask(7);
const task = (id, name, script) => ({ id, name, enable: true, nextRun: "2026-12-05 03:00", script });

// status once the state dir is gone, and while the package's engine is installed.
const gone = { state_dir: STATE_DIR, engine: { "syno-restic": "", restic: "", rclone: "" } };
const installed = { state_dir: STATE_DIR, engine: engine.files };

// A one-off task's history as dsm.taskHistory() reads it: no run before it runs, then one that ended with `exitCode`.
function ranOnce(exitCode) {
  let reads = 0;
  return () => (reads++ === 0 ? [] : [{ timestamp: "1796557331", ended: true, exitCode, signalled: false }]);
}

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
    taskHistory: ranOnce(0),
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
  const methods = ["planTasks", "getTask", "confirmPassword", "createTask", "setTask", "runTask", "deleteTask"];
  for (const name of [...methods, "taskHistory"]) {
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
// A sleep that takes no time, and the clock it moves: runOnce's timeout is time on the clock.
function fakeTime() {
  let time = 0;
  return { sleep: async (ms) => void (time += ms), clock: () => time };
}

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
  const match = { task: { ...task7, enable: false }, duplicates: [], state: "pending" };
  assert.deepEqual(planRow({ entry: photo, match }, true).state, ["plans.state.pending", "plans.state.disabled"]);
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
  // A schedule set in Task Scheduler (every two hours), a mail on failure and a task disabled there: all stay so.
  const custom = { ...detail7.schedule, repeat_hour: 2, repeat_hour_store_config: [1, 2, 3] };
  const notify = { enable: true, mail: "admin@example.com", onlyOnError: true };
  const { ctx, trace } = fakeCtx({ replies: { getTask: { ...detail7, enable: false, schedule: custom, notify } } });
  assert.equal(await approvePlan(ctx, photo, task7, now), "approved");
  assert.deepEqual(trace, [
    ["planTasks"],
    ["getTask", 7],
    ["askPassword"],
    ["confirmPassword", "pw"],
    [
      "setTask",
      7,
      {
        name: "syno-restic photo",
        enable: false,
        schedule: custom,
        script: `${ENGINE} run backup photo --sha256 ${C}`,
        notify,
      },
      "CONFIRM",
    ],
  ]);
});

test("approvePlan: the password cancelled, the task stays as it was", async () => {
  const { ctx, trace } = fakeCtx({ password: null });
  assert.equal(await approvePlan(ctx, photo, task7, now), "cancelled");
  assert.deepEqual(names(trace), ["planTasks", "getTask", "askPassword"]);
});

test("approvePlan: Task Scheduler no longer lists the row's task for the plan (ids are reused): nothing else is called", async () => {
  const lists = [
    [task6], // task 7 deleted
    [task6, task(7, "tidy", "/volume1/docs/tidy.sh")], // its id given to another task
    [task(5, "photo again", `${ENGINE} run backup photo`), task6, task7], // another task for photo, with a lower id
  ];
  for (const planTasks of lists) {
    const { ctx, trace } = fakeCtx({ replies: { planTasks } });
    assert.equal(await approvePlan(ctx, photo, task7, now), "changed");
    assert.deepEqual(trace, [["planTasks"]]);
  }
});

test("approvePlan: get reads another plan's task, or another task: nothing is set", async () => {
  const replies = [
    detail6, // the preview's old get, which answered task 6 for every id
    { ...detail7, script: detail6.script }, // task 7 now runs docs
    { ...detail7, id: 8 },
  ];
  for (const getTask of replies) {
    const { ctx, trace } = fakeCtx({ replies: { getTask } });
    assert.equal(await approvePlan(ctx, photo, task7, now), "changed");
    assert.deepEqual(names(trace), ["planTasks", "getTask"]);
  }
});

test("approvePlan: a task stored on two lines that lists as the plan's command is the plan's, and is set", async () => {
  const stored = `${ENGINE} run backup photo\n--sha256 ${"e".repeat(64)}`;
  const { ctx, trace } = fakeCtx({ replies: { getTask: { ...detail7, script: stored } } });
  assert.equal(await approvePlan(ctx, photo, task7, now), "approved");
  assert.equal(trace.at(-1)[2].script, `${ENGINE} run backup photo --sha256 ${C}`);
});

test("an approval refused because the task changed says so, in both languages", () => {
  setLang("en");
  assert.equal(
    t("plans.approve_changed", { name: "Photos" }),
    "Photos is not approved: its task in Task Scheduler is not the one the list showed. The list is read again: " +
      "check it, then approve.",
  );
  setLang("it");
  assert.equal(
    t("plans.approve_changed", { name: "Photos" }),
    "Photos non è approvato: la sua attività in Utilità di pianificazione non è quella che mostrava l'elenco. " +
      "L'elenco è stato riletto: controllalo, poi approva.",
  );
  setLang("en");
});

test("Delete asks about the plan's tasks only when it has some, naming them, in both languages", () => {
  const copy = task(9, "docs by hand", `${ENGINE} run backup docs`);
  const rows = [
    { entry: plans[2], match: { task: null, duplicates: [], state: "unscheduled" } },
    { entry: docs, match: { task: task6, duplicates: [], state: "approved" } },
    { entry: docs, match: { task: task6, duplicates: [copy], state: "approved" } },
  ];
  setLang("en");
  assert.deepEqual(
    rows.map((row) => deleteQuestion(row, t)),
    [
      "Delete the plan Home folders? The backups already taken stay in the destination.",
      "Delete the plan Documents? It also deletes from Task Scheduler: «syno-restic docs». The backups already " +
        "taken stay in the destination.",
      "Delete the plan Documents? It also deletes from Task Scheduler: «syno-restic docs», «docs by hand». The " +
        "backups already taken stay in the destination.",
    ],
  );
  setLang("it");
  assert.deepEqual(
    rows.slice(0, 2).map((row) => deleteQuestion(row, t)),
    [
      "Eliminare il piano Home folders? I backup già fatti restano nella destinazione.",
      "Eliminare il piano Documents? Elimina anche da Utilità di pianificazione: «syno-restic docs». I backup " +
        "già fatti restano nella destinazione.",
    ],
  );
  setLang("en");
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
    "Every scheduled task of syno-restic: «syno-restic docs», «syno-restic:   Photos ».",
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
  assert.equal(await prepareUninstall(ctx, { confirm, now, ...fakeTime() }), "cancelled");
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
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), "done");
  assert.deepEqual(trace, [
    ["planTasks"],
    ["deleteTask", 6],
    ["deleteTask", 7],
    ["askPassword"],
    ["confirmPassword", "pw"],
    [
      "createTask",
      {
        name: "syno-restic remove the engine",
        enable: false,
        schedule: idleSchedule(now),
        script: removeScript(STATE_DIR),
        notify: { enable: false, mail: "", onlyOnError: false },
      },
      "CONFIRM",
    ],
    ["taskHistory", 42],
    ["runTask", 42],
    ["taskHistory", 42],
    ["status"],
    ["status"],
    ["status"],
    ["deleteTask", 42],
  ]);
});

test("prepareUninstall: the password cancelled once the tasks went, the engine stays", async () => {
  const { ctx, trace } = fakeCtx({ password: null });
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), "no_password");
  assert.deepEqual(names(trace), ["planTasks", "deleteTask", "deleteTask", "askPassword"]);
});

test("prepareUninstall: the engine still there after the wait, the one-off task deleted all the same", async () => {
  const { ctx, trace } = fakeCtx({ replies: { status: installed } });
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), "timeout");
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
});

test("prepareUninstall: the removal script fails → its exit code, no waiting, the one-off task deleted", async () => {
  const { ctx, trace } = fakeCtx({ replies: { status: installed, taskHistory: ranOnce(1) } });
  assert.deepEqual(await prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), { failed: true, code: 1 });
  assert.equal(names(trace).filter((name) => name === "status").length, 0);
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
});

// Deleting a task whose run goes on kills its script (measured on DSM 7.2.2).
test("prepareUninstall: the removal still running at the timeout: running, the one-off task left alone", async () => {
  const going = [{ timestamp: "1796557331", ended: false, exitCode: 0, signalled: false }];
  let reads = 0;
  const taskHistory = () => (reads++ === 0 ? [] : going);
  const { ctx, trace } = fakeCtx({ replies: { status: installed, taskHistory } });
  assert.equal(await prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), "running");
  assert.deepEqual(
    trace.filter(([name]) => name === "deleteTask"),
    [
      ["deleteTask", 6],
      ["deleteTask", 7],
    ],
  );
});

test("a script that failed or still runs has texts of its own, apart from the timeout's, in both languages", () => {
  const vars = { code: 3, name: "syno-restic remove the engine", dir: STATE_DIR };
  setLang("en");
  assert.equal(
    t("engine.failed", vars),
    "The install script stopped with exit code 3: run the script above as root to see why.",
  );
  for (const lang of ["en", "it"]) {
    setLang(lang);
    for (const key of ["engine.failed", "cleanup.script_failed"]) {
      assert.match(t(key, vars), /\b3\b/, `${lang} ${key}`);
      assert.notEqual(t(key, vars), t(key.replace(/\..*/, ".timeout")), `${lang} ${key}`);
    }
    for (const key of ["engine.still_running", "cleanup.still_running", "engine.blocked", "cleanup.blocked"]) {
      assert.ok(t(key, vars).includes("«syno-restic remove the engine»"), `${lang} ${key}`);
    }
  }
  setLang("en");
});

test("prepareUninstall: a one-off task of ours still in Task Scheduler: refused before anything, naming it", async () => {
  for (const name of [INSTALL_TASK, REMOVE_TASK]) {
    const oneOff = { id: 9, name, enable: false, nextRun: "2026-12-07 00:00", script: "#!/bin/sh set -eu" };
    const { ctx, trace } = fakeCtx({ replies: { planTasks: [...listed, oneOff] } });
    let asked = false;
    const confirm = async () => (asked = true);
    assert.deepEqual(await prepareUninstall(ctx, { confirm, now, ...fakeTime() }), { blocked: name });
    assert.equal(asked, false);
    assert.deepEqual(trace, [["planTasks"]]);
  }
});

test("prepareUninstall: a task that cannot be deleted stops it before the engine", async () => {
  const failure = new DsmError(4800);
  const deleteTask = (id) => {
    if (id === 7) throw failure;
  };
  const { ctx, trace } = fakeCtx({ replies: { deleteTask } });
  await assert.rejects(prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), failure);
  assert.deepEqual(names(trace), ["planTasks", "deleteTask", "deleteTask"]);
});

test("prepareUninstall: a state dir that is not /volumeN/@syno-restic stops it before anything", async () => {
  const { ctx, trace } = fakeCtx({ stateDir: "" });
  await assert.rejects(prepareUninstall(ctx, { confirm: yes, now, ...fakeTime() }), /state dir/);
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

// Measured on DSM 7.2.2: Package Center's uninstall shows the package's note and asks nothing about its data, and the
// data and the package's user stay, as with `synopkg uninstall`.
test("the uninstall texts say that uninstalling keeps the data, and where to read how to remove it", () => {
  const plainly = {
    en: [/keeps (its|that) data on the NAS/, /README/],
    it: [/lascia (i suoi|quei) dati sul NAS/, /README/],
  };
  for (const lang of ["en", "it"]) {
    setLang(lang);
    for (const key of ["cleanup.kept", "cleanup.done"]) {
      for (const re of plainly[lang]) assert.match(t(key), re, `${lang} ${key}`);
      assert.doesNotMatch(t(key), /may ask|può chiedere|either way|in ogni caso|DSM asks|DSM chiede/, `${lang} ${key}`);
    }
  }
  setLang("en");
});
