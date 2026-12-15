// Tests of the server pages' Function against an assembled site (MCPORIGIN_DIST, written by
// TestFunctions in cmd/mcporigin): the real pages, sitemap and head shards.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

import { onRequest as en } from "./server/index.js";
import { onRequest as ja } from "./ja/server/index.js";
import { onRequest as lookup } from "./v0/lookup.js";
import { headOf, summaryOf } from "./_lib/server-page.js";
import { SECURITY_HEADERS } from "./_lib/http.js";

const dist = process.env.MCPORIGIN_DIST;
const options = { skip: dist ? false : "MCPORIGIN_DIST is not set" };

async function asset(path) {
  try {
    const file = path.endsWith("/") ? `${path}index.html` : path;
    const type = file.endsWith(".json") ? "application/json" : "text/html";
    return new Response(await readFile(join(dist, file)), { headers: { "Content-Type": type } });
  } catch {
    return new Response("not found", { status: 404 });
  }
}

const env = { ASSETS: { fetch: (req) => asset(new URL(req.url).pathname) } };

async function get(path, { method = "GET", assets = env } = {}) {
  const url = new URL(path, "https://preview.example");
  const handler = url.pathname.startsWith("/ja/") ? ja : en;
  const res = await handler({ request: new Request(url, { method }), env: assets, next: () => asset(url.pathname) });
  return { res, html: await res.text() };
}

const page = (name, lang = "en") => get(`${lang === "ja" ? "/ja" : ""}/server/?name=${encodeURIComponent(name)}`);

const unescape = (s) => s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");
const content = (html, name) => {
  const found = [...html.matchAll(new RegExp(`<meta (?:name|property)="${name}" content="([^"]*)">`, "g"))];
  assert.ok(found.length <= 1, `${name} is there ${found.length} times`);
  return found.length ? unescape(found[0][1]) : null;
};
const titleOf = (html) => {
  const found = [...html.matchAll(/<title>([^<]*)<\/title>/g)];
  assert.equal(found.length, 1);
  return unescape(found[0][1]);
};
const links = (html, rel) => [...html.matchAll(new RegExp(`<link rel="${rel}"(?: hreflang="([^"]*)")? href="([^"]*)"\\s*/?>`, "g"))].map((m) => [m[1], m[2]]);

test("a listed server's page carries its own tags in both languages", options, async () => {
  const url = "https://mcporigin.dev/server/?name=com.notion%2Fmcp";
  const jaURL = "https://mcporigin.dev/ja/server/?name=com.notion%2Fmcp";
  const alternates = [["en", url], ["ja", jaURL], ["x-default", url]];
  const { res, html } = await page("com.notion/mcp");
  assert.equal(res.status, 200);
  assert.equal(titleOf(html), "Notion (com.notion/mcp) — unconfirmed, first-party relative to Notion · mcporigin");
  assert.equal(content(html, "description"), "MCP server com.notion/mcp: unconfirmed, first-party relative to Notion. A classification by mcporigin, not an endorsement.");
  assert.equal(content(html, "robots"), null);
  assert.deepEqual(links(html, "canonical"), [[undefined, url]]);
  assert.deepEqual(links(html, "alternate"), alternates);
  assert.equal(content(html, "og:title"), titleOf(html));
  assert.equal(content(html, "og:url"), url);
  assert.equal(content(html, "twitter:card"), "summary");
  assert.equal(content(html, "og:image"), null);
  assert.match(html, /<div id="server"[^>]*><h1>Notion<\/h1>/);
  assert.match(html, /relative to <strong>Notion<\/strong>/);
  assert.match(html, /N Namespace: <span lang="en">pass<\/span>/);
  assert.match(html, /<script type="module" src="\/site-assets\/[0-9a-f]+\/server\.js">/);
  assert.ok(!html.includes('class="status"'), "no Loading… is left under the summary");
  assert.match(html, /<a class="lang-switch" href="\/ja\/server\/\?name=com\.notion%2Fmcp"/);

  const japanese = (await page("com.notion/mcp", "ja")).html;
  assert.equal(titleOf(japanese), "Notion (com.notion/mcp) — 未確認、ファーストパーティ（基準: Notion） · mcporigin");
  assert.deepEqual(links(japanese, "canonical"), [[undefined, jaURL]]);
  assert.equal(content(japanese, "robots"), null);
  assert.ok(!japanese.includes('class="status"'));
  assert.match(japanese, /<a class="lang-switch" href="\/server\/\?name=com\.notion%2Fmcp"/);
  assert.deepEqual(links(japanese, "alternate"), alternates);
  assert.equal(content(japanese, "og:locale"), "ja_JP");

  const sitemap = await readFile(join(dist, "sitemap.xml"), "utf8");
  const listed = [...sitemap.matchAll(/<loc>([^<]*\?name=[^<]*)<\/loc>/g)].map((m) => m[1]);
  assert.deepEqual(listed, [url, jaURL], "the sitemap spells the canonical URLs, of the shortlist only");
});

test("publisher text stays text, redacted, after our own sentence", options, async () => {
  for (const lang of ["en", "ja"]) {
    const { res, html } = await page("com.hostile/mcp", lang);
    const clean = (await asset(`${lang === "ja" ? "/ja" : ""}/server/`).then((r) => r.text()));
    assert.equal(res.status, 200);
    assert.equal(content(html, "robots"), "noindex");
    for (const tag of ["<script", "<title", "</title", "</head", "<meta x"]) {
      const count = (s) => s.split(tag).length - 1;
      assert.equal(count(html), count(clean), `${tag} came from the publisher`);
    }
    assert.ok(!html.includes("\u202e"), "a reordering mark reached the page");
    assert.ok(!html.includes("hunter2") && !html.includes("s3cr3t-value"), "a secret reached the page");
    assert.ok(titleOf(html).includes(`$& $' $\` gnp (com.hostile/mcp) — `), titleOf(html));
    const description = content(html, "description");
    assert.ok(description.startsWith(lang === "en" ? "MCP server com.hostile/mcp: first-party" : "MCP サーバー com.hostile/mcp: ファーストパーティ"), description);
    assert.ok(description.includes("<script>alert(1)</script>"), "the publisher's description is there, as text");
  }
});

test("only an all-first-party server's description is repeated", options, async () => {
  for (const [name, words] of [["com.imposter/notion", "imposter words"], ["com.gone/mcp", "deleted words"]]) {
    const { res, html } = await page(name);
    assert.equal(res.status, 200, name);
    assert.ok(!html.includes(words), name);
    assert.equal(content(html, "robots"), "noindex", name);
  }
  assert.match(content((await page("com.gone/mcp")).html, "description"), /: warning\..*Registry status: deleted\./);
  assert.match(titleOf((await page("com.imposter/notion")).html), /^Notion \(com\.imposter\/notion\) — /);
});

test("every tier is named, the warning first, and a long title keeps the tier in sight", () => {
  const facts = { N: "pass", H: "fail", R: "n/a", O: "n/a", C: "fail", L: "pass", S: "pass" };
  const server = { t: "x".repeat(500), r: [{ tier: "first-party", rel: "A", facts, n: 1 }, { tier: "first-party", rel: "B", facts, n: 2 }, { tier: "warning", facts, n: 1 }] };
  const { title } = headOf("en", "com.a/b", server);
  assert.equal(title, `${"x".repeat(79)}… (com.a/b) — warning, first-party relative to A and B · mcporigin`);
  const summary = summaryOf("en", "com.a/b", server);
  assert.match(summary, /2 endpoints/);
  assert.ok(summary.indexOf("tier-warning") < summary.indexOf("tier-first-party"), "the warning is first in the body too");
  assert.equal(summaryOf("en", "com.a/b", { r: [] }).split("com.a/b").length - 1, 1, "an untitled server is named once");
});

test("a name the publication does not have is a 404 that is not indexed", options, async () => {
  for (const name of ["com.nobody/mcp", "__proto__", "x".repeat(300), '"><script>alert(1)</script>']) {
    const { res, html } = await page(name);
    assert.equal(res.status, 404, name);
    assert.equal(content(html, "robots"), "noindex");
    assert.equal(titleOf(html), "Not found · mcporigin");
    assert.deepEqual(links(html, "canonical"), []);
    assert.deepEqual(links(html, "alternate"), []);
    assert.ok(!html.includes("alert(1)"), "the request is not echoed");
    assert.ok(!html.includes('class="status"'));
  }
});

// The head shards answered with something else than they hold.
const shards = (answer) => ({ ASSETS: { fetch: async (req) => (req.url.includes("server-head") ? answer() : env.ASSETS.fetch(req)) } });

test("without a name the page is the static one, which is noindex", options, async () => {
  for (const path of ["/server/", "/ja/server/"]) {
    const plain = await asset(path).then((r) => r.text());
    assert.match(plain, /<meta name="robots" content="noindex"\/?>/);
    assert.ok(plain.includes('class="status"'));
    for (const query of ["", "?name="]) {
      const { res, html } = await get(`${path}${query}`);
      assert.equal(res.status, 200, query);
      assert.equal(html, plain, query);
    }
  }
});

const assertUnavailable = (res, html, what) => {
  assert.equal(res.status, 503, what);
  assert.equal(res.headers.get("Content-Type"), "text/html; charset=utf-8", what);
  assert.equal(res.headers.get("Cache-Control"), "no-store", what);
  assert.equal(res.headers.get("Retry-After"), "300", what);
  assert.equal(res.headers.get("X-Robots-Tag"), null, what);
  assert.ok(!html.includes("robots") && !html.includes("noindex"), what);
  for (const [k, v] of Object.entries(SECURITY_HEADERS)) assert.equal(res.headers.get(k), v, `${what}: ${k}`);
};

test("a name whose shard or page template cannot be read is a 503 to ask again", options, async (t) => {
  const logged = t.mock.method(console, "error", () => {});
  const entry = { r: [{ tier: "warning", facts: {}, n: 1 }] };
  const json = (doc) => () => Response.json(doc);
  const holding = (value) => json({ servers: { "com.notion/mcp": value } });
  const broken = [
    () => new Response("<html>", { status: 404 }),
    () => new Response('{"servers":'),
    json({}),
    json({ servers: [] }),
    holding(null),
    holding("x"),
    holding({}),
    holding({ ...entry, i: "false" }),
    holding({ ...entry, t: 1 }),
    holding({ r: [null] }),
    holding({ r: [{ tier: "warning", n: 1 }] }),
  ];
  // The page template answered with something else than it is, the shards as they are.
  const template = (answer) => ({ ASSETS: { fetch: async (req) => (req.url.includes("server-head") ? env.ASSETS.fetch(req) : answer()) } });
  const unreadable = [
    ...broken.map((answer) => shards(answer)),
    shards(() => Promise.reject(new Error("asset error"))),
    template(() => new Response("oops", { status: 500 })),
    template(() => new Response("<html></html>")),
  ];
  for (const [path, lang, words] of [["/server/", "en", "temporarily unavailable"], ["/ja/server/", "ja", "一時的に表示できません"]]) {
    for (const [at, assets] of unreadable.entries()) {
      const { res, html } = await get(`${path}?name=com.notion%2Fmcp`, { assets });
      assertUnavailable(res, html, `${lang} ${at}`);
      assert.ok(html.includes(`<html lang="${lang}">`) && html.includes(words), `${lang} ${at}`);
    }
    const { res, html } = await get(`${path}?name=com.notion%2Fmcp`, { method: "HEAD", assets: unreadable[0] });
    assertUnavailable(res, html, `${lang} HEAD`);
    assert.equal(html, "");
  }
  assert.equal(logged.mock.callCount(), 2 * (unreadable.length + 1));
  const sound = await get("/server/?name=com.notion%2Fmcp", { assets: shards(holding(entry)) });
  assert.match(titleOf(sound.html), / — warning · mcporigin$/);
  const head = await get("/server/?name=com.notion%2Fmcp", { method: "HEAD" });
  assert.equal(head.html, "");
});

test("a long name is found as the generator wrote it", options, async () => {
  const name = `com.long/${"n".repeat(300)}`;
  const { res, html } = await page(name);
  assert.equal(res.status, 200);
  assert.ok(titleOf(html).startsWith(`${name} — `));
});

// _headers does not apply to a Function's response, so the Functions repeat it.
test("the Functions' headers are those of _headers", options, async () => {
  const rules = {};
  let path;
  for (const line of (await readFile(new URL("../site/_headers", import.meta.url), "utf8")).split("\n")) {
    if (!line.trim() || line.startsWith("#")) continue;
    if (!line.startsWith(" ")) rules[(path = line.trim())] = {};
    else {
      const at = line.indexOf(":");
      rules[path][line.slice(0, at).trim()] = line.slice(at + 1).trim();
    }
  }
  assert.deepEqual(SECURITY_HEADERS, rules["/*"]);
  assert.equal(rules["/server/*"]["Cache-Control"], rules["/ja/*"]["Cache-Control"]);
  const answers = {
    page: (await page("com.notion/mcp")).res,
    missing: (await page("com.nobody/mcp")).res,
    static: (await get("/server/")).res,
    json: await lookup({ request: new Request("https://preview.example/v0/lookup?name=com.notion%2Fmcp"), env }),
    refused: await lookup({ request: new Request("https://preview.example/v0/lookup", { method: "POST" }), env }),
  };
  for (const [what, res] of Object.entries(answers)) {
    for (const [k, v] of Object.entries(rules["/*"])) assert.equal(res.headers.get(k), v, `${what}: ${k}`);
  }
  assert.equal(answers.page.headers.get("Cache-Control"), rules["/server/*"]["Cache-Control"]);
});
