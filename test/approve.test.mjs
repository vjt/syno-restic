import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { approve, runOnce } from "../ui/lib/approve.js";

const fixture = (name) => JSON.parse(readFileSync(new URL(`fixtures/dsm/${name}`, import.meta.url), "utf8"));

const A = "a".repeat(64);
const command = fixture("task-get.json").data.extra.script;
const now = new Date(2026, 11, 1, 15, 42);
// The contract's daily schedule at 03:00 as create receives it on 1 December 2026.
const created = {
  date_type: 0,
  date: "2026/12/1",
  week_day: "0,1,2,3,4,5,6",
  repeat_date: 1001,
  hour: 3,
  minute: 0,
  repeat_hour: 0,
  repeat_min: 0,
  last_work_hour: 3,
  monthly_week: [],
};
const daily = { kind: "weekly", days: [0, 1, 2, 3, 4, 5, 6], hour: 3, minute: 0 };
const notify = { enable: true, mail: "admin@example.com", onlyOnError: true };
const plan = { id: "docs", name: "Documents", sha256: A };
const planTask = { id: 6, name: "syno-restic: Documents", enable: true, nextRun: "2026-12-03 03:00", script: command };
const base = { stateDir: "/volume1/@syno-restic", plan, schedule: daily, notify, now };
const spec = { name: "syno-restic: Documents", enable: true, schedule: created, script: command, notify };

// A dsm that records every call in `trace`; `reject` makes a method fail with the given error.
function fakeDsm({ reject = {} } = {}) {
  const trace = [];
  const replies = { confirmPassword: "CONFIRM", createTask: 42 };
  const dsm = {};
  for (const name of ["confirmPassword", "createTask", "setTask", "runTask", "deleteTask"]) {
    dsm[name] = async (...args) => {
      trace.push([name, ...args]);
      if (reject[name]) throw reject[name];
      return replies[name];
    };
  }
  return { dsm, trace };
}

// askPassword answering each prompt with the next of `answers` (null = cancelled); `asked` counts the prompts.
function passwords(...answers) {
  const ask = async () => {
    ask.asked += 1;
    return answers.shift();
  };
  ask.asked = 0;
  return ask;
}

test("approve without a task: the password, then an enabled root task running the plan's digest", async () => {
  const { dsm, trace } = fakeDsm();
  const askPassword = passwords("pw");
  assert.equal(await approve({ ...base, dsm, task: null, askPassword }), "approved");
  assert.deepEqual(trace, [
    ["confirmPassword", "pw"],
    ["createTask", spec, "CONFIRM"],
  ]);
  assert.equal(askPassword.asked, 1);
});

test("approve with the plan's task sets that task", async () => {
  const { dsm, trace } = fakeDsm();
  assert.equal(await approve({ ...base, dsm, task: planTask, askPassword: passwords("pw") }), "approved");
  assert.deepEqual(trace, [
    ["confirmPassword", "pw"],
    ["setTask", 6, spec, "CONFIRM"],
  ]);
});

test("approve leaves a task the admin disabled disabled", async () => {
  const { dsm, trace } = fakeDsm();
  await approve({ ...base, dsm, task: { ...planTask, enable: false }, askPassword: passwords("pw") });
  assert.deepEqual(trace[1], ["setTask", 6, { ...spec, enable: false }, "CONFIRM"]);
});

test("approve writes a custom schedule back as it came", async () => {
  const raw = { ...created, repeat_hour: 2 };
  const { dsm, trace } = fakeDsm();
  await approve({ ...base, schedule: { kind: "custom", raw }, dsm, task: planTask, askPassword: passwords("pw") });
  assert.equal(trace[1][2].schedule, raw);
});

// Review Focus 2: the password prompt is cancelled after the bundle was written.
test("approve with the password cancelled: cancelled, and no call to DSM", async () => {
  for (const task of [null, planTask]) {
    const { dsm, trace } = fakeDsm();
    assert.equal(await approve({ ...base, dsm, task, askPassword: passwords(null) }), "cancelled");
    assert.deepEqual(trace, []);
  }
});

// Review Focus 2: DSM refuses the password.
test("approve with the password refused: the error, and no task written", async () => {
  const refused = new Error("password refused");
  for (const task of [null, planTask]) {
    const { dsm, trace } = fakeDsm({ reject: { confirmPassword: refused } });
    await assert.rejects(approve({ ...base, dsm, task, askPassword: passwords("wrong") }), (err) => err === refused);
    assert.deepEqual(trace, [["confirmPassword", "wrong"]]);
  }
});

// Review 9: neither the password nor the confirmation token is kept for the next approval.
test("two approvals in a row ask the password twice", async () => {
  const { dsm, trace } = fakeDsm();
  const askPassword = passwords("one", "two");
  await approve({ ...base, dsm, task: null, askPassword });
  await approve({ ...base, dsm, task: planTask, askPassword });
  assert.equal(askPassword.asked, 2);
  assert.deepEqual(
    trace.filter(([name]) => name === "confirmPassword"),
    [
      ["confirmPassword", "one"],
      ["confirmPassword", "two"],
    ],
  );
});

test("approve refuses a command it cannot write before asking the password", async () => {
  const unwritable = [{ stateDir: "/tmp/x" }, { plan: { ...plan, sha256: "" } }, { schedule: { ...daily, days: [] } }];
  for (const changed of unwritable) {
    const { dsm, trace } = fakeDsm();
    const askPassword = passwords("pw");
    await assert.rejects(approve({ ...base, ...changed, dsm, task: null, askPassword }), Error);
    assert.equal(askPassword.asked, 0, JSON.stringify(changed));
    assert.deepEqual(trace, []);
  }
});

// runOnce: a one-off root task. `done` and `sleep` write into the same trace as the dsm.
const script = "#!/bin/sh\nset -eu\necho one-off\n";
const oneOffSpec = {
  name: "syno-restic: one-off",
  enable: false,
  schedule: { ...created, hour: 0, last_work_hour: 0 },
  script,
  notify: { enable: false, mail: "", onlyOnError: false },
};

function oneOff({ trueOn = Infinity, reject } = {}) {
  const { dsm, trace } = fakeDsm({ reject });
  let polls = 0;
  const done = async () => {
    polls += 1;
    trace.push(["done"]);
    return polls === trueOn;
  };
  const sleep = async (ms) => {
    trace.push(["sleep", ms]);
  };
  return { trace, args: { dsm, name: "syno-restic: one-off", script, done, sleep, now } };
}

test("runOnce: a disabled task with no mail, run, polled every 2 s until done, then deleted", async () => {
  const { trace, args } = oneOff({ trueOn: 3 });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "done");
  assert.deepEqual(trace, [
    ["confirmPassword", "pw"],
    ["createTask", oneOffSpec, "CONFIRM"],
    ["runTask", 42],
    ["sleep", 2000],
    ["done"],
    ["sleep", 2000],
    ["done"],
    ["sleep", 2000],
    ["done"],
    ["deleteTask", 42],
  ]);
});

test("runOnce never done: timeout after 120 s of polls, and the task deleted", async () => {
  const { trace, args } = oneOff();
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "timeout");
  assert.equal(trace.filter(([name]) => name === "done").length, 60);
  assert.deepEqual(new Set(trace.filter(([name]) => name === "sleep").map(([, ms]) => ms)), new Set([2000]));
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);

  const short = oneOff();
  assert.equal(await runOnce({ ...short.args, askPassword: passwords("pw"), timeoutMs: 10000 }), "timeout");
  assert.equal(short.trace.filter(([name]) => name === "done").length, 5);
});

test("runOnce: run refused → that error, and the task still deleted", async () => {
  const refused = new Error("run refused");
  const { trace, args } = oneOff({ trueOn: 1, reject: { runTask: refused } });
  await assert.rejects(runOnce({ ...args, askPassword: passwords("pw") }), (err) => err === refused);
  assert.deepEqual(trace, [
    ["confirmPassword", "pw"],
    ["createTask", oneOffSpec, "CONFIRM"],
    ["runTask", 42],
    ["deleteTask", 42],
  ]);
});

test("runOnce: task not created → that error, nothing to delete", async () => {
  const refused = new Error("create refused");
  const { trace, args } = oneOff({ trueOn: 1, reject: { createTask: refused } });
  await assert.rejects(runOnce({ ...args, askPassword: passwords("pw") }), (err) => err === refused);
  assert.deepEqual(
    trace.map(([name]) => name),
    ["confirmPassword", "createTask"],
  );
});

test("runOnce with the password cancelled: cancelled, and no call at all", async () => {
  const { trace, args } = oneOff({ trueOn: 1 });
  assert.equal(await runOnce({ ...args, askPassword: passwords(null) }), "cancelled");
  assert.deepEqual(trace, []);
});
