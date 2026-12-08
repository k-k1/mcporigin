// The catalog's tier and reason filters never contradict each other, whatever the order of links,
// clicks and loading (site/assets/filters.js).
import { test } from "node:test";
import assert from "node:assert/strict";
import { chooseReason, chooseTier, fromLink, linkParams, loaded } from "../../site/assets/filters.js";

const KNOWN = ["status-not-active", "github-namespace", "platform-account", "not-read", "issuer-unknown", "host-not-in-namespace"];
const S = (tier = "", why = "", pendingTier = "", pendingWhy = "") => ({ tier, why, pendingTier, pendingWhy });

test("links: a known reason wins over the tier, an unknown one waits and leaves the tier alone", () => {
  assert.deepEqual(fromLink("first-party", "github-namespace"), S("", "", "unconfirmed", "github-namespace"));
  assert.deepEqual(fromLink(null, "not-read"), S("", "", "unconfirmed", "not-read"));
  assert.deepEqual(fromLink("warning", "future-value"), S("warning", "", "", "future-value"));
  assert.deepEqual(fromLink(null, "future-value"), S("", "", "", "future-value"));
  assert.deepEqual(fromLink("unconfirmed", "future-value"), S("", "", "unconfirmed", "future-value"));
  assert.deepEqual(fromLink("warning", "<script>"), S("warning"));
  assert.deepEqual(fromLink("unconfirmed", null), S("", "", "unconfirmed"));
  assert.deepEqual(fromLink("mystery", ""), S());
});

test("loading applies what was pending; an unknown reason only if the catalog has it", () => {
  assert.deepEqual(loaded(fromLink(null, "not-read"), KNOWN), S("unconfirmed", "not-read"));
  assert.deepEqual(loaded(fromLink("unconfirmed", null), KNOWN), S("unconfirmed"));
  // ?tier=warning&why=future-value: absent from the catalog keeps the tier, present switches.
  assert.deepEqual(loaded(fromLink("warning", "future-value"), KNOWN), S("warning"));
  assert.deepEqual(loaded(fromLink("warning", "future-value"), [...KNOWN, "future-value"]), S("unconfirmed", "future-value"));
  // ?why=future-value alone: not narrowed to all unconfirmed when the reason does not exist.
  assert.deepEqual(loaded(fromLink(null, "future-value"), KNOWN), S());
  assert.deepEqual(loaded(fromLink("unconfirmed", "future-value"), KNOWN), S("unconfirmed"));
});

test("the reader's choices override what is pending, in any order", () => {
  // ?why=not-read, then Warning before "Search all": nothing comes back when the catalog loads.
  let s = chooseTier(fromLink(null, "not-read"), "warning");
  assert.deepEqual(s, S("warning"));
  assert.deepEqual(loaded(s, KNOWN), S("warning"));
  assert.deepEqual(linkParams(s), { tier: "warning", why: "" });
  s = chooseTier(fromLink("warning", "future-value"), "first-party");
  assert.deepEqual(loaded(s, [...KNOWN, "future-value"]), S("first-party"));
  s = chooseTier(fromLink(null, "not-read"), "");
  assert.deepEqual(loaded(s, KNOWN), S());
  // After loading: a button or the select selects unconfirmed whatever the tier was.
  for (const tier of ["", "first-party", "third-party", "warning", "unconfirmed"]) {
    assert.deepEqual(chooseReason(S(tier), "not-read"), S("unconfirmed", "not-read"), tier);
  }
  assert.deepEqual(chooseReason(S("warning"), ""), S("warning"), "clearing the reason keeps the tier");
  // Another tier drops the reason; unconfirmed or any keep it.
  for (const tier of ["first-party", "third-party", "warning"]) assert.equal(chooseTier(S("unconfirmed", "not-read"), tier).why, "", tier);
  assert.equal(chooseTier(S("unconfirmed", "not-read"), "unconfirmed").why, "not-read");
  assert.equal(chooseTier(S("unconfirmed", "not-read"), "").why, "not-read");
});

test("the address carries what is shown, else what is pending", () => {
  assert.deepEqual(linkParams(fromLink("first-party", "not-read")), { tier: "unconfirmed", why: "not-read" });
  assert.deepEqual(linkParams(S("unconfirmed", "not-read")), { tier: "unconfirmed", why: "not-read" });
  assert.deepEqual(linkParams(fromLink("warning", "future-value")), { tier: "warning", why: "future-value" });
  assert.deepEqual(linkParams(S()), { tier: "", why: "" });
});
