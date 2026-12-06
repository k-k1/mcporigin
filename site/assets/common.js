// Shared rendering for the catalog and the server page. Every value from the feed is publisher
// text or derived from it, so nothing here ever goes through innerHTML: elements are built with
// textContent, and the CSP forbids inline script besides.

export const TIERS = ["first-party", "third-party", "warning", "unconfirmed"];
export const AUTH_KINDS = ["oauth", "none", "other", "unknown"];

const TIER_LABEL = {
  "first-party": "First-party",
  "third-party": "Third-party",
  warning: "Warning",
  unconfirmed: "Unconfirmed",
};

// Letters, keys and one-line meanings follow SPEC.md (Facts); the order is the spec's.
export const FACTS = [
  ["N", "namespace", "Namespace", "The published name's namespace is a domain (or a GitHub account)"],
  ["H", "host", "Host", "The remote's host is under the namespace domain"],
  ["R", "issuer", "Issuer", "The OAuth issuer belongs to the same party as the host"],
  ["O", "organisation", "Organisation", "Host and issuer belong to one organisation in the overlay"],
  ["C", "brandClaim", "Brand claim", "The server does not claim another organisation's brand"],
  ["L", "lookalike", "Look-alike", "The host does not imitate a known organisation's domain"],
  ["S", "status", "Status", "The Registry lists the server as active"],
];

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

export function serverHref(name) {
  return "/server/?name=" + encodeURIComponent(name);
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

export function tierBadge(remote) {
  const badge = h("span", { class: `badge tier-${remote.tier}`, text: TIER_LABEL[remote.tier] || remote.tier });
  const rel = remote.relativeTo;
  if (!rel) return badge;
  // SPEC.md: a client must show what a first-party tier is relative to.
  const what = rel.organisation ? rel.name || rel.organisation : rel.domain;
  return h("span", { class: "tier" }, badge, h("span", { class: "relative" }, "relative to ", h("strong", { text: what })));
}

/** authLabel describes auth as far as the reading showed it. A catalog remote (a catalog part) leaves
 * auth out when its kind is unknown. */
export function authLabel(auth) {
  const kind = auth?.kind || "unknown";
  switch (kind) {
    case "oauth": {
      if (!auth.metadataValid) return "OAuth (no valid metadata)";
      const parts = [];
      if (auth.s256) parts.push("S256");
      for (const r of auth.registration || []) parts.push(r.toUpperCase());
      return parts.length ? `OAuth · ${parts.join(" · ")}` : "OAuth";
    }
    case "none":
      return "No auth";
    case "other":
      return "Other auth (API key or similar)";
    default:
      return "Auth unknown";
  }
}

export function authBadge(auth) {
  const kind = auth?.kind || "unknown";
  return h("span", { class: `badge auth auth-${kind}`, title: "How a client authenticates, as an unauthenticated reading saw it" }, authLabel(auth));
}

function words(key) {
  return key.replace(/([A-Z])/g, " $1").toLowerCase();
}

function resultCell(result) {
  return h("span", { class: `result result-${String(result).replace("/", "")}` },
    h("span", { "aria-hidden": "true", text: RESULT_MARK[result] || "" }), " ", result);
}

/** factsTable lists the seven facts. Full facts (pages, shards) carry values and a
 * detail; catalog facts (catalog parts and notable.json) carry only each result, keyed by letter. */
export function factsTable(facts) {
  const rows = FACTS.map(([letter, key, name, meaning]) => {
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
      h("th", { scope: "row" }, h("a", { href: `/facts/#${letter}`, title: `What ${letter} means: ${meaning}`, "aria-label": `${letter} ${name}: what it means` }, h("abbr", { text: letter })), " ", name),
      h("td", {}, resultCell(result ?? "unknown")),
      h("td", {}, values, full?.detail ? h("div", { class: "detail", text: full.detail }) : null));
  });
  return h("table", { class: "facts" },
    h("thead", {}, h("tr", {}, h("th", { scope: "col", text: "Fact" }), h("th", { scope: "col", text: "Result" }), h("th", { scope: "col", text: "Values and detail" }))),
    h("tbody", {}, rows));
}

export function readingLine(remote) {
  if (!remote.readAt) return h("span", { class: "muted", text: "Not read yet" });
  const parts = [h("span", {}, "Read ", timeEl(remote.readAt))];
  const r = remote.reading;
  if (r?.status) parts.push(` · HTTP ${r.status}`);
  if (r?.error) {
    const e = r.error;
    parts.push(` · stopped at ${e.stage}: ${e.kind}${e.status ? ` (HTTP ${e.status})` : ""}`);
  }
  return h("span", { class: "reading" }, parts);
}

/** whyBlock is the disclosure behind a remote's tier: the facts and the reasons. */
export function whyBlock(remote, { open = false, note = null } = {}) {
  const reasons = remote.reasons?.length
    ? h("div", {}, h("h4", { text: "Why it is not first-party" }), h("ul", { class: "reasons" }, remote.reasons.map((r) => h("li", { text: r }))))
    : null;
  return h("details", { class: "why", open },
    h("summary", {}, "Why ", h("span", { class: "muted", text: "(facts N H R O C L S)" })),
    factsTable(remote.facts || {}), reasons, note);
}

/** remoteBlock renders one remote with its badges and its why disclosure. */
export function remoteBlock(remote, opts = {}) {
  const auth = remote.auth || { kind: "unknown" };
  return h("li", { class: "remote" },
    h("div", { class: "badges" }, tierBadge(remote), authBadge(auth)),
    h("code", { class: "url", text: remote.url }),
    h("div", { class: "meta" }, readingLine(remote)),
    whyBlock(remote, opts));
}

export const ENDORSEMENT_NOTE =
  "First-party means the published name, the host and the OAuth issuer belong to one party. It is not an endorsement: neither mcporigin, the vendor nor the MCP project vouches for the server, and it says nothing about whether the server is safe.";
