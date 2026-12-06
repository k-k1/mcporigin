// The language switch and the suggestion banner, on every page. The page's own language is
// <html lang> and its text is static or built from i18n/<lang>.js; this file only
//   - keeps the header's switch pointing at the same page in the other language, with the same
//     query and fragment (the catalog's filters, a server's name, a section's anchor), so that
//     switching never loses where you were, and
//   - suggests the language the browser prefers when it is not the page's. It never redirects, so a
//     shared link opens as it was shared; a dismissed suggestion is remembered in localStorage
//     (no cookie, nothing sent to a server), and following the switch counts as an answer too.
import { h } from "./common.js";
import { CATALOGUES, LANGS, langOf, langOfPath, pageLang, pathFor } from "./i18n/index.js";

const STORE_KEY = "mcporigin.lang-banner";

// Storage may be missing, blocked, or readable but not writable: every use is guarded, and a
// failure only means the suggestion shows again on the next visit.
function remembered() {
  try {
    return globalThis.localStorage?.getItem(STORE_KEY) === "dismissed";
  } catch {
    return false;
  }
}

function remember() {
  try {
    globalThis.localStorage?.setItem(STORE_KEY, "dismissed");
  } catch {}
}

/** preferredLang is the first of the browser's languages that the site has, or null. */
export function preferredLang(languages) {
  for (const tag of languages || []) {
    const l = langOf(tag);
    if (l) return l;
  }
  return null;
}

// Where each language's version of this page is: the fixed path the header's static switch link
// carries (so that nothing in the current address can lead off the site), plus the current query
// and fragment. Until the switch is found, the path is derived from the current one.
const targets = {};

function otherAddress(lang) {
  return (targets[lang] ?? pathFor(location.pathname, lang)) + location.search + location.hash;
}

const links = [];

/** refreshSwitch points the switch and the banner at the current address. Pages that rewrite
 * their query (the catalog) call it afterwards. */
export function refreshSwitch() {
  for (const { el, lang } of links) el.setAttribute("href", otherAddress(lang));
}

function track(el, lang) {
  links.push({ el, lang });
  // The address can change under the link (a fragment, a filter) and a link is also used by its
  // context menu and by middle clicks: bring it up to date whenever it is about to be used.
  for (const ev of ["pointerenter", "focus", "click", "auxclick", "contextmenu"]) el.addEventListener(ev, refreshSwitch);
}

function banner(lang) {
  const t = CATALOGUES[lang];
  const link = h("a", { href: otherAddress(lang), hreflang: lang, lang, text: t.banner.link });
  track(link, lang);
  link.addEventListener("click", remember); // following it is an answer too
  const close = h("button", { type: "button", class: "lang-banner-close", lang, "aria-label": t.banner.dismiss, text: "×" });
  const box = h("aside", { class: "lang-banner", lang, "aria-label": t.switchLabel }, h("p", {}, t.banner.text, " ", link), close);
  close.addEventListener("click", () => {
    box.remove();
    remember();
  });
  return box;
}

/** initLanguage wires the switch and, when the browser prefers the other language, shows the
 * suggestion once. */
export function initLanguage() {
  const here = pageLang();
  const sw = document.querySelector("a.lang-switch");
  if (sw) {
    const lang = LANGS.find((l) => l !== here);
    targets[lang] = new URL(sw.getAttribute("href"), location.href).pathname;
    track(sw, lang);
    refreshSwitch();
    sw.addEventListener("click", remember);
  }
  window.addEventListener("hashchange", refreshSwitch);

  // The page's address decides its language as much as <html lang> does: they must agree.
  if (langOfPath(location.pathname) !== here) return;
  const want = preferredLang(navigator.languages?.length ? navigator.languages : [navigator.language]);
  if (!want || want === here || remembered()) return;
  document.querySelector("header.site")?.before(banner(want));
}
