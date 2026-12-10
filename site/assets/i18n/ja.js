// The Japanese catalogue: the same keys as en.js (tests/js/i18n.test.mjs checks it).
//
// Only labels are translated. Feed values (`first-party`, `pass`, `oauth`, ...) stay as they are in
// data, URLs, JSON examples and the text a snippet copies, and the results (pass / fail / n/a /
// unknown) are shown as the feed writes them in both languages.
//
// One Japanese word per term, here and on every page under site/ja/ (the glossary of issue #19):
//   tier -> 分類, fact -> 判定項目, reading -> チェック, issuer -> 認可サーバー,
//   registrable domain -> ベースドメイン（eTLD+1）, redact -> マスク, overlay -> オーバーレイ.

// The lookup Function answers a 404 in English; the check box shows these in Japanese instead. A
// message not listed here is shown as the Function wrote it.
const NOT_FOUND = {
  "no server of this name in the publication (mcporigin lists servers with a streamable-http remote)": "この名前のサーバーは現在のデータにありません。",
  "no server in the publication has this remote URL": "この URL をリモートとして公開しているサーバーは、現在のデータにありません。",
};

export default {
  lang: "ja",
  locale: "ja",
  name: "日本語",

  tiers: {
    "first-party": "ファーストパーティ",
    "third-party": "サードパーティ",
    warning: "警告",
    unconfirmed: "未確認",
  },
  tierMeaning: {
    "first-party": "名前・ホスト・認可サーバーが、同じドメインまたは同じ組織のものです。",
    "third-party": "他の組織のブランドを名乗っていますが、その組織のものではないホストで動いています。",
    warning: "類似ドメイン、別ドメインの認可サーバー、削除済みのエントリ、HTTPS でない URL のいずれかです。",
    unconfirmed: "判断できる材料が足りないか、まだチェックしていません。",
  },
  tierOptions: {
    "": "すべての分類",
    "first-party": "ファーストパーティ",
    "third-party": "サードパーティ",
    warning: "警告",
    unconfirmed: "未確認（全サーバー検索時のみ）",
  },
  // Why a remote is unconfirmed: the feed's unconfirmedBy values, in SPEC.md's order (Tiers).
  unconfirmedBy: {
    "status-not-active": {
      label: "ステータスが active 以外",
      meaning: "名前とホスト（または組織）は揃っていますが、Registry のステータスが active ではありません（deprecated、その他のステータス、またはステータスなし）。mcporigin がチェックするのは active なサーバーが掲載している URL だけなので、認可サーバーが分からないままの場合があります。",
    },
    "github-namespace": {
      label: "GitHub の名前空間",
      meaning: "名前が io.github.<account> です。公開した GitHub アカウントは分かりますが、ホストの運営元は分からず、ホストと比べるドメインもありません（オーバーレイに載っているアカウントは、その組織として判定します）。",
    },
    "platform-account": {
      label: "ホスティングのアカウント",
      meaning: "ホストは名前と合っていますが、ホスティングサービスのアカウント（<account>.workers.dev、<app>.vercel.app、server.smithery.ai/@<account>/…、mcp.yomitasu.jp/s/<account>/… など）です。配信しているアカウントは分かりますが、その持ち主は分かりません（組織が登録しているアカウントはその組織として、プラットフォーム自身のアカウントは他のファクトで判定します）。",
    },
    "not-read": {
      label: "未チェック",
      meaning: "ホストは名前と合っています（または同じ組織のものです）が、まだチェックしていないので OAuth の認可サーバーが分かりません。",
    },
    "issuer-unknown": {
      label: "認可サーバー不明",
      meaning: "認可サーバーを特定できません。チェックしたが接続できなかった、エラーや OAuth のチャレンジなしの拒否が返った、OAuth のメタデータが有効でなかった、または URL に変数があるためチェックしていません。",
    },
    "host-not-in-namespace": {
      label: "ホストが名前空間の外",
      meaning: "ホストが名前空間のドメインの外にあり（またはホストに変数がある、ホストがない、名前にドメインがない）、名前とホストが同じ組織のものだともオーバーレイで確認できません。警告ではありません。プラットフォームのドメインで動くサーバーはよくあります。",
    },
  },
  whyOptions: {
    "": "すべての理由",
    "status-not-active": "ステータスが active 以外",
    "github-namespace": "GitHub の名前空間",
    "platform-account": "ホスティングのアカウント",
    "not-read": "未チェック",
    "issuer-unknown": "認可サーバー不明",
    "host-not-in-namespace": "ホストが名前空間の外",
  },
  authOptions: {
    "": "すべての認証方式",
    oauth: "OAuth",
    none: "認証なし",
    other: "その他",
    unknown: "不明",
  },

  auth: {
    tooltip: "認証情報なしのチェックで分かった、クライアントの認証方式",
    oauth: "OAuth",
    oauthNoMetadata: "OAuth（有効なメタデータなし）",
    oauthDetail: (parts) => `OAuth · ${parts.join(" · ")}`,
    none: "認証なし",
    other: "その他の認証（API キーなど）",
    unknown: "認証方式不明",
  },

  facts: {
    N: { name: "名前空間", meaning: "公開名の名前空間がドメイン（または GitHub アカウント）を表している" },
    H: { name: "ホスト", meaning: "リモートのホストが名前空間のドメイン配下にある" },
    R: { name: "認可サーバー", meaning: "OAuth の認可サーバーがホストと同じ運営元のものである" },
    O: { name: "組織", meaning: "ホストと認可サーバーが、オーバーレイの同じ組織のものである" },
    C: { name: "ブランドの名乗り", meaning: "他の組織のブランドを名乗っていない" },
    L: { name: "類似ドメイン", meaning: "ホストが既知の組織のドメインに似ていない" },
    S: { name: "ステータス", meaning: "Registry でサーバーが active になっている" },
  },
  factsTable: {
    fact: "判定項目",
    result: "結果",
    values: "値と詳細",
    linkTitle: (letter, meaning) => `${letter} の説明: ${meaning}`,
    linkLabel: (letter, name) => `${letter} ${name}の説明を見る`,
  },

  factValues: {
    domain: "ドメイン",
    githubAccount: "GitHub アカウント",
    host: "ホスト",
    hostDomain: "ホストのドメイン",
    identityProvider: "ID プロバイダー",
    integrator: "連携事業者",
    issuer: "認可サーバー",
    issuerDomain: "認可サーバーのドメイン",
    match: "一致の種類",
    namespaceDomain: "名前空間のドメイン",
    organisation: "組織",
    status: "ステータス",
    term: "ブランド名",
    websiteDomain: "ウェブサイトのドメイン",
  },

  relativeTo: "基準:",
  orgIconAlt: (name) => `${name}のアイコン`,
  shortlist: {
    badge: "主要サービス",
    because: (reason) => `掲載理由: ${reason}`,
    sources: { tranco: "Tranco" },
    prominence: (domain, source, top) => `${domain} · ${source} 上位 ${top % 10000 === 0 ? `${top / 10000} 万` : top.toLocaleString("ja")}位`,
    organisationTip:
      "ファーストパーティの基準が、mcporigin が手作業で管理している組織なので、主要サービスの一覧に載っています。この一覧は最初に見せるものを選ぶだけで、分類は変わりません。サーバーが安全だという意味でもありません。",
    prominenceTip:
      "ファーストパーティの基準のドメインのベースドメイン（eTLD+1）がよく使われているので、主要サービスの一覧に載っています。人気があることは安全という意味ではありません。一覧への掲載は最初に見せるものを選ぶだけで、分類は変わりません。",
  },
  views: {
    shortlist: "主要サービス",
    "first-party": "ファーストパーティすべて",
    all: "すべての分類",
  },
  reading: {
    notRead: "未チェック",
    read: "チェック日時",
    http: (status) => ` · HTTP ${status}`,
    stoppedAt: (stage, kind, status) => ` · ${stage} で中断: ${kind}${status ? `（HTTP ${status}）` : ""}`,
  },
  why: {
    summary: "判定の根拠",
    factsHint: "判定項目 N H R O C L S",
    notFirstParty: "ファーストパーティでない理由",
    unconfirmedBy: "未確認の理由",
    dataNote: "理由と詳細は、フィードの英語の文言をそのまま表示しています。",
  },
  endorsement:
    "ファーストパーティという判定が示すのは、公開名・ホスト・OAuth の認可サーバーが同じ運営元のものだということだけで、おすすめという意味ではありません。mcporigin・提供元・MCP プロジェクトのどれもそのサーバーを保証しておらず、安全かどうかも示していません。",
  loading: "読み込み中…",

  theme: { system: "端末設定", light: "ライト", dark: "ダーク" },
  endpoints: {
    unnamed: (n) => `接続先 ${n}`,
    deprecated: "提供元が非推奨",
    source: "提供元のドキュメント",
  },
  catalog: {
    moreFilters: "詳細フィルター",
    activeFilters: (labels) => `適用中のフィルター ${labels}`,
    publisherDescription: "登録者の説明",
    allEndpoints: (n) => `${n} 件の接続先をすべて見る`,
    count: (n, one, many) => `${n.toLocaleString("ja")} ${n === 1 ? one : many}`,
    server: ["件のサーバー", "件のサーバー"],
    remote: ["件のリモート", "件のリモート"],
    scopeAll: "全サーバー",
    scopeNotable: "注目のサーバー",
    scopeShortlist: "主要サービスのサーバー",
    status: (servers, remotes, scope, among, shown) =>
      `${scope} ${among.toLocaleString("ja")} 件中、${servers}（${remotes}）が該当。${shown.toLocaleString("ja")} 件を表示しています。`,
    detailsOn: (link) => ["値と詳細は", link, "で確認できます。"],
    serverPage: "サーバーのページ",
    loadingNotable: "注目のサーバーを読み込んでいます…",
    loadingAll: "全サーバーを読み込んでいます…",
    published: (time, servers, remotes) =>
      `${time} 時点のデータです（Registry のサーバー ${servers.toLocaleString("ja")} 件、リモート ${remotes.toLocaleString("ja")} 件）。`,
    pendingTier: "このリンクは未確認のリモートで絞り込みます。表示するには全サーバーを読み込んでください。",
    whyBreakdown: "未確認の理由別件数（全サーバー）",
    whyCount: (label, n) => `${label}: ${n.toLocaleString("ja")}`,
    searchingAll: (n, time) => `全 ${n.toLocaleString("ja")} 件のサーバーを読み込み済み（${time} 時点）`,
    couldNotLoadAll: (message) => `全サーバーを読み込めませんでした: ${message}`,
    couldNotLoad: (message) => `カタログを読み込めませんでした: ${message}`,
    size: (size) => `（圧縮前 ${size}）`,
  },

  head: {
    tier: (label, what) => (what ? `${label}（基準: ${what}）` : label),
    namesSep: "・",
    tiersSep: "、",
    description: (name, tiers) => `MCP サーバー ${name}: ${tiers}。mcporigin による分類で、おすすめという意味ではありません。`,
    status: (status) => `Registry のステータス: ${status}。`,
    publisher: (text) => `公開者による説明: ${text}`,
    summary: "mcporigin の分類",
    endpoints: (n) => `接続先 ${n} 件`,
  },

  report: {
    link: "誤りがあれば報告する",
    ofServer: "（このサーバー）",
    ofEndpoint: "（この接続先）",
  },

  server: {
    title: (name) => `${name} · mcporigin`,
    notFoundTitle: "見つかりません · mcporigin",
    notFoundHeading: "サーバーが見つかりません",
    backToCatalog: "カタログに戻る",
    needName: (example) => `サーバー名を指定してください（例: ${example}）。`,
    couldNotLoad: (message) => `サーバーを読み込めませんでした: ${message}`,
    unknownName: (name) => `「${name}」というサーバーは、現在のデータにありません。mcporigin が扱うのは、streamable-http のリモートを持つサーバーだけです。`,
    published: (time) => `${time} 時点のデータです。`,
    name: "名前",
    version: "バージョン",
    registryStatus: "Registry のステータス",
    registryDNSKey: "Registry 用 DNS 鍵あり",
    registryDNSChecked: (domain, time) => `${domain} · ${time} に確認`,
    updated: (time) => ` · ${time} 更新`,
    website: "ウェブサイト",
    serverJson: "server.json の全文",
    inRegistry: "公式 MCP Registry で見る",
    registryDetails: "Registry の登録情報",
    remotes: (n) => `接続先（${n}）`,
    deprecatedRemotes: (n) => `提供元が非推奨の接続先（${n} 件）`,
    chooseEndpoint: "接続先を選ぶ",
    selectionProblem: {
      missing: "リンク先の接続先は現在のデータにありません。詳細を確認する接続先を選んでください。",
      ambiguous: "リンク先と同じアドレスの接続先が複数あります。開きたい接続先を選んでください。",
      publication: "伏字のあるアドレスは、リンク元と同じ公開版で照合できます。現在の一覧から接続先を選んでください。",
    },
    otherRemotes: (n) => `別の接続方式（${n} 件）`,
    onlyStreamable: "mcporigin が判定するのは streamable-http のリモートだけです。",
  },

  stats: {
    registryDNS: { keyRate: "DNS 鍵の公開率", coverage: "結果が確定したドメインの割合", errors: "DNS 照会エラー", notChecked: "最近の照会なし" },
    noRegistryDNS: "DNS 鍵の観測データは公開準備中です。",
    registry: { servers: "active なサーバー", remotes: "そのリモート", namespace: "逆引き DNS の名前空間", host: "名前空間内のホスト", claim: "外部からのブランド名乗り", lookalike: "そっくりドメイン" },
    registration: { cimd: "CIMD のみ", dcr: "DCR のみ", both: "CIMD と DCR", none: "どちらもなし" },
    summary: (n, first, last) =>
      n === 1 ? `公開データはまだ 1 回分です（${first}）。2 回目から線で結びます。` : `公開データ ${n.toLocaleString("en")} 回分（${first} から ${last} まで）。`,
    none: "推移のデータはまだ公開されていません。",
    couldNotLoad: (message) => `推移のデータを読み込めませんでした: ${message}`,
    at: (time, spec) => `${time} · 仕様 ${spec}`,
    chartLabel: (name, first, firstTime, last, lastTime, n) =>
      n === 1 ? `${name}: ${lastTime} は ${last}。公開データ 1 回分。` : `${name}: ${firstTime} は ${first}、${lastTime} は ${last}。公開データ ${n} 回分。`,
    table: "データの表",
    published: "公開日時",
    spec: "仕様",
    noValue: "データなし",
    specChange: (time, from, to) => `${time}: 仕様 ${from} → ${to}`,
  },

  docs: {
    parts: ["ファイル", "ファイル"],
    catalogTotal: (parts, partWord, servers, size) => `サーバー ${servers.toLocaleString("ja")} 件、${parts.toLocaleString("ja")} ${partWord}、${size}`,
    notableTotal: (size, remotes, servers) => `サーバー ${servers.toLocaleString("ja")} 件・リモート ${remotes.toLocaleString("ja")} 件で ${size}`,
    live: (time, schemaVersion, specVersion, servers, pages) =>
      `現在のデータは ${time} に生成されたものです（schemaVersion ${schemaVersion}、spec ${specVersion}、サーバー ${servers.toLocaleString("ja")} 件、${pages} ページ）。`,
    unavailable: "取得できません（/v0/origin.json を読み込めませんでした）",
    seeOrigin: "/v0/origin.json を参照",
  },

  check: {
    checking: "調べています…",
    notFound: (message) =>
      `${Object.hasOwn(NOT_FOUND, message) ? NOT_FOUND[message] : message} mcporigin が判定するのは、公式 MCP Registry にあり streamable-http のリモートを持つサーバーだけです。ここで見つからなくても、判定していないというだけで、問題があるという意味ではありません。`,
    failed: (message) => `調べられませんでした: ${message}`,
    candidate:
      "一致したとは言い切れません。フィードはクエリの値を公開せず、認証情報らしいパスの一部を … に置き換えている（または {変数} を含む）ため、手元の URL とは別のリモートの可能性があります。",
    more: (shown, total) => `この URL を公開しているサーバーは ${total.toLocaleString("ja")} 件あります。最初の ${shown} 件だけを表示しているので、残りは下のカタログで検索してください。`,
    fromPublication: (time) => `${time} 時点のデータです。`,
  },

  lookup: {
    notName: "com.notion/mcp のようなサーバー名の形式ではありません。",
    notURL: "通常のホスト名を持つ http / https の URL ではありません。",
    onlyHttp: "公開しているのは http / https の URL だけです。",
    neither: "com.notion/mcp のようなサーバー名でも、https://mcp.notion.com/mcp のような URL でもありません。",
    nothingPublished: "この名前で公開されたサーバーはなく、この URL をリモートとして公開しているサーバーもありません。",
  },

  snippets: {
    heading: "クライアントに追加",
    dialogHeading: (name) => `${name} をクライアントに追加`,
    clientsLabel: "クライアント",
    close: "閉じる",
    copy: "設定例をコピー",
    copyURL: "URLをコピー",
    copyTemplate: "テンプレートをコピー",
    other: "その他の MCP アプリ",
    copied: "コピーしました",
    copiedAnnounce: (label) => `${label} の設定をクリップボードにコピーしました。`,
    copyFailedAnnounce: "自動でコピーできませんでした。テキストを選択してあるので、Ctrl+C または Cmd+C でコピーしてください。",
    showAnyway: "それでも表示する",
    unknownTitle: "このリモートは mcporigin で判定できていません",
    unknownBody:
      "続ける前に、上に表示したホストとサーバーページの判定の根拠を確認してください。",
    warningTitle: "このリモートには mcporigin の警告が出ています",
    warningBody:
      "追加すると、リクエストや OAuth のサインインが、上に表示したホストに送られます。続ける前に、警告の理由を確認してください。",
    warningReasons: "警告の理由",
    tierLine: {
      "first-party": "名前・ホスト・OAuth の認可サーバーが同じ運営元のものです。おすすめという意味ではありません。",
      "third-party": "ホストが公開者のドメイン配下にありません。公開者ではなく第三者のサーバーかもしれません。",
      warning: "名前・ホスト・認可サーバーの運営元が食い違っているか、既知の組織に似ています。",
      unconfirmed: "mcporigin では運営元を確認できませんでした。理由は分類の横に表示しています。",
    },
    redactedNote: (placeholder) =>
      `公開者の URL には、フィードが再公開しない部分（パスの一部、クエリのキーや値。… と表示）があります。スニペットではその部分をプレースホルダー ${placeholder} にしているので、使う前に公開者から受け取った値に置き換えてください。その値はあなたしか持っていません。`,
    variableNote: (variables) => `使う前に、テンプレートの値を提供元から案内された値に置き換えてください（${variables}）。`,
    blockedPrefix: "このクライアントでは使えません:",
    unusableNote: "このリモートの URL は使える形で公開されていないため、スニペットはありません。",
    noCredentials: "スニペットに入っているのは URL だけです。公開者から受け取った認証情報は自分で追加し、共有するファイルには書かないでください。",
    posixShell: "POSIX シェル（bash、zsh）用です。",
    prefilled: "追加する前に、Claude.ai に表示される名前と接続先を確認してください。",
    links: {
      "claude-desktop": "Claude.ai の追加画面へ",
      chatgpt: "ChatGPT のプラグインへ",
    },
    where: {
      "claude-desktop":
        "Claude の「Customize → Connectors → Add custom connector」で URL を貼り付けます。接続先はインターネットから HTTPS のポート 443 でアクセスできる必要があります。",
      chatgpt: "プラグイン画面で「＋ → Add custom MCP server」を開きます。名前を入力し、「Connection」に URL を貼り付けて、接続先の認証方式を選びます。",
      "claude-code": (posix) => `ターミナルで実行します。${posix}`,
      vscode: "ワークスペースの .vscode/mcp.json に保存します（ユーザー設定の mcp.json にエントリを追加しても構いません）。",
      cursor: "プロジェクトの .cursor/mcp.json に保存します。すべてのプロジェクトで使う場合は ~/.cursor/mcp.json です。",
      codex: "~/.codex/config.toml に追加します。信頼済みのプロジェクトなら .codex/config.toml でも構いません。",
      antigravity: (posix) =>
        `ターミナルで実行します。${posix}書き込み先は ~/.gemini/config/mcp_config.json です。手で書く場合は、このファイルかワークスペースの .agents/mcp_config.json の mcpServers にサーバーを追加し、URL は serverUrl に指定します。Gemini CLI を使い続けている場合（Enterprise や有料の API キー）は、.gemini/settings.json の httpUrl に指定してください。`,
      other: "クライアントのリモート MCP サーバーの設定に、この URL を貼り付けます。",
    },
    refuse: {
      needsHttps: "Claude のカスタムコネクタには https の URL が必要なので、貼り付けられるものはありません。",
      chatgptHttps: "この手順で ChatGPT に追加するには、公開された HTTPS の URL が必要です。",
      port: (port) => `Claude のカスタムコネクタが接続できるのは標準の HTTPS ポート 443 だけですが、この URL はポート ${port} を指定しています。`,
      envVar: "この URL の $NAME は、クライアントが環境変数の値に置き換えるおそれがあるので、スニペットは出していません（Gemini CLI は置き換えます。Antigravity のドキュメントには記載がありません）。",
    },
  },

  banner: {
    text: "このページには日本語版があります。",
    link: "日本語で見る",
    dismiss: "閉じる",
  },
  switchLabel: "言語",
};
