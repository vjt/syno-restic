import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createDsm } from "../ui/lib/dsm.js";
import * as tasks from "../ui/lib/tasks.js";
import { backupCommand, matchPlans, parseCommand, readPlanTasks, taskName } from "../ui/lib/tasks.js";
import { fakeFetch } from "./fake-fetch.mjs";

const fixture = (name) => JSON.parse(readFileSync(new URL(`fixtures/dsm/${name}`, import.meta.url), "utf8"));

const A = "a".repeat(64);
const B = "b".repeat(64);
const engine = "/volume1/@syno-restic/bin/syno-restic";
// The fixture task's script: `${engine} run backup docs --sha256 ${A}`.
const command = fixture("task-get.json").data.extra.script;

// A plans.list entry, and a task as readPlanTasks gives it (`stored` = the script as get returns it).
const entry = (id, sha256) => ({ plan: { id, name: id }, destination: "offsite", path: "backups/nas", sha256 });
const task = (id, script, stored = script) => ({ id, name: `task ${id}`, enable: true, nextRun: "", script, stored });

// readPlanTasks over a real dsm client answering from the fixtures: list v3, then get v4 for task 6.
async function listedTasks(list = fixture("tasks-list.json"), get = fixture("task-get.json")) {
  const { fetch, calls } = fakeFetch(fixture("login.json"), list, get);
  const dsm = createDsm({ fetch });
  await dsm.start();
  return { tasks: await readPlanTasks(dsm), calls: calls.slice(1) };
}

// DSM's own vtype `schedulertaskname`, copied verbatim from DSM 7.2.2's Task Scheduler editor: a task whose name
// fails it cannot be saved there, whatever else the admin changes in it (the schedule, the mail).
const SCHEDULERTASKNAME = /^([A-Za-z0-9_\.\-][A-Za-z0-9 _\.\-]{0,127}[A-Za-z0-9_\.\-]|[A-Za-z0-9_\.\-])$/;

test("taskName is «syno-restic » and the plan's id, never its name", () => {
  assert.equal(taskName({ id: "docs", name: "Documents" }), "syno-restic docs");
  assert.equal(taskName({ id: "photo", name: "  Photos: 2026 è " }), "syno-restic photo");
});

test("every task name the app writes passes DSM's own editor", () => {
  assert.equal(tasks.INSTALL_TASK, "syno-restic install the engine");
  assert.equal(tasks.REMOVE_TASK, "syno-restic remove the engine");
  const ids = ["a", "0", "-", "docs", "0123456789-abcdefghij-klmnopqrst"];
  assert.equal(ids.at(-1).length, 32);
  const names = [
    ...ids.map((id) => taskName({ id, name: "Documents: 2026 è" })),
    tasks.INSTALL_TASK,
    tasks.REMOVE_TASK,
  ];
  for (const name of names) assert.match(name, SCHEDULERTASKNAME);
  // The names 0.2.1 wrote: DSM's editor refused to save any change to those tasks.
  assert.doesNotMatch("syno-restic: Documents", SCHEDULERTASKNAME);
  assert.doesNotMatch("syno-restic: install the engine", SCHEDULERTASKNAME);
});

test("backupCommand is the fixture task's script", () => {
  assert.equal(backupCommand("/volume1/@syno-restic", "docs", A), command);
  assert.equal(
    backupCommand("/volume2/@syno-restic", "my-photos-2026", B),
    `/volume2/@syno-restic/bin/syno-restic run backup my-photos-2026 --sha256 ${B}`,
  );
});

test("backupCommand refuses a state dir, a plan id or a digest outside their patterns", () => {
  for (const args of [
    ["/tmp/x", "docs", A],
    ["/volume1/@syno-restic; reboot", "docs", A],
    ["/volume1/@syno-restic/", "docs", A],
    ["/volume1/@syno-restic\n", "docs", A],
    ["/volume1/@syno-restic", "Docs", A],
    ["/volume1/@syno-restic", "docs; reboot", A],
    ["/volume1/@syno-restic", "", A],
    ["/volume1/@syno-restic", "a".repeat(33), A],
    ["/volume1/@syno-restic", "docs", "a".repeat(63)],
    ["/volume1/@syno-restic", "docs", "A".repeat(64)],
    ["/volume1/@syno-restic", "docs", undefined],
  ]) {
    assert.throws(() => backupCommand(...args), Error, JSON.stringify(args));
  }
});

test("parseCommand reads the plan and the digest of a backup command", () => {
  assert.deepEqual(parseCommand(command), { planId: "docs", sha256: A });
  assert.deepEqual(parseCommand(` ${command}\n`), { planId: "docs", sha256: A });
  assert.deepEqual(parseCommand(`/volume2/@syno-restic/bin/syno-restic run backup docs --sha256 ${A}`), {
    planId: "docs",
    sha256: A,
  });
});

test("parseCommand: a command without --sha256 has no digest", () => {
  assert.deepEqual(parseCommand(`${engine} run backup docs`), { planId: "docs", sha256: null });
});

test("parseCommand refuses anything but the one-line command", () => {
  for (const script of [
    `${command}; rm -rf /`,
    `${command}\nrm -rf /`,
    // A hand-made two-line task as get returns it; list shows it as `command`.
    `${engine} run backup docs\n--sha256 ${A}`,
    `${engine} run prune docs`,
    `${engine} run backup Docs`,
    `${engine}  run backup docs`,
    `${engine} run backup docs --sha256 ${"a".repeat(63)}`,
    `${engine} run backup docs --sha256`,
    `sh -c '${command}'`,
    `/tmp/@syno-restic/bin/syno-restic run backup docs`,
    `/volume1/docs/@syno-restic/bin/syno-restic run backup docs`,
    "",
    undefined,
    null,
  ]) {
    assert.equal(parseCommand(script), null, JSON.stringify(script));
  }
});

test("readPlanTasks: the plan tasks of list v3, each script read again with get v4", async () => {
  const { tasks, calls } = await listedTasks();
  assert.deepEqual(tasks, [
    {
      id: 6,
      name: "syno-restic docs",
      enable: true,
      nextRun: "2026-12-03 03:00",
      script: command,
      stored: command,
    },
  ]);
  assert.deepEqual(
    calls.map((c) => [c.form.get("method"), c.form.get("id")]),
    [
      ["list", null],
      ["get", "6"],
    ],
  );
});

test("readPlanTasks reads with get only the tasks whose listed script is a plan's command", async () => {
  const list = fixture("tasks-list.json");
  const six = list.data.tasks.find((t) => t.id === 6);
  list.data.tasks.push({ ...six, id: 2, name: "tidy", action: "Run: /volume1/docs/tidy.sh" });
  list.data.total = list.data.tasks.length;
  // The fake fetch has one get reply: a get for task 2 would be an unexpected request.
  const { tasks } = await listedTasks(list);
  assert.deepEqual(
    tasks.map((t) => t.id),
    [6],
  );
});

test("matchPlans: the fixture task carries the plan's digest → approved", async () => {
  const { tasks } = await listedTasks();
  const states = matchPlans([entry("docs", A)], tasks);
  assert.deepEqual([...states.keys()], ["docs"]);
  const { task: found, duplicates, state } = states.get("docs");
  assert.equal(state, "approved");
  assert.equal(found.id, 6);
  assert.deepEqual(duplicates, []);
});

// Review Focus 2: the plan was saved again and the password prompt cancelled; the task has the old digest.
test("matchPlans: a task with another digest → pending", async () => {
  const { tasks } = await listedTasks();
  const { task: found, state } = matchPlans([entry("docs", B)], tasks).get("docs");
  assert.equal(state, "pending");
  assert.equal(found.id, 6);
});

test("matchPlans: a task without --sha256 → pending, whatever the plan's digest", () => {
  const plain = `${engine} run backup docs`;
  assert.equal(matchPlans([entry("docs", A)], [task(6, plain)]).get("docs").state, "pending");
  assert.equal(matchPlans([entry("docs", null)], [task(6, plain)]).get("docs").state, "pending");
  assert.equal(matchPlans([entry("docs", "")], [task(6, plain)]).get("docs").state, "pending");
});

// list turns a newline into a space: a hand-made two-line task lists as the pinned command.
test("matchPlans: a two-line task that lists as the pinned command → pending", async () => {
  const get = fixture("task-get.json");
  get.data.extra.script = `${engine} run backup docs\n--sha256 ${A}`;
  const { tasks } = await listedTasks(undefined, get);
  assert.equal(tasks[0].script, command);
  const { task: found, state } = matchPlans([entry("docs", A)], tasks).get("docs");
  assert.equal(state, "pending");
  assert.equal(found.id, 6);
});

test("matchPlans: a task whose script was not read again with get is not approved", () => {
  const { stored, ...listed } = task(6, command);
  assert.equal(stored, command);
  assert.equal(matchPlans([entry("docs", A)], [listed]).get("docs").state, "pending");
});

test("matchPlans: a task whose stored script names another plan is not approved", () => {
  const other = `${engine} run backup photo --sha256 ${A}`;
  assert.equal(matchPlans([entry("docs", A)], [task(6, command, other)]).get("docs").state, "pending");
});

test("matchPlans: no task → unscheduled", () => {
  assert.deepEqual(matchPlans([entry("docs", A)], []).get("docs"), {
    task: null,
    duplicates: [],
    state: "unscheduled",
  });
});

test("matchPlans: two tasks for one plan → the lowest id, the other in duplicates", () => {
  const { task: found, duplicates, state } = matchPlans(
    [entry("docs", A)],
    [task(9, command), task(6, command)],
  ).get("docs");
  assert.equal(found.id, 6);
  assert.deepEqual(
    duplicates.map((t) => t.id),
    [9],
  );
  assert.equal(state, "approved");
});

test("matchPlans ignores a task for an unknown plan and a task that runs no plan", () => {
  const states = matchPlans(
    [entry("docs", A)],
    [task(3, `${engine} run backup photo --sha256 ${A}`), task(4, "/volume1/docs/tidy.sh")],
  );
  assert.deepEqual([...states.keys()], ["docs"]);
  assert.deepEqual(states.get("docs"), { task: null, duplicates: [], state: "unscheduled" });
});

test("matchPlans gives every plan its own entry", () => {
  const photo = `${engine} run backup photo --sha256 ${B}`;
  const plans = [entry("docs", A), entry("photo", B), entry("music", A)];
  const states = matchPlans(plans, [task(6, command), task(7, photo)]);
  assert.deepEqual(
    [...states].map(([id, m]) => [id, m.task?.id ?? null, m.state]),
    [
      ["docs", 6, "approved"],
      ["photo", 7, "approved"],
      ["music", null, "unscheduled"],
    ],
  );
});
