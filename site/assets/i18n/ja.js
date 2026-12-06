// 日本語のカタログ。en.js と同じキーを持つ(tests/js/i18n.test.mjs が確かめます)。
// 翻訳するのは表示用のラベルだけです。first-party、pass、oauth のようなフィードの値は
// データ・URL・JSON の例・コピーされるスニペットの中で一切変わらず、結果(pass / fail /
// n/a / unknown)も両言語でフィードの書き方のまま表示します。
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
    "first-party": "名前・ホスト・発行者が、1 つのドメインまたは組織のものです。",
    "third-party": "他の組織のブランドを名乗りながら、別の者のホストで動いています。",
    warning: "紛らわしいドメイン、別の発行者、削除済みのエントリ、または HTTPS でない URL です。",
    unconfirmed: "どちらとも言えるだけの根拠がない、またはまだ読み取っていません。",
  },
  tierOptions: {
    "": "すべての区分",
    "first-party": "ファーストパーティ",
    "third-party": "サードパーティ",
    warning: "警告",
    unconfirmed: "未確認(全サーバー検索のみ)",
  },
  // 未確認の理由。フィードの unconfirmedBy の値(SPEC.md の Tiers)で、仕様の順に並べています。
  unconfirmedBy: {
    "status-not-active": {
      label: "有効ではない",
      meaning: "名前とホスト(または組織)は結びついていますが、レジストリでは active ではありません。deprecated、別の状態、または状態なしです。",
    },
    "github-namespace": {
      label: "GitHub アカウントの名前空間",
      meaning: "名前が io.github.<account> です。公開した GitHub アカウントは分かりますが、ホストを運営する者は分からず、ホストと比べるドメインもありません(オーバーレイに載っているアカウントは、その組織を通じて結びつきます)。",
    },
    "not-read": {
      label: "未読み取り",
      meaning: "ホストは名前に合っている(または 1 つの組織が両方を持っている)ものの、このリモートをまだ読み取っていないため、OAuth の発行者が分かっていません。",
    },
    "issuer-unknown": {
      label: "発行者が不明",
      meaning: "読み取りましたが、発行者を特定できませんでした。到達できなかった、エラーや OAuth のチャレンジなしの拒否が返った、または OAuth のメタデータが有効ではなかったためです。",
    },
    "host-not-in-namespace": {
      label: "ホストが名前のドメイン外",
      meaning: "ホストが名前のドメインの配下にない(またはホストに変数がある、ホストがない、名前にドメインがない)うえ、両者を結びつける既知の組織もありません。警告ではありません。プラットフォームのドメインで動くサーバーは多くあります。",
    },
  },
  whyOptions: {
    "": "すべての理由",
    "status-not-active": "有効ではない",
    "github-namespace": "GitHub アカウントの名前空間",
    "not-read": "未読み取り",
    "issuer-unknown": "発行者が不明",
    "host-not-in-namespace": "ホストが名前のドメイン外",
  },
  authOptions: {
    "": "すべての認証",
    oauth: "OAuth",
    none: "なし",
    other: "その他",
    unknown: "不明",
  },

  auth: {
    tooltip: "認証なしの読み取りで見えた、クライアントの認証方式",
    oauth: "OAuth",
    oauthNoMetadata: "OAuth(有効なメタデータなし)",
    oauthDetail: (parts) => `OAuth · ${parts.join(" · ")}`,
    none: "認証なし",
    other: "その他の認証(API キーなど)",
    unknown: "認証方式は不明",
  },

  facts: {
    N: { name: "名前空間", meaning: "公開名の名前空間がドメイン(または GitHub アカウント)である" },
    H: { name: "ホスト", meaning: "リモートのホストが名前空間のドメインの配下にある" },
    R: { name: "発行者", meaning: "OAuth の発行者がホストと同じ者のものである" },
    O: { name: "組織", meaning: "ホストと発行者が、オーバーレイにある 1 つの組織のものである" },
    C: { name: "ブランドの名乗り", meaning: "サーバーが他の組織のブランドを名乗っていない" },
    L: { name: "紛らわしい名前", meaning: "ホストが既知の組織のドメインに似せていない" },
    S: { name: "状態", meaning: "レジストリがサーバーを active として載せている" },
  },
  factsTable: {
    fact: "ファクト",
    result: "結果",
    values: "値と詳細",
    linkTitle: (letter, meaning) => `${letter} の意味: ${meaning}`,
    linkLabel: (letter, name) => `${letter} ${name}: 意味を見る`,
  },

  factValues: {
    domain: "ドメイン",
    githubAccount: "GitHub アカウント",
    host: "ホスト",
    hostDomain: "ホストのドメイン",
    identityProvider: "ID プロバイダー",
    issuer: "発行者",
    issuerDomain: "発行者のドメイン",
    match: "一致の種類",
    namespaceDomain: "名前空間のドメイン",
    organisation: "組織",
    status: "状態",
    term: "語",
    websiteDomain: "ウェブサイトのドメイン",
  },

  relativeTo: "基準:",
  reading: {
    notRead: "まだ読み取っていません",
    read: "読み取り",
    http: (status) => ` · HTTP ${status}`,
    stoppedAt: (stage, kind, status) => ` · ${stage} で停止: ${kind}${status ? `(HTTP ${status})` : ""}`,
  },
  why: {
    summary: "理由",
    factsHint: "(ファクト N H R O C L S)",
    notFirstParty: "ファーストパーティではない理由",
    unconfirmedBy: "未確認になっている理由",
    dataNote: "理由と詳細はフィードの文言のまま(英語)表示しています。",
  },
  endorsement:
    "ファーストパーティとは、公開名・ホスト・OAuth の発行者が 1 つの者のものだという意味です。推奨ではありません。mcporigin も提供元も MCP プロジェクトもそのサーバーを保証せず、サーバーが安全かどうかについては何も述べていません。",
  loading: "読み込み中…",

  catalog: {
    count: (n, one, many) => `${n.toLocaleString("ja")} ${n === 1 ? one : many}`,
    server: ["件のサーバー", "件のサーバー"],
    remote: ["件のリモート", "件のリモート"],
    scopeAll: "全サーバー",
    scopeNotable: "注目のサーバー",
    status: (servers, remotes, scope, among, shown) =>
      `${scope} ${among.toLocaleString("ja")} 件のうち、${servers}(${remotes})が一致しました。${shown.toLocaleString("ja")} 件を表示中です。`,
    detailsOn: (link) => ["値と詳細は", link, "にあります。"],
    serverPage: "サーバーのページ",
    loadingNotable: "注目のサーバーを読み込み中…",
    loadingAll: "全サーバーを読み込み中…",
    published: (time, servers, remotes) =>
      `${time} 公開。レジストリのサーバー ${servers.toLocaleString("ja")} 件、リモート ${remotes.toLocaleString("ja")} 件から作成しています。`,
    pendingTier: "このリンクは未確認のリモートで絞り込みます。未確認は全カタログにしかないので、「全サーバーを検索」を押してください。",
    whyBreakdown: "未確認のリモートの理由別の件数(全サーバー)",
    whyCount: (label, n) => `${label}: ${n.toLocaleString("ja")}`,
    searchingAll: (n, time) => `全 ${n.toLocaleString("ja")} 件のサーバーを検索中です(${time} 公開)。`,
    couldNotLoadAll: (message) => `全サーバーを読み込めませんでした: ${message}`,
    couldNotLoad: (message) => `カタログを読み込めませんでした: ${message}`,
    size: (size) => `(非圧縮で ${size})`,
  },

  server: {
    title: (name) => `${name} · mcporigin`,
    notFoundTitle: "見つかりません · mcporigin",
    notFoundHeading: "サーバーが見つかりません",
    backToCatalog: "カタログに戻る",
    needName: (example) => `サーバー名を指定してください(例: ${example})。`,
    couldNotLoad: (message) => `サーバーを読み込めませんでした: ${message}`,
    unknownName: (name) => `この公開には「${name}」というサーバーはありません。mcporigin が載せるのは、streamable-http のリモートを持つサーバーだけです。`,
    published: (time) => `${time} 公開。`,
    name: "名前",
    version: "バージョン",
    registryStatus: "レジストリでの状態",
    updated: (time) => ` · ${time} 更新`,
    website: "ウェブサイト",
    serverJson: "server.json 全文",
    inRegistry: "公式 MCP レジストリで見る",
    remotes: (n) => `リモート(${n})`,
    otherRemotes: "その他のリモート(判定対象外)",
    onlyStreamable: "mcporigin が判定するのは streamable-http のリモートだけです。",
  },

  docs: {
    parts: ["個のパート", "個のパート"],
    catalogTotal: (parts, partWord, servers, size) => `サーバー ${servers.toLocaleString("ja")} 件、${parts.toLocaleString("ja")} ${partWord}、${size}`,
    notableTotal: (size, remotes, servers) => `サーバー ${servers.toLocaleString("ja")} 件のリモート ${remotes.toLocaleString("ja")} 件で ${size}`,
    live: (time, schemaVersion, specVersion, servers, pages) =>
      `現在の公開は ${time} に生成されました: schemaVersion ${schemaVersion}、spec ${specVersion}、サーバー ${servers.toLocaleString("ja")} 件(${pages} ページ)。`,
    unavailable: "取得できません(/v0/origin.json を読めませんでした)",
    seeOrigin: "/v0/origin.json を参照",
  },

  check: {
    checking: "確認中…",
    notFound: (message) =>
      `${message} mcporigin が判定するのは、公式 MCP レジストリのサーバーのうち streamable-http のリモートを持つものだけです。ここに載っていないサーバーは判定されていないだけで、問題があるという判定ではありません。`,
    failed: (message) => `確認できませんでした: ${message}`,
    candidate:
      "確実ではありません。フィードはクエリの値を公開せず、認証情報に見えるパスの区間は … に置き換えます({変数}を含む場合もあります)。そのため、お手元のものとは別のリモートかもしれません。",
    more: (shown, total) => `この URL を公開しているサーバーは ${total.toLocaleString("ja")} 件あり、最初の ${shown} 件を表示しています。残りは下の一覧で検索してください。`,
    fromPublication: (time) => `${time} の公開から。`,
  },

  lookup: {
    notName: "com.notion/mcp のようなサーバー名ではありません。",
    notURL: "ホスト名が通常の形をした http または https の URL ではありません。",
    onlyHttp: "公開されているのは http と https の URL だけです。",
    neither: "com.notion/mcp のようなサーバー名でも、https://mcp.notion.com/mcp のようなアドレスでもありません。",
    nothingPublished: "この名前で公開されたものはなく、このアドレスをリモート URL とするサーバーもありません。",
  },

  snippets: {
    heading: "このサーバーをクライアントに追加する",
    clientsLabel: "クライアント",
    copy: "コピー",
    copyTemplate: "テンプレートをコピー",
    copied: "コピーしました",
    copiedAnnounce: (label) => `${label} のスニペットをクリップボードにコピーしました。`,
    copyFailedAnnounce: "自動ではコピーできませんでした。テキストを選択したので、Ctrl+C または Cmd+C を押してください。",
    showAnyway: "それでも表示する",
    unknownTitle: "mcporigin はこのリモートが何か判断できません",
    unknownBody:
      "区分がない、またはこのページが知らない区分なので、追加して安全だと言える根拠がありません。設定をコピーする前に、上に表示したホストと下のファクトを確認してください。",
    warningTitle: "mcporigin はこのリモートについて警告しています",
    warningBody:
      "追加すると、リクエストと、それが始める OAuth サインインが、上に表示したホストへ送られます。設定をコピーする前に、理由を読んでください。",
    warningReasons: "警告の理由",
    tierLine: {
      "first-party": "名前・ホスト・OAuth の発行者が 1 つの者のものです。推奨ではありません。",
      "third-party": "ホストが公開者のドメインの配下にありません。公開者ではなく、第三者のサーバーかもしれません。",
      warning: "名前・ホスト・発行者が別々の者を指している、または既知の者に似せています。",
      unconfirmed: "mcporigin は誰が運営しているか確認できませんでした。理由は区分の横に表示しています。",
    },
    redactedNote: (placeholder) =>
      `公開者の URL には、フィードが再公開しない部分(パスの区間、クエリのキーや値。… と表示)があります。スニペットではその部分がプレースホルダー ${placeholder} になっています。設定を使う前に、公開者から受け取った値に置き換えてください。その値を持っているのはあなただけです。`,
    blockedPrefix: "このクライアントでは使えません:",
    unusableNote: "このリモートの URL は使える形で公開されていないため、スニペットはありません。",
    noCredentials: "スニペットには URL しか入っていません。公開者から受け取った認証情報は自分で追加し、共有するファイルには書かないでください。",
    posixShell: "POSIX シェル(bash、zsh)向けです。",
    where: {
      "claude-code": (posix) => `ターミナルで実行します。${posix}`,
      "claude-desktop":
        "編集するファイルはありません。Claude で「Customize > Connectors > + Add > Add custom connector」を開き、この URL を貼り付けます。接続は Anthropic のサーバーが行うため、サーバーはポート 443 でインターネットから到達できる必要があります。",
      vscode: "ワークスペースの .vscode/mcp.json として保存します(またはユーザーの mcp.json にエントリを追加します)。",
      cursor: "プロジェクトの .cursor/mcp.json として保存します。すべてのプロジェクトで使うなら ~/.cursor/mcp.json です。",
      codex: "~/.codex/config.toml に追加します。信頼するプロジェクトなら .codex/config.toml でも構いません。",
      gemini: "プロジェクトの .gemini/settings.json か ~/.gemini/settings.json にマージします。httpUrl が Streamable HTTP 用のフィールドです。",
    },
    refuse: {
      needsHttps: "Claude のカスタムコネクタには https の URL が必要なので、ここに貼り付けるものはありません。",
      port: (port) => `Claude のカスタムコネクタが接続できるのは標準の HTTPS ポート 443 だけですが、この URL はポート ${port} を指定しています。`,
      envVar: "Gemini CLI はこの URL の $NAME を環境変数の値に置き換えてしまうため、この URL のスニペットは出しません。",
    },
  },

  banner: {
    text: "このページには日本語版があります。",
    link: "日本語で見る",
    dismiss: "閉じる",
  },
  switchLabel: "言語",
};
