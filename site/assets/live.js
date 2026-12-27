// What each data-live slot of the docs page shows, from origin.json. Pure, so that a test can
// run it for every language.
import { formatBytes as size } from "./common.js";
import { strings } from "./i18n/index.js";

/** liveText says what each data-live slot on the page shows, from origin.json. */
export function liveText(info, t = strings()) {
  const parts = info.catalog || [];
  const total = parts.reduce((n, p) => n + p.bytes, 0);
  const [one, many] = t.docs.parts;
  const text = {
    "catalog-total": t.docs.catalogTotal(parts.length, parts.length === 1 ? one : many, info.servers, size(total)),
  };
  if (info.notableParts) {
    const sum = (k) => info.notableParts.reduce((n, p) => n + p[k], 0);
    text["notable-total"] = t.docs.notableTotal(size(sum("bytes")), sum("remotes"), sum("servers"));
  }
  return text;
}
