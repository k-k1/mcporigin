// initLanguage (site/assets/lang.js) against a stand-in page: storage that refuses, addresses that
// change under the switch, and the banner's own link.
import { test } from "node:test";
import assert from "node:assert/strict";

class Node0 {}
class Text extends Node0 {
  constructor(t) {
    super();
    this.text = t;
  }
}
class El extends Node0 {
  constructor(tag) {
    super();
    this.tag = tag;
    this.attrs = {};
    this.children = [];
    this.listeners = {};
    this.parent = null;
    this.className = "";
  }
  set textContent(v) {
    this.children = [new Text(v)];
  }
  setAttribute(k, v) {
    this.attrs[k] = String(v);
  }
  getAttribute(k) {
    return this.attrs[k] ?? null;
  }
  addEventListener(ev, f) {
    (this.listeners[ev] ||= []).push(f);
  }
  fire(ev) {
    for (const f of this.listeners[ev] || []) f({});
  }
  append(...n) {
    for (const c of n) {
      if (c instanceof El) c.parent = this;
      this.children.push(c);
    }
  }
  remove() {
    this.parent.children = this.parent.children.filter((c) => c !== this);
    this.parent = null;
  }
  before(node) {
    node.parent = this.parent;
    this.parent.children.splice(this.parent.children.indexOf(this), 0, node);
  }
}

const walk = (n, f) => {
  if (n instanceof El) {
    f(n);
    n.children.forEach((c) => walk(c, f));
  }
};

/** setup builds the page: <html lang>, a header with the static switch link, and the globals. */
async function setup({ lang, path, search = "", hash = "", languages, storage }) {
  const body = new El("body");
  const header = new El("header");
  header.attrs.class = "site";
  const sw = new El("a");
  sw.attrs = { class: "lang-switch", href: lang === "en" ? "/ja/facts/" : "/facts/" };
  header.append(sw);
  body.append(header);
  const doc = {
    documentElement: { lang },
    createElement: (t) => new El(t),
    createTextNode: (t) => new Text(t),
    querySelector: (sel) => {
      let found = null;
      walk(body, (e) => {
        if (found) return;
        if (sel === "a.lang-switch" && e.tag === "a" && e.attrs.class === "lang-switch") found = e;
        if (sel === "header.site" && e.tag === "header") found = e;
      });
      return found;
    },
  };
  Object.assign(globalThis, {
    Node: Node0,
    document: doc,
    location: { pathname: path, search, hash, href: "https://mcporigin.dev" + path },
    window: { addEventListener() {} },
    localStorage: storage,
  });
  Object.defineProperty(globalThis, "navigator", { value: { languages, language: languages[0] }, configurable: true });
  const lang_js = await import("../../site/assets/lang.js?" + Math.random());
  return { body, sw, lang_js, banner: () => { let b = null; walk(body, (e) => { if (e.className === "lang-banner") b = e; }); return b; } };
}

const memory = () => {
  const m = new Map();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, v), m };
};
const refusing = (where) => ({
  getItem() {
    if (where.includes("get")) throw new DOMException("denied", "SecurityError");
    return null;
  },
  setItem() {
    if (where.includes("set")) throw new DOMException("quota", "QuotaExceededError");
  },
});
const find = (root, cls) => { let r = null; walk(root, (e) => { if (e !== root && (e.tag === cls || (e.className || e.attrs.class || "").split(" ").includes(cls))) r ||= e; }); return r; };

test("a browser that prefers Japanese gets the banner; dismissing works when storage refuses writes", async () => {
  const p = await setup({ lang: "en", path: "/facts/", languages: ["ja-JP"], storage: refusing(["set"]) });
  p.lang_js.initLanguage();
  const box = p.banner();
  assert.ok(box, "banner shown");
  find(box, "lang-banner-close").fire("click"); // must not throw
  assert.equal(p.banner(), null, "closed on the spot although nothing could be saved");
});

test("storage that refuses reads does not stop the page's own initialisation", async () => {
  const p = await setup({ lang: "en", path: "/facts/", languages: ["ja"], storage: refusing(["get", "set"]) });
  assert.doesNotThrow(() => p.lang_js.initLanguage());
  assert.ok(p.banner(), "with nothing remembered, the suggestion shows");
  const gone = await setup({ lang: "en", path: "/facts/", languages: ["ja"], storage: undefined });
  assert.doesNotThrow(() => gone.lang_js.initLanguage());
});

test("following the banner's link is an answer, like using the header's switch", async () => {
  for (const pick of ["banner", "switch"]) {
    const storage = memory();
    const p = await setup({ lang: "en", path: "/facts/", languages: ["ja"], storage });
    p.lang_js.initLanguage();
    (pick === "banner" ? find(p.banner(), "a") : p.sw).fire("click");
    assert.equal(storage.m.get("mcporigin.lang-banner"), "dismissed", pick);
    const again = await setup({ lang: "en", path: "/facts/", languages: ["ja"], storage });
    again.lang_js.initLanguage();
    assert.equal(again.banner(), null, `${pick}: no banner after coming back`);
  }
});

test("no banner when the browser's language is the page's, or none is ours", async () => {
  for (const [lang, languages] of [["en", ["en-US"]], ["ja", ["ja"]], ["en", ["fr"]], ["ja", ["fr", "en"]]]) {
    const p = await setup({ lang, path: lang === "ja" ? "/ja/facts/" : "/facts/", languages, storage: memory() });
    p.lang_js.initLanguage();
    assert.equal(p.banner() !== null, lang === "ja" && languages[1] === "en", `${lang} ${languages}`);
  }
});

test("the switch goes to the fixed page of the other language, whatever the current path looks like", async () => {
  const p = await setup({ lang: "en", path: "//evil.example/x", search: "?a=1", hash: "#H", languages: ["en"], storage: memory() });
  p.lang_js.initLanguage();
  assert.equal(p.sw.getAttribute("href"), "/ja/facts/?a=1#H");
  const b = await setup({ lang: "en", path: "/facts/", languages: ["ja"], storage: memory() });
  b.lang_js.initLanguage();
  assert.equal(find(b.banner(), "a").getAttribute("href"), "/ja/facts/");
});

test("a link follows an address rewritten without a hashchange (the check box's clean-up)", async () => {
  const p = await setup({ lang: "en", path: "/", search: "?check=com.notion%2Fmcp", hash: "#check=https://h.example/?token=abc", languages: ["en"], storage: memory() });
  p.sw.attrs.href = "/ja/";
  p.lang_js.initLanguage();
  assert.ok(p.sw.getAttribute("href").includes("token=abc"), "starts with the input's address");
  globalThis.location.search = "";
  globalThis.location.hash = ""; // history.replaceState: no event
  p.lang_js.refreshSwitch();
  assert.equal(p.sw.getAttribute("href"), "/ja/");
});
