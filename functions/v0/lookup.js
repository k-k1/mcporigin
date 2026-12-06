// GET /v0/lookup?name=<server name> and GET /v0/lookup?url=<remote URL>: one server, or the
// servers that publish a URL, from the static shards, so that a client needs no hashing. The
// answer is {info, servers: [entry…]} with entries as on a page (SPEC.md, Feed, Lookup).
// 400 for a missing, doubled or malformed query, 404 for a server or URL that is not published.
import { problem, notAllowed, ok } from "../_lib/http.js";
import { failure, lookupName, lookupURL, reader } from "../_lib/lookup.js";

export async function onRequest({ request, env }) {
  const refused = notAllowed(request);
  if (refused) return refused;
  const url = new URL(request.url);
  const names = url.searchParams.getAll("name");
  const urls = url.searchParams.getAll("url");
  if (names.length + urls.length !== 1) {
    return problem(400, "give exactly one of name=<server name> and url=<remote URL>");
  }
  try {
    const rd = reader(env, url.origin);
    return ok(request, names.length ? await lookupName(rd, names[0]) : await lookupURL(rd, urls[0]));
  } catch (e) {
    return failure(e, problem);
  }
}
