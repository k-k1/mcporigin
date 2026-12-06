// The "add to your client" panel of one remote on a server page. The text of every snippet comes
// from snippets.js; this file only builds elements (never innerHTML) and handles the tabs, the copy
// button and the warning gate.
import { h, tierBadge, feedText } from "./common.js";
import { buildSnippets, PLACEHOLDER } from "./snippets.js";
import { strings } from "./i18n/index.js";

// Read on each use, so that the language is the page's at the time (and a test can switch it).
const S = () => strings().snippets;

/** announce puts a message in a polite live region. The region is emptied first so that copying
 * twice still announces twice. */
function announce(region, message) {
  region.textContent = "";
  setTimeout(() => {
    region.textContent = message;
  }, 50);
}

async function copyText(text, codeEl) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // No clipboard permission or an insecure context: select the text so Ctrl+C does it.
    const sel = window.getSelection();
    const range = document.createRange();
    range.selectNodeContents(codeEl);
    sel.removeAllRanges();
    sel.addRange(range);
    return false;
  }
}

function copyButton(snippet, redacted, codeEl, region) {
  const idle = redacted ? S().copyTemplate : S().copy;
  const btn = h("button", { type: "button", class: "copy", "aria-label": `${idle}: ${snippet.label}`, text: idle });
  btn.addEventListener("click", async () => {
    const ok = await copyText(snippet.text, codeEl);
    announce(region, ok ? S().copiedAnnounce(snippet.label) : S().copyFailedAnnounce);
    if (ok) {
      btn.textContent = S().copied;
      setTimeout(() => {
        btn.textContent = idle;
      }, 2000);
    }
  });
  return btn;
}

/** tabs builds a tablist with roving focus: Left/Right move and activate, Home/End jump. */
function tabs(idBase, snippets, redacted, region) {
  const list = h("div", { role: "tablist", class: "tabs", "aria-label": S().clientsLabel });
  const tabEls = [];
  const panels = [];
  snippets.forEach((sn, i) => {
    const tabId = `${idBase}-tab-${sn.id}`;
    const panelId = `${idBase}-panel-${sn.id}`;
    const tab = h("button", { type: "button", role: "tab", id: tabId, "aria-controls": panelId, text: sn.label });
    const code = sn.blocked ? null : h("code", { class: `lang-${sn.lang}`, text: sn.text });
    const panel = h("div", { role: "tabpanel", id: panelId, "aria-labelledby": tabId, class: "tabpanel", tabindex: "0" },
      sn.blocked ? h("p", { class: "note", text: `${S().blockedPrefix} ${sn.blocked}` }) : h("p", { class: "where", text: sn.where }),
      code ? h("pre", {}, code) : null,
      code ? copyButton(sn, redacted, code, region) : null);
    tabEls.push(tab);
    panels.push(panel);
    tab.addEventListener("click", () => select(i, false));
    tab.addEventListener("keydown", (e) => {
      const last = tabEls.length - 1;
      const to = { ArrowRight: i === last ? 0 : i + 1, ArrowLeft: i === 0 ? last : i - 1, Home: 0, End: last }[e.key];
      if (to === undefined) return;
      e.preventDefault();
      select(to, true);
    });
    list.append(tab);
  });
  function select(i, focus) {
    tabEls.forEach((t, j) => {
      t.setAttribute("aria-selected", String(j === i));
      t.tabIndex = j === i ? 0 : -1;
      panels[j].hidden = j !== i;
    });
    if (focus) tabEls[i].focus();
  }
  select(0, false);
  return [list, ...panels];
}

/** snippetPanel returns the panel for one remote of the named server. A warning remote shows its
 * reasons and a "show anyway" button first: its snippets are not in the page until it is pressed. */
export function snippetPanel(serverName, remote) {
  const built = buildSnippets(serverName, remote);
  const idBase = `snip-${remote.index}`;
  const region = h("p", { class: "sr-only", role: "status", "aria-live": "polite" });
  const body = h("div", { class: "snippet-body" });
  const root = h("section", { class: "snippets", "aria-label": `${S().heading}: ${remote.url}` },
    h("h3", { text: S().heading }),
    h("p", { class: "snippet-tier" }, tierBadge(remote), " ", h("span", { class: "muted", text: Object.hasOwn(S().tierLine, remote.tier) ? S().tierLine[remote.tier] : "" })),
    body, region);

  if (!built.usable) {
    body.append(h("p", { class: "note", text: S().unusableNote }));
    return root;
  }

  const show = () => {
    // replaceChildren would print a null part as "null": pass only real nodes.
    body.replaceChildren(...[
      built.redacted ? h("p", { class: "note redacted-note", text: S().redactedNote(PLACEHOLDER) }) : null,
      ...tabs(idBase, built.snippets, built.redacted, region),
      h("p", { class: "muted small", text: S().noCredentials }),
    ].filter(Boolean));
  };

  if (!built.confirm) {
    show();
    return root;
  }

  const unknown = built.gate === "unknown";
  root.classList.add("gated");
  const reasons = remote.reasons?.length ? h("ul", { class: "reasons" }, remote.reasons.map((r) => feedText("li", {}, r))) : null;
  const btn = h("button", { type: "button", class: "show-anyway", text: S().showAnyway });
  body.append(
    h("div", { class: "warning-box", role: "group", "aria-label": unknown ? S().unknownTitle : S().warningTitle },
      h("p", {}, h("strong", { text: unknown ? S().unknownTitle : S().warningTitle }), " ", unknown ? S().unknownBody : S().warningBody),
      reasons ? h("p", { class: "small", text: S().warningReasons }) : null,
      reasons,
      btn));
  btn.addEventListener("click", () => {
    show();
    body.querySelector('[role="tab"]')?.focus();
  });
  return root;
}
