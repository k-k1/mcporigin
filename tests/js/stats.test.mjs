// The charts of the stats page (site/assets/stats-chart.js). Run with
// `node --test tests/js/*.test.mjs`; no DOM is needed.
import { test } from "node:test";
import assert from "node:assert/strict";
import { GROUPS, HEIGHT, currentRows, drawPanel, layout, nearest, OVERLAY_LISTS, overlayCounts, parseHistory, registryDNSRows, registryRows, specChanges, tickLabel, valuesOf, xLabels, yScale } from "../../site/assets/stats-chart.js";
import { CATALOGUES } from "../../site/assets/i18n/index.js";

const DAY = 86400000;
const START = Date.parse("2026-12-10T03:17:00Z");

function series(n, spec = () => "0.14-draft") {
  return {
    historyVersion: 1,
    rows: Array.from({ length: n }, (_, i) => ({
      source: "run",
      generatedAt: new Date(START + i * DAY).toISOString(),
      specVersion: spec(i),
      active: {
        tiers: { "first-party": 28000 + i, "third-party": 900, warning: 0, unconfirmed: 30000 },
        auth: { oauth: 10, none: 20, other: 3, unknown: 4 },
        oauth: { registration: { cimd: 1, dcr: 2, both: 3, none: 4 } },
      },
    })),
  };
}

test("parseHistory reads the rows and refuses what is not a series", () => {
  assert.equal(parseHistory(series(3)).length, 3);
  for (const bad of [null, {}, { historyVersion: 2, rows: [] }, { historyVersion: 1 }]) assert.throws(() => parseHistory(bad));
});

test("DNS publishing keys chart starts at observation and uses conclusive domains", () => {
  const data = series(4);
  data.rows[1].registryDNS = { published: 1, absent: 0, errors: 0, notChecked: 0 };
  data.rows[2].generatedAt = new Date(START + DAY + 60_000).toISOString();
  data.rows[2].registryDNS = { published: 1, absent: 3, errors: 2, notChecked: 2 };
  data.rows[3].registryDNS = { published: 0, absent: 0, errors: 2, notChecked: 2 };
  const rows = registryDNSRows(parseHistory(data));
  assert.deepEqual(rows.map((r) => r.at), [data.rows[2].generatedAt, data.rows[3].generatedAt]);
  assert.deepEqual(valuesOf(rows, "registryDNS", "keyRate"), [25, null]);
  assert.deepEqual(valuesOf(rows, "registryDNS", "coverage"), [50, 0]);
  const g = layout(rows, valuesOf(rows, "registryDNS", "keyRate"), 400, true);
  assert.deepEqual(g.ticks.map((tick) => tick.value), [0, 25, 50, 75, 100]);
});

test("a missing value is a gap, not a zero", () => {
  const data = series(3);
  data.rows[1].active.auth = null;
  const rows = parseHistory(data);
  assert.deepEqual(valuesOf(rows, "auth", "oauth"), [10, null, 10]);
  const g = layout(rows, valuesOf(rows, "auth", "oauth"), 400);
  assert.equal(g.path.match(/M/g).length, 2);
  assert.doesNotMatch(g.path, /L|NaN/);
  assert.equal(nearest(g.points, g.points[1].x + 1), 2);
});

test("only runs' rows are drawn, and only counts", () => {
  const data = series(4);
  data.rows[0].source = "backfill";
  delete data.rows[1].source;
  data.rows[2].active.auth.oauth = -1;
  data.rows[3].active.auth.oauth = 1.5;
  const rows = parseHistory(data);
  assert.equal(rows.length, 2);
  assert.deepEqual(valuesOf(rows, "auth", "oauth"), [null, null]);
});

test("a count too large to be one is missing, and the panel is still drawn", () => {
  const data = series(3);
  data.rows[0].active.auth.oauth = 1.79e308;
  data.rows[1].active.auth.oauth = 2 ** 53;
  data.rows[2].active.auth.oauth = Number.MAX_SAFE_INTEGER;
  const rows = parseHistory(data);
  const values = valuesOf(rows, "auth", "oauth");
  assert.deepEqual(values, [null, null, Number.MAX_SAFE_INTEGER]);
  const g = layout(rows, values, 400);
  assert.ok(g.ticks.length <= 6 && g.ticks.every((t) => Number.isFinite(t.value) && Number.isFinite(t.y)));
});

test("the backfilled days are read apart, and have the registry's counts only", () => {
  const data = {
    historyVersion: 1,
    rows: [{ source: "backfill", generatedAt: "2026-01-01T17:38:00Z", specVersion: "0.16-draft",
      servers: { active: 5 }, remotes: { active: 7 }, active: { tiers: null, auth: null, oauth: null, facts: { H: { pass: 3 } } } }],
  };
  assert.equal(parseHistory(data).length, 0);
  const rows = parseHistory(data, "backfill");
  assert.deepEqual(["servers", "remotes", "host", "lookalike"].map((k) => valuesOf(rows, "registry", k)[0]), [5, 7, 3, null]);
  assert.deepEqual(valuesOf(rows, "tiers", "first-party"), [null]);
  for (const lang of Object.keys(CATALOGUES)) assert.deepEqual(Object.keys(CATALOGUES[lang].stats.registry), GROUPS.registry.keys, lang);
});

test("the registry's counts take the backfill over the recovered days", () => {
  const data = series(3);
  data.rows[0].recovered = true;
  const rows = parseHistory(data);
  const earlier = [{ time: rows[0].time - DAY }, { time: rows[0].time + 1 }];
  assert.deepEqual(registryRows(rows, earlier).map((r) => r.time), [earlier[0].time, earlier[1].time, rows[1].time, rows[2].time]);
  assert.equal(registryRows(rows, []).length, 3);
});

test("the registry's counts leave out appended rows of older rules where the backfill has the day", () => {
  const rows = parseHistory(series(5, (i) => (i < 2 ? "0.14-draft" : "0.22-draft")));
  // The backfill's days run to the one before the newest row's, under the rules of its last row.
  const earlier = Array.from({ length: 5 }, (_, i) => ({ time: rows[0].time - DAY + i * DAY, spec: "0.22-draft" }));
  const cut = registryRows(rows, earlier);
  assert.equal(cut.length, 3 + 3); // three backfilled days, then the appended rows from the first of today's rules
  assert.ok(cut.every((r) => r.spec === "0.22-draft"));
  assert.deepEqual(specChanges(registryRows(rows, earlier)), []);
  // As published nothing is left out, and the change is marked.
  assert.equal(registryRows(rows, earlier, true).length, 1 + 5);
  assert.deepEqual(specChanges(registryRows(rows, earlier, true)).map((c) => c.to), ["0.14-draft", "0.22-draft"]);
  // Backfill of other rules, or one that stops short: the appended rows begin where they did, marked.
  const old = earlier.map((r) => ({ ...r, spec: "0.16-draft" }));
  assert.deepEqual(registryRows(rows, old).map((r) => r.time), [...old.filter((r) => r.time < rows[0].time), ...rows].map((r) => r.time));
  assert.deepEqual(specChanges(registryRows(rows, old)).map((c) => c.to), ["0.14-draft", "0.22-draft"]);
  assert.equal(registryRows(rows, earlier.slice(0, 1)).length, 1 + 5);
});

test("an appended row of older rules goes only where the backfill has its UTC day", () => {
  const at = (iso, spec) => ({ at: iso, time: Date.parse(iso), spec });
  // The backfill's last day is 12-08 17:38; the next appended rows are early on 12-09 (old rules,
  // no backfill for that day), then later the same day by the backfill's rules.
  const earlier = [at("2026-12-07T17:38:00Z", "0.22-draft"), at("2026-12-08T17:38:00Z", "0.22-draft")];
  const rows = [
    at("2026-12-08T17:38:17Z", "0.14-draft"), // the backfill has 12-08
    at("2026-12-08T20:56:12Z", "0.15-draft"), // and again, a second one of the same day
    at("2026-12-09T05:18:00Z", "0.19-draft"), // 12-09 has none: stays, marked
    at("2026-12-09T18:00:00Z", "0.22-draft"),
  ];
  const out = registryRows(rows, earlier);
  assert.deepEqual(out.map((r) => r.at), [earlier[0].at, earlier[1].at, rows[2].at, rows[3].at]);
  assert.deepEqual(specChanges(out).map((c) => c.to), ["0.19-draft", "0.22-draft"]);
});

test("today's rules take the recomputed rows, and the published ones where there are none", () => {
  const published = parseHistory(series(5, (i) => (i < 1 ? "0.14-draft" : "0.16-draft")));
  const data = series(3, () => "0.17-draft");
  data.rows.forEach((r, i) => {
    r.source = "rejudge";
    r.generatedAt = published[i + 1].at;
  });
  assert.equal(parseHistory(data).length, 0);
  const rows = currentRows(published, parseHistory(data, "rejudge"));
  assert.deepEqual(rows.map((r) => r.spec), ["0.14-draft", "0.17-draft", "0.17-draft", "0.17-draft", "0.16-draft"]);
  assert.deepEqual(specChanges(rows).map((c) => c.index), [1, 4]);
  assert.equal(currentRows(published, []), published);
});

test("every group has a label for every key in both languages", () => {
  for (const lang of ["en", "ja"]) {
    assert.deepEqual(Object.keys(CATALOGUES[lang].stats.registration), GROUPS.registration.keys, lang);
    assert.deepEqual(Object.keys(CATALOGUES[lang].authOptions), ["", ...GROUPS.auth.keys], lang);
    assert.deepEqual(Object.keys(CATALOGUES[lang].tiers), GROUPS.tiers.keys);
  }
});

test("yScale starts at zero with round, whole steps that reach the maximum", () => {
  for (const max of [0, 1, 2, 3, 7, 99, 101, 9999, 28723, 61000]) {
    const { top, ticks } = yScale(max);
    assert.ok(top >= max && top > 0, `${max}: top ${top}`);
    assert.equal(ticks[0], 0);
    assert.equal(ticks.at(-1), top);
    assert.ok(ticks.length >= 2 && ticks.length <= 6, `${max}: ${ticks}`);
    assert.ok(ticks.every(Number.isInteger), `${max}: ${ticks}`);
  }
  assert.equal(tickLabel(30000), "30K");
  assert.equal(tickLabel(1500), "1,500");
});

test("one point sits in the middle and two span the panel", () => {
  let rows = parseHistory(series(1));
  let g = layout(rows, valuesOf(rows, "tiers", "first-party"), 400);
  assert.equal(g.points[0].x, (g.x0 + g.x1) / 2);
  assert.ok(g.points[0].y >= g.top && g.points[0].y <= g.base);
  assert.deepEqual(xLabels(rows), ["2026-12-10"]);
  rows = parseHistory(series(2));
  g = layout(rows, valuesOf(rows, "tiers", "first-party"), 400);
  assert.deepEqual(g.points.map((p) => p.x), [g.x0, g.x1]);
  assert.deepEqual(xLabels(rows), ["2026-12-10", "2026-12-11"]);
  // Two runs of one day are told apart by the time.
  const sameDay = series(2);
  sameDay.rows[1].generatedAt = "2026-12-10T09:00:00Z";
  assert.deepEqual(xLabels(parseHistory(sameDay)), ["12-10 03:17", "12-10 09:00"]);
  // All zeroes lie on the baseline.
  assert.equal(layout(rows, [0, 0], 400).points[0].y, g.base);
});

test("spec version changes are marked, and labels that would collide are left out", () => {
  const rows = parseHistory(series(30, (i) => (i < 10 ? "0.14-draft" : i < 11 ? "0.15-draft" : "0.16-draft")));
  assert.deepEqual(specChanges(rows).map((c) => [c.index, c.from, c.to]), [[10, "0.14-draft", "0.15-draft"], [11, "0.15-draft", "0.16-draft"]]);
  const g = layout(rows, valuesOf(rows, "tiers", "warning"), 400);
  assert.deepEqual(g.marks.map((m) => m.label), ["0.15-draft", ""]);
  assert.equal(g.marks[0].x, g.points[10].x);
  // Room for both when they are far enough apart; not when the second turns left onto the first.
  const apart = parseHistory(series(30, (i) => (i < 12 ? "0.14-draft" : i < 22 ? "0.15-draft" : "0.16-draft")));
  const labels = (width) => layout(apart, valuesOf(apart, "tiers", "warning"), width).marks.map((m) => m.label);
  assert.deepEqual(labels(500), ["0.15-draft", "0.16-draft"]);
  assert.deepEqual(labels(302), ["0.15-draft", "0.16-draft"]);
  assert.deepEqual(labels(200), ["0.15-draft", ""]);
  const late = parseHistory(series(30, (i) => (i < 29 ? "0.14-draft" : "0.15-draft")));
  assert.equal(layout(late, valuesOf(late, "tiers", "warning"), 400).marks[0].anchor, "end");
});

// A stand-in for the SVG DOM.
const doc = {
  createElementNS: (ns, tag) => ({
    ns, tag, attrs: {}, children: [], textContent: "",
    setAttribute(k, v) { this.attrs[k] = v; },
    replaceChildren(...nodes) { this.children = nodes; },
  }),
};

function draw(n, width = 400, spec) {
  const rows = parseHistory(series(n, spec));
  const svg = doc.createElementNS("", "svg");
  drawPanel(doc, svg, rows, valuesOf(rows, "tiers", "first-party"), width);
  const of = (tag) => svg.children.filter((c) => c.tag === tag);
  return { svg, of };
}

test("drawPanel draws a short and a long series without a style attribute or a broken number", () => {
  for (const [n, dots] of [[1, 1], [2, 2], [30, 1], [400, 1]]) {
    for (const width of [260, 900]) {
      const { svg, of } = draw(n, width, (i) => (i < 1 ? "a" : "b"));
      assert.equal(svg.attrs.viewBox, `0 0 ${width} ${HEIGHT}`);
      assert.equal(of("circle").length, dots, `${n} points`);
      assert.equal(of("path").length, 1);
      for (const node of svg.children) {
        assert.equal(node.attrs.style, undefined); // the CSP has no room for inline styles
        for (const v of Object.values(node.attrs)) assert.doesNotMatch(String(v), /NaN|Infinity|undefined/);
        for (const k of ["cx", "x", "x1", "x2"]) if (k in node.attrs && !node.attrs.visibility) assert.ok(node.attrs[k] >= 0 && node.attrs[k] <= width, `${node.tag} ${k}=${node.attrs[k]}`);
      }
    }
  }
});

const overlay = (entries, remotes, all) => ({ ...Object.fromEntries(OVERLAY_LISTS.map((k, i) => [k, { entries: entries[i], remotes: remotes[i] }])), remotes: all });

test("the overlay's counts come from the newest row that has them", () => {
  const data = series(4);
  data.rows.forEach((r) => (r.remotes = { active: 1000 }));
  assert.equal(overlayCounts(parseHistory(data)), null);
  data.rows[1].overlay = overlay([1, 1, 1, 1], [1, 1, 1, 1], 4);
  data.rows[2].overlay = overlay([28, 17, 7, 2], [5, 20, 40, 10], 70);
  // The last row lacks the field; a damaged one is passed over like it.
  const c = overlayCounts(parseHistory(data));
  assert.equal(c.at, data.rows[2].generatedAt);
  assert.deepEqual([c.matched, c.active, c.share], [70, 1000, 7]);
  assert.deepEqual(c.entries.map((b) => b.value), [28, 17, 7, 2]);
  // Each measure has its own scale, from zero to its largest.
  assert.deepEqual(c.remotes.map((b) => b.width), [12.5, 50, 100, 25]);
  assert.equal(c.entries[0].width, 100);
  for (const bad of [{ remotes: 1 }, { ...data.rows[2].overlay, integrators: undefined }, overlay([1, 1, 1, -1], [1, 1, 1, 1], 1), overlay([1, 1, 1, 1], [1001, 0, 0, 0], 1001)]) {
    data.rows[3].overlay = bad;
    assert.equal(overlayCounts(parseHistory(data)).at, data.rows[2].generatedAt);
  }
});

test("lists that apply to nothing have no bar, not a broken one", () => {
  const data = series(1);
  data.rows[0].remotes = { active: 0 };
  data.rows[0].overlay = overlay([0, 0, 0, 0], [0, 0, 0, 0], 0);
  const c = overlayCounts(parseHistory(data));
  assert.equal(c.share, 0);
  assert.ok([...c.entries, ...c.remotes].every((b) => b.width === 0));
});

test("every overlay list has a label in both languages", () => {
  for (const lang of ["en", "ja"]) assert.deepEqual(Object.keys(CATALOGUES[lang].stats.overlay), OVERLAY_LISTS, lang);
});
