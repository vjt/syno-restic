import { test } from "node:test";
import assert from "node:assert/strict";
import { errorText } from "../ui/lib/dom.js";
import { ApiError } from "../ui/lib/api.js";
import { DsmError } from "../ui/lib/dsm.js";
import { setLang } from "../ui/lib/i18n.js";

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
