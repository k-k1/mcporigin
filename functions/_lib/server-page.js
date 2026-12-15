// A server's page as a crawler or a link preview reads it, without running the page's script: its
// own title, description, canonical URL, language alternates and Open Graph / Twitter tags, and a
// summary of how its remotes are classified. The page is the static file; the words about the
// server come from its head shard (mcporigin site writes server-head/). Every value from a shard
// is publisher text or derived from it, so each goes into the page through escape() only.
import { CATALOGUES, pathFor } from "../../site/assets/i18n/index.js";
import { SECURITY_HEADERS } from "./http.js";

const ORIGIN = "https://mcporigin.dev";
const MAX_TITLE = 80; // of the publisher's title, so that the tier after it still shows
const FACTS = ["N", "H", "R", "O", "C", "L", "S"];
// Every tier of a server is named, the one to heed first.
const TIER_ORDER = ["warning", "third-party", "unconfirmed", "first-party"];
const LOCALES = { en: "en_US", ja: "ja_JP" };

const PAGE_HEADERS = {
  ...SECURITY_HEADERS,
  "Content-Type": "text/html; charset=utf-8",
  "Cache-Control": "public, max-age=0, must-revalidate",
};

const ENTITIES = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };

export const escape = (text) => String(text).replace(/[&<>"']/g, (c) => ENTITIES[c]);

// One line, without control characters or the marks that reorder the text around them: a publisher
// must not be able to rearrange what mcporigin says after its words.
function clean(text, max = Infinity) {
  const line = String(text ?? "")
    .replace(/[\u0000-\u001f\u007f-\u009f\u061c\u200e\u200f\u2028\u2029\u202a-\u202e\u2066-\u2069]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  const runes = [...line];
  return runes.length > max ? runes.slice(0, max - 1).join("").trimEnd() + "…" : line;
}

async function headShard(name) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(name));
  const [a, b] = new Uint8Array(digest);
  return (a.toString(16).padStart(2, "0") + b.toString(16).padStart(2, "0")).slice(0, 3);
}

const isObject = (v) => v !== null && typeof v === "object" && !Array.isArray(v);

const optional = (v, type) => v === undefined || typeof v === type;

// What the page needs of an entry, as head.go writes it. Not a check of every value.
const isEntry = (s) =>
  isObject(s) && optional(s.t, "string") && optional(s.d, "string") && optional(s.s, "string") && optional(s.i, "boolean") &&
  Array.isArray(s.r) &&
  s.r.every((r) => isObject(r) && typeof r.tier === "string" && optional(r.rel, "string") && optional(r.why, "string") && isObject(r.facts) && Number.isInteger(r.n));

// The server's entry, null when the publication has none of the name. Throws when it cannot be
// told, which is not the same. The name is matched exactly, however long: the feed sets no limit,
// and what head.go indexes must be found.
async function readHead(env, origin, name) {
  const res = await env.ASSETS.fetch(new Request(new URL(`/server-head/${await headShard(name)}.json`, origin)));
  if (!res.ok) throw new Error(`head shard: HTTP ${res.status}`);
  const doc = await res.json();
  if (!isObject(doc?.servers)) throw new Error("head shard: no servers");
  if (!Object.hasOwn(doc.servers, name)) return null;
  if (!isEntry(doc.servers[name])) throw new Error("head shard: a broken entry");
  return doc.servers[name];
}

const label = (t, tier) => (Object.hasOwn(t.tiers, tier) ? t.tiers[tier] : String(tier));

const rank = (tier) => (TIER_ORDER.includes(tier) ? TIER_ORDER.indexOf(tier) : TIER_ORDER.length);

function tierSummary(t, remotes) {
  const tiers = [...new Set(remotes.map((r) => r.tier))].sort((a, b) => rank(a) - rank(b));
  return tiers.map((tier) => {
    const names = [...new Set(remotes.filter((r) => r.tier === tier && r.rel).map((r) => clean(r.rel)))];
    return t.head.tier(label(t, tier), names.join(t.head.namesSep));
  }).join(t.head.tiersSep);
}

const meta = (key, name, content) => `<meta ${key}="${name}" content="${escape(content)}">`;
const link = (attrs) => `<link ${Object.entries(attrs).map(([k, v]) => `${k}="${escape(v)}"`).join(" ")}>`;

/** headOf is a server's title and the tags that go with it. */
export function headOf(lang, name, server) {
  const t = CATALOGUES[lang];
  const own = clean(server.t, MAX_TITLE);
  const shown = clean(name);
  const tiers = tierSummary(t, server.r);
  const title = `${own && own !== shown ? `${own} (${shown})` : shown} — ${tiers} · mcporigin`;
  const description = [
    t.head.description(shown, tiers),
    server.s ? t.head.status(clean(server.s)) : "",
    server.d ? t.head.publisher(clean(server.d)) : "",
  ].filter(Boolean).join(" ");

  const query = `?name=${encodeURIComponent(name)}`;
  const url = (l) => ORIGIN + pathFor("/server/", l) + query;
  const tags = [
    meta("name", "description", description),
    server.i ? "" : meta("name", "robots", "noindex"),
    link({ rel: "canonical", href: url(lang) }),
    ...[["en", "en"], ["ja", "ja"], ["x-default", "en"]].map(([hreflang, l]) => link({ rel: "alternate", hreflang, href: url(l) })),
    meta("property", "og:type", "website"),
    meta("property", "og:site_name", "mcporigin"),
    meta("property", "og:locale", LOCALES[lang]),
    meta("property", "og:locale:alternate", LOCALES[lang === "en" ? "ja" : "en"]),
    meta("property", "og:title", title),
    meta("property", "og:description", description),
    meta("property", "og:url", url(lang)),
    meta("name", "twitter:card", "summary"),
    meta("name", "twitter:title", title),
    meta("name", "twitter:description", description),
  ].filter(Boolean);
  return { title, tags: tags.join("\n"), query };
}

/** summaryOf is the classification as plain HTML, which the page's script replaces. */
export function summaryOf(lang, name, server) {
  const t = CATALOGUES[lang];
  const own = clean(server.t) || clean(name);
  const items = server.r.toSorted((a, b) => rank(a.tier) - rank(b.tier)).map((r) => {
    const why = r.tier === "unconfirmed" && Object.hasOwn(t.unconfirmedBy, r.why) ? t.unconfirmedBy[r.why].label : r.why;
    const facts = FACTS.map((f) => `${f} ${t.facts[f].name}: <span lang="en">${escape(r.facts?.[f] ?? "unknown")}</span>`);
    return [
      '<li class="remote"><div class="badges">',
      `<span class="badge tier-${escape(r.tier)}">${escape(label(t, r.tier))}</span>`,
      r.rel ? ` <span class="relative">${escape(t.relativeTo)} <strong>${escape(clean(r.rel))}</strong></span>` : "",
      why ? ` <span class="relative">${escape(why)}</span>` : "",
      ` <span class="muted">${escape(t.head.endpoints(r.n))}</span></div>`,
      `<p>${facts.join(" · ")}</p></li>`,
    ].join("");
  });
  return [
    `<h1>${escape(own)}</h1>`,
    own === clean(name) ? "" : `<p><code>${escape(clean(name))}</code></p>`,
    server.s ? `<p>${escape(t.head.status(clean(server.s)))}</p>` : "",
    `<h2>${escape(t.head.summary)}</h2>`,
    `<ul class="remotes">${items.join("")}</ul>`,
  ].join("");
}

// The static page says noindex, so that nothing it stands in for gets listed; in an answer about a
// name, its title, robots tag, alternates and "Loading…" give way to the server's, or to "Not
// found". The language switch keeps the name, for a reader without scripts. The replacements are
// functions, so that "$&" in a publisher's text stays text.
function render(template, { title, tags, body, query = "" }) {
  const marks = [/<title>[^<]*<\/title>/, /<\/head>/, /(<div id="server"[^>]*>)\s*<p class="status">[^<]*<\/p>/];
  if (!marks.every((m) => m.test(template))) throw new Error("the page lacks a place for the tags");
  return template
    .replace(/<link rel="alternate" hreflang="[^"]*" href="[^"]*"\s*\/?>\s*/g, "")
    .replace(/<meta name="robots" content="noindex"\s*\/?>\s*/, "")
    .replace(/(<a class="lang-switch" href="[^"?]*)"/, (_, start) => `${start}${escape(query)}"`)
    .replace(marks[0], () => `<title>${escape(title)}</title>`)
    .replace(marks[1], () => `${tags}\n</head>`)
    .replace(marks[2], (_, open) => open + body);
}

// What the host would have answered, with the headers _headers does not give a Function's answer.
async function passThrough(context) {
  const res = await context.next();
  const copy = new Response(res.body, res);
  for (const [k, v] of Object.entries(SECURITY_HEADERS)) copy.headers.set(k, v);
  return copy;
}

// The answer when a name is asked for and its page cannot be made. The server may be a listed one,
// so this must not say noindex, as the static page does: a 503 has a crawler come back later.
const RETRY_AFTER = "300"; // seconds

function unavailable(lang, method) {
  const t = CATALOGUES[lang].server;
  const html = [
    "<!doctype html>",
    `<html lang="${lang}">`,
    '<meta charset="utf-8">',
    '<meta name="viewport" content="width=device-width, initial-scale=1">',
    `<title>${escape(t.unavailableTitle)}</title>`,
    `<p>${escape(t.unavailable)}</p>`,
    "",
  ].join("\n");
  return new Response(method === "HEAD" ? null : html, {
    status: 503,
    headers: { ...PAGE_HEADERS, "Cache-Control": "no-store", "Retry-After": RETRY_AFTER },
  });
}

/** serverPage answers /server/?name= (and /ja/server/). A request without a name, for another path
 * or with another method than GET or HEAD gets the static page, which says noindex; a name the
 * publication does not have gets the page with 404 and noindex; a name whose head shard or page
 * template cannot be read gets 503, to be asked again. */
export async function serverPage(context, lang) {
  const { request, env } = context;
  const url = new URL(request.url);
  const path = pathFor("/server/", lang);
  const name = url.searchParams.get("name");
  if (!name || url.pathname !== path || (request.method !== "GET" && request.method !== "HEAD")) return passThrough(context);

  let status = 200;
  let body;
  try {
    const server = await readHead(env, url.origin, name);
    const page = await env.ASSETS.fetch(new Request(new URL(path, url.origin)));
    if (!page.ok) throw new Error(`page: HTTP ${page.status}`);
    const template = await page.text();
    if (server) {
      body = render(template, { ...headOf(lang, name, server), body: summaryOf(lang, name, server) });
    } else {
      const t = CATALOGUES[lang].server;
      status = 404;
      body = render(template, {
        title: t.notFoundTitle,
        tags: meta("name", "robots", "noindex"),
        body: `<h1>${escape(t.notFoundHeading)}</h1>`,
      });
    }
  } catch (e) {
    console.error(`server page: ${e.message}`);
    return unavailable(lang, request.method);
  }
  return new Response(request.method === "HEAD" ? null : body, { status, headers: PAGE_HEADERS });
}
