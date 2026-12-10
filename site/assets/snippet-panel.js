// One client setup dialog per server page. Its body is rebuilt for the selected endpoint on open.
import { h, tierBadge } from "./common.js";
import { buildSnippets, canSetUpClient } from "./snippets.js";
import { strings } from "./i18n/index.js";

// Read on each use so the UI follows the page language.
const S = () => strings().snippets;
const CLIENT_KEY = "mcporigin.setup-client";

function preferredClient() {
  try {
    return localStorage.getItem(CLIENT_KEY);
  } catch {
    return null;
  }
}

function saveClient(id) {
  try {
    localStorage.setItem(CLIENT_KEY, id);
  } catch {}
}

function copyButton(snippet, code, region) {
  const idle = snippet.lang === "text" ? S().copyURL : S().copy;
  const btn = h("button", { type: "button", class: "copy", text: idle });
  btn.addEventListener("click", async () => {
    region.textContent = "";
    try {
      await navigator.clipboard.writeText(snippet.text);
      region.textContent = S().copiedAnnounce(snippet.label);
      btn.textContent = S().copied;
      setTimeout(() => { btn.textContent = idle; }, 2000);
    } catch {
      const selection = window.getSelection();
      const range = document.createRange();
      range.selectNodeContents(code);
      selection.removeAllRanges();
      selection.addRange(range);
      region.textContent = S().copyFailedAnnounce;
    }
  });
  return btn;
}

function clientView(snippet, address) {
  if (snippet.blocked) return h("p", { class: "note", text: `${S().blockedPrefix} ${snippet.blocked}` });

  const region = h("p", { class: "sr-only", role: "status" });
  // The endpoint is already visible above the picker. Show a separate copyable block only
  // when the client needs a different value (a config snippet or escaped URL).
  const separate = snippet.lang !== "text" || snippet.text !== address.textContent;
  const code = separate ? h("code", { text: snippet.text }) : address;
  const link = snippet.href ? h("a", {
    class: "setup-link", href: snippet.href, target: "_blank", rel: "noopener noreferrer", text: snippet.linkLabel,
  }) : null;
  return h("div", { class: "setup-client" },
    h("p", { class: "where", text: snippet.where }),
    separate ? h("pre", {}, code) : null,
    h("div", { class: "setup-actions" }, link, copyButton(snippet, code, region)),
    snippet.lang !== "text" ? h("p", { class: "muted small", text: S().noCredentials }) : null,
    region);
}

function setupPicker(snippets, address, preferred, picked) {
  const select = h("select", {}, snippets.map((s) => h("option", { value: s.id, text: s.label })));
  const panel = h("div");
  const show = () => {
    const client = snippets.find((s) => s.id === select.value);
    panel.replaceChildren(clientView(client, address));
  };
  if (snippets.some((s) => s.id === preferred)) select.value = preferred;
  show();
  select.addEventListener("change", () => {
    picked(select.value);
    show();
  });
  return h("div", {},
    h("label", { class: "field setup-field" }, S().clientsLabel, select), panel);
}

export function createSnippetDialog(status) {
  let opener;
  let preferred = preferredClient();
  const title = h("h2", { id: "client-setup-title" });
  const address = h("code", { class: "url setup-url" });
  const tier = h("p", { class: "snippet-tier" });
  const body = h("div");
  const close = h("button", { type: "button", autofocus: true, text: S().close, onclick: () => element.close() });
  const element = h("dialog", { class: "snippets", "aria-labelledby": "client-setup-title",
    onclose: () => { if (opener?.isConnected) opener.focus(); } },
    h("div", { class: "setup-heading" }, title, close), address, tier, body);

  const canOpen = (serverName, remote) => canSetUpClient(status, serverName, remote);

  // listedBy is the remote's shortlist entry's reason, if any: it gives the organisation's name its
  // icon under the same condition as on the page (orgIcon), without the badge.
  function open(button, serverName, remote, endpointTitle, configName, listedBy = null) {
    if (!canOpen(serverName, remote)) return;
    opener = button;
    title.textContent = S().dialogHeading(endpointTitle);
    address.textContent = remote.url;
    tier.replaceChildren(tierBadge(remote, listedBy, { listed: false }));

    const { snippets } = buildSnippets(serverName, remote, undefined, { displayName: endpointTitle, configName });
    body.replaceChildren(setupPicker(snippets, address, preferred, (id) => {
      preferred = id;
      saveClient(id);
    }));

    element.showModal();
  }

  return { element, canOpen, open };
}
