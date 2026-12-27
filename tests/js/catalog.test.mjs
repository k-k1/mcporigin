// The catalog page itself (site/assets/catalog.js) over a stand-in for the DOM and the host, for
// what only its order of loading decides: "Search all" while a new publication replaces the files.
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";

class FakeNode {
  constructor(tag = "") {
    this.tag = tag;
    this.attrs = {};
    this.dataset = {};
    this.children = [];
    this.listeners = {};
    this.value = "";
    this.hidden = false;
    this.disabled = false;
    this.options = [];
  }
  setAttribute(k, v) {
    this.attrs[k] = v;
  }
  addEventListener(name, f) {
    this.listeners[name] = f;
  }
  append(...n) {
    this.children.push(...n.flatMap((c) => (c.tag === "#fragment" ? c.children : [c])));
  }
  replaceChildren(...n) {
    this.children = [];
    this.append(...n);
  }
  set textContent(v) {
    this.children = [v];
  }
  get textContent() {
    return this.children.map((c) => (typeof c === "string" ? c : c.textContent)).join("");
  }
  querySelector() {
    return new FakeNode();
  }
  querySelectorAll() {
    return this.buttons || [];
  }
}

function page() {
  const byId = new Map();
  const el = (id) => {
    if (!byId.has(id)) byId.set(id, new FakeNode());
    return byId.get(id);
  };
  el("views").buttons = ["shortlist", "first-party", "all"].map((view) => Object.assign(new FakeNode("button"), { dataset: { view } }));
  globalThis.Node = FakeNode;
  globalThis.document = {
    documentElement: { lang: "en" },
    getElementById: (id) => (id === "check" ? null : el(id)),
    querySelector: () => null,
    createElement: (tag) => new FakeNode(tag),
    createTextNode: (text) => text,
    createDocumentFragment: () => new FakeNode("#fragment"),
  };
  globalThis.location = { search: "", pathname: "/", hash: "" };
  globalThis.history = { replaceState() {} };
  globalThis.window = { addEventListener() {} };
  return el;
}

const NAME = "com.notion/mcp";
const NOTABLE = { notableParts: [{ path: "/v0/notable/0.json", servers: 1, remotes: 1, bytes: 1 }] };
function publication(at, url) {
  const remote = { index: 0, url, tier: "first-party", relativeTo: { organisation: "notion", name: "Notion" }, facts: {} };
  const info = { generatedAt: at, servers: 1, remotes: 1 };
  return {
    "/v0/origin.json": { ...info, catalog: [{ path: "/v0/catalog/0.json", servers: 1, bytes: 1 }], ...NOTABLE, shortlist: { path: "/v0/shortlist.json" } },
    "/v0/notable/0.json": { info, servers: [{ name: NAME, status: "active", remotes: [remote] }] },
    "/v0/catalog/0.json": { info, servers: [{ name: NAME, status: "active", remotes: [remote] }] },
    "/v0/shortlist.json": { info, servers: [{ name: NAME, remotes: [{ ...remote, listedBy: { organisation: "notion" } }] }] },
  };
}
const A = publication("2026-12-06T00:00:00Z", "https://a.notion.com/mcp");
const B = publication("2026-12-07T00:00:00Z", "https://b.notion.com/mcp");

// The host serves `files`; a path in `held` answers only when its release is called.
function host() {
  const server = { files: A, held: new Map(), asked: [] };
  globalThis.fetch = async (path) => {
    server.asked.push(path);
    const body = server.files[path];
    if (server.held.has(path)) await new Promise((release) => server.held.set(path, release));
    return { ok: true, status: 200, json: async () => body };
  };
  return server;
}

const settle = async () => {
  for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r));
};

async function open(instance) {
  const el = page();
  const server = host();
  await import(`../../site/assets/catalog.js?${instance}`);
  await settle();
  const results = () => el("results").textContent;
  assert.ok(results().includes("https://a.notion.com/mcp") && results().includes("Listed because: Notion"), "publication A is shown");
  server.files = B;
  server.asked.length = 0;
  return { el, server, results };
}

test("a listed remote shows the Well-known badge outside the Why disclosure", async () => {
  const { el } = await open("badge");
  const find = (n, cls) => (typeof n === "string" ? null : n.className === cls ? n : n.children.map((c) => find(c, cls)).find(Boolean));
  const header = find(el("results"), "remote-header");
  assert.equal(find(header, "badge listed").textContent, "★ Well-known");
  assert.equal(find(find(el("results"), "why"), "listed-reason").textContent, "Listed because: Notion");
});

test("the Cloudflare card previews three endpoints and a child search links to that child", async () => {
  const el = page();
  const hostState = host();
  const name = "com.cloudflare.mcp/mcp";
  const info = { generatedAt: A["/v0/notable/0.json"].info.generatedAt, servers: 1, remotes: 4 };
  const remotes = ["docs", "containers", "browser", "casb"].map((id, index) => ({
    index, url: `https://${id}.mcp.cloudflare.com/mcp`, tier: "first-party",
  }));
  hostState.files = {
    "/v0/origin.json": { ...info, ...NOTABLE },
    "/v0/notable/0.json": { info, servers: [{ name, status: "active", remotes }] },
  };
  await import("../../site/assets/catalog.js?multi");
  await settle();
  const results = el("results");
  assert.match(results.textContent, /Documentation.*Container.*Browser Run/);
  assert.doesNotMatch(results.textContent, /Cloudflare One CASB/);
  assert.match(results.textContent, /View all 4 endpoints/);

  el("q").value = "cloudflare one casb";
  el("auth").listeners.change();
  assert.match(results.textContent, /Cloudflare One CASB/);
  assert.doesNotMatch(results.textContent, /Documentation|Browser Run/);
  const links = (n) => typeof n === "string" ? [] : [n, ...n.children.flatMap(links)].filter((it) => it.tag === "a");
  const target = links(results).find((a) => a.textContent === "Cloudflare One CASB").attrs.href;
  const url = new URL(target, "https://example.com");
  assert.equal(url.searchParams.get("name"), name);
  assert.equal(new URLSearchParams(url.hash.slice(1)).get("url"), remotes[3].url);
});

test("a catalog card with one published match links to its actual endpoint index", async () => {
  const el = page();
  const hostState = host();
  const info = { generatedAt: A["/v0/notable/0.json"].info.generatedAt, servers: 1, remotes: 3 };
  const remote = { index: 2, tier: "warning", url: "https://example.com/third/mcp" };
  hostState.files = {
    "/v0/origin.json": { ...info, ...NOTABLE },
    "/v0/notable/0.json": { info, servers: [{ name: "com.example/mcp", status: "active", remotes: [remote] }] },
  };
  await import("../../site/assets/catalog.js?single-listed-remote");
  await settle();
  const walk = (n) => typeof n === "string" ? [] : [n, ...n.children.flatMap(walk)];
  const links = walk(el("results")).filter((n) => n.tag === "a" && n.attrs.href.startsWith("/server/"));
  assert.equal(links.length, 2);
  for (const link of links) {
    const hash = new URL(link.attrs.href, "https://example.com").hash;
    const target = new URLSearchParams(hash.slice(1));
    assert.equal(target.get("remote"), "2");
    assert.equal(target.get("url"), remote.url);
    assert.equal(target.get("at"), info.generatedAt);
  }
});

test("the rendered labels for duplicate and unavailable endpoints are searchable", async () => {
  const el = page();
  const hostState = host();
  const info = { generatedAt: A["/v0/notable/0.json"].info.generatedAt, servers: 1, remotes: 3 };
  const remotes = [
    { index: 1, url: "https://example.com/same?token=…", tier: "warning" },
    { index: 2, url: "…", tier: "warning" },
    { index: 3, url: "https://example.com/same?token=…", tier: "warning" },
  ];
  hostState.files = {
    "/v0/origin.json": { ...info, ...NOTABLE },
    "/v0/notable/0.json": { info, servers: [{ name: "com.example/mcp", status: "active", remotes }] },
  };
  await import("../../site/assets/catalog.js?find-labels");
  await settle();
  const results = el("results");
  assert.match(results.textContent, /example\.com\/same · #2.*Endpoint 3.*example\.com\/same · #4/);
  el("q").value = "example.com/same · #4";
  el("auth").listeners.change();
  assert.match(results.textContent, /example\.com\/same · #4/);
  assert.doesNotMatch(results.textContent, /· #2|Endpoint 3/);
  el("q").value = "Endpoint 3";
  el("auth").listeners.change();
  assert.match(results.textContent, /Endpoint 3/);
  assert.doesNotMatch(results.textContent, /example\.com\/same/);
});

test("while the new shortlist is awaited, a redraw shows the old publication alone", async () => {
  const { el, server, results } = await open("delayed");
  server.held.set("/v0/shortlist.json", null);
  el("load-all").listeners.click();
  await settle();
  assert.ok(server.asked.includes("/v0/notable/0.json"), "the new notable list has arrived");
  el("auth").listeners.change(); // any filter redraws
  assert.ok(results().includes("https://a.notion.com/mcp"));
  assert.ok(!results().includes("https://b.notion.com/mcp"), "no remote of B under A's list and reasons");

  server.held.get("/v0/shortlist.json")();
  await settle();
  el("views").buttons[0].listeners.click();
  assert.ok(results().includes("https://b.notion.com/mcp") && results().includes("Listed because: Notion"));
  assert.ok(!results().includes("https://a.notion.com/mcp"));
});

test("a shortlist that never answers does not hold up every server", async () => {
  mock.timers.enable({ apis: ["setTimeout"] });
  try {
    const { el, server, results } = await open("hanging");
    server.held.set("/v0/shortlist.json", null);
    el("load-all").listeners.click();
    await settle();
    mock.timers.tick(3000);
    await settle();
    assert.equal(el("load-all").hidden, true, "the catalog is loaded");
    assert.ok(results().includes("https://b.notion.com/mcp"));
    assert.ok(!results().includes("Listed because"));
    assert.equal(el("views").hidden, true);
    assert.equal(server.asked.filter((p) => p === "/v0/origin.json").length, 1, "the catalog's own origin.json serves the shortlist");
  } finally {
    mock.timers.reset();
  }
});

async function searchAll(instance, files) {
  const loaded = await open(instance);
  loaded.server.files = files;
  loaded.el("load-all").listeners.click();
  await settle();
  return loaded;
}

test("a notable entry that is not the catalog's remote is not drawn in its place", async () => {
  const other = publication(B["/v0/origin.json"].generatedAt, "https://c.notion.com/mcp");
  const { el, results } = await searchAll("mismatch", { ...B, "/v0/notable/0.json": other["/v0/notable/0.json"] });
  el("views").buttons[0].listeners.click();
  assert.ok(results().includes("https://b.notion.com/mcp") && results().includes("Listed because: Notion"));
  assert.ok(!results().includes("https://c.notion.com/mcp"));
});

test("a broken notable list leaves every server reachable", async () => {
  const broken = { info: B["/v0/notable/0.json"].info, servers: [{ name: NAME }] };
  const { el, results } = await searchAll("broken", { ...B, "/v0/notable/0.json": broken });
  assert.equal(el("load-all").hidden, true, el("all-note").textContent);
  assert.ok(results().includes("https://b.notion.com/mcp"));
});

test("cards show the title fallback and the publisher's excerpt as text", async () => {
  const el = page();
  const server = host();
  const files = publication(A["/v0/origin.json"].generatedAt, "https://a.notion.com/mcp");
  const description = "Search, read and update your <workspace>.";
  files["/v0/notable/0.json"].servers[0].descriptionExcerpt = description;
  server.files = files;
  await import("../../site/assets/catalog.js?description");
  await settle();

  const card = el("results").children[0];
  const header = card.children[0];
  assert.equal(header.children[0].children[0].textContent, NAME);
  assert.equal(header.children[1].className, "publisher-description");
  assert.equal(header.children[1].children[0].textContent, "Publisher description");
  assert.deepEqual(header.children[1].children[1].children, [description]);
  assert.equal(server.asked.filter((path) => path === "/v0/origin.json").length, 1);

  // Older catalog parts have no excerpt, so there is no empty description row after loading them.
  el("load-all").listeners.click();
  await settle();
  assert.equal(el("results").children[0].children[0].children.length, 1);
});

test("a search during loading keeps the status and takes effect once data arrives", async () => {
  const el = page();
  el("notable-note").hidden = true;
  const server = host();
  server.held.set("/v0/notable/0.json", null);
  await import("../../site/assets/catalog.js?loading");
  await settle();

  el("q").value = "unmatched server";
  el("filters").listeners.submit({ preventDefault() {} });
  assert.equal(el("status").textContent, "Loading notable servers…");
  assert.equal(el("notable-note").hidden, true);

  server.held.get("/v0/notable/0.json")();
  await settle();
  assert.match(el("status").textContent, /0 servers/);
  assert.equal(el("results").children.length, 0, "the search entered during loading is respected");
});

// Two parts of one server each. `second` is what the second part's file holds.
function twoParts(at, second) {
  const files = publication(at, "https://a.notion.com/mcp");
  const part = (path) => ({ path, servers: 1, remotes: 1, bytes: 1 });
  files["/v0/origin.json"].notableParts = [part("/v0/notable/0.json"), part("/v0/notable/1.json")];
  files["/v0/notable/1.json"] = second;
  return files;
}
const AT = A["/v0/origin.json"].generatedAt;
const other = (at) => ({ info: { generatedAt: at }, servers: [{ name: "com.example/two", status: "active", remotes: [{ index: 0, url: "https://two.example.com/mcp", tier: "warning" }] }] });

test("the notable list is every part origin.json lists", async () => {
  const el = page();
  const server = host();
  server.files = twoParts(AT, other(AT));
  await import("../../site/assets/catalog.js?two-parts");
  await settle();
  el("views").buttons[2].listeners.click();
  assert.match(el("results").textContent, /a\.notion\.com.*two\.example\.com/s);
  assert.equal(server.asked.filter((p) => p === "/v0/origin.json").length, 1);
});

test("parts of two publications are never shown together: the list is read again", async () => {
  const el = page();
  const server = host();
  server.files = twoParts(AT, other("2026-12-05T00:00:00Z"));
  const fetchFile = globalThis.fetch;
  globalThis.fetch = (path, init) => {
    if (path === "/v0/origin.json" && init?.cache === "reload") server.files = twoParts(AT, other(AT));
    return fetchFile(path, init);
  };
  await import("../../site/assets/catalog.js?mixed-parts");
  await settle();
  el("views").buttons[2].listeners.click();
  assert.match(el("results").textContent, /a\.notion\.com.*two\.example\.com/s);
});

test("a list that stays short of what origin.json says is not shown as whole", async () => {
  const el = page();
  const server = host();
  server.files = twoParts(AT, { info: { generatedAt: AT }, servers: [] });
  await import("../../site/assets/catalog.js?short-part");
  await settle();
  assert.match(el("status").textContent, /Could not load the catalog: .*holds 0 servers, not 1/);
  assert.equal(el("results").children.length, 0);
  assert.equal(el("load-all").disabled, false);
});

test("a search after notable fails leaves the error and full catalog recovery available", async () => {
  const el = page();
  el("notable-note").hidden = true;
  host();
  const fetchFile = globalThis.fetch;
  globalThis.fetch = (path, ...args) => path === "/v0/notable/0.json"
    ? Promise.resolve({ ok: false, status: 503 })
    : fetchFile(path, ...args);
  await import("../../site/assets/catalog.js?notable-error");
  await settle();

  el("q").value = "notion";
  el("filters").listeners.submit({ preventDefault() {} });
  assert.match(el("status").textContent, /Could not load the catalog: .*503/);
  assert.equal(el("notable-note").hidden, true);
  assert.equal(el("load-all").disabled, false);
  el("load-all").listeners.click();
  await settle();
  assert.match(el("status").textContent, /1 server/);
  assert.match(el("results").textContent, /notion/);
});

test("the stable bootstrap retries a versioned asset failure only once", () => {
  const source = readFileSync(new URL("../../site/assets/theme.js", import.meta.url), "utf8");
  const storage = new Map();
  const origin = "https://catalog.example";
  let reloads = 0;
  const open = () => {
    const listeners = new Map();
    runInNewContext(source, {
      URL,
      document: {
        documentElement: { dataset: {} },
        addEventListener: (name, listener) => listeners.set(name, listener),
      },
      localStorage: { getItem: () => null },
      sessionStorage: { getItem: (key) => storage.get(key), setItem: (key, value) => storage.set(key, value) },
      location: { origin, reload: () => reloads++ },
    });
    return listeners.get("error");
  };
  const missing = { tagName: "SCRIPT", src: `${origin}/site-assets/${"a".repeat(64)}/catalog.js` };
  const onError = open();
  onError({ target: { tagName: "SCRIPT", src: `${origin}/assets/theme.js` } });
  onError({ target: { ...missing, src: missing.src.replace(origin, "https://another.example") } });
  assert.equal(reloads, 0);
  onError({ target: missing });
  open()({ target: missing });
  assert.equal(reloads, 1, "the retry marker survives a reload");
  open()({ target: { ...missing, src: missing.src.replace("a".repeat(64), "b".repeat(64)) } });
  assert.equal(reloads, 2, "another version can be retried");
});
