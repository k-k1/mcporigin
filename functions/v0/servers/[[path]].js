// GET /v0/servers/{name}/versions/latest, as the Registry's own API has it, so that a client
// written for the Registry reads mcporigin's entry (the same {server, _meta} as on a page) with
// no change but the host. {name} is URL-encoded in the Registry's API ("com.notion%2Fmcp"); a
// name whose "/" was not encoded is read too. Only the version mcporigin keeps is served, which is
// the Registry's latest: "latest" or that version's own string, nothing else. The pages under
// /v0/servers/pages/ are files, which _routes.json leaves out. This catch-all also receives
// /v0/servers itself, which it hands to servers.js.
import { problem, notAllowed, ok } from "../../_lib/http.js";
import { LookupError, byName } from "../../_lib/lookup.js";
import { onRequest as pages } from "../servers.js";

const ROUTE = /^\/v0\/servers\/(.+)\/versions\/([^/]+)$/;

export async function onRequest(context) {
  const { request, env } = context;
  const refused = notAllowed(request);
  if (refused) return refused;
  const url = new URL(request.url);
  // A catch-all route also takes /v0/servers itself, ahead of servers.js: hand the list on.
  if (url.pathname === "/v0/servers" || url.pathname === "/v0/servers/") return pages(context);
  const m = ROUTE.exec(url.pathname);
  if (!m) return problem(404, "only /v0/servers/{name}/versions/latest is served here; /v0/servers lists the servers");
  let name, version;
  try {
    name = decodeURIComponent(m[1]);
    version = decodeURIComponent(m[2]);
  } catch {
    return problem(400, "the name and version must be URL-encoded");
  }
  try {
    const found = await byName(env, url.origin, name);
    if (!found || (version !== "latest" && version !== found.entry.server.version)) {
      return problem(404, "no such server version in the publication; only the latest version of a server is kept");
    }
    return ok(request, found.entry);
  } catch (e) {
    if (e instanceof LookupError) return problem(e.status, e.message);
    throw e;
  }
}
