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

/** lookupName looks a server up by the name the Registry lists it under. */
export async function lookupName(name) {
  return { kind: "name", query: name, ...(await ask("name", name)) };
}

/** lookupURL looks up the servers that publish a remote URL. What is sent is the URL's
 * normalised form, whose query values are already replaced by "…", so a token in a pasted URL
 * never leaves the browser. */
export async function lookupURL(url) {
  const norm = normaliseURL(url);
  if (!norm) throw new LookupError(400, "That is not an http or https URL with a host.");
  return { kind: "url", query: url, ...(await ask("url", norm.key)) };
}

const SCHEME = /^[a-z][a-z0-9+.-]*:\/\//i;
const HOSTLIKE = /^[^\s/?#@]+\.[^\s/?#@]+([/?#]\S*)?$/;

/** check answers what a person typed, which may be a server name or a URL: text with a scheme is
 * a URL; anything else is a name first and, when no server has it and it looks like an address
 * (mcp.notion.com/mcp), https:// is put in front and it is a URL. Returns null for empty text. */
export async function check(text) {
  const q = String(text ?? "").trim();
  if (!q) return null;
  if (SCHEME.test(q)) {
    if (!/^https?:\/\//i.test(q)) throw new LookupError(400, "Only http and https URLs are published.");
    return lookupURL(q);
  }
  try {
    return await lookupName(q);
  } catch (e) {
    if (!(e instanceof LookupError) || e.status !== 404 || !HOSTLIKE.test(q)) throw e;
  }
  try {
    return await lookupURL("https://" + q);
  } catch (e) {
    if (e instanceof LookupError && e.status === 404) {
      throw new LookupError(404, "Nothing is published under this name, and no server has this address as its remote URL.");
    }
    throw e;
  }
}
