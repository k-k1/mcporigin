// GET /v0/servers?cursor=<n>: the Registry's generic list API over static pages. Static hosting
// cannot route on a query string, and a file that ignored ?cursor= would send a generic client
// round page 1 forever (SPEC.md, Feed), so this maps the cursor to v0/servers/pages/<n>.json.
//
// No cursor, or an empty one as some clients send for the first request, is page 0. `limit` is
// accepted and ignored: the pages are fixed at publish time (100 servers each), and a
// client must follow metadata.nextCursor rather than count. _routes.json limits invocations to
// this one path; every other file is served statically.

// A cursor is a page number exactly as publish writes it: no sign, no leading zeros, no
// exponent, short enough that it can never name a path outside the pages.
const CURSOR = /^(0|[1-9][0-9]{0,6})$/;

const HEADERS = {
  "Content-Type": "application/json; charset=utf-8",
  "Access-Control-Allow-Origin": "*",
  // _headers does not apply to a Function's response, so these repeat what it gives the files.
  "Cache-Control": "public, max-age=300",
  "X-Content-Type-Options": "nosniff",
};

function problem(status, message) {
  return new Response(JSON.stringify({ status, error: message }) + "\n", {
    status,
    headers: { ...HEADERS, "Cache-Control": "no-store" },
  });
}

export async function onRequest({ request, env }) {
  if (request.method !== "GET" && request.method !== "HEAD") {
    return new Response(null, { status: 405, headers: { ...HEADERS, Allow: "GET, HEAD" } });
  }
  const url = new URL(request.url);
  const cursor = url.searchParams.get("cursor") || "0";
  if (!CURSOR.test(cursor)) {
    return problem(400, "cursor must be a page number, as metadata.nextCursor gives it");
  }
  // The validator is passed on so that a client polling a page it already holds gets a 304.
  const ask = new Headers();
  const inm = request.headers.get("If-None-Match");
  if (inm) ask.set("If-None-Match", inm);
  const page = await env.ASSETS.fetch(new Request(new URL(`/v0/servers/pages/${cursor}.json`, url.origin), { headers: ask }));
  if (page.status === 304) {
    const headers = new Headers(HEADERS);
    headers.set("ETag", page.headers.get("ETag") || inm);
    return new Response(null, { status: 304, headers });
  }
  // The host answers a missing file with 404.html; past the last page the API answers in JSON.
  if (page.status === 404 || !(page.headers.get("Content-Type") || "").includes("json")) {
    return problem(404, "no page at this cursor; restart from the first page");
  }
  if (!page.ok) return problem(502, "page unavailable");
  const headers = new Headers(HEADERS);
  const etag = page.headers.get("ETag");
  if (etag) headers.set("ETag", etag);
  return new Response(request.method === "HEAD" ? null : page.body, { status: 200, headers });
}
