import { test } from "node:test";
import assert from "node:assert/strict";
import { formValues, saveParams, describeOptions, formErrorText } from "../ui/views/destinations.js";
import { ApiError } from "../ui/lib/api.js";
import { t, setLang } from "../ui/lib/i18n.js";

// destinations.list entries, as internal/api/destinations.go writes them, plus secrets a reply must never carry:
// the forms take none of them.
const drive = {
  name: "cloud",
  type: "drive",
  options: {
    client_id: "cid.apps.googleusercontent.com",
    scope: "drive",
    team_drive: "0ABcd",
    client_secret: "S",
    token: "T",
  },
  public_key: "",
  plans: [],
};
const sftpKey = {
  name: "offsite",
  type: "sftp",
  options: { host: "backup.example", user: "nas", key_pem: "K", pass: "P" },
  public_key: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample syno-restic",
  plans: ["docs"],
};
const sftpPassword = {
  ...sftpKey,
  name: "nas2",
  options: { host: "nas2.example", port: "2222", user: "nas" },
  public_key: "",
};

test("a new destination's form starts from the defaults", () => {
  assert.deepEqual(formValues("drive"), {
    name: "",
    client_id: "",
    client_secret: "",
    scope: "drive.file",
    team_drive: "",
    token: "",
  });
  assert.deepEqual(formValues("sftp"), { name: "", host: "", port: "22", user: "", auth: "key", password: "" });
});

test("an edit's form holds the public options and never a secret", () => {
  assert.deepEqual(formValues("drive", drive), {
    name: "cloud",
    client_id: "cid.apps.googleusercontent.com",
    client_secret: "",
    scope: "drive",
    team_drive: "0ABcd",
    token: "",
  });
  assert.deepEqual(formValues("sftp", sftpKey), {
    name: "offsite",
    host: "backup.example",
    port: "",
    user: "nas",
    auth: "key",
    password: "",
  });
  assert.deepEqual(formValues("sftp", sftpPassword), {
    name: "nas2",
    host: "nas2.example",
    port: "2222",
    user: "nas",
    auth: "password",
    password: "",
  });
});

test("Drive's save request: the API's field names, values trimmed, the pasted block as it is", () => {
  const pasted = "Paste the following into your remote machine --->\neyJ0b2tlbiI6In0\n<---End paste\n";
  assert.deepEqual(
    saveParams("drive", {
      name: " cloud ",
      client_id: " cid ",
      client_secret: " sec\n",
      scope: "drive",
      team_drive: " ",
      token: pasted,
    }),
    {
      name: "cloud",
      type: "drive",
      client_id: "cid",
      client_secret: "sec",
      scope: "drive",
      team_drive: "",
      token: pasted,
    },
  );
});

test("SFTP's save request: the password only with password authentication, untrimmed", () => {
  const values = {
    name: "offsite",
    host: " backup.example ",
    port: " 22 ",
    user: " nas ",
    auth: "key",
    password: "typed",
  };
  assert.deepEqual(saveParams("sftp", values), {
    name: "offsite",
    type: "sftp",
    host: "backup.example",
    port: "22",
    user: "nas",
    auth: "key",
    password: "",
  });
  assert.deepEqual(saveParams("sftp", { ...values, auth: "password", password: " pass word " }), {
    name: "offsite",
    type: "sftp",
    host: "backup.example",
    port: "22",
    user: "nas",
    auth: "password",
    password: " pass word ",
  });
  // An unchecked radio is not in the form's data: the API answers 400 auth.
  assert.equal(saveParams("sftp", { name: "x" }).auth, "");
});

test("the list shows a destination's public options", () => {
  setLang("en");
  assert.equal(
    describeOptions(drive, t),
    "client cid.apps.googleusercontent.com · the whole Drive · shared drive 0ABcd",
  );
  assert.equal(
    describeOptions({ ...drive, options: { client_id: "cid", scope: "drive.file" } }, t),
    "client cid · its own files only",
  );
  assert.equal(describeOptions(sftpKey, t), "nas@backup.example");
  assert.equal(describeOptions(sftpPassword, t), "nas@nas2.example:2222");
  const ipv6 = { ...sftpKey, options: { host: "fd00::1", port: "22", user: "nas" } };
  assert.equal(describeOptions(ipv6, t), "nas@[fd00::1]:22");
});

test("a refused field is named by its label; any other error keeps its own text", () => {
  setLang("en");
  assert.equal(
    formErrorText(new ApiError(400, "host", 'option "host": want 1-253 of A-Z a-z 0-9 . : -'), t),
    'Host: not accepted (option "host": want 1-253 of A-Z a-z 0-9 . : -)',
  );
  assert.equal(formErrorText(new ApiError(400, "client_secret"), t), "Client secret: not accepted");
  assert.equal(
    formErrorText(new ApiError(400, "token_no_refresh"), t),
    "Google gave no refresh token: run the command again and grant the access it asks for.",
  );
  assert.equal(formErrorText(new ApiError(502, "remote_failed", "x"), t), "rclone failed: x");
  assert.equal(formErrorText(new ApiError(400, "params"), t), "Error 400: params");
  assert.equal(formErrorText(new ApiError(105), t), "The DSM session has expired: log in to DSM again, then retry.");
  setLang("it");
  assert.equal(formErrorText(new ApiError(400, "port"), t), "Porta: valore non accettato");
  setLang("en");
});
