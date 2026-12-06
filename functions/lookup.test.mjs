// Tests of the Functions and of site/assets/urlkey.js, run by `go test ./cmd/mcporigin` (which
// publishes a feed and points MCPORIGIN_FEED at it) or by hand:
//   MCPORIGIN_FEED=public node --test functions/
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";

import { normaliseURL, keyMatches } from "../site/assets/urlkey.js";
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
    assert.deepEqual(body.matches, [{ name: "com.notion/mcp", index: 1 }]);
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
