import { test } from "node:test";
import assert from "node:assert/strict";
import * as dom from "../ui/lib/dom.js";
import { errorText } from "../ui/lib/dom.js";
import { ApiError } from "../ui/lib/api.js";
import { DsmError } from "../ui/lib/dsm.js";
import { STRINGS, setLang, t } from "../ui/lib/i18n.js";

test("each error key of the API has a text of its own, with the detail where it says what failed", () => {
  setLang("en");
  assert.equal(
    errorText(new ApiError(400, "token_no_refresh")),
    "Google gave no refresh token: run the command again and grant the access it asks for.",
  );
  assert.equal(
    errorText(new ApiError(400, "token_invalid")),
    "This is not what rclone printed: copy the whole block it printed and paste it again.",
  );
  assert.equal(
    errorText(new ApiError(502, "remote_failed", "Failed to lsd: couldn't connect SSH: dial tcp: i/o timeout")),
    "rclone failed: Failed to lsd: couldn't connect SSH: dial tcp: i/o timeout",
  );
  assert.equal(
    errorText(new ApiError(502, "restic_failed", "Fatal: unable to open config file")),
    "restic failed: Fatal: unable to open config file",
  );
  assert.equal(
    errorText(new ApiError(504, "timeout")),
    "No answer within 60 seconds: check that the destination can be reached, then retry.",
  );
  assert.equal(
    errorText(new ApiError(409, "in_use", "docs,photo")),
    "These plans use it: docs, photo. Delete them, or move them to another destination, first.",
  );
  assert.equal(
    errorText(new ApiError(409, "type_changed")),
    "A destination of another type has this name: choose another name.",
  );
});

test("the keyed texts follow the language", () => {
  setLang("it");
  assert.equal(
    errorText(new ApiError(400, "token_no_refresh")),
    "Google non ha dato un refresh token: esegui di nuovo il comando e concedi l'accesso che chiede.",
  );
  assert.equal(errorText(new ApiError(502, "remote_failed", "boom")), "rclone non è riuscito: boom");
  setLang("en");
});

test("a session gone is «session expired», whatever the key (Review Focus 1)", () => {
  setLang("en");
  const expired = "The DSM session has expired: log in to DSM again, then retry.";
  assert.equal(errorText(new ApiError(105)), expired);
  assert.equal(errorText(new ApiError(105, "timeout")), expired);
  assert.equal(errorText(new DsmError(119)), expired);
});

test("any other error keeps the generic text", () => {
  setLang("en");
  assert.equal(errorText(new ApiError(400, "host", "bad host")), "Error 400: host: bad host");
  assert.equal(errorText(new ApiError(404)), "Error 404");
  assert.equal(errorText(new DsmError(152)), "Error 152");
  assert.equal(errorText(new ApiError(0, "", "HTTP 500")), "API error 0: HTTP 500");
  assert.equal(errorText(new Error("boom")), "boom");
});

// The error's own text ends the sentence: «Wrong password.», «Error 152», a message as thrown. A template that put
// a period after it would read «Wrong password..» (seen in the wizard on DSM 7.2.2).
test("every text that embeds an error ends with it, in both languages", () => {
  for (const lang of ["en", "it"]) {
    for (const [key, text] of Object.entries(STRINGS[lang])) {
      if (text.includes("{error}")) assert.ok(text.endsWith("{error}"), `${lang} ${key}: ${text}`);
    }
  }
});

test("a wrong password at Save reads with one period", () => {
  const wrong = new DsmError(3121, "wrong password", "wrong_password");
  setLang("en");
  assert.equal(
    t("wizard.unapproved", { error: errorText(wrong) }),
    "The plan is saved but waits for approval (Save asks again, Cancel leaves it waiting): Wrong password.",
  );
  setLang("it");
  assert.equal(
    t("wizard.unapproved", { error: errorText(wrong) }),
    "Il piano è salvato ma attende l'approvazione (Salva la chiede di nuovo, Annulla lo lascia in attesa): " +
      "Password errata.",
  );
  setLang("en");
});

// keepOpenWhileBusy on a stand-in <dialog>: an EventTarget that counts showModal() and is open or closed.
function fakeDialog() {
  const dialog = new EventTarget();
  dialog.open = true;
  dialog.reopened = 0;
  dialog.showModal = () => {
    dialog.open = true;
    dialog.reopened += 1;
  };
  // What the browser does on Escape: `cancel`, and unless it was prevented, the dialog closes and `close` follows.
  dialog.escape = ({ cancelable }) => {
    const cancel = new Event("cancel", { cancelable });
    dialog.dispatchEvent(cancel);
    if (!cancel.defaultPrevented) dialog.open = false;
    return cancel;
  };
  dialog.closed = () => {
    dialog.open = false;
    dialog.dispatchEvent(new Event("close"));
  };
  return dialog;
}

function held(busy) {
  const dialog = fakeDialog();
  const state = { busy, closes: 0 };
  dom.keepOpenWhileBusy(dialog, () => state.busy, () => (state.closes += 1));
  return { dialog, state };
}

test("keepOpenWhileBusy: not busy, Escape closes the dialog and onClose runs", () => {
  const { dialog, state } = held(false);
  assert.equal(dialog.escape({ cancelable: true }).defaultPrevented, false);
  dialog.closed();
  assert.deepEqual([state.closes, dialog.reopened], [1, 0]);
});

test("keepOpenWhileBusy: busy, an Escape that can be refused is", () => {
  const { dialog, state } = held(true);
  assert.equal(dialog.escape({ cancelable: true }).defaultPrevented, true);
  assert.equal(dialog.open, true);
  assert.deepEqual([state.closes, dialog.reopened], [0, 0]);
});

// Chrome, measured: a second Escape without user activation is a `cancel` that cannot be prevented, then `close`.
test("keepOpenWhileBusy: busy, a close that happens anyway opens the dialog again, onClose not run", () => {
  const { dialog, state } = held(true);
  dialog.escape({ cancelable: false });
  dialog.closed();
  assert.deepEqual([dialog.open, dialog.reopened, state.closes], [true, 1, 0]);
  // Once the work is over, the dialog closes as usual.
  state.busy = false;
  dialog.escape({ cancelable: true });
  dialog.closed();
  assert.deepEqual([dialog.reopened, state.closes], [1, 1]);
});

test("keepOpenWhileBusy: forced closed while busy, opened again even if the work ended before `close` came", () => {
  const { dialog, state } = held(true);
  dialog.escape({ cancelable: false });
  state.busy = false;
  dialog.closed();
  assert.deepEqual([dialog.open, dialog.reopened, state.closes], [true, 1, 0]);
});

test("keepOpenWhileBusy: a refused Escape leaves no mark: the next close, once not busy, closes", () => {
  const { dialog, state } = held(true);
  dialog.escape({ cancelable: true });
  state.busy = false;
  dialog.closed();
  assert.deepEqual([dialog.reopened, state.closes], [0, 1]);
});

test("keepOpenWhileBusy: busy, a close with no Escape before it opens the dialog again too", () => {
  const { dialog, state } = held(true);
  dialog.closed();
  assert.deepEqual([dialog.open, dialog.reopened, state.closes], [true, 1, 0]);
});
