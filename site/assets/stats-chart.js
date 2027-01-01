// The charts of the stats page, drawn from /v0/history.json (SPEC.md, History) as inline SVG with
// no library. Each series has a panel and a scale of its own: the largest series is thousands of
// times the smallest, which one shared axis would flatten to nothing. Every scale starts at zero.
//
// Nothing here touches the global document: the caller passes it, so node can test the drawing.

const SVG_NS = "http://www.w3.org/2000/svg";

const DAY = 86400000;

const fact = (r, letter, result) => r.active?.facts?.[letter]?.[result];

export const GROUPS = {
  // Needs no reading, so the backfilled days have it too.
  registry: {
    keys: ["servers", "remotes", "namespace", "host", "claim", "lookalike"],
    of: (r) => ({
      servers: r.servers?.active,
      remotes: r.remotes?.active,
      namespace: fact(r, "N", "pass"),
      host: fact(r, "H", "pass"),
      claim: fact(r, "C", "fail"),
      lookalike: fact(r, "L", "fail"),
    }),
  },
  tiers: { keys: ["first-party", "third-party", "warning", "unconfirmed"], of: (r) => r.active?.tiers },
  auth: { keys: ["oauth", "none", "other", "unknown"], of: (r) => r.active?.auth },
  registration: { keys: ["cimd", "dcr", "both", "none"], of: (r) => r.active?.oauth?.registration },
  registryDNS: {
    keys: ["keyRate", "coverage"],
    of: (r) => {
      const counts = registryDNSCounts(r.registryDNS);
      if (!counts) return undefined;
      return { keyRate: percent(counts.published, counts.conclusive), coverage: percent(counts.conclusive, counts.total) };
    },
  },
};

const count = (v) => Number.isSafeInteger(v) && v >= 0;
const percent = (n, d) => d ? 100 * n / d : null;

export function registryDNSCounts(observation) {
  if (!observation) return null;
  const { published, absent, errors, notChecked } = observation;
  if (![published, absent, errors, notChecked].every(count)) return null;
  const conclusive = published + absent;
  const total = conclusive + errors + notChecked;
  if (!count(total)) return null;
  return { published, conclusive, total, errors, notChecked };
}

/** Use the last observed publication of each UTC day in the as-published history. */
export function registryDNSRows(published) {
  const days = new Map();
  for (const r of published) {
    if (registryDNSCounts(r.registryDNS)) days.set(Math.floor(r.time / DAY), r);
  }
  return [...days.values()];
}

/** The overlay's lists, in the order of the file. */
export const OVERLAY_LISTS = ["organisations", "sharedPlatforms", "integrators", "delegatedIdentityProviders"];

/** overlayCounts is the newest row that counts the overlay (SPEC.md, History: `overlay`), or null
 * when none does. A row that counts more remotes than there are is passed over. Each list has its entries and remotes, and each of the two its share of the
 * largest of its kind, in percent, for a bar. share is of all active remotes. */
export function overlayCounts(rows) {
  const row = rows.findLast(({ overlay, remotes }) =>
    overlay && count(overlay.remotes) && count(remotes?.active) && overlay.remotes <= remotes.active && OVERLAY_LISTS.every((k) => count(overlay[k]?.entries) && count(overlay[k]?.remotes)));
  if (!row) return null;
  const bars = (kind) => {
    const max = Math.max(...OVERLAY_LISTS.map((k) => row.overlay[k][kind]));
    return OVERLAY_LISTS.map((key) => ({ key, value: row.overlay[key][kind], width: percent(row.overlay[key][kind], max) ?? 0 }));
  };
  return { at: row.at, spec: row.spec, matched: row.overlay.remotes, active: row.remotes.active, share: percent(row.overlay.remotes, row.remotes.active) ?? 0, entries: bars("entries"), remotes: bars("remotes") };
}

/** parseHistory returns the rows of one kind (SPEC.md, History: `source`) that have a time, oldest
 * first: the runs' rows unless another is asked for. It throws when the file is not a
 * series. */
export function parseHistory(data, source = "run") {
  if (data?.historyVersion !== 1 || !Array.isArray(data.rows)) throw new Error("not a history series of version 1");
  return data.rows
    .filter((row) => row?.source === source)
    .map((row) => ({ at: row?.generatedAt, time: Date.parse(row?.generatedAt), spec: String(row?.specVersion ?? ""), recovered: row?.recovered === true, servers: row?.servers, remotes: row?.remotes, active: row?.active, registryDNS: row?.registryDNS, overlay: row?.overlay }))
    .filter((r) => !Number.isNaN(r.time))
    .sort((a, b) => a.time - b.time);
}

/** registryRows are the rows of the registry's counts, which reach back to its first day: the
 * backfill, then the appended rows. The recovered rows were judged by old rules, which the backfill
 * of the same days is not, and would show as steps the Registry never took.
 *
 * The backfill is made by the specVersion of its last row (SPEC.md, History: backfill). An appended
 * row of another specVersion is left out only where the backfill has a row of its UTC day, and
 * only before the first appended row of the backfill's specVersion, so that the chart has no step
 * where only the rules changed. As published, nothing is left out. Where no appended row has that
 * specVersion, or the backfill has not got the day, the appended row stays and the change of
 * specVersion is marked. (The rules are told apart by specVersion: the same one can come with
 * another overlay.) */
export function registryRows(rows, earlier, asPublished = false) {
  const appended = rows.filter((r) => !r.recovered);
  if (!earlier.length) return rows;
  let kept = appended;
  const same = asPublished ? undefined : appended.find((r) => r.spec === earlier.at(-1).spec);
  if (same) {
    const days = new Set(earlier.map((r) => Math.floor(r.time / DAY)));
    kept = appended.filter((r) => r.time >= same.time || !days.has(Math.floor(r.time / DAY)));
  }
  const start = kept[0]?.time ?? Infinity;
  return [...earlier.filter((r) => r.time < start), ...kept];
}

/** currentRows is the series under today's rules (SPEC.md, History: current rules): the recomputed
 * rows, and the published ones where there is none, before the archive began or after its last.
 * Where one gives way to the other the specVersion differs, so it is marked like any change. */
export function currentRows(published, current) {
  if (!current.length) return published;
  const first = current[0].time;
  const last = current.at(-1).time;
  return [...published.filter((r) => r.time < first), ...current, ...published.filter((r) => r.time > last)];
}

/** valuesOf is one series of a group; null where a row does not have it, which is not zero. */
export function valuesOf(rows, group, key) {
  return rows.map((r) => {
    const v = GROUPS[group].of(r)?.[key];
    if (group === "registryDNS") return Number.isFinite(v) ? v : null;
    // Past the safe integers a scale's arithmetic overflows and its ticks never end.
    return count(v) ? v : null;
  });
}

/** specChanges are the rows whose specVersion differs from the row before. */
export function specChanges(rows) {
  const out = [];
  for (let i = 1; i < rows.length; i++) {
    if (rows[i].spec !== rows[i - 1].spec) out.push({ index: i, time: rows[i].time, at: rows[i].at, from: rows[i - 1].spec, to: rows[i].spec });
  }
  return out;
}

/** yScale is the top of an axis from zero and its ticks: round steps of 1, 2 or 5, at most four. */
export function yScale(max) {
  const want = Math.max(max, 1) / 4;
  const unit = 10 ** Math.floor(Math.log10(want));
  const step = Math.max(1, [1, 2, 5, 10].map((m) => m * unit).find((s) => s >= want));
  const top = step * Math.max(1, Math.ceil(max / step));
  const ticks = [];
  for (let v = 0; v <= top; v += step) ticks.push(v);
  return { top, ticks };
}

export function tickLabel(v) {
  if (v >= 1e6) return `${v / 1e6}M`;
  if (v >= 1e4) return `${v / 1e3}K`;
  return v.toLocaleString("en");
}

export const HEIGHT = 180;
const MARGIN = { left: 44, right: 10, top: 18, bottom: 22 };
const CHAR_WIDTH = 6.5; // of a label's 11px text, a little generous

/** layout places a series in a panel of the given width. A single time sits in the middle; times
 * are spaced as they are apart, so a missed day leaves its room. */
export function layout(rows, values, width, percentage = false) {
  const x0 = MARGIN.left + 6;
  const x1 = Math.max(x0 + 1, width - MARGIN.right - 6);
  const base = HEIGHT - MARGIN.bottom;
  const first = rows[0]?.time ?? 0;
  const span = (rows.at(-1)?.time ?? 0) - first;
  const x = (time) => (span > 0 ? x0 + ((time - first) / span) * (x1 - x0) : (x0 + x1) / 2);
  const scale = percentage ? { top: 100, ticks: [0, 25, 50, 75, 100] } : yScale(Math.max(0, ...values.filter((v) => v !== null)));
  const y = (v) => base - (v / scale.top) * (base - MARGIN.top);
  const points = rows.map((r, i) => ({ x: x(r.time), y: values[i] === null ? null : y(values[i]), value: values[i] }));
  let path = "";
  let pen = false;
  for (const p of points) {
    if (p.y === null) {
      pen = false;
      continue;
    }
    path += `${pen ? "L" : "M"}${p.x.toFixed(1)} ${p.y.toFixed(1)}`;
    pen = true;
  }
  // Every spec change has its line. Its label turns left where it would leave the panel, and is
  // left out where it would run into the one before.
  let taken = -Infinity;
  const marks = specChanges(rows).map((c) => {
    const at = x(c.time);
    const size = c.to.length * CHAR_WIDTH + 3;
    const anchor = at + size > width ? "end" : "start";
    const left = anchor === "end" ? at - size : at;
    const label = left >= taken ? c.to : "";
    if (label) taken = left + size + 4;
    return { x: at, label, anchor };
  });
  return { x0, x1, base, top: MARGIN.top, points, path, marks, ticks: scale.ticks.map((v) => ({ value: v, y: y(v) })) };
}

/** xLabels names the ends of the time axis, with the time of day when both are one day. */
export function xLabels(rows) {
  if (!rows.length) return [];
  const iso = (r) => new Date(r.time).toISOString();
  const ends = rows.length === 1 ? [rows[0]] : [rows[0], rows.at(-1)];
  const sameDay = ends.length === 2 && iso(ends[0]).slice(0, 10) === iso(ends[1]).slice(0, 10);
  return ends.map((r) => (sameDay ? iso(r).slice(5, 16).replace("T", " ") : iso(r).slice(0, 10)));
}

/** nearest is the index of the point nearest to x that has a value. */
export function nearest(points, x) {
  let best = -1;
  points.forEach((p, i) => {
    if (p.y !== null && (best < 0 || Math.abs(p.x - x) < Math.abs(points[best].x - x))) best = i;
  });
  return best;
}

function el(doc, tag, attrs, text) {
  const node = doc.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) node.setAttribute(k, String(v));
  if (text !== undefined) node.textContent = text;
  return node;
}

/** drawPanel fills svg with the series at this width and returns its layout and the crosshair. */
export function drawPanel(doc, svg, rows, values, width, percentage = false) {
  const g = layout(rows, values, width, percentage);
  svg.setAttribute("viewBox", `0 0 ${width} ${HEIGHT}`);
  svg.setAttribute("width", String(width));
  svg.setAttribute("height", String(HEIGHT));
  const nodes = [];
  for (const t of g.ticks) {
    nodes.push(el(doc, "line", { class: t.value ? "grid" : "axis", x1: MARGIN.left, x2: width - MARGIN.right, y1: t.y, y2: t.y }));
    nodes.push(el(doc, "text", { class: "tick", x: MARGIN.left - 6, y: t.y + 4, "text-anchor": "end" }, percentage ? `${t.value}%` : tickLabel(t.value)));
  }
  for (const m of g.marks) {
    nodes.push(el(doc, "line", { class: "spec-mark", x1: m.x, x2: m.x, y1: g.top - 4, y2: g.base }));
    if (m.label) nodes.push(el(doc, "text", { class: "spec-label", x: m.x + (m.anchor === "end" ? -3 : 3), y: g.top - 7, "text-anchor": m.anchor }, m.label));
  }
  const labels = xLabels(rows);
  labels.forEach((label, i) => {
    const [x, anchor] = labels.length === 1 ? [g.points[0].x, "middle"] : i === 0 ? [MARGIN.left, "start"] : [width - MARGIN.right, "end"];
    nodes.push(el(doc, "text", { class: "tick", x, y: HEIGHT - 6, "text-anchor": anchor }, label));
  });
  const cross = el(doc, "line", { class: "cross", x1: 0, x2: 0, y1: g.top, y2: g.base, visibility: "hidden" });
  nodes.push(cross);
  if (g.path) nodes.push(el(doc, "path", { class: "series", d: g.path }));
  // A short series shows each run; a long one its last, and any point no line reaches.
  const last = g.points.findLastIndex((p) => p.y !== null);
  g.points.forEach((p, i) => {
    const alone = (g.points[i - 1]?.y ?? null) === null && (g.points[i + 1]?.y ?? null) === null;
    if (p.y !== null && (g.points.length <= 14 || i === last || alone)) nodes.push(el(doc, "circle", { class: "dot", cx: p.x, cy: p.y, r: 4 }));
  });
  svg.replaceChildren(...nodes);
  return { ...g, cross, last };
}
