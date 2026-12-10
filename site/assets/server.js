// One server's page: its entry comes from the by-name shard SPEC.md defines, so a lookup is one
// small file rather than the whole catalog.
import { h, fetchJSON, shardOf, remoteBlock, authBadge, tierBadge, formatTime, pagePath, reportLink } from "./common.js";
import { loadShortlist, entryFor } from "./shortlist.js";
import { pageLang, strings } from "./i18n/index.js";
import { initLanguage, refreshSwitch } from "./lang.js";
import { createSnippetDialog } from "./snippet-panel.js";
import { clientNames } from "./snippets.js";
import { endpointFragment, endpointFromFragment, endpointLabels, endpointMetadata } from "./remote-display.js";

const REGISTRY = "https://registry.modelcontextprotocol.io";
const S = strings();
const T = S.server;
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

function skipToMain() {
  const content = document.getElementById("main");
  document.querySelector('a.skip[href="#main"]')?.addEventListener("click", (event) => {
    event.preventDefault();
    content.focus({ preventScroll: true });
    content.scrollIntoView({ block: "start" });
  });
}

function endpointBrowser(server, remotes, dialog, publishedAt) {
  const labels = endpointLabels(server.name, remotes, S.endpoints.unnamed);
  const names = clientNames(server.name, remotes);
  const metadata = new Map(remotes.map((r) => [r.index, endpointMetadata(server.name, r.url)]));
  const active = remotes.filter((r) => !metadata.get(r.index)?.deprecated);
  const deprecated = remotes.filter((r) => metadata.get(r.index)?.deprecated);
  const mobile = matchMedia("(max-width: 40rem)");
  const controls = new Map();
  const inspector = h("section", { class: "endpoint-inspector", id: "endpoint-details", "aria-labelledby": "endpoint-title" });
  const slot = h("div", { class: "endpoint-slot" }, inspector);
  let selected;
  let shortlist;

  function rows(list) {
    return h("ul", { class: "endpoint-list" }, list.map((r) => {
      const button = h("button", { type: "button", "aria-controls": inspector.id, "aria-pressed": "false", onclick: () => select(r, true) },
        h("span", { text: labels.get(r.index) }), authBadge(r.auth, { compact: true }));
      const row = h("li", {}, button);
      controls.set(r.index, { button, row });
      return row;
    }));
  }

  const retired = deprecated.length ? h("details", { class: "endpoint-deprecated" },
    h("summary", { text: T.deprecatedRemotes(deprecated.length) }), rows(deprecated)) : null;
  const list = h("div", {}, active.length ? rows(active) : null, retired);
  const element = h("div", { class: "endpoint-browser" }, list, slot);
  const defaultRemote = active[0] || deprecated[0];
  const deepLink = endpointFromFragment(remotes, location.hash, publishedAt);

  function keepInView(focus) {
    const { top, bottom } = focus.getBoundingClientRect();
    if (top < 0 || bottom > innerHeight) focus.scrollIntoView({ block: "nearest" });
  }

  function placeInspector() {
    const row = controls.get(selected?.index)?.row;
    const inline = mobile.matches && !list.hidden && row && (!retired?.contains(row) || retired.open);
    const container = inline ? row : slot;
    const focus = inspector.contains(document.activeElement) ? document.activeElement : null;
    if (inspector.parentNode !== container) {
      container.append(inspector);
      focus?.focus({ preventScroll: true });
    }
    if (focus) keepInView(focus);
  }

  function select(r, share) {
    selected = r;
    list.hidden = remotes.length === 1;
    element.classList.toggle("single", list.hidden);
    const info = metadata.get(r.index);
    if (info?.deprecated && retired) retired.open = true;
    for (const [index, { button }] of controls) button.setAttribute("aria-pressed", String(index === r.index));
    const title = labels.get(r.index);
    const block = remoteBlock(r, { tag: "div", listedBy: entryFor(shortlist, server.name, r)?.listedBy });
    const add = dialog.canOpen(server.name, r)
      ? h("button", { class: "primary endpoint-add", type: "button", "aria-haspopup": "dialog", text: S.snippets.heading,
          onclick: () => dialog.open(add, server.name, r, remotes.length === 1 && !info ? (server.title || server.name) : title, names.get(r.index), entryFor(shortlist, server.name, r)?.listedBy) })
      : null;
    if (add) block.insertBefore(add, block.querySelector("details.why"));
    block.append(reportLink(server.name, r));
    inspector.replaceChildren(...h("div", {},
      h("h3", { id: "endpoint-title", tabindex: "-1", text: title }),
      info ? h("p", { class: "endpoint-purpose", text: info[pageLang()] }) : null,
      info ? h("p", { class: "endpoint-source" },
        info.deprecated ? h("span", { class: "badge provider-deprecated", text: S.endpoints.deprecated }) : null,
        h("a", { href: info.source, rel: "noopener", text: S.endpoints.source })) : null,
      block).childNodes);
    placeInspector();
    if (share) {
      history.replaceState(null, "", endpointFragment(r, publishedAt));
      refreshSwitch();
      const button = controls.get(r.index).button;
      if (list.hidden) (add || inspector.querySelector("h3")).focus();
      else if (document.activeElement === button) keepInView(button);
    }
  }

  function showSelection(match) {
    element.hidden = !defaultRemote && !match?.problem;
    if (element.hidden) return;
    if (!match?.problem) {
      select(match?.remote || defaultRemote, false);
      return;
    }
    selected = null;
    list.hidden = !remotes.length;
    element.classList.toggle("single", list.hidden);
    for (const { button } of controls.values()) button.setAttribute("aria-pressed", "false");
    inspector.replaceChildren(
      h("h3", { id: "endpoint-title", tabindex: "-1", text: T.chooseEndpoint }),
      h("p", { class: "endpoint-purpose", text: T.selectionProblem[match.problem] }));
    placeInspector();
  }

  function reveal() {
    if (mobile.matches) inspector.scrollIntoView({ block: "nearest" });
  }

  if (remotes.length || deepLink?.problem) {
    showSelection(deepLink);
    mobile.addEventListener("change", placeInspector);
    retired?.addEventListener("toggle", placeInspector);
    window.addEventListener("hashchange", () => {
      const match = endpointFromFragment(remotes, location.hash, publishedAt);
      if (!match?.problem && (match?.remote || defaultRemote) === selected) return;
      const focus = dialog.element.open || inspector.contains(document.activeElement);
      if (dialog.element.open) dialog.element.close();
      showSelection(match);
      if (focus && !element.hidden) {
        const button = !list.hidden && controls.get(selected?.index)?.button;
        (button || inspector.querySelector("h3")).focus();
      } else if (match) {
        reveal();
      }
    });
  } else {
    element.hidden = true;
  }

  return {
    element,
    revealLinkedEndpoint() {
      if (deepLink) reveal();
    },
    listRemotes(index) {
      shortlist = index;
      const listed = selected && entryFor(index, server.name, selected);
      if (listed) inspector.querySelector(".badges").firstElementChild.replaceWith(tierBadge(selected, listed.listedBy));
    },
  };
}

async function main() {
  initLanguage();
  skipToMain();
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
  const dnsKey = origin.registryDNSKey;
  const title = s.title || s.name;
  // The host's title says the tier too keep it where the host wrote one (og:url marks that).
  if (!document.querySelector('meta[property="og:url"]')) document.title = T.title(title);

  const judged = new Set(origin.remotes.map((r) => r.index));
  const others = s.remotes.map((r, i) => ({ ...r, i })).filter((r) => !judged.has(r.i));
  const registryURL = `${REGISTRY}/v0.1/servers/${encodeURIComponent(s.name)}/versions/${encodeURIComponent(s.version)}`;

  const dialog = createSnippetDialog(official.status);
  const endpoints = endpointBrowser(s, origin.remotes, dialog, shard.info.generatedAt);

  // replaceChildren would print a skipped (null) part as "null"; h() skips them, so wrap.
  root.replaceChildren(...h("div", {},
    h("h1", { text: title }),
    h("div", { class: "server-identity" },
      title !== s.name ? h("code", { text: s.name }) : null,
      dnsKey ? h("span", { class: "badge", text: T.registryDNSKey }) : null,
      dnsKey ? h("span", { class: "muted", text: T.registryDNSChecked(dnsKey.domain, formatTime(dnsKey.checkedAt)) }) : null,
      h("span", { class: "muted", text: T.registryStatus }),
      h("span", { class: `badge status-${official.status}`, text: official.status })),
    s.description ? h("p", { class: "description", text: s.description }) : null,
    h("details", { class: "registry-details" },
      h("summary", { text: T.registryDetails }),
      h("dl", { class: "props" },
        h("div", {}, h("dt", { text: T.version }), h("dd", {}, h("code", { text: s.version }))),
        official.updatedAt ? h("div", {}, h("dt", { text: T.registryStatus }), h("dd", { text: official.status + T.updated(formatTime(official.updatedAt)) })) : null,
        s.websiteUrl ? h("div", {}, h("dt", { text: T.website }), h("dd", {}, safeLink(s.websiteUrl))) : null,
        h("div", {}, h("dt", { text: T.serverJson }), h("dd", {}, h("a", { href: registryURL, rel: "noopener", text: T.inRegistry }))))),
    h("h2", { text: T.remotes(origin.remotes.length) }),
    endpoints.element,
    others.length
      ? h("details", { class: "other-transports" }, h("summary", { text: T.otherRemotes(others.length) }),
          h("p", { class: "muted", text: T.onlyStreamable }),
          h("ul", {}, others.map((r) => h("li", {}, h("code", { text: r.type }), " ", h("code", { class: "url", text: r.url })))))
      : null,
    reportLink(s.name),
  ).childNodes);
  root.removeAttribute("aria-live");
  root.after(dialog.element);
  endpoints.revealLinkedEndpoint();

  // The page does not wait for the shortlist: the organisation's icon, the badge and its reason are
  // added to the tier when it is of this publication. Only a first-party remote can be listed, so other pages do not
  // fetch it.
  if (!origin.remotes.some((r) => r.tier === "first-party")) return;
  endpoints.listRemotes(await loadShortlist(shard.info.generatedAt, fetchJSON));
}

main();
