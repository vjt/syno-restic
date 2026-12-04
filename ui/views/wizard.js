// The plan wizard's page: a new plan, or a saved one, in five steps (name and destination, repository, what to back
// up, rules, schedule), then the save and the approval of the plan's task [pin]. Next waits until saveKeys reports
// nothing of the step on screen; Save waits until it reports nothing at all. The logic is ui/lib/wizard.js's.

import { errorText, h } from "../lib/dom.js";
import { draftFromPlan, emptyDraft, slug } from "../lib/plan.js";
import { describe } from "../lib/schedule.js";
import {
  STEPS,
  adoptTask,
  editRepository,
  integer,
  keyStep,
  kitParams,
  parseTime,
  probed,
  refusalStep,
  refusalText,
  repositoryView,
  saveKeys,
  savePlan,
  stepKeys,
} from "../lib/wizard.js";

const COUNTS = ["daily", "weekly", "monthly", "yearly"];
const PACKAGE_MODES = ["none", "all", "some"];
// Monday first; DSM counts the days from Sunday, 0.
const WEEK = [1, 2, 3, 4, 5, 6, 0];
// How long the address of a downloaded kit lives: long enough for the browser to take the file.
const KIT_URL_MS = 1000;

const pad = (n) => String(n).padStart(2, "0");
const randomBytes = (n) => crypto.getRandomValues(new Uint8Array(n));

/** A line of text; `kind` is "error" or "warn". */
const note = (text, kind = "") => h("p", { class: kind ? `message ${kind}` : "message" }, text);
const button = (text, onclick, kind = null) => h("button", { type: "button", class: kind, onclick }, text);
const buttons = (...items) => h("div", { class: "buttons start" }, ...items);
const group = (legend, ...children) => h("fieldset", { class: "group" }, h("legend", {}, legend), ...children);
const labelled = (text, control, hint = null) => h("label", {}, text, control, hint && h("small", {}, hint));

function check(text, checked, onChange, { hint = null, disabled = false, type = "checkbox", name = null } = {}) {
  const input = h("input", { type, name, checked, disabled, onchange: (e) => onChange(e.target.checked) });
  return h("label", { class: "check" }, input, text, hint && h("small", {}, hint));
}

/** `text` given to the browser to save as `filename`, from a link in `container` (outside a modal dialog is inert). */
function saveFile(container, filename, text) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
  const link = h("a", { href: url, download: filename, hidden: true });
  container.append(link);
  link.click();
  link.remove();
  // The kit holds the repository's password: its address goes once the browser has the file.
  setTimeout(() => URL.revokeObjectURL(url), KIT_URL_MS);
}

/**
 * The wizard for a new plan (`entry` null) or for `entry` of plans.list with its task (matchPlans's, or null).
 * Resolves once it closes: "saved" (the plan written, its task approved), "pending" (written, the approval cancelled
 * or failed [pin]) or "closed" (nothing written).
 */
export function openWizard(ctx, entry, task) {
  const { api, dsm, t } = ctx;
  const isNew = !entry;
  return new Promise((resolve) => {
    let result = "closed";
    let step = 1;
    let busy = false;
    let draft = null;
    let original = null; // an edit's draft as it opened
    let packages = [];
    let destinations = [];
    let shares = null; // listShares, read the first time step 3 shows
    let sharesFailed = "";
    let sharesReading = false;
    let browse = { trail: [], dirs: null }; // «a folder inside…»: the folders walked into, the last one's folders
    let idTouched = !isNew; // the plan ID no longer follows the name
    let changing = false; // an edit's «Change repository» was pressed
    let written = false; // a save went through: the next one replaces the plan
    let adopted = null; // adoptTask's lookup for the plan's id, made on reaching the last step
    let kitFile = "";

    const heading = h("p", { class: "step" });
    const body = h("fieldset", { class: "body" });
    const status = h("p", { class: "message", role: "status" });
    const errors = h("div", { class: "errors" });
    const cancel = button(t("button.cancel"), () => dialog.close());
    const back = button(t("button.back"), () => go(step - 1));
    const next = button(t("button.next"), () => go(step + 1), "primary");
    const save = button(t("button.save"), onSave, "primary");
    const dialog = h(
      "dialog",
      { class: "wizard" },
      h("h2", {}, isNew ? t("plans.new") : t("wizard.edit", { name: entry.plan.name })),
      heading,
      body,
      status,
      errors,
      h("div", { class: "buttons" }, cancel, back, next, save),
    );
    const views = [null, nameStep, repositoryStep, sourcesStep, rulesStep, scheduleStep];
    // While a call is out, Escape does not close the wizard: its outcome is shown here.
    dialog.addEventListener("cancel", (event) => busy && event.preventDefault());
    dialog.addEventListener("close", () => {
      body.replaceChildren(); // the repository password's field with it
      draft = original = null;
      dialog.remove();
      resolve(result);
    });
    document.body.append(dialog);
    dialog.showModal();
    load();

    /** The packages, the destinations and, for an edit, its task's schedule; then step 1. */
    async function load() {
      for (const b of [back, next, save]) b.hidden = true;
      body.replaceChildren(note(t("wizard.reading")));
      try {
        const [listedPackages, listedDestinations, detail] = await Promise.all([
          api.call("packages.list"),
          api.call("destinations.list"),
          task ? dsm.getTask(task.id) : null,
        ]);
        if (!dialog.open) return;
        packages = listedPackages.packages ?? [];
        destinations = (listedDestinations.destinations ?? []).map((d) => d.name);
        original = isNew ? null : draftFromPlan(entry, packages, detail);
        draft = original ?? emptyDraft();
      } catch (err) {
        body.replaceChildren(note(t("wizard.load_failed", { error: errorText(err) }), "error"));
        return;
      }
      go(1);
    }

    function go(to) {
      step = Math.min(Math.max(to, 1), STEPS);
      heading.textContent = t("wizard.step", { n: step, total: STEPS, title: t(`wizard.step.${step}`) });
      say("");
      render();
      if (step === 3 && shares === null && !sharesReading) loadShares();
      if (step === STEPS && !adoptedNow()) adopt();
    }

    /** The plan has its own task, or the lookup of its current id went through: Save may write the task. */
    function adoptedNow() {
      return task != null || adopted?.id === draft.id;
    }

    function render() {
      if (!draft) return; // closed, or not loaded
      body.replaceChildren(...views[step]().flat().filter((node) => node != null && node !== false));
      update();
    }

    /** The keys holding back the step on screen, as text, and the buttons that follow them. */
    function update() {
      if (!draft) return;
      const keys = saveKeys(draft, { isNew, engineCurrent: ctx.engineCurrent, original, task, adopted });
      const held = stepKeys(keys, step);
      errors.replaceChildren(...held.map((key) => note(t(key))));
      body.disabled = busy;
      cancel.disabled = busy;
      back.hidden = step === 1;
      back.disabled = busy;
      next.hidden = step === STEPS;
      next.disabled = busy || held.length > 0;
      save.hidden = step !== STEPS;
      save.disabled = busy || keys.length > 0;
    }

    function say(text, kind = "") {
      status.className = kind ? `message ${kind}` : "message";
      status.textContent = text;
    }

    function set(changes) {
      draft = { ...draft, ...changes };
      update();
    }

    /** A change of the repository; step 2 is drawn again when what it shows changes with it. */
    function changeRepository(changes) {
      const shown = view();
      ({ draft, changing } = editRepository({ draft, changing }, changes, original));
      if (!draft.kit) kitFile = "";
      if (step === 2 && view() !== shown) render();
      else update();
    }

    /** A call made from a step: the step and the buttons disabled meanwhile, its failure under the step. */
    async function run(progress, work) {
      busy = true;
      say(progress);
      update();
      try {
        await work();
        say("");
      } catch (err) {
        say(errorText(err), "error");
      } finally {
        busy = false;
        render();
      }
    }

    // Step 1: name and destination.

    function nameStep() {
      const fixedId = !isNew || written;
      const id = h("input", {
        name: "id",
        value: draft.id,
        readonly: fixedId,
        autocomplete: "off",
        spellcheck: "false",
        oninput: (e) => {
          idTouched = true;
          set({ id: e.target.value });
        },
      });
      const name = h("input", {
        name: "name",
        value: draft.name,
        autocomplete: "off",
        oninput: (e) => {
          const value = e.target.value;
          if (idTouched) return set({ name: value });
          set({ name: value, id: slug(value) });
          id.value = draft.id;
        },
      });
      const path = h("input", {
        name: "path",
        value: draft.path,
        autocomplete: "off",
        spellcheck: "false",
        oninput: (e) => changeRepository({ path: e.target.value }),
      });
      return [
        labelled(t("wizard.field.name"), name),
        labelled(t("wizard.field.id"), id, fixedId ? null : t("wizard.hint.id")),
        destinationField(),
        labelled(t("wizard.field.path"), path),
      ];
    }

    function destinationField() {
      const names = destinations.includes(draft.destination) || !draft.destination
        ? destinations
        : [draft.destination, ...destinations];
      if (names.length === 0) return note(t("wizard.no_destinations"), "warn");
      const select = h(
        "select",
        { name: "destination", onchange: (e) => changeRepository({ destination: e.target.value }) },
        h("option", { value: "" }, t("wizard.choose")),
        names.map((n) => h("option", { value: n, selected: n === draft.destination }, n)),
      );
      return labelled(t("wizard.field.destination"), select);
    }

    // Step 2: the repository.

    /** "stored": an edit's repository left as stored, only its kit again and «Change repository»; else the state. */
    function view() {
      return repositoryView(draft, original, changing);
    }
    const repoParams = () => ({ destination: draft.destination, path: draft.path, password: draft.password });

    function repositoryStep() {
      const where = note(t("wizard.repo.where", { repo: `${draft.destination}:${draft.path}` }));
      const kitDone = draft.kit && kitFile ? note(t("wizard.kit.done", { filename: kitFile })) : null;
      if (view() === "stored") {
        return [
          where,
          note(t("wizard.kit.why")),
          buttons(button(t("wizard.kit.again"), onKit), button(t("wizard.repo.change"), onChange)),
          kitDone,
        ];
      }
      const password = labelled(
        t("wizard.field.password"),
        h("input", {
          type: "password",
          name: "repo-password",
          value: draft.password,
          autocomplete: "new-password",
          oninput: (e) => changeRepository({ password: e.target.value }),
        }),
      );
      const probe = buttons(button(t("wizard.repo.check"), onCheck, "primary"));
      const create = buttons(button(t("wizard.repo.create"), onCreate, "primary"));
      const parts = {
        absent: [note(t("wizard.repo.absent")), password, create],
        locked: [note(t("wizard.repo.locked")), password, probe],
        ok: [
          note(t("wizard.repo.ok")),
          note(t("wizard.kit.why")),
          buttons(button(t("wizard.kit.download"), onKit, "primary")),
          kitDone,
        ],
      };
      const keep = !isNew && buttons(button(t("wizard.repo.keep"), onKeep));
      return [where, ...(parts[draft.repoState] ?? [probe]), keep];
    }

    function onCheck() {
      return run(t("wizard.repo.checking"), async () => {
        const { state } = await api.call("repo.probe", repoParams());
        draft = probed(draft, state, randomBytes);
        if (state === "locked" && draft.password !== "") throw new Error(t("wizard.repo.wrong"));
      });
    }

    function onCreate() {
      return run(t("wizard.repo.creating"), async () => {
        await api.call("repo.init", repoParams());
        draft = { ...draft, repoState: "ok" };
      });
    }

    /** The recovery kit as a file: the stored plan's, or that of the repository on screen. */
    function onKit() {
      const params = kitParams(draft, view());
      return run(t("wizard.kit.reading"), async () => {
        const { filename, text } = await api.call("kit", params);
        saveFile(dialog, filename, text);
        kitFile = filename;
        draft = { ...draft, kit: true };
      });
    }

    function onChange() {
      changing = true;
      draft = { ...draft, repoState: "unknown", kit: false };
      kitFile = "";
      render();
    }

    function onKeep() {
      changing = false;
      const { destination, path, password, repoState, kit } = original;
      draft = { ...draft, destination, path, password, repoState, kit };
      kitFile = "";
      render();
    }

    // Step 3: what to back up.

    function sourcesStep() {
      return [
        group(t("wizard.shares"), sharesList()),
        group(t("wizard.inside"), insideFolder()),
        group(t("wizard.free_path"), freePath()),
        group(t("wizard.field.sources"), chosenList()),
        check(t("wizard.dsm_config"), draft.dsmConfig, (on) => set({ dsmConfig: on })),
        check(t("wizard.postgres"), draft.postgres, (on) => set({ postgres: on })),
        group(t("wizard.packages"), packageChoice()),
      ];
    }

    async function loadShares() {
      sharesReading = true;
      sharesFailed = "";
      try {
        shares = await dsm.listShares();
      } catch (err) {
        sharesFailed = t("wizard.shares_failed", { error: errorText(err) });
      }
      sharesReading = false;
      if (step === 3) render(); // nothing once closed
    }

    function sharesList() {
      if (sharesFailed) return note(sharesFailed, "error");
      if (shares === null) return note(t("wizard.reading"));
      if (shares.length === 0) return note(t("wizard.shares_none"));
      return shares.map((s) =>
        check(s.name, draft.sources.includes(s.path), (on) => toggleSource(s.path, on), { hint: s.path }),
      );
    }

    function insideFolder() {
      const pick = h(
        "select",
        { onchange: (e) => openShare(e.target.value) },
        h("option", { value: "" }, t("wizard.inside.pick")),
        (shares ?? []).map((s) => h("option", { value: s.name, selected: browse.trail[0]?.name === s.name }, s.name)),
      );
      const here = browse.trail.at(-1);
      if (!here) return pick;
      let dirs;
      if (browse.dirs === null) dirs = note(t("wizard.reading"));
      else if (browse.dirs.length === 0) dirs = note(t("wizard.inside.empty"));
      else dirs = h("ul", { class: "dirs" }, browse.dirs.map((d) => h("li", {}, button(d.name, () => walkInto(d)))));
      return [
        pick,
        h("p", {}, h("code", {}, here.path)),
        dirs,
        buttons(
          browse.trail.length > 1 && button(t("wizard.inside.up"), () => walk(browse.trail.slice(0, -1))),
          button(t("wizard.inside.use"), () => toggleSource(here.path, true), "primary"),
        ),
      ];
    }

    const walkInto = (dir) => walk([...browse.trail, dir]);

    /** A share's virtual path is its name under /: what listDirs walks. */
    function openShare(name) {
      const share = shares?.find((s) => s.name === name);
      walk(share ? [{ name: share.name, virtual: `/${share.name}`, path: share.path }] : []);
    }

    /** Opens the last folder of `trail` and lists its folders; a list that comes late for another folder is dropped. */
    async function walk(trail) {
      browse = { trail, dirs: null };
      render();
      const here = trail.at(-1);
      if (!here) return;
      let dirs = [];
      try {
        dirs = await dsm.listDirs(here.virtual);
      } catch (err) {
        say(errorText(err), "error");
      }
      if (browse.trail !== trail) return;
      browse = { trail, dirs };
      if (step === 3) render();
    }

    function freePath() {
      const input = h("input", { name: "free-path", placeholder: "/volume1/docs/2026", spellcheck: "false" });
      const add = () => {
        const path = input.value.trim();
        if (path) toggleSource(path, true);
      };
      return [input, buttons(button(t("button.add"), add))];
    }

    function chosenList() {
      if (draft.sources.length === 0) return note(t("wizard.sources_none"));
      return h(
        "ul",
        { class: "chosen" },
        draft.sources.map((s) => h("li", {}, h("code", {}, s), button(t("button.remove"), () => toggleSource(s)))),
      );
    }

    /** Adds `path` to the sources (at the end), or takes it out. */
    function toggleSource(path, on = false) {
      if (draft.sources.includes(path) === on) return;
      set({ sources: on ? [...draft.sources, path] : draft.sources.filter((s) => s !== path) });
      render();
    }

    function packageChoice() {
      if (packages.length === 0) return note(t("wizard.packages.nothing"));
      const { mode } = draft.packages;
      const pickMode = (value) => () => {
        set({ packages: { ...draft.packages, mode: value } });
        render();
      };
      const choose = (name) => (on) => {
        const chosen = draft.packages.chosen.filter((n) => n !== name);
        set({ packages: { mode: "some", chosen: on ? [...chosen, name] : chosen } });
      };
      return [
        ...PACKAGE_MODES.map((value) =>
          check(t(`wizard.packages.${value}`), mode === value, pickMode(value), { type: "radio", name: "packages" }),
        ),
        mode === "some" &&
          h(
            "div",
            { class: "indent" },
            packages.map((p) =>
              check(p.name, draft.packages.chosen.includes(p.name), choose(p.name), { hint: p.dirs.join(", ") }),
            ),
          ),
      ];
    }

    // Step 4: rules.

    function rulesStep() {
      const r = draft.retention;
      const setRetention = (changes) => set({ retention: { ...draft.retention, ...changes } });
      const counts = COUNTS.map((c) =>
        labelled(
          t(`wizard.retention.${c}`),
          h("input", {
            type: "number",
            min: -1,
            step: 1,
            value: r[c],
            disabled: r.keepAll,
            oninput: (e) => setRetention({ [c]: integer(e.target.value) }),
          }),
        ),
      );
      const excludes = h(
        "textarea",
        { name: "excludes", rows: 5, spellcheck: "false", oninput: (e) => set({ excludes: e.target.value }) },
        draft.excludes,
      );
      const upload = h("input", {
        type: "number",
        name: "upload",
        min: 0,
        step: 1,
        value: draft.uploadLimitKiB,
        oninput: (e) => set({ uploadLimitKiB: integer(e.target.value) }),
      });
      const prune = h("input", {
        name: "prune",
        value: draft.pruneMaxRepack,
        autocomplete: "off",
        spellcheck: "false",
        oninput: (e) => set({ pruneMaxRepack: e.target.value.trim() }),
      });
      return [
        labelled(t("wizard.field.excludes"), excludes, t("wizard.hint.excludes")),
        group(
          t("wizard.field.retention"),
          check(t("wizard.keep_all"), r.keepAll, (on) => {
            setRetention({ keepAll: on });
            render();
          }),
          h("div", { class: "counts" }, counts),
          h("small", {}, t("wizard.hint.retention")),
        ),
        labelled(t("wizard.field.upload_limit_kib"), upload, t("wizard.hint.upload")),
        h(
          "details",
          {},
          h("summary", {}, t("wizard.advanced")),
          labelled(t("wizard.field.prune_max_repack"), prune, t("wizard.hint.prune")),
        ),
      ];
    }

    // Step 5: schedule, then Save.

    function scheduleStep() {
      const s = draft.schedule;
      const n = draft.notify;
      const setNotify = (changes) => set({ notify: { ...draft.notify, ...changes } });
      const found = !task && adopted?.id === draft.id ? adopted : null;
      // A lookup that failed holds Save (err.adopt): it can be made again.
      const lookAgain = !adoptedNow() && buttons(button(t("wizard.adopt_retry"), adopt));
      let when;
      if (s.kind === "custom") {
        when = note(t("wizard.custom", { schedule: describe(s, t) }));
      } else {
        const time = h("input", {
          type: "time",
          value: `${pad(s.hour)}:${pad(s.minute)}`,
          required: true,
          oninput: (e) => set({ schedule: { ...draft.schedule, ...parseTime(e.target.value) } }),
        });
        when = [
          group(t("wizard.days"), h("div", { class: "days" }, WEEK.map(dayCheck))),
          labelled(t("wizard.time"), time),
        ];
      }
      const mail = h("input", {
        type: "email",
        name: "mail",
        value: n.mail,
        disabled: !n.enable,
        autocomplete: "email",
        oninput: (e) => setNotify({ mail: e.target.value.trim() }),
      });
      return [
        found?.task && note(t("wizard.adopt", { name: found.task.name })),
        found?.duplicates.length > 0 &&
          note(t("wizard.duplicates", { names: found.duplicates.map((d) => d.name).join(", ") }), "warn"),
        lookAgain,
        when,
        check(t("wizard.notify"), n.enable, (on) => {
          setNotify({ enable: on });
          render();
        }),
        labelled(t("wizard.field.mail"), mail),
        check(t("wizard.notify.only_errors"), n.onlyOnError, (on) => setNotify({ onlyOnError: on }), {
          disabled: !n.enable,
        }),
      ];
    }

    function dayCheck(day) {
      return check(t(`day.${day}`), draft.schedule.days.includes(day), (on) => {
        const days = draft.schedule.days.filter((d) => d !== day);
        set({ schedule: { ...draft.schedule, days: on ? [...days, day] : days } });
      });
    }

    /** A plan with no task of its own: a task whose command already names its id supplies the schedule shown. */
    function adopt() {
      return run(t("wizard.task_reading"), async () => {
        ({ adopted, draft } = await adoptTask(dsm, draft));
      });
    }

    async function onSave() {
      busy = true;
      say(t("wizard.saving"));
      update();
      let reply;
      try {
        reply = await savePlan(ctx, draft, { isNew, original, packages, task, adopted, written, now: new Date() });
      } catch (error) {
        reply = { outcome: "refused", error };
      } finally {
        busy = false;
      }
      if (reply.outcome === "saved" || reply.outcome === "pending") {
        result = reply.outcome;
        dialog.close();
      } else if (reply.outcome === "invalid") {
        go(keyStep(reply.keys[0]) || STEPS);
      } else if (reply.outcome === "refused") {
        const to = refusalStep(reply.error);
        if (to) go(to);
        else update();
        say(refusalText(reply.error, t), "error");
      } else {
        // Written, not approved: closing now leaves the plan waiting for approval; Save tries again.
        written = idTouched = true;
        result = "pending";
        update();
        say(t("wizard.unapproved", { error: errorText(reply.error) }), "error");
      }
    }
  });
}
