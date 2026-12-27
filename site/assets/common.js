// Shared rendering for the catalog and the server page. Every value from the feed is publisher
// text or derived from it, so nothing here ever goes through innerHTML: elements are built with
// textContent, and the CSP forbids inline script besides.

import { strings, pageLang, pathFor } from "./i18n/index.js";
import { appliesTo } from "./shortlist.js";
import { ORG_ICONS } from "./org-icons.js";
import { endpointFragment } from "./remote-display.js";
import { judgementReportURL } from "./report.js";

export const TIERS = ["first-party", "third-party", "warning", "unconfirmed"];
export const AUTH_KINDS = ["oauth", "none", "other", "unknown"];
// The values of `unconfirmedBy`, in SPEC.md's order (the schema's enum; tests/js/i18n.test.mjs keeps them equal).
export const UNCONFIRMED_BY = ["status-not-active", "github-namespace", "platform-account", "not-read", "issuer-unknown", "host-not-in-namespace"];

// Letters and keys follow SPEC.md (Facts), in the spec's order; their names and one-line meanings
// are the page language's catalogue (strings().facts).
export const FACTS = [
  ["N", "namespace"],
  ["H", "host"],
  ["R", "issuer"],
  ["O", "organisation"],
  ["C", "brandClaim"],
  ["L", "lookalike"],
  ["S", "status"],
];

/** tierLabel is the display label of a tier, in the page's language. An unknown tier shows as is. */
export function tierLabel(tier) {
  const labels = strings().tiers;
  return Object.hasOwn(labels, tier) ? labels[tier] : String(tier);
}

const RESULT_MARK = { pass: "✓", fail: "✗", unknown: "?", "n/a": "–" };

/** h builds an element. Strings become text nodes; null and false children are skipped. */
export function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k === "class") el.className = v;
    else if (k === "text") el.textContent = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  for (const c of children.flat()) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

export async function fetchJSON(path, init = {}) {
  const res = await fetch(path, { ...init, headers: { Accept: "application/json" } });
  if (!res.ok) throw new Error(`${path}: HTTP ${res.status}`);
  return res.json();
}

/** pagePath is the address of a page of the site (as "/server/") in the page's language, so that
 * a link inside /ja/ stays in /ja/. */
export function pagePath(path) {
  return pathFor(path, pageLang());
}

export function serverHref(name, remote, publishedAt) {
  return pagePath("/server/") + "?name=" + encodeURIComponent(name) + (remote ? endpointFragment(remote, publishedAt) : "");
}

/** hostOf returns the host of a published URL, or "" for "…" and anything unparsable. */
export function hostOf(url) {
  try {
    return new URL(url).hostname;
  } catch {
    return "";
  }
}

/** shardOf computes a name's by-name shard as SPEC.md states it: the first two lower-case hex
 * digits of the SHA-256 of the name's UTF-8 bytes. */
export async function shardOf(name) {
  const digest = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(name));
  return new Uint8Array(digest)[0].toString(16).padStart(2, "0");
}

/** formatBytes writes a size as KiB or MiB. */
export function formatBytes(bytes) {
  const MIB = 1024 * 1024;
  return bytes >= MIB ? `${(bytes / MIB).toFixed(1)} MiB` : `${Math.max(1, Math.round(bytes / 1024))} KiB`;
}

export function formatTime(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toISOString().slice(0, 16).replace("T", " ") + " UTC";
}

export function timeEl(iso) {
  return h("time", { datetime: iso, text: formatTime(iso) });
}

/** unconfirmedLabel is the short label of an `unconfirmedBy` value in the page's language; a value
 * this page does not know shows as it is. */
export function unconfirmedLabel(why) {
  const known = strings().unconfirmedBy;
  return Object.hasOwn(known, why) ? known[why].label : String(why);
}

/** unconfirmedMeaning is the sentence behind a label, or "" for a value this page does not know. */
export function unconfirmedMeaning(why) {
  const known = strings().unconfirmedBy;
  return Object.hasOwn(known, why) ? known[why].meaning : "";
}

// listing is why a remote is in the shortlist (the site's "Well-known" list) and the sentence about
// what that means, or null where no reason may be shown (appliesTo).
function listing(remote, listedBy) {
  if (!appliesTo(remote, listedBy)) return null;
  const t = strings().shortlist;
  const p = listedBy.prominence;
  const org = listedBy.organisation;
  const source = p && (Object.hasOwn(t.sources, p.source) ? t.sources[p.source] : p.source);
  const reason = org ? remote.relativeTo.name || org : t.prominence(p.domain, source, p.top);
  return { because: t.because(reason), tip: org ? t.organisationTip : t.prominenceTip };
}

/** listedBadge marks a listed remote, with why it is listed in its title, or is null. It says what
 * selected the remote and vouches for nothing. */
export function listedBadge(remote, listedBy) {
  const l = listing(remote, listedBy);
  if (!l) return null;
  return h("span", { class: "badge listed", title: `${l.because}\n${l.tip}` },
    h("span", { "aria-hidden": "true", text: "★ " }), strings().shortlist.badge);
}

/** listedReason is why a remote is listed as a line of text, for readers who get no title (touch,
 * keyboard), or null. */
export function listedReason(remote, listedBy) {
  const l = listing(remote, listedBy);
  return l && h("span", { class: "listed-reason", title: l.tip }, l.because);
}

/** orgIcon is the mark of the organisation that runs a listed remote, or null. Only a remote the
 * shortlist lists whose first-party tier is relative to that organisation and whose O passes has one:
 * never one listed for its domain's prominence, never another tier, whatever organisation the server
 * names. O is asked for although relativeTo names an organisation only when it passes (SPEC.md): a
 * mark is not shown on an inconsistent record. It says
 * who runs the server and vouches for nothing. The file is the site's own, beside this module. */
export function orgIcon(remote, listedBy) {
  const org = listedBy?.organisation;
  if (!org || !appliesTo(remote, listedBy) || !ORG_ICONS.has(org)) return null;
  // Catalog facts (the parts of the catalog and of the notable list) are results by letter; a shard's are full facts.
  if ((remote.facts?.O ?? remote.facts?.organisation?.result) !== "pass") return null;
  // loading comes before src, so that an image outside the viewport is not fetched.
  return h("img", {
    class: "org-icon", loading: "lazy", decoding: "async", width: 16, height: 16,
    alt: strings().orgIconAlt(remote.relativeTo.name || org),
    src: new URL(`./org/${org}.png`, import.meta.url).pathname,
  });
}

/** tierBadge is the tier with what it is relative to (or why it is unconfirmed) and, for a listed
 * remote, its organisation's icon, its badge and why it is listed, which are never shown beside any
 * other tier. With listed: false only the icon is added, for a caller that places the rest. */
export function tierBadge(remote, listedBy = null, { listed = true } = {}) {
  const badge = h("span", { class: `badge tier-${remote.tier}`, text: tierLabel(remote.tier) });
  // An unconfirmed remote says why, beside its tier (SPEC.md, Tiers).
  if (remote.tier === "unconfirmed" && remote.unconfirmedBy) {
    return h("span", { class: "tier" }, badge,
      h("span", { class: "relative", title: unconfirmedMeaning(remote.unconfirmedBy) || null }, unconfirmedLabel(remote.unconfirmedBy)));
  }
  const rel = remote.relativeTo;
  if (!rel) return badge;
  // SPEC.md: a client must show what a first-party tier is relative to.
  const what = rel.organisation ? rel.name || rel.organisation : rel.domain;
  const icon = orgIcon(remote, listedBy);
  return h("span", { class: "tier" }, badge, h("span", { class: "relative" }, strings().relativeTo + " ", h("strong", { class: icon ? "with-icon" : null }, icon, what)),
    listed ? listedBadge(remote, listedBy) : null, listed ? listedReason(remote, listedBy) : null);
}

/** authLabel describes auth as far as the reading showed it. A catalog remote (a catalog part) leaves
 * auth out when its kind is unknown. */
export function authLabel(auth) {
  const kind = auth?.kind || "unknown";
  const t = strings().auth;
  switch (kind) {
    case "oauth": {
      if (!auth.metadataValid) return t.oauthNoMetadata;
      const parts = [];
      if (auth.s256) parts.push("S256");
      for (const r of auth.registration || []) parts.push(r.toUpperCase());
      return parts.length ? t.oauthDetail(parts) : t.oauth;
    }
    case "none":
      return t.none;
    case "other":
      return t.other;
    default:
      return t.unknown;
  }
}

export function authBadge(auth, { compact = false } = {}) {
  const kind = auth?.kind || "unknown";
  const label = compact && kind === "oauth" && auth.metadataValid ? strings().auth.oauth : authLabel(auth);
  return h("span", { class: `badge auth auth-${kind}`, title: strings().auth.tooltip }, label);
}

function words(key) {
  const known = strings().factValues;
  return Object.hasOwn(known, key) ? known[key] : key.replace(/([A-Z])/g, " $1").toLowerCase();
}

/** feedText marks text that is the feed's own words (a reason, a fact's detail): they are written
 * in English whatever the page's language, so a screen reader must not read them in the page's. */
export function feedText(tag, attrs, text) {
  return h(tag, { ...attrs, lang: "en", text });
}

function resultCell(result) {
  return h("span", { class: `result result-${String(result).replace("/", "")}` },
    h("span", { "aria-hidden": "true", text: RESULT_MARK[result] || "" }), " ", result);
}

/** factsTable lists the seven facts. Full facts (pages, shards) carry values and a
 * detail; catalog facts (the parts of the catalog and of the notable list) carry only each result, keyed by letter. */
export function factsTable(facts) {
  const t = strings();
  const rows = FACTS.map(([letter, key]) => {
    const { name, meaning } = t.facts[letter];
    const full = facts[key];
    const result = full ? full.result : facts[letter];
    const values = [];
    if (full) {
      for (const [k, v] of Object.entries(full)) {
        if (k === "result" || k === "detail" || v === "" || v === null) continue;
        values.push(h("div", { class: "kv" }, h("span", { class: "k", text: words(k) }), " ", h("code", { text: String(v) })));
      }
    }
    return h("tr", {},
      h("th", { scope: "row" }, h("a", { href: `${pagePath("/facts/")}#${letter}`, title: t.factsTable.linkTitle(letter, meaning), "aria-label": t.factsTable.linkLabel(letter, name) }, h("abbr", { text: letter })), " ", name),
      h("td", {}, resultCell(result ?? "unknown")),
      h("td", {}, values, full?.detail ? feedText("div", { class: "detail" }, full.detail) : null));
  });
  return h("table", { class: "facts" },
    h("thead", {}, h("tr", {}, h("th", { scope: "col", text: t.factsTable.fact }), h("th", { scope: "col", text: t.factsTable.result }), h("th", { scope: "col", text: t.factsTable.values }))),
    h("tbody", {}, rows));
}

const REDIRECTS = new Set([301, 302, 303, 307, 308]);

/** readingLine says when a remote was read and what it answered. A reading never follows a redirect, so
 * the line says so: the tier is about the listed URL, not about where it leads. */
export function readingLine(remote) {
  const t = strings().reading;
  if (!remote.readAt) return h("span", { class: "muted", text: t.notRead });
  const parts = [h("span", {}, t.read + " ", timeEl(remote.readAt))];
  const r = remote.reading;
  if (r?.status) parts.push(t.http(r.status));
  if (REDIRECTS.has(r?.status)) parts.push(t.redirect);
  if (r?.error) parts.push(t.stoppedAt(r.error.stage, r.error.kind, r.error.status));
  return h("span", { class: "reading" }, parts);
}

/** whyBlock is the disclosure behind a remote's tier: the facts and the reasons. */
export function whyBlock(remote, { open = false, note = null, context = null } = {}) {
  const t = strings().why;
  const reasons = remote.reasons?.length
    ? h("div", {}, h("h4", { text: t.notFirstParty }), h("ul", { class: "reasons" }, remote.reasons.map((r) => feedText("li", {}, r))),
        t.dataNote ? h("p", { class: "muted small", text: t.dataNote }) : null)
    : null;
  // The stable reason of an unconfirmed remote, in the page's language, before the feed's own words.
  const why = remote.tier === "unconfirmed" && remote.unconfirmedBy
    ? h("div", {}, h("h4", { text: t.unconfirmedBy }),
        h("p", {}, h("strong", { text: unconfirmedLabel(remote.unconfirmedBy) }), unconfirmedMeaning(remote.unconfirmedBy) ? ": " + unconfirmedMeaning(remote.unconfirmedBy) : ""))
    : null;
  return h("details", { class: "why", open },
    h("summary", {}, t.summary, h("span", { class: "muted facts-hint", text: " " + t.factsHint })),
    context, factsTable(remote.facts || {}), why, reasons, note);
}

/** remoteBlock renders one remote with its badges and its why disclosure. */
export function remoteBlock(remote, opts = {}) {
  const auth = remote.auth || { kind: "unknown" };
  return h(opts.tag || "li", { class: "remote" },
    h("div", { class: "badges" }, tierBadge(remote, opts.listedBy), authBadge(auth)),
    h("code", { class: "url", text: remote.url }),
    h("div", { class: "meta" }, readingLine(remote)),
    whyBlock(remote, opts));
}

/** reportLink is the quiet line that opens the "wrong judgement" issue form for a server, or for
 * one of its remotes when remote (as the feed publishes it) is given. */
export function reportLink(name, remote = null) {
  const t = strings().report;
  return h("p", { class: "report" },
    h("a", { href: judgementReportURL(name, remote?.url), rel: "nofollow noopener" },
      t.link, h("span", { class: "visually-hidden", text: remote ? t.ofEndpoint : t.ofServer })));
}

/** endorsementNote is the line every result of the check box repeats. */
export const endorsementNote = () => strings().endorsement;
