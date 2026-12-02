import { test } from "node:test";
import assert from "node:assert/strict";
import { createApi, ApiError } from "../ui/lib/api.js";

const ok = (data = {}) => ({ success: true, data });
const fail = (code, key, detail) => ({ success: false, error: { code, key, detail } });
const httpError = (status) => ({ httpStatus: status });

// A fetch that records every request and answers from a queue: a JSON body with HTTP 200, or httpError(status).
function fakeFetch(...replies) {
  const calls = [];
  async function fetch(url, init = {}) {
    calls.push({ url, init });
    const reply = replies.shift();
    if (reply === undefined) throw new Error(`unexpected request to ${url}`);
    if (reply.httpStatus) {
      return { ok: false, status: reply.httpStatus, json: async () => { throw new SyntaxError("not JSON"); } };
    }
    return { ok: true, status: 200, json: async () => reply };
  }
  return { fetch, calls };
}

// An api whose session token is "T1" until renew() makes it "T2"; `renewals` counts renew() calls.
function setup(...replies) {
  const { fetch, calls } = fakeFetch(...replies);
  const state = { token: "T1", renewals: 0 };
  const api = createApi({
    fetch,
    token: () => state.token,
    renew: async () => {
      state.renewals++;
      state.token = "T2";
    },
  });
  return { api, calls, state };
}

const isApiError = (code, key = "", detail = "") => (err) =>
  err instanceof ApiError && err.code === code && err.key === key && err.detail === detail;

test("a call is a JSON POST to api.cgi?method=… with the session token and the parameters as body", async () => {
  const { api, calls } = setup(ok({ plans: [] }), ok());
  assert.deepEqual(await api.call("plans.list"), { plans: [] });
  await api.call("plans.delete", { id: "docs" });
  const [list, del] = calls;
  assert.equal(list.url, "api.cgi?method=plans.list");
  assert.equal(list.init.method, "POST");
  assert.equal(list.init.credentials, "same-origin");
  assert.equal(list.init.headers["Content-Type"], "application/json");
  assert.equal(list.init.headers["X-SYNO-TOKEN"], "T1");
  assert.equal(list.init.body, "{}");
  assert.equal(del.url, "api.cgi?method=plans.delete");
  assert.deepEqual(JSON.parse(del.init.body), { id: "docs" });
});

test("an error reply is an ApiError with code, key and detail", async () => {
  const { api, calls, state } = setup(fail(400, "name", "too long"));
  await assert.rejects(api.call("plans.save", {}), isApiError(400, "name", "too long"));
  assert.equal(calls.length, 1);
  assert.equal(state.renewals, 0);
});

test("an HTTP error is ApiError 0", async () => {
  const { api, calls } = setup(httpError(500));
  await assert.rejects(api.call("status"), (err) => err instanceof ApiError && err.code === 0);
  assert.equal(calls.length, 1);
});

// Review Focus 1: the DSM session ended while a form was open.
test("a 105 renews the session token once and repeats the call with the new token", async () => {
  const { api, calls, state } = setup(fail(105), ok({ plans: [] }));
  assert.deepEqual(await api.call("plans.list"), { plans: [] });
  assert.equal(state.renewals, 1);
  assert.equal(calls.length, 2);
  assert.equal(calls[0].init.headers["X-SYNO-TOKEN"], "T1");
  assert.equal(calls[1].url, "api.cgi?method=plans.list");
  assert.equal(calls[1].init.headers["X-SYNO-TOKEN"], "T2");
});

test("105 twice is ApiError 105 after exactly two requests", async () => {
  const { api, calls, state } = setup(fail(105), fail(105));
  await assert.rejects(api.call("plans.list"), (err) => err instanceof ApiError && err.code === 105);
  assert.equal(calls.length, 2);
  assert.equal(state.renewals, 1);
});

test("a renewal that fails is the call's error, the call not repeated", async () => {
  const { fetch, calls } = fakeFetch(fail(105));
  const gone = new Error("no session");
  const api = createApi({ fetch, token: () => "T1", renew: async () => { throw gone; } });
  await assert.rejects(api.call("plans.list"), (err) => err === gone);
  assert.equal(calls.length, 1);
});
