// The English catalogue: every word the scripts put on a page, and the labels the static pages
// repeat (tiers, facts, auth kinds). ja.js has exactly the same keys (tests/js/i18n.test.mjs).
//
// Only labels are translated. The values a label stands for (`first-party`, `pass`, `oauth`, ...)
// are the feed's and never change with the language: they stay in data, URLs, JSON examples and
// the text a snippet copies. The results (`pass`, `fail`, `n/a`, `unknown`) are shown as the feed
// writes them in both languages, so they are not here.
//
// A key is a string, or a function that returns one where word order or a plural needs it.
export default {
  lang: "en",
  locale: "en",
  name: "English",

  // Tier labels, one place for the catalog, the server page, the snippets, the check box and the
  // facts page. `tierMeaning` is the legend on the home page.
  tiers: {
    "first-party": "First-party",
    "third-party": "Third-party",
    warning: "Warning",
    unconfirmed: "Unconfirmed",
  },
  tierMeaning: {
    "first-party": "Name, host and issuer belong to one domain or organisation.",
    "third-party": "Claims another organisation's brand from someone else's host.",
    warning: "A look-alike, a foreign issuer, a deleted entry, or no HTTPS.",
    unconfirmed: "Not enough evidence either way, or not read yet.",
  },
  // The filters of the catalog ("" is the "any" entry).
  tierOptions: {
    "": "Any tier",
    "first-party": "First-party",
    "third-party": "Third-party",
    warning: "Warning",
    unconfirmed: "Unconfirmed (all servers only)",
  },
  // Why a remote is unconfirmed: the feed's `unconfirmedBy` values (SPEC.md, Tiers), in the spec's
  // order. A label is short enough for a badge and a filter, a meaning is one sentence for the
  // why block and the facts page. A value this catalogue does not know shows as it is.
  unconfirmedBy: {
    "status-not-active": {
      label: "Not active",
      meaning: "Its name and host (or an organisation) fit, but the Registry does not list it as active: it is deprecated, has another status, or has none. mcporigin reads only URLs that an active server publishes, so an issuer may never be known for it.",
    },
    "github-namespace": {
      label: "GitHub account namespace",
      meaning: "Its name is io.github.<account>: that proves which GitHub account published it, not who runs the host, and there is no domain to compare the host with (an account the overlay lists binds through its organisation).",
    },
    "platform-account": {
      label: "Hosting platform account",
      meaning: "Its host fits the name, but it is an account on a hosting platform (such as <account>.workers.dev, <app>.vercel.app, server.smithery.ai/@<account>/… or mcp.yomitasu.jp/s/<account>/…): that says which account serves it, not who holds the account (an account an organisation lists binds through it, and a platform's own account is judged by the other facts).",
    },
    "not-read": {
      label: "Not read yet",
      meaning: "Its host fits the name (or one organisation owns both), but mcporigin has not read the remote yet, so its OAuth issuer is not known.",
    },
    "issuer-unknown": {
      label: "Issuer unknown",
      meaning: "No issuer could be told: it was read but not reached, answered with an error or a refusal without an OAuth challenge, or had no valid OAuth metadata; or its URL has a variable, so it is not read.",
    },
    "host-not-in-namespace": {
      label: "Host outside the name's domain",
      meaning: "Its host is not under the name's domain (or has a variable in it, or is missing, or the name has no domain) and no known organisation ties them. That is not a warning: many servers run on a platform's domain.",
    },
  },
  whyOptions: {
    "": "Any reason",
    "status-not-active": "Not active",
    "github-namespace": "GitHub account namespace",
    "platform-account": "Hosting platform account",
    "not-read": "Not read yet",
    "issuer-unknown": "Issuer unknown",
    "host-not-in-namespace": "Host outside the name's domain",
  },
  authOptions: {
    "": "Any auth",
    oauth: "OAuth",
    none: "None",
    other: "Other",
    unknown: "Unknown",
  },

  // Auth kinds as a badge says them, as far as the reading showed.
  auth: {
    tooltip: "How a client authenticates, as an unauthenticated reading saw it",
    oauth: "OAuth",
    oauthNoMetadata: "OAuth (no valid metadata)",
    oauthDetail: (parts) => `OAuth · ${parts.join(" · ")}`,
    none: "No auth",
    other: "Other auth (API key or similar)",
    unknown: "Auth unknown",
  },

  // The seven facts: letters and keys are SPEC.md's; the order is the spec's.
  facts: {
    N: { name: "Namespace", meaning: "The published name's namespace is a domain (or a GitHub account)" },
    H: { name: "Host", meaning: "The remote's host is under the namespace domain" },
    R: { name: "Issuer", meaning: "The OAuth issuer belongs to the same party as the host" },
    O: { name: "Organisation", meaning: "Host and issuer belong to one organisation in the overlay" },
    C: { name: "Brand claim", meaning: "The server does not claim another organisation's brand" },
    L: { name: "Look-alike", meaning: "The host does not imitate a known organisation's domain" },
    S: { name: "Status", meaning: "The Registry lists the server as active" },
  },
  factsTable: {
    fact: "Fact",
    result: "Result",
    values: "Values and detail",
    linkTitle: (letter, meaning) => `What ${letter} means: ${meaning}`,
    linkLabel: (letter, name) => `${letter} ${name}: what it means`,
  },

  // Labels of the values a fact carries (the keys are the feed's; an unknown key shows as words).
  factValues: {
    domain: "domain",
    githubAccount: "github account",
    host: "host",
    hostDomain: "host domain",
    identityProvider: "identity provider",
    integrator: "integrator",
    issuer: "issuer",
    issuerDomain: "issuer domain",
    match: "match",
    namespaceDomain: "namespace domain",
    organisation: "organisation",
    status: "status",
    term: "term",
    websiteDomain: "website domain",
  },

  relativeTo: "relative to",
  // The alt text of an organisation's icon, beside its name. It must not vouch for a server.
  orgIconAlt: (name) => `${name} icon`,
  // The badge of a remote in the shortlist (v0/shortlist.json), which the site calls "Well-known",
  // and why it is there. It selects what to show first; no word here may vouch for a server.
  shortlist: {
    badge: "Well-known",
    because: (reason) => `Listed because: ${reason}`,
    sources: { tranco: "Tranco" },
    prominence: (domain, source, top) => `${domain} · ${source} top ${top.toLocaleString("en")}`,
    organisationTip:
      "In the Well-known list because its first-party tier is relative to an organisation mcporigin keeps by hand. The list only selects what to show first: it never changes a tier, and does not say the server is safe.",
    prominenceTip:
      "In the Well-known list because the registrable domain of what its first-party tier is relative to is popular. Popular does not mean safe: being listed only selects what is shown first, and never changes a tier.",
  },
  views: {
    shortlist: "Well-known",
    "first-party": "All first-party",
    all: "All tiers",
  },
  reading: {
    notRead: "Not read yet",
    read: "Read",
    http: (status) => ` · HTTP ${status}`,
    stoppedAt: (stage, kind, status) => ` · stopped at ${stage}: ${kind}${status ? ` (HTTP ${status})` : ""}`,
  },
  why: {
    summary: "Why",
    factsHint: "(facts N H R O C L S)",
    notFirstParty: "Why it is not first-party",
    unconfirmedBy: "Why it is unconfirmed",
    // Reasons and details are the feed's own words, which are English.
    dataNote: "",
  },
  endorsement:
    "First-party means the published name, the host and the OAuth issuer belong to one party. It is not an endorsement: neither mcporigin, the vendor nor the MCP project vouches for the server, and it says nothing about whether the server is safe.",
  loading: "Loading…",

  theme: { system: "System", light: "Light", dark: "Dark" },
  endpoints: {
    unnamed: (n) => `Endpoint ${n}`,
    deprecated: "Deprecated by provider",
    source: "Provider documentation",
  },
  catalog: {
    moreFilters: "More filters",
    activeFilters: (labels) => `Active filters: ${labels}`,
    publisherDescription: "Publisher description",
    allEndpoints: (n) => `View all ${n} endpoints`,
    count: (n, one, many) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`,
    server: ["server", "servers"],
    remote: ["remote", "remotes"],
    scopeAll: "all servers",
    scopeNotable: "notable servers",
    scopeShortlist: "well-known servers",
    status: (servers, remotes, scope, among, shown) =>
      `${servers} (${remotes}) match, among ${among.toLocaleString("en")} ${scope}. Showing ${shown.toLocaleString("en")}.`,
    detailsOn: (link) => ["Values and details are on the ", link, "."],
    serverPage: "server's page",
    loadingNotable: "Loading notable servers…",
    loadingAll: "Loading every server…",
    published: (time, servers, remotes) =>
      `Published ${time} from ${servers.toLocaleString("en")} servers and ${remotes.toLocaleString("en")} remotes in the Registry.`,
    pendingTier: "This link filters unconfirmed remotes. Load all servers to see them.",
    whyBreakdown: "Unconfirmed counts (all servers)",
    whyCount: (label, n) => `${label}: ${n.toLocaleString("en")}`,
    searchingAll: (n, time) => `All ${n.toLocaleString("en")} servers loaded · Published ${time}`,
    couldNotLoadAll: (message) => `Could not load every server: ${message}`,
    couldNotLoad: (message) => `Could not load the catalog: ${message}`,
    size: (size) => `(${size} uncompressed)`,
  },

  // The tags and the summary the host writes into a server's page (functions/_lib/server-page.js).
  // No word here may vouch for a server.
  head: {
    tier: (label, what) => (what ? `${label.toLowerCase()} relative to ${what}` : label.toLowerCase()),
    namesSep: " and ",
    tiersSep: ", ",
    description: (name, tiers) => `MCP server ${name}: ${tiers}. A classification by mcporigin, not an endorsement.`,
    status: (status) => `Registry status: ${status}.`,
    publisher: (text) => `Publisher's description: ${text}`,
    summary: "How mcporigin classifies it",
    endpoints: (n) => `${n} ${n === 1 ? "endpoint" : "endpoints"}`,
  },

  // The links to the issue forms (report.js). The two hidden endings tell the links apart for a
  // screen reader.
  report: {
    link: "Is this wrong? Report it",
    ofServer: " (this server)",
    ofEndpoint: " (this endpoint)",
  },

  server: {
    title: (name) => `${name} · mcporigin`,
    notFoundTitle: "Not found · mcporigin",
    notFoundHeading: "Server not found",
    backToCatalog: "Back to the catalog",
    needName: (example) => `Give a server's name, as in ${example}.`,
    couldNotLoad: (message) => `Could not load the server: ${message}`,
    unknownName: (name) => `No server named “${name}” is in this publication. mcporigin lists only servers with a streamable-http remote.`,
    published: (time) => `Published ${time}.`,
    name: "Name",
    version: "Version",
    registryStatus: "Registry status",
    registryDNSKey: "Registry DNS key published",
    registryDNSChecked: (domain, time) => `${domain} · checked ${time}`,
    updated: (time) => ` · updated ${time}`,
    website: "Website",
    serverJson: "Full server.json",
    inRegistry: "In the Official MCP Registry",
    registryDetails: "Registry details",
    remotes: (n) => `Endpoints (${n})`,
    deprecatedRemotes: (n) => `Deprecated by provider (${n})`,
    chooseEndpoint: "Choose an endpoint",
    selectionProblem: {
      missing: "The linked endpoint is absent from this publication. Choose an endpoint to view its details.",
      ambiguous: "Several endpoints share the linked address. Choose the endpoint you intended to open.",
      publication: "A redacted address can only be matched within its original publication. Choose an endpoint from the current list.",
    },
    otherRemotes: (n) => `Other transports (${n})`,
    onlyStreamable: "mcporigin judges streamable-http remotes only.",
  },

  stats: {
    registryDNS: { keyRate: "Domains publishing a key", coverage: "Conclusive lookup coverage", errors: "DNS errors", notChecked: "Awaiting a recent lookup" },
    noRegistryDNS: "DNS key observations have yet to be published.",
    registry: { servers: "Active servers", remotes: "Their remotes", namespace: "Reverse-DNS namespace", host: "Host within the namespace", claim: "Brand claim from outside", lookalike: "Look-alike domain" },
    registration: { cimd: "CIMD only", dcr: "DCR only", both: "CIMD and DCR", none: "Neither" },
    summary: (n, first, last) =>
      n === 1 ? `1 publication so far, of ${first}. Lines appear from the second one.` : `${n.toLocaleString("en")} publications, from ${first} to ${last}.`,
    none: "No history has been published yet.",
    couldNotLoad: (message) => `Could not load the history: ${message}`,
    at: (time, spec) => `${time} · spec ${spec}`,
    chartLabel: (name, first, firstTime, last, lastTime, n) =>
      n === 1 ? `${name}: ${last} on ${lastTime}. One publication.` : `${name}: ${first} on ${firstTime}, ${last} on ${lastTime}. ${n} publications.`,
    table: "Data table",
    published: "Published",
    spec: "Spec",
    noValue: "no data",
    specChange: (time, from, to) => `${time}: spec ${from} → ${to}`,
  },

  docs: {
    parts: ["part", "parts"],
    catalogTotal: (parts, partWord, servers, size) => `${parts.toLocaleString("en")} ${partWord} of ${servers.toLocaleString("en")} servers, ${size}`,
    notableTotal: (size, remotes, servers) => `${size} for ${remotes.toLocaleString("en")} remotes of ${servers.toLocaleString("en")} servers`,
    live: (time, schemaVersion, specVersion, servers, pages) =>
      `The current publication was generated ${time}: schemaVersion ${schemaVersion}, spec ${specVersion}, ${servers.toLocaleString("en")} servers on ${pages} pages.`,
    unavailable: "unavailable (could not read /v0/origin.json)",
    seeOrigin: "see /v0/origin.json",
  },

  check: {
    checking: "Checking…",
    notFound: (message) =>
      `${message.replace(/\.?$/, ".").replace(/^./, (c) => c.toUpperCase())} mcporigin judges only the servers of the Official MCP Registry that have a streamable-http remote, so a server missing here is not judged, which is not a verdict.`,
    failed: (message) => `Could not check: ${message}`,
    candidate:
      "Not certain: the feed publishes no query values, and replaces a credential-like path segment by … (or has a {variable}), so this may be another remote than yours.",
    more: (shown, total) => `${total.toLocaleString("en")} servers publish this URL; the first ${shown} are shown. Search the list below for the rest.`,
    fromPublication: (time) => `From the publication of ${time}.`,
  },

  // What the lookup says when it refuses before sending anything.
  lookup: {
    notName: "That is not a server name such as com.notion/mcp.",
    notURL: "That is not an http or https URL with a plain host name.",
    onlyHttp: "Only http and https URLs are published.",
    neither: "That is neither a server name such as com.notion/mcp nor an address such as https://mcp.notion.com/mcp.",
    nothingPublished: "Nothing is published under this name, and no server has this address as its remote URL.",
  },

  // The client setup dialog (snippet-panel.js and snippets.js). The text a snippet copies is
  // not here: it is the same in every language.
  snippets: {
    heading: "Add to a client",
    dialogHeading: (name) => `Add ${name} to a client`,
    clientsLabel: "Client",
    close: "Close",
    copy: "Copy setup",
    copyURL: "Copy URL",
    copyTemplate: "Copy template",
    other: "Other MCP app",
    copied: "Copied",
    copiedAnnounce: (label) => `Copied the ${label} snippet to the clipboard.`,
    copyFailedAnnounce: "Could not copy automatically. The text is selected: press Ctrl+C or Cmd+C.",
    showAnyway: "Show anyway",
    unknownTitle: "mcporigin cannot tell what this remote is",
    unknownBody:
      "Check the host shown above and the evidence on the server page before you continue.",
    warningTitle: "mcporigin warns about this remote",
    warningBody:
      "Adding it sends your requests, and the OAuth sign-in it starts, to the host shown above. Read why before you continue.",
    warningReasons: "Why it is flagged",
    tierLine: {
      "first-party": "Its name, host and OAuth issuer belong to one party. That is not an endorsement.",
      "third-party": "The host is not under the publisher's domain: it may be a third party's server, not the publisher's.",
      warning: "Its name, host or issuer point at different parties, or imitate a known one.",
      unconfirmed: "mcporigin could not confirm who runs it. The reason is shown beside the tier.",
    },
    redactedNote: (placeholder) =>
      `The publisher's URL has a part the feed does not republish (a path segment, a query key or value, shown as …). In the snippet it is the placeholder ${placeholder}: replace it with what the publisher gives you before you use the configuration. Only you have it.`,
    variableNote: (variables) => `Replace the template values with the values from the publisher before using this setup: ${variables}.`,
    blockedPrefix: "Not available for this client:",
    unusableNote: "This remote's URL is not published in a usable form, so there is no snippet for it.",
    noCredentials: "Snippets hold only the URL. Add credentials the publisher gives you yourself, never in a shared file.",
    posixShell: "For a POSIX shell (bash, zsh).",
    prefilled: "Review the name and address in Claude.ai before adding the connector.",
    links: {
      "claude-desktop": "Open Claude.ai setup",
      chatgpt: "Open ChatGPT Plugins",
    },
    where: {
      "claude-desktop":
        "In Claude, open Customize → Connectors → Add custom connector and paste the URL. The server must be publicly reachable over HTTPS on port 443.",
      chatgpt: "In Plugins, choose + → Add custom MCP server. Enter a name, paste the URL under Connection and choose the server's authentication method.",
      "claude-code": (posix) => `Run in a terminal. ${posix}`,
      vscode: "Save as .vscode/mcp.json in your workspace (or add the entry to your user mcp.json).",
      cursor: "Save as .cursor/mcp.json in your project, or ~/.cursor/mcp.json for every project.",
      codex: "Add to ~/.codex/config.toml, or .codex/config.toml in a trusted project.",
      antigravity: (posix) =>
        `Run in a terminal. ${posix} It writes to ~/.gemini/config/mcp_config.json. To edit by hand instead, add the server under mcpServers with the URL as serverUrl, in that file or in .agents/mcp_config.json in your workspace. Still on Gemini CLI (Enterprise or a paid API key)? Use .gemini/settings.json and the field httpUrl.`,
      other: "Paste the URL into your client's remote MCP server settings.",
    },
    refuse: {
      needsHttps: "Claude's custom connectors need an https URL, so there is nothing to paste here.",
      chatgptHttps: "ChatGPT requires a public HTTPS endpoint for this setup.",
      port: (port) => `Claude's custom connectors reach only the standard HTTPS port 443, and this URL names port ${port}.`,
      envVar: "A client may replace the $NAME in this URL with a value from your environment (Gemini CLI does; the Antigravity docs do not say), so no snippet is given for it.",
    },
  },

  // The suggestion to switch language, in the language it suggests (see lang.js).
  banner: {
    text: "This page is also available in English.",
    link: "View in English",
    dismiss: "Dismiss",
  },
  switchLabel: "Language",
};
