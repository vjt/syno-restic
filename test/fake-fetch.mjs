// A fetch for the clients' tests: it records every request and answers from a queue of replies.

export const httpError = (status) => ({ httpStatus: status });
export const networkError = () => ({ networkError: true });

/**
 * Each reply is a JSON body (HTTP 200), httpError(status) or networkError() (the fetch rejects).
 * `calls` holds `{url, init, form}`, `form` being the body read as a form (entry.cgi's requests).
 */
export function fakeFetch(...replies) {
  const calls = [];
  async function fetch(url, init = {}) {
    calls.push({ url, init, form: new URLSearchParams(typeof init.body === "string" ? init.body : "") });
    const reply = replies.shift();
    if (reply === undefined) throw new Error(`unexpected request to ${url}`);
    if (reply.networkError) throw new TypeError("Failed to fetch");
    if (reply.httpStatus) {
      return { ok: false, status: reply.httpStatus, json: async () => { throw new SyntaxError("not JSON"); } };
    }
    return { ok: true, status: 200, json: async () => reply };
  }
  return { fetch, calls };
}
