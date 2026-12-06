// The catalog: notable.json first (what to show), the catalog's parts (v0/catalog/<n>.json, listed
// in v0/origin.json) only when the reader asks for every server, because they are several times
// the size and most visits never need them.
import { h, fetchJSON, hostOf, serverHref, remoteBlock, formatTime, formatBytes, TIERS, AUTH_KINDS } from "./common.js";
import { initCheck } from "./check.js";

const PAGE = 50; // servers rendered per "Show more"; the full list is too long for a phone at once

const form = document.getElementById("filters");
const qInput = document.getElementById("q");
const tierSel = document.getElementById("tier");
const authSel = document.getElementById("auth");
const list = document.getElementById("results");
const status = document.getElementById("status");
const more = document.getElementById("more");
const allBtn = document.getElementById("load-all");
const allNote = document.getElementById("all-note");
const allSize = document.getElementById("all-size");
const pubInfo = document.getElementById("pub-info");

const state = {
  servers: [], // {name, title, status, remotes, haystack}
  notable: new Map(), // "name#index" -> notable remote, to show its reasons and reading once the catalog replaces the list
  notableAt: "", // generatedAt of notable.json: its entries are only combined with the same publication
  pendingTier: "", // a linked tier that needs every server, until the reader loads them
  all: false,
  matches: [],
  shown: 0,
};

// Default order: first-party servers of an overlay organisation first (O passes, so the tier is
// relative to the organisation), then other first-party servers, then warnings, then third-party,
// each by name, so the list opens on the services a reader is most likely looking for, with
// warnings next. A server ranks by its best remote.
const RANK = { "first-party": 1, warning: 2, "third-party": 3, unconfirmed: 4 };
const remoteRank = (r) => (r.tier === "first-party" && r.relativeTo?.organisation ? 0 : RANK[r.tier] ?? 5);
const rank = (s) => Math.min(...s.remotes.map(remoteRank));
const byRank = (a, b) => a.rank - b.rank || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);

function plural(n, one, many) {
  return `${n.toLocaleString("en")} ${n === 1 ? one : many}`;
}

function indexServer(s) {
  const hosts = s.remotes.map((r) => hostOf(r.url)).join(" ");
  return { ...s, rank: rank(s), haystack: `${s.name} ${s.title || ""} ${hosts}`.toLowerCase() };
}

// The URL carries the search and filters so that a result can be linked to.
function readParams() {
  const p = new URLSearchParams(location.search);
  qInput.value = p.get("q") || "";
  const tier = p.get("tier");
  // Unconfirmed remotes are only in the catalog, which loads on request; the linked filter is kept
  // and applied once the reader loads every server.
  if (tier === "unconfirmed") state.pendingTier = tier;
  else if (TIERS.includes(tier)) tierSel.value = tier;
  if (AUTH_KINDS.includes(p.get("auth"))) authSel.value = p.get("auth");
}

function writeParams() {
  const p = new URLSearchParams();
  if (qInput.value.trim()) p.set("q", qInput.value.trim());
  const tier = tierSel.value || state.pendingTier;
  if (tier) p.set("tier", tier);
  if (authSel.value) p.set("auth", authSel.value);
  const qs = p.toString();
  history.replaceState(null, "", qs ? `?${qs}` : location.pathname);
}

function remoteMatches(r, tier, auth) {
  if (tier && r.tier !== tier) return false;
  if (auth && (r.auth?.kind || "unknown") !== auth) return false;
  return true;
}

function apply() {
  const terms = qInput.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const tier = tierSel.value;
  const auth = authSel.value;
  state.matches = [];
  for (const s of state.servers) {
    if (!terms.every((t) => s.haystack.includes(t))) continue;
    const remotes = s.remotes.filter((r) => remoteMatches(r, tier, auth));
    if (remotes.length) state.matches.push({ s, remotes });
  }
  state.shown = 0;
  list.replaceChildren();
  render();
  writeParams();
}

function render() {
  const frag = document.createDocumentFragment();
  const end = Math.min(state.shown + PAGE, state.matches.length);
  for (let i = state.shown; i < end; i++) frag.append(serverCard(state.matches[i]));
  list.append(frag);
  state.shown = end;
  const remotes = state.matches.reduce((n, m) => n + m.remotes.length, 0);
  const scope = state.all ? "all servers" : "notable servers";
  status.textContent = `${plural(state.matches.length, "server", "servers")} (${plural(remotes, "remote", "remotes")}) match, among ${state.servers.length.toLocaleString("en")} ${scope}. Showing ${end.toLocaleString("en")}.`;
  more.hidden = end >= state.matches.length;
}

function serverCard({ s, remotes }) {
  const title = s.title && s.title !== s.name ? s.title : null;
  return h("li", { class: "server" },
    h("div", { class: "server-head" },
      h("h3", {}, h("a", { href: serverHref(s.name), text: title || s.name })),
      s.status && s.status !== "active" ? h("span", { class: `badge status-${s.status}`, text: s.status }) : null),
    title ? h("div", { class: "name" }, h("code", { text: s.name })) : null,
    h("ul", { class: "remotes" }, remotes.map((r) => {
      // The catalog's remote and notable.json's have the same facts (their results); a notable
      // remote adds why its tier is what it is and what its reading got. Values and details are
      // on the server's page for both.
      const full = state.notable.get(`${s.name}#${r.index}`);
      const note = h("p", { class: "muted" }, "Values and details are on the ", h("a", { href: serverHref(s.name), text: "server's page" }), ".");
      return remoteBlock(full || r, { note });
    })));
}

// reloadNotable fetches notable.json past the browser's cache and keeps its full entries only if
// it is now the publication at; otherwise it drops them.
async function reloadNotable(at) {
  try {
    const nd = await fetchJSON("/v0/notable.json", { cache: "reload" });
    if (nd.info.generatedAt === at) {
      indexNotable(nd);
      return;
    }
  } catch {}
  state.notable.clear();
  state.notableAt = "";
}

function indexNotable(nd) {
  state.notable.clear();
  for (const s of nd.servers) for (const r of s.remotes) state.notable.set(`${s.name}#${r.index}`, r);
  state.notableAt = nd.info.generatedAt;
}

// fetchCatalog fetches v0/origin.json and every part it lists once, and returns {info, servers}
// only when all of them are one publication (the same generatedAt) and together hold exactly the
// servers the info counts.
async function fetchCatalog(init) {
  const info = await fetchJSON("/v0/origin.json", init);
  if (!Array.isArray(info.catalog) || !info.catalog.length) throw new Error("origin.json lists no catalog parts");
  const parts = await Promise.all(info.catalog.map((p) => {
    if (!/^\/v0\/catalog\/\d+\.json$/.test(p.path)) throw new Error(`unexpected catalog part ${p.path}`);
    return fetchJSON(p.path, init);
  }));
  if (!parts.every((p) => p.info.generatedAt === info.generatedAt)) throw new Error("the catalog's parts are from different publications");
  const servers = parts.flatMap((p) => p.servers);
  if (servers.length !== info.servers) throw new Error(`the catalog holds ${servers.length} servers, not ${info.servers}`);
  return { info, servers };
}

// loadCatalog tries once with the browser's cache and, whatever went wrong (a deploy between the
// fetches, a cached origin.json that lists a part the new publication no longer has, an older
// shape), once more from origin.json past the cache. Only the second failure is reported.
async function loadCatalog() {
  try {
    return await fetchCatalog({});
  } catch {
    return fetchCatalog({ cache: "reload" });
  }
}

async function loadAll() {
  allBtn.disabled = true;
  allNote.textContent = "Loading every server…";
  try {
    const dump = await loadCatalog();
    const at = dump.info.generatedAt;
    // notable.json can come from another publication than the catalog (a deploy between the
    // fetches, or separately cached copies). A stale notable entry must never stand in for a
    // newer remote, so its reasons and reading are used only from the same publication.
    if (at !== state.notableAt) await reloadNotable(at);
    state.servers = dump.servers.map(indexServer).sort(byRank);
    state.all = true;
    const opt = tierSel.querySelector('option[value="unconfirmed"]');
    opt.disabled = false;
    allBtn.hidden = true;
    allNote.textContent = `Searching all ${dump.info.servers.toLocaleString("en")} servers, published ${formatTime(at)}.`;
    if (state.pendingTier) {
      tierSel.value = state.pendingTier;
      state.pendingTier = "";
    }
    apply();
  } catch (e) {
    allBtn.disabled = false;
    allNote.textContent = `Could not load every server: ${e.message}`;
  }
}

// The size of "search all" is the catalog's, from origin.json, never written into the page.
async function showCatalogSize() {
  try {
    const info = await fetchJSON("/v0/origin.json");
    allSize.textContent = `(${formatBytes(info.catalog.reduce((n, p) => n + p.bytes, 0))} uncompressed)`;
  } catch {}
}

async function main() {
  readParams();
  initCheck();
  showCatalogSize();
  let timer;
  qInput.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(apply, 150);
  });
  tierSel.addEventListener("change", () => {
    state.pendingTier = "";
    apply();
  });
  authSel.addEventListener("change", apply);
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    apply();
  });
  more.addEventListener("click", render);
  allBtn.addEventListener("click", loadAll);

  // "Search all" stays disabled (in the HTML too) until notable.json has settled. Were the catalog to
  // arrive first, the late notable response would replace the full list and its matched entries.
  status.textContent = "Loading notable servers…";
  try {
    const nd = await fetchJSON("/v0/notable.json");
    indexNotable(nd);
    state.servers = nd.servers.map(indexServer).sort(byRank);
    const i = nd.info;
    pubInfo.textContent = `Published ${formatTime(i.generatedAt)} from ${i.servers.toLocaleString("en")} servers and ${i.remotes.toLocaleString("en")} remotes in the Registry.`;
    if (state.pendingTier) {
      allNote.textContent = "This link filters unconfirmed remotes, which only the full catalog has: search all servers to see them.";
    }
    apply();
  } catch (e) {
    status.textContent = `Could not load the catalog: ${e.message}`;
  } finally {
    // A failed notable.json still leaves every server reachable through the catalog.
    allBtn.disabled = false;
  }
}

main();
