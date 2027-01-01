// The stats page: reads the series and fills each section with its panels and its data table.
// Every value goes through textContent or a text node, as everywhere on the site.
import { h, formatTime, tierLabel } from "./common.js";
import { strings } from "./i18n/index.js";
import { initLanguage } from "./lang.js";
import { GROUPS, currentRows, drawPanel, nearest, overlayCounts, parseHistory, registryDNSCounts, registryDNSRows, registryRows, specChanges, valuesOf } from "./stats-chart.js";

const T = strings();
const S = T.stats;

function seriesLabel(group, key) {
  if (group === "tiers") return tierLabel(key);
  if (group === "registry") return S.registry[key];
  if (group === "registryDNS") return S.registryDNS[key];
  return group === "auth" ? T.authOptions[key] : S.registration[key];
}

const count = (v) => (v === null ? S.noValue : v.toLocaleString("en"));

function registryDNSValue(value, r, key) {
  if (value === null) return S.noValue;
  const { published, conclusive, total } = registryDNSCounts(r.registryDNS);
  const [n, d] = key === "keyRate" ? [published, conclusive] : [conclusive, total];
  return `${value.toLocaleString("en", { maximumFractionDigits: 1 })}% (${count(n)} / ${count(d)})`;
}

function panel(group, key, rows) {
  const values = valuesOf(rows, group, key);
  const dns = group === "registryDNS";
  const format = (i) => dns ? registryDNSValue(values[i], rows[i], key) : count(values[i]);
  const name = seriesLabel(group, key);
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("role", "img");
  svg.setAttribute("tabindex", "0");
  const value = h("strong", {});
  const when = h("span", { class: "muted" });
  const box = h("figure", { class: "chart-panel" }, h("figcaption", {}, h("h3", { text: name }), h("p", { class: "readout", "aria-live": "polite" }, value, " ", when)));
  box.append(svg);

  let drawn = null;
  let at = -1;
  const show = (i) => {
    at = i;
    const j = i < 0 ? rows.length - 1 : i;
    value.textContent = format(j);
    when.textContent = S.at(formatTime(rows[j].at), rows[j].spec);
    if (!drawn) return;
    drawn.cross.setAttribute("visibility", i < 0 ? "hidden" : "visible");
    if (i >= 0) {
      drawn.cross.setAttribute("x1", String(drawn.points[i].x));
      drawn.cross.setAttribute("x2", String(drawn.points[i].x));
    }
  };
  svg.setAttribute("aria-label", S.chartLabel(name, format(0), formatTime(rows[0].at), format(rows.length - 1), formatTime(rows.at(-1).at), rows.length));
  svg.addEventListener("pointermove", (e) => {
    if (!drawn) return;
    const r = svg.getBoundingClientRect();
    show(nearest(drawn.points, e.clientX - r.left));
  });
  svg.addEventListener("pointerleave", () => show(-1));
  svg.addEventListener("blur", () => show(-1));
  svg.addEventListener("keydown", (e) => {
    const from = at < 0 ? rows.length - 1 : at;
    const to = { ArrowLeft: from - 1, ArrowRight: from + 1, Home: 0, End: rows.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    show(Math.min(rows.length - 1, Math.max(0, to)));
  });

  // Drawn at its real width, so the text keeps its size on a narrow screen.
  let width = 0;
  const draw = (w) => {
    w = Math.floor(w);
    if (!w || w === width) return;
    width = w;
    drawn = drawPanel(document, svg, rows, values, w, dns);
    show(at);
  };
  return {
    box,
    draw: () => {
      const style = getComputedStyle(box);
      draw(box.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight));
    },
  };
}

function table(group, rows, caption) {
  const keys = [...GROUPS[group].keys];
  const dns = group === "registryDNS";
  const columns = keys.map((k) => valuesOf(rows, group, k).map((value, i) => dns ? registryDNSValue(value, rows[i], k) : count(value)));
  if (dns) {
    for (const key of ["errors", "notChecked"]) {
      keys.push(key);
      columns.push(rows.map((r) => count(registryDNSCounts(r.registryDNS)[key])));
    }
  }
  const head = h("tr", {}, h("th", { scope: "col", text: S.published }), h("th", { scope: "col", text: S.spec }), keys.map((k) => h("th", { scope: "col", class: "num", text: seriesLabel(group, k) })));
  const body = rows.map((r, i) => h("tr", {}, h("th", { scope: "row", text: formatTime(r.at) }), h("td", { text: r.spec }), columns.map((c) => h("td", { class: "num", text: c[i] })))).reverse();
  return h("details", { class: "chart-data" }, h("summary", { text: S.table }),
    h("div", { class: "table-wrap", tabindex: "0", role: "region", "aria-label": caption },
      h("table", {}, h("caption", { class: "visually-hidden", text: caption }), h("thead", {}, head), h("tbody", {}, body))));
}

// bars is one measure of the overlay's lists. The values stand beside the bars, so it needs no axis,
// no data table and nothing to point at.
function bars(title, items) {
  return h("figure", { class: "chart-panel" }, h("figcaption", {}, h("h3", { text: title })),
    h("ul", { class: "bars" }, items.map(({ key, value, width }) => {
      const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      svg.setAttribute("aria-hidden", "true");
      const bar = document.createElementNS("http://www.w3.org/2000/svg", "rect");
      for (const [k, v] of Object.entries({ width: `${width}%`, height: "100%", rx: 3 })) bar.setAttribute(k, String(v));
      svg.append(bar);
      return h("li", {}, h("span", { text: S.overlay[key] }), " ", h("strong", { text: count(value) }), svg);
    })));
}

function renderOverlay(rows) {
  const target = document.getElementById("overlay-counts");
  const c = overlayCounts(rows);
  if (!c) {
    target.replaceChildren(h("p", { class: "muted", text: S.noOverlay }));
    return;
  }
  const share = c.share.toLocaleString("en", { maximumFractionDigits: 1 });
  target.replaceChildren(
    h("p", {}, S.overlayShare(count(c.matched), count(c.active), share), " ", h("span", { class: "muted", text: S.at(formatTime(c.at), c.spec) })),
    h("div", { class: "chart-grid" }, bars(S.overlayEntries, c.entries), bars(S.overlayRemotes, c.remotes)));
}

// extra is the rows of one kind from a series beside the main one, or none: the page stands without
// them.
async function extra(path, source) {
  try {
    const res = await fetch(path, { headers: { Accept: "application/json" } });
    return res.ok ? parseHistory(await res.json(), source) : [];
  } catch {
    return [];
  }
}

// render draws the series and returns what takes the drawing down again.
function render(rows, earlier, asPublished, published) {
  const long = registryRows(rows, earlier, asPublished);
  const panels = [];
  for (const target of document.querySelectorAll("[data-chart]")) {
    const group = target.getAttribute("data-chart");
    const of = group === "registry" ? long : group === "registryDNS" ? registryDNSRows(published) : rows;
    if (group === "registryDNS" && of.length === 0) {
      target.replaceChildren(h("p", { class: "muted", text: S.noRegistryDNS }));
      continue;
    }
    const made = GROUPS[group].keys.map((key) => panel(group, key, of));
    panels.push(...made);
    const caption = target.closest("section").querySelector("h2").textContent;
    target.replaceChildren(h("div", { class: "chart-grid" }, made.map((p) => p.box)), table(group, of, caption));
  }
  renderOverlay(rows);
  const resize = () => panels.forEach((p) => p.draw());
  resize();
  let stop;
  if (globalThis.ResizeObserver) {
    const observer = new ResizeObserver(resize);
    observer.observe(document.getElementById("main"));
    stop = () => observer.disconnect();
  } else {
    addEventListener("resize", resize);
    stop = () => removeEventListener("resize", resize);
  }

  const changes = specChanges(rows); // not the step from the backfill, which was judged later
  document.getElementById("spec-changes").replaceChildren(...changes.map((c) => h("li", { text: S.specChange(formatTime(c.at), c.from, c.to) })));
  return stop;
}

async function main() {
  initLanguage();
  const status = document.getElementById("stats-status");
  try {
    const res = await fetch("/v0/history.json", { cache: "no-cache", headers: { Accept: "application/json" } });
    if (res.status === 404) {
      status.textContent = S.none;
      return;
    }
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const published = parseHistory(await res.json());
    if (!published.length) {
      status.textContent = S.none;
      return;
    }
    const [earlier, current] = await Promise.all([extra("/v0/history-backfill.json", "backfill"), extra("/v0/history-current.json", "rejudge")]);
    let stop;
    const show = (rows, asPublished = false) => {
      stop?.();
      status.textContent = S.summary(rows.length, formatTime(rows[0].at), formatTime(rows.at(-1).at));
      stop = render(rows, earlier, asPublished, published);
    };
    // With a recomputed series the page shows it, and the reader can go back to what was published.
    const choice = document.getElementById("series-choice");
    const asPublished = () => choice.querySelector("input:checked").value === "published";
    const chosen = () => (asPublished() ? published : currentRows(published, current));
    if (current.length) {
      choice.hidden = false;
      choice.addEventListener("change", () => show(chosen(), asPublished()));
      show(chosen(), asPublished());
    } else {
      show(published, true); // nothing recomputed to leave the published rows out for
    }
  } catch (e) {
    status.textContent = S.couldNotLoad(e.message);
  }
}

if (globalThis.document?.getElementById("stats-status")) main();
