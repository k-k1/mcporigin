// The overlay organisations that have an icon: site/assets/org/<organisation id>.png, a 32x32 PNG of
// the organisation's own mark, with where it came from in org/sources.json. The marks belong to
// their owners and are not part of the feed or its licence. An organisation that is not listed here
// has no icon, and no request is made for it. tests/js/org-icons.test.mjs keeps the three equal.
export const ORG_ICONS = new Set([
  "amplitude", "appsflyer", "atlassian", "cloudflare", "deepl", "figma", "fiverr", "github",
  "gitlab", "google", "huggingface", "jotform", "linear", "nvidia", "paypal", "porkbun",
  "stripe", "vercel",
]);
