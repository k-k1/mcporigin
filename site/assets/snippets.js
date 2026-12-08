// Builders for the client configuration snippets on a server page. Pure functions: no DOM, no
// network, so they run under `node --test` (tests/js/). The page displays them in snippet-panel.js.
//
// Every snippet carries the remote URL as published (redacted, SPEC.md "Redaction"), nothing else:
// no header, no token, no environment variable. Each client's format was checked against its
// current official documentation on 2026-12-06 (Antigravity CLI on 2026-12-07):
//
//   Claude Code     https://code.claude.com/docs/en/mcp
//                   `claude mcp add --transport http <name> <url>` (a `--transport http` server is
//                   Streamable HTTP; the page marks SSE as deprecated).
//   Claude Desktop  https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp
//   / claude.ai     No configuration file: Customize > Connectors > "+ Add" > "Add custom connector",
//                   then the remote MCP server URL. (A remote server is brokered by Anthropic's
//                   servers, so it must be public and on port 443; the snippet says so.)
//                   https://claude.com/docs/connectors/building/directory-vs-custom#share-an-install-link
//   ChatGPT        https://developers.openai.com/api/docs/guides/custom-mcp-server
//                   Plugins > + > Add custom MCP server, then paste the public HTTPS endpoint.
//   VS Code         https://code.visualstudio.com/docs/copilot/reference/mcp-configuration
//                   `.vscode/mcp.json`: {"servers": {"<name>": {"type": "http", "url": "…"}}}
//                   (`http` is Streamable HTTP, with a fallback to SSE.)
//   Cursor          https://cursor.com/docs/context/mcp
//                   `.cursor/mcp.json` or `~/.cursor/mcp.json`: {"mcpServers": {"<name>": {"url": "…"}}}
//   Codex CLI       https://developers.openai.com/codex/mcp
//                   `~/.codex/config.toml` or `.codex/config.toml`: [mcp_servers.<name>] url = "…"
//                   (a Streamable HTTP server is the one with `url`.)
//   Antigravity CLI https://antigravity.google/docs/mcp/?tab=cli
//                   `agy mcp add <name> <url>` adds to `~/.gemini/config/mcp_config.json`; an
//                   http(s) target is detected as `http`. By hand: `mcpServers.<name>.serverUrl`
//                   there or in `<workspace>/.agents/mcp_config.json` (`httpUrl` is not supported).
//   Gemini CLI      https://github.com/google-gemini/gemini-cli/blob/main/docs/tools/mcp-server.md
//   (note only)     `.gemini/settings.json`: `mcpServers.<name>.httpUrl`. No tab: since 2026-06-18
//                   it serves only Enterprise/Standard licences and paid API keys
//                   (https://github.com/google-gemini/gemini-cli/discussions/27274).
//
// Only streamable-http remotes get snippets, which is all the feed reads. Every client above can
// take a remote URL, so none is left out.

import { strings } from "./i18n/index.js";
import { endpointAddress, endpointMetadata } from "./remote-display.js";

// The text the snippet UI shows (headings, notes, where a snippet goes, why a client is refused) is
// in i18n/en.js and ja.js, under `snippets`. What a snippet copies is built below and is the same
// in every language: only a snippet's explanation is translated, never its text.

/** PLACEHOLDER stands where the feed has `…`. It is plain ASCII, so it cannot be mistaken for
 * the feed's own text, and it fails visibly (an unknown value) if left in. */
export const PLACEHOLDER = "YOUR_VALUE";

const NAME_MAX = 40;
const NAME_FALLBACK = "mcp-server";

/** clientName derives the name a client config uses from a registry name ("com.example/my-mcp").
 * Rules: take the part after the last "/" (the registry's name part; the whole name when that part
 * is empty after cleaning), lower-case it, replace each run of characters outside [a-z0-9] with one
 * "-", trim "-" from both ends, cut to 40 characters and trim a trailing "-" again; an empty result
 * is "mcp-server". The result matches /^[a-z0-9]+(-[a-z0-9]+)*$/, so it needs no quoting in a
 * shell, a TOML bare key or a JSON key, and never starts with "-" (an option to a CLI). */
export function clientName(serverName) {
  const clean = (s) =>
    String(s ?? "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "");
  const full = String(serverName ?? "");
  let name = clean(full.slice(full.lastIndexOf("/") + 1)) || clean(full);
  name = name.slice(0, NAME_MAX).replace(/-+$/g, "");
  return name || NAME_FALLBACK;
}

// A URL-derived FNV-1a identifier keeps generated names stable when remotes are reordered.
const utf8 = new TextEncoder();
function addressId(url) {
  let hash = 0xcbf29ce484222325n;
  for (const byte of utf8.encode(url)) hash = BigInt.asUintN(64, (hash ^ BigInt(byte)) * 0x100000001b3n);
  return hash.toString(36);
}

// Preserve existing single-remote keys. For multi-remote records, use a friendly provider key or
// a readable prefix with an address-specific identifier. Use the registry index only as a last
// resort when indistinguishable published URLs still need different keys.
export function clientNames(serverName, remotes) {
  const base = clientName(serverName);
  if (remotes.length === 1) return new Map([[remotes[0].index, base]]);

  const names = new Map();
  const entries = remotes.map((r) => {
    const id = addressId(r.url);
    const prefix = clientName(`${base.slice(0, 16)}-${endpointAddress(r.url)}`).slice(0, NAME_MAX - id.length - 1).replace(/-+$/, "");
    return { remote: r, key: endpointMetadata(serverName, r.url)?.key || `${prefix}-${id}` };
  }).sort((a, b) => a.remote.url < b.remote.url ? -1 : a.remote.url > b.remote.url ? 1 : a.remote.index - b.remote.index);
  const reserved = new Set(entries.map(({ key }) => key));
  const used = new Set();
  for (const { remote: r, key: candidate } of entries) {
    let key = candidate;
    if (used.has(key)) {
      const prefix = key;
      let n = r.index + 1;
      do {
        const suffix = `-${n++}`;
        key = prefix.slice(0, NAME_MAX - suffix.length).replace(/-+$/, "") + suffix;
      } while (reserved.has(key) || used.has(key));
    }
    used.add(key);
    names.set(r.index, key);
  }
  return names;
}

/** shellQuote quotes one word for a POSIX shell. Only characters that are safe bare are left as
 * they are; everything else goes in single quotes, where only "'" needs closing, escaping and
 * reopening. Inside single quotes `$`, backticks, `\`, spaces and "!" are inert. */
export function shellQuote(s) {
  if (/^[A-Za-z0-9_@%+=:,./-]+$/.test(s)) return s;
  return "'" + s.replaceAll("'", "'\\''") + "'";
}

/** tomlString writes a TOML basic string: `\` and `"` escaped, control characters as \uXXXX. */
export function tomlString(s) {
  let out = '"';
  for (const ch of s) {
    const c = ch.codePointAt(0);
    if (ch === '"') out += '\\"';
    else if (ch === "\\") out += "\\\\";
    else if (c < 0x20 || c === 0x7f) out += "\\u" + c.toString(16).toUpperCase().padStart(4, "0");
    else out += ch;
  }
  return out + '"';
}

/** jsonText writes a snippet's JSON: two-space indent, as an editor shows it. JSON.stringify
 * escapes quotes, backslashes and control characters. */
export function jsonText(v) {
  return JSON.stringify(v, null, 2);
}

// A character that may stand in a path segment or query as it is. Everything else printable is
// percent-encoded (as UTF-8), so a "{" cannot reach a client that expands "${...}" in a URL.
const URL_SAFE = /[A-Za-z0-9\-._~!$&'()*+,;=:@]/;

/** encodePart percent-encodes what is not URL-safe in one path segment or query part and keeps
 * valid %XX escapes. It returns null for a malformed escape or a lone surrogate. */
function encodePart(s, extra) {
  let out = "";
  for (let i = 0; i < s.length; ) {
    const ch = String.fromCodePoint(s.codePointAt(i));
    i += ch.length;
    if (ch === "%") {
      if (!/^%[0-9A-Fa-f]{2}/.test(s.slice(i - 1))) return null;
      out += "%";
    } else if (URL_SAFE.test(ch) || (extra && extra.includes(ch))) {
      out += ch;
    } else {
      try {
        out += encodeURIComponent(ch); // throws on a lone surrogate
      } catch {
        return null;
      }
    }
  }
  return out;
}

/** markerPart: the feed's "…" may replace a whole path segment, a whole query key, a whole query
 * value or a whole query item (SPEC.md "Redaction"); anywhere else it is not the feed's marker and
 * the URL is refused. Returns [text, wasRedacted] or null. */
function markerPart(s, extra) {
  if (s === "…") return [PLACEHOLDER, true];
  if (s.includes("…")) return null;
  const e = encodePart(s, extra);
  return e === null ? null : [e, false];
}

/** urlState says what a published remote URL can be used for. Only an explicit absolute http(s)
 * URL passes: scheme://host[:port][/path][?query], no userinfo, no fragment, no whitespace or
 * control character, no "…" except as a whole segment, key, value or item. Valid input is
 * normalised: characters outside the URL-safe set (including "{", "}" and non-ASCII) are
 * percent-encoded. `redacted` is true when a "…" was replaced, by the placeholder in `url`.
 * `https` and `port` (a string, "" when absent) are for the clients' own checks. Anything else is
 * `{usable: false}`. */
export function urlState(published) {
  const none = { usable: false, redacted: false, url: "", https: false, port: "" };
  if (typeof published !== "string" || /[\s\x00-\x1f\x7f-\x9f]/.test(published)) return none;
  const m = /^(https?):\/\/([^/?#]*)([^?#]*)(?:\?([^#]*))?$/i.exec(published);
  if (!m) return none;
  const [, rawScheme, authority, path, query] = m;
  const scheme = rawScheme.toLowerCase(); // RFC 3986 3.1: schemes are case-insensitive
  // The authority is a host and an optional port: no userinfo, no "…", no encoding games.
  const a = /^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9.\-]+)(?::([0-9]{1,5}))?$/.exec(authority);
  if (!a) return none;
  try {
    if (!new URL(`${scheme}://${authority}`).hostname) return none;
  } catch {
    return none;
  }
  let redacted = false;
  let out = `${scheme}://${authority}`;
  if (path !== "") {
    const segs = [];
    for (const seg of path.slice(1).split("/")) {
      const p = markerPart(seg, "");
      if (!p) return none;
      redacted ||= p[1];
      segs.push(p[0]);
    }
    out += "/" + segs.join("/");
  }
  if (query !== undefined) {
    const items = [];
    for (const item of query.split("&")) {
      if (item === "…") { // a whole item (a bare key, or one that could not be judged)
        redacted = true;
        items.push(PLACEHOLDER);
        continue;
      }
      const eq = item.indexOf("=");
      const parts = eq < 0 ? [item] : [item.slice(0, eq), item.slice(eq + 1)];
      const enc = [];
      for (const part of parts) {
        const p = markerPart(part, "/?");
        if (!p) return none;
        redacted ||= p[1];
        enc.push(p[0]);
      }
      items.push(enc.join("="));
    }
    out += "?" + items.join("&");
  }
  return { usable: true, redacted, url: out, https: scheme === "https", port: a[2] === undefined ? "" : String(Number(a[2])) };
}

function claudeLink(name, endpoint) {
  const url = new URL("https://claude.ai/customize/connectors");
  url.search = new URLSearchParams({ modal: "add-custom-connector", connectorName: name, connectorUrl: endpoint });
  return url.href;
}

/** CLIENTS defines the order in the picker. `build(name, url)` returns the text to
 * copy, in every language alike. `refuse(url)` returns why the client cannot take the URL as a
 * message key of strings().snippets.refuse (with its argument), or null; where the snippet goes is
 * strings().snippets.where[id]. `link` optionally opens the client's setup. */
export const CLIENTS = [
  {
    id: "claude-desktop",
    label: "Claude.ai / Claude Desktop",
    lang: "text",
    // The connection is made from Anthropic's servers to https on the standard port.
    refuse: (u) => (!u.https ? ["needsHttps"] : u.port && u.port !== "443" ? ["port", u.port] : null),
    build: (_name, url) => url,
    prefilled: true,
    link: claudeLink,
  },
  {
    id: "chatgpt",
    label: "ChatGPT",
    lang: "text",
    refuse: (u) => u.https ? null : ["chatgptHttps"],
    build: (_name, url) => url,
    link: () => "https://chatgpt.com/plugins",
  },
  {
    id: "claude-code",
    label: "Claude Code",
    lang: "sh",
    build: (name, url) => `claude mcp add --transport http ${shellQuote(name)} ${shellQuote(url)}`,
  },
  {
    id: "vscode",
    label: "VS Code",
    lang: "json",
    build: (name, url) => jsonText({ servers: { [name]: { type: "http", url } } }),
  },
  {
    id: "cursor",
    label: "Cursor",
    lang: "json",
    build: (name, url) => jsonText({ mcpServers: { [name]: { url } } }),
  },
  {
    id: "codex",
    label: "Codex CLI",
    lang: "toml",
    build: (name, url) => `[mcp_servers.${name}]\nurl = ${tomlString(url)}`,
  },
  {
    id: "antigravity",
    label: "Antigravity CLI",
    lang: "sh",
    // The Antigravity docs (above) say nothing either way about expanding $NAME in mcp_config.json
    // or in `agy mcp add`. Gemini CLI, which the note also serves, does replace it with the user's
    // environment value (packages/cli/src/utils/envVarResolver.ts: /\$(\w+)/), so a URL with that
    // form gets no snippet. ${NAME} is already percent-encoded here, and rewriting "$" as %24 would
    // change the URL (RFC 3986 2.2); any other "$" is left as published.
    refuse: (u) => (/\$\w/.test(u.url) ? ["envVar"] : null),
    build: (name, url) => `agy mcp add ${shellQuote(name)} ${shellQuote(url)}`,
  },
  { id: "other", lang: "text", build: (_name, url) => url },
];

/** KNOWN_TIERS are the tiers a snippet is offered for at once. Any other value (a warning, a
 * missing or an unknown tier from older or newer data) goes through the gate. */
const KNOWN_TIERS = ["first-party", "third-party", "unconfirmed"];

/** gateOf says why a remote's snippets wait for an explicit "show anyway": "warning" for the
 * warning tier, "unknown" when the tier is missing or not one this page knows, else null. */
export function gateOf(remote) {
  const t = remote?.tier;
  if (t === "warning") return "warning";
  return KNOWN_TIERS.includes(t) ? null : "unknown";
}

export function needsConfirmation(remote) {
  return gateOf(remote) !== null;
}

/** buildSnippets returns what the page shows for one remote: its state and, when usable, one
 * entry per client, explained in `lang` (the page's by default). A client that cannot take this URL
 * has `blocked` (the reason) and no text. It
 * never throws on hostile input; an unusable URL yields no snippets. */
export function buildSnippets(serverName, remote, lang, { configName, displayName } = {}) {
  const t = strings(lang).snippets;
  const state = urlState(remote?.url);
  const name = clientName(configName ?? serverName);
  const gate = gateOf(remote);
  const confirm = gate !== null;
  if (!state.usable) return { name, usable: false, redacted: false, variables: new Map(), confirm, gate, snippets: [] };
  const variables = new Map();
  // The Registry uses {variable} for URL substitution. Replace those slots with plain
  // placeholders, leaving shell-style ${...} and literal escaped braces to urlState.
  const placeholders = remote.url.replace(/\{([\w.-]+)\}/g, (token, variable, offset) => {
    if (remote.url[offset - 1] === "$") return token;
    if (!variables.has(variable)) variables.set(variable, `${PLACEHOLDER}_${variables.size + 1}`);
    return variables.get(variable);
  });
  const url = variables.size ? urlState(placeholders).url : state.url;
  const template = state.redacted || /[{}]/.test(remote.url);
  const title = displayName || serverName || name;
  const publisher = endpointMetadata(serverName, remote.url)?.publisher;
  const connectorName = publisher && !title.startsWith(publisher + " ") ? `${publisher} ${title}` : title;
  return {
    name,
    usable: true,
    redacted: state.redacted,
    variables,
    confirm,
    gate,
    snippets: CLIENTS.map((c) => {
      const why = c.refuse ? c.refuse(state) : null;
      const message = why ? (typeof t.refuse[why[0]] === "function" ? t.refuse[why[0]](...why.slice(1)) : t.refuse[why[0]]) : null;
      const href = why || (c.prefilled && template) ? null : c.link?.(connectorName, state.url) ?? null;
      const help = href && c.prefilled ? t.prefilled : t.where[c.id];
      const where = typeof help === "function" ? help(t.posixShell) : help;
      return { id: c.id, label: c.label || t.other, where, lang: c.lang, blocked: message, text: why ? null : c.build(name, url),
        href, linkLabel: href ? t.links[c.id] : null };
    }),
  };
}
