// The language catalogues (site/assets/i18n) and what the scripts build from them. Run with
// `node --test tests/js/*.test.mjs`; no DOM is needed because a tiny stand-in for one is below.
import { test } from "node:test";
import assert from "node:assert/strict";
import { CATALOGUES, langOf, langOfPath, pathFor, strings } from "../../site/assets/i18n/index.js";
import { buildSnippets } from "../../site/assets/snippets.js";
import { readFileSync } from "node:fs";
import { authLabel, factsTable, formatBytes, remoteBlock, reportLink, serverHref, tierBadge, tierLabel, unconfirmedLabel, UNCONFIRMED_BY } from "../../site/assets/common.js";
import { createSnippetDialog } from "../../site/assets/snippet-panel.js";
import { liveText } from "../../site/assets/live.js";
import { preferredLang } from "../../site/assets/lang.js";

// ---- a stand-in for the DOM: enough for h(), which builds every element of the site ----------

class FakeNode {}
class FakeText extends FakeNode {
  constructor(text) {
    super();
    this.text = text;
  }
}
class FakeElement extends FakeNode {
  constructor(tag) {
    super();
    this.tag = tag;
    this.attrs = {};
    this.children = [];
    this.classList = { add: (c) => (this.className += ` ${c}`) };
    this.className = "";
  }
  set textContent(v) {
    this.children = [new FakeText(v)];
  }
  get textContent() {
    return this.children.map((c) => c instanceof FakeText ? c.text : c.textContent).join("");
  }
  get value() {
    return this.selectedValue || this.children[0]?.attrs.value;
  }
  set value(v) {
    this.selectedValue = v;
  }
  showModal() {
    this.open = true;
  }
  setAttribute(k, v) {
    this.attrs[k] = v;
  }
  addEventListener() {}
  replaceChildren(...nodes) {
    this.children = nodes;
  }
  append(...nodes) {
    this.children.push(...nodes);
  }
  querySelector(sel) {
    return this.find((e) => e.tag === sel.split(".")[0] && (!sel.includes(".") || e.className.split(" ").includes(sel.split(".")[1])));
  }
  insertBefore(node, ref) {
    this.children.splice(this.children.indexOf(ref), 0, node);
  }
  find(pred) {
    for (const c of this.children) {
      if (c instanceof FakeElement) {
        if (pred(c)) return c;
        const r = c.find(pred);
        if (r) return r;
      }
    }
    return null;
  }
}

function render(lang, build) {
  globalThis.Node = FakeNode;
  globalThis.document = {
    documentElement: { lang },
    createElement: (tag) => new FakeElement(tag),
    createTextNode: (text) => new FakeText(text),
  };
  try {
    return build();
  } finally {
    delete globalThis.document;
    delete globalThis.Node;
  }
}

/** shown lists everything a reader or a screen reader gets from a tree: its text, and the
 * attributes that carry words (title, aria-label) or addresses (href). */
function shown(node, out = { text: [], attrs: [], hrefs: [], code: [], langs: [] }) {
  if (node instanceof FakeText) out.text.push(node.text);
  else if (node instanceof FakeElement) {
    for (const [k, v] of Object.entries(node.attrs)) {
      if (k === "title" || k === "aria-label") out.attrs.push(v);
      if (k === "href") out.hrefs.push(v);
    }
    if (node.attrs.lang) out.langs.push(`${node.tag}:${node.attrs.lang}`);
    if (node.tag === "code") out.code.push(node.textContent);
    for (const c of node.children) shown(c, out);
  }
  return out;
}

// ---- the catalogues ---------------------------------------------------------------------------

/** flatten lists every key of a catalogue by its path; a function or a string is a leaf. */
function flatten(value, path = "", out = new Map()) {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    for (const [k, v] of Object.entries(value)) flatten(v, path ? `${path}.${k}` : k, out);
  } else {
    out.set(path, value);
  }
  return out;
}

test("the Japanese catalogue has exactly the keys of the English one", () => {
  const en = flatten(CATALOGUES.en);
  const ja = flatten(CATALOGUES.ja);
  assert.deepEqual([...ja.keys()].filter((k) => !en.has(k)), [], "keys only in ja");
  assert.deepEqual([...en.keys()].filter((k) => !ja.has(k)), [], "keys only in en");
  for (const [k, v] of en) {
    assert.equal(typeof ja.get(k), typeof v, `${k}: same kind of value in both`);
    if (typeof v === "function") assert.equal(ja.get(k).length, v.length, `${k}: same parameters`);
    if (Array.isArray(v)) assert.equal(ja.get(k).length, v.length, `${k}: same length`);
  }
});

// Entries that are the same in both languages on purpose: product names and feed vocabulary.
const SAME = new Set(["auth.oauth", "auth.oauthDetail", "authOptions.oauth", "server.title", "reading.http", "catalog.count", "catalog.whyCount", "shortlist.sources.tranco"]);

/** sample returns a leaf as text: a function is called with placeholders. */
function sample(key, v) {
  if (typeof v !== "function") return v;
  const args = key === "auth.oauthDetail" ? [["S256"]] : ["a", "b", "c", "d", "e"].slice(0, v.length);
  return v(...args);
}

test("no English string is left in the Japanese catalogue", () => {
  const en = flatten(CATALOGUES.en);
  const ja = flatten(CATALOGUES.ja);
  for (const [k, v] of en) {
    // `lang`, `locale` and `name` name the language; an empty `dataNote` is English saying nothing,
    // because the feed's own words (reasons, details) are already English.
    if (SAME.has(k) || ["lang", "locale", "name"].includes(k)) continue;
    assert.notDeepEqual(sample(k, ja.get(k)), sample(k, v), `${k} is the English text in ja`);
  }
  // Every Japanese label really is Japanese.
  for (const tier of Object.keys(CATALOGUES.en.tiers)) assert.match(CATALOGUES.ja.tiers[tier], /[\u3040-\u30ff\u4e00-\u9fff]/, tier);
});

test("the catalogue knows every tier, fact and auth kind the site uses", () => {
  for (const lang of Object.keys(CATALOGUES)) {
    const c = CATALOGUES[lang];
    assert.deepEqual(Object.keys(c.tiers), ["first-party", "third-party", "warning", "unconfirmed"], lang);
    assert.deepEqual(Object.keys(c.tierMeaning), Object.keys(c.tiers), lang);
    assert.deepEqual(Object.keys(c.facts), ["N", "H", "R", "O", "C", "L", "S"], lang);
    assert.deepEqual(Object.keys(c.authOptions), ["", "oauth", "none", "other", "unknown"], lang);
    assert.deepEqual(Object.keys(c.tierOptions), ["", ...Object.keys(c.tiers)], lang);
    assert.deepEqual(Object.keys(c.snippets.where), ["claude-desktop", "chatgpt", "claude-code", "vscode", "cursor", "codex", "antigravity", "other"], lang);
    // A tier's label is the same wherever it is shown.
    for (const t of Object.keys(c.tiers)) assert.equal(c.tierOptions[t].startsWith(c.tiers[t]), true, `${lang} ${t}`);
  }
});

test("language helpers", () => {
  assert.equal(langOf("ja-JP"), "ja");
  assert.equal(langOf("EN-gb"), "en");
  assert.equal(langOf("fr"), null);
  assert.equal(langOf(undefined), null);
  assert.equal(langOf("constructor"), null);
  assert.deepEqual(["/", "/server/", "/ja/", "/ja/facts/", "/ja"].map((p) => pathFor(p, "ja")), ["/ja/", "/ja/server/", "/ja/", "/ja/facts/", "/ja/"]);
  assert.deepEqual(["/", "/ja/", "/ja/server/", "/facts/", "/ja"].map((p) => pathFor(p, "en")), ["/", "/", "/server/", "/facts/", "/"]);
  assert.equal(langOfPath("/ja/docs/"), "ja");
  assert.equal(langOfPath("/jazz/"), "en");
  assert.equal(strings("fr"), CATALOGUES.en);
  assert.equal(preferredLang(["fr-FR", "ja-JP", "en"]), "ja");
  assert.equal(preferredLang(["fr"]), null);
  assert.equal(preferredLang(undefined), null);
});

// ---- what the scripts build -------------------------------------------------------------------

const remote = (over = {}) => ({
  index: 0,
  url: "https://mcp.example.com/mcp",
  urlUnchanged: true,
  tier: "first-party",
  relativeTo: { organisation: "example", name: "Example" },
  auth: { kind: "oauth", metadataValid: true, s256: true, registration: ["dcr"] },
  facts: { N: "pass", H: "pass", R: "pass", O: "pass", C: "pass", L: "pass", S: "pass" },
  readAt: "2026-12-05T15:10:08Z",
  reading: { status: 401 },
  reasons: [],
  ...over,
});

test("tier and auth labels come from the catalogue of the page's language", () => {
  for (const lang of ["en", "ja"]) {
    const c = CATALOGUES[lang];
    render(lang, () => {
      for (const t of Object.keys(c.tiers)) assert.equal(tierLabel(t), c.tiers[t], `${lang} ${t}`);
      assert.equal(tierLabel("mystery"), "mystery");
      assert.equal(authLabel({ kind: "none" }), c.auth.none);
      assert.equal(authLabel({ kind: "other" }), c.auth.other);
      assert.equal(authLabel(undefined), c.auth.unknown);
      assert.equal(authLabel({ kind: "oauth", metadataValid: false }), c.auth.oauthNoMetadata);
      assert.equal(authLabel({ kind: "oauth", metadataValid: true }), c.auth.oauth);
      assert.equal(authLabel({ kind: "oauth", metadataValid: true, s256: true, registration: ["dcr", "cimd"] }), c.auth.oauthDetail(["S256", "DCR", "CIMD"]));
    });
  }
});

test("a remote rendered in Japanese says nothing in English, and keeps the feed's values", () => {
  const en = render("en", () => shown(remoteBlock(remote({ tier: "warning", relativeTo: undefined, reasons: ["r"] }), { open: true })));
  const ja = render("ja", () => shown(remoteBlock(remote({ tier: "warning", relativeTo: undefined, reasons: ["r"] }), { open: true })));
  const enText = en.text.join("|");
  const jaText = ja.text.join("|");
  const labels = [CATALOGUES.en.tiers.warning, CATALOGUES.en.auth.oauth, CATALOGUES.en.reading.read, CATALOGUES.en.why.summary];
  for (const l of labels) assert.ok(enText.includes(l), `en shows ${l}`);
  // The English fact names and meanings are nowhere on the Japanese page, in text or in attributes.
  const jaAll = [...ja.text, ...ja.attrs].join("|");
  for (const [letter, { name, meaning }] of Object.entries(CATALOGUES.en.facts)) {
    assert.ok(!jaAll.includes(name), `ja leaks the English name of ${letter}: ${name}`);
    assert.ok(!jaAll.includes(meaning), `ja leaks the English meaning of ${letter}`);
  }
  for (const w of ["Warning", "Third-party", "Not read yet", "Why it is not", "Values and detail", "Result", "Fact"]) assert.ok(!jaAll.includes(w), `ja leaks "${w}"`);
  assert.ok(jaText.includes(CATALOGUES.ja.tiers.warning));
  // Feed values (the results) are shown as they are in both languages.
  assert.equal(jaText.split("pass").length, enText.split("pass").length, "the results are the feed's words in both");
  // The URL the remote stands for is data, not text to translate.
  assert.ok(ja.text.includes("https://mcp.example.com/mcp") && en.text.includes("https://mcp.example.com/mcp"));
});

test("links of a page stay in its language", () => {
  const en = render("en", () => shown(factsTable(remote().facts)));
  const ja = render("ja", () => shown(factsTable(remote().facts)));
  assert.deepEqual(en.hrefs, ["N", "H", "R", "O", "C", "L", "S"].map((l) => `/facts/#${l}`));
  assert.deepEqual(ja.hrefs, ["N", "H", "R", "O", "C", "L", "S"].map((l) => `/ja/facts/#${l}`));
  assert.equal(render("en", () => serverHref("com.notion/mcp")), "/server/?name=com.notion%2Fmcp");
  assert.equal(render("ja", () => serverHref("com.notion/mcp")), "/ja/server/?name=com.notion%2Fmcp");
});

test("the snippet panel is translated, and what it copies is byte-identical", () => {
  const panel = (lang, r) => render(lang, () => {
    const dialog = createSnippetDialog("active");
    dialog.open(null, "com.example/my-mcp", r, "My MCP");
    return shown(dialog.element);
  });
  const cases = [remote(), remote({ url: "https://h.example:8443/mcp" }), remote({ url: "https://h.example/$HOME/mcp" })];
  for (const r of cases) {
    const en = render("en", () => buildSnippets("com.example/my-mcp", r));
    const ja = render("ja", () => buildSnippets("com.example/my-mcp", r));
    assert.deepEqual(ja.snippets.map((s) => [s.id, s.lang, s.text, s.href]), en.snippets.map((s) => [s.id, s.lang, s.text, s.href]), r.url);
    assert.deepEqual(ja.snippets.map((s) => s.blocked === null), en.snippets.map((s) => s.blocked === null), "the same clients are blocked");
    for (const [i, s] of ja.snippets.entries()) {
      assert.notEqual(s.where, en.snippets[i].where, `${s.id} where`);
      if (s.blocked) assert.notEqual(s.blocked, en.snippets[i].blocked, `${s.id} blocked`);
    }
    assert.deepEqual(panel("ja", r).code, panel("en", r).code, r.url);
  }
  const ja = panel("ja", remote());
  const text = [...ja.text, ...ja.attrs].join("|");
  for (const w of ["Add this server", "Copy", "Client", "Snippets hold only", "placeholder"]) assert.ok(!text.includes(w), `ja leaks "${w}"`);
  assert.ok(text.includes(CATALOGUES.ja.snippets.clientsLabel));
});

test("the setup dialog only opens and creates client actions for eligible endpoints", () => {
  for (const lang of ["en", "ja"]) {
    render(lang, () => {
      const server = "com.example/my-mcp";
      const open = (status, r) => {
        const dialog = createSnippetDialog(status);
        dialog.open(null, server, r, "My MCP");
        return dialog.element;
      };
      assert.equal(open("active", remote()).open, true);
      const unavailable = [remote({ tier: "warning" }), remote({ tier: "unconfirmed", url: "https://h.example/?tools=…" }),
        remote({ tier: "third-party" }), remote({ url: "https://h.example/?tools=…" }),
        remote({ url: "https://h.example/{tenant}" }), remote({ urlUnchanged: undefined })];
      const blocked = [open("deprecated", remote()), ...unavailable.map((r) => open("active", r))];
      for (const dialog of blocked) {
        assert.ok(!dialog.open);
        assert.equal(dialog.querySelector("select"), null);
        assert.deepEqual(shown(dialog).hrefs, []);
      }
    });
  }
});

test("the sizes and counts on the docs page follow the language, with the same numbers", () => {
  const info = { servers: 12345, pages: 124, catalog: [{ bytes: 2048 }, { bytes: 1024 * 1024 }], notableParts: [{ bytes: 1024, remotes: 7, servers: 6 }, { bytes: 3072, remotes: 70, servers: 60 }] };
  const en = liveText(info, CATALOGUES.en);
  const ja = liveText(info, CATALOGUES.ja);
  assert.deepEqual(Object.keys(ja), Object.keys(en));
  for (const k of Object.keys(en)) {
    assert.notEqual(ja[k], en[k]);
    const figures = (t) => t.match(/[\d.,]+ ?[KM]iB|\d[\d,]*/g).sort();
    assert.deepEqual(figures(ja[k]), figures(en[k]), `${k}: the same figures`);
  }
  assert.equal(formatBytes(2048), "2 KiB");
});

test("a fact's value labels are translated, and the feed's own prose is marked as English", () => {
  const facts = {
    host: { result: "pass", host: "mcp.example.com", namespaceDomain: "example.com", detail: "mcp.example.com is within example.com" },
    issuer: { result: "fail", issuerDomain: "other.example", unheardOf: "x", detail: "token issuer: other.example" },
  };
  const ja = render("ja", () => shown(factsTable(facts)));
  const en = render("en", () => shown(factsTable(facts)));
  const jaText = ja.text.join("|");
  for (const [key, label] of Object.entries(CATALOGUES.ja.factValues)) assert.notEqual(label, CATALOGUES.en.factValues[key], key);
  assert.ok(jaText.includes(CATALOGUES.ja.factValues.namespaceDomain) && jaText.includes(CATALOGUES.ja.factValues.issuerDomain));
  assert.ok(!jaText.includes("namespace domain") && !jaText.includes("issuer domain"), "no English value label in ja");
  assert.ok(jaText.includes("unheard of"), "an unknown key still shows, as words");
  assert.ok(en.text.join("|").includes("namespace domain"));
  assert.equal(ja.langs.filter((l) => l === "div:en").length, 2, "each detail is marked lang=en");
  // The remote's reasons in the why block are feed text.
  const r = remote({ tier: "warning", reasons: ["a reason"] });
  assert.ok(render("ja", () => shown(remoteBlock(r, { open: true }))).langs.includes("li:en"));
});

// ---- why a remote is unconfirmed (SPEC.md, Tiers) ---------------------------------------------

// The schema's list is the contract: the scripts' list, both catalogues and the filter's options
// follow it, in its order.
const SCHEMA_WHYS = JSON.parse(readFileSync(new URL("../../schema/feed.schema.json", import.meta.url), "utf8")).$defs.unconfirmedBy.enum;

test("the catalogues and the scripts know exactly the schema's unconfirmedBy values", () => {
  assert.equal(SCHEMA_WHYS.length, 6);
  assert.deepEqual(UNCONFIRMED_BY, SCHEMA_WHYS);
  for (const lang of Object.keys(CATALOGUES)) {
    const c = CATALOGUES[lang];
    assert.deepEqual(Object.keys(c.unconfirmedBy), SCHEMA_WHYS, lang);
    assert.deepEqual(Object.keys(c.whyOptions), ["", ...SCHEMA_WHYS], lang);
    for (const v of SCHEMA_WHYS) {
      assert.deepEqual(Object.keys(c.unconfirmedBy[v]), ["label", "meaning"], `${lang} ${v}`);
      assert.equal(c.whyOptions[v], c.unconfirmedBy[v].label, `${lang} ${v}: the filter says what the badge says`);
    }
  }
  for (const v of SCHEMA_WHYS) {
    assert.notEqual(CATALOGUES.ja.unconfirmedBy[v].label, CATALOGUES.en.unconfirmedBy[v].label, v);
    assert.match(CATALOGUES.ja.unconfirmedBy[v].label + CATALOGUES.ja.unconfirmedBy[v].meaning, /[\u3040-\u30ff\u4e00-\u9fff]/, v);
  }
});

test("an unconfirmed remote says why, in the page's language, and nothing else does", () => {
  const unconfirmed = (by) => remote({ tier: "unconfirmed", relativeTo: undefined, unconfirmedBy: by });
  for (const lang of ["en", "ja"]) {
    const c = CATALOGUES[lang];
    for (const v of SCHEMA_WHYS) {
      const badge = render(lang, () => shown(tierBadge(unconfirmed(v))));
      assert.ok(badge.text.includes(c.unconfirmedBy[v].label), `${lang} ${v}: the badge names the reason`);
      assert.deepEqual(badge.attrs, [c.unconfirmedBy[v].meaning], `${lang} ${v}: its meaning is the tooltip`);
      const block = render(lang, () => shown(remoteBlock(unconfirmed(v), { open: true })));
      assert.ok(block.text.includes(c.why.unconfirmedBy), `${lang} ${v}: the why block has its heading`);
      assert.ok(block.text.some((t) => t.includes(c.unconfirmedBy[v].meaning)), `${lang} ${v}: and the sentence`);
    }
    // Another tier shows no reason, even if the data had one.
    const other = render(lang, () => shown(tierBadge(remote({ tier: "warning", relativeTo: undefined, unconfirmedBy: "not-read" }))));
    assert.deepEqual(other.text, [c.tiers.warning], lang);
    assert.ok(!render(lang, () => shown(remoteBlock(remote({ tier: "warning", relativeTo: undefined }), { open: true }))).text.includes(c.why.unconfirmedBy));
    // An unconfirmed remote from a feed without the field (or with a newer value) still renders.
    assert.deepEqual(render(lang, () => shown(tierBadge(unconfirmed(undefined)))).text, [c.tiers.unconfirmed], lang);
    assert.ok(render(lang, () => shown(tierBadge(unconfirmed("something-new")))).text.includes("something-new"), lang);
    assert.equal(render(lang, () => unconfirmedLabel("something-new")), "something-new");
  }
  // Nothing English is left on the Japanese page.
  const ja = render("ja", () => shown(remoteBlock(unconfirmed("github-namespace"), { open: true })));
  const all = [...ja.text, ...ja.attrs].join("|");
  for (const w of ["GitHub account namespace", "Why it is unconfirmed", "proves which GitHub account"]) assert.ok(!all.includes(w), `ja leaks "${w}"`);
});

// ---- the report link --------------------------------------------------------------------------

test("the report link reads in the page's language and fills only what the feed publishes", () => {
  const r = remote({ url: "https://h.example/mcp?token=…" });
  for (const lang of ["en", "ja"]) {
    const t = CATALOGUES[lang].report;
    for (const [target, ending] of [[r, t.ofEndpoint], [null, t.ofServer]]) {
      const link = render(lang, () => shown(reportLink("com.example/mcp", target)));
      assert.deepEqual(link.text, [t.link, ending], lang);
      const query = new URL(link.hrefs[0]).searchParams;
      assert.equal(query.get("server-name"), "`com.example/mcp`");
      assert.equal(query.get("remote-url"), target ? "`https://h.example/mcp?token=…`" : null);
    }
  }
});

// ---- the check box's "not found" -------------------------------------------------------------

test("the lookup's 404 messages read in Japanese on a Japanese page", () => {
  // The messages are the Function's own; read them from its source so a new or reworded one fails here.
  const source = readFileSync(new URL("../../functions/_lib/lookup.js", import.meta.url), "utf8");
  const messages = [...source.matchAll(/LookupError\(404, "([^"]+)"\)/g)].map((m) => m[1]);
  assert.equal(messages.length, 2, "the Function's 404 messages");
  for (const m of messages) {
    const ja = CATALOGUES.ja.check.notFound(m);
    assert.ok(!ja.includes(m), `ja shows the English "${m}"`);
    assert.match(ja, /^[^A-Za-z]*[぀-ヿ一-鿿]/, m);
  }
  // Anything else is shown as it came.
  assert.ok(CATALOGUES.ja.check.notFound("something new").startsWith("something new"));
});
