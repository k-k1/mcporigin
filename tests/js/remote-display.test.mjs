import assert from "node:assert/strict";
import { test } from "node:test";
import { endpointFragment, endpointFromFragment, endpointLabels, endpointMetadata } from "../../site/assets/remote-display.js";

const NAME = "com.cloudflare.mcp/mcp";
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
  const r = { index: 0, url: "https://example.com/one?a=…&b=%2F" };
  const later = { ...r, index: 8 };
  const sibling = { index: 0, url: "https://example.com/two" };
  const link = endpointFragment(r);

  assert.equal(endpointFromFragment([sibling, later, r], link), r);
  assert.equal(endpointFromFragment([sibling, later], link), later);
  assert.equal(endpointFromFragment([sibling], link), undefined);
  assert.equal(endpointFromFragment([r], "#main"), undefined);
});
