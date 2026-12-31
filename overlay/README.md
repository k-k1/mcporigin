# Reviewing the overlay

`organisations.json` is an input to the facts. A remote whose namespace, host and issuer all match
an organisation passes O and is `first-party` relative to it, and it is on the shortlist whatever its
domain ranks if it meets the shortlist's other conditions (a recent usable reading among them). An
entry also lets a token from any of its domains pass R for the others, and warns about others that
claim or imitate its brand (C, L). So every entry is reviewed by a person, in a pull request. Nothing is added automatically.
`SPEC.md` is the contract for what an entry does; this file says what it takes to add one.

## Where candidates come from

Each daily run lists the ranked first-party domains that are not an organisation yet
(`SPEC.md`, Shortlist, Overlay candidates): the first 20 in the run's step summary, all of them in
`overlay-candidates.json` in the run's `data` artifact, with the servers, remote URLs and issuer
hosts that made each one a candidate.

A candidate is not evidence. It is ranked and runs its own server, which a domain broker or a
reseller does too. Review it, then either add an organisation or decline it. Leaving it for later
is fine.

### Vendors that publish under a GitHub account

A vendor under `io.github.<account>` is `unconfirmed` at best until the overlay lists the account. Each
daily run with a usable prominence list asks GitHub which of these accounts, on a ranked domain, are verified organisations (`SPEC.md`,
Shortlist, GitHub account candidates): the first 20 in the step summary, all of them in
`account-candidates.json` in the `account-candidates-<attempt>` artifact.

The badge is a hint, not evidence that the account is the vendor's:

- It says that the organisation verified *a* domain. **Open `https://github.com/<account>`**, which
  names the domains, and compare them with the remote's.
- The same domain, or one below it, is good evidence for `github` (`ipinfo`: `ipinfo.io`, remote on
  `mcp.ipinfo.io`).
- Only a subdomain (`zoom`: `developers.zoom.us`, remote on `mcp.zoom.us`) proves control of that name
  alone. Cite the official site too.
- Another domain needs its own tie to the organisation, as any second domain does (`getsentry`:
  `sentry.io`, remote on `mcp.sentry.dev`).
- A host where others run their servers ties the account to nothing. A verified organisation can have
  a server on `apify.com` without being Apify: decline the account.
- When the domain is already an organisation's (the summary names it in brackets), the account may be a
  partner's or a team's: only the organisation's own goes under its `github`.

A vendor without the badge is not found this way. A link from its official site to the account is
evidence too.

## What an organisation entry needs

**Evidence**: dated notes (`date`, `note`, `url` when there is a page to cite) that show that each
domain belongs to the organisation.

- The existing entries meet this with one note: the Registry entry's name, its remote URL and the
  authorization server its protected resource metadata (PRM) names, on the organisation's own
  domain. Publishing under a domain's namespace proves control of that domain; that the domain is
  the organisation people mean by the name is the reviewer's judgement.
- Other evidence that counts: the organisation's official site or documentation naming the MCP
  endpoint, and a GitHub organisation verified for the domain.
- A second domain needs its own tie to the organisation: for `githubcopilot.com` it is the issuer
  on `github.com`. An issuer on a delegated identity provider (Supabase, Cloudflare Access) ties
  nothing to anybody.
- For a domain whose remotes use no OAuth, cite the official site or documentation. Every existing
  entry has an issuer, so none has had to.

**Domains**: registrable domains (eTLD+1, Public Suffix List private section included), lower case.

- An organisation that runs servers on an account of a hosting platform lists the account's own
  domain (`<account>.workers.dev`, `<account>.chatgpt.site`), never the platform's. Without it such a
  server is `unconfirmed` (`platform-account`). Cite what ties the account to the organisation: its
  own site or documentation naming the endpoint. The Registry entry and the account's name are not
  enough, since anyone can have both. An account on a shared platform of no organisation can be
  listed; a customer's name on an organisation's domain cannot.

- Never a public suffix (`vercel.app`, `googleapis.com`) or a shared platform of no organisation:
  its subdomains belong to other people. Where a vendor's hosts are under a suffix, list them one by
  one, as the `google` entry does.
- Only domains the organisation alone controls. A domain where others get hosts or issue tokens
  would pass for the organisation, unless those names are also listed under `sharedPlatforms`
  (below). Check for them before adding a domain.

**`github`**: only accounts whose `io.github.<account>` namespace is the organisation's. Cite
GitHub's verified-domain badge or a link from the official site. This asks more than the one
existing account (`github`) records.

**`userContent`**: where other people have pages on the organisation's hosts (repositories,
Spaces). Without it C counts a `websiteUrl` there as a claim to be the organisation. Give the
`host`, the `path` the users' pages are below (`/` when absent) and under `own` the first segments
there that are the organisation's: its accounts and the platform's own routes, which no account can
have. List a host only when its other pages below `path` are other people's, and cite the evidence.

**Brand terms**: the names people use for the organisation and its products. A term only ever
lowers a verdict, and it lowers other people's.

- Set `commonWord` when ordinary use of the word would be taken for a claim (`Linear`, `Stripe`):
  C then matches it in the server part of the name only, and L takes it only as a whole part or
  disguised (with something attached, an `i` for an `l` is not a disguise). It also fits a term
  that many names start with or are one edit from (`DeepL`: "deeplead"; `PayPal`: "payai"). Not
  every dictionary word needs it (`Notion` and `Confluence` do not have it): measure.
- L does not compare terms shorter than four letters, but C still matches them.
- Measure before merging, as in `SPEC.md`, Calibration (`sync` asks the Registry only; no remote is
  contacted). Run this on `main` and with the entry, and read every remote that newly fails L or C:

  ```sh
  go run ./cmd/mcporigin sync
  go run ./cmd/mcporigin judge -readings none.json -out origin.json -summary summary.json
  jq -r '.[] | select(.status=="active") | .name as $n | .remotes[]
    | select(.facts.lookalike.result=="fail" or .facts.brandClaim.result=="fail")
    | [$n, .url, .facts.lookalike.result, .facts.brandClaim.result] | @tsv' origin.json
  ```

  If the new fails are mostly ordinary words, names or products of their own, set `commonWord` or
  leave the term out. State the counts in the pull request.

## The organisation's icon

The site shows an organisation's icon on its well-known first-party remotes, so a wrong entry would
put a real mark on someone else's server. Review the icon with the entry:

- Take it from a URL on one of the entry's own `domains`, never from a third party's host, a
  Registry entry's `icons` or a remote's host chosen for convenience. State the URL in the pull
  request.
- Commit it as `site/assets/org/<id>.png` (32x32, resized and otherwise unaltered), add the source
  URL and the retrieval date to `site/assets/org/sources.json`, and the id to
  `site/assets/org-icons.js`. `node --test tests/js/*.test.mjs` checks that the three agree.
- An organisation with no usable icon on its own domains has none.
- Icons stay out of `overlay/` and the feed: both are CC0, and the marks belong to their owners.

## Customers' names on an organisation's domain

When an organisation gives customers names under its own domain, the same pull request adds a
`sharedPlatforms` entry (`SPEC.md`, Definitions). A customer's host taken for the organisation's is
the worst error the overlay can make, so when in doubt leave a host out, or the organisation.

- **A zone**, when the customers' names are all below one name under the domain: list that name in
  `domains` (`search.ai.cloudflare.com`). The rest of the domain stays the organisation's.
- **The domain itself**, when customers get names directly below it: list the domain in `domains`
  and under `own` every host below it that the organisation runs and a fact needs. Zones deeper
  down go in `domains` too (`api-fast.cloudinary.com`).

What it needs:

- **Evidence** that others get names there (the organisation's documentation, or measured tenants),
  dated, with a `url` when there is a page to cite.
- **Evidence for each `own` host**: the documentation naming it, or a reading's PRM naming it as the
  issuer of one of the organisation's servers. The domain's apex is not listed.
- `own` has every host of the organisation's remotes in the Registry and of their issuers: a missing
  one makes the organisation's server a customer's (`unconfirmed`, `third-party` or `warning`).
  Check with the commands above. `www.` is a host like any other.
- Never in `own`: a host whose pages are customers' (`form.typeform.com`, `res.cloudinary.com`).
  Customers' pages on a host that is the organisation's (`www.jotform.com/form/...`) are
  `userContent`.
- Never a public suffix, in `domains` or `own`: it needs no entry.

## A platform that publishes other people's servers under its own namespace

Some platforms publish their users' servers under their own namespace, on their own host, with the
account in the path (`ai.smithery/<account>-<server>` at `server.smithery.ai/@<account>/...`). The
namespace and host then fit, and without an entry every such server is `first-party` relative to the
platform. Add a `sharedPlatforms` entry of kind `pathAccount` (`SPEC.md`, Definitions, Path account):
`namespace`, `host` and, under `own`, the platform's own accounts. Where the account is not the first
segment but follows a fixed one (`mcp.yomitasu.jp/s/<account>/mcp`), add that segment as `prefix` (`s`)
and write `own` without the `@` (`yomitasu-jp`). The first segment is then exactly the prefix and the
second an own account, or the URL is an account's.

Where the first segment names a **listing** (`mcp.jojapi.com/<api-slug>`: the slug names an API that
any publisher can own, and the publisher is known only from the listing page), list the platform's
own listings as plain segments in `own` (`joj-image-search`), and the platform's own server that names
no account as `/` (only the root, `https://mcp.jojapi.com`; with a `prefix`, only the prefix alone: it makes no other URL own). Set `exact: true` when the platform serves nothing below a listing, so that `/<slug>/x` is not own. A host
that serves the same servers under a path (`jojapi.com/mcp/<slug>`) is a second entry, with that path
as its `prefix`. Everything else on the host is `unconfirmed`, so a listing whose page is gone, or
whose publisher you could not read, needs nothing; a listing that fails C stays `third-party`.

Each daily run lists the namespaces with many servers (`namespace-review.json`, `SPEC.md`, Shortlist,
Namespace review). The list is not evidence. One operator that makes many servers of its own (an API
wrapper per service) runs them all and stays as it is. What it needs:

- **Evidence**, dated, that the servers there are other people's: the platform's documentation, and
  the Registry's names, URLs and repositories.
- **Evidence for each `own` account**. A missing one only leaves the platform's own server
  `unconfirmed`; a wrong one makes somebody else's `first-party`.
- Every remote the entry changes, read in the pull request (`mcporigin judge` on `main` and with the
  entry).

## A namespace that publishes servers for other companies' services

Some namespaces publish hundreds of servers named after other companies' services, each one an
unofficial wrapper (`dev.cotlet/123formbuilder`, "123FormBuilder MCP Server and API by Cotlet"). The
publisher does run them, so they are `first-party` relative to its own domain unless the service is
an organisation here. Add an `integrators` entry (`SPEC.md`, Integrators): every server of its
namespace then fails C (`integrator`) and is `third-party`, except the names under `own`.

Each daily run adds `namedAfterOthers` to the namespace review (`namespace-review.json`): how many
servers carry no part of the namespace's label in their name or title, and how many titles end in
"by <label>". It proposes only; nothing is applied. What an entry needs:

- **Evidence**, dated: the title pattern, the operator's own page saying it is an independent or
  unofficial service, and the share of its servers named after other services. A publisher of many
  servers of its **own** products is no integrator (`software.brainiac`, `app.apick`,
  `com.a2awire`): it is `first-party` relative to itself, rightly.
- **`own`**: the server names that name the integrator itself (`cotlet` for `dev.cotlet/cotlet`),
  written exactly. They are matched byte for byte, so a name that only looks the same
  (`Cotlet`, `cot-let`, `cotIet`) is the integrator's, third-party. A missing one only makes the
  integrator's own server third-party; a wrong one lets a wrapper through.
- **Not evidence**: a public-sector open-data source named in a title (`com.olyport`, `uk.co.reliness`).
  Such operators republish government data, an agency's name is not a brand claim, and they stay
  `first-party` (decision 2026-12-09, issue #101).
- **Never a public suffix**, and not a GitHub account, an organisation's or a shared platform's
  namespace: the loader refuses those.
- Every remote the entry changes, read in the pull request (`mcporigin judge` on `main` and with the
  entry): an organisation's remotes must not change.

## What the tests check

`go test ./...` checks the file: integrators' namespaces, organisations' registrable domains (or a zone of an organisation's domain), no
public suffix, evidence present, no domain or account in two entries, and the `own` and
`userContent` rules.

## Declining a candidate

When a candidate should not be an organisation, add it to `declined.json`, so that it stops
appearing:

```json
{ "domain": "example.com", "date": "2026-12-08", "reason": "A domain broker, not a service." }
```

For a GitHub account, give `github` (the account, in lower case) in place of `domain`:

```json
{ "github": "example", "date": "2026-12-31", "reason": "Runs its server on a platform of others." }
```

Either is written as its candidates file writes it, and `reason` is one line. The file is no
input to any fact, tier or the shortlist; `schema/declined.schema.json` and `go test ./...` check
it. To reconsider, remove the line.
