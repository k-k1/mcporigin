// One server's page: its entry comes from the by-name shard SPEC.md defines, so a lookup is one
// small file rather than the whole catalog.
import { h, fetchJSON, shardOf, remoteBlock, formatTime } from "./common.js";
import { snippetPanel } from "./snippet-panel.js";

const REGISTRY = "https://registry.modelcontextprotocol.io";
const root = document.getElementById("server");
const pubInfo = document.getElementById("pub-info");

function fail(message, ...extra) {
  document.title = "Not found · mcporigin";
  root.replaceChildren(h("h1", { text: "Server not found" }), h("p", { text: message }), ...extra);
}

// Only https links are followed: the URL is the publisher's, and a plain-http or other destination
// (or a redacted "…") is shown as text for the reader to judge.
function safeLink(url) {
  try {
    const u = new URL(url);
    if (u.protocol === "https:") {
      return h("a", { href: u.href, rel: "nofollow noopener noreferrer", text: url });
    }
  } catch {}
  return h("code", { text: url });
}

async function main() {
  const name = new URLSearchParams(location.search).get("name");
  if (!name) {
    fail("Give a server's name, as in /server/?name=com.example/mcp.", h("p", {}, h("a", { href: "/", text: "Back to the catalog" })));
    return;
  }
  let shard;
  try {
    const key = await shardOf(name);
    shard = await fetchJSON(`/v0/by-name/${key}.json`);
  } catch (e) {
    root.replaceChildren(h("p", { class: "status", text: `Could not load the server: ${e.message}` }));
    return;
  }
  pubInfo.textContent = `Published ${formatTime(shard.info.generatedAt)}.`;
  const entry = Object.hasOwn(shard.servers, name) ? shard.servers[name] : null;
  if (!entry) {
    fail(`No server named “${name}” is in this publication. mcporigin lists only servers with a streamable-http remote.`,
      h("p", {}, h("a", { href: "/", text: "Back to the catalog" })));
    return;
  }
  const s = entry.server;
  const official = entry._meta["io.modelcontextprotocol.registry/official"];
  const origin = entry._meta["dev.mcporigin/origin"];
  document.title = `${s.title || s.name} · mcporigin`;

  const judged = new Set(origin.remotes.map((r) => r.index));
  const others = s.remotes.map((r, i) => ({ ...r, i })).filter((r) => !judged.has(r.i));
  const registryURL = `${REGISTRY}/v0.1/servers/${encodeURIComponent(s.name)}/versions/${encodeURIComponent(s.version)}`;

  // replaceChildren would print a skipped (null) part as "null"; h() skips them, so wrap.
  root.replaceChildren(...h("div", {},
    h("h1", { text: s.title || s.name }),
    h("dl", { class: "props" },
      h("div", {}, h("dt", { text: "Name" }), h("dd", {}, h("code", { text: s.name }))),
      h("div", {}, h("dt", { text: "Version" }), h("dd", {}, h("code", { text: s.version }))),
      h("div", {}, h("dt", { text: "Registry status" }), h("dd", {}, h("span", { class: `badge status-${official.status}`, text: official.status }),
        official.updatedAt ? ` · updated ${formatTime(official.updatedAt)}` : "")),
      s.websiteUrl ? h("div", {}, h("dt", { text: "Website" }), h("dd", {}, safeLink(s.websiteUrl))) : null,
      h("div", {}, h("dt", { text: "Full server.json" }), h("dd", {}, h("a", { href: registryURL, rel: "noopener", text: "In the Official MCP Registry" })))),
    s.description ? h("p", { class: "description", text: s.description }) : null,
    h("h2", { text: `Remotes (${origin.remotes.length})` }),
    h("ul", { class: "remotes" }, origin.remotes.map((r) => {
      // The panel goes between the remote's reading line and its "why" disclosure.
      const li = remoteBlock(r, { open: true });
      li.insertBefore(snippetPanel(s.name, r), li.querySelector("details.why"));
      return li;
    })),
    others.length
      ? h("div", {}, h("h2", { text: "Other remotes, not judged" }),
          h("p", { class: "muted", text: "mcporigin judges streamable-http remotes only." }),
          h("ul", {}, others.map((r) => h("li", {}, h("code", { text: r.type }), " ", h("code", { class: "url", text: r.url })))))
      : null,
  ).childNodes);
}

main();
