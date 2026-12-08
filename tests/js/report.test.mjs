// The links to the issue forms (site/assets/report.js) and the forms they open
// (.github/ISSUE_TEMPLATE/). Run with `node --test tests/js/*.test.mjs`.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { ISSUES, judgementReportURL } from "../../site/assets/report.js";

const forms = new URL("../../.github/ISSUE_TEMPLATE/", import.meta.url);
const read = (file) => readFileSync(new URL(file, forms), "utf8");

// What GitHub receives: the address parsed again.
const params = (address) => Object.fromEntries(new URL(address).searchParams);

test("the report link opens the judgement form with the name and the remote URL filled in", () => {
  const address = judgementReportURL("com.example/mcp", "https://mcp.example.com/mcp");
  assert.equal(address, `${ISSUES}/new?template=wrong-judgement.yml&title=Wrong+judgement%3A+com.example%2Fmcp&server-name=com.example%2Fmcp&remote-url=https%3A%2F%2Fmcp.example.com%2Fmcp`);
});

test("every filled value arrives as it was, whatever it holds", () => {
  const names = [
    "com.example/mcp",
    "io.github.some-one/a.b_c",
    "com.example/@scope/pkg",
    "jp.例え/サーバー",
    "com.example/a&labels=bug#x?y=1+2%20 z",
  ];
  const urls = [
    "https://mcp.example.com/mcp",
    "https://h.example/mcp?token=…&x=…",
    "https://h.example/s/…/mcp?…",
    "https://例え.jp/@a+b/{tenant}?q=…#",
  ];
  for (const name of names) {
    for (const url of urls) {
      const address = judgementReportURL(name, url);
      assert.deepEqual(params(address), { template: "wrong-judgement.yml", title: `Wrong judgement: ${name}`, "server-name": name, "remote-url": url });
      // Nothing of a value is read as the address's own syntax.
      assert.match(address, /^[\x21-\x7e]+$/);
      assert.equal(address.split("?").length, 2);
      assert.equal(address.split("&").length, 4);
      assert.ok(!address.includes("#"));
    }
  }
});

test("a report about a whole server names no remote", () => {
  for (const none of [undefined, null, ""]) {
    assert.deepEqual(Object.keys(params(judgementReportURL("com.example/mcp", none))), ["template", "title", "server-name"]);
  }
});

test("a URL too long for GitHub's address is left out rather than cut", () => {
  const long = `https://h.example/${"あ/".repeat(1000)}`;
  const filled = params(judgementReportURL("com.example/mcp", long));
  assert.equal(filled["server-name"], "com.example/mcp");
  assert.ok(!("remote-url" in filled));
  assert.equal(filled.title, "Wrong judgement: com.example/mcp");
});

test("a long name leaves the form openable: the title goes first, then the name", () => {
  // The name is in the address twice, and non-ASCII takes nine characters each.
  const once = `jp.example/${"あ".repeat(400)}`;
  const never = `jp.example/${"あ".repeat(1000)}`;
  for (const url of [undefined, "https://h.example/mcp"]) {
    const address = judgementReportURL(once, url);
    assert.ok(address.length <= 6000);
    assert.equal(params(address)["server-name"], once);
    assert.ok(!("title" in params(address)));
    assert.equal(params(address)["remote-url"], url);
    assert.deepEqual(params(judgementReportURL(never, url)), { template: "wrong-judgement.yml" });
  }
});

test("where the title or the remote URL would fit but not both, the remote URL stays", () => {
  const name = `com.example/${"a".repeat(2500)}`;
  const url = `https://h.example/${"b".repeat(1500)}`;
  const filled = params(judgementReportURL(name, url));
  assert.deepEqual(filled, { template: "wrong-judgement.yml", "server-name": name, "remote-url": url });
});

test("the fields the link fills are inputs of the form", () => {
  const form = read("wrong-judgement.yml");
  const { template, title, ...fields } = params(judgementReportURL("a/b", "https://h.example"));
  assert.ok(readdirSync(forms).includes(template));
  for (const id of Object.keys(fields)) assert.match(form, new RegExp(`- type: input\\n    id: ${id}\\n`), id);
});

test("the forms the site links to exist", () => {
  const linked = new Set();
  const site = new URL("../../site/", import.meta.url);
  const pages = readdirSync(site, { recursive: true }).filter((f) => f.endsWith(".html") || f.endsWith("sources.json"));
  for (const page of pages) {
    const text = readFileSync(new URL(page, site), "utf8");
    for (const [, file] of text.matchAll(/issues\/new\?template=([\w-]+\.yml)/g)) linked.add(file);
    // Every page with a footer offers the choice of forms there.
    const footer = text.split('<footer class="site">')[1];
    if (footer) assert.ok(footer.includes(`href="${ISSUES}/new/choose"`), `${page}: no report link in the footer`);
  }
  assert.deepEqual([...linked].sort(), ["overlay-organisation.yml", "remove-icon.yml", "shared-platform.yml", "wrong-judgement.yml"]);
  for (const file of linked) assert.ok(readdirSync(forms).includes(file), file);
});
