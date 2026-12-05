// The schema version is read from the live publication rather than written into the page, so the
// docs never claim a version the feed has moved past.
import { fetchJSON, formatTime } from "./common.js";

const live = document.getElementById("live");
fetchJSON("/v0/origin.json")
  .then((info) => {
    document.getElementById("schema-version").textContent = String(info.schemaVersion);
    live.textContent = `The current publication was generated ${formatTime(info.generatedAt)}: schemaVersion ${info.schemaVersion}, spec ${info.specVersion}, ${info.servers.toLocaleString("en")} servers on ${info.pages} pages.`;
  })
  .catch(() => {
    document.getElementById("schema-version").textContent = "unavailable (could not read /v0/origin.json)";
    live.textContent = "";
  });
