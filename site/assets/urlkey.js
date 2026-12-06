// Normalised URLs and shards, as the by-url index keys them (SPEC.md, Feed, By URL). Pure: no DOM
// and no network, so that the website, the lookup Function (functions/) and a test in Node run the
// same code. internal/feed/urlindex.go does the same on the publishing side; both are tested with
// internal/feed/testdata/urlkeys.json.

/** A path segment or query key that stands for whatever a user's real URL has there. */
export const ELLIPSIS = "…";

function decode(s) {
  try {
    return decodeURIComponent(s);
  } catch {
    return s; // not valid percent-encoding of UTF-8: as written
  }
}

// Decoded segments and keys are written with the characters that structure a URL escaped, so
// that the key can be split again.
const escapePart = (s) => s.replace(/[%/?&#=]/g, (c) => "%" + c.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0"));

/**
 * normaliseURL returns {host, key} for an http(s) URL, or null for anything else:
 * - scheme and host lower case, the host in its ASCII form without a trailing dot, the port left
 *   out when it is the scheme's default;
 * - userinfo and fragment dropped;
 * - every path segment and query key percent-decoded and written with "%", "/", "?", "&", "#"
 *   and "=" escaped;
 * - a trailing "/" dropped;
 * - null for a malformed percent escape in the path, which the publishing side cannot parse either;
 * - every query value replaced by "…", an item without "=" being "…" as a whole: the published
 *   form, so that a real URL with its real token has the key of the redacted one.
 */
export function normaliseURL(input) {
  const text = String(input ?? "");
  if (!/^https?:\/\/[^/\\?#]/i.test(text)) return null;
  let u;
  try {
    u = new URL(text);
  } catch {
    return null;
  }
  if (/%(?![0-9a-fA-F]{2})/.test(u.pathname)) return null; // the Go side cannot parse it either
  const bare = u.hostname.replace(/^\[|\]$/g, "").replace(/\.$/, "");
  if (!bare || /[{}]/.test(bare)) return null;
  let key = `${u.protocol}//${u.hostname.replace(/\.$/, "")}${u.port ? ":" + u.port : ""}`;
  const segs = u.pathname.split("/");
  while (segs.length && segs[segs.length - 1] === "") segs.pop();
  for (const seg of segs.slice(1)) key += "/" + escapePart(decode(seg));
  const items = u.search
    .slice(1)
    .split(/[&;]/)
    .filter(Boolean)
    .map((it) => {
      const i = it.indexOf("=");
      return i < 0 ? ELLIPSIS : escapePart(decode(it.slice(0, i))) + "=" + ELLIPSIS;
    });
  if (items.length) key += "?" + items.join("&");
  return { host: bare, key };
}

/** shardOf returns the first two lower-case hex digits of the SHA-256 of text's UTF-8 bytes: a
 * server name's by-name shard, a host's by-url shard. */
export async function shardOf(text) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return new Uint8Array(digest)[0].toString(16).padStart(2, "0");
}

// "scheme://authority", the path's segments and the query's items of a normalised URL. The
// separators inside a segment are escaped, so splitting on them is exact.
function parts(key) {
  const q = key.indexOf("?");
  const base = q < 0 ? key : key.slice(0, q);
  const items = q < 0 ? [] : key.slice(q + 1).split("&");
  const at = base.indexOf("/", base.indexOf("://") + 3);
  return at < 0 ? { origin: base, segs: [], items } : { origin: base.slice(0, at), segs: base.slice(at + 1).split("/"), items };
}

// What the index may hold in place of a real URL's segment: "…" (the feed replaced a segment that
// may be a credential) or a Registry URL template's variable, "{tenant}".
const isSegmentWildcard = (c) => c === ELLIPSIS || /^\{[^{}]*\}$/.test(c);

function itemMatches(c, u) {
  if (c === u || c === ELLIPSIS) return true;
  const ci = c.indexOf("="), ui = u.indexOf("=");
  return ci > 0 && ui > 0 && c.slice(0, ci) === ELLIPSIS && c.slice(ci) === u.slice(ui);
}

/** keyMatches says whether a user's normalised URL is what the index holds at candidate: the same
 * key, or one where the feed's "…" (or a template variable) stands for the user's real segment,
 * and where a replaced query key stands for the user's. */
export function keyMatches(candidate, key) {
  if (candidate === key) return true;
  const c = parts(candidate), k = parts(key);
  return (
    c.origin === k.origin &&
    c.segs.length === k.segs.length &&
    c.items.length === k.items.length &&
    c.segs.every((s, i) => s === k.segs[i] || isSegmentWildcard(s)) &&
    c.items.every((it, i) => itemMatches(it, k.items[i]))
  );
}

/** refsFor returns the remotes a by-url shard holds for a normalised URL, in the order of
 * the index (by name, then index), each once. */
export function refsFor(urls, key) {
  const seen = new Set();
  const out = [];
  for (const [candidate, refs] of Object.entries(urls)) {
    if (!keyMatches(candidate, key)) continue;
    for (const r of refs) {
      const id = `${r.name}\u0000${r.index}`;
      if (!seen.has(id)) {
        seen.add(id);
        out.push(r);
      }
    }
  }
  return out.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : a.index - b.index));
}
