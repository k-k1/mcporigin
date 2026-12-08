// The addresses of the GitHub issue forms (.github/ISSUE_TEMPLATE/). Pure: no DOM, so that a test
// in Node can check them.

export const ISSUES = "https://github.com/k-k1/mcporigin/issues";

// GitHub answers 414 to an address that is too long and does not say how long that is. Past this,
// values are left for the reporter to type: an unfilled form is better than none.
const MAX_ADDRESS = 6000;

/** judgementReportURL opens the "wrong judgement" form with the server's name and, for one remote,
 * its URL filled in. A field is filled by the query parameter named after its id in
 * wrong-judgement.yml. remoteURL must be the URL as the feed publishes it (query values and
 * credential-like parts already "…"): the issue is public, so never pass anything else. Where not
 * everything fits, a value is left out whole, never cut. */
export function judgementReportURL(name, remoteURL) {
  const values = { title: `Wrong judgement: ${name}`, "server-name": name, "remote-url": remoteURL };
  // Best first. The title only repeats the name, so it is given up before the remote URL where
  // either would do.
  const choices = [["title", "server-name", "remote-url"], ["server-name", "remote-url"], ["title", "server-name"], ["server-name"], []];
  for (const keys of choices) {
    const query = new URLSearchParams({ template: "wrong-judgement.yml" });
    for (const key of keys) if (values[key]) query.set(key, values[key]);
    const address = `${ISSUES}/new?${query}`;
    if (address.length <= MAX_ADDRESS || !keys.length) return address;
  }
}
