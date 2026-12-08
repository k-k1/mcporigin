// What the Functions answer with. _headers does not apply to a Function's response, so the headers
// the files get are repeated here.

// The headers of the /* rule in site/_headers, which every answer of a Function repeats
// (functions/server-page.test.mjs keeps the two the same).
export const SECURITY_HEADERS = {
  "X-Content-Type-Options": "nosniff",
  "Referrer-Policy": "strict-origin-when-cross-origin",
  "Content-Security-Policy":
    "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; manifest-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
  "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
  // 30 days, no includeSubDomains, no preload.
  "Strict-Transport-Security": "max-age=2592000",
};

export const HEADERS = {
  ...SECURITY_HEADERS,
  "Content-Type": "application/json; charset=utf-8",
  "Access-Control-Allow-Origin": "*",
  "Cache-Control": "public, max-age=300",
  // The JSON is data for clients, not pages for a search engine to list; this is what _headers
  // gives the files under /v0/ too.
  "X-Robots-Tag": "noindex",
};

/** problem answers an error in JSON: {status, error}. */
export function problem(status, message) {
  return new Response(JSON.stringify({ status, error: message }) + "\n", {
    status,
    headers: { ...HEADERS, "Cache-Control": "no-store" },
  });
}

/** notAllowed is the JSON answer to anything but GET and HEAD, or null for those. */
export function notAllowed(request) {
  if (request.method === "GET" || request.method === "HEAD") return null;
  const res = problem(405, "only GET and HEAD are served");
  res.headers.set("Allow", "GET, HEAD");
  return res;
}

/** ok answers 200 with body as JSON (no body for HEAD). */
export function ok(request, body) {
  return new Response(request.method === "HEAD" ? null : JSON.stringify(body) + "\n", { status: 200, headers: HEADERS });
}
