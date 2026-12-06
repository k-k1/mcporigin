// The catalog's tier and reason filters never contradict each other (site/assets/filters.js).
import { test } from "node:test";
import assert from "node:assert/strict";
import { linkedTier, reasonForTier, tierForReason } from "../../site/assets/filters.js";

test("a linked reason implies unconfirmed and wins over another tier", () => {
  assert.deepEqual(linkedTier("first-party", "github-namespace"), { tier: "", pendingTier: "unconfirmed", pendingWhy: "github-namespace" });
  assert.deepEqual(linkedTier(null, "not-read"), { tier: "", pendingTier: "unconfirmed", pendingWhy: "not-read" });
  // A reason this page does not know is kept, for the catalog to check; a malformed one is not.
  assert.equal(linkedTier(null, "something-new").pendingWhy, "something-new");
  assert.deepEqual(linkedTier("warning", "<script>"), { tier: "warning", pendingTier: "", pendingWhy: "" });
  assert.deepEqual(linkedTier("unconfirmed", null), { tier: "", pendingTier: "unconfirmed", pendingWhy: "" });
  assert.deepEqual(linkedTier("warning", null), { tier: "warning", pendingTier: "", pendingWhy: "" });
  assert.deepEqual(linkedTier("mystery", ""), { tier: "", pendingTier: "", pendingWhy: "" });
});

test("choosing a reason selects unconfirmed, choosing another tier drops the reason", () => {
  for (const tier of ["", "first-party", "third-party", "warning", "unconfirmed"]) assert.equal(tierForReason("not-read", tier), "unconfirmed", tier);
  assert.equal(tierForReason("", "warning"), "warning", "clearing the reason keeps the tier");
  for (const tier of ["first-party", "third-party", "warning"]) assert.equal(reasonForTier(tier, "not-read"), "", tier);
  assert.equal(reasonForTier("unconfirmed", "not-read"), "not-read");
  assert.equal(reasonForTier("", "not-read"), "not-read");
});
