// The destinations: where the plans keep their repositories. A list of the saved ones (their public options and the
// plans on each) with Test, Edit and Delete, and the form that adds or changes one: Google Drive, authorized by a
// command the admin runs on a computer with a browser, or SFTP, with a password or a key made here.
// No secret is ever put into a field; once a save went through, the secrets' fields are emptied and the form removed.

import { ApiError } from "../lib/api.js";
import { breakable, errorText, h, note } from "../lib/dom.js";

const GUIDE = "https://github.com/vjt/syno-restic/blob/main/docs/google-drive.md";
// The API's rule for a name (remote.ValidName), for the browser's own check; `-` escaped for the `v` flag.
const NAME_PATTERN = "[a-z0-9]([a-z0-9\\-]{0,30}[a-z0-9])?";
const TYPES = ["drive", "sftp"];
const SCOPES = ["drive.file", "drive"];
// The forms' fields, by the names the API's 400 errors give them: Drive's, then SFTP's.
const FIELDS = new Set(
  ["name", "client_id", "client_secret", "scope", "team_drive", "token", "host", "port", "user", "auth", "password"],
);
const SECRETS = ["client_secret", "token", "password"];

/** The values a form opens with: the defaults, or an existing destination's public options. Never a secret. */
export function formValues(type, dest = null) {
  const o = dest?.options ?? {};
  const name = dest?.name ?? "";
  if (type === "drive") {
    return {
      name,
      client_id: o.client_id ?? "",
      client_secret: "",
      scope: o.scope ?? "drive.file",
      team_drive: o.team_drive ?? "",
      token: "",
    };
  }
  if (!dest) return { name, host: "", port: "22", user: "", auth: "key", password: "" };
  const auth = dest.public_key ? "key" : "password";
  return { name, host: o.host ?? "", port: o.port ?? "", user: o.user ?? "", auth, password: "" };
}

/**
 * destinations.save's parameters from a form's values, trimmed but for what rclone printed and the password. The
 * password goes only with password authentication; an empty secret keeps the stored one (the API's rule).
 */
export function saveParams(type, values) {
  const raw = (k) => String(values[k] ?? "");
  const trimmed = (k) => raw(k).trim();
  if (type === "drive") {
    return {
      name: trimmed("name"),
      type,
      client_id: trimmed("client_id"),
      client_secret: trimmed("client_secret"),
      scope: trimmed("scope"),
      team_drive: trimmed("team_drive"),
      token: raw("token"),
    };
  }
  const auth = trimmed("auth");
  return {
    name: trimmed("name"),
    type,
    host: trimmed("host"),
    port: trimmed("port"),
    user: trimmed("user"),
    auth,
    password: auth === "password" ? raw("password") : "",
  };
}

/** A destination's public options in one line: Drive's client, access and shared drive; SFTP's user@host:port. */
export function describeOptions(dest, t) {
  const o = dest.options ?? {};
  if (dest.type === "drive") {
    const scope = SCOPES.includes(o.scope) ? t(`dest.scope_short.${o.scope}`) : o.scope;
    const shared = o.team_drive ? t("dest.shared_drive", { id: o.team_drive }) : null;
    return [t("dest.client", { id: o.client_id }), scope, shared].filter(Boolean).join(" · ");
  }
  const host = o.port && o.host?.includes(":") ? `[${o.host}]` : o.host;
  return `${o.user}@${host}${o.port ? `:${o.port}` : ""}`;
}

/** What a form says when the API refuses it: a field by its label, with the API's reason; else errorText's. */
export function formErrorText(err, t) {
  if (!(err instanceof ApiError) || err.code !== 400 || !FIELDS.has(err.key)) return errorText(err);
  const text = t("dest.err.field", { field: t(`dest.field.${err.key}`) });
  return err.detail ? `${text} (${err.detail})` : text;
}

/** A form's values by field name (a radio group without a choice is missing). */
const readForm = (form) => Object.fromEntries(new FormData(form));

/** A Copy button for `source`'s text where the browser allows the clipboard (a secure context: not plain HTTP). */
function copyButton(source, t) {
  if (!window.isSecureContext || !navigator.clipboard) return null;
  const button = h(
    "button",
    {
      type: "button",
      onclick: async () => {
        try {
          await navigator.clipboard.writeText(source.textContent);
          button.textContent = t("button.copied");
        } catch {
          // The text stays on screen, to select by hand.
        }
      },
    },
    t("button.copy"),
  );
  return button;
}

/** Draws the section: the list, read from the API; the add buttons; the place for a form, and for outcomes. */
export function mountDestinations(el, ctx) {
  const { api, t } = ctx;
  const list = h("div", { class: "list" }, h("p", {}, t("dest.loading")));
  const report = h("div", { class: "report", role: "status" });
  const slot = h("div");
  el.replaceChildren(
    h("h2", {}, t("dest.title")),
    list,
    report,
    h(
      "div",
      { class: "buttons start" },
      h("button", { type: "button", onclick: () => openForm("drive") }, t("dest.add_drive")),
      h("button", { type: "button", onclick: () => openForm("sftp") }, t("dest.add_sftp")),
    ),
    slot,
  );
  load();

  /** Reads the list again; a failure, of the call or of drawing a malformed reply, shows in its place. */
  async function load() {
    try {
      const { destinations = [] } = await api.call("destinations.list");
      list.replaceChildren(destinations.length ? table(destinations) : note(t("dest.none"), "empty"));
    } catch (err) {
      list.replaceChildren(note(t("dest.load_failed", { error: errorText(err) }), "error"));
    }
  }

  function table(destinations) {
    const heads = ["name", "type", "settings", "plans"].map((col) => h("th", {}, t(`dest.col.${col}`)));
    return h(
      "table",
      { class: "list" },
      h("thead", {}, h("tr", {}, heads, h("th"))),
      h("tbody", {}, destinations.map(row)),
    );
  }

  function row(dest) {
    const test = h("button", { type: "button", onclick: () => onTest(dest.name, test) }, t("button.test"));
    // Each cell names its column: a narrow screen shows the row as a card, the names above the values.
    const cell = (col, ...children) => h("td", { "data-label": t(`dest.col.${col}`) }, ...children);
    return h(
      "tr",
      {},
      cell("name", dest.name),
      cell("type", TYPES.includes(dest.type) ? t(`dest.type.${dest.type}`) : dest.type),
      cell("settings", breakable(describeOptions(dest, t)), dest.public_key && publicKey(dest.public_key)),
      cell("plans", dest.plans?.length ? dest.plans.join(", ") : t("dest.plans_none")),
      h(
        "td",
        { class: "actions" },
        h(
          "div",
          {},
          test,
          h("button", { type: "button", onclick: () => openForm(dest.type, dest) }, t("button.edit")),
          h("button", { type: "button", class: "danger", onclick: () => onDelete(dest.name) }, t("button.delete")),
        ),
      ),
    );
  }

  function publicKey(line) {
    const pre = h("pre", {}, line);
    return h("details", {}, h("summary", {}, t("dest.public_key")), pre, copyButton(pre, t));
  }

  /** destinations.test, its outcome in `outcome`; `button`, if any, disabled meanwhile. */
  async function runTest(name, outcome, button = null) {
    if (button) button.disabled = true;
    outcome.className = "message";
    outcome.textContent = t("dest.testing", { name });
    try {
      await api.call("destinations.test", { name });
      outcome.textContent = t("dest.test_ok", { name });
    } catch (err) {
      outcome.classList.add("error");
      outcome.textContent = t("dest.test_failed", { name, error: errorText(err) });
    } finally {
      if (button) button.disabled = false;
    }
  }

  function onTest(name, button) {
    const outcome = note("");
    report.replaceChildren(outcome);
    return runTest(name, outcome, button);
  }

  async function onDelete(name) {
    if (!window.confirm(t("dest.delete_confirm", { name }))) return;
    try {
      await api.call("destinations.delete", { name });
    } catch (err) {
      report.replaceChildren(note(t("dest.delete_failed", { name, error: errorText(err) }), "error"));
      return;
    }
    report.replaceChildren(note(t("dest.deleted", { name })));
    await load();
  }

  /**
   * After a save: the name and the plans now waiting for approval [pin], then the test; for a key, first the line
   * for authorized_keys and a Test button to press once it is there.
   */
  async function saved(reply) {
    const { name, public_key: line = "", plans_changed: changed = [] } = reply;
    const outcome = note("");
    const lines = [note(t("dest.saved", { name }))];
    if (changed.length) {
      lines.push(note(t("dest.plans_changed", { plans: changed.join(", ") }), "warn"));
      ctx.reloadPlans();
    }
    load();
    if (!line) {
      report.replaceChildren(...lines, outcome);
      await runTest(name, outcome);
      return;
    }
    const pre = h("pre", {}, line);
    const test = h(
      "button",
      { type: "button", class: "primary", onclick: () => runTest(name, outcome, test) },
      t("button.test"),
    );
    report.replaceChildren(
      ...lines,
      h("p", {}, t("dest.authorized_keys")),
      pre,
      h("div", { class: "buttons start" }, copyButton(pre, t), test),
      outcome,
    );
  }

  /** Removes the open form, its secrets' fields and the authorize command (it carries the client secret) emptied. */
  function dropForm() {
    const form = slot.querySelector("form");
    if (form) {
      for (const name of SECRETS) {
        const control = form.elements.namedItem(name);
        if (control) control.value = "";
      }
      for (const pre of form.querySelectorAll("pre")) pre.textContent = "";
    }
    slot.replaceChildren();
  }

  /** The form for a new destination of `type`, or for `dest`; it takes the place of any form open. */
  function openForm(type, dest = null) {
    const values = formValues(type, dest);
    const status = h("p", { class: "message", role: "status" });
    const fields = h("fieldset", {});
    const form = h(
      "form",
      { class: "destination", onsubmit: onSave },
      h("h3", {}, dest ? t("dest.edit", { name: dest.name }) : t(`dest.add_${type}`)),
      fields,
    );
    fields.append(
      ...(type === "drive" ? driveFields(values) : sftpFields(values)),
      status,
      h(
        "div",
        { class: "buttons" },
        h("button", { type: "button", onclick: dropForm }, t("button.cancel")),
        h("button", { type: "submit", class: "primary" }, t("button.save")),
      ),
    );
    dropForm();
    slot.replaceChildren(form);
    form.scrollIntoView?.({ block: "nearest" });

    function show(text) {
      for (const marked of form.querySelectorAll("[aria-invalid]")) marked.removeAttribute("aria-invalid");
      status.className = "message";
      status.textContent = text;
    }

    /** A failed call's text under the form, the field it names marked; what was typed stays. Not once off screen. */
    function fail(err) {
      if (!form.isConnected) return;
      status.className = "message error";
      status.textContent = formErrorText(err, t);
      const control = err instanceof ApiError && err.code === 400 ? form.elements.namedItem(err.key) : null;
      const first = control && !control.tagName ? control[0] : control; // a radio group: its first button
      first?.setAttribute("aria-invalid", "true");
      first?.focus();
    }

    /**
     * Saves, then the outcome in the section's report. Another form may have taken this one's place meanwhile: then
     * that form stays, and a failure of this one goes to the report, since nobody sees this one any more.
     */
    async function onSave(event) {
      event.preventDefault();
      show(t("dest.saving"));
      const name = form.elements.namedItem("name").value.trim();
      // No variable holds the request: once the call settles, the typed secrets are only in the fields.
      const saving = api.call("destinations.save", saveParams(type, readForm(form)));
      fields.disabled = true;
      let reply;
      try {
        reply = await saving;
      } catch (err) {
        fields.disabled = false;
        if (form.isConnected) fail(err);
        else report.replaceChildren(note(t("dest.save_failed", { name, error: formErrorText(err, t) }), "error"));
        return;
      }
      if (form.isConnected) dropForm();
      await saved(reply);
    }

    function nameField(value) {
      const input = text("name", value, { required: true, pattern: NAME_PATTERN, maxlength: 32, readonly: !!dest });
      return labelled("name", input, dest ? null : t("dest.hint.name"));
    }

    function driveFields(v) {
      const command = h("div", { class: "command" });
      const authorize = h("button", { type: "button", onclick: onAuthorize }, t("dest.authorize"));
      const keep = dest ? t("dest.hint.keep") : null;
      const token = h("textarea", {
        name: "token",
        rows: 5,
        required: !dest,
        autocomplete: "off",
        spellcheck: "false",
      });
      return [
        nameField(v.name),
        labelled("client_id", text("client_id", v.client_id, { required: true })),
        labelled("client_secret", secret("client_secret", !dest), keep),
        choice("scope", v.scope, SCOPES.map((scope) => [scope, `dest.scope.${scope}`])),
        labelled("team_drive", text("team_drive", v.team_drive), t("dest.hint.team_drive")),
        h("p", {}, h("a", { href: GUIDE, target: "_blank", rel: "noopener noreferrer" }, t("dest.guide"))),
        // On an edit the secret field may stay empty for Save, not for the command: say so where it is asked.
        h("div", { class: "buttons start" }, authorize, dest && h("small", {}, t("dest.hint.authorize_secret"))),
        command,
        labelled("token", token, keep),
      ];

      /** destinations.authorize's command for the client typed above, to run on a computer with a browser. */
      async function onAuthorize() {
        show("");
        authorize.disabled = true;
        try {
          const { client_id, client_secret, scope } = saveParams("drive", readForm(form));
          const reply = await api.call("destinations.authorize", { client_id, client_secret, scope });
          if (!form.isConnected) return; // another form took this one's place
          const pre = h("pre", {}, reply.command);
          command.replaceChildren(h("p", {}, t("dest.authorize_how")), pre, copyButton(pre, t));
        } catch (err) {
          command.replaceChildren();
          fail(err);
        } finally {
          authorize.disabled = false;
        }
      }
    }

    function sftpFields(v) {
      const password = labelled("password", secret("password", false), dest ? t("dest.hint.keep") : null);
      password.hidden = v.auth !== "password";
      const methods = [
        ["password", "dest.auth.password"],
        ["key", "dest.auth.key"],
      ];
      return [
        nameField(v.name),
        labelled("host", text("host", v.host, { required: true })),
        labelled("port", text("port", v.port, { inputmode: "numeric", placeholder: "22", maxlength: 5 })),
        labelled("user", text("user", v.user, { required: true })),
        choice("auth", v.auth, methods, (method) => {
          password.hidden = method !== "password";
        }),
        password,
      ];
    }
  }

  function labelled(name, control, hint = null) {
    return h("label", {}, t(`dest.field.${name}`), control, hint && h("small", {}, hint));
  }

  function text(name, value, attrs = {}) {
    return h("input", { name, value, autocomplete: "off", spellcheck: "false", ...attrs });
  }

  /** A secret's field: always empty, and `new-password` so that the browser fills in no saved password (DSM's). */
  function secret(name, required) {
    return h("input", { type: "password", name, required, autocomplete: "new-password" });
  }

  /** Radio buttons, `options` = [[value, string key]]; `onChange(value)` when one is chosen. */
  function choice(name, value, options, onChange = null) {
    const radio = (option) =>
      h("input", { type: "radio", name, value: option, checked: option === value, onchange: () => onChange?.(option) });
    return h(
      "fieldset",
      { class: "choice" },
      h("legend", {}, t(`dest.field.${name}`)),
      options.map(([option, key]) => h("label", {}, radio(option), t(key))),
    );
  }
}
