// Tests of the Functions and of site/assets/urlkey.js, run by `go test ./cmd/mcporigin` (which
// publishes a feed and points MCPORIGIN_FEED at it) or by hand:
//   MCPORIGIN_FEED=public node --test functions/
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

import { normaliseURL, keyMatches, refsFor, shardOf } from "../site/assets/urlkey.js";
import { canSetUpClient } from "../site/assets/snippets.js";
import { endpointFragment, endpointFromFragment } from "../site/assets/remote-display.js";
import { onRequest as lookup } from "./v0/lookup.js";
import { onRequest as registry } from "./v0/servers/[[path]].js";
import { onRequest as servers } from "./v0/servers.js";

const ORIGIN = "https://mcporigin.test";

test("normaliseURL gives the key the Go side gives", async () => {
  const { cases } = JSON.parse(await readFile(new URL("../internal/feed/testdata/urlkeys.json", import.meta.url), "utf8"));
  for (const c of cases) {
    const got = normaliseURL(c.input);
    if (c.ok === false) {
      assert.equal(got, null, c.input);
    } else {
      assert.deepEqual(got, { host: c.host, key: c.key }, c.input);
    }
  }
});

test("a key is its own normal form, which is what the website sends", async () => {
  const { cases } = JSON.parse(await readFile(new URL("../internal/feed/testdata/urlkeys.json", import.meta.url), "utf8"));
  for (const c of cases.filter((c) => c.key)) assert.equal(normaliseURL(c.key)?.key, c.key, c.key);
});

test("keyMatches lets the feed's … and a template variable stand for a real segment", () => {
  const m = (candidate, input) => keyMatches(candidate, normaliseURL(input).key);
  assert.ok(m("https://h.example/s/…/mcp", "https://h.example/s/6ad23d0865b8be2f3839b7cd/mcp"));
  assert.ok(m("https://h.example/s/…/mcp?token=…", "https://h.example/s/abc/mcp/?token=real"));
  assert.ok(m("https://h.example/{tenant}/mcp", "https://h.example/acme/mcp"));
  assert.ok(m("https://h.example/mcp?…=…", "https://h.example/mcp?k_9fA2xQ7LmN4pR8sT=v"));
  assert.ok(m("https://h.example/mcp?…", "https://h.example/mcp?anything"));
  // Not the same shape: another host, scheme, depth or query.
  assert.ok(!m("https://h.example/s/…/mcp", "https://h.example/s/abc/other"));
  assert.ok(!m("https://h.example/s/…/mcp", "https://h.example/s/abc/def/mcp"));
  assert.ok(!m("https://h.example/s/…/mcp", "http://h.example/s/abc/mcp"));
  assert.ok(!m("https://h.example/s/…/mcp", "https://h2.example/s/abc/mcp"));
  assert.ok(!m("https://h.example/mcp?a=…", "https://h.example/mcp?b=1"));
  assert.ok(!m("https://h.example/mcp?a=…", "https://h.example/mcp"));
  assert.ok(!m("https://h.example/mcp", "https://h.example/mcp?a=1"));
  // A "…" does not reach across a "/", or into the host.
  assert.ok(!m("https://h.example/…", "https://h.example/a/b"));
  assert.ok(!m("https://…/mcp", "https://h.example/mcp"));
});

const feed = process.env.MCPORIGIN_FEED;

// A fake of the host's static assets: the files of the published directory, a 404.html for the
// rest, and a record of what was read.
function fixtureEnv() {
  const reads = [];
  return {
    reads,
    env: {
      ASSETS: {
        async fetch(request) {
          const path = new URL(request.url).pathname;
          reads.push(path);
          try {
            return new Response(await readFile(join(feed, path)), { headers: { "Content-Type": "application/json" } });
          } catch {
            return new Response("<!doctype html>not found", { status: 404, headers: { "Content-Type": "text/html" } });
          }
        },
      },
    },
  };
}

async function call(fn, path, init = {}) {
  const { env, reads } = fixtureEnv();
  const res = await fn({ request: new Request(ORIGIN + path, init), env });
  const text = await res.text();
  let body = null;
  try {
    body = JSON.parse(text);
  } catch {}
  return { res, body, reads, text };
}

const skip = feed ? false : "MCPORIGIN_FEED is not set";

test("lookup by name", { skip }, async () => {
  const { res, body, reads } = await call(lookup, "/v0/lookup?name=com.notion%2Fmcp");
  assert.equal(res.status, 200);
  assert.equal(res.headers.get("Access-Control-Allow-Origin"), "*");
  assert.match(res.headers.get("Content-Type"), /^application\/json/);
  assert.equal(body.servers.length, 1);
  assert.equal(body.servers[0].server.name, "com.notion/mcp");
  assert.equal(body.servers[0]._meta["dev.mcporigin/origin"].remotes[0].tier, "first-party");
  assert.equal(body.info.schemaVersion, 3);
  assert.equal(reads.length, 1);
  assert.match(reads[0], /^\/v0\/by-name\/[0-9a-f]{2}\.json$/);
});

test("published setup availability distinguishes a complete URL from removed credentials", { skip }, async () => {
  const { res, body, text } = await call(lookup, "/v0/lookup?name=com.example%2Fcredentials");
  assert.equal(res.status, 200);
  const { server, _meta } = body.servers[0];
  const { status } = _meta["io.modelcontextprotocol.registry/official"];
  const [full, redacted] = _meta["dev.mcporigin/origin"].remotes;
  assert.equal(full.tier, "first-party");
  assert.equal(redacted.tier, "first-party");
  assert.equal(full.url, "https://mcp.example.com/setup");
  assert.equal(redacted.url, full.url);
  assert.doesNotMatch(text, /setup-fixture|fixture-secret/);
  assert.equal(canSetUpClient(status, server.name, full), true);
  assert.equal(canSetUpClient(status, server.name, redacted), false);
  for (const path of ["v0/catalog/0.json", "v0/notable.json"]) {
    const dump = JSON.parse(await readFile(join(feed, path), "utf8"));
    const { remotes } = dump.servers.find((entry) => entry.name === server.name);
    const later = "2026-12-07T00:00:00Z";
    assert.deepEqual(endpointFromFragment([full], endpointFragment(remotes[0], dump.info.generatedAt), later), { remote: full, problem: null });
    assert.deepEqual(endpointFromFragment([full], endpointFragment(remotes[1], dump.info.generatedAt), later), { remote: null, problem: "publication" });
  }
});

test("lookup by name: not found, bad queries", { skip }, async () => {
  for (const [q, status] of [
    ["name=com.example.none%2Fmcp", 404],
    ["name=COM.NOTION%2FMCP", 404], // names are exact
    ["", 400],
    ["name=", 400],
    ["name=a&name=b", 400],
    ["name=com.notion%2Fmcp&url=https%3A%2F%2Fmcp.notion.com%2Fmcp", 400],
    ["name=" + "a".repeat(300), 400],
    ["name=a%00b", 400],
    ["url=ftp%3A%2F%2Fh.example%2Fx", 400],
    ["url=notaurl", 400],
    ["url=", 400],
    ["url=https%3A%2F%2F%7Bhost%7D%2Fmcp", 400],
  ]) {
    const { res, body } = await call(lookup, "/v0/lookup?" + q);
    assert.equal(res.status, status, q);
    assert.equal(body.status, status, q);
    assert.ok(body.error, q);
    assert.equal(res.headers.get("Access-Control-Allow-Origin"), "*", q);
    assert.equal(res.headers.get("Cache-Control"), "no-store", q);
  }
});

test("the Function reads only shards, whatever the query says", { skip }, async () => {
  for (const q of ["name=..%2F..%2Fv0%2Forigin", "name=%2Fv0%2Forigin.json", "url=https%3A%2F%2Fh.example%2F..%2F..%2Fv0%2Forigin.json", "name=%00"]) {
    const { reads } = await call(lookup, "/v0/lookup?" + q);
    for (const r of reads) assert.match(r, /^\/v0\/by-(name|url)\/[0-9a-f]{2}\.json$/, q);
  }
});

test("lookup returns an unconfirmed remote's reason as stored, and none for another tier", { skip }, async () => {
  const reason = async (path) => (await call(lookup, path)).body.servers[0]._meta["dev.mcporigin/origin"].remotes[0].unconfirmedBy;
  assert.equal(await reason("/v0/lookup?name=com.unread%2Fmcp"), "not-read");
  assert.equal(await reason("/v0/lookup?name=io.github.someone%2Fgh"), "github-namespace");
  assert.equal(await reason("/v0/lookup?url=" + encodeURIComponent("https://gh.example.org/mcp")), "github-namespace");
  assert.equal(await reason("/v0/lookup?name=com.notion%2Fmcp"), undefined);
  const latest = await call(registry, "/v0/servers/io.github.someone%2Fgh/versions/latest");
  assert.equal(latest.res.status, 200);
  assert.equal(latest.body._meta["dev.mcporigin/origin"].remotes[0].unconfirmedBy, "github-namespace");
});

test("lookup by URL", { skip }, async () => {
  const want = "https://mcp.notion.com/mcp";
  for (const input of [
    want,
    want + "/",
    "HTTPS://MCP.NOTION.COM:443/mcp",
    want + "#frag",
    "https://user:pw@mcp.notion.com/mcp",
  ]) {
    const { res, body, reads } = await call(lookup, "/v0/lookup?url=" + encodeURIComponent(input));
    assert.equal(res.status, 200, input);
    assert.equal(body.url, want, input);
    assert.equal(body.total, 1);
    assert.deepEqual(body.matches, [{ name: "com.notion/mcp", index: 1, match: "exact" }]);
    assert.equal(body.servers[0].server.name, "com.notion/mcp");
    assert.equal(reads.length, 2, "one by-url and one by-name read");
  }
  const { res } = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://mcp.notion.com/other"));
  assert.equal(res.status, 404);
});

test("lookup by URL: a query value and a credential in the path still match", { skip }, async () => {
  // The feed holds https://mcp.leaky.example/?token=… and …/s/…/mcp for these.
  let r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://mcp.leaky.example/?token=s3cr3t-value"));
  assert.equal(r.res.status, 200);
  assert.equal(r.body.url, "https://mcp.leaky.example?token=…");
  assert.equal(r.body.servers[0].server.name, "com.leaky/mcp");
  assert.ok(!r.text.includes("s3cr3t-value"), "the answer repeats the user's secret");
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://mcp.pathleak.example/s/6ad23d0865b8be2f3839b7cd/mcp"));
  assert.equal(r.res.status, 200);
  assert.equal(r.body.servers[0].server.name, "com.pathleak/mcp");
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://tenant.example/acme/mcp"));
  assert.equal(r.res.status, 200);
  assert.equal(r.body.servers[0].server.name, "com.template/mcp");
});

test("lookup by URL: an exact match comes before one the index lost information for", { skip }, async () => {
  // The feed holds https://wild.example/s/…/mcp (com.wild/a, whose real segment was redacted)
  // and https://wild.example/s/acme/mcp (com.wild/b).
  let r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://wild.example/s/acme/mcp"));
  assert.equal(r.res.status, 200);
  assert.deepEqual(r.body.matches, [
    { name: "com.wild/b", index: 0, match: "exact" },
    { name: "com.wild/a", index: 0, match: "candidate" },
  ]);
  assert.deepEqual(r.body.servers.map((x) => x.server.name), ["com.wild/b", "com.wild/a"]);
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://wild.example/s/other/mcp"));
  assert.deepEqual(r.body.matches, [{ name: "com.wild/a", index: 0, match: "candidate" }]);
  // A literal "%7Btenant%7D" is not a template variable.
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://lit.example/acme/mcp"));
  assert.equal(r.res.status, 404);
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://lit.example/%7Btenant%7D/mcp"));
  assert.deepEqual(r.body.matches, [{ name: "com.lit/x", index: 0, match: "exact" }]);
  // Two servers whose URLs differ in a query value only share one key, but a query value is never
  // published, so neither is an exact match for a URL with another value: both are candidates.
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://q.example/mcp?a=3"));
  assert.deepEqual(r.body.matches.map((m) => [m.name, m.match]), [["com.q1/x", "candidate"], ["com.q2/x", "candidate"]]);
  // A single candidate is a candidate too: the redacted path of com.coreplex stands for any segment.
  r = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://mcp.pathleak.example/s/6ad23d0865b8be2f3839b7cd/mcp"));
  assert.deepEqual(r.body.matches, [{ name: "com.pathleak/mcp", index: 0, match: "candidate" }]);
});

test("lookup by URL: a URL many servers publish is cut, and says so", { skip }, async () => {
  const { res, body, reads } = await call(lookup, "/v0/lookup?url=" + encodeURIComponent("https://shared.example/mcp?tools=a,b"));
  assert.equal(res.status, 200);
  assert.equal(body.total, 8);
  assert.equal(body.servers.length, 5);
  assert.deepEqual(
    body.servers.map((s) => s.server.name),
    ["com.shared0/x", "com.shared1/x", "com.shared2/x", "com.shared3/x", "com.shared4/x"],
  );
  assert.equal(body.matches.length, 5);
  assert.ok(reads.length <= 1 + 5, `${reads.length} reads`);
});

test("the Registry's versions/latest", { skip }, async () => {
  for (const path of ["/v0/servers/com.notion%2Fmcp/versions/latest", "/v0/servers/com.notion/mcp/versions/latest", "/v0/servers/com.notion%2Fmcp/versions/2.0.0"]) {
    const { res, body, reads } = await call(registry, path);
    assert.equal(res.status, 200, path);
    assert.equal(body.server.name, "com.notion/mcp");
    assert.ok(body._meta["dev.mcporigin/origin"], path);
    assert.equal(body.servers, undefined);
    assert.equal(reads.length, 1);
  }
  for (const [path, status] of [
    ["/v0/servers/com.notion%2Fmcp/versions/1.0.0", 404],
    ["/v0/servers/com.none%2Fmcp/versions/latest", 404],
    ["/v0/servers/com.notion%2Fmcp", 404],
    ["/v0/servers/com.notion%2Fmcp/versions", 404],
    ["/v0/servers/%E0%A4%A/versions/latest", 400],
  ]) {
    const { res, body } = await call(registry, path);
    assert.equal(res.status, status, path);
    assert.equal(body.status, status);
  }
});

test("methods: GET and HEAD only", { skip }, async () => {
  const head = await call(lookup, "/v0/lookup?name=com.notion%2Fmcp", { method: "HEAD" });
  assert.equal(head.res.status, 200);
  assert.equal(head.text, "");
  for (const fn of [lookup, registry]) {
    const post = await call(fn, "/v0/lookup?name=com.notion%2Fmcp", { method: "POST" });
    assert.equal(post.res.status, 405);
    assert.equal(post.res.headers.get("Allow"), "GET, HEAD");
  }
});

test("a missing shard is a broken publication, not a missing server", { skip }, async () => {
  const env = { ASSETS: { fetch: async () => new Response("<!doctype html>", { status: 404, headers: { "Content-Type": "text/html" } }) } };
  const res = await lookup({ request: new Request(ORIGIN + "/v0/lookup?name=com.notion%2Fmcp"), env });
  assert.equal(res.status, 502);
});

test("/v0/servers still pages", { skip }, async () => {
  const { res, body } = await call(servers, "/v0/servers?cursor=0");
  assert.equal(res.status, 200);
  assert.ok(body.servers.length > 0);
  assert.equal((await call(servers, "/v0/servers?cursor=x")).res.status, 400);
  // The catch-all route is what the host calls for /v0/servers too.
  for (const path of ["/v0/servers", "/v0/servers/", "/v0/servers?cursor=1"]) {
    const r = await call(registry, path);
    assert.equal(r.res.status, 200, path);
    assert.ok(r.body.servers.length > 0, path);
  }
  assert.equal((await call(registry, "/v0/servers?cursor=x")).res.status, 400);
});

test("every answer of the Functions is noindex and sends HSTS: data, errors, 304 and HEAD", { skip }, async () => {
  const noindex = (res, what) => {
    assert.equal(res.headers.get("X-Robots-Tag"), "noindex", what);
    assert.equal(res.headers.get("Strict-Transport-Security"), "max-age=2592000", what);
  };
  for (const [fn, path, init] of [
    [lookup, "/v0/lookup?name=com.notion%2Fmcp"],
    [lookup, "/v0/lookup?name=com.notion%2Fmcp", { method: "HEAD" }],
    [lookup, "/v0/lookup?url=https%3A%2F%2Fmcp.notion.com%2Fmcp"],
    [lookup, "/v0/lookup?name=com.example.none%2Fmcp"], // 404
    [lookup, "/v0/lookup"], // 400
    [lookup, "/v0/lookup?name=x", { method: "POST" }], // 405
    [registry, "/v0/servers/com.notion%2Fmcp/versions/latest"],
    [registry, "/v0/servers/com.example.none%2Fmcp/versions/latest"], // 404
    [registry, "/v0/servers/com.notion%2Fmcp/versions/latest", { method: "POST" }], // 405
    [registry, "/v0/servers/x"], // 404
    [registry, "/v0/servers?cursor=0"], // handed on to servers.js
    [servers, "/v0/servers?cursor=0"],
    [servers, "/v0/servers?cursor=0", { method: "HEAD" }],
    [servers, "/v0/servers?cursor=x"], // 400
    [servers, "/v0/servers?cursor=99999"], // 404
    [servers, "/v0/servers?cursor=0", { method: "DELETE" }], // 405
  ]) {
    const { res } = await call(fn, path, init);
    noindex(res, `${init?.method || "GET"} ${path} -> ${res.status}`);
  }
  // 502 (a broken publication) and 304 (the host revalidated the page).
  const broken = { ASSETS: { fetch: async () => { throw new Error("boom"); } } };
  noindex(await lookup({ request: new Request(ORIGIN + "/v0/lookup?name=a.b%2Fc"), env: broken }), "502");
  const same = { ASSETS: { fetch: async () => new Response(null, { status: 304, headers: { ETag: '"x"' } }) } };
  const res = await servers({ request: new Request(ORIGIN + "/v0/servers?cursor=0", { headers: { "If-None-Match": '"x"' } }), env: same });
  assert.equal(res.status, 304);
  noindex(res, "304");
});

// An in-memory host for the shards that the stale-index and broken-file tests build.
function memEnv(files) {
  return {
    ASSETS: {
      async fetch(request) {
        const f = files[new URL(request.url).pathname];
        if (f === undefined) return new Response("<!doctype html>", { status: 404, headers: { "Content-Type": "text/html" } });
        return new Response(typeof f === "string" ? f : JSON.stringify(f), { headers: { "Content-Type": "application/json" } });
      },
    },
  };
}

const entry = (name, url, index = 0) => ({
  server: { name, version: "1", remotes: [{ type: "streamable-http", url }] },
  _meta: { "dev.mcporigin/origin": { remotes: [{ index, url, tier: "unconfirmed" }] } },
});

async function stale(index, names) {
  const files = {};
  const host = "https://old.example";
  files[`/v0/by-url/${await shardOf("old.example")}.json`] = { info: { generatedAt: index }, urls: { [host + "/mcp"]: [{ name: "a", index: 0 }, { name: "b", index: 0 }] } };
  for (const [name, e] of Object.entries(names)) {
    const p = `/v0/by-name/${await shardOf(name)}.json`;
    files[p] ??= { info: { generatedAt: e.at }, servers: {} };
    if (e.entry) files[p].servers[name] = e.entry;
  }
  const res = await lookup({ request: new Request(ORIGIN + "/v0/lookup?url=" + encodeURIComponent(host + "/mcp")), env: memEnv(files) });
  return { res, body: await res.json() };
}

test("an index of another publication than its shards is a 502, not a result", async () => {
  const ok = { a: { at: "g1", entry: entry("a", "https://old.example/mcp") }, b: { at: "g1", entry: entry("b", "https://old.example/mcp") } };
  assert.equal((await stale("g1", ok)).res.status, 200);
  // a newer by-name shard, with a moved and a deleted server
  const newer = { a: { at: "g2", entry: entry("a", "https://other.example/mcp") }, b: { at: "g2" } };
  let r = await stale("g1", newer);
  assert.equal(r.res.status, 502);
  assert.equal(r.res.headers.get("Cache-Control"), "no-store");
  // the same publication, but a remote that is not at its index, or whose URL is another
  r = await stale("g1", { ...ok, a: { at: "g1", entry: entry("a", "https://other.example/mcp") } });
  assert.equal(r.res.status, 502);
  r = await stale("g1", { ...ok, b: { at: "g1", entry: entry("b", "https://old.example/mcp", 3) } });
  assert.equal(r.res.status, 502);
  // a server the index names that is not there
  r = await stale("g1", { ...ok, b: { at: "g1" } });
  assert.equal(r.res.status, 502);
});

test("broken files are a JSON 502 with a fixed message", async () => {
  const shard = `/v0/by-name/${await shardOf("com.notion/mcp")}.json`;
  const q = "/v0/lookup?name=com.notion%2Fmcp";
  for (const body of ["{", "{}", "[]", "null", { info: { generatedAt: "g" }, servers: [] }, { info: { generatedAt: "g" }, servers: { "com.notion/mcp": {} } }]) {
    const res = await lookup({ request: new Request(ORIGIN + q), env: memEnv({ [shard]: body }) });
    const j = await res.json();
    assert.equal(res.status, 502, JSON.stringify(body));
    assert.equal(res.headers.get("Cache-Control"), "no-store");
    assert.match(res.headers.get("Content-Type"), /json/);
    assert.equal(j.status, 502);
    assert.ok(!/Syntax|Type|undefined/.test(j.error), j.error);
  }
  const thrown = { ASSETS: { fetch: async () => { throw new Error("boom at /secret/path"); } } };
  const res = await lookup({ request: new Request(ORIGIN + q), env: thrown });
  assert.equal(res.status, 502);
  assert.ok(!(await res.text()).includes("boom"));
});

test("405 is JSON, not cached, and says what is allowed", { skip }, async () => {
  for (const fn of [lookup, registry]) {
    const { res, body } = await call(fn, "/v0/lookup?name=x", { method: "POST" });
    assert.equal(res.status, 405);
    assert.equal(res.headers.get("Allow"), "GET, HEAD");
    assert.equal(res.headers.get("Cache-Control"), "no-store");
    assert.match(res.headers.get("Content-Type"), /json/);
    assert.equal(body.status, 405);
  }
});

test("a URL longer than the key limit is refused the same way whether sent raw or as a key", { skip }, async () => {
  const long = "https://example.test/" + "書".repeat(500); // 521 characters raw, a 4,500-character key
  for (const u of [long, normaliseURL("https://example.test/" + "a".repeat(2100))?.key ?? "https://example.test/" + "a".repeat(2100)]) {
    const { res } = await call(lookup, "/v0/lookup?url=" + encodeURIComponent(u));
    assert.equal(res.status, 400, u.length);
  }
  assert.equal(normaliseURL(long), null);
  assert.ok(normaliseURL("https://example.test/" + "a".repeat(1900)));
});

test("a publication whose index or entries are not what the contract says is a 502, never a 400/404/200", async () => {
  const host = "https://bad.example";
  const idx = async (refs) => ({ [`/v0/by-url/${await shardOf("bad.example")}.json`]: { info: { generatedAt: "g" }, urls: { [host + "/mcp"]: refs } } });
  const shardFor = async (name, e) => ({ [`/v0/by-name/${await shardOf(name)}.json`]: { info: { generatedAt: "g" }, servers: { [name]: e } } });
  const call1 = async (files) => {
    const res = await lookup({ request: new Request(ORIGIN + "/v0/lookup?url=" + encodeURIComponent(host + "/mcp")), env: memEnv(files) });
    return res.status;
  };
  assert.equal(await call1(await idx([])), 502);
  assert.equal(await call1(await idx([{ name: "", index: 0 }])), 502);
  assert.equal(await call1(await idx([{ name: "a", index: -1 }])), 502);
  assert.equal(await call1(await idx("x")), 502);
  const emptyRemotes = { server: { name: "a", version: "1" }, _meta: { "dev.mcporigin/origin": { remotes: [] } } };
  assert.equal(await call1({ ...(await idx([{ name: "a", index: 0 }])), ...(await shardFor("a", emptyRemotes)) }), 502);
  const wrongName = entry("zzz", host + "/mcp");
  assert.equal(await call1({ ...(await idx([{ name: "a", index: 0 }])), ...(await shardFor("a", wrongName)) }), 502);
  assert.equal(await call1({ ...(await idx([{ name: "a", index: 0 }])), ...(await shardFor("a", entry("a", host + "/mcp"))) }), 200);
  // the same shape of entry by name
  const files = await shardFor("com.notion/mcp", emptyRemotes);
  const res = await lookup({ request: new Request(ORIGIN + "/v0/lookup?name=com.notion%2Fmcp"), env: memEnv(files) });
  assert.equal(res.status, 502);
});

// The docs' client-side lookup, run as the page prints it, in both languages: it must answer what
// the Function answers while asking for nothing but shards.
async function guideLookup(page, fetchImpl) {
  const html = await readFile(new URL(page, import.meta.url), "utf8");
  const block = /<pre id="local-lookup-code"><code>([\s\S]*?)<\/code><\/pre>/.exec(html);
  assert.ok(block, `${page} has no client-side lookup example`);
  const code = block[1].replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&amp;", "&").replace(/^import .*$/m, "");
  return new Function("normaliseURL", "shardOf", "refsFor", "fetch", `${code}\nreturn lookUpLocally;`)(normaliseURL, shardOf, refsFor, fetchImpl);
}

for (const page of ["../site/docs/index.html", "../site/ja/docs/index.html"]) {
  test(`the lookup of ${page} answers like the Function and sends only shard names`, { skip }, async () => {
    const asked = [];
    const local = await guideLookup(page, async (url, init) => {
      asked.push(url);
      // By default a browser sends the calling page's address (which may hold the URL being looked
      // up) as Referer to its own origin, and that origin's cookies.
      assert.equal(init?.referrerPolicy, "no-referrer", url);
      assert.equal(init?.credentials, "omit", url);
      return new Response(await readFile(join(feed, new URL(url).pathname)));
    });
    for (const input of [
      "https://mcp.notion.com/mcp",
      "https://mcp.leaky.example/?token=s3cr3t-value",
      "https://mcp.pathleak.example/s/6ad23d0865b8be2f3839b7cd/mcp",
      "https://wild.example/s/acme/mcp",
      "https://shared.example/mcp?tools=y",
    ]) {
      asked.length = 0;
      const got = await local(input, ORIGIN);
      const want = (await call(lookup, "/v0/lookup?url=" + encodeURIComponent(input))).body;
      assert.deepEqual({ url: got.url, total: got.total, servers: got.servers, matches: got.matches.map(({ name, index, match }) => ({ name, index, match })) }, { url: want.url, total: want.total, servers: want.servers, matches: want.matches }, input);
      for (const url of asked) assert.match(url, /^https:\/\/mcporigin\.test\/v0\/by-(url|name)\/[0-9a-f]{2}\.json$/, input);
    }
    asked.length = 0;
    assert.equal((await local("https://nobody.example/mcp", ORIGIN)).total, 0);
    assert.equal(asked.length, 1, "without a match only the by-url shard is read");
    asked.length = 0;
    assert.equal(await local("ftp://mcp.notion.com/mcp", ORIGIN), null);
    assert.equal(asked.length, 0, "a URL without a key sends nothing");
  });

  test(`the lookup of ${page} reads again when two publications mix`, { skip }, async () => {
    const indexShard = await shardOf("mcp.notion.com");
    let stale = 1, reads = 0;
    const local = await guideLookup(page, async (url) => {
      const path = new URL(url).pathname;
      const doc = JSON.parse(await readFile(join(feed, path), "utf8"));
      if (path === `/v0/by-url/${indexShard}.json`) {
        reads++;
        if (stale-- > 0) doc.info.generatedAt = "2000-01-01T00:00:00Z";
      }
      return Response.json(doc);
    });
    assert.equal((await local("https://mcp.notion.com/mcp", ORIGIN)).total, 1);
    assert.equal(reads, 2);
    stale = 100;
    await assert.rejects(local("https://mcp.notion.com/mcp", ORIGIN));
  });
}

// The docs' allowlist example, run as the page prints it: it selects by the organisation a
// first-party remote is relative to, not by the tier, and leaves out an address it cannot vouch is
// the Registry's.
async function guideAllowlist(page) {
  const html = await readFile(new URL(page, import.meta.url), "utf8");
  const block = /<pre id="allowlist-code"><code>([\s\S]*?)<\/code><\/pre>/.exec(html);
  assert.ok(block, `${page} has no allowlist example`);
  const code = block[1].replaceAll("&lt;", "<").replaceAll("&gt;", ">").replaceAll("&amp;", "&");
  // The page goes on to fetch the file and print the list: only the function is run here.
  const [definition, use] = code.split("\nconst res = ");
  assert.match(use, /v0\/notable\.json/);
  return new Function(`${definition}\nreturn allowlist;`)();
}

for (const page of ["../site/docs/index.html", "../site/ja/docs/index.html"]) {
  test(`the allowlist of ${page} holds only the chosen organisation's remotes`, { skip }, async () => {
    const allowlist = await guideAllowlist(page);
    const notable = JSON.parse(await readFile(join(feed, "v0/notable.json"), "utf8"));
    const firstParty = notable.servers.filter((s) => s.remotes.some((r) => r.tier === "first-party")).map((s) => s.name);
    assert.ok(firstParty.includes("com.hostile/mcp"), "the fixture needs a server that is first-party by its domain alone");
    assert.deepEqual(allowlist(notable, ["notion"]), [{ name: "com.notion/mcp", url: "https://mcp.notion.com/mcp", organisation: "notion" }]);
    assert.deepEqual(allowlist(notable, []), []);
    const without = structuredClone(notable);
    for (const s of without.servers) for (const r of s.remotes) delete r.urlUnchanged;
    assert.deepEqual(allowlist(without, ["notion"]), []);
    const template = structuredClone(notable);
    for (const s of template.servers) for (const r of s.remotes) r.url = "https://mcp.notion.com/{tenant}/mcp";
    assert.deepEqual(allowlist(template, ["notion"]), []);
    const deprecated = structuredClone(notable);
    for (const s of deprecated.servers) s.status = "deprecated";
    assert.deepEqual(allowlist(deprecated, ["notion"]), []);
  });
}

test("the allowlist section quotes the site and the specification word for word", async () => {
  const text = async (path) =>
    (await readFile(new URL(path, import.meta.url), "utf8")).replace(/<[^>]*>/g, "").replaceAll("`", "").replace(/\s+/g, " ");
  const section = async (page) => {
    const html = await readFile(new URL(page, import.meta.url), "utf8");
    const found = /<h2 id="allowlist">[\s\S]*?(?=<h2 )/.exec(html);
    assert.ok(found, `${page} has no allowlist section`);
    return found[0].replace(/<[^>]*>/g, "").replace(/\s+/g, " ");
  };
  const spec = await text("../SPEC.md");
  const english = await section("../site/docs/index.html");
  const japanese = await section("../site/ja/docs/index.html");
  const fromSpec = [
    "The tier describes bindings, not reputation.",
    'first-party alone does not separate well-known services from everything else; it separates "run by whoever published it" from "run by someone else".',
    "The organisations in the overlay, and the brand claims and look-alikes measured against them, are what pick out the services people mean.",
  ];
  for (const quote of fromSpec) {
    assert.ok(spec.includes(quote), `SPEC.md no longer says: ${quote}`);
    for (const s of [english, japanese]) assert.ok(s.includes(quote), `not quoted: ${quote}`);
  }
  for (const [page, section_, quotes] of [
    ["../site/index.html", english, ["First-party describes who runs the server. It does not certify safety."]],
    ["../site/docs/index.html", english, ["First-party is not an endorsement."]],
    ["../site/ja/index.html", japanese, ["ファーストパーティは運営元についての判定です。 安全性の保証やおすすめを意味しません。"]],
    ["../site/ja/docs/index.html", japanese, ["ファーストパーティと判定されたサーバーでも、おすすめという意味ではありません。"]],
  ]) {
    const source = await text(page);
    for (const quote of quotes) {
      assert.ok(source.includes(quote), `${page} no longer says: ${quote}`);
      assert.ok(section_.includes(quote), `not quoted: ${quote}`);
    }
  }
});
