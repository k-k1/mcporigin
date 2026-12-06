// The "check a server" box on the home page: a name or a URL in, the servers the lookup finds
// out, with the same tier, auth and facts the catalog shows.
import { h, remoteBlock, serverHref, formatTime, ENDORSEMENT_NOTE } from "./common.js";
import { check, isName, latest, LookupError } from "./lookup.js";

const form = document.getElementById("check");
const input = document.getElementById("check-input");
const out = document.getElementById("check-result");

// Everything the box says, in one place.
const TEXT = {
  checking: "Checking…",
  notFound: (e) => `${e.message.replace(/\.?$/, ".").replace(/^./, (c) => c.toUpperCase())} mcporigin judges only the servers of the Official MCP Registry that have a streamable-http remote, so a server missing here is not judged, which is not a verdict.`,
  failed: (e) => `Could not check: ${e.message}`,
  candidate: "Not certain: the feed publishes no query values, and replaces a credential-like path segment by … (or has a {variable}), so this may be another remote than yours.",
  more: (shown, total) => `${total.toLocaleString("en")} servers publish this URL; the first ${shown} are shown. Search the list below for the rest.`,
};

function entryCard(entry, only) {
  const name = entry.server.name;
  const origin = entry._meta["dev.mcporigin/origin"];
  const remotes = origin.remotes.filter((r) => !only || only.has(r.index));
  const block = (r) => {
    const li = remoteBlock(r);
    if (only?.get(r.index) === "candidate") li.prepend(h("p", { class: "muted", text: TEXT.candidate }));
    return li;
  };
  const title = entry.server.title && entry.server.title !== name ? entry.server.title : null;
  return h("li", { class: "server" },
    h("div", { class: "server-head" }, h("h3", {}, h("a", { href: serverHref(name), text: title || name }))),
    title ? h("div", { class: "name" }, h("code", { text: name })) : null,
    h("ul", { class: "remotes" }, remotes.map(block)));
}

function show(result) {
  const matched = new Map();
  for (const m of result.matches || []) {
    if (!matched.has(m.name)) matched.set(m.name, new Map());
    matched.get(m.name).set(m.index, m.match);
  }
  const more = result.total > result.servers.length ? [h("p", { class: "muted", text: TEXT.more(result.servers.length, result.total) })] : [];
  return [
    h("p", { class: "muted" }, `From the publication of ${formatTime(result.info.generatedAt)}. ${ENDORSEMENT_NOTE}`),
    h("ol", { class: "servers" }, result.servers.map((e) => entryCard(e, matched.get(e.server.name)))),
    ...more,
  ];
}

// Only the latest check may show: a slow answer to an earlier one must not replace it.
const next = latest();

async function run(text) {
  const current = next();
  out.replaceChildren(h("p", { class: "muted", text: TEXT.checking }));
  let node;
  try {
    const result = await check(text);
    node = result ? show(result) : [];
  } catch (e) {
    node = [h("p", { class: "problem", text: e instanceof LookupError && e.status === 404 ? TEXT.notFound(e) : TEXT.failed(e) })];
  }
  if (current()) out.replaceChildren(...node);
}

/** initCheck wires the box. A link can pre-fill it, as /#check=https://mcp.notion.com/mcp: the
 * fragment never reaches a server. A query, /?check=com.notion/mcp, is read only when it is a
 * Registry name, because the query of the page request is already in the server's hands: a URL
 * with a secret does not belong there. Either way the address is cleaned at once, so that the
 * history and later requests' Referer do not keep it. */
export function initCheck() {
  if (!form) return;
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    // The typed text is never put in the address: it may be a URL that holds a secret.
    run(input.value.trim());
  });
  const fromHash = new URLSearchParams(location.hash.slice(1)).get("check");
  const params = new URLSearchParams(location.search);
  const fromQuery = params.get("check");
  let linked = fromHash || (fromQuery && isName(fromQuery) ? fromQuery : "");
  if (fromHash !== null || fromQuery !== null) {
    params.delete("check");
    const qs = params.toString();
    history.replaceState(null, "", location.pathname + (qs ? `?${qs}` : ""));
  }
  if (linked) {
    input.value = linked;
    run(linked);
  }
}
