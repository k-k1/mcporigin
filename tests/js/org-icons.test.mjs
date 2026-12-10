// Organisation icons: which remotes get one (only a Well-known remote that is first-party relative
// to an organisation with a file), and that the files, their sources and the overlay agree.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { orgIcon, remoteBlock, tierBadge } from "../../site/assets/common.js";
import { createSnippetDialog } from "../../site/assets/snippet-panel.js";
import { ORG_ICONS } from "../../site/assets/org-icons.js";
import { entryFor, indexShortlist } from "../../site/assets/shortlist.js";
import { CATALOGUES } from "../../site/assets/i18n/index.js";

const root = new URL("../../", import.meta.url);
const dir = new URL("site/assets/org/", root);
const overlay = JSON.parse(readFileSync(new URL("overlay/organisations.json", root)));
const { icons } = JSON.parse(readFileSync(new URL("sources.json", dir)));

class FakeNode {
  children = [];
  attrs = {};
  className = "";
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
  replaceChildren(...n) {
    this.children = n;
  }
  get value() {
    return this.selected || this.children[0]?.attrs.value;
  }
  set value(v) {
    this.selected = v;
  }
  showModal() {}
}

function render(lang, build) {
  globalThis.Node = FakeNode;
  globalThis.document = { documentElement: { lang }, createElement: (tag) => Object.assign(new FakeNode(), { tag }), createTextNode: (t) => t };
  try {
    return build();
  } finally {
    delete globalThis.document;
    delete globalThis.Node;
  }
}

const images = (n) => (n instanceof FakeNode ? [...(n.tag === "img" ? [n] : []), ...n.children.flatMap(images)] : []);
const textOf = (n) => (typeof n === "string" ? n : n.children.map(textOf).join(""));

const AT = "2026-12-08T00:00:00Z";
const byOrg = (over = {}) => ({ index: 0, url: "https://mcp.stripe.com/", urlUnchanged: true, tier: "first-party", relativeTo: { organisation: "stripe", name: "Stripe" }, facts: { O: "pass" }, ...over });
const listedByOrg = { organisation: "stripe" };
const byDomain = (over = {}) => ({ index: 0, url: "https://mcp.example.com/mcp", urlUnchanged: true, tier: "first-party", relativeTo: { domain: "example.com" }, ...over });
const prominent = { prominence: { source: "tranco", domain: "example.com", top: 10000 } };

test("a Well-known remote that is first-party relative to an organisation has its icon, beside the name", () => {
  for (const lang of Object.keys(CATALOGUES)) {
    render(lang, () => {
      for (const listed of [true, false]) {
        const tier = tierBadge(byOrg(), listedByOrg, { listed });
        const [icon, ...more] = images(tier);
        assert.equal(more.length, 0, "one icon");
        assert.equal(icon.attrs.alt, CATALOGUES[lang].orgIconAlt("Stripe"));
        assert.ok(icon.attrs.src.endsWith("/site/assets/org/stripe.png"), icon.attrs.src);
        assert.equal(icon.attrs.loading, "lazy");
        const name = tier.children[1].children.at(-1);
        assert.equal(name.tag, "strong");
        assert.equal(name.children[0], icon, "inside the organisation's name");
        assert.equal(textOf(name), "Stripe");
        assert.equal(tier.children.length, listed ? 4 : 2, "listed: false leaves the badge to the caller");
      }
    });
  }
});

test("the server page's endpoint and its client setup dialog follow the same rule", () => {
  render("en", () => {
    const dialog = (remote, listedBy) => {
      const d = createSnippetDialog("active");
      d.open(null, "com.stripe/mcp", remote, "Stripe", "stripe", listedBy);
      return d.element;
    };
    assert.equal(images(remoteBlock(byOrg(), { listedBy: listedByOrg })).length, 1);
    assert.equal(images(dialog(byOrg(), listedByOrg)).length, 1);
    assert.ok(!textOf(dialog(byOrg(), listedByOrg)).includes("Well-known"), "the dialog adds no badge");
    for (const [remote, listedBy] of [[byOrg(), undefined], [byDomain(), prominent], [byOrg({ tier: "warning" }), listedByOrg], [byOrg({ facts: { O: "n/a" } }), listedByOrg]]) {
      assert.deepEqual(images(remoteBlock(remote, { listedBy })), []);
      assert.deepEqual(images(dialog(remote, listedBy)), []);
    }
  });
});

test("no icon for a Well-known remote listed for its domain's prominence", () => {
  render("en", () => {
    assert.equal(orgIcon(byDomain(), prominent), null);
    assert.deepEqual(images(tierBadge(byDomain(), prominent)), []);
    // Not even on a domain-relative remote that an entry claims is an organisation's.
    assert.equal(orgIcon(byDomain(), listedByOrg), null);
    assert.equal(orgIcon(byOrg(), prominent), null);
  });
});

test("the icon needs O to pass, in either shape of facts", () => {
  render("en", () => {
    assert.ok(orgIcon(byOrg(), listedByOrg), "catalog facts");
    assert.ok(orgIcon(byOrg({ facts: { organisation: { result: "pass" } } }), listedByOrg), "full facts");
    for (const result of ["fail", "unknown", "n/a", undefined]) {
      for (const facts of [{ O: result }, { organisation: { result } }]) {
        assert.equal(orgIcon(byOrg({ facts }), listedByOrg), null, JSON.stringify(facts));
        assert.deepEqual(images(tierBadge(byOrg({ facts }), listedByOrg)), [], JSON.stringify(facts));
      }
    }
    assert.equal(orgIcon(byOrg({ facts: undefined }), listedByOrg), null, "no facts");
  });
});

test("no icon without a shortlist entry, or for an organisation without a file", () => {
  render("en", () => {
    assert.equal(orgIcon(byOrg(), null), null);
    assert.deepEqual(images(tierBadge(byOrg())), []);
    assert.ok(!ORG_ICONS.has("notion"), "pick another organisation without an icon for this case");
    const remote = byOrg({ relativeTo: { organisation: "notion", name: "Notion" } });
    assert.equal(orgIcon(remote, { organisation: "notion" }), null);
  });
});

test("no icon on warning, third-party or unconfirmed, whatever organisation the server names", () => {
  render("en", () => {
    for (const tier of ["warning", "third-party", "unconfirmed"]) {
      assert.equal(orgIcon(byOrg({ tier }), listedByOrg), null, tier);
      assert.deepEqual(images(tierBadge(byOrg({ tier }), listedByOrg)), [], tier);
    }
  });
});

test("no icon for a remote that names the organisation but fails C or L", () => {
  const listed = indexShortlist({ info: { generatedAt: AT }, servers: [{ name: "com.stripe/mcp", remotes: [{ ...byOrg(), listedBy: listedByOrg }] }] }, AT);
  assert.ok(entryFor(listed, "com.stripe/mcp", byOrg()), "the organisation's own remote is listed");
  const imitations = [
    // C: another party claims the brand.
    { index: 0, url: "https://mcp.elsewhere.net/mcp", tier: "third-party", relativeTo: { domain: "elsewhere.net" }, facts: { C: "fail" } },
    // L: a look-alike domain.
    { index: 0, url: "https://mcp.str1pe.com/mcp", tier: "warning", relativeTo: { domain: "str1pe.com" }, facts: { L: "fail" } },
    { index: 0, url: "https://mcp.str1pe.com/mcp", tier: "warning", facts: { L: "fail" } },
  ];
  render("en", () => {
    for (const remote of imitations) {
      // Even with the listed server's name and index it is not that entry, and it gets no icon if
      // the organisation's reason is forced on it.
      assert.equal(entryFor(listed, "com.stripe/mcp", remote), null);
      assert.equal(orgIcon(remote, listedByOrg), null);
      assert.deepEqual(images(tierBadge(remote, listedByOrg)), []);
    }
  });
});

test("the icon's words vouch for nothing", () => {
  for (const [lang, c] of Object.entries(CATALOGUES)) {
    assert.doesNotMatch(c.orgIconAlt("Stripe"), /official|verified|trusted|公式|認証|検証|信頼/i, lang);
  }
});

test("every icon has a file, a source on the organisation's own domain and a listing, and no more", () => {
  const files = readdirSync(dir).filter((f) => f !== "sources.json").sort();
  const ids = [...ORG_ICONS].sort();
  assert.deepEqual(files, ids.map((id) => `${id}.png`));
  assert.deepEqual(Object.keys(icons).sort(), ids);
  const within = (host, domain) => host === domain || host.endsWith("." + domain);
  for (const id of ids) {
    const org = overlay.organisations.find((o) => o.id === id);
    assert.ok(org, `${id} is an overlay organisation`);
    const source = new URL(icons[id].source);
    assert.equal(source.protocol, "https:", id);
    assert.ok(org.domains.some((d) => within(source.hostname, d)), `${id}: ${source.hostname} is not on its domains`);
    // Where customers get names on a domain, only the organisation's own hosts count.
    for (const p of overlay.sharedPlatforms) {
      for (const d of p.domains ?? []) {
        if (source.hostname !== d && within(source.hostname, d)) assert.ok(p.own?.includes(source.hostname), `${id}: ${source.hostname} is under ${p.id}`);
      }
    }
    assert.match(icons[id].retrieved, /^\d{4}-\d{2}-\d{2}$/, id);
  }
});

test("every icon is a small 32x32 PNG", () => {
  for (const id of ORG_ICONS) {
    const url = new URL(`${id}.png`, dir);
    assert.ok(existsSync(url), id);
    const png = readFileSync(url);
    assert.equal(png.subarray(1, 4).toString(), "PNG", id);
    assert.deepEqual([png.readUInt32BE(16), png.readUInt32BE(20)], [32, 32], id);
    assert.ok(png.length <= 4096, `${id}: ${png.length} bytes`);
  }
});
