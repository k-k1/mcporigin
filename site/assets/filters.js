// How the catalog's tier and reason filters agree with each other. A reason (`unconfirmedBy`) is
// only ever on unconfirmed remotes, so a reason with any other tier matches nothing; these pure
// functions keep the two consistent whether they come from a link or from the reader's clicks.
import { TIERS } from "./common.js";

const WHY_SHAPE = /^[a-z0-9-]{1,64}$/;

/** linkedTier reads ?tier= and ?why= into what the page applies. A reason wins over the tier and
 * implies unconfirmed, which is only in the full catalog, so both wait for it ("pending"); a tier
 * the page knows is applied at once. A reason this page does not know is kept too: the catalog
 * says whether it exists. */
export function linkedTier(tier, why) {
  if (WHY_SHAPE.test(why || "")) return { tier: "", pendingTier: "unconfirmed", pendingWhy: why };
  if (tier === "unconfirmed") return { tier: "", pendingTier: tier, pendingWhy: "" };
  return { tier: TIERS.includes(tier) ? tier : "", pendingTier: "", pendingWhy: "" };
}

/** tierForReason is the tier to select when a reason is chosen: unconfirmed, the only tier that
 * can match it; choosing no reason leaves the tier as it is. */
export function tierForReason(why, tier) {
  return why ? "unconfirmed" : tier;
}

/** reasonForTier is the reason to keep when a tier is chosen: none for a tier other than
 * unconfirmed (or any), since it would match nothing. */
export function reasonForTier(tier, why) {
  return tier && tier !== "unconfirmed" ? "" : why;
}
