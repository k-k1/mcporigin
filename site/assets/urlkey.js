// Normalised URLs and shards, as the by-url index keys them (SPEC.md, Feed, By URL). Pure: no DOM
// and no network, so that the website, the lookup Function (functions/) and a test in Node run the
// same code. internal/feed/urlindex.go does the same on the publishing side; both are tested with
// internal/feed/testdata/urlkeys.json.

/** A path segment or query key that stands for whatever a user's real URL has there. */
export const ELLIPSIS = "…";

const UNRESERVED = /[A-Za-z0-9\-._~]/;
const HEX = /^[0-9A-Fa-f]{2}$/;
const bytesOf = new TextEncoder();
const hex2 = (b) => "%" + b.toString(16).toUpperCase().padStart(2, "0");

/** escapePart writes a path segment or query key in its normal form: a "%XX" escape of an
 * unreserved character is decoded, any other escape is kept with its hex upper-case, and so is
 * every byte that is not printable ASCII or is one of "\"<>\\^`|"; "…" alone is the redaction
 * marker and stays. Returns null for a "%" not followed by two hex digits. */
function escapePart(s) {
  if (s === ELLIPSIS) return s;
  const bytes = bytesOf.encode(s);
  let out = "";
  for (let i = 0; i < bytes.length; i++) {
    const c = bytes[i];
    if (c === 0x25) {
      const h = String.fromCharCode(bytes[i + 1] ?? 0, bytes[i + 2] ?? 0);
      if (i + 2 >= bytes.length || !HEX.test(h)) return null;
      const v = parseInt(h, 16);
      out += v < 0x80 && UNRESERVED.test(String.fromCharCode(v)) ? String.fromCharCode(v) : hex2(v);
      i += 2;
    } else if (c > 0x20 && c < 0x7f && !'"<>\\^`|'.includes(String.fromCharCode(c))) {
      out += String.fromCharCode(c);
    } else {
      out += hex2(c);
    }
  }
  return out;
}

/** The longest key the index holds or a lookup accepts, in characters: the same for what publish
 * writes (internal/feed/urlindex.go), what the website sends and what the Function reads. */
export const MAX_KEY_LENGTH = 2048;

// A last label that starts with a digit is an IP address in some spelling (0x7f.1, 127.1) to a URL
// parser: accepted only as a dotted quad of canonical octets.
function ipSpellingOK(h) {
  const last = h.slice(h.lastIndexOf(".") + 1);
  if (!/^[0-9]/.test(last)) return true;
  const o = h.split(".");
  return o.length === 4 && o.every((x) => /^[0-9]+$/.test(x) && Number(x) <= 255 && String(Number(x)) === x);
}

/** normaliseHost does what normalizeHost in internal/feed/urlindex.go does, step for step: full
 * stops mapped, NFKC and lower case, IDNA only for a host that is not ASCII or has an "xn--"
 * label (through URL, whose own IPv4 repairs are therefore never reached with a digit label),
 * one trailing dot dropped, label and length rules, the IP spelling rule before and after. */
function normaliseHost(raw) {
  if (!raw || /[{}%[\]\\\s]/.test(raw)) return null;
  let h = raw.replace(/[\u3002\uff0e\uff61]/g, ".").normalize("NFKC").toLowerCase().replace(/\.$/, "");
  // NFKC turns fullwidth "／", "＠", "：" into syntax: refused, as are control characters.
  if (/[\u0000-\u001f\u007f/\\?#@:[\]{}% ]/.test(h) || !ipSpellingOK(h)) return null;
  if (/[^\x00-\x7f]/.test(h) || /(^|\.)xn--/.test(h)) {
    // Only the host is converted: a fixed suffix keeps URL's IPv4 repair (127.1 to 127.0.0.1) out
    // of reach, and is checked and removed again before the IP spelling rule runs on the result.
    const SUFFIX = ".mcporigin-suffix.invalid";
    try {
      const a = new URL("http://" + h + SUFFIX + "/").hostname;
      if (!a.endsWith(SUFFIX)) return null;
      h = a.slice(0, -SUFFIX.length);
    } catch {
      return null;
    }
  }
  if (h.length > 253 || !ipSpellingOK(h)) return null;
  for (const l of h.split(".")) {
    if (l.length > 63 || !/^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(l) || (l.length > 3 && l.slice(2, 4) === "--" && !l.startsWith("xn--"))) return null;
  }
  return h;
}

/**
 * normaliseURL returns {host, key} for an http(s) URL, or null for anything else. The URL is read
 * as written, not through URL (whose repairs differ from the publishing side's), and the key is
 * its own normal form: normalising a key gives the key.
 * - scheme "http" or "https", case-insensitive; userinfo and fragment dropped;
 * - the host as normaliseHost writes it: ASCII (IDNA), lower case, without one trailing dot, labels of
 *   letters, digits and inner hyphens, no IP address but a dotted quad of canonical octets; a
 *   backslash in the authority has no key;
 * - the port decimal, 0 to 65535, leading zeros dropped, left out when it is the scheme's default;
 * - the path split at "/", trailing empty segments dropped; dot segments are not resolved;
 * - each path segment and query key written by escapePart;
 * - every query value replaced by "…", an item without "=" being "…" as a whole: the published
 *   form, so that a real URL with its real token has the key of the redacted one.
 * Anything the publishing side (internal/feed/urlindex.go) would not index has no key either.
 */
export function normaliseURL(input) {
  const text = String(input ?? "").split("#")[0];
  const m = /^(https?):\/\//i.exec(text);
  if (!m) return null;
  const scheme = m[1].toLowerCase();
  let auth = text.slice(m[0].length), tail = "";
  const cut = auth.search(/[/?]/);
  if (cut >= 0) [auth, tail] = [auth.slice(0, cut), auth.slice(cut)];
  // A browser reads "\\" in an authority as the start of the path, so "good.example\\@other.example"
  // is good.example's: refused before the userinfo is dropped.
  if (auth.includes("\\")) return null;
  auth = auth.slice(auth.lastIndexOf("@") + 1);
  const colon = auth.indexOf(":");
  const hostText = colon < 0 ? auth : auth.slice(0, colon);
  const port = colon < 0 ? "" : auth.slice(colon + 1);
  if (port.includes(":")) return null;
  const host = normaliseHost(hostText);
  if (!host) return null;
  let key = `${scheme}://${host}`;
  if (port !== "") {
    if (!/^[0-9]{1,8}$/.test(port) || Number(port) > 65535) return null;
    const n = Number(port);
    if (!(scheme === "https" && n === 443) && !(scheme === "http" && n === 80)) key += ":" + n;
  }
  const q = tail.indexOf("?");
  const path = q < 0 ? tail : tail.slice(0, q);
  const query = q < 0 ? "" : tail.slice(q + 1);
  if (path) {
    const segs = path.slice(1).split("/");
    while (segs.length && segs[segs.length - 1] === "") segs.pop();
    for (const seg of segs) {
      const e = escapePart(seg);
      if (e === null) return null;
      key += "/" + e;
    }
  }
  const items = [];
  for (const it of query.split("&").filter(Boolean)) {
    const i = it.indexOf("=");
    if (i < 0) {
      items.push(ELLIPSIS);
      continue;
    }
    const e = escapePart(it.slice(0, i));
    if (e === null) return null;
    items.push(e + "=" + ELLIPSIS);
  }
  if (items.length) key += "?" + items.join("&");
  if (key.length > MAX_KEY_LENGTH) return null;
  return { host, key };
}

/** shardOf returns the first two lower-case hex digits of the SHA-256 of text's UTF-8 bytes: a
 * server name's by-name shard, a host's by-url shard. */
export async function shardOf(text) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return new Uint8Array(digest)[0].toString(16).padStart(2, "0");
}

// Authority, path segments and query items of a published or normalised URL. An address without
// scheme:// or // starts with the path. Separators inside a segment are escaped.
function parts(key) {
  const q = key.indexOf("?");
  const base = q < 0 ? key : key.slice(0, q);
  const items = q < 0 ? [] : key.slice(q + 1).split("&");
  const authority = /^(?:[a-z][a-z0-9+.-]*:)?\/\//i.exec(base);
  if (!authority) return { origin: "", segs: base.split("/"), items };
  const at = base.indexOf("/", authority[0].length);
  return at < 0 ? { origin: base, segs: [], items } : { origin: base.slice(0, at), segs: base.slice(at + 1).split("/"), items };
}

/** hasRedactedURLParts detects the feed's literal redaction markers without decoding escapes
 * or treating an ellipsis inside an otherwise intact segment, key or value as a marker. */
export function hasRedactedURLParts(url) {
  if (url === ELLIPSIS) return true;
  const { segs, items } = parts(url);
  return segs.includes(ELLIPSIS) || items.some((item) => {
    if (item === ELLIPSIS) return true;
    const at = item.indexOf("=");
    return at >= 0 && (item.slice(0, at) === ELLIPSIS || item.slice(at + 1) === ELLIPSIS);
  });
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

// A key that lost nothing to redaction: no query (every value is published as "…") and no segment
// that is "…" or a template variable. Only such a key says the URL is the indexed one.
function lossless(key) {
  const p = parts(key);
  return p.items.length === 0 && p.segs.every((s) => !isSegmentWildcard(s));
}

const validRef = (r) =>
  r !== null && typeof r === "object" && typeof r.name === "string" && r.name !== "" && r.name.length <= 256 && !/[\u0000-\u001f\u007f]/.test(r.name) && Number.isInteger(r.index) && r.index >= 0;

/** refsFor returns the remotes a by-url shard holds for a normalised URL, each once, as
 * {name, index, key, match}. match is "exact" only where the indexed key is the URL's own and
 * lost nothing to redaction (see lossless); otherwise it is "candidate": the indexed key equals the
 * URL's but holds a redacted query or segment, or a "…" or a template variable stands for what the
 * URL has, so it may be another remote than the user's. Ordered: exact, then candidates whose key
 * is the URL's own, then the rest; each group by name, then index. Throws an Error where the shard
 * holds something that is not a list of {name, index} at a matching key (a broken publication). */
export function refsFor(urls, key) {
  const seen = new Set();
  const out = [];
  for (const [candidate, refs] of Object.entries(urls)) {
    if (!keyMatches(candidate, key)) continue;
    if (!Array.isArray(refs) || !refs.length || !refs.every(validRef)) throw new Error("invalid index entry");
    const same = candidate === key;
    const match = same && lossless(candidate) ? "exact" : "candidate";
    for (const r of refs) {
      const id = `${r.name}\u0000${r.index}`;
      if (seen.has(id)) continue;
      seen.add(id);
      out.push({ name: r.name, index: r.index, key: candidate, match, rank: match === "exact" ? 0 : same ? 1 : 2 });
    }
  }
  return out.sort((a, b) => a.rank - b.rank || (a.name < b.name ? -1 : a.name > b.name ? 1 : a.index - b.index));
}
