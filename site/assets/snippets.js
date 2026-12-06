// Builders for the client configuration snippets on a server page. Pure functions: no DOM, no
// network, so they run under `node --test` (tests/js/). The page that shows them is snippet-panel.js.
//
// Every snippet carries the remote URL as published (redacted, SPEC.md "Redaction"), nothing else:
// no header, no token, no environment variable. Each client's format was checked against its
// current official documentation on 2026-12-06:
//
//   Claude Code     https://code.claude.com/docs/en/mcp
//                   `claude mcp add --transport http <name> <url>` (a `--transport http` server is
//                   Streamable HTTP; the page marks SSE as deprecated).
//   Claude Desktop  https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp
//   / claude.ai     No configuration file: Customize > Connectors > "+ Add" > "Add custom connector",
//                   then the remote MCP server URL. (A remote server is brokered by Anthropic's
//                   servers, so it must be public and on port 443; the snippet says so.)
//   VS Code         https://code.visualstudio.com/docs/copilot/reference/mcp-configuration
//                   `.vscode/mcp.json`: {"servers": {"<name>": {"type": "http", "url": "…"}}}
//                   (`http` is Streamable HTTP, with a fallback to SSE.)
//   Cursor          https://cursor.com/docs/context/mcp
//                   `.cursor/mcp.json` or `~/.cursor/mcp.json`: {"mcpServers": {"<name>": {"url": "…"}}}
//   Codex CLI       https://developers.openai.com/codex/mcp
//                   `~/.codex/config.toml` or `.codex/config.toml`: [mcp_servers.<name>] url = "…"
//                   (a Streamable HTTP server is the one with `url`.)
//   Gemini CLI      https://github.com/google-gemini/gemini-cli/blob/main/docs/tools/mcp-server.md
//                   `.gemini/settings.json` or `~/.gemini/settings.json`: `mcpServers.<name>.httpUrl`
//                   is the Streamable HTTP endpoint (`url` would mean SSE).
//
// Only streamable-http remotes get snippets, which is all the feed reads. Every client above can
// take a remote URL, so none is left out.

/** PLACEHOLDER stands where the feed has `…`. It is plain ASCII, so it cannot be mistaken for
 * the feed's own text, and it fails visibly (an unknown value) if left in. */
export const PLACEHOLDER = "YOUR_VALUE";

/** All text the snippet UI shows, in one place (a later change can translate it). */
export const STRINGS = {
  heading: "Add this server to your client",
  clientsLabel: "Client",
  copy: "Copy",
  copyTemplate: "Copy template",
  copied: "Copied",
  copiedAnnounce: (label) => `Copied the ${label} snippet to the clipboard.`,
  copyFailedAnnounce: "Could not copy automatically. The text is selected: press Ctrl+C or Cmd+C.",
  showAnyway: "Show anyway",
  unknownTitle: "mcporigin cannot tell what this remote is",
  unknownBody:
    "Its tier is missing or not one this page knows, so nothing says it is safe to add. Check the host shown above and the facts below before you copy a configuration.",
  warningTitle: "mcporigin warns about this remote",
  warningBody:
    "Adding it sends your requests, and the OAuth sign-in it starts, to the host shown above. Read why before you copy a configuration.",
  warningReasons: "Why it is flagged",
  tierFirstParty: "First-party",
  tierThirdParty: "Third-party",
  tierWarning: "Warning",
  tierUnconfirmed: "Unconfirmed",
  tierLine: {
    "first-party": "Its name, host and OAuth issuer belong to one party. That is not an endorsement.",
    "third-party": "The host is not under the publisher's domain: it may be a third party's server, not the publisher's.",
    warning: "Its name, host or issuer point at different parties, or imitate a known one.",
    unconfirmed: "mcporigin could not confirm who runs it (not read, or a reading failed).",
  },
  redactedNote:
    "The publisher's URL has a part the feed does not republish (a path segment, a query key or value, shown as …). In the snippet it is the placeholder " +
    PLACEHOLDER +
    ": replace it with what the publisher gives you before you use the configuration. Only you have it.",
  blockedPrefix: "Not available for this client:",
  unusableNote: "This remote's URL is not published in a usable form, so there is no snippet for it.",
  noCredentials: "Snippets hold only the URL. Add credentials the publisher gives you yourself, never in a shared file.",
  posixShell: "For a POSIX shell (bash, zsh).",
};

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

/** CLIENTS lists the clients in the order the tabs show. `build(name, url)` returns the text to
 * copy; `where` says where it goes. */
export const CLIENTS = [
  {
    id: "claude-code",
    label: "Claude Code",
    where: "Run in a terminal. " + STRINGS.posixShell,
    lang: "sh",
    build: (name, url) => `claude mcp add --transport http ${shellQuote(name)} ${shellQuote(url)}`,
  },
  {
    id: "claude-desktop",
    label: "Claude Desktop / claude.ai",
    where:
      "No file to edit. In Claude: Customize > Connectors > + Add > Add custom connector, then paste this URL. " +
      "Anthropic's servers make the connection, so the server must be reachable from the public internet on port 443.",
    lang: "text",
    // The connection is made from Anthropic's servers to https on the standard port.
    refuse: (u) =>
      !u.https
        ? "Claude's custom connectors need an https URL, so there is nothing to paste here."
        : u.port && u.port !== "443"
          ? `Claude's custom connectors reach only the standard HTTPS port 443, and this URL names port ${u.port}.`
          : null,
    build: (_name, url) => url,
  },
  {
    id: "vscode",
    label: "VS Code",
    where: "Save as .vscode/mcp.json in your workspace (or add the entry to your user mcp.json).",
    lang: "json",
    build: (name, url) => jsonText({ servers: { [name]: { type: "http", url } } }),
  },
  {
    id: "cursor",
    label: "Cursor",
    where: "Save as .cursor/mcp.json in your project, or ~/.cursor/mcp.json for every project.",
    lang: "json",
    build: (name, url) => jsonText({ mcpServers: { [name]: { url } } }),
  },
  {
    id: "codex",
    label: "Codex CLI",
    where: "Add to ~/.codex/config.toml, or .codex/config.toml in a trusted project.",
    lang: "toml",
    build: (name, url) => `[mcp_servers.${name}]\nurl = ${tomlString(url)}`,
  },
  {
    id: "gemini",
    label: "Gemini CLI",
    where: "Merge into .gemini/settings.json in your project, or ~/.gemini/settings.json. httpUrl is its Streamable HTTP field.",
    lang: "json",
    // Gemini CLI replaces $NAME (and ${NAME}, already percent-encoded here) in every settings string
    // with the user's environment value (packages/cli/src/utils/envVarResolver.ts: /\$(\w+)/).
    // Rewriting "$" as %24 would change the URL (RFC 3986 2.2), so a URL with that form gets no
    // Gemini snippet; any other "$" is left as published.
    refuse: (u) => (/\$\w/.test(u.url) ? "Gemini CLI would replace the $NAME in this URL with a value from your environment, so no snippet is given for it." : null),
    build: (name, url) => jsonText({ mcpServers: { [name]: { httpUrl: url } } }),
  },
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
 * entry per client. A client that cannot take this URL has `blocked` (the reason) and no text. It
 * never throws on hostile input; an unusable URL yields no snippets. */
export function buildSnippets(serverName, remote) {
  const state = urlState(remote?.url);
  const name = clientName(serverName);
  const gate = gateOf(remote);
  const confirm = gate !== null;
  if (!state.usable) return { name, usable: false, redacted: false, confirm, gate, snippets: [] };
  return {
    name,
    usable: true,
    redacted: state.redacted,
    confirm,
    gate,
    snippets: CLIENTS.map((c) => {
      const blocked = c.refuse ? c.refuse(state) : null;
      return { id: c.id, label: c.label, where: c.where, lang: c.lang, blocked, text: blocked ? null : c.build(name, state.url) };
    }),
  };
}
