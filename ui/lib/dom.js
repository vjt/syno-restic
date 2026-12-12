// What the page and its views share: the element builder with a line of text and a button, a file handed to the
// browser, a pause, a dialog kept open while it is busy, and the text shown for a failed call.

import { ApiError } from "./api.js";
import { DsmError } from "./dsm.js";
import { t } from "./i18n.js";

// The API's gate (105) and DSM's session codes (106, 107, 119): after the clients' one renewal, the session is gone.
const SESSION_GONE = new Set([105, 106, 107, 119]);
// The API's error keys with a text of their own, `error.<key>`: `{detail}` is the reply's detail (rclone's or
// restic's last lines of stderr), `{plans}` the plan ids that in_use names.
const KEYED = new Set([
  "token_invalid",
  "token_no_refresh",
  "remote_failed",
  "restic_failed",
  "timeout",
  "in_use",
  "type_changed",
  "runs_unreadable",
]);

// How long the address of a file handed to the browser lives: long enough for the browser to take the file.
const FILE_URL_MS = 1000;

/** An element with attributes (`on…` are listeners; true is an empty attribute) and children (text is text). */
export function h(tag, attrs = {}, ...children) {
  const el = document.createElement(tag);
  for (const [name, value] of Object.entries(attrs)) {
    if (name.startsWith("on")) el.addEventListener(name.slice(2), value);
    else if (value === true) el.setAttribute(name, "");
    else if (value !== false && value != null) el.setAttribute(name, value);
  }
  el.append(...children.flat().filter((child) => child != null && child !== false));
  return el;
}

/**
 * `text` cut after each run of `:` and `/`, the separators of a path or an address: "offsite:backups/nas" is
 * "offsite:", "backups/", "nas". A separator at the very start stays with the name after it.
 */
export const segments = (text) => String(text).match(/^[:/]*[^:/]*[:/]+|[^:/]*[:/]+|[^:/]+$/g) ?? [];

/**
 * `text` as an element's children, with a place to go to a new line (`wbr`) between its segments and nowhere else:
 * a path or an address wraps at its separators, and a name is cut only when it is longer than the whole line
 * (app.css gives `code` and the lists' cells `overflow-wrap: break-word`).
 */
export const breakable = (text) => segments(text).flatMap((part, i) => (i ? [h("wbr"), part] : [part]));

/** A path or an address shown as code, wrapping at its separators. */
export const code = (text) => h("code", {}, breakable(text));

/** A line of text; `kind` is "error" or "warn". */
export const note = (text, kind = "") => h("p", { class: kind ? `message ${kind}` : "message" }, text);

/** A button that does not submit a form; `attrs` as h's. */
export const button = (text, onclick, attrs = {}) => h("button", { type: "button", onclick, ...attrs }, text);

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

/**
 * Keeps a modal `dialog` open while `isBusy()`, so the outcome of its work lands in it: Escape is refused while it
 * can be, and a close the view did not start opens the dialog again (Chrome does not let a page refuse a second
 * Escape without a click or a key in between). Returns the view's own close: every close the view starts goes
 * through it, busy or not, and is never undone. A close that goes through runs `onClose()`.
 */
export function keepOpenWhileBusy(dialog, isBusy, onClose) {
  let forced = false; // an Escape closed the dialog while it was busy
  let wanted = false; // the view closed it
  dialog.addEventListener("cancel", (event) => {
    if (!isBusy()) return;
    event.preventDefault();
    forced = !event.defaultPrevented;
  });
  dialog.addEventListener("close", () => {
    if (!wanted && (forced || isBusy())) {
      forced = false;
      dialog.showModal();
      return;
    }
    onClose();
  });
  return () => {
    // After a forced close the dialog is already closed and its `close` event still to come: this makes it final.
    wanted = true;
    dialog.close();
  };
}

/**
 * `text` given to the browser to save as `filename`, from a link put in `container` (the modal dialog open, if any: a
 * link outside it is inert). The address goes once the browser has the file: a recovery kit holds the repository's
 * password.
 */
export function saveFile(container, filename, text) {
  const url = URL.createObjectURL(new Blob([text], { type: "text/plain;charset=utf-8" }));
  const link = h("a", { href: url, download: filename, hidden: true });
  container.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), FILE_URL_MS);
}

/**
 * What to tell the admin about a failed call: «session expired» once DSM's session is gone (Review Focus 1), the
 * text of a known error key (the API's, or the one a DSM call gave its code), else the code, the key and the detail.
 */
export function errorText(err) {
  const known = err instanceof ApiError || err instanceof DsmError;
  if (known && SESSION_GONE.has(err.code)) return t("session_expired");
  if (err instanceof DsmError && err.key) return t(`error.${err.key}`);
  if (!known || err.code === 0) return err?.message ?? String(err);
  if (err instanceof ApiError && KEYED.has(err.key)) {
    return t(`error.${err.key}`, { detail: err.detail, plans: err.detail.split(",").join(", ") });
  }
  return [t("error.code", { code: err.code }), err.key, err.detail].filter(Boolean).join(": ");
}
