import { test } from "node:test";
import assert from "node:assert/strict";
import * as engineJs from "../ui/lib/engine.js";
import { isCurrent, engineState, installScript, removeScript } from "../ui/lib/engine.js";
import { INSTALL_TASK, REMOVE_TASK } from "../ui/lib/tasks.js";

const A = "a".repeat(64);
const B = "b".repeat(64);
const C = "c".repeat(64);
const D = "d".repeat(64);
const engine = { version: "0.2.0", arch: "x86_64", files: { "syno-restic": A, restic: B, rclone: C } };
const status = (files) => ({ version: "0.2.0", user: "admin", state_dir: "/volume1/@syno-restic", engine: files });
const withFile = (name, sum) => ({ ...engine, files: { ...engine.files, [name]: sum } });

// The plan's script for engine's digests and /volume1/@syno-restic, with bin.new made 700 and widened to 755 only once
// the digests check: until then no copy is reachable by anyone but root, whatever its mode, so a file raced in
// through a symlink stays unreadable.
const INSTALL = `#!/bin/sh
set -eu
PATH=/sbin:/bin:/usr/sbin:/usr/bin
umask 022
root='/volume1/@syno-restic'
src=/var/packages/syno-restic/target/bin
mkdir -p "$root"
chown root:root "$root"
chmod 711 "$root"
rm -rf "$root/bin.new"
mkdir -m 700 "$root/bin.new"
for f in syno-restic restic rclone; do
  if [ ! -f "$src/$f" ] || [ -L "$src/$f" ]; then exit 1; fi
  cp "$src/$f" "$root/bin.new/$f"
done
chown -R root:root "$root/bin.new"
cd "$root/bin.new"
cat > SHA256SUMS <<'EOF'
${A}  syno-restic
${B}  restic
${C}  rclone
EOF
chmod 644 SHA256SUMS
sha256sum -c SHA256SUMS || { cd /; rm -rf "$root/bin.new"; exit 1; }
chmod 755 . syno-restic restic rclone
cd "$root"
rm -rf bin.old
if [ -d bin ]; then mv bin bin.old; fi
mv bin.new bin
rm -rf bin.old
`;

test("isCurrent: the installed digests are the package's", () => {
  assert.equal(isCurrent(engine, status({ "syno-restic": A, restic: B, rclone: C })), true);
});

test("isCurrent: an upgraded package against the engine installed before it (Review Focus 4)", () => {
  assert.equal(isCurrent(engine, status({ "syno-restic": D, restic: B, rclone: C })), false);
  assert.equal(isCurrent(engine, status({ "syno-restic": A, restic: B, rclone: D })), false);
});

test("isCurrent: an empty digest on either side is never current", () => {
  assert.equal(isCurrent(engine, status({ "syno-restic": A, restic: "", rclone: C })), false);
  assert.equal(isCurrent(withFile("restic", ""), status({ "syno-restic": A, restic: "", rclone: C })), false);
  assert.equal(isCurrent(engine, status({ "syno-restic": "", restic: "", rclone: "" })), false);
});

test("engineState: missing, outdated, current", () => {
  assert.equal(engineState(engine, status({ "syno-restic": "", restic: "", rclone: "" })), "missing");
  assert.equal(engineState(engine, status({ "syno-restic": D, restic: B, rclone: C })), "outdated");
  assert.equal(engineState(engine, status({ "syno-restic": A, restic: "", rclone: C })), "outdated");
  assert.equal(engineState(engine, status({ "syno-restic": A, restic: B, rclone: C })), "current");
});

test("installScript is the plan's script with the digests and the state dir filled in", () => {
  const script = installScript(engine, "/volume1/@syno-restic");
  assert.equal(script, INSTALL);
  const sums = script.split("\n").filter((line) => /^[0-9a-f]{64} {2}/.test(line));
  assert.deepEqual(sums, [`${A}  syno-restic`, `${B}  restic`, `${C}  rclone`]);
  assert.ok(script.includes("\nroot='/volume1/@syno-restic'\n"));
  assert.ok(installScript(engine, "/volume2/@syno-restic").includes("\nroot='/volume2/@syno-restic'\n"));
});

test("installScript: bin.new is born 700 and nothing widens it before the digests check", () => {
  const lines = installScript(engine, "/volume1/@syno-restic").split("\n");
  const made = lines.filter((line) => /^mkdir .*bin\.new/.test(line));
  assert.deepEqual(made, ['mkdir -m 700 "$root/bin.new"']);
  const check = lines.findIndex((line) => line.startsWith("sha256sum -c "));
  // Every chmod 7xx but the state dir's own 711 is on bin.new or what is in it.
  const widen = lines.findIndex((line) => /^chmod 7/.test(line) && line !== 'chmod 711 "$root"');
  assert.ok(check > 0 && widen > check, `chmod at line ${widen}, sha256sum -c at line ${check}`);
  assert.equal(lines[widen], "chmod 755 . syno-restic restic rclone");
});

test("installScript refuses a state dir that is not /volumeN/@syno-restic", () => {
  for (const dir of ["/volume1/@syno-restic; reboot", "/", "", "/volume1/@syno-restic/", "/volume1", undefined]) {
    assert.throws(() => installScript(engine, dir), Error, JSON.stringify(dir));
  }
});

test("installScript refuses a digest that is not 64 lower-case hex digits", () => {
  for (const sum of ["a".repeat(63), "A".repeat(64), `${"a".repeat(63)}A`, `${A}\n`, "", undefined]) {
    assert.throws(() => installScript(withFile("restic", sum), "/volume1/@syno-restic"), Error, JSON.stringify(sum));
  }
  assert.throws(() => installScript({ version: "0.2.0" }, "/volume1/@syno-restic"), Error);
});

test("removeScript: the same three first lines, then the state dir removed", () => {
  const script = removeScript("/volume1/@syno-restic");
  assert.ok(script.trimEnd().endsWith("rm -rf '/volume1/@syno-restic'"));
  assert.equal(script, "#!/bin/sh\nset -eu\nPATH=/sbin:/bin:/usr/sbin:/usr/bin\nrm -rf '/volume1/@syno-restic'\n");
});

test("removeScript refuses a state dir that is not /volumeN/@syno-restic", () => {
  for (const dir of ["/volume1", "/", "/volume1/@syno-restic; reboot", "/volume1/@syno-restic/.."]) {
    assert.throws(() => removeScript(dir), Error, JSON.stringify(dir));
  }
});

// installEngine with a ctx whose DSM and API record each call in `trace`: Task Scheduler lists `listed`; the one-off
// task's history has no run before it runs, then one that ended with 0; status shows the package's engine.
function installCtx(listed) {
  const trace = [];
  let reads = 0;
  const replies = {
    planTasks: listed,
    confirmPassword: "CONFIRM",
    createTask: 42,
    taskHistory: () => (reads++ === 0 ? [] : [{ timestamp: "1796557331", ended: true, exitCode: 0, signalled: false }]),
    status: status(engine.files),
  };
  const answer = async (name, ...args) => {
    trace.push([name, ...args]);
    const reply = replies[name];
    return typeof reply === "function" ? reply(...args) : reply;
  };
  const dsm = {};
  for (const name of ["planTasks", "confirmPassword", "createTask", "runTask", "deleteTask", "taskHistory"]) {
    dsm[name] = (...args) => answer(name, ...args);
  }
  const ctx = {
    api: { call: (method) => answer(method) },
    dsm,
    engine,
    stateDir: "/volume1/@syno-restic",
    askPassword: () => answer("askPassword").then(() => "pw"),
  };
  return { ctx, trace };
}

function fakeTime() {
  let time = 0;
  return { sleep: async (ms) => void (time += ms), clock: () => time, now: new Date(2026, 11, 6, 12, 0) };
}

const planTask = {
  id: 6,
  name: "syno-restic docs",
  enable: true,
  nextRun: "2026-12-07 03:00",
  script: `/volume1/@syno-restic/bin/syno-restic run backup docs --sha256 ${A}`,
};

test("installEngine: Task Scheduler read first, then a one-off task runs the install script until status agrees", async () => {
  const { ctx, trace } = installCtx([planTask]);
  assert.equal(await engineJs.installEngine(ctx, fakeTime()), "done");
  assert.deepEqual(
    trace.map(([name]) => name),
    [
      "planTasks",
      "askPassword",
      "confirmPassword",
      "createTask",
      "taskHistory",
      "runTask",
      "taskHistory",
      "status",
      "deleteTask",
    ],
  );
  const [, spec] = trace.find(([name]) => name === "createTask");
  assert.equal(spec.name, INSTALL_TASK);
  assert.equal(spec.script, INSTALL);
  assert.equal(spec.enable, false);
});

// The one-off task stays in Task Scheduler while its run goes on (runOnce's "running"): a second script would race
// it over bin.new and bin, or remove what it installs.
test("installEngine: a one-off task of ours still in Task Scheduler: refused, naming it, before the password", async () => {
  for (const name of [INSTALL_TASK, REMOVE_TASK]) {
    const oneOff = { id: 9, name, enable: false, nextRun: "2026-12-07 00:00", script: "#!/bin/sh set -eu" };
    const { ctx, trace } = installCtx([planTask, oneOff]);
    assert.deepEqual(await engineJs.installEngine(ctx, fakeTime()), { blocked: name });
    assert.deepEqual(trace, [["planTasks"]]);
  }
});
