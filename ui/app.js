// The page: DSM's session, the package's API, the engine banner, and the views, each drawn into its section from
// `ctx` = {api, dsm, t, status, engine, stateDir, engineCurrent, askPassword, refresh}.

import { createDsm, DsmError } from "./lib/dsm.js";
import { createApi, ApiError } from "./lib/api.js";
import { t, setLang, pickLang } from "./lib/i18n.js";
import { runOnce } from "./lib/approve.js";
import { engineState, installScript, isCurrent } from "./lib/engine.js";

const RELEASES = "https://github.com/vjt/syno-restic/releases";
const PROGRAMS = ["syno-restic", "restic", "rclone"];
const INSTALL_TASK = "syno-restic: install the engine";
// The API's gate (105) and DSM's session codes (106, 107, 119): after the clients' one renewal, the session is gone.
const SESSION_GONE = new Set([105, 106, 107, 119]);
// [section id, mount(el, ctx)]: mount draws the section from scratch, on start and on every refresh.
const VIEWS = [];

const byId = (id) => document.getElementById(id);
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/** An element with attributes (`on…` are listeners; true is an empty attribute) and children (text is text). */
function h(tag, attrs = {}, ...children) {
  const el = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    if (name.startsWith("on")) el.addEventListener(name.slice(2), value);
    else if (value === true) el.setAttribute(name, "");
    else if (value !== false && value != null) el.setAttribute(name, value);
  }
  el.append(...children.flat().filter((child) => child != null && child !== false));
  return el;
}

/** What to tell the admin about a failed call: «session expired» once DSM's session is gone (Review Focus 1). */
function errorText(err) {
  const known = err instanceof ApiError || err instanceof DsmError;
  if (known && SESSION_GONE.has(err.code)) return t("session_expired");
  if (!known || err.code === 0) return err?.message ?? String(err);
  return [t("error.code", { code: err.code }), err.key, err.detail].filter(Boolean).join(": ");
}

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
 * What gets installed and the script that installs it, then a one-off root task running that script until the
 * API's status shows the package's digests. On a timeout the script stays on screen.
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
  const close = h("button", { type: "button", onclick: () => dialog.close() }, t("button.close"));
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
  // While the task runs, Escape does not close the dialog: the outcome is shown here.
  dialog.addEventListener("cancel", (event) => busy && event.preventDefault());
  dialog.addEventListener("close", () => dialog.remove());
  document.body.append(dialog);
  dialog.showModal();

  async function onInstall() {
    busy = true;
    install.disabled = close.disabled = true;
    message.classList.remove("error");
    message.textContent = t("engine.installing");
    try {
      const outcome = await runOnce({
        dsm: ctx.dsm,
        name: INSTALL_TASK,
        script,
        askPassword: ctx.askPassword,
        done: async () => isCurrent(engine, await ctx.api.call("status")),
        now: new Date(),
        sleep,
      });
      if (outcome === "timeout") {
        details.open = true;
        message.textContent = t("engine.timeout");
        return;
      }
      dialog.close();
      if (outcome === "done") await ctx.refresh();
    } catch (err) {
      message.classList.add("error");
      message.textContent = errorText(err);
      // A late failure (a status call while polling, the one-off task's deletion) may follow a good install: the
      // banner shows what status says now.
      await ctx.refresh();
    } finally {
      busy = false;
      install.disabled = close.disabled = false;
    }
  }
}

function render(ctx) {
  renderBanner(ctx);
  for (const [id, mount] of VIEWS) mount(byId(id), ctx);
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

  const ctx = { api, dsm, t, status, engine, stateDir: "", engineCurrent: false, askPassword, refresh };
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
