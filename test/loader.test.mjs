import { test } from "node:test";
import assert from "node:assert/strict";
import { copyFileSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pathToFileURL } from "node:url";

// ui/loader.js runs as the page's entry: it is copied next to a stand-in app.js, which records the URL it was
// imported under (and fails when that URL's version is 6.6.6), and run with a fake fetch, document and navigator.
const dir = mkdtempSync(join(tmpdir(), "loader-"));
writeFileSync(
  join(dir, "app.js"),
  'if (import.meta.url.endsWith("?v=6.6.6")) throw new Error("app.js failed");\n' +
    "globalThis.imported.push(import.meta.url.slice(import.meta.url.lastIndexOf(\"/\") + 1));\n",
);
process.on("exit", () => rmSync(dir, { recursive: true, force: true }));

let runs = 0;

/**
 * Runs the loader once (a module URL of its own each time) with engine.json answering `reply` (a JSON body, or a
 * number: that HTTP status) and the browser's `languages`. What it did: the fetches, the elements added to <head>,
 * the modules imported, the notice.
 */
async function load(reply, languages = ["en-GB"]) {
  const fetches = [];
  const head = [];
  const notice = { textContent: "", hidden: true };
  globalThis.imported = [];
  globalThis.fetch = async (url, init) => {
    fetches.push([url, init]);
    if (typeof reply === "number") return { ok: false, status: reply, json: async () => ({}) };
    return { ok: true, status: 200, json: async () => reply };
  };
  globalThis.document = {
    head: { append: (...els) => head.push(...els) },
    createElement: (tag) => ({ tag }),
    getElementById: (id) => (id === "notice" ? notice : null),
  };
  Object.defineProperty(globalThis, "navigator", {
    value: { languages, language: languages[0] },
    configurable: true,
    writable: true,
  });
  if (runs === 0) copyFileSync(new URL("../ui/loader.js", import.meta.url), join(dir, "loader.js"));
  runs += 1;
  await import(`${pathToFileURL(join(dir, "loader.js")).href}?run=${runs}`);
  return { fetches, head, notice, imported: globalThis.imported };
}

test("the loader reads the version from engine.json, never cached, then loads that version's style and app", async () => {
  const { fetches, head, notice, imported } = await load({ version: "0.2.3", arch: "x86_64", files: {} });
  assert.deepEqual(fetches, [["engine.json", { credentials: "same-origin", cache: "no-store" }]]);
  assert.deepEqual(head, [{ tag: "link", rel: "stylesheet", href: "app.css?v=0.2.3" }]);
  assert.deepEqual(imported, ["app.js?v=0.2.3"]);
  assert.equal(notice.hidden, true);
});

test("the loader takes only a version of digits and dots, and says so above the page", async () => {
  for (const version of ["", "0.2.3?x", "0.2.3/../x", "../app", "0.2.", ".2", "v0.2.3", 23, null, undefined]) {
    const { head, notice, imported } = await load({ version });
    assert.deepEqual(head, [], JSON.stringify(version));
    assert.deepEqual(imported, [], JSON.stringify(version));
    assert.equal(notice.hidden, false, JSON.stringify(version));
    assert.match(notice.textContent, /^syno-restic cannot start: /, JSON.stringify(version));
  }
});

test("engine.json not read: the loader says so, nothing loaded", async () => {
  const { head, notice, imported } = await load(404);
  assert.deepEqual([head, imported], [[], []]);
  assert.equal(notice.textContent, "syno-restic cannot start: engine.json: HTTP 404");
  assert.equal(notice.hidden, false);
});

test("an app that fails to load is said above the page, in the browser's language", async () => {
  const en = await load({ version: "6.6.6" });
  assert.equal(en.notice.textContent, "syno-restic cannot start: app.js failed");
  assert.equal(en.notice.hidden, false);
  const it = await load({ version: "6.6.6" }, ["de-DE", "it-IT"]);
  assert.equal(it.notice.textContent, "syno-restic non può partire: app.js failed");
});

test("index.html loads the loader and nothing else of the package's files", () => {
  const html = readFileSync(new URL("../ui/index.html", import.meta.url), "utf8");
  const refs = [...html.matchAll(/\b(?:src|href)="([^"]*)"/g)].map((m) => m[1]);
  assert.deepEqual(refs, ["loader.js"]);
  assert.match(html, /<script type="module" src="loader\.js"><\/script>/);
  // A browser may keep a cached index.html across upgrades, as it may loader.js: it says so for whoever edits it.
  assert.match(html, /^<!doctype html>\n<!--[^]*same in every release[^]*-->\n/);
});
