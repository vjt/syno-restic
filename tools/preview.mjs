// The page outside DSM, to look at it: `node tools/preview.mjs [port]` (default 8765), then open
// http://127.0.0.1:<port>/webman/3rdparty/syno-restic/index.html. It serves ui/ where DSM does and answers from the
// files in test/fixtures/preview/: login.cgi with dsm.json's "login", entry.cgi with its "<api> <method> <id>" for a
// request with an id when there is one (each task's own get), else its "<api> <method>", api.cgi with api.json's
// "<method> <id>" for a body with an id when there is one (each plan's own history), else its "<method>", engine.json
// with engine.json. Anything else a fixture lacks answers error 103. A file's query is
// ignored: the loader asks for app.js?v=<the fixture's version>, the source tree's modules import each other plainly.
// The fixtures are read on every request: edit one and reload the page. Not packaged.

import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { extname, join, resolve, sep } from "node:path";
import { fileURLToPath } from "node:url";

const repo = fileURLToPath(new URL("..", import.meta.url));
const ui = join(repo, "ui");
const fixtures = join(repo, "test", "fixtures", "preview");
const PAGE = "/webman/3rdparty/syno-restic/";
const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json",
  ".png": "image/png",
};
const NO_METHOD = { success: false, error: { code: 103 } };
const port = Number(process.argv[2] ?? 8765);

const fixture = async (name) => JSON.parse(await readFile(join(fixtures, name), "utf8"));
const json = (value) => ({ status: 200, type: TYPES[".json"], body: JSON.stringify(value) });
const notFound = { status: 404, type: "text/plain", body: "not found\n" };

async function readBody(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(chunk);
  return Buffer.concat(chunks).toString("utf8");
}

/** A file under ui/, never outside it. */
async function uiFile(rel) {
  const path = resolve(ui, decodeURIComponent(rel || "index.html"));
  if (!path.startsWith(ui + sep)) return notFound;
  try {
    return { status: 200, type: TYPES[extname(path)] ?? "application/octet-stream", body: await readFile(path) };
  } catch {
    return notFound;
  }
}

async function answer(req, url) {
  const body = await readBody(req);
  switch (url.pathname) {
    case "/webman/login.cgi":
      return json((await fixture("dsm.json")).login);
    case "/webapi/entry.cgi": {
      const form = new URLSearchParams(body || url.search);
      const dsm = await fixture("dsm.json");
      const general = `${form.get("api")} ${form.get("method")}`;
      const own = form.has("id") ? `${general} ${form.get("id")}` : general;
      const call = own in dsm ? own : general;
      return { ...json(dsm[call] ?? NO_METHOD), call };
    }
    case `${PAGE}api.cgi`: {
      const api = await fixture("api.json");
      const method = url.searchParams.get("method");
      let id;
      try {
        id = JSON.parse(body || "{}").id;
      } catch {
        id = undefined;
      }
      const own = `${method} ${id}`;
      return json((id !== undefined && own in api ? api[own] : api[method]) ?? NO_METHOD);
    }
    case `${PAGE}engine.json`:
      return json(await fixture("engine.json"));
  }
  return url.pathname.startsWith(PAGE) ? uiFile(url.pathname.slice(PAGE.length)) : notFound;
}

createServer(async (req, res) => {
  const url = new URL(req.url, "http://preview");
  let reply;
  try {
    reply = await answer(req, url);
  } catch (err) {
    reply = { status: 500, type: "text/plain", body: `${err.message}\n` };
  }
  console.log(req.method, url.pathname + url.search, reply.call ?? "", reply.status);
  res.writeHead(reply.status, { "Content-Type": reply.type, "Cache-Control": "no-store" });
  res.end(reply.body);
}).listen(port, "127.0.0.1", () => {
  console.log(`http://127.0.0.1:${port}${PAGE}index.html`);
});
