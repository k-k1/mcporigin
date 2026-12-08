// One client setup dialog per server page. Its body is rebuilt for the selected endpoint on open.
import { h, tierBadge, feedText } from "./common.js";
import { buildSnippets, PLACEHOLDER } from "./snippets.js";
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

function copyButton(snippet, template, code, region) {
  const idle = template ? S().copyTemplate : snippet.lang === "text" ? S().copyURL : S().copy;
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

function clientView(snippet, template, address) {
  if (snippet.blocked) return h("p", { class: "note", text: `${S().blockedPrefix} ${snippet.blocked}` });

  const region = h("p", { class: "sr-only", role: "status" });
  // The endpoint is already visible above the picker. Show a separate copyable block only
  // when the client needs a different value (a config snippet, escaped URL or template).
  const separate = snippet.lang !== "text" || snippet.text !== address.textContent;
  const code = separate ? h("code", { text: snippet.text }) : address;
  const link = snippet.href ? h("a", {
    class: "setup-link", href: snippet.href, target: "_blank", rel: "noopener noreferrer", text: snippet.linkLabel,
  }) : null;
  return h("div", { class: "setup-client" },
    h("p", { class: "where", text: snippet.where }),
    separate ? h("pre", {}, code) : null,
    h("div", { class: "setup-actions" }, link, copyButton(snippet, template, code, region)),
    snippet.lang !== "text" ? h("p", { class: "muted small", text: S().noCredentials }) : null,
    region);
}

function setupPicker(built, address, preferred, picked) {
  const select = h("select", {}, built.snippets.map((s) => h("option", { value: s.id, text: s.label })));
  const panel = h("div");
  const variables = [...built.variables].map(([name, placeholder]) => `${placeholder} ({${name}})`).join(", ");
  const show = () => {
    const client = built.snippets.find((s) => s.id === select.value);
    panel.replaceChildren(clientView(client, built.redacted || Boolean(variables), address));
  };
  if (built.snippets.some((s) => s.id === preferred)) select.value = preferred;
  show();
  select.addEventListener("change", () => {
    picked(select.value);
    show();
  });
  return h("div", {},
    built.redacted ? h("p", { class: "note", text: S().redactedNote(PLACEHOLDER) }) : null,
    variables ? h("p", { class: "note", text: S().variableNote(variables) }) : null,
    h("label", { class: "field setup-field" }, S().clientsLabel, select), panel);
}

function warningGate(remote, gate, show) {
  const unknown = gate === "unknown";
  const title = unknown ? S().unknownTitle : S().warningTitle;
  const reasons = remote.reasons?.length ? h("ul", { class: "reasons" }, remote.reasons.map((r) => feedText("li", {}, r))) : null;
  return h("div", { class: "warning-box", role: "group", "aria-label": title },
    h("p", {}, h("strong", { text: title }), " ", unknown ? S().unknownBody : S().warningBody),
    reasons ? h("p", { class: "small", text: S().warningReasons }) : null,
    reasons, h("button", { type: "button", text: S().showAnyway, onclick: show }));
}

export function createSnippetDialog() {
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

  // listedBy is the remote's shortlist entry's reason, if any: it gives the organisation's name its
  // icon under the same condition as on the page (orgIcon), without the badge.
  function open(button, serverName, remote, endpointTitle, configName, listedBy = null) {
    opener = button;
    title.textContent = S().dialogHeading(endpointTitle);
    address.textContent = remote.url;
    const lines = S().tierLine;
    tier.replaceChildren(tierBadge(remote, listedBy, { listed: false }));
    if (Object.hasOwn(lines, remote.tier)) tier.append(" ", h("span", { class: "muted", text: lines[remote.tier] }));

    const built = buildSnippets(serverName, remote, undefined, { displayName: endpointTitle, configName });
    const show = () => {
      body.replaceChildren(setupPicker(built, address, preferred, (id) => {
        preferred = id;
        saveClient(id);
      }));
    };
    if (!built.usable) body.replaceChildren(h("p", { class: "note", text: S().unusableNote }));
    else if (built.confirm) body.replaceChildren(warningGate(remote, built.gate, () => {
      show();
      body.querySelector("select").focus();
    }));
    else show();

    element.showModal();
  }

  return { element, open };
}
