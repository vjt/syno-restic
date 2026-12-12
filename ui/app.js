// The page: DSM's session, the package's API, the engine banner, and the views, each drawn into its section from
// `ctx` = {api, dsm, t, status, engine, stateDir, engineCurrent, askPassword, refresh, reloadPlans}. refresh() draws
// the page again; reloadPlans(), set by the plans' view, reads only the plan list again (a destination saved with
// plans on it makes them wait for approval), leaving the other sections and any form open in them alone.

import { createDsm } from "./lib/dsm.js";
import { createApi, ApiError } from "./lib/api.js";
import { h, errorText, keepOpenWhileBusy, sleep } from "./lib/dom.js";
import { t, setLang, pickLang } from "./lib/i18n.js";
import { engineState, installEngine, installScript, isCurrent } from "./lib/engine.js";
import { INSTALL_TASK } from "./lib/tasks.js";
import { mountDestinations } from "./views/destinations.js";
import { mountHistory } from "./views/history.js";
import { mountMaintenance, mountPlans } from "./views/plans.js";

const RELEASES = "https://github.com/vjt/syno-restic/releases";
const PROGRAMS = ["syno-restic", "restic", "rclone"];
// [section id, mount(el, ctx)]: mount draws the section from scratch, on start and on every refresh. What a view
// reads from the API it reads itself, after mount returns, and shows its own failures.
const VIEWS = [
  ["plans", mountPlans],
  ["history", mountHistory],
  ["destinations", mountDestinations],
  ["maintenance", mountMaintenance],
];

/**
 * Each view's section, made after the one before it where the page has none: a browser may still hold the
 * index.html of a release before the view existed.
 */
function sections() {
  let previous = null;
  for (const [id] of VIEWS) {
    let el = byId(id);
    if (!el) {
      el = h("section", { id });
      if (previous) previous.after(el);
      else byId("app").append(el);
    }
    previous = el;
  }
}

const byId = (id) => document.getElementById(id);

/** The page is unusable: `text` and nothing else. */
function only(text) {
  byId("app").replaceChildren(h("p", { class: "only" }, text));
}

function notice(text) {
  const el = byId("notice");
  el.textContent = text;
  el.hidden = !text;
}

/**
 * The administrator's DSM password, from a dialog; null when cancelled. Nothing keeps it: the field is emptied and
 * the dialog removed as soon as it closes (review 9).
 */
function askPassword() {
  return new Promise((resolve) => {
    const input = h("input", {
      type: "password",
      name: "password",
      autocomplete: "current-password",
      required: true,
      autofocus: true,
    });
    const dialog = h(
      "dialog",
      { class: "password" },
      h(
        "form",
        { method: "dialog" },
        h("h2", {}, t("password.title")),
        h("p", {}, t("password.why")),
        h("label", {}, t("password.label"), input),
        h(
          "div",
          { class: "buttons" },
          h("button", { type: "button", onclick: () => dialog.close() }, t("button.cancel")),
          h("button", { type: "submit", value: "ok", class: "primary" }, t("button.ok")),
        ),
      ),
    );
    dialog.addEventListener("close", () => {
      const password = dialog.returnValue === "ok" ? input.value : null;
      input.value = "";
      dialog.remove();
      resolve(password);
    });
    document.body.append(dialog);
    dialog.showModal();
  });
}

function renderBanner(ctx) {
  const banner = byId("engine");
  const state = engineState(ctx.engine, ctx.status);
  banner.hidden = state === "current";
  banner.replaceChildren();
  if (state === "current") return;
  banner.append(
    h("p", {}, t(`engine.${state}`)),
    h("button", { type: "button", class: "primary", onclick: () => openEngineDialog(ctx) }, t("engine.review")),
  );
}

/**
 * What gets installed and the script that installs it, then installEngine: a one-off root task running that script
 * until the API's status shows the package's digests, refused while a one-off task of ours is in Task Scheduler. When
 * the script fails, or on a timeout, the script stays on screen; a run still going at the timeout leaves its task in
 * Task Scheduler, and the dialog says so and offers only Close.
 */
function openEngineDialog(ctx) {
  const { engine, stateDir } = ctx;
  let script;
  try {
    script = installScript(engine, stateDir);
  } catch (err) {
    notice(errorText(err));
    return;
  }
  const details = h("details", {}, h("summary", {}, t("engine.script")), h("pre", {}, script));
  const message = h("p", { class: "message", role: "status" });
  const install = h("button", { type: "button", class: "primary", onclick: onInstall }, t("engine.install"));
  const close = h("button", { type: "button", onclick: () => closeDialog() }, t("button.close"));
  const dialog = h(
    "dialog",
    { class: "engine" },
    h("h2", {}, t("engine.title")),
    h("p", {}, t("engine.intro", { dir: `${stateDir}/bin` })),
    h("p", {}, t("engine.version", { version: engine.version })),
    h(
      "table",
      { class: "digests" },
      h(
        "tbody",
        {},
        PROGRAMS.map((name) => h("tr", {}, h("th", {}, name), h("td", {}, h("code", {}, engine.files[name])))),
      ),
    ),
    h("p", {}, h("a", { href: RELEASES, target: "_blank", rel: "noopener noreferrer" }, t("engine.releases"))),
    details,
    message,
    h("div", { class: "buttons" }, close, install),
  );
  let busy = false;
  // While the task runs the dialog stays open: the outcome is shown here.
  const closeDialog = keepOpenWhileBusy(dialog, () => busy, () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();

  async function onInstall() {
    busy = true;
    install.disabled = close.disabled = true;
    message.classList.remove("error");
    message.textContent = t("engine.installing");
    let outcome;
    try {
      outcome = await installEngine(ctx, { now: new Date(), sleep });
      if (outcome.blocked) {
        message.textContent = t("engine.blocked", { name: outcome.blocked });
        return;
      }
      // The script stays on screen when it did not install the engine: the admin may run it by hand.
      if (outcome.failed) {
        details.open = true;
        message.classList.add("error");
        message.textContent = t("engine.failed", { code: outcome.code });
        return;
      }
      if (outcome === "timeout") {
        details.open = true;
        message.textContent = t("engine.timeout");
        return;
      }
      if (outcome === "running") {
        details.open = true;
        message.textContent = t("engine.still_running", { name: INSTALL_TASK });
        return;
      }
      closeDialog();
      if (outcome === "done") await ctx.refresh();
    } catch (err) {
      message.classList.add("error");
      message.textContent = errorText(err);
      // A late failure (a status call while polling, the one-off task's deletion) may follow a good install: the
      // banner shows what status says now.
      await ctx.refresh();
    } finally {
      busy = false;
      close.disabled = false;
      // A run still going keeps Install off: a second script would race it over bin.new and bin.
      install.disabled = outcome === "running";
    }
  }
}

/** Draws the banner and the views; a view that throws shows its error above the page, as a failed call does. */
function render(ctx) {
  try {
    sections();
    renderBanner(ctx);
    for (const [id, mount] of VIEWS) mount(byId(id), ctx);
  } catch (err) {
    notice(errorText(err));
  }
}

async function start() {
  const lang = pickLang(navigator.languages ?? [navigator.language]);
  setLang(lang);
  document.documentElement.lang = lang;
  const fetch = (...args) => window.fetch(...args);
  const dsm = createDsm({ fetch });
  try {
    await dsm.start();
  } catch {
    only(t("start.open_from_dsm"));
    return;
  }
  const api = createApi({ fetch, token: dsm.token, renew: dsm.start });
  let status;
  let engine;
  try {
    status = await api.call("status");
    engine = await loadEngine(fetch);
  } catch (err) {
    const notAdmin = err instanceof ApiError && err.code === 105;
    only(notAdmin ? t("start.admins_only") : t("start.failed", { error: errorText(err) }));
    return;
  }

  const ctx = {
    api,
    dsm,
    t,
    status,
    engine,
    stateDir: "",
    engineCurrent: false,
    askPassword,
    refresh,
    reloadPlans: () => {},
  };
  const take = (next) => {
    ctx.status = next;
    ctx.stateDir = next.state_dir;
    ctx.engineCurrent = isCurrent(engine, next);
  };
  /** Reads the API's status again and redraws the page; a failure shows above it and keeps the page as it was. */
  async function refresh() {
    try {
      take(await api.call("status"));
    } catch (err) {
      notice(errorText(err));
      return;
    }
    notice("");
    render(ctx);
  }
  take(status);
  render(ctx);
}

/** ui/engine.json, written by build-spk.sh: the package's version and its programs' digests. */
async function loadEngine(fetch) {
  const res = await fetch("engine.json", { credentials: "same-origin", cache: "no-store" });
  if (!res.ok) throw new Error(`engine.json: HTTP ${res.status}`);
  return res.json();
}

start();
