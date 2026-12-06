// Lookups over the static files (SPEC.md, Feed, By name and By URL): a server by its name, or by
// one of its URLs, with at most six static reads: the by-url shard, then the by-name shards of up
// to MAX_SERVERS servers it names (a shard is read once per request). The Function never reads a
// catalog part or a page, and a path it reads is built from a SHA-256 digest, never from the
// request.
import { normaliseURL, refsFor, shardOf } from "../../site/assets/urlkey.js";

// Most servers an answer to a URL holds. One URL can be published by a thousand servers (a
// platform's own), and each is a read and a parse of a by-name shard of about 300 KB.
export const MAX_SERVERS = 5;

const MAX_NAME = 256;
const MAX_URL = 2048;
const CONTROL = /[\u0000-\u001f\u007f]/;

/** A LookupError carries the HTTP status and the message the client gets. */
export class LookupError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

// What a client is told when a file is missing, is not JSON or lacks what it should hold, or when
// two files are of different publications: nothing it can fix, so one fixed message.
const BROKEN = "the publication could not be read consistently; try again shortly";
const broken = () => new LookupError(502, BROKEN);

/** failure turns anything thrown while answering into the JSON answer for it. */
export function failure(e, problem) {
  return e instanceof LookupError ? problem(e.status, e.message) : problem(502, BROKEN);
}

const isObject = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
const hasInfo = (d) => isObject(d) && isObject(d.info) && typeof d.info.generatedAt === "string";

/** A Reader reads the static files of one request, each at most once. */
class Reader {
  constructor(env, origin) {
    this.env = env;
    this.origin = origin;
    this.cache = new Map();
  }

  read(path, valid) {
    if (!this.cache.has(path)) {
      this.cache.set(
        path,
        (async () => {
          let doc;
          try {
            const res = await this.env.ASSETS.fetch(new Request(new URL(path, this.origin)));
            // The shards are all written, even the empty ones, so a missing one is a broken
            // publication, not a missing server. The host answers a missing file with 404.html.
            if (!res.ok || !(res.headers.get("Content-Type") || "").includes("json")) throw broken();
            doc = await res.json();
          } catch {
            throw broken();
          }
          if (!valid(doc)) throw broken();
          return doc;
        })(),
      );
    }
    return this.cache.get(path);
  }
}

export function reader(env, origin) {
  return new Reader(env, origin);
}

const validName = (d) => hasInfo(d) && isObject(d.servers);
const validURL = (d) => hasInfo(d) && isObject(d.urls) && Object.values(d.urls).every(Array.isArray);

function originOf(entry) {
  const o = isObject(entry) && isObject(entry._meta) ? entry._meta["dev.mcporigin/origin"] : null;
  return isObject(o) && Array.isArray(o.remotes) && isObject(entry.server) ? o : null;
}

/** byName returns the by-name shard's entry for a name and the shard's info, or null. */
export async function byName(rd, name) {
  if (typeof name !== "string" || !name || name.length > MAX_NAME || CONTROL.test(name)) {
    throw new LookupError(400, "name must be a server name as the Registry lists it, such as com.notion/mcp");
  }
  const shard = await rd.read(`/v0/by-name/${await shardOf(name)}.json`, validName);
  if (!Object.hasOwn(shard.servers, name)) return null;
  if (!originOf(shard.servers[name])) throw broken();
  return { info: shard.info, entry: shard.servers[name] };
}

/** lookupName answers {info, servers: [entry]} for a server name. */
export async function lookupName(rd, name) {
  const found = await byName(rd, name);
  if (!found) throw new LookupError(404, "no server of this name in the publication (mcporigin lists servers with a streamable-http remote)");
  return { info: found.info, servers: [found.entry] };
}

/** lookupURL answers {info, url, total, servers, matches} for a remote URL: the servers that
 * publish it (at most MAX_SERVERS, those with an exact match first, then by name; total counts
 * them all) and {name, index, match} for each of their remotes that matched, match being "exact"
 * or "candidate" (the index holds "…" or a template variable where the URL has a value). A
 * server that is not there, a remote that is not at its index with the URL indexed, or a shard of
 * another publication than the index is a broken publication, never a result. */
export async function lookupURL(rd, input) {
  if (typeof input !== "string" || !input || input.length > MAX_URL || CONTROL.test(input)) {
    throw new LookupError(400, "url must be the remote URL of a server, https://… as in a client's configuration");
  }
  const norm = normaliseURL(input);
  if (!norm) throw new LookupError(400, "url must be an http or https URL with a host that is a plain DNS name or an IPv4 address, and no malformed % escape");
  const index = await rd.read(`/v0/by-url/${await shardOf(norm.host)}.json`, validURL);
  const refs = refsFor(index.urls, norm.key);
  if (!refs.length) throw new LookupError(404, "no server in the publication has this remote URL");
  const names = [...new Set(refs.map((r) => r.name))];
  const shown = names.slice(0, MAX_SERVERS);
  const found = await Promise.all(shown.map((n) => byName(rd, n)));
  const matches = refs.filter((r) => shown.includes(r.name));
  for (const f of found) if (!f || f.info.generatedAt !== index.info.generatedAt) throw broken();
  for (const r of matches) {
    const remote = originOf(found[shown.indexOf(r.name)].entry).remotes.find((x) => x.index === r.index);
    if (!remote || normaliseURL(remote.url)?.key !== r.key) throw broken();
  }
  return {
    info: found[0].info,
    url: norm.key,
    total: names.length,
    servers: found.map((f) => f.entry),
    matches: matches.map(({ name, index, match }) => ({ name, index, match })),
  };
}
