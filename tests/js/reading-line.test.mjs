// The reading line: a redirect a reading did not follow is said to be one, so that nobody takes the
// tier to cover the address it leads to.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readingLine } from "../../site/assets/common.js";
import { CATALOGUES } from "../../site/assets/i18n/index.js";

class FakeNode {
  children = [];
  setAttribute() {}
  append(...n) {
    this.children.push(...n);
  }
  set textContent(v) {
    this.children = [v];
  }
}

const text = (n) => (n instanceof FakeNode ? n.children.map(text).join("") : String(n));

function line(lang, reading) {
  globalThis.Node = FakeNode;
  globalThis.document = { documentElement: { lang }, createElement: () => new FakeNode(), createTextNode: (t) => t };
  return text(readingLine({ readAt: "2026-12-24T03:26:35Z", reading }));
}

for (const lang of ["en", "ja"]) {
  const { redirect } = CATALOGUES[lang].reading;

  test(`${lang}: a redirect says it was not followed`, () => {
    for (const status of [301, 302, 303, 307, 308]) {
      assert.ok(line(lang, { status }).endsWith(` · HTTP ${status}${redirect}`), `${status}`);
    }
  });

  test(`${lang}: another answer, or none, does not`, () => {
    for (const status of [200, 304, 401, 404, 500]) {
      assert.ok(line(lang, { status }).endsWith(` · HTTP ${status}`), `${status}`);
    }
    assert.ok(!line(lang, undefined).includes(redirect));
  });
}
