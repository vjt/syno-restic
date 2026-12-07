// The plan model: the wizard's draft, its checks, and its translation to and from the API's plans. The draft's
// schedule is schedule.js's model; its notification is getTask's `notify`. Limits mirror the API's own checks
// (internal/config), which stay the authority: a save they refuse comes back as a 400 naming the field.

import { fromTask, isWeekly } from "./schedule.js";

const ALPHABET = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
// 248 = 62 · 4: a byte below it maps to each character four ways, so none is favoured; the rest are discarded.
const UNBIASED = 248;
const PASSWORD_LENGTH = 32;
const PLAN_ID = /^[a-z0-9-]{1,32}$/;
const CONTROL = /\p{Cc}/u;
const MAIL = /^[^\s@]+@[^\s@]+$/;
const COUNTS = ["daily", "weekly", "monthly", "yearly"];

const bytes = (s) => new TextEncoder().encode(s).length;
const distinct = (list) => [...new Set(list)];
const parent = (dir) => dir.slice(0, dir.lastIndexOf("/"));

/** A plan id from its name: lower case, accents dropped, other runs as one dash, 32 at most, "plan" if nothing. */
export function slug(name) {
  const id = name
    .normalize("NFKD")
    .replace(/\p{M}/gu, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 32)
    .replace(/-+$/, "");
  return id || "plan";
}

/**
 * A repository password: 32 characters of A-Za-z0-9 from `randomBytes(n) → Uint8Array`, by rejection sampling.
 * Bytes past the 32nd character are ignored; a generator that gives none is an error, not a loop.
 */
export function newPassword(randomBytes) {
  let out = "";
  while (out.length < PASSWORD_LENGTH) {
    const batch = randomBytes(PASSWORD_LENGTH - out.length);
    if (batch.length === 0) throw new Error("newPassword: the generator gave no bytes");
    for (const b of batch) {
      if (b < UNBIASED && out.length < PASSWORD_LENGTH) out += ALPHABET[b % ALPHABET.length];
    }
  }
  return out;
}

/**
 * A new plan's draft. `kit` is true once the recovery kit was downloaded for the draft's repository; `repoState`
 * is repo.probe's state ("unknown" before the probe). `checkSubset` is carried so an edit does not drop it, and
 * `savedSources` is the plan's sources as stored, in their order, so an untouched plan is sent back unchanged.
 */
export function emptyDraft() {
  return {
    id: "",
    name: "",
    destination: "",
    path: "",
    password: "",
    repoState: "unknown",
    kit: false,
    sources: [],
    savedSources: [],
    packages: { mode: "none", chosen: [] },
    dsmConfig: false,
    postgres: false,
    excludes: "",
    retention: { keepAll: false, daily: 7, weekly: 4, monthly: 12, yearly: 0 },
    uploadLimitKiB: 0,
    pruneMaxRepack: "50G",
    checkSubset: "",
    schedule: { kind: "weekly", days: [0, 1, 2, 3, 4, 5, 6], hour: 3, minute: 0 },
    notify: { enable: false, mail: "", onlyOnError: true },
  };
}

/**
 * The sources that back up package data, from packages.list: "all" = the app directories holding them
 * (/volume1/@appconf, …), so packages installed later are in too; "some" = the own directories of the packages
 * named in `chosen`.
 */
export function packageSources(packages, mode, chosen) {
  if (mode === "all") return distinct(packages.flatMap((p) => p.dirs.map(parent)));
  if (mode === "some") return packages.filter((p) => chosen.includes(p.name)).flatMap((p) => p.dirs);
  return [];
}

/**
 * plans.save's parameters. On an edit the repository goes with a password or not at all: empty destination, path
 * and password keep the stored ones, and validateDraft wants a password for a moved repository.
 */
export function toSaveParams(draft, packages, isNew) {
  const { retention: r } = draft;
  const count = (n) => (r.keepAll ? 0 : n);
  const repository = isNew || draft.password !== "";
  const wanted = distinct([...draft.sources, ...packageSources(packages, draft.packages.mode, draft.packages.chosen)]);
  // The stored order first, new sources after: a plan nobody touched keeps its bundle, and its digest.
  const kept = draft.savedSources.filter((s) => wanted.includes(s));
  return {
    create: isNew,
    plan: {
      id: draft.id,
      // As typed, as the patterns: a plan made through the API keeps the spaces at its name's ends.
      name: draft.name,
      sources: [...kept, ...wanted.filter((s) => !kept.includes(s))],
      // A pattern goes as typed: the API takes a leading or trailing space as part of it. A blank line is none.
      excludes: draft.excludes.split(/\r?\n/).filter((line) => line.trim() !== ""),
      retention: {
        daily: count(r.daily),
        weekly: count(r.weekly),
        monthly: count(r.monthly),
        yearly: count(r.yearly),
        keep_all: r.keepAll,
      },
      upload_limit_kib: draft.uploadLimitKiB,
      prune_max_repack: draft.pruneMaxRepack,
      dsm_config: draft.dsmConfig,
      postgres: draft.postgres,
      check_subset: draft.checkSubset,
    },
    destination: repository ? draft.destination : "",
    path: repository ? draft.path : "",
    password: repository ? draft.password : "",
  };
}

/**
 * The draft of a saved plan: `entry` from plans.list (or plans.save's parameters), `taskDetail` from getTask or
 * null. Sources that are package data become the package choice: every app directory of `packages` = "all", every
 * directory of a package = that package chosen; anything else stays a plain source, so nothing is lost on a save.
 */
export function draftFromPlan(entry, packages, taskDetail) {
  const { plan } = entry;
  const empty = emptyDraft();
  let sources = plan.sources;
  let choice = { mode: "none", chosen: [] };
  const appDirs = packageSources(packages, "all", []);
  if (appDirs.length > 0 && appDirs.every((dir) => sources.includes(dir))) {
    choice = { mode: "all", chosen: [] };
    sources = sources.filter((s) => !appDirs.includes(s));
  } else {
    const chosen = packages.filter((p) => p.dirs.length > 0 && p.dirs.every((dir) => sources.includes(dir)));
    if (chosen.length > 0) {
      const dirs = chosen.flatMap((p) => p.dirs);
      choice = { mode: "some", chosen: chosen.map((p) => p.name) };
      sources = sources.filter((s) => !dirs.includes(s));
    }
  }
  const r = plan.retention;
  return {
    id: plan.id,
    name: plan.name,
    destination: entry.destination,
    path: entry.path,
    password: "",
    repoState: "ok",
    kit: true,
    sources,
    savedSources: [...plan.sources],
    packages: choice,
    dsmConfig: plan.dsm_config,
    postgres: plan.postgres,
    excludes: plan.excludes.join("\n"),
    // Keep all carries no counts: behind it, emptyDraft's, for when it is unticked.
    retention: r.keep_all
      ? { ...empty.retention, keepAll: true }
      : { keepAll: false, daily: r.daily, weekly: r.weekly, monthly: r.monthly, yearly: r.yearly },
    uploadLimitKiB: plan.upload_limit_kib,
    pruneMaxRepack: plan.prune_max_repack,
    checkSubset: plan.check_subset,
    schedule: taskDetail ? fromTask(taskDetail.schedule) : empty.schedule,
    notify: taskDetail ? { ...taskDetail.notify } : empty.notify,
  };
}

/**
 * What stops the draft from being saved, as i18n keys in a fixed order ("err.engine" first). `original` is the
 * draft an edit started from: moving the repository wants its password, and a new plan, a moved repository or a
 * changed password want the recovery kit downloaded again. The name is checked as it is sent, with its spaces;
 * the schedule as the task's: days and a time, or a custom one, which goes back as it came.
 */
export function validateDraft(draft, { isNew, engineCurrent, original }) {
  const moved = !isNew && (draft.destination !== original?.destination || draft.path !== original?.path);
  const changed = isNew || moved || draft.password !== original?.password;
  const { name } = draft;
  const r = draft.retention;
  const { mode, chosen } = draft.packages;
  const checks = [
    ["err.engine", engineCurrent !== true],
    ["err.name", name.trim() === "" || [...name].length > 64 || CONTROL.test(name)],
    ["err.id", !PLAN_ID.test(draft.id)],
    ["err.destination", draft.destination === ""],
    ["err.path", draft.path === "" || bytes(draft.path) > 255 || CONTROL.test(draft.path)],
    ["err.repo", draft.repoState !== "ok"],
    [
      "err.password",
      draft.password === ""
        ? isNew || moved
        : bytes(draft.password) > 1024 || CONTROL.test(draft.password),
    ],
    ["err.kit", changed && !draft.kit],
    ["err.sources", draft.sources.length === 0 && mode !== "all" && !(mode === "some" && chosen.length > 0)],
    [
      "err.retention",
      !r.keepAll &&
        (!COUNTS.every((c) => Number.isInteger(r[c]) && r[c] >= -1) || COUNTS.every((c) => r[c] === 0)),
    ],
    ["err.upload", !(Number.isInteger(draft.uploadLimitKiB) && draft.uploadLimitKiB >= 0)],
    ["err.schedule", draft.schedule?.kind !== "custom" && !isWeekly(draft.schedule)],
    ["err.email", draft.notify.enable && !MAIL.test(draft.notify.mail)],
  ];
  return checks.filter(([, failed]) => failed).map(([key]) => key);
}
