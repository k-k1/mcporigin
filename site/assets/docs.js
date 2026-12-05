// The docs state the schema version they were written for; the live publication says which one is
// being served, so a reader can tell when the two differ.
import { fetchJSON, formatTime } from "./common.js";

const live = document.getElementById("live");
fetchJSON("/v0/origin.json")
  .then((info) => {
    document.getElementById("schema-version").textContent = String(info.schemaVersion);
    live.textContent = `The current publication was generated ${formatTime(info.generatedAt)}: schemaVersion ${info.schemaVersion}, spec ${info.specVersion}, ${info.servers.toLocaleString("en")} servers on ${info.pages} pages.`;
  })
  .catch(() => {
    live.textContent = "";
  });
