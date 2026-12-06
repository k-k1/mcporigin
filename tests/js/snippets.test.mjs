// Tests for site/assets/snippets.js: run with `node --test tests/js/` (cmd/mcporigin runs them too
// when node is installed). Each snippet is parsed back by an independent reader, so a quoting
// bug shows as a changed value, not as a changed string.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PLACEHOLDER, buildSnippets, clientName, needsConfirmation, shellQuote, tomlString, urlState } from "../../site/assets/snippets.js";

const HOSTILE = [
  "https://h.example/a'b",
  "https://h.example/$(touch pwned)",
  "https://h.example/`touch pwned`",
  "https://h.example/a b?x=1&y=2;touch pwned",
  'https://h.example/q"uote\\back',
  "https://h.example/'; touch pwned; echo '",
  "https://h.example/!history*glob?[x]{a,b}~",
  "https://h.example/\\u0041%27",
  "https://h.example/line\\",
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

test("claude mcp add: arguments survive a real shell untouched", () => {
  const dir = mkdtempSync(join(tmpdir(), "snip-"));
  try {
    for (const url of ["https://h.example/mcp", ...HOSTILE]) {
      const cmd = byId(buildSnippets("com.example/my-mcp", remote(url)), "claude-code").text;
      // `claude` is replaced by a function that prints its arguments NUL-separated.
      const res = spawnSync("sh", ["-c", `claude() { printf '%s\\0' "$@"; }\n${cmd}`], { cwd: dir, encoding: "utf8" });
      assert.equal(res.status, 0, `${url}: ${res.stderr}`);
      assert.deepEqual(res.stdout.split("\0").slice(0, -1), ["mcp", "add", "--transport", "http", "my-mcp", url], url);
    }
    assert.deepEqual(readdirSync(dir), [], "no command in a URL ran");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("shellQuote leaves safe words bare and closes single quotes", () => {
  assert.equal(shellQuote("https://h.example/mcp"), "https://h.example/mcp");
  assert.equal(shellQuote("a b"), "'a b'");
  assert.equal(shellQuote("it's"), "'it'\\''s'");
});

test("JSON snippets parse back to the exact structure and URL", () => {
  for (const url of ["https://h.example/mcp", ...HOSTILE, "https://h.example/☃?x=\"}]{"]) {
    const b = buildSnippets("com.example/my-mcp", remote(url));
    assert.deepEqual(JSON.parse(byId(b, "vscode").text), { servers: { "my-mcp": { type: "http", url } } });
    assert.deepEqual(JSON.parse(byId(b, "cursor").text), { mcpServers: { "my-mcp": { url } } });
    assert.deepEqual(JSON.parse(byId(b, "gemini").text), { mcpServers: { "my-mcp": { httpUrl: url } } });
  }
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

test("Codex TOML: strings escape quotes, backslashes and control characters", () => {
  for (const url of ["https://h.example/mcp", ...HOSTILE]) {
    const text = byId(buildSnippets("com.example/my-mcp", remote(url)), "codex").text;
    assert.deepEqual(readTomlSnippet(text), { name: "my-mcp", url });
    assert.equal(text.split("\n").length, 2, "the URL cannot add a line or a table");
  }
  assert.equal(tomlString('a"b\\c\u0001\u007f'), '"a\\"b\\\\c\\u0001\\u007F"');
});

test("Claude Desktop / claude.ai: the URL alone, as text", () => {
  const b = buildSnippets("com.example/my-mcp", remote("https://h.example/mcp?x=1"));
  assert.equal(byId(b, "claude-desktop").text, "https://h.example/mcp?x=1");
});

test("all six clients, in order, with the published URL and no credentials", () => {
  const b = buildSnippets("com.example/my-mcp", remote("https://h.example/mcp"));
  assert.deepEqual(b.snippets.map((s) => s.id), ["claude-code", "claude-desktop", "vscode", "cursor", "codex", "gemini"]);
  for (const s of b.snippets) {
    assert.ok(s.text.includes("https://h.example/mcp"), s.id);
    assert.ok(s.where && s.label, s.id);
    assert.doesNotMatch(s.text, /header|token|bearer|authorization|env/i, s.id);
  }
});

test("warning remotes are gated; other tiers are not", () => {
  assert.equal(needsConfirmation({ tier: "warning" }), true);
  for (const t of ["first-party", "third-party", "unconfirmed"]) assert.equal(needsConfirmation({ tier: t }), false, t);
  assert.equal(buildSnippets("a/b", remote("https://h.example/", "warning")).confirm, true);
  assert.equal(buildSnippets("a/b", remote("https://h.example/", "first-party")).confirm, false);
});

test("redacted URLs: the … never reaches a snippet; a placeholder and a flag do", () => {
  for (const url of ["https://h.example/mcp?token=…", "https://h.example/api/apps/…/functions/mcp", "https://h.example/mcp?…&x=…"]) {
    const b = buildSnippets("com.example/my-mcp", remote(url));
    assert.equal(b.usable, true);
    assert.equal(b.redacted, true, url);
    for (const s of b.snippets) {
      assert.ok(!s.text.includes("…"), `${s.id}: ${s.text}`);
      assert.ok(s.text.includes(PLACEHOLDER), s.id);
    }
  }
  assert.equal(buildSnippets("a/b", remote("https://h.example/mcp")).redacted, false);
});

test("unusable URLs give no snippets at all", () => {
  for (const url of ["…", "", undefined, null, 42, "not a url", "javascript:alert(1)", "file:///etc/passwd", "ftp://h.example/", "https://h.example/a\nb", "https://h.example/\u0000", "//h.example/mcp"]) {
    const b = buildSnippets("a/b", remote(url));
    assert.equal(b.usable, false, String(url));
    assert.deepEqual(b.snippets, []);
  }
  assert.deepEqual(urlState("http://localhost:3000/mcp"), { usable: true, redacted: false, url: "http://localhost:3000/mcp" });
});
