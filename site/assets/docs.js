// The numbers on the page (sizes, counts, the schema version) are read from the live publication
// rather than written into the page, so that the docs never state a figure the feed has moved
// past.
import { fetchJSON, formatTime, formatBytes as size } from "./common.js";

const count = (n, noun) => `${n.toLocaleString("en")} ${noun}`;

/** liveText says what each data-live slot on the page shows, from origin.json. */
export function liveText(info) {
  const parts = info.catalog || [];
  const total = parts.reduce((n, p) => n + p.bytes, 0);
  const text = {
    "catalog-total": `${count(parts.length, parts.length === 1 ? "part" : "parts")} of ${count(info.servers, "servers")}, ${size(total)}`,
  };
  if (info.notable) {
    text["notable-total"] = `${size(info.notable.bytes)} for ${count(info.notable.remotes, "remotes")} of ${count(info.notable.servers, "servers")}`;
  }
  return text;
}

const live = document.getElementById("live");
fetchJSON("/v0/origin.json")
  .then((info) => {
    document.getElementById("schema-version").textContent = String(info.schemaVersion);
    live.textContent = `The current publication was generated ${formatTime(info.generatedAt)}: schemaVersion ${info.schemaVersion}, spec ${info.specVersion}, ${info.servers.toLocaleString("en")} servers on ${info.pages} pages.`;
    const text = liveText(info);
    for (const el of document.querySelectorAll("[data-live]")) {
      if (text[el.dataset.live]) el.textContent = text[el.dataset.live];
    }
  })
  .catch(() => {
    document.getElementById("schema-version").textContent = "unavailable (could not read /v0/origin.json)";
    live.textContent = "";
    for (const el of document.querySelectorAll("[data-live]")) el.textContent = "see /v0/origin.json";
  });
