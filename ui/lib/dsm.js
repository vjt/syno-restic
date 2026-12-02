// DSM's own Web API, called from the page in the administrator's DSM session. Shapes: docs/dsm-api.md.

/** A DSM error; `code` is DSM's error code, 0 when no usable DSM reply arrived. */
export class DsmError extends Error {
  constructor(code, message = `DSM error ${code}`) {
    super(message);
    this.name = "DsmError";
    this.code = code;
  }
}

// No permission, session timed out, session ended by another login, no token: a fresh SynoToken may cure them.
const SESSION_CODES = new Set([105, 106, 107, 119]);

const TASKS = "SYNO.Core.TaskScheduler";
const ROOT_TASKS = "SYNO.Core.TaskScheduler.Root";
const FILES = "SYNO.FileStation.List";
// list v3 shows a script task's action as a label («Run: » in English) and the whole script, newlines turned
// into spaces. The label may be in the admin's language: cut by its shape, up to a colon before any slash.
const ACTION_LABEL = /^[^/:：]*[:：]\s*/;

async function readJson(res) {
  if (!res.ok) return null;
  try {
    return await res.json();
  } catch {
    return null;
  }
}

function taskParams({ name, enable, schedule, script, notify }, confirmToken) {
  return {
    name,
    owner: "root",
    enable,
    type: "script",
    schedule,
    extra: { script, notify_enable: notify.enable, notify_if_error: notify.onlyOnError, notify_mail: notify.mail },
    SynoConfirmPWToken: confirmToken,
  };
}

export function createDsm({ fetch }) {
  let synoToken = "";

  async function send(url, init) {
    try {
      return await fetch(url, init);
    } catch (err) {
      throw new DsmError(0, `DSM unreachable: ${err.message}`);
    }
  }

  /** Reads the session's SynoToken from login.cgi; DsmError 119 when there is no session. */
  async function start() {
    const res = await send("/webman/login.cgi", { credentials: "same-origin", cache: "no-store" });
    const reply = await readJson(res);
    synoToken = typeof reply?.SynoToken === "string" ? reply.SynoToken : "";
    if (!synoToken) throw new DsmError(119);
  }

  async function post(api, method, version, params) {
    const form = new URLSearchParams({ api, method, version: String(version) });
    for (const [key, value] of Object.entries(params)) form.set(key, JSON.stringify(value));
    const headers = { "Content-Type": "application/x-www-form-urlencoded" };
    if (synoToken) headers["X-SYNO-TOKEN"] = synoToken;
    const res = await send("/webapi/entry.cgi", {
      method: "POST",
      credentials: "same-origin",
      headers,
      body: form.toString(),
    });
    const reply = await readJson(res);
    if (reply?.success !== true) throw new DsmError(reply?.error?.code ?? 0);
    return reply.data ?? {};
  }

  /** One WebAPI call; after a session error it reads the token again and repeats the call once. */
  async function call(api, method, version, params = {}) {
    try {
      return await post(api, method, version, params);
    } catch (err) {
      if (!(err instanceof DsmError) || !SESSION_CODES.has(err.code)) throw err;
      await start();
      return post(api, method, version, params);
    }
  }

  return {
    start,
    token: () => synoToken,
    call,

    async confirmPassword(password) {
      const data = await call("SYNO.Core.User.PasswordConfirm", "auth", 2, { password });
      return data.SynoConfirmPWToken;
    },

    /** Root script tasks; `script` is read from list's action, fine for the one-line commands of plans. */
    async planTasks() {
      const { tasks = [], total } = await call(TASKS, "list", 3);
      // A partial list would hide a plan's task, and saving the plan would then add another.
      if (total > tasks.length) throw new DsmError(0, `Task Scheduler listed ${tasks.length} of ${total} tasks`);
      return tasks
        .filter((t) => t.owner === "root" && t.real_owner === "root" && t.type === "script")
        .map((t) => ({
          id: t.id,
          name: t.name,
          enable: t.enable,
          nextRun: t.next_trigger_time,
          script: t.action.replace(ACTION_LABEL, ""),
        }));
    },

    /** `schedule` as DSM returns it: `date` is the creation day, the store configs may be null. */
    async getTask(id) {
      const task = await call(TASKS, "get", 4, { id });
      const extra = task.extra ?? {};
      return {
        id: task.id,
        name: task.name,
        enable: task.enable,
        schedule: task.schedule,
        script: extra.script,
        notify: {
          enable: extra.notify_enable === true,
          mail: extra.notify_mail ?? "",
          onlyOnError: extra.notify_if_error === true,
        },
      };
    },

    async createTask(spec, confirmToken) {
      const { id } = await call(ROOT_TASKS, "create", 4, taskParams(spec, confirmToken));
      return id;
    },

    async setTask(id, spec, confirmToken) {
      await call(ROOT_TASKS, "set", 4, { id, ...taskParams(spec, confirmToken) });
    },

    async runTask(id) {
      await call(TASKS, "run", 2, { tasks: [{ id, real_owner: "root" }] });
    },

    async deleteTask(id) {
      await call(TASKS, "delete", 2, { tasks: [{ id, real_owner: "root" }] });
    },

    /** Shared folders: `path` is where the share lives (`/volume1/docs`). */
    async listShares() {
      const { shares = [] } = await call(FILES, "list_share", 2, { additional: ["real_path"] });
      return shares.map((s) => ({ name: s.name, path: s.additional?.real_path }));
    },

    /** The folders in a virtual path (`/docs`): `virtual` to list further, `path` where it lives. */
    async listDirs(virtualPath) {
      const { files = [] } = await call(FILES, "list", 2, {
        folder_path: virtualPath,
        filetype: "dir",
        additional: ["real_path"],
      });
      return files.map((f) => ({ name: f.name, virtual: f.path, path: f.additional?.real_path }));
    },
  };
}
