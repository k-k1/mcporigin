// The shortlist on the site (site/assets/shortlist.js): combined only with its own publication,
// its reason only on a first-party remote it matches, its order, the default view, and nothing at
// all when a publication has none.
import { test } from "node:test";
import assert from "node:assert/strict";
import { appliesTo, entryFor, indexShortlist, loadShortlist, orderMatches } from "../../site/assets/shortlist.js";
import { shortlistView } from "../../site/assets/filters.js";
import { listedBadge, listedReason, tierBadge } from "../../site/assets/common.js";
import { CATALOGUES } from "../../site/assets/i18n/index.js";

const AT = "2026-12-07T00:00:00Z";
const OLD = "2026-12-06T00:00:00Z";

const prominent = { prominence: { source: "tranco", domain: "example.com", top: 10000 } };
const URL_DOMAIN = "https://mcp.example.com/mcp";
const URL_ORG = "https://mcp.notion.com/mcp";
const byDomain = (over = {}) => ({ index: 0, url: URL_DOMAIN, tier: "first-party", relativeTo: { domain: "example.com" }, ...over });
const byOrg = (over = {}) => ({ index: 0, url: URL_ORG, tier: "first-party", relativeTo: { organisation: "notion", name: "Notion" }, ...over });
const doc = (at = AT) => ({
  info: { generatedAt: at },
  servers: [
    { name: "com.notion/mcp", remotes: [{ ...byOrg(), listedBy: { organisation: "notion" } }] },
    { name: "com.example/mcp", remotes: [{ ...byDomain({ index: 1 }), listedBy: prominent }] },
  ],
});

test("only a shortlist of the same publication is used", () => {
  assert.equal(indexShortlist(doc(OLD), AT), null);
  assert.equal(indexShortlist(doc(), ""), null);
  assert.equal(indexShortlist({ info: { generatedAt: AT } }, AT), null);
  assert.equal(indexShortlist(undefined, AT), null);
  const s = indexShortlist(doc(), AT);
  assert.equal(entryFor(s, "com.notion/mcp", byOrg()).position, 0);
  assert.equal(entryFor(s, "com.example/mcp", byDomain({ index: 1 })).position, 1);
  assert.equal(entryFor(s, "com.example/mcp", byDomain({ index: 0 })), null, "only the listed remote of a server");
  assert.equal(entryFor(s, "com.example/other", byDomain({ index: 1 })), null);
  assert.equal(entryFor(null, "com.notion/mcp", byOrg()), null);
});

test("the remote must be the one listed: same URL and same relative-to", () => {
  const s = indexShortlist(doc(), AT);
  assert.equal(entryFor(s, "com.notion/mcp", byOrg({ url: "https://other.notion.com/mcp" })), null);
  assert.equal(entryFor(s, "com.example/mcp", byDomain({ index: 1, url: "https://b.example.com/mcp" })), null);
  assert.equal(entryFor(s, "com.example/mcp", byDomain({ index: 1, relativeTo: { domain: "elsewhere.net" } })), null);
});

test("no reason on anything but a first-party remote it matches", () => {
  assert.ok(appliesTo(byDomain(), prominent));
  assert.ok(appliesTo(byOrg(), { organisation: "notion" }));
  for (const tier of ["warning", "third-party", "unconfirmed"]) {
    assert.ok(!appliesTo(byDomain({ tier }), prominent), tier);
    assert.ok(!appliesTo(byOrg({ tier }), { organisation: "notion" }), tier);
  }
  assert.ok(!appliesTo(byDomain({ relativeTo: undefined }), prominent), "never without what the tier is relative to");
  assert.ok(!appliesTo(byOrg({ relativeTo: { organisation: "other" } }), { organisation: "notion" }));
  assert.ok(!appliesTo(byOrg(), prominent), "an organisation's remote is not listed by a domain");
  assert.ok(!appliesTo(byDomain(), {}));
  assert.ok(!appliesTo(byDomain(), { prominence: { source: "tranco", domain: "example.com" } }));
});

test("shortlisted matches come first in the shortlist's order, the rest stay as they were", () => {
  const m = (name, position = Infinity) => ({ name, position });
  assert.deepEqual(orderMatches([m("a"), m("b", 5), m("c"), m("d", 0), m("e")]).map((x) => x.name), ["d", "b", "a", "c", "e"]);
});

// A publication as fetchJSON sees it: `files` by path, and `fresh` for what a reload past the
// cache gets. A path that is in neither is a 404.
function host(files, fresh = files) {
  const asked = [];
  const fetchJSON = async (path, init) => {
    asked.push(init?.cache === "reload" ? `${path} reload` : path);
    const body = (init?.cache === "reload" ? fresh : files)[path];
    if (!body) throw new Error(`${path}: HTTP 404`);
    return body;
  };
  return { fetchJSON, asked };
}
const origin = (at, listed = true) => ({ generatedAt: at, ...(listed ? { shortlist: { path: "/v0/shortlist.json" } } : {}) });

test("a publication without a shortlist: nothing is asked for and nothing fails", async () => {
  const { fetchJSON, asked } = host({ "/v0/origin.json": origin(AT, false) });
  assert.equal(await loadShortlist(AT, fetchJSON), null);
  assert.deepEqual(asked, ["/v0/origin.json"]);
  assert.equal(await loadShortlist(AT, host({}).fetchJSON), null, "no origin.json either");
  const gone = host({ "/v0/origin.json": origin(AT) });
  assert.equal(await loadShortlist(AT, gone.fetchJSON), null, "named but missing");
  assert.equal(await loadShortlist(Promise.reject(new Error("no notable.json")), host({}).fetchJSON), null);
});

test("a stale origin.json that names a shortlist does not send a request for a withdrawn one", async () => {
  const { fetchJSON, asked } = host({ "/v0/origin.json": origin(OLD) }, { "/v0/origin.json": origin(AT, false) });
  assert.equal(await loadShortlist(Promise.resolve(AT), fetchJSON), null);
  assert.deepEqual(asked, ["/v0/origin.json", "/v0/origin.json reload"]);
});

test("a cached copy of another publication is fetched again, and dropped if it still differs", async () => {
  const same = host({ "/v0/origin.json": origin(AT), "/v0/shortlist.json": doc() });
  assert.equal((await loadShortlist(Promise.resolve(AT), same.fetchJSON)).entries.size, 2);
  assert.deepEqual(same.asked, ["/v0/origin.json", "/v0/shortlist.json"]);

  const stale = host(
    { "/v0/origin.json": origin(OLD, false), "/v0/shortlist.json": doc(OLD) },
    { "/v0/origin.json": origin(AT), "/v0/shortlist.json": doc() },
  );
  assert.equal((await loadShortlist(AT, stale.fetchJSON)).at, AT);

  const staleFile = host({ "/v0/origin.json": origin(AT), "/v0/shortlist.json": doc(OLD) }, { "/v0/shortlist.json": doc() });
  assert.equal((await loadShortlist(AT, staleFile.fetchJSON)).at, AT);

  const other = host({ "/v0/origin.json": origin(OLD), "/v0/shortlist.json": doc(OLD) });
  assert.equal(await loadShortlist(AT, other.fetchJSON), null);
  const mixed = host({ "/v0/origin.json": origin(AT), "/v0/shortlist.json": doc(OLD) });
  assert.equal(await loadShortlist(AT, mixed.fetchJSON), null);
});

test("the shortlist is the view of an untouched catalog, and of a reader who chose it", () => {
  const none = { tier: "", why: "", pendingTier: "", pendingWhy: "" };
  const view = (over = {}) => shortlistView({ available: true, choice: "", query: "", auth: "", all: false, filters: none, ...over });
  assert.equal(view(), true);
  assert.equal(view({ available: false }), false, "no empty view");
  assert.equal(view({ available: false, choice: "shortlist" }), false);
  assert.equal(view({ choice: "list" }), false);
  // A search covers the whole list unless the shortlist was chosen: a look-alike is never hidden.
  assert.equal(view({ query: "notion" }), false);
  assert.equal(view({ auth: "oauth" }), false);
  assert.equal(view({ all: true }), false);
  assert.equal(view({ choice: "shortlist", query: "notion", auth: "oauth", all: true }), true);
  for (const f of ["tier", "why", "pendingTier", "pendingWhy"]) {
    assert.equal(view({ choice: "shortlist", filters: { ...none, [f]: "x" } }), false, f);
  }
});

// ---- what is shown ----------------------------------------------------------------------------

class FakeNode {
  constructor() {
    this.attrs = {};
    this.children = [];
  }
  setAttribute(k, v) {
    this.attrs[k] = v;
  }
  addEventListener() {}
  append(...n) {
    this.children.push(...n);
  }
  set textContent(v) {
    this.children = [v];
  }
}

function render(lang, build) {
  globalThis.Node = FakeNode;
  globalThis.document = { documentElement: { lang }, createElement: () => new FakeNode(), createTextNode: (t) => t };
  try {
    return build();
  } finally {
    delete globalThis.document;
    delete globalThis.Node;
  }
}
const textOf = (n) => (typeof n === "string" ? n : n.children.map(textOf).join(""));

test("a listed remote has the Well-known badge and its reason, in both languages", () => {
  const cases = {
    en: { badge: "★ Well-known", org: "Listed because: Notion", domain: "Listed because: example.com · Tranco top 10,000" },
    ja: { badge: "★ 主要サービス", org: "掲載理由: Notion", domain: "掲載理由: example.com · Tranco 上位 1 万位" },
  };
  for (const [lang, want] of Object.entries(cases)) {
    render(lang, () => {
      const t = CATALOGUES[lang].shortlist;
      const org = listedBadge(byOrg(), { organisation: "notion" });
      assert.equal(textOf(org), want.badge);
      assert.equal(org.className, "badge listed");
      assert.equal(org.attrs.title, `${want.org}\n${t.organisationTip}`);
      assert.equal(org.children[0].attrs["aria-hidden"], "true", "the star is not read out");
      assert.equal(textOf(listedReason(byOrg(), { organisation: "notion" })), want.org);
      const tier = tierBadge(byDomain(), prominent);
      const [, relative, badge, reason] = tier.children;
      assert.ok(textOf(relative).endsWith("example.com"));
      assert.equal(textOf(badge), want.badge);
      assert.equal(badge.attrs.title, `${want.domain}\n${t.prominenceTip}`);
      assert.equal(textOf(reason), want.domain);
      for (const tier of ["warning", "third-party", "unconfirmed"]) {
        assert.equal(listedBadge(byDomain({ tier }), prominent), null, tier);
        assert.equal(listedReason(byDomain({ tier }), prominent), null, tier);
      }
      assert.equal(tierBadge(byDomain()).children.length, 2, "no entry, no badge");
    });
  }
});

test("the view and the scope are called Well-known, not shortlist", () => {
  const cases = { en: ["Well-known", "well-known servers", /short ?list/i], ja: ["主要サービス", "主要サービスのサーバー", /ショートリスト/] };
  for (const [lang, [view, scope, old]] of Object.entries(cases)) {
    const c = CATALOGUES[lang];
    assert.equal(c.views.shortlist, view);
    assert.equal(c.shortlist.badge, view);
    assert.equal(c.catalog.scopeShortlist, scope);
    for (const text of [c.shortlist.organisationTip, c.shortlist.prominenceTip, scope, view]) assert.doesNotMatch(text, old);
  }
});

test("no word of the shortlist vouches for a server", () => {
  const text = (c) => [c.shortlist.badge, c.catalog.scopeShortlist, c.shortlist.because("x"), c.shortlist.prominence("d", "s", 10000), c.shortlist.organisationTip, c.shortlist.prominenceTip, ...Object.values(c.views)].join(" ");
  assert.doesNotMatch(text(CATALOGUES.en), /verified|official|trust/i);
  assert.doesNotMatch(text(CATALOGUES.ja), /認証済|公式|信頼|検証済/);
});
