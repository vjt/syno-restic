// The engine: the three programs root runs, copied from the package into <state dir>/bin by a script that runs as
// root once an administrator approves it with the password (Decision 7). engine.json, written by build-spk.sh,
// names the digests of the programs the package carries; the API's status names those of the installed ones.

import { runOnce } from "./approve.js";
import { INSTALL_TASK, oneOffTask } from "./tasks.js";

const NAMES = ["syno-restic", "restic", "rclone"];
const STATE_DIR = /^\/volume[0-9]+\/@syno-restic$/;
const SHA256 = /^[0-9a-f]{64}$/;
const PREAMBLE = "#!/bin/sh\nset -eu\nPATH=/sbin:/bin:/usr/sbin:/usr/bin";

const isDigest = (v) => typeof v === "string" && SHA256.test(v);

function checkStateDir(stateDir) {
  if (typeof stateDir !== "string" || !STATE_DIR.test(stateDir)) {
    throw new Error(`state dir ${JSON.stringify(stateDir)}: not /volumeN/@syno-restic`);
  }
}

/** True when each program's digest in engine.json is a digest and the installed one. */
export function isCurrent(engine, status) {
  return NAMES.every((name) => isDigest(engine?.files?.[name]) && engine.files[name] === status?.engine?.[name]);
}

/** "current"; "missing" when no program is installed; else "outdated". */
export function engineState(engine, status) {
  if (isCurrent(engine, status)) return "current";
  return NAMES.every((name) => !status?.engine?.[name]) ? "missing" : "outdated";
}

/**
 * The script that installs the package's programs into <stateDir>/bin: copied into bin.new, checked there against
 * engine.json's digests, made 755, then renamed. bin.new is 700 until the digests check, so a file raced in through a
 * symlink is out of everyone's reach but root's whatever mode its copy has. Throws unless the state dir and each
 * digest match their pattern, since root runs what this returns.
 */
export function installScript(engine, stateDir) {
  checkStateDir(stateDir);
  const sums = NAMES.map((name) => {
    const sum = engine?.files?.[name];
    if (!isDigest(sum)) throw new Error(`${name}: digest not 64 lower-case hex digits`);
    return `${sum}  ${name}`;
  });
  return `${PREAMBLE}
umask 022
root='${stateDir}'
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
${sums.join("\n")}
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
}

/** The script that removes the state dir: engine, approved bundles, cache and logs. Same check as installScript. */
export function removeScript(stateDir) {
  checkStateDir(stateDir);
  return `${PREAMBLE}\nrm -rf '${stateDir}'\n`;
}

/**
 * Installs the package's engine: a one-off root task runs installScript until the API's status shows the package's
 * digests, with runOnce's outcomes; `{blocked: name}` instead, nothing called but Task Scheduler's list, while a
 * one-off task of ours is still there (a second script would race the first over bin.new and bin, or remove what it
 * installs). `now`, `sleep` and `clock` as runOnce's.
 */
export async function installEngine({ api, dsm, engine, stateDir, askPassword }, { now, sleep, clock }) {
  const script = installScript(engine, stateDir);
  const other = oneOffTask(await dsm.planTasks());
  if (other) return { blocked: other.name };
  return runOnce({
    dsm,
    name: INSTALL_TASK,
    script,
    askPassword,
    done: async () => isCurrent(engine, await api.call("status")),
    now,
    sleep,
    clock,
  });
}
