// How the catalog's tier and reason filters agree with each other, as pure state changes so that
// every order of clicks, links and loading can be tested (tests/js/filters.test.mjs).
//
// A reason (`unconfirmedBy`) is only ever on unconfirmed remotes, so a reason beside any other tier
// matches nothing. Unconfirmed remotes and reasons are only in the full catalog, which loads on
// request: until then a linked one is "pending", and it is applied when the catalog is loaded, a
// reason this page does not know only if the catalog has it.
//
// The state is {tier, why, pendingTier, pendingWhy}; the page shows `tier` and `why` in its selects.
import { TIERS, UNCONFIRMED_BY } from "./common.js";

const WHY_SHAPE = /^[a-z0-9-]{1,64}$/;

/** fromLink reads ?tier= and ?why=. A reason this page knows is a fact of the schema: it wins over
 * the tier and implies unconfirmed. One it does not know may come from a newer feed: it waits for
 * the catalog and leaves the tier as linked until then. */
export function fromLink(tier, why) {
  const s = { tier: TIERS.includes(tier) && tier !== "unconfirmed" ? tier : "", why: "", pendingTier: tier === "unconfirmed" ? tier : "", pendingWhy: "" };
  if (!WHY_SHAPE.test(why || "")) return s;
  s.pendingWhy = why;
  if (UNCONFIRMED_BY.includes(why)) return { ...s, tier: "", pendingTier: "unconfirmed" };
  return s;
}

/** chooseTier is the reader choosing a tier: a reason would match nothing beside a tier other than
 * unconfirmed, and anything linked and still pending is overridden. */
export function chooseTier(s, tier) {
  return { tier, why: tier && tier !== "unconfirmed" ? "" : s.why, pendingTier: "", pendingWhy: "" };
}

/** chooseReason is the reader choosing a reason (select or breakdown button): it selects the only
 * tier that can match; choosing none leaves the tier. */
export function chooseReason(s, why) {
  return { tier: why ? "unconfirmed" : s.tier, why, pendingTier: "", pendingWhy: "" };
}

/** loaded applies what was pending once the catalog is loaded; `offered` are the reasons the
 * page now offers (the known ones and any the catalog has). A pending reason that is not offered is
 * dropped and the tier stays as it was. */
export function loaded(s, offered) {
  const r = { ...s, pendingTier: "", pendingWhy: "" };
  if (s.pendingWhy && offered.includes(s.pendingWhy)) return { ...r, tier: "unconfirmed", why: s.pendingWhy };
  if (s.pendingTier) r.tier = s.pendingTier;
  return r;
}

/** linkParams is the tier and reason the address carries: what is shown, else what is pending. */
export function linkParams(s) {
  return { tier: s.tier || s.pendingTier, why: s.why || s.pendingWhy };
}

/** shortlistView says whether the page shows the shortlist alone. `choice` is what the reader
 * chose ("shortlist", "list" or ""). The shortlist holds only first-party remotes and nothing
 * unconfirmed, so a tier or a reason filter shows the list. Without a choice it is the view of an
 * untouched catalog only: a search or an auth filter covers the whole list, so that a look-alike
 * with a warning is never missing from the results for a name. */
export function shortlistView({ available, choice, query, auth, all, filters }) {
  if (!available || choice === "list") return false;
  if (filters.tier || filters.why || filters.pendingTier || filters.pendingWhy) return false;
  return choice === "shortlist" || (!query && !auth && !all);
}
