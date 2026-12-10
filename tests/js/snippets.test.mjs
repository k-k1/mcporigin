// Tests for site/assets/snippets.js: run with `node --test tests/js/` (cmd/mcporigin runs them too
// when node is installed). Each snippet is parsed back by an independent reader, so a quoting
// bug shows as a changed value, not as a changed string.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PLACEHOLDER, buildSnippets, canSetUpClient, clientName, clientNames, jsonText, shellQuote, tomlString, urlState } from "../../site/assets/snippets.js";

// Raw strings that are hostile to a shell, JSON or TOML. Escaping is tested on them directly,
// apart from URL validation (which refuses or encodes most of them before they reach a snippet).
const HOSTILE = [
  "https://h.example/a'b",
  "https://h.example/$(touch pwned)",
  "https://h.example/`touch pwned`",
  "https://h.example/a b?x=1&y=2;touch pwned",
  'https://h.example/q"uote\\back',
  "https://h.example/'; touch pwned; echo '",
  "https://h.example/!history*glob?[x]{a,b}~",
  "https://h.example/${HOME}\\",
  "it's \"quoted\" \\ \u0001 \u007f \u00e9 \u2603",
];

const remote = (url, tier = "third-party") => ({ index: 0, url, tier });
const byId = (built, id) => built.snippets.find((s) => s.id === id);

test("clientName: sanitising, collapse, trim, length, fallback", () => {
  assert.equal(clientName("com.example/My-MCP"), "my-mcp");
  assert.equal(clientName("io.github.user/some__server..v2"), "some-server-v2");
  assert.equal(clientName("com.example/--x--"), "x");
  assert.equal(clientName("no-slash.example"), "no-slash-example");
  assert.equal(clientName("com.example/"), "com-example"); // empty name part: the whole name
  assert.equal(clientName("com.example/日本語"), "com-example"); // nothing ASCII left in the part
  assert.equal(clientName("日本語"), "mcp-server");
  assert.equal(clientName(""), "mcp-server");
  assert.equal(clientName(undefined), "mcp-server");
  assert.equal(clientName("$(rm -rf /)'`\"\\"), "rm-rf");
  assert.equal(clientName("-rf"), "rf"); // never an option
  assert.equal(clientName("a/__proto__"), "proto");
  const long = clientName("x/" + "ab-".repeat(30));
  assert.ok(long.length <= 40 && !long.endsWith("-"), long);
  for (const n of ["A/B C", "é/ü", "x/" + "9".repeat(80), "/", "..", "a/b/c"]) {
    assert.match(clientName(n), /^[a-z0-9]+(-[a-z0-9]+)*$/, n);
    assert.ok(clientName(n).length <= 40);
  }
});


function shellArgs(cmd, dir) {
  // `claude` and `agy` are replaced by a function that prints its arguments NUL-separated.
  const res = spawnSync("sh", ["-c", `claude() { printf '%s\\0' "$@"; }\nagy() { claude "$@"; }\n${cmd}`], { cwd: dir, encoding: "utf8" });
  assert.equal(res.status, 0, res.stderr);
  return res.stdout.split("\0").slice(0, -1);
}

test("shellQuote: every hostile string comes out of a real shell as one unchanged argument", () => {
  const dir = mkdtempSync(join(tmpdir(), "snip-"));
  try {
    for (const raw of HOSTILE) assert.deepEqual(shellArgs(`claude ${shellQuote(raw)}`, dir), [raw], raw);
    assert.deepEqual(readdirSync(dir), [], "nothing in a string ran");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("shellQuote leaves safe words bare and closes single quotes", () => {
  assert.equal(shellQuote("https://h.example/mcp"), "https://h.example/mcp");
  assert.equal(shellQuote("a b"), "'a b'");
  assert.equal(shellQuote("it's"), "'it'\\''s'");
});

test("jsonText: hostile strings parse back unchanged", () => {
  for (const raw of HOSTILE) assert.deepEqual(JSON.parse(jsonText({ k: { url: raw } })), { k: { url: raw } }, raw);
});

// A reader for the one TOML shape the snippet has: a table header and one basic-string value.
function readTomlSnippet(text) {
  const m = /^\[mcp_servers\.([A-Za-z0-9_-]+)\]\nurl = "((?:[^"\\\n]|\\.)*)"$/.exec(text);
  assert.ok(m, `not the expected TOML shape: ${text}`);
  const value = m[2].replace(/\\(u[0-9A-F]{4}|.)/g, (_, e) => {
    if (e[0] === "u") return String.fromCodePoint(parseInt(e.slice(1), 16));
    assert.ok(`"\\`.includes(e), `unexpected escape \\${e}`);
    return e;
  });
  return { name: m[1], url: value };
}

test("tomlString: hostile strings read back unchanged and stay on one line", () => {
  for (const raw of HOSTILE) {
    const text = `[mcp_servers.x]\nurl = ${tomlString(raw)}`;
    assert.deepEqual(readTomlSnippet(text), { name: "x", url: raw }, raw);
    assert.equal(text.split("\n").length, 2);
  }
  assert.equal(tomlString('a"b\\c\u0001\u007f'), '"a\\"b\\\\c\\u0001\\u007F"');
});

test("snippets: a URL with shell-special but valid characters survives every format", () => {
  const url = "https://h.example/a'b$x;y!z*/p?k='v&w=$(id)";
  const urlOnlyDollar = "https://h.example/a'b$;y!z*/p?k='v&w=$(id)";
  const dir = mkdtempSync(join(tmpdir(), "snip-"));
  try {
    const b = buildSnippets("com.example/my-mcp", remote(url));
    assert.equal(b.snippets.find((s) => s.id === "claude-code").blocked, null);
    assert.deepEqual(shellArgs(byId(b, "claude-code").text, dir), ["mcp", "add", "--transport", "http", "my-mcp", url]);
    assert.deepEqual(JSON.parse(byId(b, "vscode").text), { servers: { "my-mcp": { type: "http", url } } });
    assert.deepEqual(JSON.parse(byId(b, "cursor").text), { mcpServers: { "my-mcp": { url } } });
    assert.equal(byId(b, "antigravity").text, null); // "$x" looks like a variable
    const noVar = byId(buildSnippets("com.example/my-mcp", remote(urlOnlyDollar)), "antigravity");
    assert.deepEqual(shellArgs(noVar.text, dir), ["mcp", "add", "my-mcp", urlOnlyDollar]);
    assert.deepEqual(readTomlSnippet(byId(b, "codex").text), { name: "my-mcp", url });
    assert.equal(byId(b, "claude-desktop").text, url);
    assert.deepEqual(readdirSync(dir), []);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("urlState: valid URLs pass, normalised only by percent-encoding", () => {
  const ok = (u, want = u) => assert.equal(urlState(u).url, want, u);
  ok("https://h.example");
  ok("https://h.example/");
  ok("http://localhost:3000/mcp");
  ok("https://h.example/a/b/?x=1&y=2");
  ok("https://[::1]:8443/mcp");
  ok("https://h.example/%E3%81%82?q=%20");
  ok("https://h.example/a{b}c", "https://h.example/a%7Bb%7Dc");
  ok("https://h.example/a\"b\\c^d|e`f<g>h[i]", "https://h.example/a%22b%5Cc%5Ed%7Ce%60f%3Cg%3Eh%5Bi%5D");
  ok("https://h.example/\u00e9?k=\u2603", "https://h.example/%C3%A9?k=%E2%98%83");
  assert.deepEqual(urlState("https://h.example:8443/x"), { usable: true, redacted: false, url: "https://h.example:8443/x", https: true, port: "8443" });
});

test("urlState: client variable expressions cannot survive as ${...}", () => {
  for (const u of ["https://h.example/${HOME}/mcp", "https://h.example/mcp?k=${env:SECRET}", "https://h.example/mcp?${TOKEN}=1", "https://h.example/${input:x}", "https://h.example/${SECRET:-x}"]) {
    const s = urlState(u);
    assert.equal(s.usable, true, u);
    assert.ok(!s.url.includes("${") && !s.url.includes("{") && !s.url.includes("}"), s.url);
    assert.ok(s.url.includes("%7B") && s.url.includes("%7D"), s.url);
    assert.equal(s.redacted, false);
    for (const sn of buildSnippets("a/b", remote(u)).snippets) if (sn.text) assert.ok(!sn.text.includes("${"), sn.id);
  }
});

test("urlState: the scheme is case-insensitive and lower-cased", () => {
  assert.equal(urlState("HTTPS://sample.example/mcp").url, "https://sample.example/mcp");
  assert.equal(urlState("Http://sample.example/mcp").https, false);
  assert.equal(urlState("HtTpS://sample.example/mcp").https, true);
  assert.equal(urlState("https://sample.example:0443/mcp").port, "443");
});

test("Antigravity CLI: an agy mcp add line, quoted as the Claude Code one", () => {
  const plain = byId(buildSnippets("com.atlassian/atlassian-mcp-server", remote("https://mcp.atlassian.com/v2/mcp")), "antigravity");
  assert.equal(plain.label, "Antigravity CLI");
  assert.equal(plain.lang, "sh");
  assert.equal(plain.text, "agy mcp add atlassian-mcp-server https://mcp.atlassian.com/v2/mcp");
  const quoted = byId(buildSnippets("a/b", remote("https://h.example/mcp?x=1&y=2")), "antigravity");
  assert.equal(quoted.text, "agy mcp add b 'https://h.example/mcp?x=1&y=2'");
});

test("Antigravity CLI: the note names the file and serverUrl, and httpUrl for Gemini CLI", () => {
  for (const lang of ["en", "ja"]) {
    const { where } = byId(buildSnippets("a/b", remote("https://h.example/mcp"), lang), "antigravity");
    for (const part of ["POSIX", "~/.gemini/config/mcp_config.json", ".agents/mcp_config.json", "serverUrl", "Gemini CLI", ".gemini/settings.json", "httpUrl"]) assert.ok(where.includes(part), `${lang} ${part}`);
  }
});

test("Antigravity CLI: ${NAME} is safe because its braces are encoded", () => {
  const a = byId(buildSnippets("a/b", remote("https://h.example/${HOME}")), "antigravity");
  assert.equal(a.text, "agy mcp add b 'https://h.example/$%7BHOME%7D'");
});

test("Antigravity CLI: a URL with $NAME gets no snippet; other $ stays as published", () => {
  for (const u of ["https://h.example/$HOME/mcp", "https://h.example/mcp?k=$SECRET&x=$A$B", "https://h.example/$_x", "https://h.example/a$1"]) {
    const a = byId(buildSnippets("a/b", remote(u)), "antigravity");
    assert.equal(a.text, null, u);
    assert.match(a.blocked, /environment/, u);
    for (const id of ["claude-code", "vscode", "cursor", "codex"]) assert.notEqual(byId(buildSnippets("a/b", remote(u)), id).text, null, id);
  }
  const dir = mkdtempSync(join(tmpdir(), "snip-"));
  try {
    for (const u of ["https://h.example/mcp$", "https://h.example/a$/b", "https://h.example/mcp?k=$&x=$-1", "https://h.example/$$"]) {
      const a = byId(buildSnippets("a/b", remote(u)), "antigravity");
      assert.equal(a.blocked, null, u);
      assert.deepEqual(shellArgs(a.text, dir), ["mcp", "add", "b", u], "the URL is not changed");
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("urlState: refuses what the URL parser would only repair", () => {
  for (const u of ["https:///h.example/mcp", "https:/h.example/mcp", "https://h.example/a b", " https://h.example/", "https://h.example/ ", "https://h.example/a\tb", "https://user@h.example/", "https://user:pw@h.example/", "https://h.example/#frag", "https://h.example/%zz", "https://h.example/%", "https://h.example/a%2", "https://h.example:99999999/", "https://h.example:port/", "https://h.example\\@evil.example/", "https://h.example/\ud800", "//h.example/mcp", "https://", "https://:8443/", "https://h .example/"]) {
    assert.equal(urlState(u).usable, false, JSON.stringify(u));
  }
});

test("urlState: … is replaced only as a whole segment, key, value or item", () => {
  const red = (u, want) => {
    const s = urlState(u);
    assert.equal(s.usable, true, u);
    assert.equal(s.redacted, true, u);
    assert.equal(s.url, want, u);
  };
  red("https://h.example/mcp?token=…", `https://h.example/mcp?token=${PLACEHOLDER}`);
  red("https://h.example/api/apps/…/functions/mcp", `https://h.example/api/apps/${PLACEHOLDER}/functions/mcp`);
  red("https://h.example/mcp?…", `https://h.example/mcp?${PLACEHOLDER}`);
  red("https://h.example/mcp?…=1&x=…&…", `https://h.example/mcp?${PLACEHOLDER}=1&x=${PLACEHOLDER}&${PLACEHOLDER}`);
  for (const u of ["https://ex…ample.test/mcp", "https://…/mcp", "https://h.example:…/", "https://h.example/v1…beta", "https://h.example/a…", "https://h.example/…/…x", "https://h.example/mcp?k=a…b", "https://h.example/mcp?a…=1", "https://h.example/mcp#…", "https://u…@h.example/"]) {
    assert.equal(urlState(u).usable, false, u);
  }
  assert.equal(urlState("https://h.example/mcp").redacted, false);
});

test("Claude Desktop / claude.ai: only https on port 443; the other clients are unaffected", () => {
  const b = (u) => buildSnippets("com.example/my-mcp", remote(u));
  assert.equal(byId(b("https://h.example/mcp"), "claude-desktop").blocked, null);
  assert.equal(byId(b("https://h.example:443/mcp"), "claude-desktop").blocked, null);
  assert.equal(byId(b("https://h.example/mcp"), "claude-desktop").text, "https://h.example/mcp");
  assert.equal(byId(b("https://sample.example:0443/mcp"), "claude-desktop").blocked, null);
  assert.equal(byId(b("HTTPS://sample.example/mcp"), "claude-desktop").text, "https://sample.example/mcp");
  for (const u of ["https://h.example:8443/mcp", "http://h.example/mcp", "http://h.example:443/mcp"]) {
    const x = b(u);
    const d = byId(x, "claude-desktop");
    assert.equal(d.text, null, u);
    assert.match(d.blocked, /port 443|https/, u);
    for (const id of ["claude-code", "vscode", "cursor", "codex", "antigravity"]) assert.ok(byId(x, id).text.includes(u.replace(/%/g, "")), `${id} ${u}`);
  }
});

test("the client picker includes all formats and a generic URL fallback", () => {
  const b = buildSnippets("com.example/my-mcp", remote("https://h.example/mcp"));
  assert.deepEqual(b.snippets.map((s) => s.id), ["claude-desktop", "chatgpt", "claude-code", "vscode", "cursor", "codex", "antigravity", "other"]);
  for (const s of b.snippets) {
    assert.ok(s.text.includes("https://h.example/mcp"), s.id);
    assert.ok(s.where && s.label, s.id);
    assert.doesNotMatch(s.text, /header|token|bearer|authorization|env/i, s.id);
  }
});

test("Claude prefill uses the chosen address and ChatGPT opens Plugins with manual URL copy", () => {
  const endpoint = "https://h.example/one/mcp?one=1&two=%2F";
  const b = buildSnippets("com.example/mcp", remote(endpoint), "en", { displayName: "Example & 名前" });
  const claude = new URL(byId(b, "claude-desktop").href);
  assert.equal(claude.origin + claude.pathname, "https://claude.ai/customize/connectors");
  assert.deepEqual(Object.fromEntries(claude.searchParams), {
    modal: "add-custom-connector", connectorName: "Example & 名前", connectorUrl: endpoint,
  });
  assert.equal(byId(b, "claude-desktop").text, endpoint);
  assert.equal(byId(b, "chatgpt").href, "https://chatgpt.com/plugins");
  assert.equal(byId(b, "chatgpt").text, endpoint);
  assert.equal(byId(b, "claude-code").href, null);
  assert.equal(byId(buildSnippets("com.example/mcp", remote("http://h.example/mcp")), "chatgpt").href, null);
});

test("Claude never prefills a template or an endpoint the client refuses", () => {
  for (const address of ["https://h.example/…", "https://h.example/mcp?k=…", "https://h.example/{id}/mcp",
    "http://h.example/mcp", "https://h.example:8443/mcp"]) {
    const b = buildSnippets("com.example/mcp", remote(address));
    assert.equal(byId(b, "claude-desktop").href, null, address);
  }
});

test("client settings keys stay distinct within a group and preserve the old single key", () => {
  const first = remote("https://host.example/mcp?q=…");
  const second = { ...first, index: 1 };
  const third = { ...first, index: 2, url: "https://host.example/mcp-2" };
  assert.equal(clientNames("com.example/my-mcp", [first]).get(first.index), "my-mcp");
  const names = clientNames("com.example/my-mcp", [first, second, third]);
  assert.equal(new Set(names.values()).size, 3);
  assert.ok([...names.values()].every((name) => clientName(name) === name));
  assert.equal(clientNames("com.cloudflare.mcp/mcp", [
    { ...first, url: "https://docs.mcp.cloudflare.com/mcp" },
    { ...second, url: "https://browser.mcp.cloudflare.com/mcp" },
  ]).get(1), "cloudflare-browser");
});

test("client keys for shared long prefixes stay with their URLs after a Registry reorder", () => {
  const common = "https://host.example/api/endpoint-with-shared-prefix/";
  const first = { index: 0, url: common + "first" };
  const second = { index: 1, url: common + "second" };
  const before = clientNames("com.example/mcp", [first, second]);
  const after = clientNames("com.example/mcp", [{ ...second, index: 0 }, { ...first, index: 1 }]);
  assert.notEqual(before.get(0), before.get(1));
  assert.equal(before.get(0), after.get(1));
  assert.equal(before.get(1), after.get(0));
});

test("Registry variables are named and copied as a substitution template", () => {
  const address = "https://example.com/{workspace}/mcp/{workspace}?tenant={tenant-id}&q=…";
  const b = buildSnippets("com.example/mcp", remote(address));
  assert.deepEqual([...b.variables], [["workspace", "YOUR_VALUE_1"], ["tenant-id", "YOUR_VALUE_2"]]);
  const template = "https://example.com/YOUR_VALUE_1/mcp/YOUR_VALUE_1?tenant=YOUR_VALUE_2&q=YOUR_VALUE";
  assert.equal(byId(b, "chatgpt").text, template);
  assert.equal(byId(b, "claude-desktop").href, null);
  assert.equal(byId(b, "chatgpt").href, "https://chatgpt.com/plugins");
  assert.equal(byId(b, "other").text, template);
  assert.equal(readTomlSnippet(byId(b, "codex").text).url, template);
});

test("client setup requires an active, first-party endpoint with a complete HTTPS URL", () => {
  const name = "com.example/mcp";
  const full = { ...remote("https://h.example/mcp", "first-party"), urlUnchanged: true };
  assert.equal(canSetUpClient("active", name, full), true);
  for (const urlUnchanged of [undefined, false, "true"]) {
    assert.equal(canSetUpClient("active", name, { ...full, urlUnchanged }), false);
  }
  for (const tier of ["third-party", "unconfirmed", "warning", "verified", undefined]) {
    assert.equal(canSetUpClient("active", name, { ...full, tier }), false, tier);
  }
  for (const status of ["deprecated", "deleted", "unknown", undefined]) {
    assert.equal(canSetUpClient(status, name, full), false, status);
  }
  for (const url of ["https://h.example/?tools=…", "https://h.example/…/mcp", "https://h.example/{tenant}/mcp",
    "https://{tenant}.example/mcp", "https://h.example/?tools={tools}", "http://h.example/mcp", "invalid", undefined]) {
    assert.equal(canSetUpClient("active", name, { ...full, url }), false, url);
  }
  const encoded = { ...full, url: "https://h.example/%7Bliteral%7D/mcp" };
  assert.equal(canSetUpClient("active", name, encoded), true, "encoded literal braces");
  assert.equal(canSetUpClient("active", "com.cloudflare.mcp/mcp", { ...full, url: "https://docs.mcp.cloudflare.com/mcp" }), true);
  assert.equal(canSetUpClient("active", "com.cloudflare.mcp/mcp", { ...full, url: "https://observability.mcp.cloudflare.com/mcp" }), false);
});

test("unusable URLs give no snippets at all", () => {
  for (const url of ["…", "", undefined, null, 42, "not a url", "javascript:alert(1)", "file:///etc/passwd", "ftp://h.example/", "https://h.example/a\nb", "https://h.example/\u0000", "//h.example/mcp"]) {
    const b = buildSnippets("a/b", remote(url));
    assert.equal(b.usable, false, String(url));
    assert.deepEqual(b.snippets, []);
  }
});
