// The "check a server" box on the home page: a name or a URL in, the servers the lookup finds
// out, with the same tier, auth and facts the catalog shows.
import { h, remoteBlock, serverHref, formatTime, ENDORSEMENT_NOTE } from "./common.js";
import { check, LookupError } from "./lookup.js";

const form = document.getElementById("check");
const input = document.getElementById("check-input");
const out = document.getElementById("check-result");

// Everything the box says, in one place.
const TEXT = {
  checking: "Checking…",
  notFound: (e) => `${e.message.replace(/\.?$/, ".").replace(/^./, (c) => c.toUpperCase())} mcporigin judges only the servers of the Official MCP Registry that have a streamable-http remote, so a server missing here is not judged, which is not a verdict.`,
  failed: (e) => `Could not check: ${e.message}`,
  more: (shown, total) => `${total.toLocaleString("en")} servers publish this URL; the first ${shown} are shown. Search the list below for the rest.`,
};

function entryCard(entry, only) {
  const name = entry.server.name;
  const origin = entry._meta["dev.mcporigin/origin"];
  const remotes = origin.remotes.filter((r) => !only || only.has(r.index));
  const title = entry.server.title && entry.server.title !== name ? entry.server.title : null;
  return h("li", { class: "server" },
    h("div", { class: "server-head" }, h("h3", {}, h("a", { href: serverHref(name), text: title || name }))),
    title ? h("div", { class: "name" }, h("code", { text: name })) : null,
    h("ul", { class: "remotes" }, remotes.map((r) => remoteBlock(r))));
}

function show(result) {
  const matched = new Map();
  for (const m of result.matches || []) {
    if (!matched.has(m.name)) matched.set(m.name, new Set());
    matched.get(m.name).add(m.index);
  }
  const more = result.total > result.servers.length ? [h("p", { class: "muted", text: TEXT.more(result.servers.length, result.total) })] : [];
  out.replaceChildren(
    h("p", { class: "muted" }, `From the publication of ${formatTime(result.info.generatedAt)}. ${ENDORSEMENT_NOTE}`),
    h("ol", { class: "servers" }, result.servers.map((e) => entryCard(e, matched.get(e.server.name)))),
    ...more);
}

async function run(text) {
  out.replaceChildren(h("p", { class: "muted", text: TEXT.checking }));
  try {
    const result = await check(text);
    if (result) show(result);
    else out.replaceChildren();
  } catch (e) {
    out.replaceChildren(h("p", { class: "problem", text: e instanceof LookupError && e.status === 404 ? TEXT.notFound(e) : TEXT.failed(e) }));
  }
}

/** initCheck wires the box and, for a link such as /?check=com.notion/mcp, runs it at once. */
export function initCheck() {
  if (!form) return;
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const text = input.value.trim();
    // The typed text is not put in the address: it may be a URL that holds a secret.
    run(text);
  });
  const linked = new URLSearchParams(location.search).get("check");
  if (linked) {
    input.value = linked;
    run(linked);
  }
}
