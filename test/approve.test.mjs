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
// The plan's task as 0.2.1 named it: approving it renames it to what DSM's editor accepts.
const planTask = { id: 6, name: "syno-restic: Documents", enable: true, nextRun: "2026-12-03 03:00", script: command };
const base = { stateDir: "/volume1/@syno-restic", plan, schedule: daily, notify, now };
const spec = { name: "syno-restic docs", enable: true, schedule: created, script: command, notify };

// A dsm that records every call in `trace`; `reject` makes a method fail with the given error; a function in
// `replies` is called with the arguments.
function fakeDsm({ reject = {}, replies = {} } = {}) {
  const trace = [];
  const answers = { confirmPassword: "CONFIRM", createTask: 42, ...replies };
  const dsm = {};
  for (const name of ["confirmPassword", "createTask", "setTask", "runTask", "deleteTask", "taskHistory"]) {
    dsm[name] = async (...args) => {
      trace.push([name, ...args]);
      if (reject[name]) throw reject[name];
      const answer = answers[name];
      return typeof answer === "function" ? answer(...args) : answer;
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

// runOnce: a one-off root task. `done`, `sleep` and the task's history write into the same trace as the dsm; the
// clock is a fake one that sleep moves, and each history read and done() too by `callMs`.
const script = "#!/bin/sh\nset -eu\necho one-off\n";
const oneOffSpec = {
  name: "syno-restic one-off",
  enable: false,
  schedule: { ...created, hour: 0, last_work_hour: 0 },
  script,
  notify: { enable: false, mail: "", onlyOnError: false },
};

// Runs as dsm.taskHistory() gives them. `inherited`: a run of a deleted task that had id 42 (DSM reuses ids, and a
// new task may inherit the history that goes with one), which failed.
const ended = (timestamp, exitCode = 0, signalled = false) => ({ timestamp, ended: true, exitCode, signalled });
const running = (timestamp) => ({ timestamp, ended: false, exitCode: 0, signalled: false });
const inherited = ended("1796266805", 1);
const RUN = "1796557331";

/**
 * A one-off whose history reads give `history` in turn (the last one again once they run out): by default, none
 * before the run, then the run going, then the run ended with exit 0. done() is true on its `trueOn`-th call.
 */
function oneOff({ history = [[], [running(RUN)], [ended(RUN)]], trueOn = Infinity, reject, callMs = 0 } = {}) {
  let time = 0;
  const taskHistory = () => {
    time += callMs;
    return history.length > 1 ? history.shift() : history[0];
  };
  const { dsm, trace } = fakeDsm({ reject, replies: { taskHistory } });
  let polls = 0;
  const done = async () => {
    polls += 1;
    time += callMs;
    trace.push(["done"]);
    return polls === trueOn;
  };
  const sleep = async (ms) => {
    time += ms;
    trace.push(["sleep", ms]);
  };
  const clock = () => time;
  return { trace, clock, args: { dsm, name: "syno-restic one-off", script, done, sleep, now, clock } };
}

const count = (trace, name) => trace.filter(([each]) => each === name).length;

test("runOnce: a disabled task with no mail, its run followed every 2 s until it ends with 0, then done(); deleted", async () => {
  const { trace, args } = oneOff({ trueOn: 2 });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "done");
  assert.deepEqual(trace, [
    ["confirmPassword", "pw"],
    ["createTask", oneOffSpec, "CONFIRM"],
    ["taskHistory", 42],
    ["runTask", 42],
    ["sleep", 2000],
    ["taskHistory", 42],
    ["sleep", 2000],
    ["taskHistory", 42],
    ["done"],
    ["sleep", 2000],
    ["done"],
    ["deleteTask", 42],
  ]);
});

test("runOnce: the script fails → its exit code at once, no waiting for the timeout, and the task deleted", async () => {
  const { trace, args } = oneOff({ history: [[], [running(RUN)], [ended(RUN, 1)]] });
  assert.deepEqual(await runOnce({ ...args, askPassword: passwords("pw") }), { failed: true, code: 1 });
  assert.deepEqual(trace.slice(3), [
    ["runTask", 42],
    ["sleep", 2000],
    ["taskHistory", 42],
    ["sleep", 2000],
    ["taskHistory", 42],
    ["deleteTask", 42],
  ]);
});

test("runOnce: a script stopped by a signal has failed, whatever its exit code", async () => {
  for (const code of [15, 0]) {
    const { trace, args } = oneOff({ history: [[], [ended(RUN, code, true)]] });
    assert.deepEqual(await runOnce({ ...args, askPassword: passwords("pw") }), { failed: true, code });
    assert.equal(count(trace, "done"), 0);
    assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
  }
});

test("runOnce: a run listed before the task ran is not its run, failed or not", async () => {
  const history = [[inherited], [inherited], [running(RUN), inherited], [ended(RUN), inherited]];
  const { trace, args } = oneOff({ history, trueOn: 1 });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "done");
  assert.equal(count(trace, "taskHistory"), 4);
  assert.equal(count(trace, "done"), 1);
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
});

test("runOnce: ended with 0 but never done: timeout after 120 s, and the task deleted", async () => {
  const { trace, args } = oneOff({ history: [[], [ended(RUN)]] });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "timeout");
  assert.equal(count(trace, "done"), 60);
  assert.equal(count(trace, "taskHistory"), 2);
  assert.deepEqual(new Set(trace.filter(([name]) => name === "sleep").map(([, ms]) => ms)), new Set([2000]));
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);

  const short = oneOff({ history: [[], [ended(RUN)]] });
  assert.equal(await runOnce({ ...short.args, askPassword: passwords("pw"), timeoutMs: 10000 }), "timeout");
  assert.equal(count(short.trace, "done"), 5);
});

test("runOnce: the timeout is time on the clock, not the sum of the sleeps: slow calls reach it in fewer polls", async () => {
  // Each history read and done() take 8 s (a loaded NAS): 120 s are 12 polls after the run, not 60.
  const { trace, clock, args } = oneOff({ history: [[], [ended(RUN)]], callMs: 8000 });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "timeout");
  const polls = trace.slice(trace.findIndex(([name]) => name === "runTask")).filter(([name]) => name === "sleep");
  assert.equal(polls.length, 12);
  assert.ok(clock() >= 120000 && clock() < 140000, String(clock()));
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
});

test("runOnce: no run of its own listed by the timeout: timeout, and the task deleted", async () => {
  const { trace, args } = oneOff({ history: [[inherited]] });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "timeout");
  assert.equal(count(trace, "done"), 0);
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
});

// Deleting a task whose run goes on kills the script (measured on DSM 7.2.2): the install script could stop between
// moving bin away and putting bin.new in its place.
test("runOnce: its run still going at the timeout: running, and the task left in Task Scheduler", async () => {
  const { trace, args } = oneOff({ history: [[], [running(RUN)]] });
  assert.equal(await runOnce({ ...args, askPassword: passwords("pw") }), "running");
  assert.equal(count(trace, "taskHistory"), 61);
  assert.equal(count(trace, "done"), 0);
  assert.equal(count(trace, "deleteTask"), 0);
});

test("runOnce: run refused → that error, and the task still deleted", async () => {
  const refused = new Error("run refused");
  const { trace, args } = oneOff({ trueOn: 1, reject: { runTask: refused } });
  await assert.rejects(runOnce({ ...args, askPassword: passwords("pw") }), (err) => err === refused);
  assert.deepEqual(trace, [
    ["confirmPassword", "pw"],
    ["createTask", oneOffSpec, "CONFIRM"],
    ["taskHistory", 42],
    ["runTask", 42],
    ["deleteTask", 42],
  ]);
});

test("runOnce: the history cannot be read → that error, and the task still deleted", async () => {
  const unread = new Error("history unread");
  const { trace, args } = oneOff({ trueOn: 1, reject: { taskHistory: unread } });
  await assert.rejects(runOnce({ ...args, askPassword: passwords("pw") }), (err) => err === unread);
  assert.deepEqual(
    trace.map(([name]) => name),
    ["confirmPassword", "createTask", "taskHistory", "deleteTask"],
  );
});

test("runOnce: done() fails once the run ended → that error, and the task still deleted", async () => {
  const { trace, args } = oneOff({ history: [[], [ended(RUN)]] });
  const failure = new Error("status failed");
  const done = async () => {
    trace.push(["done"]);
    throw failure;
  };
  await assert.rejects(runOnce({ ...args, done, askPassword: passwords("pw") }), (err) => err === failure);
  assert.deepEqual(trace.at(-1), ["deleteTask", 42]);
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
