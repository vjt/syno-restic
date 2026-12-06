# DSM calls the page makes

Measured on DSM 7.2.2 (milestone 0's spike, milestone 2's Tasks 9 and 18). Field names and shapes only: the fixtures in
`test/fixtures/dsm/` are the replies, with names replaced, except `tasks-list.json` and `task-get.json`: those are
built from the shapes below, not recorded (task 1's `action` is invented). «Admin session» = a local administrator
logged in to DSM in the same browser; the page sends DSM's own cookies (`credentials: "same-origin"`), never a login
of its own.

## Conventions

- Every call except `login.cgi` is a `POST /webapi/entry.cgi` with a form body: `api`, `method`, `version` plain,
  every other parameter value JSON-encoded (`owner=%22root%22`, `tasks=%5B%7B%22id%22%3A6…`). DSM's own client
  does the same. File Station also accepts bare strings for `folder_path` and `filetype`; the page does not rely
  on it.
- Header `X-SYNO-TOKEN: <SynoToken>`. The session cookie alone is refused with error 119.
- Reply: `{"success": true, "data": {…}}` (some calls: `{"success": true}` with no `data`), or
  `{"success": false, "error": {"code": N}}`. Codes seen: 119 (cookie without a token), 152
  (root task without a valid `SynoConfirmPWToken`), 408 (File Station: no such folder), 3121 (`PasswordConfirm`:
  wrong password), 4800 (a parameter of the wrong JSON type).

## Session token: `GET /webman/login.cgi`

Same origin, the session's cookies, no parameters. `Content-Type: text/html`, but the body is JSON, pretty-printed:

- With a session (`login.json`): `{"SynoToken": "…", "result": "success", "success": true}`. The token is the
  `synotoken` the login returned. The reply also renews the session cookie (`id`, `max-age` 7 days).
- Without one, or after logout (`login-nosession.json`): `{"reason": "error_cantlogin", "result": "error",
  "success": false}`. HTTP 200 in both cases: success is read from the body.

A cross-origin page cannot read this reply; the package's CGI never fetches it.

## Password confirmation: `SYNO.Core.User.PasswordConfirm` `auth` v2

`{password}` → `{SynoConfirmPWToken}`. Needed by `TaskScheduler.Root` `create` and `set` only (spike). One token
served three calls within seconds; reused 8 minutes later it was refused (152).

A wrong password: `{"error": {"code": 3121}, "success": false}`, after one request. 3121 is no session code, so the
page neither renews the token nor sends the password again (each attempt counts toward DSM's auto-block). The code
is read as «wrong password» from this call only.

## Task Scheduler

### `SYNO.Core.TaskScheduler.Root` `create` v4, `set` v4

Parameters: `name`, `owner: "root"`, `enable`, `type: "script"`, `schedule`, `extra: {script, notify_enable,
notify_if_error, notify_mail}`, `SynoConfirmPWToken`; `set` adds `id`. → `{id}`.

- `name`: the API takes any name, but DSM's own editor (Control Panel → Task Scheduler → Edit) checks it against
  its vtype `schedulertaskname`, `/^([A-Za-z0-9_\.\-][A-Za-z0-9 _\.\-]{0,127}[A-Za-z0-9_\.\-]|[A-Za-z0-9_\.\-])$/`,
  and refuses to save any change to a task whose name fails it (a colon, any other punctuation, non-ASCII) until
  the task is renamed. The page's names pass it: `syno-restic <id>`, `syno-restic install the engine`,
  `syno-restic remove the engine`.

- From an admin session the confirmation token is mandatory (152 without). From a root shell (`synowebapi --exec`,
  runner `SYSTEM_ADMIN`) it is not asked.
- Ids are reused (a new task can inherit a deleted task's history) and are not handed out in order: two tasks
  created back to back got 8 and 11 while 2, 4 and 5 were not in the list.
- A **multi-line script is accepted** (created from a root shell) and stored with its newlines (`get` returns
  them).
- `schedule` for a weekly task (`date_type: 0`):

  ```json
  {"date_type":0,"date":"2026/12/1","week_day":"0,1,2,3,4,5,6","repeat_date":1001,"hour":3,"minute":0,
   "repeat_hour":0,"repeat_min":0,"last_work_hour":3,"monthly_week":[]}
  ```

  DSM replaces `date` with the day the task was created (`"2026/12/1"` sent on 2 December came back as
  `"2026/12/2"`). `get` adds `"version": 4`, `repeat_hour_store_config` and `repeat_min_store_config`: lists
  (`[1,…,23]`, `[1,5,10,15,20,30]`) on a task saved from DSM's own editor, `null` on one created through the API
  without them.

### `SYNO.Core.TaskScheduler` `list` v3

No parameters. → `{tasks: [{id, name, owner, real_owner, type, enable, action, next_trigger_time, can_run,
can_edit, can_delete}], total}`.

- `type`: `"script"` for user-defined scripts, `"custom"` for tasks of DSM's own kinds (the S.M.A.R.T. test, for
  one).
- `action`: `"Run: "` followed by the script. A one-line script of 160 characters came back whole. **Newlines
  become spaces**: a two-line script reads `Run: <line 1> <line 2>`, so a multi-line script is read with `get`,
  never from `action`. The plan tasks' one-line commands are read from `action`.
- `next_trigger_time`: `"YYYY-MM-DD HH:MM"`, present even when the task is disabled.
- An admin session and a root shell get the same `data` (the root shell adds a top-level `httpd_restart`).

### `SYNO.Core.TaskScheduler` `get` v4

`{id}` → `{id, name, owner, type, enable, action, schedule, extra: {script, notify_enable, notify_if_error,
notify_mail}, can_edit_name, can_edit_owner}`. `extra.script` keeps the newlines `action` loses.

### `SYNO.Core.TaskScheduler` `run` v2, `delete` v2

`{tasks: [{id, real_owner: "root"}, …]}` → `{"success": true}`, no `data`. No confirmation token.

- **`run` starts a disabled task**: a disabled two-line task was run from an admin session and both of its
  commands had run within a second. One-off root tasks stay `enable: false` from creation to deletion.
- `delete` takes several tasks in one call.
- **`delete` kills a run still going**: on a task running `sleep 90` it returned success, the script was gone 2 s
  later, and the task went with its history. A one-off task whose run still goes is left in Task Scheduler.

### `SYNO.Core.TaskScheduler` `get_history_status_list` v1

From the admin's session. `{id}` → `data` = the task's runs, newest first: `[{exit_code, exit_type, start_time,
stop_time, timestamp}]`. `exit_type` is `"running"`, `"normal"` or `"by_signal"`; `start_time` and `stop_time`
are `"YYYY-MM-DD HH:MM:SS"`, `stop_time` `""` while the run goes on; `timestamp` is epoch seconds as a string.
An id that no task has gives `[]` (measured). A new task that never ran is not measured, and `[]` is not to be
counted on: its id may be a deleted task's, whose runs it may list (below).

- A run appears about 1.5 s after `run` with `exit_type: "running"` and `stop_time: ""`, then turns `"normal"`
  with its `stop_time` and `exit_code`.
- Ids are reused, and a new task may list the runs of a deleted task that had its id: the page reads the history
  before `run`, and only a run not listed then is the one it started.

## File Station

From the admin's session. A root shell (`synowebapi`) answers with the same shapes plus a top-level
`httpd_restart`, but **lists fewer shares** (17 for the admin, 14 for root: no `home` and two others missing):
the page uses the admin's session.

### `SYNO.FileStation.List` `list_share` v2

`additional: ["real_path"]` → `{offset, shares: [{name, path, isdir, additional: {real_path}}], total}`
(`shares.json`).

- `path` is the share's virtual path (`/docs`), `real_path` where it lives (`/volume1/docs`).
- Sorted by name, case-insensitively. Without `limit` every share comes back in one reply.
- `home` is DSM's alias for the caller's own home: `real_path` `/volumeN/homes/<user>`, inside the `homes`
  share.

### `SYNO.FileStation.List` `list` v2

`folder_path: "/docs"`, `filetype: "dir"`, `additional: ["real_path"]` → `{files: [{name, path, isdir, additional:
{real_path}}], offset, total}` (`dirs.json`).

- `filetype: "dir"` returns folders only (93 of a folder's 234 entries). Without `limit` all of them come back in
  one reply.
- `path` is virtual (`/docs/2026`); `real_path` is `/volumeN` + `path`.
- A folder that does not exist → error 408.

## The package's files as DSM serves them

`ui/` under `/webman/3rdparty/syno-restic/`: static files with `ETag` and `Last-Modified` (the build time) and no
`Cache-Control` (Task 18). Chrome then reuses a cached file for a while without asking (heuristic freshness): after
an upgrade a reload ran the previous release's modules and stylesheet, and only `engine.json`, fetched with
`cache: "no-store"`, was new. Hence `loader.js`, the same in every release, which reads the version from
`engine.json` and loads `app.css` and `app.js` under `?v=<version>`, and `build-spk.sh` putting the same `?v=` on
every import between the modules.

## The package's CGI as DSM serves it

`/webman/3rdparty/syno-restic/api.cgi` runs as the package user with no session check by DSM (spike). Measured
in Task 9: when the CGI answers **without reading a request body it was sent** (every 105 from the gate, 103
for an unknown method, 101 for a body over 1 MiB), the reply arrives but the response is cut at the HTTP layer:
HTTP/2 `RST_STREAM INTERNAL_ERROR` after the body, HTTP/1.1 a chunked reply without its last chunk. With an
empty body, or once the CGI has read the body, the reply ends cleanly. See the design's «Milestone 2
measurements». Since then the CGI discards the body (CONTENT_LENGTH bytes, at most 1 MiB, never parsed) before
every early reply; not yet measured on the NAS.

## Calls used from a root shell (the controller's, not the page's)

`/usr/syno/bin/synowebapi --exec api=… method=… version=… key=<JSON value> …`, which prints the reply on stdout
and on stderr a line `Exec WebAPI: api=…, param={…}` that echoes every parameter, passwords included: keep
stderr off screens and logs. Parameter values are on the command line, visible in `ps` while the call runs.

- `SYNO.Core.User` `create` v1: `{name, password, description, email, expired: "normal", cannot_chg_passwd,
  passwd_never_expire, notify_by_email, send_password}` → `{name, uid}`.
- `SYNO.Core.Group.Member` `change` v1: `{group: "administrators", add_member: [name], remove_member: []}` → `{}`.
  The user appears in the fourth field of `/etc/group`'s `administrators` line.
- `SYNO.Core.User` `delete` v1: `{name: [name, …]}` → `success: true` with `data.errors` `[3102, …]`, one per user,
  and the users and their homes are gone (`get` then answers 3106, as for a name never created).
- `SYNO.Core.User` `get` v1 `{name}`: 3106 when there is no such user.
- Login from a client (not the page): `SYNO.API.Auth` `login` v6 with `account`, `passwd`, `format: "cookie"`,
  `enable_syno_token: "yes"` → cookies `id` and `did`, and `{sid, did, synotoken, is_portal_port}`.
