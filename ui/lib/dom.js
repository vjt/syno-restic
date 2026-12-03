// What the page and its views share: the element builder, and the text shown for a failed call.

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
]);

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
 * What to tell the admin about a failed call: «session expired» once DSM's session is gone (Review Focus 1), the
 * text of a known error key, else the code, the key and the detail.
 */
export function errorText(err) {
  const known = err instanceof ApiError || err instanceof DsmError;
  if (known && SESSION_GONE.has(err.code)) return t("session_expired");
  if (!known || err.code === 0) return err?.message ?? String(err);
  if (err instanceof ApiError && KEYED.has(err.key)) {
    return t(`error.${err.key}`, { detail: err.detail, plans: err.detail.split(",").join(", ") });
  }
  return [t("error.code", { code: err.code }), err.key, err.detail].filter(Boolean).join(": ");
}
