// English, and Italian when the browser asks for it.

export const STRINGS = {
  en: {
    session_expired: "The DSM session has expired: log in to DSM again, then retry.",
    "error.code": "Error {code}",
    "start.open_from_dsm": "Open syno-restic from DSM's main menu, logged in as an administrator.",
    "start.admins_only": "Local administrators only.",
    "start.failed": "syno-restic cannot start: {error}",
    "engine.missing": "The engine is not installed: no backup can run until you install it.",
    "engine.outdated":
      "This version of the package carries a new engine: the scheduled backups keep running the previous one " +
      "until you install it.",
    "engine.review": "Review and install",
    "engine.title": "Install the engine",
    "engine.intro":
      "The backups run these three programs as root from {dir}. Installing copies them there from the package " +
      "and checks each one against its SHA-256 digest below: compare the digests with the release's SHA256SUMS.",
    "engine.version": "Package version {version}",
    "engine.releases": "syno-restic releases on GitHub",
    "engine.script": "The script that runs as root",
    "engine.install": "Install",
    "engine.installing": "Installing…",
    "engine.timeout": "The engine is still not installed: run the script above as root to see why.",
    "password.title": "DSM password",
    "password.why": "A task that runs as root changes only with the password of the administrator logged in to DSM.",
    "password.label": "Password",
    "button.ok": "OK",
    "button.cancel": "Cancel",
    "button.close": "Close",
    "schedule.every_day": "Every day at {time}",
    "schedule.days": "{days} at {time}",
    "schedule.custom": "Custom schedule",
    "day.0": "Sun",
    "day.1": "Mon",
    "day.2": "Tue",
    "day.3": "Wed",
    "day.4": "Thu",
    "day.5": "Fri",
    "day.6": "Sat",
  },
  it: {
    session_expired: "La sessione DSM è scaduta: accedi di nuovo a DSM, poi riprova.",
    "error.code": "Errore {code}",
    "start.open_from_dsm": "Apri syno-restic dal menu principale di DSM, con l'accesso di un amministratore.",
    "start.admins_only": "Solo per gli amministratori locali.",
    "start.failed": "syno-restic non può partire: {error}",
    "engine.missing": "Il motore non è installato: nessun backup può partire finché non lo installi.",
    "engine.outdated":
      "Questa versione del pacchetto porta un motore nuovo: i backup pianificati continuano a usare il precedente " +
      "finché non lo installi.",
    "engine.review": "Controlla e installa",
    "engine.title": "Installa il motore",
    "engine.intro":
      "I backup eseguono questi tre programmi come root da {dir}. L'installazione li copia lì dal pacchetto e " +
      "controlla ciascuno con il suo digest SHA-256 qui sotto: confronta i digest con il SHA256SUMS della release.",
    "engine.version": "Versione del pacchetto {version}",
    "engine.releases": "Le release di syno-restic su GitHub",
    "engine.script": "Lo script eseguito come root",
    "engine.install": "Installa",
    "engine.installing": "Installazione in corso…",
    "engine.timeout":
      "Il motore non risulta ancora installato: esegui lo script qui sopra come root per vedere perché.",
    "password.title": "Password di DSM",
    "password.why":
      "Un'attività che gira come root cambia solo con la password dell'amministratore che ha fatto l'accesso a DSM.",
    "password.label": "Password",
    "button.ok": "OK",
    "button.cancel": "Annulla",
    "button.close": "Chiudi",
    "schedule.every_day": "Ogni giorno alle {time}",
    "schedule.days": "{days} alle {time}",
    "schedule.custom": "Pianificazione personalizzata",
    "day.0": "dom",
    "day.1": "lun",
    "day.2": "mar",
    "day.3": "mer",
    "day.4": "gio",
    "day.5": "ven",
    "day.6": "sab",
  },
};

let lang = "en";

export function setLang(next) {
  lang = Object.hasOwn(STRINGS, next) ? next : "en";
}

/** "it" when the first of the browser's languages that we have is Italian, else "en". */
export function pickLang(languages) {
  for (const l of languages) {
    const base = String(l).toLowerCase().split("-")[0];
    if (Object.hasOwn(STRINGS, base)) return base;
  }
  return "en";
}

/** The string for `key` with its `{name}` variables filled; a key without a string is its own text. */
export function t(key, vars = {}) {
  const s = STRINGS[lang][key] ?? STRINGS.en[key] ?? key;
  return s.replace(/\{(\w+)\}/g, (m, name) => (Object.hasOwn(vars, name) ? String(vars[name]) : m));
}
