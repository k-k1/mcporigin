// One server's page: its entry comes from the by-name shard SPEC.md defines, so a lookup is one
// small file rather than the whole catalog.
import { h, fetchJSON, shardOf, remoteBlock, listedBadge, listedReason, formatTime, pagePath } from "./common.js";
import { loadShortlist, entryFor } from "./shortlist.js";
import { strings } from "./i18n/index.js";
import { initLanguage } from "./lang.js";
import { snippetPanel } from "./snippet-panel.js";

const REGISTRY = "https://registry.modelcontextprotocol.io";
const T = strings().server;
const root = document.getElementById("server");
const pubInfo = document.getElementById("pub-info");

function fail(message, ...extra) {
  document.title = T.notFoundTitle;
  root.replaceChildren(h("h1", { text: T.notFoundHeading }), h("p", { text: message }), ...extra);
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
  initLanguage();
  const name = new URLSearchParams(location.search).get("name");
  if (!name) {
    fail(T.needName(`${pagePath("/server/")}?name=com.example/mcp`), h("p", {}, h("a", { href: pagePath("/"), text: T.backToCatalog })));
    return;
  }
  let shard;
  try {
    const key = await shardOf(name);
    shard = await fetchJSON(`/v0/by-name/${key}.json`);
  } catch (e) {
    root.replaceChildren(h("p", { class: "status", text: T.couldNotLoad(e.message) }));
    return;
  }
  pubInfo.textContent = T.published(formatTime(shard.info.generatedAt));
  const entry = Object.hasOwn(shard.servers, name) ? shard.servers[name] : null;
  if (!entry) {
    fail(T.unknownName(name), h("p", {}, h("a", { href: pagePath("/"), text: T.backToCatalog })));
    return;
  }
  const s = entry.server;
  const official = entry._meta["io.modelcontextprotocol.registry/official"];
  const origin = entry._meta["dev.mcporigin/origin"];
  document.title = T.title(s.title || s.name);

  const judged = new Set(origin.remotes.map((r) => r.index));
  const others = s.remotes.map((r, i) => ({ ...r, i })).filter((r) => !judged.has(r.i));
  const registryURL = `${REGISTRY}/v0.1/servers/${encodeURIComponent(s.name)}/versions/${encodeURIComponent(s.version)}`;

  const blocks = new Map(); // remote index -> its element, for the Well-known badge below

  // replaceChildren would print a skipped (null) part as "null"; h() skips them, so wrap.
  root.replaceChildren(...h("div", {},
    h("h1", { text: s.title || s.name }),
    h("dl", { class: "props" },
      h("div", {}, h("dt", { text: T.name }), h("dd", {}, h("code", { text: s.name }))),
      h("div", {}, h("dt", { text: T.version }), h("dd", {}, h("code", { text: s.version }))),
      h("div", {}, h("dt", { text: T.registryStatus }), h("dd", {}, h("span", { class: `badge status-${official.status}`, text: official.status }),
        official.updatedAt ? T.updated(formatTime(official.updatedAt)) : "")),
      s.websiteUrl ? h("div", {}, h("dt", { text: T.website }), h("dd", {}, safeLink(s.websiteUrl))) : null,
      h("div", {}, h("dt", { text: T.serverJson }), h("dd", {}, h("a", { href: registryURL, rel: "noopener", text: T.inRegistry })))),
    s.description ? h("p", { class: "description", text: s.description }) : null,
    h("h2", { text: T.remotes(origin.remotes.length) }),
    h("ul", { class: "remotes" }, origin.remotes.map((r) => {
      // The panel goes between the remote's reading line and its "why" disclosure.
      const li = remoteBlock(r, { open: true });
      li.insertBefore(snippetPanel(s.name, r), li.querySelector("details.why"));
      blocks.set(r.index, li);
      return li;
    })),
    others.length
      ? h("div", {}, h("h2", { text: T.otherRemotes }),
          h("p", { class: "muted", text: T.onlyStreamable }),
          h("ul", {}, others.map((r) => h("li", {}, h("code", { text: r.type }), " ", h("code", { class: "url", text: r.url })))))
      : null,
  ).childNodes);

  // The page does not wait for the shortlist: the badge and its reason are added beside the tier
  // when it is of this publication. Only a first-party remote can be listed, so other pages do not
  // fetch it.
  if (!origin.remotes.some((r) => r.tier === "first-party")) return;
  const shortlist = await loadShortlist(shard.info.generatedAt, fetchJSON);
  for (const r of origin.remotes) {
    const entry = entryFor(shortlist, name, r);
    if (entry) blocks.get(r.index).querySelector(".badges .tier").append(listedBadge(r, entry.listedBy), listedReason(r, entry.listedBy));
  }
}

main();
