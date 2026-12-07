// The page's entry, the same in every release. DSM serves the package's files with no Cache-Control, so a browser
// may keep using the previous release's modules for hours after an upgrade. This reads the release's version from
// engine.json, never from a cache, then loads that release's stylesheet and app.js under ?v=<version>; build-spk.sh
// puts the same ?v= on every import between the modules, so each release's modules have URLs of their own.

const VERSION = /^[0-9]+(\.[0-9]+)*$/;
const FAILED = {
  en: "syno-restic cannot start: {error}",
  it: "syno-restic non può partire: {error}",
};

/** The failure above the page, in the first of the browser's languages that we have. */
function failed(err) {
  const languages = navigator.languages ?? [navigator.language];
  const lang = languages.map((l) => String(l).toLowerCase().split("-")[0]).find((l) => Object.hasOwn(FAILED, l));
  const notice = document.getElementById("notice");
  notice.textContent = FAILED[lang ?? "en"].replace("{error}", err?.message ?? String(err));
  notice.hidden = false;
}

try {
  const res = await fetch("engine.json", { credentials: "same-origin", cache: "no-store" });
  if (!res.ok) throw new Error(`engine.json: HTTP ${res.status}`);
  const { version } = await res.json();
  if (typeof version !== "string" || !VERSION.test(version)) {
    throw new Error(`engine.json: version ${JSON.stringify(version)} is not digits and dots`);
  }
  const style = document.createElement("link");
  style.rel = "stylesheet";
  style.href = `app.css?v=${version}`;
  document.head.append(style);
  await import(`./app.js?v=${version}`);
} catch (err) {
  failed(err);
}
