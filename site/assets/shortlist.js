// v0/shortlist.json on the site (SPEC.md, Shortlist): which remotes it lists, why, and in what
// order. It selects and orders; it never changes a tier or a fact. No DOM and no imports, so every
// rule is tested with node (tests/js/shortlist.test.mjs).
//
// The shortlist is only ever combined with data of its own publication (the same generatedAt),
// and without a usable one every page shows exactly what it shows without a shortlist.

const keyOf = (name, index) => `${name}#${index}`;

/** indexShortlist returns {at, entries} for a shortlist.json of the publication `at`, entries
 * mapping "name#index" to {url, relativeTo, listedBy, position} (the server's place in the file,
 * which is the shortlist's order); null for another publication or another shape. */
export function indexShortlist(doc, at) {
  if (!at || doc?.info?.generatedAt !== at || !Array.isArray(doc.servers)) return null;
  const entries = new Map();
  doc.servers.forEach((s, position) => {
    for (const r of s.remotes || []) entries.set(keyOf(s.name, r.index), { url: r.url, relativeTo: r.relativeTo, listedBy: r.listedBy, position });
  });
  return { at, entries };
}

/** appliesTo says whether a reason may be shown on a remote: only on a first-party one, beside
 * what its tier is relative to, and only a reason that matches it. A prominent host lends nothing
 * to a warning, third-party or unconfirmed remote. */
export function appliesTo(remote, listedBy) {
  const rel = remote?.relativeTo;
  if (remote?.tier !== "first-party" || !rel || !listedBy) return false;
  if (listedBy.organisation) return rel.organisation === listedBy.organisation;
  const p = listedBy.prominence;
  return !rel.organisation && Boolean(p?.domain && p.source) && Number.isInteger(p.top) && p.top > 0;
}

/** sameRemote says whether two files describe one remote: the same URL, tier and thing the tier is
 * relative to. Name and index alone do not prove it. */
export function sameRemote(a, b) {
  return a.url === b.url && a.tier === b.tier &&
    a.relativeTo?.organisation === b.relativeTo?.organisation && a.relativeTo?.domain === b.relativeTo?.domain;
}

/** entryFor is the shortlist's entry for a remote of a server, or null when it is not listed. The
 * remote must be the one the shortlist lists: its name and index, its URL, and the same thing its
 * tier is relative to. */
export function entryFor(shortlist, name, remote) {
  const e = shortlist?.entries.get(keyOf(name, remote.index));
  // The shortlist lists only first-party remotes, so its entry's tier is not repeated.
  return e && appliesTo(remote, e.listedBy) && sameRemote({ ...e, tier: "first-party" }, remote) ? e : null;
}

/** orderMatches puts the matches that show a listed remote first, in the shortlist's order, and
 * leaves the rest as they were. A match is {position}, Infinity when it shows none. */
export function orderMatches(matches) {
  return [...matches].sort((a, b) => (a.position === b.position ? 0 : a.position < b.position ? -1 : 1));
}

/** within is the promise's value, or null when it takes longer than ms: nothing waits on the
 * optional shortlist for longer. */
export function within(promise, ms) {
  let timer;
  const late = new Promise((done) => (timer = setTimeout(done, ms, null)));
  return Promise.race([promise, late]).finally(() => clearTimeout(timer));
}

/** loadShortlist fetches the shortlist of the publication `at` (a string or a promise of one), or
 * returns null. It asks v0/origin.json first, which names the file only when it is published, so a
 * publication without one makes no request that fails. A cached copy of another publication is
 * fetched once more past the cache. A caller that already holds origin.json of that publication
 * passes it as `origin`. It never throws: without a shortlist a page works as before. */
export async function loadShortlist(at, fetchJSON, origin = null) {
  const reload = { cache: "reload" };
  // origin.json is requested at once, beside whatever the caller takes `at` from; the shortlist
  // only after an origin.json of that publication names it, never on a stale one's word.
  const early = Promise.resolve(origin || fetchJSON("/v0/origin.json")).catch(() => null);
  try {
    const want = await at;
    let info = await early;
    if (info?.generatedAt !== want) info = await fetchJSON("/v0/origin.json", reload);
    if (info.generatedAt !== want || !info.shortlist) return null;
    let doc = await fetchJSON("/v0/shortlist.json").catch(() => null);
    if (doc?.info?.generatedAt !== want) doc = await fetchJSON("/v0/shortlist.json", reload);
    return indexShortlist(doc, want);
  } catch {
    return null;
  }
}
