// The catalog: the notable list first (what to show; v0/notable/<n>.json), the catalog's parts
// (v0/catalog/<n>.json) only when the reader asks for every server, because they are several times
// the size and most visits never need them. v0/origin.json lists both. v0/shortlist.json, when published, orders the list and
// is the view it opens on (shortlist.js, filters.js).
import { h, fetchJSON, serverHref, tierBadge, authBadge, authLabel, listedBadge, listedReason, readingLine, whyBlock, formatTime, formatBytes, unconfirmedLabel, AUTH_KINDS, UNCONFIRMED_BY } from "./common.js";
import { fromLink, chooseTier, chooseReason, loaded, linkParams, shortlistView } from "./filters.js";
import { loadShortlist, entryFor, orderMatches, sameRemote, within } from "./shortlist.js";
import { initCheck } from "./check.js";
import { strings } from "./i18n/index.js";
import { initLanguage, refreshSwitch } from "./lang.js";
import { endpointAddress, endpointLabels, endpointMetadata } from "./remote-display.js";

const T = strings();

const PAGE = 50; // servers rendered per "Show more"; the full list is too long for a phone at once
const ENDPOINT_PREVIEW = 3;
const SHORTLIST_WAIT = 3000; // ms a list waits for the optional shortlist once its own data is there

const form = document.getElementById("filters");
const qInput = document.getElementById("q");
const tierSel = document.getElementById("tier");
const authSel = document.getElementById("auth");
const whySel = document.getElementById("why");
const toggleFilters = document.getElementById("toggle-filters");
const advancedFilters = document.getElementById("advanced-filters");
const activeFilters = document.getElementById("active-filters");
const breakdown = document.getElementById("why-breakdown");
const whyCounts = document.getElementById("why-counts");
const list = document.getElementById("results");
const status = document.getElementById("status");
const more = document.getElementById("more");
const allBtn = document.getElementById("load-all");
const allNote = document.getElementById("all-note");
const allSize = document.getElementById("all-size");
const pubInfo = document.getElementById("pub-info");
const views = document.getElementById("views");
const viewButtons = [...views.querySelectorAll("button[data-view]")];
const notableNote = document.getElementById("notable-note");

const state = {
  servers: [], // {name, title, status, remotes, search, endpointSearch}
  at: "", // publication of the servers currently displayed
  notable: new Map(), // "name#index" -> notable remote, to show its reasons and reading once the catalog replaces the list
  notableAt: "", // generatedAt of the notable list: its entries are only combined with the same publication
  filters: { tier: "", why: "", pendingTier: "", pendingWhy: "" }, // see filters.js
  all: false,
  notableReady: false,
  shortlist: null, // shortlist.js's index, only of the publication that is listed
  listed: 0, // servers of the list with a shortlisted remote; none means no shortlist view or order
  view: "", // the reader's choice: "shortlist", "list" or none
  matches: [],
  shown: 0,
};

// Default order: shortlisted servers first, in the shortlist's order (apply), then first-party servers of an overlay organisation first (O passes, so the tier is
// relative to the organisation), then other first-party servers, then warnings, then third-party,
// each by name, so the list opens on the services a reader is most likely looking for, with
// warnings next. A server ranks by its best remote.
const RANK = { "first-party": 1, warning: 2, "third-party": 3, unconfirmed: 4 };
const remoteRank = (r) => (r.tier === "first-party" && r.relativeTo?.organisation ? 0 : RANK[r.tier] ?? 5);
const rank = (s) => Math.min(...s.remotes.map(remoteRank));
const byRank = (a, b) => a.rank - b.rank || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);

const count = (n, [one, many]) => T.catalog.count(n, one, many);

function indexServer(s) {
  const search = `${s.name} ${s.title || ""}`.toLowerCase();
  const labels = endpointLabels(s.name, s.remotes, T.endpoints.unnamed);
  const endpointSearch = s.remotes.map((r) => `${search} ${endpointAddress(r.url)} ${labels.get(r.index)}`.toLowerCase());
  return { ...s, rank: rank(s), search, endpointSearch };
}

// The URL carries the search and filters so that a result can be linked to.
function readParams() {
  const p = new URLSearchParams(location.search);
  qInput.value = p.get("q") || "";
  showFilters(fromLink(p.get("tier"), p.get("why")));
  if (AUTH_KINDS.includes(p.get("auth"))) authSel.value = p.get("auth");
  if (["shortlist", "list"].includes(p.get("view"))) state.view = p.get("view");
}

function writeParams() {
  const p = new URLSearchParams();
  if (qInput.value.trim()) p.set("q", qInput.value.trim());
  const { tier, why } = linkParams(state.filters);
  if (tier) p.set("tier", tier);
  if (authSel.value) p.set("auth", authSel.value);
  if (why) p.set("why", why);
  if (state.view) p.set("view", state.view);
  const qs = p.toString();
  history.replaceState(null, "", qs ? `?${qs}` : location.pathname);
  refreshSwitch();
}

function remoteMatches(r, tier, auth, why) {
  if (tier && r.tier !== tier) return false;
  if (why && r.unconfirmedBy !== why) return false;
  if (auth && (r.auth?.kind || "unknown") !== auth) return false;
  return true;
}

function apply() {
  showActiveFilters();
  writeParams();
  // Keep the query and filter selections while leaving the loading or failure message visible.
  if (!state.notableReady && !state.all) return;
  const terms = qInput.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const tier = tierSel.value;
  const auth = authSel.value;
  const why = whySel.value;
  const only = showsShortlist();
  const matches = [];
  for (const s of state.servers) {
    const parentMatches = terms.every((t) => s.search.includes(t));
    let remotes = s.remotes.filter((r, i) => (parentMatches || terms.every((t) => s.endpointSearch[i].includes(t))) && remoteMatches(r, tier, auth, why));
    const entries = remotes.map((r) => entryFor(state.shortlist, s.name, r));
    const position = entries.find(Boolean)?.position ?? Infinity;
    if (only) remotes = remotes.filter((_, i) => entries[i]);
    if (remotes.length) matches.push({ s, remotes, position });
  }
  state.matches = orderMatches(matches);
  state.shown = 0;
  list.replaceChildren();
  showViews(only);
  for (const button of whyCounts.querySelectorAll("button")) {
    button.setAttribute("aria-pressed", String(button.dataset.reason === why));
  }
  render();
}

function showsShortlist() {
  return shortlistView({ available: state.listed > 0, choice: state.view, query: qInput.value.trim(), auth: authSel.value, all: state.all, filters: state.filters });
}

// showViews marks the view that is shown. The sentence about the notable list is not true of the
// shortlist alone.
function showViews(only) {
  views.hidden = state.listed === 0;
  notableNote.hidden = only || state.all;
  const { tier, why, pendingTier, pendingWhy } = state.filters;
  const unfiltered = !tier && !why && !pendingTier && !pendingWhy;
  const pressed = only ? "shortlist" : tier === "first-party" ? "first-party" : unfiltered ? "all" : "";
  for (const b of viewButtons) b.setAttribute("aria-pressed", String(b.dataset.view === pressed));
}

function showActiveFilters() {
  const labels = [tierSel, whySel, authSel].filter((select) => select.value).map((select) =>
    select.selectedOptions[0]?.textContent || select.value);
  activeFilters.hidden = !advancedFilters.hidden || !labels.length;
  activeFilters.textContent = labels.length ? T.catalog.activeFilters(labels.join(" · ")) : "";
}

// viewChosen is a view button: the shortlist, every first-party remote, or every tier.
function viewChosen(view) {
  state.view = view === "shortlist" ? "shortlist" : "list";
  showFilters(chooseTier({ ...state.filters, why: "" }, view === "first-party" ? "first-party" : ""));
  apply();
}

function render() {
  const frag = document.createDocumentFragment();
  const end = Math.min(state.shown + PAGE, state.matches.length);
  for (let i = state.shown; i < end; i++) frag.append(serverCard(state.matches[i]));
  list.append(frag);
  state.shown = end;
  const remotes = state.matches.reduce((n, m) => n + m.remotes.length, 0);
  const only = showsShortlist();
  const scope = only ? T.catalog.scopeShortlist : state.all ? T.catalog.scopeAll : T.catalog.scopeNotable;
  const among = only ? state.listed : state.servers.length;
  status.textContent = T.catalog.status(count(state.matches.length, T.catalog.server), count(remotes, T.catalog.remote), scope, among, end);
  more.hidden = end >= state.matches.length;
}

function serverCard({ s, remotes }) {
  const title = s.title && s.title !== s.name ? s.title : null;
  const description = typeof s.descriptionExcerpt === "string" ? s.descriptionExcerpt.trim() : "";
  const href = serverHref(s.name);
  const labels = endpointLabels(s.name, s.remotes, T.endpoints.unnamed);
  const many = s.remotes.length > 1;
  const preview = remotes.slice().sort((a, b) => Number(Boolean(endpointMetadata(s.name, a.url)?.deprecated)) -
    Number(Boolean(endpointMetadata(s.name, b.url)?.deprecated))).slice(0, ENDPOINT_PREVIEW);
  return h("li", { class: "server" },
    h("div", { class: "server-card-head" },
      h("div", { class: "server-head" },
        h("h3", {}, h("a", { href: remotes.length === 1 ? serverHref(s.name, remotes[0], state.at) : href, text: title || s.name })),
        s.status && s.status !== "active" ? h("span", { class: `badge status-${s.status}`, text: s.status }) : null),
      title ? h("div", { class: "name" }, h("code", { text: s.name })) : null,
      description ? h("p", { class: "publisher-description" },
        h("span", { class: "source", text: T.catalog.publisherDescription }),
        h("span", { class: "excerpt", text: description })) : null),
    h("ul", { class: "remotes" }, preview.map((r) => {
      // The catalog's remote and the notable list's have the same facts (their results); a notable
      // remote adds why its tier is what it is and what its reading got. Values and details are
      // on the server's page for both.
      const notable = state.notable.get(`${s.name}#${r.index}`);
      // Only for the remote the list matched on: otherwise what is shown is that one itself.
      const full = notable && sameRemote(notable, r) ? notable : null;
      const target = serverHref(s.name, r, state.at);
      const note = h("p", { class: "muted" }, T.catalog.detailsOn(h("a", { href: target, text: T.catalog.serverPage })));
      const info = endpointMetadata(s.name, r.url);
      const heading = many || info ? h("h4", { class: "endpoint-card-title" }, h("a", { href: target, text: labels.get(r.index) })) : null;
      return catalogRemote(full || r, note, entryFor(state.shortlist, s.name, r)?.listedBy, heading, info?.deprecated);
    })),
    preview.length < s.remotes.length ? h("p", { class: "endpoint-card-more" },
      h("a", { href, text: T.catalog.allEndpoints(s.remotes.length) })) : null);
}

function catalogRemote(remote, note, listedBy, heading, deprecated) {
  const auth = remote.auth;
  const context = h("div", { class: "meta" },
    h("div", {}, readingLine(remote)),
    h("div", { class: "badges" },
      listedReason(remote, listedBy),
      auth?.metadataValid && authLabel(auth) !== T.auth.oauth ? authBadge(auth) : null));
  return h("li", { class: "remote" },
    h("div", { class: "remote-header" },
      heading ? h("div", { class: "endpoint-card-address" }, heading, h("code", { class: "url", text: remote.url })) : h("code", { class: "url", text: remote.url }),
      h("div", { class: "badges" }, tierBadge(remote, listedBy, { listed: false }), listedBadge(remote, listedBy), authBadge(auth, { compact: true }),
        deprecated ? h("span", { class: "badge provider-deprecated", text: T.endpoints.deprecated }) : null)),
    whyBlock(remote, { context, note }));
}

// reloadNotable fetches the notable list of the publication info past the browser's cache and
// returns its index only if it can be read whole. It changes nothing: the list on the page is still
// the old publication's.
async function reloadNotable(info) {
  try {
    return indexNotable({ info, servers: await fetchNotable(info, { cache: "reload" }) });
  } catch {}
  return null;
}

// indexNotable maps the notable list's remotes; it throws on one it cannot read.
function indexNotable(nd) {
  const remotes = new Map();
  for (const s of nd.servers) for (const r of s.remotes) remotes.set(`${s.name}#${r.index}`, r);
  return { remotes, at: nd.info.generatedAt };
}

// useNotable keeps an index's full entries, or none.
function useNotable(index) {
  state.notable = index?.remotes || new Map();
  state.notableAt = index?.at || "";
}

// useShortlist keeps a shortlist (or null) for the servers now listed.
function useShortlist(shortlist) {
  state.shortlist = shortlist;
  state.listed = state.servers.filter((s) => s.remotes.some((r) => entryFor(shortlist, s.name, r))).length;
}

// fetchParts fetches every part a v0/origin.json's info lists once and returns their servers, only
// when each is of the info's publication (the same generatedAt) and holds as many as it says.
async function fetchParts(info, field, path, init) {
  const listed = info[field];
  if (!Array.isArray(listed) || !listed.length) throw new Error(`origin.json lists no ${field}`);
  const parts = await Promise.all(listed.map((p) => {
    if (!path.test(p.path)) throw new Error(`unexpected part ${p.path}`);
    return fetchJSON(p.path, init);
  }));
  if (!parts.every((p) => p.info.generatedAt === info.generatedAt)) throw new Error("the parts are from different publications");
  parts.forEach((p, i) => {
    if (p.servers.length !== listed[i].servers) throw new Error(`${listed[i].path} holds ${p.servers.length} servers, not ${listed[i].servers}`);
  });
  return parts.flatMap((p) => p.servers);
}

const fetchNotable = (info, init) => fetchParts(info, "notableParts", /^\/v0\/notable\/\d+\.json$/, init);

async function fetchCatalog(info, init) {
  const servers = await fetchParts(info, "catalog", /^\/v0\/catalog\/\d+\.json$/, init);
  if (servers.length !== info.servers) throw new Error(`the catalog holds ${servers.length} servers, not ${info.servers}`);
  return servers;
}

// load returns {info, servers} of a list. It tries once with the browser's cache and, whatever went
// wrong (a deploy between the fetches, a cached origin.json that lists a part the new publication no
// longer has, an older shape), once more from origin.json past the cache. Only the second failure is
// reported.
async function load(fetchList, origin = fetchJSON("/v0/origin.json")) {
  try {
    const info = await origin;
    return { info, servers: await fetchList(info, {}) };
  } catch {
    const info = await fetchJSON("/v0/origin.json", { cache: "reload" });
    return { info, servers: await fetchList(info, { cache: "reload" }) };
  }
}

async function loadAll() {
  allBtn.disabled = true;
  allNote.textContent = T.catalog.loadingAll;
  try {
    const dump = await load(fetchCatalog);
    const at = dump.info.generatedAt;
    // The notable list can come from another publication than the catalog (a deploy between the
    // fetches, or separately cached copies). A stale notable entry must never stand in for a
    // newer remote, so its reasons and reading are used only from the same publication. The
    // shortlist too: one of another publication is replaced or dropped.
    const sameNotable = at === state.notableAt;
    const [notable, shortlist] = await Promise.all([
      sameNotable ? null : reloadNotable(dump.info),
      state.shortlist?.at === at ? state.shortlist : within(loadShortlist(at, fetchJSON, dump.info), SHORTLIST_WAIT),
    ]);
    // Everything of the page changes here at once: until now a redraw showed the old publication.
    if (!sameNotable) useNotable(notable);
    state.servers = dump.servers.map(indexServer).sort(byRank);
    state.at = at;
    state.all = true;
    useShortlist(shortlist);
    if (state.view === "shortlist") state.view = ""; // "search all" means every server
    const opt = tierSel.querySelector('option[value="unconfirmed"]');
    opt.disabled = false;
    whySel.disabled = false;
    showBreakdown();
    allBtn.hidden = true;
    allNote.textContent = T.catalog.searchingAll(dump.info.servers, formatTime(at));
    // What was linked and waited for the catalog is applied; a reason the catalog does not have is not.
    showFilters(loaded(state.filters, [...whySel.options].map((o) => o.value).filter(Boolean)));
    apply();
  } catch (e) {
    allBtn.disabled = false;
    allNote.textContent = T.catalog.couldNotLoadAll(e.message);
  }
}

// showFilters puts a filters.js state into the page's selects and keeps it. The note that a link's
// filter waits for the full catalog goes when nothing waits any more.
function showFilters(f) {
  if (state.filters.pendingTier || state.filters.pendingWhy) {
    if (!f.pendingTier && !f.pendingWhy && allNote.textContent === T.catalog.pendingTier) allNote.textContent = "";
  }
  state.filters = f;
  tierSel.value = f.tier;
  whySel.value = f.why;
}

// reasonChosen applies a reason picked in the select or on a breakdown button (see filters.js).
function reasonChosen() {
  showFilters(chooseReason(state.filters, whySel.value));
  apply();
}

// showBreakdown counts the unconfirmed remotes of the whole catalog by reason and lists them, each
// a button that sets the reason filter. A value the page does not know is counted and shown as it is.
function showBreakdown() {
  const counts = new Map(UNCONFIRMED_BY.map((v) => [v, 0]));
  for (const s of state.servers) {
    for (const r of s.remotes) {
      if (r.tier === "unconfirmed" && r.unconfirmedBy) counts.set(r.unconfirmedBy, (counts.get(r.unconfirmedBy) || 0) + 1);
    }
  }
  whyCounts.replaceChildren(...[...counts].map(([v, n]) => {
    if (![...whySel.options].some((o) => o.value === v)) whySel.append(h("option", { value: v, text: unconfirmedLabel(v) }));
    return h("li", {}, h("button", {
      type: "button",
      "data-reason": v,
      text: T.catalog.whyCount(unconfirmedLabel(v), n),
      onclick: () => {
        whySel.value = v;
        reasonChosen();
      },
    }));
  }));
  breakdown.hidden = false;
}

// The size of "search all" is the catalog's, from origin.json, never written into the page.
async function showCatalogSize(origin) {
  try {
    const info = await origin;
    allSize.textContent = T.catalog.size(formatBytes(info.catalog.reduce((n, p) => n + p.bytes, 0)));
  } catch {}
}

async function main() {
  initLanguage();
  readParams();
  initCheck();
  refreshSwitch(); // initCheck removed its query and fragment from the address
  const origin = fetchJSON("/v0/origin.json");
  showCatalogSize(origin);
  let timer;
  qInput.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(apply, 150);
  });
  tierSel.addEventListener("change", () => {
    showFilters(chooseTier(state.filters, tierSel.value));
    apply();
  });
  authSel.addEventListener("change", apply);
  whySel.addEventListener("change", reasonChosen);
  toggleFilters.addEventListener("click", () => {
    const open = advancedFilters.hidden;
    advancedFilters.hidden = !open;
    toggleFilters.setAttribute("aria-expanded", String(open));
    showActiveFilters();
  });
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    apply();
  });
  more.addEventListener("click", render);
  allBtn.addEventListener("click", loadAll);
  for (const b of viewButtons) b.addEventListener("click", () => viewChosen(b.dataset.view));

  // "Search all" stays disabled (in the HTML too) until the notable list has settled. Were the catalog to
  // arrive first, the late notable response would replace the full list and its matched entries.
  status.textContent = T.catalog.loadingNotable;
  const notable = load(fetchNotable, origin);
  const shortlist = loadShortlist(notable.then((nd) => nd.info.generatedAt), fetchJSON, origin);
  try {
    const nd = await notable;
    useNotable(indexNotable(nd));
    state.servers = nd.servers.map(indexServer).sort(byRank);
    state.at = nd.info.generatedAt;
    useShortlist(await within(shortlist, SHORTLIST_WAIT));
    state.notableReady = true;
    const i = nd.info;
    pubInfo.textContent = T.catalog.published(formatTime(i.generatedAt), i.servers, i.remotes);
    if (state.filters.pendingTier || state.filters.pendingWhy) {
      allNote.textContent = T.catalog.pendingTier;
    }
    apply();
  } catch (e) {
    status.textContent = T.catalog.couldNotLoad(e.message);
  } finally {
    // A failed notable list still leaves every server reachable through the catalog.
    allBtn.disabled = false;
  }
}

main();
