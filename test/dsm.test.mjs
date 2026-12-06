import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createDsm, DsmError } from "../ui/lib/dsm.js";
import { errorText } from "../ui/lib/dom.js";
import { setLang } from "../ui/lib/i18n.js";
import { fakeFetch, httpError, networkError } from "./fake-fetch.mjs";

const fixture = (name) => JSON.parse(readFileSync(new URL(`fixtures/dsm/${name}`, import.meta.url), "utf8"));
const ok = (data) => (data === undefined ? { success: true } : { success: true, data });
const fail = (code) => ({ success: false, error: { code } });

// A dsm that has read its token (login.json: "TOKEN"); `calls[0]` is that login.cgi request.
async function started(...replies) {
  const { fetch, calls } = fakeFetch(fixture("login.json"), ...replies);
  const dsm = createDsm({ fetch });
  await dsm.start();
  return { dsm, calls };
}

// The parameters of a recorded entry.cgi request other than api, method and version, JSON-decoded.
function params(form) {
  const out = {};
  for (const [k, v] of form) if (!["api", "method", "version"].includes(k)) out[k] = JSON.parse(v);
  return out;
}

function assertApi(form, api, method, version) {
  assert.equal(form.get("api"), api);
  assert.equal(form.get("method"), method);
  assert.equal(form.get("version"), String(version));
}

const isDsmError = (code) => (err) => err instanceof DsmError && err.code === code;

const command = `/volume1/@syno-restic/bin/syno-restic run backup docs --sha256 ${"a".repeat(64)}`;
const spec = {
  name: "syno-restic docs",
  enable: true,
  schedule: fixture("task-get.json").data.schedule,
  script: command,
  notify: { enable: true, mail: "admin@example.com", onlyOnError: false },
};
const specParams = {
  name: "syno-restic docs",
  owner: "root",
  enable: true,
  type: "script",
  schedule: spec.schedule,
  extra: { script: command, notify_enable: true, notify_if_error: false, notify_mail: "admin@example.com" },
  SynoConfirmPWToken: "CONFIRM",
};

test("start reads the session's SynoToken from login.cgi and every call sends it", async () => {
  const { dsm, calls } = await started(ok({ tasks: [] }));
  assert.equal(calls[0].url, "/webman/login.cgi");
  assert.equal(calls[0].init.method ?? "GET", "GET");
  assert.equal(calls[0].init.credentials, "same-origin");
  assert.equal(calls[0].init.cache, "no-store");
  assert.equal(dsm.token(), "TOKEN");
  await dsm.call("SYNO.Core.TaskScheduler", "list", 3);
  const { url, init } = calls[1];
  assert.equal(url, "/webapi/entry.cgi");
  assert.equal(init.method, "POST");
  assert.equal(init.credentials, "same-origin");
  assert.equal(init.headers["Content-Type"], "application/x-www-form-urlencoded");
  assert.equal(init.headers["X-SYNO-TOKEN"], "TOKEN");
});

test("start without a DSM session is DsmError 119", async () => {
  const { fetch } = fakeFetch(fixture("login-nosession.json"));
  const dsm = createDsm({ fetch });
  await assert.rejects(dsm.start(), isDsmError(119));
  assert.equal(dsm.token(), "");
});

test("call JSON-encodes every value but api, method and version", async () => {
  const { dsm, calls } = await started(ok({}));
  await dsm.call("SYNO.Core.TaskScheduler.Root", "create", 4, { owner: "root", enable: false, tasks: [{ id: 6 }] });
  const raw = calls[1].init.body;
  assert.match(raw, /(^|&)api=SYNO\.Core\.TaskScheduler\.Root(&|$)/);
  assert.match(raw, /(^|&)method=create(&|$)/);
  assert.match(raw, /(^|&)version=4(&|$)/);
  assert.match(raw, /(^|&)owner=%22root%22(&|$)/);
  assert.match(raw, /(^|&)enable=false(&|$)/);
  assert.match(raw, /(^|&)tasks=%5B%7B%22id%22%3A6%7D%5D(&|$)/);
});

test("call returns data, or {} when DSM sends none", async () => {
  const { dsm } = await started(ok({ id: 6 }), ok());
  assert.deepEqual(await dsm.call("SYNO.Core.TaskScheduler", "get", 4, { id: 6 }), { id: 6 });
  assert.deepEqual(await dsm.call("SYNO.Core.TaskScheduler", "run", 2, { tasks: [] }), {});
});

test("an error reply is a DsmError with DSM's code, after one request", async () => {
  const { dsm, calls } = await started(fail(152));
  await assert.rejects(dsm.createTask(spec, "CONFIRM"), isDsmError(152));
  assert.equal(calls.length, 2);
});

test("an HTTP error is DsmError 0", async () => {
  const { dsm, calls } = await started(httpError(500));
  await assert.rejects(dsm.call("SYNO.Core.TaskScheduler", "list", 3), isDsmError(0));
  assert.equal(calls.length, 2);
});

test("a fetch that fails is DsmError 0, the call not repeated", async () => {
  const { dsm, calls } = await started(networkError());
  await assert.rejects(dsm.call("SYNO.Core.TaskScheduler", "list", 3), isDsmError(0));
  assert.equal(calls.length, 2);
  const { fetch } = fakeFetch(networkError());
  await assert.rejects(createDsm({ fetch }).start(), isDsmError(0));
});

// Review Focus 1: the DSM session ended while a form was open.
for (const code of [105, 106, 107, 119]) {
  test(`a ${code} reply reads the token again and repeats the call once`, async () => {
    const { fetch, calls } = fakeFetch(
      { SynoToken: "OLD", result: "success", success: true },
      fail(code),
      fixture("login.json"),
      ok({ tasks: [] }),
    );
    const dsm = createDsm({ fetch });
    await dsm.start();
    assert.deepEqual(await dsm.call("SYNO.Core.TaskScheduler", "list", 3), { tasks: [] });
    const after = calls.slice(1);
    assert.equal(after.length, 3);
    assert.equal(after[0].init.headers["X-SYNO-TOKEN"], "OLD");
    assert.equal(after[1].url, "/webman/login.cgi");
    assert.equal(after[2].url, "/webapi/entry.cgi");
    assertApi(after[2].form, "SYNO.Core.TaskScheduler", "list", 3);
    assert.equal(after[2].init.headers["X-SYNO-TOKEN"], "TOKEN");
    assert.equal(dsm.token(), "TOKEN");
  });
}

test("a 119 with the session gone is DsmError 119, the call not repeated", async () => {
  const { dsm, calls } = await started(fail(119), fixture("login-nosession.json"));
  await assert.rejects(dsm.call("SYNO.Core.TaskScheduler", "list", 3), isDsmError(119));
  assert.equal(calls.length, 3);
  assert.equal(calls[2].url, "/webman/login.cgi");
});

test("a session error on the repeated call is not retried again", async () => {
  const { dsm, calls } = await started(fail(119), fixture("login.json"), fail(119));
  await assert.rejects(dsm.call("SYNO.Core.TaskScheduler", "list", 3), isDsmError(119));
  assert.equal(calls.length, 4);
});

test("confirmPassword posts PasswordConfirm auth v2 and returns SynoConfirmPWToken", async () => {
  const { dsm, calls } = await started(ok({ SynoConfirmPWToken: "CONFIRM" }));
  assert.equal(await dsm.confirmPassword("pw"), "CONFIRM");
  assertApi(calls[1].form, "SYNO.Core.User.PasswordConfirm", "auth", 2);
  assert.deepEqual(params(calls[1].form), { password: "pw" });
});

// DSM's reply to a wrong password, measured on DSM 7.2.2: one request, and 3121 is no session code to renew on.
test("confirmPassword: a wrong password is DsmError 3121 «wrong_password» after one request, and reads so", async () => {
  const { dsm, calls } = await started(fail(3121));
  let refused;
  await assert.rejects(dsm.confirmPassword("wrong"), (err) => {
    refused = err;
    return isDsmError(3121)(err) && err.key === "wrong_password";
  });
  assert.equal(calls.length, 2);
  setLang("en");
  assert.equal(errorText(refused), "Wrong password.");
  setLang("it");
  assert.equal(errorText(refused), "Password errata.");
  setLang("en");
});

test("a 3121 from any call but PasswordConfirm keeps its code", async () => {
  const { dsm } = await started(fail(3121), fail(152));
  let other;
  await assert.rejects(dsm.createTask(spec, "CONFIRM"), (err) => {
    other = err;
    return isDsmError(3121)(err) && !err.key;
  });
  setLang("en");
  assert.equal(errorText(other), "Error 3121");
  // Any other refusal of PasswordConfirm keeps its code too.
  await assert.rejects(dsm.confirmPassword("pw"), (err) => isDsmError(152)(err) && !err.key);
});

test("createTask posts TaskScheduler.Root create v4: a root script task, its notification, the token", async () => {
  const { dsm, calls } = await started(ok({ id: 6 }));
  assert.equal(await dsm.createTask(spec, "CONFIRM"), 6);
  assertApi(calls[1].form, "SYNO.Core.TaskScheduler.Root", "create", 4);
  assert.deepEqual(params(calls[1].form), specParams);
});

test("setTask posts TaskScheduler.Root set v4 with the task's id", async () => {
  const { dsm, calls } = await started(ok());
  await dsm.setTask(6, spec, "CONFIRM");
  assertApi(calls[1].form, "SYNO.Core.TaskScheduler.Root", "set", 4);
  assert.deepEqual(params(calls[1].form), { id: 6, ...specParams });
});

test("runTask and deleteTask post TaskScheduler v2 with the root task", async () => {
  const { dsm, calls } = await started(ok(), ok());
  await dsm.runTask(6);
  await dsm.deleteTask(6);
  assertApi(calls[1].form, "SYNO.Core.TaskScheduler", "run", 2);
  assertApi(calls[2].form, "SYNO.Core.TaskScheduler", "delete", 2);
  for (const { form } of calls.slice(1)) {
    assert.equal(form.get("tasks"), '[{"id":6,"real_owner":"root"}]');
    assert.deepEqual([...form.keys()].sort(), ["api", "method", "tasks", "version"]);
  }
});

// get_history_status_list v1 as measured on DSM 7.2.2 from an admin session: newest first, `stop_time` empty while
// the run goes on, `timestamp` epoch seconds as a string.
const history = [
  { exit_code: 0, exit_type: "running", start_time: "2026-12-06 12:42:11", stop_time: "", timestamp: "1796557331" },
  {
    exit_code: 1,
    exit_type: "normal",
    start_time: "2026-12-05 04:00:00",
    stop_time: "2026-12-05 04:00:02",
    timestamp: "1796439602",
  },
  {
    exit_code: 15,
    exit_type: "by_signal",
    start_time: "2026-12-04 04:00:00",
    stop_time: "2026-12-04 04:01:00",
    timestamp: "1796353260",
  },
  {
    exit_code: 0,
    exit_type: "normal",
    start_time: "2026-12-03 04:00:00",
    stop_time: "2026-12-03 04:00:05",
    timestamp: "1796266805",
  },
];

test("taskHistory reads get_history_status_list v1: each run, newest first, whether it ended and how", async () => {
  const { dsm, calls } = await started(ok(history));
  assert.deepEqual(await dsm.taskHistory(42), [
    { timestamp: "1796557331", ended: false, exitCode: 0, signalled: false },
    { timestamp: "1796439602", ended: true, exitCode: 1, signalled: false },
    { timestamp: "1796353260", ended: true, exitCode: 15, signalled: true },
    { timestamp: "1796266805", ended: true, exitCode: 0, signalled: false },
  ]);
  assertApi(calls[1].form, "SYNO.Core.TaskScheduler", "get_history_status_list", 1);
  assert.deepEqual(params(calls[1].form), { id: 42 });
});

test("taskHistory: a task that never ran, or no such task, has no runs; a reply that is no list is DsmError 0", async () => {
  const { dsm } = await started(ok([]), ok());
  assert.deepEqual(await dsm.taskHistory(42), []);
  await assert.rejects(dsm.taskHistory(42), isDsmError(0));
});

test("planTasks lists root script tasks from list v3, the script without «Run: »", async () => {
  const { dsm, calls } = await started(fixture("tasks-list.json"));
  assert.deepEqual(await dsm.planTasks(), [
    { id: 6, name: "syno-restic docs", enable: true, nextRun: "2026-12-03 03:00", script: command },
  ]);
  assertApi(calls[1].form, "SYNO.Core.TaskScheduler", "list", 3);
});

test("planTasks leaves out a root task of another type and one whose real owner is not root", async () => {
  const list = fixture("tasks-list.json");
  const six = list.data.tasks.find((t) => t.id === 6);
  list.data.tasks.push({ ...six, id: 2, type: "custom" }, { ...six, id: 3, real_owner: "admin" });
  const { dsm } = await started(list);
  assert.deepEqual((await dsm.planTasks()).map((t) => t.id), [6]);
});

test("planTasks cuts DSM's action prefix by its shape, whatever the language", async () => {
  const list = fixture("tasks-list.json");
  const six = list.data.tasks.find((t) => t.id === 6);
  list.data.tasks = [
    { ...six, id: 2, action: `Esegui: ${command}` },
    { ...six, id: 3, action: `Exécuter : ${command}` },
  ];
  list.data.total = 2;
  const { dsm } = await started(list);
  assert.deepEqual((await dsm.planTasks()).map((t) => [t.id, t.script]), [[2, command], [3, command]]);
});

test("planTasks refuses a list shorter than DSM's total", async () => {
  const list = fixture("tasks-list.json");
  list.data.total = list.data.tasks.length + 1;
  const { dsm } = await started(list);
  await assert.rejects(dsm.planTasks(), isDsmError(0));
});

test("getTask reads get v4: the schedule as DSM returns it, the script and the notification", async () => {
  const reply = fixture("task-get.json");
  const { dsm, calls } = await started(reply);
  assert.deepEqual(await dsm.getTask(6), {
    id: 6,
    name: "syno-restic docs",
    enable: true,
    schedule: reply.data.schedule,
    script: command,
    notify: { enable: true, mail: "admin@example.com", onlyOnError: true },
  });
  assertApi(calls[1].form, "SYNO.Core.TaskScheduler", "get", 4);
  assert.deepEqual(params(calls[1].form), { id: 6 });
});

test("getTask maps notify_enable and notify_if_error each to its own field", async () => {
  const reply = fixture("task-get.json");
  Object.assign(reply.data.extra, { notify_enable: false, notify_if_error: true, notify_mail: "" });
  const { dsm } = await started(reply);
  assert.deepEqual((await dsm.getTask(6)).notify, { enable: false, mail: "", onlyOnError: true });
});

test("listShares asks list_share v2 for real paths and returns name and real path", async () => {
  const { dsm, calls } = await started(fixture("shares.json"));
  const shares = await dsm.listShares();
  assertApi(calls[1].form, "SYNO.FileStation.List", "list_share", 2);
  assert.deepEqual(params(calls[1].form), { additional: ["real_path"] });
  assert.deepEqual(shares[0], { name: "docs", path: "/volume1/docs" });
  assert.equal(shares.length, 4);
  for (const s of shares) assert.match(s.path, /^\/volume\d+\//);
});

test("listDirs asks list v2 for the folders of a virtual path, with their real paths", async () => {
  const { dsm, calls } = await started(fixture("dirs.json"));
  const dirs = await dsm.listDirs("/docs");
  assertApi(calls[1].form, "SYNO.FileStation.List", "list", 2);
  assert.deepEqual(params(calls[1].form), { folder_path: "/docs", filetype: "dir", additional: ["real_path"] });
  assert.deepEqual(dirs, [
    { name: "2025", virtual: "/docs/2025", path: "/volume1/docs/2025" },
    { name: "2026", virtual: "/docs/2026", path: "/volume1/docs/2026" },
  ]);
});
