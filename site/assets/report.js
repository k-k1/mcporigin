// The addresses of the GitHub issue forms (.github/ISSUE_TEMPLATE/). Pure: no DOM, so that a test
// in Node can check them.

export const ISSUES = "https://github.com/k-k1/mcporigin/issues";

// GitHub answers 414 to an address that is too long and does not say how long that is. Past this,
// the remote URL is left for the reporter to copy.
const MAX_ADDRESS = 6000;

/** judgementReportURL opens the "wrong judgement" form with the server's name and, for one remote,
 * its URL filled in. A field is filled by the query parameter named after its id in
 * wrong-judgement.yml. remoteURL must be the URL as the feed publishes it (query values and
 * credential-like parts already "…"): the issue is public, so never pass anything else. */
export function judgementReportURL(name, remoteURL) {
  const query = new URLSearchParams({ template: "wrong-judgement.yml", title: `Wrong judgement: ${name}`, "server-name": name });
  const bare = `${ISSUES}/new?${query}`;
  if (!remoteURL) return bare;
  query.set("remote-url", remoteURL);
  const full = `${ISSUES}/new?${query}`;
  return full.length > MAX_ADDRESS ? bare : full;
}
