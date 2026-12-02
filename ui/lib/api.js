// The package's API (api.cgi, next to the page), called in the administrator's DSM session.

/** An error reply of the package's API; `code` is 0 when no reply of the API arrived. */
export class ApiError extends Error {
  constructor(code, key = "", detail = "") {
    super(`API error ${code}${key ? ` ${key}` : ""}${detail ? `: ${detail}` : ""}`);
    this.name = "ApiError";
    this.code = code;
    this.key = key;
    this.detail = detail;
  }
}

// The gate's refusal: not a local administrator's session, or a stale token.
const NOT_ADMIN_SESSION = 105;

/** `token()` gives DSM's current SynoToken; `renew()` reads it again (dsm.start). */
export function createApi({ fetch, token, renew }) {
  async function post(method, params) {
    let res;
    try {
      res = await fetch(`api.cgi?method=${encodeURIComponent(method)}`, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", "X-SYNO-TOKEN": token() },
        body: JSON.stringify(params),
      });
    } catch (err) {
      throw new ApiError(0, "", err.message);
    }
    const reply = res.ok ? await res.json().catch(() => null) : null;
    if (!reply) throw new ApiError(0, "", `HTTP ${res.status}`);
    if (reply.success === true) return reply.data ?? {};
    const { code = 0, key = "", detail = "" } = reply.error ?? {};
    throw new ApiError(code, key, detail);
  }

  return {
    /** One API call; after a 105 it renews the token and repeats the call once. */
    async call(method, params = {}) {
      try {
        return await post(method, params);
      } catch (err) {
        if (!(err instanceof ApiError) || err.code !== NOT_ADMIN_SESSION) throw err;
        await renew();
        return post(method, params);
      }
    },
  };
}
