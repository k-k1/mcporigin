// What the Functions answer with. _headers does not apply to a Function's response, so the headers
// the files get are repeated here.

export const HEADERS = {
  "Content-Type": "application/json; charset=utf-8",
  "Access-Control-Allow-Origin": "*",
  "Cache-Control": "public, max-age=300",
  "X-Content-Type-Options": "nosniff",
};

/** problem answers an error in JSON: {status, error}. */
export function problem(status, message) {
  return new Response(JSON.stringify({ status, error: message }) + "\n", {
    status,
    headers: { ...HEADERS, "Cache-Control": "no-store" },
  });
}

/** notAllowed is the answer to anything but GET and HEAD, or null for those. */
export function notAllowed(request) {
  if (request.method === "GET" || request.method === "HEAD") return null;
  return new Response(null, { status: 405, headers: { ...HEADERS, Allow: "GET, HEAD" } });
}

/** ok answers 200 with body as JSON (no body for HEAD). */
export function ok(request, body) {
  return new Response(request.method === "HEAD" ? null : JSON.stringify(body) + "\n", { status: 200, headers: HEADERS });
}
