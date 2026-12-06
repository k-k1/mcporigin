// Looking a server up by name or by URL through the Function at /v0/lookup (SPEC.md, Feed,
// Lookup). No DOM here, so that anything on the site (the check box now, a tool for an agent
// later) can use it. A result is {kind, query, info, servers, matches?, total?}; a server that is
// not published is a LookupError with status 404, not a result.
import { normaliseURL } from "./urlkey.js";

export class LookupError extends Error {
  constructor(status, message) {
    super(message);
    this.name = "LookupError";
    this.status = status;
  }
}

async function ask(param, value) {
  const res = await fetch(`/v0/lookup?${param}=${encodeURIComponent(value)}`, { headers: { Accept: "application/json" } });
  let body = null;
  try {
    body = await res.json();
  } catch {}
  if (!res.ok) throw new LookupError(res.status, body?.error || `HTTP ${res.status}`);
  return body;
}

// A server name as the Registry writes one: a reverse-DNS namespace, "/", a name. Nothing else is
// ever sent as ?name=, so that text with a query or a fragment (a URL with a token, say) is never
// put in a name lookup.
const NAME = /^[A-Za-z0-9.-]+\/[A-Za-z0-9._-]+$/;
export const isName = (text) => text.length <= 256 && NAME.test(text);

/** lookupName looks a server up by the name the Registry lists it under. */
export async function lookupName(name) {
  if (!isName(name)) throw new LookupError(400, "That is not a server name such as com.notion/mcp.");
  return { kind: "name", query: name, ...(await ask("name", name)) };
}

/** lookupURL looks up the servers that publish a remote URL. What is sent is the URL's
 * normalised form, whose query values are already replaced by "…", so a token in a pasted URL
 * never leaves the browser. */
export async function lookupURL(url) {
  const norm = normaliseURL(url);
  if (!norm) throw new LookupError(400, "That is not an http or https URL with a plain host name.");
  return { kind: "url", query: url, ...(await ask("url", norm.key)) };
}

/** latest returns a function that starts a task and says, when asked, whether it is still the
 * newest: a slow answer to an earlier check must not replace the one the person is waiting for. */
export function latest() {
  let n = 0;
  return () => {
    const mine = ++n;
    return () => mine === n;
  };
}

const SCHEME = /^[a-z][a-z0-9+.-]*:\/\//i;
const HOSTLIKE = /^[^\s/?#@]+\.[^\s/?#@]+([/?#]\S*)?$/;

/** check answers what a person typed, which may be a server name or a URL: text with a scheme is
 * a URL; text in the shape of a Registry name is a name first and, when no server has it and it
 * looks like an address (mcp.notion.com/mcp), https:// is put in front and it is a URL; any other
 * text that looks like an address is a URL; the rest is refused here, sending nothing. Returns
 * null for empty text. */
export async function check(text) {
  const q = String(text ?? "").trim();
  if (!q) return null;
  if (SCHEME.test(q)) {
    if (!/^https?:\/\//i.test(q)) throw new LookupError(400, "Only http and https URLs are published.");
    return lookupURL(q);
  }
  if (isName(q)) {
    try {
      return await lookupName(q);
    } catch (e) {
      if (!(e instanceof LookupError) || e.status !== 404 || !HOSTLIKE.test(q)) throw e;
    }
  } else if (!HOSTLIKE.test(q)) {
    throw new LookupError(400, "That is neither a server name such as com.notion/mcp nor an address such as https://mcp.notion.com/mcp.");
  }
  try {
    return await lookupURL("https://" + q);
  } catch (e) {
    if (e instanceof LookupError && e.status === 404 && isName(q)) {
      throw new LookupError(404, "Nothing is published under this name, and no server has this address as its remote URL.");
    }
    throw e;
  }
}
