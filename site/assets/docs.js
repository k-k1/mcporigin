// The numbers on the page (sizes, counts, the schema version) are read from the live publication
// rather than written into the page, so that the docs never state a figure the feed has moved
// past.
import { fetchJSON, formatTime } from "./common.js";
import { liveText } from "./live.js";
import { strings } from "./i18n/index.js";
import { initLanguage } from "./lang.js";

const T = strings();

initLanguage();
const live = document.getElementById("live");
fetchJSON("/v0/origin.json")
  .then((info) => {
    document.getElementById("schema-version").textContent = String(info.schemaVersion);
    live.textContent = T.docs.live(formatTime(info.generatedAt), info.schemaVersion, info.specVersion, info.servers, info.pages);
    const text = liveText(info);
    for (const el of document.querySelectorAll("[data-live]")) {
      if (text[el.dataset.live]) el.textContent = text[el.dataset.live];
    }
  })
  .catch(() => {
    document.getElementById("schema-version").textContent = T.docs.unavailable;
    live.textContent = "";
    for (const el of document.querySelectorAll("[data-live]")) el.textContent = T.docs.seeOrigin;
  });
