import assert from "node:assert/strict";
import { test } from "node:test";
import { endpointFragment, endpointFromFragment, endpointLabels, endpointMetadata } from "../../site/assets/remote-display.js";

const NAME = "com.cloudflare.mcp/mcp";
const AT = "2026-12-08T00:00:00Z";
const browser = { index: 6, url: "https://browser.mcp.cloudflare.com/mcp" };
const logs = { index: 7, url: "https://logs.mcp.cloudflare.com/mcp" };

test("provider names and deprecations apply only to the documented entry and address", () => {
  assert.equal(endpointMetadata(NAME, browser.url).title, "Browser Run");
  assert.equal(endpointMetadata(NAME, browser.url).deprecated, false);
  assert.equal(endpointMetadata(NAME, logs.url).title, "Logpush");
  assert.equal(endpointMetadata(NAME, logs.url).deprecated, true);
  assert.match(endpointMetadata(NAME, logs.url).source, /^https:\/\/github\.com\/cloudflare\//);
  assert.equal(endpointMetadata("com.example/mcp", browser.url), undefined);
  assert.equal(endpointMetadata(NAME, browser.url + "/other"), undefined);
});

test("fallback headings distinguish paths, ports and endpoints sharing a heading", () => {
  const remotes = [
    { index: 0, url: "https://example.com/first" },
    { index: 1, url: "https://example.com/second?k=…" },
    { index: 3, url: "https://example.com/second?k2=…" },
    { index: 4, url: "https://example.com:8080/second" },
    { index: 5, url: "…" },
  ];
  assert.deepEqual([...endpointLabels("com.example/mcp", remotes, (n) => `Endpoint ${n}`).values()], [
    "example.com/first", "example.com/second · #2", "example.com/second · #4", "example.com:8080/second", "Endpoint 6",
  ]);
});

test("catalog links select the matching address and never reuse a stale index by itself", () => {
  const r = { index: 0, url: "https://example.com/one", urlUnchanged: true };
  const later = { ...r, index: 8 };
  const sibling = { index: 0, url: "https://example.com/two" };
  const link = endpointFragment(r, AT);

  assert.deepEqual(endpointFromFragment([sibling, later, r], link, AT), { remote: r, problem: null });
  assert.deepEqual(endpointFromFragment([sibling, later], link), { remote: later, problem: null });
  assert.deepEqual(endpointFromFragment([sibling], link), { remote: null, problem: "missing" });
  assert.equal(endpointFromFragment([r], "#main"), null);
});

test("only the same publication can resolve an index for a duplicate published URL", () => {
  const url = "https://example.com/mcp?token=…";
  const moved = [{ index: 3, url }, { index: 4, url }];
  const expected = { remote: null, problem: "ambiguous" };
  const fromOld = endpointFragment(moved[1], "2026-12-07T00:00:00Z");
  assert.deepEqual(endpointFromFragment(moved, fromOld, AT), expected);
  assert.deepEqual(endpointFromFragment(moved, endpointFragment({ index: 0, url }, AT), AT), expected);
  assert.deepEqual(endpointFromFragment(moved, endpointFragment(moved[1]), AT), expected);
  assert.deepEqual(endpointFromFragment(moved, endpointFragment(moved[1], AT)), expected);
  assert.deepEqual(endpointFromFragment(moved, endpointFragment(moved[1], AT), AT), { remote: moved[1], problem: null });
});

test("a stale redacted address cannot select the sole surviving sibling", () => {
  const old = { index: 1, url: "https://example.com/mcp?token=…", tier: "unconfirmed" };
  const survivor = { ...old, index: 3, tier: "warning" };
  const oldAt = "2026-12-07T00:00:00Z";
  const link = endpointFragment(old, oldAt);
  assert.deepEqual(endpointFromFragment([old, survivor], link, oldAt), { remote: old, problem: null });
  for (const index of [old.index, survivor.index]) {
    const current = { ...survivor, index };
    const expected = { remote: null, problem: "publication" };
    assert.deepEqual(endpointFromFragment([current], link, AT), expected);
    assert.deepEqual(endpointFromFragment([current], endpointFragment(old), AT), expected);
    assert.deepEqual(endpointFromFragment([current], endpointFragment(current, AT), AT), { remote: current, problem: null });
  }
});

test("a cross-publication link needs unchanged URLs at both ends", () => {
  const complete = { index: 0, url: "https://example.com/mcp", urlUnchanged: true };
  const stripped = { index: 1, url: complete.url };
  const oldAt = "2026-12-07T00:00:00Z";
  const strippedLink = endpointFragment(stripped, oldAt);
  const completeLink = endpointFragment(complete, oldAt);
  assert.deepEqual(endpointFromFragment([complete, stripped], strippedLink, oldAt), { remote: stripped, problem: null });
  assert.deepEqual(endpointFromFragment([complete], strippedLink, AT), { remote: null, problem: "publication" });
  assert.deepEqual(endpointFromFragment([stripped], completeLink, AT), { remote: null, problem: "publication" });
  assert.deepEqual(endpointFromFragment([complete], completeLink, AT), { remote: complete, problem: null });
});

test("only whole published URL parts count as redaction markers", () => {
  const oldAt = "2026-12-07T00:00:00Z";
  for (const url of ["…", "https://example.com/…/mcp", "https://example.com/mcp?…",
    "https://example.com/mcp?…=1", "https://example.com/mcp?token=…", "MCP+HTTP://example.com/…",
    "//example.com/…/mcp", "/…", "/…/mcp", "…/mcp", "a/…/mcp", "a/mcp?…"]) {
    const remote = { index: 0, url, urlUnchanged: true };
    const link = endpointFragment(remote, oldAt);
    assert.deepEqual(endpointFromFragment([remote], link, AT), { remote: null, problem: "publication" }, url);
  }
  for (const url of ["https://example.com/mcp…beta", "https://example.com/mcp/%E2%80%A6",
    "https://example.com/mcp?some…key", "https://example.com/mcp?token=like…",
    "https://example.com/mcp?token=val=…", "//example.com/mcp…beta", "/…beta/mcp",
    "…beta/mcp", "a/mcp…beta", "a/%E2%80%A6/mcp"]) {
    const remote = { index: 0, url, urlUnchanged: true };
    const link = endpointFragment(remote, oldAt);
    assert.deepEqual(endpointFromFragment([remote], link, AT), { remote, problem: null }, url);
  }
});
