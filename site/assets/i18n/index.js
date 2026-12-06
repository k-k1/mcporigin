// The catalogues and the page's language. No DOM is touched at import time, so the pure modules
// (snippets.js, lookup.js) and their node tests can use this too.
import en from "./en.js";
import ja from "./ja.js";

export const CATALOGUES = { en, ja };
export const LANGS = Object.keys(CATALOGUES);
export const DEFAULT_LANG = "en";

/** langOf maps a language tag ("ja", "ja-JP", "EN-gb") to a supported language, or null. */
export function langOf(tag) {
  const primary = String(tag ?? "").toLowerCase().split("-")[0];
  return Object.hasOwn(CATALOGUES, primary) ? primary : null;
}

/** pageLang is the language of the page, from <html lang>; English where there is no page or the
 * language is not one of ours. */
export function pageLang() {
  return langOf(globalThis.document?.documentElement?.lang) || DEFAULT_LANG;
}

/** strings returns the catalogue of a language (the page's by default). */
export function strings(lang = pageLang()) {
  return CATALOGUES[langOf(lang) || DEFAULT_LANG];
}

/** pathFor maps a path of the site to its address in a language: English is at the root, the
 * others under /<lang>/. */
export function pathFor(path, lang) {
  const bare = path.replace(/^\/ja(?=\/|$)/, "") || "/";
  return lang === DEFAULT_LANG ? bare : `/${lang}${bare === "/" ? "/" : bare}`;
}

/** langOfPath says which language a path of the site is in. */
export function langOfPath(path) {
  return /^\/ja(\/|$)/.test(path) ? "ja" : DEFAULT_LANG;
}
