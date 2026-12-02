// English, and Italian when the browser asks for it.

export const STRINGS = {
  en: {
    session_expired: "The DSM session has expired: log in to DSM again, then retry.",
    "error.code": "Error {code}",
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
