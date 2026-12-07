import { test } from "node:test";
import assert from "node:assert/strict";
import { t, setLang, pickLang, STRINGS } from "../ui/lib/i18n.js";

test("every key exists in both languages", () => {
  assert.ok(Object.keys(STRINGS.en).length > 0);
  assert.deepEqual(Object.keys(STRINGS.it).sort(), Object.keys(STRINGS.en).sort());
});

test("t fills variables", () => {
  setLang("en");
  assert.equal(t("x {n}", { n: 2 }), "x 2");
  assert.equal(t("error.code", { code: 152 }), "Error 152");
  assert.equal(t("x {n} {m}", { n: 2 }), "x 2 {m}");
});

test("t follows the language; an unknown one is English", () => {
  setLang("it");
  assert.equal(t("error.code", { code: 152 }), "Errore 152");
  setLang("de");
  assert.equal(t("error.code", { code: 152 }), "Error 152");
  setLang("en");
});

test("pickLang takes the first of the browser's languages that we have", () => {
  assert.equal(pickLang(["it-IT", "en"]), "it");
  assert.equal(pickLang(["de-DE"]), "en");
  assert.equal(pickLang(["de-DE", "it"]), "it");
  assert.equal(pickLang(["en-GB", "it-IT"]), "en");
  assert.equal(pickLang([]), "en");
});
