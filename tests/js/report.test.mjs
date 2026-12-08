// The links to the issue forms (site/assets/report.js) and the forms they open
// (.github/ISSUE_TEMPLATE/). Run with `node --test tests/js/*.test.mjs`.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { ISSUES, judgementReportURL } from "../../site/assets/report.js";

const forms = new URL("../../.github/ISSUE_TEMPLATE/", import.meta.url);
const read = (file) => readFileSync(new URL(file, forms), "utf8");

// The text of a field that is one Markdown code span and nothing else (CommonMark, Code spans):
// it ends at the first run of backticks as long as the one it starts with.
function spanText(field) {
  const fence = /^`+/.exec(field)?.[0];
  assert.ok(fence, `no code span: ${field}`);
  assert.ok(!/[\r\n]/.test(field), "a code span of one line");
  const closing = [...field.slice(fence.length).matchAll(/`+/g)].find((m) => m[0] === fence);
  assert.equal(closing?.index, field.length - 2 * fence.length, `the span ends early or never: ${field}`);
  const text = field.slice(fence.length, -fence.length);
  return /^ .* $/.test(text) && text.trim() ? text.slice(1, -1) : text;
}

// What GitHub receives: the address parsed again.
const params = (address) => Object.fromEntries(new URL(address).searchParams);

test("the report link opens the judgement form with the name and the remote URL filled in", () => {
  const address = judgementReportURL("com.example/mcp", "https://mcp.example.com/mcp");
  assert.equal(address, `${ISSUES}/new?template=wrong-judgement.yml&title=Wrong+judgement%3A+com.example%2Fmcp&server-name=%60com.example%2Fmcp%60&remote-url=%60https%3A%2F%2Fmcp.example.com%2Fmcp%60`);
});

test("every filled value arrives as it was, whatever it holds, in a code span", () => {
  const names = [
    "com.example/mcp",
    "io.github.some-one/a.b_c",
    "com.example/@scope/pkg",
    "jp.例え/サーバー",
    "com.example/a&labels=bug#x?y=1+2%20 z",
    "@user",
    "com.example/@org/team",
    "`@user`",
    "a`@user``@org/team```b",
    " @user ",
    "[x](https://h.example) **@user** <!-- #1 | > @org/team",
  ];
  const urls = [
    "https://mcp.example.com/mcp",
    "https://h.example/mcp?token=…&x=…",
    "https://h.example/s/…/mcp?…",
    "https://例え.jp/@a+b/{tenant}?q=…#",
    "https://h.example/@user",
    "https://h.example/`/@org/team",
  ];
  for (const name of names) {
    for (const url of urls) {
      const address = judgementReportURL(name, url);
      const filled = params(address);
      assert.deepEqual(Object.keys(filled), ["template", "title", "server-name", "remote-url"]);
      assert.equal(spanText(filled["server-name"]), name);
      assert.equal(spanText(filled["remote-url"]), url);
      // Nothing of a value is read as the address's own syntax.
      assert.match(address, /^[\x21-\x7e]+$/);
      assert.equal(address.split("?").length, 2);
      assert.equal(address.split("&").length, 4);
      assert.ok(!address.includes("#"));
    }
  }
});

test("a line break cannot end the code span", () => {
  const filled = params(judgementReportURL("a\r\n\r\n@user", "https://h.example/\u2028\n@org/team"));
  assert.equal(spanText(filled["server-name"]), "a @user");
  assert.equal(spanText(filled["remote-url"]), "https://h.example/ @org/team");
});

test("the title names the server only when the name cannot mention or format anything", () => {
  for (const name of ["com.example/mcp", "io.github.some-one/a.b_c"]) {
    assert.equal(params(judgementReportURL(name)).title, `Wrong judgement: ${name}`);
  }
  for (const name of ["@user", "com.example/@org/team", "a`b", "a **b**", "a#1", "jp.例え/サーバー"]) {
    assert.equal(params(judgementReportURL(name)).title, "Wrong judgement", name);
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
  assert.equal(filled["server-name"], "`com.example/mcp`");
  assert.ok(!("remote-url" in filled));
  assert.equal(filled.title, "Wrong judgement: com.example/mcp");
});

test("a long name leaves the form openable", () => {
  // Non-ASCII takes nine characters each in the address.
  const once = `jp.example/${"あ".repeat(600)}`;
  const never = `jp.example/${"あ".repeat(1000)}`;
  for (const url of [undefined, "https://h.example/mcp"]) {
    const address = judgementReportURL(once, url);
    assert.ok(address.length <= 6000);
    assert.equal(spanText(params(address)["server-name"]), once);
    assert.equal(params(address).title, "Wrong judgement");
    assert.equal(params(address)["remote-url"], url && `\`${url}\``);
    assert.deepEqual(params(judgementReportURL(never, url)), { template: "wrong-judgement.yml" });
  }
});

test("where the title or the remote URL would fit but not both, the remote URL stays", () => {
  const name = `com.example/${"a".repeat(2500)}`;
  const url = `https://h.example/${"b".repeat(1500)}`;
  const filled = params(judgementReportURL(name, url));
  assert.deepEqual(filled, { template: "wrong-judgement.yml", "server-name": `\`${name}\``, "remote-url": `\`${url}\`` });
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
