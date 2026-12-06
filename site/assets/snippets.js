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
    "The publisher's URL has a value the feed does not republish (shown as …). In the snippet it is the placeholder " +
    PLACEHOLDER +
    ": replace it with the value from the publisher before you use the configuration. Only you have it.",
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

/** urlState says what a published remote URL can be used for. `usable` is false for "…" alone, for
 * anything that is not http(s) and for a URL with a control character. `redacted` is true when a
 * "…" stands in a value; `url` is then the URL with the placeholder where the "…" was, which is
 * what a snippet carries. */
export function urlState(published) {
  const none = { usable: false, redacted: false, url: "" };
  if (typeof published !== "string" || published === "" || published === "…") return none;
  if (/[\u0000-\u001f\u007f-\u009f\u2028\u2029]/.test(published)) return none;
  const redacted = published.includes("…");
  const url = published.replaceAll("…", PLACEHOLDER);
  try {
    const u = new URL(url);
    if (u.protocol !== "https:" && u.protocol !== "http:") return none;
  } catch {
    return none;
  }
  return { usable: true, redacted, url };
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
    build: (name, url) => jsonText({ mcpServers: { [name]: { httpUrl: url } } }),
  },
];

/** needsConfirmation: a warning remote's snippet is shown only after an explicit "show anyway". */
export function needsConfirmation(remote) {
  return remote?.tier === "warning";
}

/** buildSnippets returns what the page shows for one remote: its state and, when usable, one
 * entry per client. It never throws on hostile input; an unusable URL yields no snippets. */
export function buildSnippets(serverName, remote) {
  const state = urlState(remote?.url);
  const name = clientName(serverName);
  const confirm = needsConfirmation(remote);
  if (!state.usable) return { name, usable: false, redacted: false, confirm, snippets: [] };
  return {
    name,
    usable: true,
    redacted: state.redacted,
    confirm,
    snippets: CLIENTS.map((c) => ({ id: c.id, label: c.label, where: c.where, lang: c.lang, text: c.build(name, state.url) })),
  };
}
