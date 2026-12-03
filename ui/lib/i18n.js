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
    "error.token_invalid": "This is not what rclone printed: copy the whole block it printed and paste it again.",
    "error.token_no_refresh":
      "Google gave no refresh token: run the command again and grant the access it asks for.",
    "error.remote_failed": "rclone failed: {detail}",
    "error.restic_failed": "restic failed: {detail}",
    "error.timeout": "No answer within 60 seconds: check that the destination can be reached, then retry.",
    "error.in_use": "These plans use it: {plans}. Delete them, or move them to another destination, first.",
    "error.type_changed": "A destination of another type has this name: choose another name.",
    "button.save": "Save",
    "button.test": "Test",
    "button.edit": "Edit",
    "button.delete": "Delete",
    "button.copy": "Copy",
    "button.copied": "Copied",
    "dest.title": "Destinations",
    "dest.loading": "Reading the destinations…",
    "dest.load_failed": "Cannot read the destinations: {error}",
    "dest.none": "No destination yet: add one to keep the backups in.",
    "dest.col.name": "Name",
    "dest.col.type": "Type",
    "dest.col.settings": "Settings",
    "dest.col.plans": "Plans",
    "dest.plans_none": "none",
    "dest.type.drive": "Google Drive",
    "dest.type.sftp": "SFTP",
    "dest.client": "client {id}",
    "dest.shared_drive": "shared drive {id}",
    "dest.scope_short.drive.file": "its own files only",
    "dest.scope_short.drive": "the whole Drive",
    "dest.public_key": "Public key",
    "dest.add_drive": "Add Google Drive",
    "dest.add_sftp": "Add SFTP",
    "dest.edit": "Edit {name}",
    "dest.field.name": "Name",
    "dest.field.client_id": "Client ID",
    "dest.field.client_secret": "Client secret",
    "dest.field.scope": "Access",
    "dest.field.team_drive": "Shared drive ID",
    "dest.field.token": "What rclone printed",
    "dest.field.host": "Host",
    "dest.field.port": "Port",
    "dest.field.user": "User",
    "dest.field.auth": "Authentication",
    "dest.field.password": "Password",
    "dest.hint.name": "1 to 32 lower-case letters, digits and -, not at either end.",
    "dest.hint.team_drive": "Optional: only for a shared drive, the ID at the end of its address.",
    "dest.hint.keep": "Leave empty to keep the stored one.",
    "dest.hint.authorize_secret":
      "The command needs the client secret: type it again above. Left empty, it keeps the stored one on Save only.",
    "dest.scope.drive.file": "Only what this client created",
    "dest.scope.drive": "Everything: needed to open a repository another client created",
    "dest.auth.password": "Password",
    "dest.auth.key": "A key made here",
    "dest.guide": "How to get a client ID and secret: the guide",
    "dest.authorize": "Show the authorization command",
    "dest.authorize_how":
      "Run this command on a computer with a web browser and rclone, sign in to Google and allow the access, then " +
      "paste below everything it prints.",
    "dest.err.field": "{field}: not accepted",
    "dest.saving": "Saving…",
    "dest.saved": "{name} saved.",
    "dest.save_failed": "{name} is not saved: {error}",
    "dest.plans_changed": "These plans now wait for approval: {plans}.",
    "dest.authorized_keys": "Add this line to ~/.ssh/authorized_keys on the server, then press Test:",
    "dest.testing": "Testing {name}…",
    "dest.test_ok": "{name}: the connection works.",
    "dest.test_failed": "{name}: the test failed: {error}",
    "dest.delete_confirm":
      "Delete the destination {name}? Only the connection is removed: the backups stay where they are.",
    "dest.deleted": "{name} deleted.",
    "dest.delete_failed": "{name} is not deleted: {error}",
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
    "error.token_invalid":
      "Questo non è ciò che ha stampato rclone: copia tutto il blocco che ha stampato e incollalo di nuovo.",
    "error.token_no_refresh":
      "Google non ha dato un refresh token: esegui di nuovo il comando e concedi l'accesso che chiede.",
    "error.remote_failed": "rclone non è riuscito: {detail}",
    "error.restic_failed": "restic non è riuscito: {detail}",
    "error.timeout": "Nessuna risposta entro 60 secondi: controlla che la destinazione sia raggiungibile, poi riprova.",
    "error.in_use": "La usano questi piani: {plans}. Prima eliminali o spostali su un'altra destinazione.",
    "error.type_changed": "Questo nome è già di una destinazione di un altro tipo: scegline un altro.",
    "button.save": "Salva",
    "button.test": "Prova",
    "button.edit": "Modifica",
    "button.delete": "Elimina",
    "button.copy": "Copia",
    "button.copied": "Copiato",
    "dest.title": "Destinazioni",
    "dest.loading": "Lettura delle destinazioni…",
    "dest.load_failed": "Impossibile leggere le destinazioni: {error}",
    "dest.none": "Ancora nessuna destinazione: aggiungine una dove tenere i backup.",
    "dest.col.name": "Nome",
    "dest.col.type": "Tipo",
    "dest.col.settings": "Impostazioni",
    "dest.col.plans": "Piani",
    "dest.plans_none": "nessuno",
    "dest.type.drive": "Google Drive",
    "dest.type.sftp": "SFTP",
    "dest.client": "client {id}",
    "dest.shared_drive": "unità condivisa {id}",
    "dest.scope_short.drive.file": "solo i suoi file",
    "dest.scope_short.drive": "tutto il Drive",
    "dest.public_key": "Chiave pubblica",
    "dest.add_drive": "Aggiungi Google Drive",
    "dest.add_sftp": "Aggiungi SFTP",
    "dest.edit": "Modifica {name}",
    "dest.field.name": "Nome",
    "dest.field.client_id": "ID client",
    "dest.field.client_secret": "Client secret",
    "dest.field.scope": "Accesso",
    "dest.field.team_drive": "ID dell'unità condivisa",
    "dest.field.token": "Ciò che ha stampato rclone",
    "dest.field.host": "Host",
    "dest.field.port": "Porta",
    "dest.field.user": "Utente",
    "dest.field.auth": "Autenticazione",
    "dest.field.password": "Password",
    "dest.hint.name": "Da 1 a 32 tra lettere minuscole, cifre e -, non all'inizio né alla fine.",
    "dest.hint.team_drive": "Facoltativo: solo per un'unità condivisa, l'ID in fondo al suo indirizzo.",
    "dest.hint.keep": "Lascia vuoto per tenere quello salvato.",
    "dest.hint.authorize_secret":
      "Il comando richiede il client secret: scrivilo di nuovo qui sopra. Lasciato vuoto, tiene quello salvato " +
      "solo con Salva.",
    "dest.scope.drive.file": "Solo ciò che ha creato questo client",
    "dest.scope.drive": "Tutto: serve per aprire un repository creato da un altro client",
    "dest.auth.password": "Password",
    "dest.auth.key": "Una chiave creata qui",
    "dest.guide": "Come ottenere ID client e secret: la guida",
    "dest.authorize": "Mostra il comando di autorizzazione",
    "dest.authorize_how":
      "Esegui questo comando su un computer con un browser e rclone, accedi a Google e consenti l'accesso, poi " +
      "incolla qui sotto tutto ciò che stampa.",
    "dest.err.field": "{field}: valore non accettato",
    "dest.saving": "Salvataggio…",
    "dest.saved": "{name} salvata.",
    "dest.save_failed": "{name} non è salvata: {error}",
    "dest.plans_changed": "Questi piani ora attendono l'approvazione: {plans}.",
    "dest.authorized_keys": "Aggiungi questa riga a ~/.ssh/authorized_keys sul server, poi premi Prova:",
    "dest.testing": "Prova di {name}…",
    "dest.test_ok": "{name}: la connessione funziona.",
    "dest.test_failed": "{name}: la prova non è riuscita: {error}",
    "dest.delete_confirm":
      "Eliminare la destinazione {name}? Si toglie solo il collegamento: i backup restano dove sono.",
    "dest.deleted": "{name} eliminata.",
    "dest.delete_failed": "{name} non è eliminata: {error}",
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
