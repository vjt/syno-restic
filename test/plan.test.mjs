import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  draftFromPlan,
  emptyDraft,
  newPassword,
  packageSources,
  slug,
  toSaveParams,
  validateDraft,
} from "../ui/lib/plan.js";
import { createDsm } from "../ui/lib/dsm.js";
import { fakeFetch } from "./fake-fetch.mjs";

const fixture = (name) => JSON.parse(readFileSync(new URL(`fixtures/dsm/${name}`, import.meta.url), "utf8"));

const ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
const daily = { kind: "weekly", days: [0, 1, 2, 3, 4, 5, 6], hour: 3, minute: 0 };
const isNew = { isNew: true, engineCurrent: true };

// packages.list's shape: two packages on /volume1, three app directories between them.
const packages = [
  { name: "app", dirs: ["/volume1/@appconf/app", "/volume1/@apphome/app"] },
  { name: "wiki", dirs: ["/volume1/@appconf/wiki", "/volume1/@appdata/wiki"] },
];

// A plans.list entry as the API returns it.
const entry = {
  plan: {
    id: "docs",
    name: "Documents",
    repository: "rclone:offsite:backups/nas",
    sources: ["/volume1/@appconf/wiki", "/volume1/docs", "/volume1/@appdata/wiki"],
    excludes: ["*.tmp", " lead", "trail ", "@eaDir"],
    retention: { daily: 7, weekly: 4, monthly: -1, yearly: 0, keep_all: false },
    upload_limit_kib: 2048,
    prune_max_repack: "10G",
    dsm_config: true,
    postgres: true,
    check_subset: "5%",
  },
  destination: "offsite",
  path: "backups/nas",
  sha256: "a".repeat(64),
};

// A new plan's draft with everything set that a save needs.
function complete() {
  return {
    ...emptyDraft(),
    id: "documents",
    name: "Documents",
    destination: "offsite",
    path: "backups/nas",
    password: "correct horse",
    repoState: "ok",
    kit: true,
    sources: ["/volume1/docs"],
  };
}

// The task detail dsm.getTask gives for the fixture's task 6.
async function taskDetail() {
  const { fetch } = fakeFetch(fixture("login.json"), fixture("task-get.json"));
  const dsm = createDsm({ fetch });
  await dsm.start();
  return dsm.getTask(6);
}

// A generator that hands out `stream` in order, as many bytes as asked for.
function bytesFrom(stream) {
  const rest = [...stream];
  return (n) => Uint8Array.from(rest.splice(0, n));
}

test("slug: lower case, runs of other characters as one dash, trimmed", () => {
  assert.equal(slug("My Photos 2026!"), "my-photos-2026");
  assert.equal(slug("  --Docs__and   more--  "), "docs-and-more");
  assert.equal(slug("Città e Perché"), "citta-e-perche");
});

test("slug: «plan» when nothing is left, 32 characters at most, no dash at the cut", () => {
  assert.equal(slug("***"), "plan");
  assert.equal(slug(""), "plan");
  assert.equal(slug("a".repeat(40)), "a".repeat(32));
  assert.equal(slug(`${"a".repeat(31)} b`), "a".repeat(31));
});

test("newPassword: 32 characters of A-Za-z0-9, bytes of 248 and above skipped", () => {
  const stream = [250, ...Array.from({ length: 31 }, (_, i) => i), 248, 255, 247];
  const password = newPassword(bytesFrom(stream));
  assert.equal(password.length, 32);
  assert.ok([...password].every((c) => ALPHABET.includes(c)));
  assert.equal(password, `${ALPHABET.slice(0, 31)}9`);
});

test("newPassword: 32 characters even from a generator that gives more bytes than asked", () => {
  const generous = () => Uint8Array.from({ length: 64 }, (_, i) => i);
  assert.equal(newPassword(generous), ALPHABET.slice(0, 32));
});

test("newPassword throws on a generator that gives no bytes, instead of asking forever", () => {
  let calls = 0;
  // Bounded, so that a newPassword that loops fails the test instead of hanging the run.
  const empty = () => {
    if (++calls > 100) throw new Error("asked again after an empty answer");
    return new Uint8Array(0);
  };
  assert.throws(() => newPassword(empty), /gave no bytes/);
  assert.equal(calls, 1);
});

test("newPassword favours no character: each byte value below 248 gives one, four bytes each", () => {
  let next = 0;
  const cycle = (n) => Uint8Array.from({ length: n }, () => next++ % 256);
  // 31 passwords of 32 characters = 992 = four cycles of the 248 bytes kept.
  const counts = new Map();
  for (let i = 0; i < 31; i++) for (const c of newPassword(cycle)) counts.set(c, (counts.get(c) ?? 0) + 1);
  assert.equal(counts.size, 62);
  assert.ok([...counts.values()].every((n) => n === 16), JSON.stringify(Object.fromEntries(counts)));
});

test("emptyDraft: the defaults", () => {
  const draft = emptyDraft();
  assert.equal(draft.repoState, "unknown");
  assert.equal(draft.kit, false);
  assert.deepEqual(draft.retention, { keepAll: false, daily: 7, weekly: 4, monthly: 12, yearly: 0 });
  assert.equal(draft.pruneMaxRepack, "50G");
  assert.equal(draft.uploadLimitKiB, 0);
  assert.deepEqual(draft.schedule, daily);
  assert.deepEqual(draft.notify, { enable: false, mail: "", onlyOnError: true });
  assert.deepEqual(draft.packages, { mode: "none", chosen: [] });
  assert.deepEqual(draft.sources, []);
  assert.deepEqual(draft.savedSources, []);
  assert.equal(draft.excludes, "");
});

test("emptyDraft: every call is a fresh object", () => {
  const one = emptyDraft();
  one.sources.push("/volume1/docs");
  one.schedule.days.pop();
  one.retention.daily = 1;
  assert.deepEqual(emptyDraft().sources, []);
  assert.deepEqual(emptyDraft().schedule, daily);
  assert.equal(emptyDraft().retention.daily, 7);
});

test("emptyDraft passes validateDraft only once name, destination, path, password, repository, kit and a source are set", () => {
  assert.deepEqual(validateDraft(emptyDraft(), isNew), [
    "err.name",
    "err.id",
    "err.destination",
    "err.path",
    "err.repo",
    "err.password",
    "err.kit",
    "err.sources",
  ]);
  assert.deepEqual(validateDraft(complete(), isNew), []);
  const unset = {
    name: ["err.name", { name: "" }],
    id: ["err.id", { id: "" }],
    destination: ["err.destination", { destination: "" }],
    path: ["err.path", { path: "" }],
    repo: ["err.repo", { repoState: "absent" }],
    password: ["err.password", { password: "" }],
    kit: ["err.kit", { kit: false }],
    sources: ["err.sources", { sources: [] }],
  };
  for (const [what, [key, change]] of Object.entries(unset)) {
    assert.deepEqual(validateDraft({ ...complete(), ...change }, isNew), [key], what);
  }
});

test("validateDraft: the API's limits on name, id, path and password", () => {
  const bad = [
    ["err.name", { name: "   " }],
    ["err.name", { name: "n".repeat(65) }],
    ["err.name", { name: "two\nlines" }],
    ["err.id", { id: "Docs" }],
    ["err.id", { id: "a".repeat(33) }],
    ["err.path", { path: "p".repeat(256) }],
    ["err.path", { path: "back\tups" }],
    ["err.password", { password: "x".repeat(1025) }],
    ["err.password", { password: "line\none" }],
  ];
  for (const [key, change] of bad) assert.deepEqual(validateDraft({ ...complete(), ...change }, isNew), [key], key);
  const good = [{ name: "è".repeat(64) }, { id: "a".repeat(32) }, { path: "p".repeat(255) }, { password: "x".repeat(1024) }];
  for (const change of good) assert.deepEqual(validateDraft({ ...complete(), ...change }, isNew), []);
});

test("validateDraft: the name's limits count what is sent, the spaces at its ends too", () => {
  assert.deepEqual(validateDraft({ ...complete(), name: `  ${"n".repeat(62)}` }, isNew), []);
  assert.deepEqual(validateDraft({ ...complete(), name: ` ${"n".repeat(64)}` }, isNew), ["err.name"]);
  assert.deepEqual(validateDraft({ ...complete(), name: " two\tparts " }, isNew), ["err.name"]);
});

test("validateDraft: the upload limit is a whole number of KiB/s, 0 for none", () => {
  for (const uploadLimitKiB of [0, 1, 2048]) {
    assert.deepEqual(validateDraft({ ...complete(), uploadLimitKiB }, isNew), [], `${uploadLimitKiB}`);
  }
  for (const uploadLimitKiB of [-1, 1.5, NaN, "5"]) {
    assert.deepEqual(validateDraft({ ...complete(), uploadLimitKiB }, isNew), ["err.upload"], `${uploadLimitKiB}`);
  }
});

test("validateDraft: a schedule of days and a time, or a custom one kept as it is", () => {
  const at = (schedule) => validateDraft({ ...complete(), schedule }, isNew);
  assert.deepEqual(at({ kind: "weekly", days: [1, 3], hour: 22, minute: 5 }), []);
  assert.deepEqual(at({ kind: "custom", raw: { date_type: 1 } }), []);
  assert.deepEqual(at({ kind: "weekly", days: [], hour: 3, minute: 0 }), ["err.schedule"]);
  assert.deepEqual(at({ kind: "weekly", days: [1], hour: NaN, minute: 0 }), ["err.schedule"]);
  assert.deepEqual(at({ kind: "weekly", days: [1], hour: 3, minute: 60 }), ["err.schedule"]);
});

test("validateDraft: the keys in their order, the upload limit after retention, the schedule before the address", () => {
  const draft = {
    ...complete(),
    retention: { keepAll: false, daily: 0, weekly: 0, monthly: 0, yearly: 0 },
    uploadLimitKiB: -1,
    schedule: { kind: "weekly", days: [], hour: 3, minute: 0 },
    notify: { enable: true, mail: "x", onlyOnError: true },
  };
  assert.deepEqual(validateDraft(draft, isNew), ["err.retention", "err.upload", "err.schedule", "err.email"]);
});

test("validateDraft: package data alone is a source", () => {
  const base = { ...complete(), sources: [] };
  assert.deepEqual(validateDraft({ ...base, packages: { mode: "all", chosen: [] } }, isNew), []);
  assert.deepEqual(validateDraft({ ...base, packages: { mode: "some", chosen: ["app"] } }, isNew), []);
  assert.deepEqual(validateDraft({ ...base, packages: { mode: "some", chosen: [] } }, isNew), ["err.sources"]);
  assert.deepEqual(validateDraft({ ...base, dsmConfig: true, postgres: true }, isNew), ["err.sources"]);
});

// Review Focus 4: an upgraded package whose engine was not approved again blocks every save.
test("validateDraft: an engine not current comes first", () => {
  assert.deepEqual(validateDraft(complete(), { isNew: true, engineCurrent: false }), ["err.engine"]);
  assert.equal(validateDraft(emptyDraft(), { isNew: true, engineCurrent: false })[0], "err.engine");
  assert.deepEqual(validateDraft(complete(), { isNew: true }), ["err.engine"]);
});

test("validateDraft: a new plan needs the kit", () => {
  assert.deepEqual(validateDraft({ ...complete(), kit: false }, isNew), ["err.kit"]);
});

test("validateDraft: an edit that leaves the repository alone needs neither kit nor password", async () => {
  const original = draftFromPlan(entry, packages, await taskDetail());
  const edit = { isNew: false, engineCurrent: true, original };
  assert.deepEqual(validateDraft(original, edit), []);
  assert.deepEqual(validateDraft({ ...original, excludes: `${original.excludes}\n*.bak`, kit: false }, edit), []);
});

test("validateDraft: an edit that moves the repository or changes its password needs both", async () => {
  const original = draftFromPlan(entry, packages, await taskDetail());
  const edit = { isNew: false, engineCurrent: true, original };
  const moved = { ...original, path: "elsewhere", kit: false };
  assert.deepEqual(validateDraft(moved, edit), ["err.password", "err.kit"]);
  assert.deepEqual(validateDraft({ ...moved, password: "new one" }, edit), ["err.kit"]);
  assert.deepEqual(validateDraft({ ...moved, password: "new one", kit: true }, edit), []);
  assert.deepEqual(validateDraft({ ...original, destination: "cloud", kit: false }, edit), ["err.password", "err.kit"]);
  assert.deepEqual(validateDraft({ ...original, password: "typed again", kit: false }, edit), ["err.kit"]);
});

test("validateDraft: retention must keep something", () => {
  const zero = { keepAll: false, daily: 0, weekly: 0, monthly: 0, yearly: 0 };
  assert.deepEqual(validateDraft({ ...complete(), retention: zero }, isNew), ["err.retention"]);
  assert.deepEqual(validateDraft({ ...complete(), retention: { ...zero, keepAll: true } }, isNew), []);
  assert.deepEqual(validateDraft({ ...complete(), retention: { ...zero, yearly: -1 } }, isNew), []);
  // Keep all ignores the counts: toSaveParams sends them as zero.
  assert.deepEqual(validateDraft({ ...complete(), retention: { ...emptyDraft().retention, keepAll: true } }, isNew), []);
  for (const daily of [-2, 1.5, NaN, "7"]) {
    assert.deepEqual(validateDraft({ ...complete(), retention: { ...zero, daily } }, isNew), ["err.retention"], `${daily}`);
  }
});

test("validateDraft: an address when the run details are mailed", () => {
  const mail = (notify) => validateDraft({ ...complete(), notify }, isNew);
  assert.deepEqual(mail({ enable: true, mail: "x", onlyOnError: true }), ["err.email"]);
  assert.deepEqual(mail({ enable: true, mail: "", onlyOnError: false }), ["err.email"]);
  assert.deepEqual(mail({ enable: true, mail: "admin@example.com", onlyOnError: true }), []);
  assert.deepEqual(mail({ enable: false, mail: "x", onlyOnError: true }), []);
});

test("packageSources: all = the app directories holding the packages' data, once each", () => {
  assert.deepEqual(packageSources(packages, "all", []), ["/volume1/@appconf", "/volume1/@apphome", "/volume1/@appdata"]);
  assert.deepEqual(packageSources([...packages, { name: "zeta", dirs: ["/volume2/@appdata/zeta"] }], "all", []), [
    "/volume1/@appconf",
    "/volume1/@apphome",
    "/volume1/@appdata",
    "/volume2/@appdata",
  ]);
});

test("packageSources: some = the chosen packages' directories; none = nothing", () => {
  assert.deepEqual(packageSources(packages, "some", ["wiki"]), ["/volume1/@appconf/wiki", "/volume1/@appdata/wiki"]);
  assert.deepEqual(packageSources(packages, "some", ["gone"]), []);
  assert.deepEqual(packageSources(packages, "none", ["wiki"]), []);
  assert.deepEqual(packageSources([], "all", []), []);
});

test("toSaveParams: a new plan as plans.save takes it", () => {
  const draft = {
    ...complete(),
    name: "  Documents ",
    sources: ["/volume1/docs", "/volume1/@appconf/app"],
    packages: { mode: "some", chosen: ["app"] },
    dsmConfig: true,
    excludes: "*.tmp\n\n@eaDir\n",
    retention: { keepAll: false, daily: 7, weekly: 4, monthly: -1, yearly: 0 },
    uploadLimitKiB: 1024,
    pruneMaxRepack: "5G",
  };
  assert.deepEqual(toSaveParams(draft, packages, true), {
    create: true,
    plan: {
      id: "documents",
      name: "  Documents ",
      sources: ["/volume1/docs", "/volume1/@appconf/app", "/volume1/@apphome/app"],
      excludes: ["*.tmp", "@eaDir"],
      retention: { daily: 7, weekly: 4, monthly: -1, yearly: 0, keep_all: false },
      upload_limit_kib: 1024,
      prune_max_repack: "5G",
      dsm_config: true,
      postgres: false,
      check_subset: "",
    },
    destination: "offsite",
    path: "backups/nas",
    password: "correct horse",
  });
});

test("toSaveParams: each exclude pattern byte for byte, empty and blank lines dropped", () => {
  const draft = { ...complete(), excludes: "*.tmp\r\n\n lead\ntrail \n  \n\t\n*.bak\t\n" };
  assert.deepEqual(toSaveParams(draft, packages, true).plan.excludes, ["*.tmp", " lead", "trail ", "*.bak\t"]);
});

test("toSaveParams sends the name as typed: a name with spaces at its ends comes back as it was", () => {
  const draft = { ...complete(), name: "  Photos " };
  assert.equal(toSaveParams(draft, packages, true).plan.name, "  Photos ");
  const stored = { ...entry, plan: { ...entry.plan, name: " Documents  " } };
  assert.equal(toSaveParams(draftFromPlan(stored, packages, null), packages, false).plan.name, " Documents  ");
});

test("toSaveParams: keep all sends the counts as zero", () => {
  const draft = { ...complete(), retention: { keepAll: true, daily: 7, weekly: 4, monthly: 12, yearly: 0 } };
  assert.deepEqual(toSaveParams(draft, packages, true).plan.retention, {
    daily: 0,
    weekly: 0,
    monthly: 0,
    yearly: 0,
    keep_all: true,
  });
});

test("toSaveParams: an edit that leaves the repository alone sends empty destination, path and password", async () => {
  const draft = draftFromPlan(entry, packages, await taskDetail());
  const params = toSaveParams({ ...draft, excludes: "*.tmp" }, packages, false);
  assert.equal(params.create, false);
  assert.deepEqual([params.destination, params.path, params.password], ["", "", ""]);
  assert.deepEqual(params.plan.excludes, ["*.tmp"]);
});

test("toSaveParams: an untouched edit sends the sources in their stored order", () => {
  const draft = draftFromPlan(entry, packages, null);
  assert.deepEqual(toSaveParams(draft, packages, false).plan.sources, entry.plan.sources);
  const added = { ...draft, sources: [...draft.sources, "/volume1/photo"] };
  assert.deepEqual(toSaveParams(added, packages, false).plan.sources, [...entry.plan.sources, "/volume1/photo"]);
  const fewer = { ...draft, packages: { mode: "none", chosen: [] } };
  assert.deepEqual(toSaveParams(fewer, packages, false).plan.sources, ["/volume1/docs"]);
});

test("toSaveParams of an untouched edit is the stored plan, field for field", async () => {
  const { repository, ...stored } = entry.plan;
  const draft = draftFromPlan(entry, packages, await taskDetail());
  assert.deepEqual(toSaveParams(draft, packages, false).plan, stored);
});

test("toSaveParams: an edit with a password sends the repository whole", async () => {
  const draft = { ...draftFromPlan(entry, packages, null), path: "elsewhere", password: "new one" };
  const params = toSaveParams(draft, packages, false);
  assert.deepEqual([params.destination, params.path, params.password], ["offsite", "elsewhere", "new one"]);
});

test("draftFromPlan: a plans.list entry with its task", async () => {
  const draft = draftFromPlan(entry, packages, await taskDetail());
  assert.deepEqual(draft, {
    id: "docs",
    name: "Documents",
    destination: "offsite",
    path: "backups/nas",
    password: "",
    repoState: "ok",
    kit: true,
    sources: ["/volume1/docs"],
    savedSources: entry.plan.sources,
    packages: { mode: "some", chosen: ["wiki"] },
    dsmConfig: true,
    postgres: true,
    excludes: "*.tmp\n lead\ntrail \n@eaDir",
    retention: { keepAll: false, daily: 7, weekly: 4, monthly: -1, yearly: 0 },
    uploadLimitKiB: 2048,
    pruneMaxRepack: "10G",
    checkSubset: "5%",
    schedule: daily,
    notify: { enable: true, mail: "admin@example.com", onlyOnError: true },
  });
});

test("draftFromPlan: without a task, emptyDraft's schedule and notification", () => {
  const draft = draftFromPlan(entry, packages, null);
  assert.deepEqual(draft.schedule, emptyDraft().schedule);
  assert.deepEqual(draft.notify, emptyDraft().notify);
});

test("draftFromPlan: a custom schedule stays custom", async () => {
  const detail = await taskDetail();
  const schedule = { ...detail.schedule, repeat_hour: 2 };
  assert.deepEqual(draftFromPlan(entry, packages, { ...detail, schedule }).schedule, { kind: "custom", raw: schedule });
});

test("draftFromPlan: whole app directories are all packages; a package's data only in part stays a plain source", () => {
  const all = {
    ...entry,
    plan: { ...entry.plan, sources: ["/volume1/docs", "/volume1/@appconf", "/volume1/@apphome", "/volume1/@appdata"] },
  };
  const draft = draftFromPlan(all, packages, null);
  assert.deepEqual(draft.packages, { mode: "all", chosen: [] });
  assert.deepEqual(draft.sources, ["/volume1/docs"]);

  const part = { ...entry, plan: { ...entry.plan, sources: ["/volume1/docs", "/volume1/@appconf/app"] } };
  const partial = draftFromPlan(part, packages, null);
  assert.deepEqual(partial.packages, { mode: "none", chosen: [] });
  assert.deepEqual(partial.sources, ["/volume1/docs", "/volume1/@appconf/app"]);
});

test("draftFromPlan: a keep-all plan comes back with emptyDraft's counts behind it", () => {
  const keep = { ...entry, plan: { ...entry.plan, retention: { daily: 0, weekly: 0, monthly: 0, yearly: 0, keep_all: true } } };
  assert.deepEqual(draftFromPlan(keep, packages, null).retention, { ...emptyDraft().retention, keepAll: true });
});

test("toSaveParams then draftFromPlan gives back sources, package mode, excludes and retention", () => {
  const drafts = [
    {
      ...complete(),
      sources: ["/volume1/docs", "/volume1/photo/2026"],
      packages: { mode: "all", chosen: [] },
      excludes: "*.tmp\n@eaDir",
      retention: { keepAll: false, daily: 14, weekly: 8, monthly: -1, yearly: 3 },
    },
    {
      ...complete(),
      sources: ["/volume1/docs"],
      packages: { mode: "some", chosen: ["app", "wiki"] },
      excludes: "",
      retention: { ...emptyDraft().retention, keepAll: true },
    },
    { ...complete(), packages: { mode: "none", chosen: [] } },
  ];
  for (const draft of drafts) {
    const back = draftFromPlan(toSaveParams(draft, packages, true), packages, null);
    for (const field of ["sources", "packages", "excludes", "retention"]) {
      assert.deepEqual(back[field], draft[field], `${draft.packages.mode}: ${field}`);
    }
  }
});
