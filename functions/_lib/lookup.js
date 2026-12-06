// Lookups over the static files (SPEC.md, Feed, By name and By URL): a server by its name, by one
// of its URLs, with at most three static reads: the by-url shard, then the by-name shards of what
// it names. The Function never reads a catalog part or a page, and a path it reads is built from
// a SHA-256 digest, never from the request.
import { normaliseURL, refsFor, shardOf } from "../../site/assets/urlkey.js";

// Most servers an answer to a URL holds. One URL can be published by a thousand servers (a
// platform's own), and each is a read and a parse of a by-name shard of about 300 KB.
export const MAX_SERVERS = 5;

const MAX_NAME = 256;
const MAX_URL = 2048;
const CONTROL = /[\u0000-\u001f\u007f]/;

/** A Lookup error carries the HTTP status and the message the client gets. */
export class LookupError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

async function readJSON(env, origin, path) {
  const res = await env.ASSETS.fetch(new Request(new URL(path, origin)));
  // A shard that is not there is not a missing server but a broken publication: the shards are
  // all written, even the empty ones. The host answers a missing file with 404.html.
  if (!res.ok || !(res.headers.get("Content-Type") || "").includes("json")) {
    throw new LookupError(502, "the publication is incomplete: " + path);
  }
  return res.json();
}

/** byName returns the by-name shard's entry for a name and the shard's info, or null. */
export async function byName(env, origin, name) {
  if (typeof name !== "string" || !name || name.length > MAX_NAME || CONTROL.test(name)) {
    throw new LookupError(400, "name must be a server name as the Registry lists it, such as com.notion/mcp");
  }
  const shard = await readJSON(env, origin, `/v0/by-name/${await shardOf(name)}.json`);
  return Object.hasOwn(shard.servers, name) ? { info: shard.info, entry: shard.servers[name] } : null;
}

/** lookupName answers {info, servers: [entry]} for a server name. */
export async function lookupName(env, origin, name) {
  const found = await byName(env, origin, name);
  if (!found) throw new LookupError(404, "no server of this name in the publication (mcporigin lists servers with a streamable-http remote)");
  return { info: found.info, servers: [found.entry] };
}

/** lookupURL answers {info, url, total, servers, matches} for a remote URL: the servers that
 * publish it (at most MAX_SERVERS, by name; total counts them all), and which of their remotes
 * matched. */
export async function lookupURL(env, origin, input) {
  if (typeof input !== "string" || !input || input.length > MAX_URL || CONTROL.test(input)) {
    throw new LookupError(400, "url must be the remote URL of a server, https://… as in a client's configuration");
  }
  const norm = normaliseURL(input);
  if (!norm) throw new LookupError(400, "url must be an http or https URL with a host");
  const index = await readJSON(env, origin, `/v0/by-url/${await shardOf(norm.host)}.json`);
  const refs = refsFor(index.urls, norm.key);
  if (!refs.length) throw new LookupError(404, "no server in the publication has this remote URL");
  const names = [...new Set(refs.map((r) => r.name))];
  const shown = names.slice(0, MAX_SERVERS);
  const found = await Promise.all(shown.map((n) => byName(env, origin, n)));
  const servers = found.filter(Boolean);
  if (!servers.length) throw new LookupError(502, "the publication is inconsistent: the index names servers that are not there");
  return {
    info: servers[0].info,
    url: norm.key,
    total: names.length,
    servers: servers.map((f) => f.entry),
    matches: refs.filter((r) => shown.includes(r.name)),
  };
}
