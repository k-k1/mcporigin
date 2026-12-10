// Provider descriptions are presentation metadata keyed by Registry name and exact published URL.
// They never change a remote's Registry status, origin judgment or authentication details.
import { hasRedactedURLParts } from "./urlkey.js";

const cloudflareSource = "https://github.com/cloudflare/mcp-server-cloudflare#cloudflare-mcp-server";
const cloudflare = new Map([
  ["docs", "Documentation", "Look up Cloudflare developer documentation.", "Cloudflare の開発ドキュメントを調べる。"],
  ["containers", "Container", "Start a sandbox development environment.", "開発用のサンドボックス環境を起動する。"],
  ["browser", "Browser Run", "Retrieve pages and capture screenshots.", "ウェブページの取得やスクリーンショットの撮影に使う。"],
  ["dex", "Digital Experience Monitoring", "Check the applications your organisation relies on.", "組織が利用するアプリケーションの状態を確認する。"],
  ["casb", "Cloudflare One CASB", "Review SaaS security settings.", "SaaS のセキュリティ設定を確認する。"],
  ["blog", "Cloudflare Blog", "Find and read posts from the Cloudflare Blog.", "Cloudflare ブログの記事を探して読む。"],
  ["demo-day", "Demo Day", "Explore a minimal Cloudflare MCP server.", "最小構成の Cloudflare MCP サーバーを試す。"],
  ["observability", "Observability", "Investigate application logs and metrics.", "アプリケーションのログや指標を調べる。", true],
  ["bindings", "Workers Bindings", "Work with resources attached to Workers.", "Workers に接続されたリソースを扱う。", true],
  ["builds", "Workers Builds", "Review and manage your Workers builds.", "Workers のビルドを確認・管理する。", true],
  ["radar", "Radar", "Explore measurements of internet activity.", "インターネットの観測データを調べる。", true],
  ["logs", "Logpush", "Check the health of Logpush jobs.", "ログ配信ジョブの状態を確認する。", true],
  ["ai-gateway", "AI Gateway", "Inspect AI Gateway logs and requests.", "AI Gateway のログやリクエストを調べる。", true],
  ["autorag", "AutoRAG", "Find and query AutoRAG instances.", "AutoRAG のインスタンスを探して照会する。", true],
  ["auditlogs", "Audit Logs", "Review account audit events.", "アカウントの監査イベントを確認する。", true],
  ["dns-analytics", "DNS Analytics", "Diagnose DNS performance and configuration.", "DNS の性能や設定上の問題を調べる。", true],
  ["graphql", "GraphQL", "Retrieve analytics through the GraphQL API.", "GraphQL API で分析データを取得する。", true],
].map(([key, title, en, ja, deprecated = false]) => [
  `https://${key}.mcp.cloudflare.com/mcp`,
  { title, en, ja, deprecated, source: cloudflareSource, key: `cloudflare-${key}`, publisher: "Cloudflare" },
]));

const providers = new Map([["com.cloudflare.mcp/mcp", cloudflare]]);

export function endpointMetadata(name, url) {
  return providers.get(name)?.get(url);
}

// A port and path can distinguish remotes sharing a host. Keep the published URL visible
// separately so an abbreviated label never hides query parameters or a redaction marker.
export function endpointAddress(url) {
  try {
    const address = new URL(url);
    if (address.host && ["http:", "https:"].includes(address.protocol)) {
      return address.host + (address.pathname === "/" ? "" : address.pathname);
    }
  } catch {}
  return "";
}

export function endpointLabels(name, remotes, fallback) {
  const labels = remotes.map((r) => endpointMetadata(name, r.url)?.title || endpointAddress(r.url) || fallback(r.index + 1));
  const counts = new Map();
  for (const label of labels) counts.set(label, (counts.get(label) || 0) + 1);
  return new Map(remotes.map((r, i) => [r.index, counts.get(labels[i]) === 1 ? labels[i] : `${labels[i]} · #${r.index + 1}`]));
}

// Keep the endpoint in the fragment so sharing a selection sends only the server name to the
// site. The index belongs to one publication, and an unchanged URL can match across publications.
export function endpointFragment(remote, publishedAt) {
  const params = new URLSearchParams({ remote: remote.index, url: remote.url });
  if (publishedAt) params.set("at", publishedAt);
  if (remote.urlUnchanged === true) params.set("urlUnchanged", "1");
  return "#" + params.toString();
}

export function endpointFromFragment(remotes, hash, publishedAt) {
  const params = new URLSearchParams(hash.slice(1));
  const url = params.get("url");
  const index = params.get("remote");
  if (index === null) return null;
  if (!url) return { remote: null, problem: "missing" };
  const matches = remotes.filter((r) => r.url === url);
  if (matches.length === 0) return { remote: null, problem: "missing" };
  const samePublication = Boolean(publishedAt) && params.get("at") === publishedAt;
  if (matches.length === 1) {
    const remote = matches[0];
    // Redaction can make two addresses identical, including when it removes user information.
    const unchanged = params.get("urlUnchanged") === "1" && remote.urlUnchanged === true && !hasRedactedURLParts(url);
    if (!samePublication && !unchanged) return { remote: null, problem: "publication" };
    return { remote, problem: null };
  }
  const exact = samePublication && matches.find((r) => String(r.index) === index);
  if (exact) return { remote: exact, problem: null };
  return { remote: null, problem: "ambiguous" };
}
