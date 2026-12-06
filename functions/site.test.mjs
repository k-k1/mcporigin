// Tests of the website's lookup module (site/assets/lookup.js) with fetch recorded: what a person
// types must never reach the server except as a name in the Registry's shape or as a URL
// normalised so that its query values are "…". Run with lookup.test.mjs by `go test ./cmd/mcporigin`.
import { test } from "node:test";
import assert from "node:assert/strict";

import { check, isName, latest, LookupError } from "../site/assets/lookup.js";

async function run(text, answer = () => new Response(JSON.stringify({ status: 404, error: "no" }), { status: 404 })) {
  const sent = [];
  const real = globalThis.fetch;
  globalThis.fetch = async (url) => {
    sent.push(String(url));
    return answer(String(url));
  };
  let result, error;
  try {
    result = await check(text);
  } catch (e) {
    error = e;
  } finally {
    globalThis.fetch = real;
  }
  return { sent, result, error };
}

test("no request carries a secret a person typed", async () => {
  const secrets = ["DEMO_SECRET_PART", "DEMO_VALUE", "s3cr3t", "6ad23d0865b8be2f3839b7cd"];
  for (const text of [
    "mcp.example.test/mcp?token=DEMO_VALUE",
    "mcp.example.test/mcp#DEMO_VALUE",
    "https://remote.test/mcp?token=head;DEMO_SECRET_PART=end",
    "https://mcp.example.test/mcp?token=DEMO_VALUE&k=s3cr3t",
    "https://user:s3cr3t@mcp.example.test/mcp",
    "mcp.example.test?token=DEMO_VALUE",
    "HTTPS://mcp.example.test/mcp?token=DEMO_VALUE#s3cr3t",
  ]) {
    const { sent } = await run(text);
    assert.ok(sent.length >= 1, text);
    for (const url of sent) {
      for (const s of secrets) assert.ok(!url.includes(s), `${text} sent ${url}`);
      assert.ok(url.startsWith("/v0/lookup?url="), `${text}: a URL is looked up as a URL, sent ${url}`);
    }
  }
});

test("a name goes out only in the Registry's shape", async () => {
  assert.ok(isName("com.notion/mcp") && isName("io.github.user/my_server-2"));
  for (const t of ["mcp.example.test/mcp?token=x", "a/b#c", "a b/c", "/mcp", "com.notion/", "a/b/c", "x".repeat(300) + "/y"]) assert.ok(!isName(t), t);
  const { sent } = await run("com.notion/mcp");
  assert.deepEqual(sent.slice(0, 1), ["/v0/lookup?name=com.notion%2Fmcp"]);
});

test("text that is neither a name nor an address sends nothing", async () => {
  for (const t of ["notion", "what is this", "ftp://h.example/x", "https://{host}/mcp"]) {
    const { sent, error } = await run(t);
    assert.deepEqual(sent, [], t);
    assert.ok(error instanceof LookupError && error.status === 400, t);
  }
});

test("a bare address is tried as a name, then as an https URL", async () => {
  const { sent, error } = await run("mcp.notion.com/mcp");
  assert.deepEqual(sent, ["/v0/lookup?name=mcp.notion.com%2Fmcp", "/v0/lookup?url=https%3A%2F%2Fmcp.notion.com%2Fmcp"]);
  assert.equal(error.status, 404);
});

test("a URL whose key is over the limit is refused here, as the Function would", async () => {
  const { sent, error } = await run("https://example.test/" + "書".repeat(500));
  assert.deepEqual(sent, []);
  assert.equal(error.status, 400);
});

test("only the latest task is current", () => {
  const next = latest();
  const a = next(), b = next();
  assert.equal(a(), false);
  assert.equal(b(), true);
});
