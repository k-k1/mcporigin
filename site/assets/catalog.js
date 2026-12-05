// The catalog: notable.json first (what to show), api.json only when the reader asks for every
// server, because it is ten times the size and most visits never need it.
import { h, fetchJSON, hostOf, serverHref, remoteBlock, formatTime, TIERS, AUTH_KINDS } from "./common.js";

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
const pubInfo = document.getElementById("pub-info");

const state = {
  servers: [], // {name, title, status, remotes, haystack}
  notable: new Map(), // "name#index" -> notable remote, to show full facts once api.json replaces the list
  all: false,
  matches: [],
  shown: 0,
};

// Default order: first-party servers first, then warnings, then third-party, each by name, so the
// list opens on what a reader is most likely looking for, with warnings next. A server ranks by
// its best remote.
const RANK = { "first-party": 0, warning: 1, "third-party": 2, unconfirmed: 3 };
const rank = (s) => Math.min(...s.remotes.map((r) => RANK[r.tier] ?? 4));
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
  if (TIERS.includes(p.get("tier"))) tierSel.value = p.get("tier");
  if (AUTH_KINDS.includes(p.get("auth"))) authSel.value = p.get("auth");
}

function writeParams() {
  const p = new URLSearchParams();
  if (qInput.value.trim()) p.set("q", qInput.value.trim());
  if (tierSel.value) p.set("tier", tierSel.value);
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
      // api.json reduces facts to their results; notable.json has them in full for the same remote.
      const full = state.notable.get(`${s.name}#${r.index}`);
      const note = full ? null : h("p", { class: "muted" }, "Values and reasons are on the ", h("a", { href: serverHref(s.name), text: "server's page" }), ".");
      return remoteBlock(full || r, { note });
    })));
}

async function loadAll() {
  allBtn.disabled = true;
  allNote.textContent = "Loading every server (about 2 MB)…";
  try {
    const dump = await fetchJSON("/api.json");
    state.servers = dump.servers.map(indexServer).sort(byRank);
    state.all = true;
    const opt = tierSel.querySelector('option[value="unconfirmed"]');
    opt.disabled = false;
    allBtn.hidden = true;
    allNote.textContent = `Searching all ${dump.info.servers.toLocaleString("en")} servers, published ${formatTime(dump.info.generatedAt)}.`;
    apply();
  } catch (e) {
    allBtn.disabled = false;
    allNote.textContent = `Could not load every server: ${e.message}`;
  }
}

async function main() {
  readParams();
  let timer;
  qInput.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(apply, 150);
  });
  tierSel.addEventListener("change", apply);
  authSel.addEventListener("change", apply);
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    apply();
  });
  more.addEventListener("click", render);
  allBtn.addEventListener("click", loadAll);

  status.textContent = "Loading notable servers…";
  try {
    const nd = await fetchJSON("/v0/notable.json");
    for (const s of nd.servers) for (const r of s.remotes) state.notable.set(`${s.name}#${r.index}`, r);
    state.servers = nd.servers.map(indexServer).sort(byRank);
    const i = nd.info;
    pubInfo.textContent = `Published ${formatTime(i.generatedAt)} from ${i.servers.toLocaleString("en")} servers and ${i.remotes.toLocaleString("en")} remotes in the Registry.`;
    // A shared link may ask for unconfirmed remotes, which only the full catalog has.
    if (tierSel.value === "unconfirmed") tierSel.value = "";
    apply();
  } catch (e) {
    status.textContent = `Could not load the catalog: ${e.message}`;
  }
}

main();
