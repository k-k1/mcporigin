# mcporigin

**Who actually runs this MCP server?**

**Check it at [mcporigin.dev](https://mcporigin.dev):** enter a server name or URL to see who runs a
remote server listed in the Official MCP Registry, search the catalog, or open a server's own page
([日本語](https://mcporigin.dev/ja/)).

Developers: see [Using the JSON](https://mcporigin.dev/docs/) for the feed.

The [Official MCP Registry](https://registry.modelcontextprotocol.io) proves who *published* a
server's name. By its own documentation, it does not check who controls the remote URL. Search
for a well-known service and you get the vendor's own server mixed with gateways, wrappers and
look-alikes that carry the same name. Your OAuth token goes to whichever one you pick.

mcporigin adds the missing evidence to the Registry. For every remote server it checks, from
public metadata alone, whether three things belong to one party:

1. the published name,
2. the host your requests go to, and
3. the authorization server your token comes from.

It publishes each check with the reading behind it, so a client can show *why* a server is
first-party, or why it is not.

> Status: **early**, specification `0.25-draft`. The feed and the website are live on Cloudflare
> Pages, and are rebuilt and deployed daily.

Background (in Japanese): [Building mcporigin.dev, an MCP catalog for applications](https://zenn.dev/kk1/articles/07e2e6b9eb04e4) — why it exists and how it checks who runs a server.

## What it is not

- **Not a replacement for the Registry.** Server listings stay in the Registry. mcporigin
  annotates them under its own `_meta` key, as the Registry invites aggregators to do.
- **Not an endorsement.** "First-party" means the bindings above hold. It does not mean a vendor or
  the MCP project vouches for the server, or that the server is safe.
- **Not a verdict to trust blindly.** Every fact comes with what was read and when, so a client can
  check it again before acting on it. Clients that decide where tokens go should re-check.

## Layout

| Path | What |
|---|---|
| [`SPEC.md`](SPEC.md) | The facts, how each is computed, and the tiers |
| [`overlay/organisations.json`](overlay/organisations.json) | Organisations whose servers span several domains, with brand terms used for warnings; shared platforms, where other people get names or paths |
| [`overlay/README.md`](overlay/README.md) | What an overlay entry needs; [`declined.json`](overlay/declined.json) lists reviewed candidates that are no organisation |
| [`schema/`](schema/) | JSON Schemas for the overlay and the feed |
| [`cmd/mcporigin`](cmd/mcporigin) | `sync` (list the Registry), `read` (take the readings), `judge` (facts and tiers), `prominence` (download the ranking the shortlist uses), `publish` (write the feed to `public/`), `history` (add this run's counts to the published series), `changes` (what differs from the publication that is live), `archive` / `rejudge` (keep the run's inputs; recount the series), `cache` (seal and open the readings the Actions cache keeps), `site` (combine `site/` and `public/` into `dist/`), `manifest` (list the bytes of the feed in `dist/`, which the workflow signs), `approvals` (compare our AI Registry approvals with the feed), `accounts` (ask GitHub which accounts to review for the overlay) |
| [`site/`](site/) | The website, in English and Japanese (`site/ja/`): the catalog with a box to check a server by name or URL, a page per server, what the facts mean, how to use the JSON, by task, and charts of how the counts change. Plain HTML, CSS and ES modules, no build step; `_headers` and `_routes.json` for the host |
| [`functions/`](functions/) | The Pages Functions: `/v0/servers?cursor=<n>` serves page `<n>` ([`servers.js`](functions/v0/servers.js)), `/v0/lookup` looks a server up by name or URL ([`lookup.js`](functions/v0/lookup.js)), `/v0/servers/{name}/versions/latest` answers the Registry's route ([`servers/[[path]].js`](functions/v0/servers/%5B%5Bpath%5D%5D.js)); tests in `functions/lookup.test.mjs`, run by `go test ./cmd/mcporigin` |
| [`scheduler/`](scheduler/) | The Cloudflare Worker whose Cron Trigger starts the daily run; deployed by hand (Deploying) |
| [`.github/workflows/readings.yml`](.github/workflows/readings.yml) | The daily run, in three jobs: build, sign (the only one with the OIDC token; it runs no code of the repository) and deploy, and jobs after them that hold nothing back (alert, approvals, and `accounts`, which asks GitHub for overlay candidates); its artifact holds the summary, the review lists, the built feed and the deploy directory, never the raw Registry snapshot or readings (`SPEC.md`, Archive) |

## The feed

`mcporigin publish` writes, from the same inputs as `judge`:

- `v0/servers/pages/<cursor>.json`: the Registry's generic API, 100 servers a page, each entry
  annotated under `_meta["dev.mcporigin/origin"]` with every remote's tier, facts and reading;
- `v0/by-name/<shard>.json`: the same entries in 256 files keyed by name, for lookups;
- `v0/by-url/<shard>.json`: every remote in 256 files keyed by its normalised URL (query values
  as `…`), mapping to the servers that publish it;
- `GET /v0/lookup?name=<name>` and `GET /v0/lookup?url=<url>`: a function over those shards that
  answers with just that server, or the servers that publish the URL, so a client needs no
  hashing; and the Registry's own `GET /v0/servers/{name}/versions/latest` for clients written
  for it;
- `v0/urlkeys.json`: the test cases of URL normalisation, so that a client can look a URL up in
  the shards itself without sending it (see `/docs/`);
- `v0/notable/<n>.json`: every first-party, third-party and warning remote of a listed server, with
  the fields a list shows (facts reduced to their results, the reasons, the reading), in parts of
  10,000 servers (read `notableParts` in `origin.json`, then each part);
- `v0/catalog/<n>.json`: every server, flat, for search, the facts reduced to their results, in
  parts of 10,000 servers so that no file nears the host's 25 MiB cap (read `catalog` in `origin.json`, then each part);
  an `unconfirmed` remote also says why (`unconfirmedBy`, one of `status-not-active`, `github-namespace`, `platform-account`, `not-read`, `issuer-unknown`, `host-not-in-namespace`, in the order SPEC.md tries them);
  a `warning` one too (`warningBy`, one of `lookalike`, `deleted`, `issuer`, `insecure-url`, the first that holds);
- `v0/shortlist.json`: the first-party remotes worth showing first, about a hundred: those of an
  overlay organisation, and those of a domain in [Tranco](https://tranco-list.eu)'s top 10,000,
  each with why it is listed (`listedBy`). Prominence selects and orders; it never changes a tier;
- `v0/origin.json` and `schema/feed.schema.json`: the publication info, which lists the parts of
  the catalog and of the notable list and sizes `shortlist.json`, and the schema.

`mcporigin changes` then writes `v0/changes.json`, the remotes that were added, removed or judged
differently since the publication that is live, and `v0/changes.atom`, one entry for each of up to
the last 30 publications (`SPEC.md`, Changes). One publication a day is scheduled, so while the runs
succeed a change appears up to about a day after it happens, or later when it needs a new reading.

`mcporigin history` then writes `v0/history.json`: one row of counts for each run, appended to the
series that is live, which is the only lasting copy of it (the run commits nothing; see Deploying).
`SPEC.md` (History) has its rules.
`history/recovered.json` holds the rows of days from before the series began, counted from the
published files of those runs (`mcporigin history --from`); a run adds the ones the series lacks.
`history/backfill.json` holds a row a day for the time before that, from the Registry's own dates,
published beside the series as `v0/history-backfill.json`. A daily run with the raw key makes that
file again from the versions snapshot of the raw archive (below), with its own rules and overlay,
in about a minute (no walk); the committed file is what a run without the key publishes, and the fallback when the
snapshot cannot be read (the run says so as an error). Nothing fails when the committed copy is
old. To make it current: `mcporigin backfill --snapshot <file> --commit <overlay commit>` with a
snapshot file, or `--archive` in a shell that has the raw key and the raw bucket's credentials;
`mcporigin backfill --check` (same flags) says whether it is, by what the rows say, so a whitespace
edit of the overlay does not matter (`SPEC.md`, History).

`mcporigin archive` keeps a run's inputs, raw in a private bucket and redacted in a public one, and
`mcporigin rejudge` counts the archived runs again under the current rules, which a run publishes as
`v0/history-current.json` (see Archive below and `SPEC.md`).

A run that deploys then writes `v0/manifest.json`, the path, SHA-256 and size of every file under
`v0/` and `schema/`, and signs it with Sigstore cosign, keyless, as
`v0/manifest.json.sigstore.json`. A client verifies the manifest and then the files it reads
(`/docs/`, Check what you fetched; `SPEC.md`, Manifest, says what that does not prove).

URLs are published with every query value, and every path segment or query key that may be a
credential, replaced by `…`. `SPEC.md` (Feed) describes the layout
and every field.

### Used by

- [Agent Fleet](https://agent-fleet.org/docs/user/integrations/mcp-servers/#add-a-server-from-the-mcp-catalog),
  by the author of mcporigin, shows the tier of each remote as a badge when a member adds a server
  from the Registry, and lets administrators limit which tiers may be added.
- [Lyrito](https://github.com/SerialNumber9/Lyrito/blob/main/README.en.md#remote-mcp-endpoint-attribution)
  shows who operates a remote endpoint before installation, separately from its own review of the
  configuration.

These are examples of how the feed is used, not endorsements: being listed says nothing about an
app's safety.

## The website

The site is in English (at the root) and Japanese (under `/ja/`), both plain static files (the server
pages get their tags on the way out, below). The
language switch in the header links the same page in the other language and keeps its query and
fragment; every page lists both as `hreflang` alternates (`x-default` is English). The browser's
language only ever produces a dismissible suggestion banner, never a redirect, so links stay
shareable; a dismissal is remembered in `localStorage`, with no cookie. Every label the scripts
print (tiers, facts, authentication kinds, the snippets panel, the check box) comes from one
catalogue per language, [`site/assets/i18n/en.js`](site/assets/i18n/en.js) and
[`ja.js`](site/assets/i18n/ja.js), chosen by `<html lang>`; the static pages repeat the same labels,
and a test checks them against the catalogue. Only labels are translated: feed values
(`first-party`, `pass`, `oauth`, …), URLs, JSON examples and the text a snippet copies are the same
in both. The `/ja/` pages mirror the English ones (a test compares their structure, links and code),
and `SPEC.md` stays English and normative. To add or change a label, edit both catalogues
(`node --test tests/js/*.test.mjs` fails when their keys differ).

The home page's "check a server" box and `/docs/` (a guide that starts from what you want to know:
is this server first-party, who runs this URL, how to fetch everything, how to search) use the
lookup; the docs read their sizes and counts from `v0/origin.json`, never from the page.
`site/assets/urlkey.js` normalises URLs and is shared by the page and the Function.

`mcporigin site` copies `site/` and `public/` into `dist/`, refusing any path that is in both, and
writes two things itself: `dist/server-head/<3 hex>.json`, what the server pages' tags are made of
(4,096 small files keyed by the first three hex digits of the SHA-256 of the name; the website's own,
not part of the feed), and `dist/sitemap.xml`: the home, facts, docs and stats pages and the indexable
servers' pages, in both languages as absolute URLs with their `hreflang` alternates, and `lastmod`
the publication's `generatedAt`.

A server page (`/server/?name=…`, `/ja/server/?name=…`) is the static file passed through a Function
(`functions/_lib/server-page.js`), which writes into it the server's title (with its name and tiers),
description, canonical URL, `hreflang` alternates, Open Graph and Twitter card tags (no image) and a
short summary of the classification, which the page's script replaces. The publisher's description is
in the tags only when every judged remote is first-party. Only the servers of the shortlist
("Well-known") are indexable; in a publication without a shortlist, the active servers first-party
relative to an organisation are. Every other server page says `noindex` and keeps its preview tags,
and a name the publication does not have answers 404 with `noindex`. With a name whose shard or page
template cannot be read, the answer is 503 with `Retry-After` and no robots tag, so that a listed
server is not dropped from a search index for it. Without a name, or over the host's daily Function
limit (the project fails open), the static page is served as it is. It says `noindex` itself, since
it cannot tell which server is asked for: a listed server crawled over the limit reads as `noindex`
until it is crawled again.

Search engines: every static page but the server pages names itself in its own language as
`rel="canonical"` (one file serves every `?name=`, so a static canonical would call every server
`/server/`); `404.html` is `noindex` and not in the sitemap; the files under `/v0/`, `/schema/` and
`/server-head/` and every JSON answer of the Functions carry `X-Robots-Tag: noindex`; and
`site/robots.txt` allows everything and announces the sitemap (it must not `Disallow` the data, or a
crawler could never see the header). The Functions' answers carry the security headers of
`site/_headers`, which the host does not add to them.
Every response, files and Functions alike, carries `Strict-Transport-Security: max-age=2592000` (30 days,
no `includeSubDomains`, no `preload`).
Serve it locally with the Function, as the host will:

```sh
go run ./cmd/mcporigin publish && go run ./cmd/mcporigin site
npx wrangler pages dev dist --port 8788
```

`mcporigin site` gives the browser assets a shared, content-versioned path. Keep imports between
assets relative so an entry point loads its dependencies from the same version.
The standalone theme script keeps a revalidating URL so it can retry the page once if a versioned
script or stylesheet goes missing during a deployment.

`wrangler` compiles `functions/` from the directory it runs in, so run it from the repository
root. The Functions' tests need Node 22.7 or later: `go test ./cmd/mcporigin` publishes a small
feed and runs them. The daily (or manually dispatched) run on the default branch deploys `dist/` to the `mcporigin`
Pages project with the `PAGES_DEPLOY_TOKEN` and `CLOUDFLARE_ACCOUNT_ID` secrets; where they are
not set (a fork, say), it builds but does not deploy.

## Deploying

The live `v0/history.json` is the only lasting copy of the series, so a deploy without it loses the
series: the next run finds a 404 and starts a new one.

**Before the first run with the history** (once, by the repository's owner):

1. Create a new Cloudflare API token ("Cloudflare Pages: Edit" on the one account) and save it as
   the repository secret `PAGES_DEPLOY_TOKEN`.
2. Delete the secret `CLOUDFLARE_API_TOKEN`, and revoke the old token in Cloudflare. A re-run of a
   run from before the history uses that run's commit and workflow, which read the old name and
   would deploy a site without the series. Never create a secret of that name again.
3. After that first run, check that `curl -sI https://mcporigin.dev/v0/history.json` says
   `cache-control: no-store` and no `cf-cache-status: HIT`. A cache rule of the zone that stores the
   file whatever its headers must bypass this path.

Until step 1 is done, a run on this repository fails at the deploy step.

Just before deploying, a run checks its series against the custom domain and against the production
deployment's own `*.pages.dev` URL, which it asks the Pages API for. It deploys nothing when that
cannot be read, so the project's deployment URLs must stay readable without signing in (no
Cloudflare Access in front of them).

**Do not roll the Pages project back** to a deployment from before the history, or to any older one
without need: it serves an older series or none, and the next run carries that on. To recover, before
the next run:

- roll the project forward to the latest deployment whose `v0/history.json` has the whole series; or,
  if there is none, download the `data-<attempt>` artifact of the last good run (kept 14 days;
  it has no raw inputs, which the private archive keeps), unpack `dist.tar.gz`, replace `dist/v0/history.json` with the newest good copy (the
  `history-<attempt>` artifacts are kept 90 days) and run, from the repository root,
  `npx wrangler@4 pages deploy dist --project-name mcporigin --branch main`. The artifact has no
  manifest and nothing signs by hand, so that deploy has neither (`SPEC.md`, Manifest) until the
  next run.

A run that fails with "this run's row is already published" was a re-run: start a new run instead.

A red run whose deploy job succeeded failed to sign: the site is live without a manifest (`SPEC.md`,
Manifest), and the next run signs again.

**Alerts.** When a run on `main` fails, its `alert` job opens the issue "readings: a run failed",
assigned to the owner, or comments on it while it is open. When a file of the site passes 20 MiB, it
opens "readings: a file is near the host's size limit", once while that is open. Nothing closes these
two: close the issue when it is dealt with. The issues about our AI Registry approvals (below) close
themselves. A run that never starts opens nothing.

**The daily start.** GitHub starts a `schedule` event hours late, or drops it, so the daily run is
dispatched at 03:17 UTC by the Cron Trigger of a Worker, [`scheduler/`](scheduler/). The workflow's
own `schedule`, at 03:47 UTC, stays as a fallback: when the live `v0/origin.json` is less than 20
hours old it ends green, with every step after the check skipped (the run's summary says so); when
the file cannot be read, it runs. A dispatch, by hand or by the Worker, never skips.

What the fallback does not guarantee:

- **A day can pass without a publication** while only the fallback starts runs (the Worker not
  deployed, disabled or its token expired): any publication less than 20 hours old makes it skip.
  After one of 18:29 UTC, a fallback that starts at 13:00 UTC the next day is skipped. A manual run
  counts too, one with `max=0` included. To publish then, dispatch by hand:
  `gh workflow run readings.yml --ref main`.
- **A day can have two runs**, each reading hosts up to the per-run limits: when a fallback starts 20
  hours or more after the last publication and before the Worker's dispatch of that day (GitHub about
  20 hours late, or the Worker more than half an hour late); or when, after the Worker's run, the
  fallback cannot read `origin.json` even with its retries (a passing 503, say) and so runs although
  the publication is recent.
- **A waiting run can be cancelled**: the workflow's concurrency group holds one pending run, so while
  a run is in progress, a later one that queues replaces the one waiting, the Worker's included. If
  that day then has no publication, dispatch by hand.

The Worker is deployed by hand, not by CI, and the Pages token gets no Workers permission. Once, by
the owner:

1. Create the token the Worker dispatches with: GitHub, Settings, Developer settings, Personal access
   tokens, **Fine-grained tokens**, Generate new token. Resource owner `k-k1`; Repository access
   **Only select repositories**: `mcporigin`; Repository permissions **Actions: Read and write** and
   nothing else (GitHub adds the read-only Metadata permission itself). Choose an expiry and note the
   date where you will see it.
2. From a checkout of `main`, signed in to the Cloudflare account that has the `mcporigin` Pages
   project (the one of `CLOUDFLARE_ACCOUNT_ID`; `npx wrangler@4 login`):

   ```sh
   cd scheduler && npx wrangler@4 secret put GITHUB_TOKEN && npx wrangler@4 deploy
   ```

   Paste the token at the prompt, never on the command line or into a file. The first time,
   `secret put` asks whether to create the Worker `mcporigin-scheduler`: say yes. A new or changed
   Cron Trigger can take up to 15 minutes to take effect.
3. After the next 03:17 UTC, check that `gh run list --workflow readings.yml` shows a
   `workflow_dispatch` run started then, and that the `schedule` run which follows it is skipped.

**Its logs**: the Cloudflare dashboard, Workers & Pages, `mcporigin-scheduler`, Logs (and the Cron
Triggers' past events under Settings), or `npx wrangler@4 tail mcporigin-scheduler` while waiting
for the event. A success logs `dispatched readings.yml@main: HTTP 204` (or another 2xx); anything
else is an error with GitHub's answer, never the token.

**Renewing the token**: before it expires, generate a new one the same way (or Regenerate), run
`npx wrangler@4 secret put GITHUB_TOKEN` in `scheduler/` (no deploy needed) and delete the old one.
An expired token shows as `HTTP 401` in the logs; until it is renewed only the fallback starts runs,
late and under the 20-hour rule above.

**To disable it**, set `crons = []` in `scheduler/wrangler.toml` and `npx wrangler@4 deploy` (deleting
the `[triggers]` section would keep the deployed trigger), or remove the Worker with
`npx wrangler@4 delete`; then revoke the token. Only the fallback `schedule` is then left, late and
under the 20-hour rule above.

**Bumping cosign.** The sign job downloads the binary itself. In `.github/workflows/readings.yml`,
step "Install cosign", change `version` and `digest` together: the digest is the line of
`cosign-linux-amd64` in the release's `cosign_checksums.txt`; check it against your own download
(`sha256sum`) and the release page. Change the version in the comment too, and the oldest version
the verification instructions allow when the release fixes verification.

The server pages' client-configuration snippets are built by `site/assets/snippets.js`, a pure
module tested with node's own runner (no dependencies): `node --test tests/js/*.test.mjs`. The
scheduler Worker's tests are `node --test scheduler/*.test.mjs`; the workflows run both, `go test`
only the first. `go test`
runs the same tests when `node` is installed and otherwise skips them, which a plain `go test ./...`
hides: check with `go test -v -run TestSnippetsJS ./cmd/mcporigin` (a `SKIP` line means the JS tests did
not run). The daily workflow runs them directly.

## Archive

Each run can keep its inputs (`SPEC.md`, Archive). It does not until the repository variable
`ARCHIVE_ENABLED` is `true`; before that the run only says so. Setup, once, by the owner:

1. In the Cloudflare account of `CLOUDFLARE_ACCOUNT_ID`, under R2, create two buckets:
   `mcporigin-archive-raw` and `mcporigin-archive-public`.
2. Leave `mcporigin-archive-raw` private: **no** custom domain and **no** `r2.dev` public URL, ever.
3. On `mcporigin-archive-public` only, add the custom domain `archive.mcporigin.dev` (bucket,
   Settings, Custom Domains). Keep its `r2.dev` URL off.
4. Create two R2 API tokens (R2, Manage API tokens), each with **Object Read & Write** and applied
   to **one** bucket: one for `mcporigin-archive-raw`, one for `mcporigin-archive-public`. Each gives
   an Access Key ID and a Secret Access Key.
5. Make the key the raw form is encrypted with, `openssl rand -base64 32`, and **keep a copy
   somewhere safe**: a repository secret cannot be read back, and without the key the raw archive
   cannot be read. Save it as the repository secret `ARCHIVE_RAW_KEY`.
6. Save the tokens as repository secrets: `ARCHIVE_RAW_ACCESS_KEY_ID`, `ARCHIVE_RAW_SECRET_ACCESS_KEY`,
   `ARCHIVE_PUBLIC_ACCESS_KEY_ID`, `ARCHIVE_PUBLIC_SECRET_ACCESS_KEY`. (The endpoint is made from the
   existing `CLOUDFLARE_ACCOUNT_ID`. `PAGES_DEPLOY_TOKEN` is not used here.)
7. Set the repository **variable** (not a secret) `ARCHIVE_ENABLED` to `true`.
8. Run the workflow, then check that `https://archive.mcporigin.dev/index.json` lists the run, that
   `https://mcporigin.dev/v0/history-current.json` has its row, and that the raw bucket has no
   public access.

**The R2 tokens and `ARCHIVE_RAW_KEY` are not alike.** A token only grants access: replace it
whenever you like (make a new one, update its two secrets, revoke the old one). The key is what the
stored data is encrypted with: **never change it**. A run with another key is refused and nothing is
written; put the old key back. Nothing re-encrypts an archive, so a lost key means starting a new one:
empty the raw bucket, set a new key and start the workflow with `allow_missing` (the recomputed
series then begins again).

The same key seals the readings the Actions cache keeps between runs (`cache seal`), because they
hold the Registry's URLs as they are and a fork's pull request can restore the cache. Without the
key (a fork, or before the archive is set up) no readings are cached, and every run takes them again
from nothing, so set `ARCHIVE_RAW_KEY` for the daily run to keep its schedule. A changed key only
makes the next run say that the cached readings cannot be opened and start without them.

**Moving to the sealed cache.** The first run of the default branch that has the key after this
change restores the former, unsealed cache once (`readings-*`) and saves the readings sealed
(`sealed-readings-*`). Check that run's "Save readings" step, then, as the owner, delete the former
entries, which hold the readings in the clear: `gh cache list --key readings-` and
`gh cache delete <id>` for each whose key starts with `readings-` (not `sealed-readings-`). The
workflow cannot do it (`contents: read`). Until then they expire after 7 days unused, and a run
without the key never restores them. Start a **new** run after the change is merged: a re-run of an
older run uses that run's own commit and workflow, which saves the readings in the clear again.

The program names the two buckets itself. From then on a missing secret or a failed upload fails the
run before the deploy; **do not re-run** such a run (a re-run whose inputs are already stored is
refused), start a new one. To stop archiving,
set the variable to `false`; `history-current.json` is then not published.

A rule or overlay change makes the next run judge the whole archive again, about 2 to 3 seconds a
run; the step is cut off after 25 minutes. When the recount fails, for that or any other reason, the
run publishes the previous `history-current.json` again and shows an error. If the archive outgrows
the time, raise the step's `timeout-minutes`. A recount also fails when a run the published file has
is no longer in the archive; after removing runs on purpose, start the workflow with
`allow_missing`.

Should something be found in the public bucket that must not be there, delete the objects and their
entries in its `index.json`.

By hand:

```sh
# A dry run into a local directory, from the files a run left in data/:
go run ./cmd/mcporigin archive --dir /tmp/archive
go run ./cmd/mcporigin rejudge --from /tmp/archive/raw --out /tmp/history-current.json
# Anyone, from the public form (which cannot reflect changes of the redaction rules):
go run ./cmd/mcporigin rejudge --from https://archive.mcporigin.dev --since 2026-12-10
```

`rejudge --from r2`, the default, needs `ARCHIVE_R2_ACCOUNT_ID`, `ARCHIVE_RAW_KEY`,
`ARCHIVE_RAW_ACCESS_KEY_ID` and `ARCHIVE_RAW_SECRET_ACCESS_KEY` in the environment. A dry run
encrypts the raw form only when `ARCHIVE_RAW_KEY` is set.

## AI Registry approvals

mcporigin is an organization of the Eclipse AI Registry, where its approval of a server means "operator
confirmed", not a security review (`SPEC.md`, Approvals). The approvals are in
[`ai-registry-mcporigin`](https://github.com/eclipsefdn-ai-registry/ai-registry-mcporigin). `mcporigin approvals` compares a checkout of the organization repository
with the live feed and the Registry. It takes about a minute, because it asks the Registry for one
server at a time.

```sh
# What to withdraw, decide about and add, with the reasons. Changes nothing.
go run ./cmd/mcporigin approvals --repo ../ai-registry-mcporigin
# Withdraw, and date again what changed its remotes. --add also adds: read the list first.
go run ./cmd/mcporigin approvals --repo ../ai-registry-mcporigin --write
# Withdraw one that a person decided about.
go run ./cmd/mcporigin approvals --repo ../ai-registry-mcporigin --write --withdraw com.example/mcp
```

Then commit the change there and open a pull request; its checks are the AI Registry's validation and
the Eclipse Contributor Agreement of the commit's author. That organization restricts OAuth apps, so a
`gh` signed in through one cannot push there: push to a fork and open the pull request in the browser.

`--state <file>` keeps the count of readings in a row that did not confirm a server; without it, such a
server is only listed. The daily run keeps that count in the Actions cache, so to withdraw one that its
issue lists as "3 readings in a row", name it with `--withdraw`.

**Every day**, after the deploy, the `approvals` job makes this comparison without changing anything:

- "approvals: something to withdraw or decide" is one issue with the current list. It gets a comment
  only when something is new, and is closed when nothing is left. If you decide to keep an approval it
  asks about, leave the issue open: a closed one is opened again the next day.
- "approvals: the comparison failed" says why. The site is not affected. When it says that too many
  approvals would go, look for a mistake of ours first; `--max-withdraw` allows them.
- What could be added or dated again is in the run's summary, and opens nothing.

## Contributing an organisation

Open a pull request that edits `overlay/organisations.json`. Include evidence that every domain
listed belongs to the organisation, for example the organisation's own documentation naming the
MCP server's host. Brand terms only ever lower a verdict (see `SPEC.md`), so adding one cannot make
anything first-party. [`overlay/README.md`](overlay/README.md) has the review rules, where the
daily run lists candidates and how to decline one.

## Licence

- **Code**: [Apache-2.0](LICENSE), copyright 2026 mcporigin contributors.
- **Data**: [CC0-1.0](LICENSE-DATA): `overlay/` and the published feed (everything `publish`
  writes, served under `/v0/` and `/schema/`). The feed states it in its publication
  info (`license`, with `source`).
- **Organisation icons** (`site/assets/org/*.png`) are covered by neither: each is a mark that
  belongs to its owner, taken from the URL in `site/assets/org/sources.json`.
- The Registry Data the feed enriches is itself dedicated to the public domain under CC0 1.0 by the
  Official MCP Registry's terms.

Attribution is welcome but not required. mcporigin is an independent project: it is not
affiliated with, endorsed or sponsored by the MCP project or the Official MCP Registry.

## Versions snapshot

The backfill is made from a snapshot of every version of every server up to a cutoff
(`2026-12-09T00:00:00Z`), kept in the raw bucket as `versions/<time>.json.gz`, sealed with
`ARCHIVE_RAW_KEY`, with its own manifest `versions/index.json` (`SPEC.md`, Archive, Versions
snapshot). It holds the Registry's URLs as they are: never published, never committed, in no
artifact or cache. The runs' `index.json` and `runs/` are not touched.

**Storing the first one, once, by the owner.** Needs the archive set up (above), and nothing else.

1. Merge, so that the workflow exists on the default branch.
2. Actions, **snapshot**, Run workflow, on the default branch. Leave `update` off. (The
   cutoff, `2026-12-09T00:00:00Z`, is fixed in the program: the day the series' first appended row follows.) It
   walks the Registry (about 22 minutes, no secret in that step), then stores the snapshot sealed.
3. Check the last step's output (`snapshot: stored: captured …, 342…… versions`), then start the
   readings workflow: its step "Backfill from the snapshot" has to pass, and
   `https://mcporigin.dev/v0/history-backfill.json` carries that run's `specVersion`.

Until step 2 is done, every run says `history-backfill.json was not made from the versions
snapshot` as an error and publishes the committed file; nothing else is affected.

**Updating it**, only when the Registry has deleted versions or set statuses you want in the
backfill: run the workflow again with `update` on. It adds a snapshot as the newest, prints how many
versions were added, removed and changed against the current one, and keeps the earlier ones.
Without `update` it refuses an archive that has a snapshot.

**By hand**, with a shell that has the raw key and the raw bucket's credentials:
`mcporigin snapshot capture` (22 minutes; writes
`data/versions-snapshot.json.gz`, unsealed and private to you: delete it after),
`mcporigin snapshot put [--update]` (seals and stores it), `mcporigin snapshot info` (lists the
manifest; needs no key). `--dir <directory>` on `put` and `info` is a dry run into a directory.
