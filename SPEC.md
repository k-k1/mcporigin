# mcporigin specification (draft)

Version: `0.25-draft`. The feed states the version it was computed by (`specVersion`).

This document defines the facts mcporigin computes for each remote of each Registry server version,
and the tier derived from them. It is the contract: implementations, in this repository or in a
client that re-checks, follow it.

## Inputs

- **The Registry entry.** `server.name`, `title`, `description`, `websiteUrl`, `remotes[]`
  (`type`, `url`, `variables`), and `_meta["io.modelcontextprotocol.registry/official"].status`.
  Text under `io.modelcontextprotocol.registry/publisher-provided` is never an input. It is the
  publisher's own claim.
- **The overlay** (`overlay/organisations.json`). What an entry needs to be added is in
  [`overlay/README.md`](overlay/README.md).
- **One reading per remote**, made without credentials:
  1. `POST` an MCP `tools/list` to the remote URL;
  2. on a 401, the protected resource metadata (RFC 9728) named by `WWW-Authenticate:
     resource_metadata`, else at the path-inserted then the root well-known URL;
  3. the authorization server metadata (RFC 8414 path insertion, OpenID Connect path insertion,
     OpenID Connect appending) of the first listed authorization server whose document states the
     issuer it was fetched for. An empty path and "/" are the same issuer; nothing else is
     normalised.

  The PRM is read on any answer, not only a 401: some servers list their tools without a token
  and still publish OAuth metadata. A challenge's `resource_metadata` is followed only when it is
  `https` on the remote's own host. Redirects are never followed, and only public addresses are
  dialled.

Not every remote is read (Readings, Which remotes are read). When a variable is in the host, H and R are
`unknown`; O, C and L are judged from the inputs that are known.

## Registry publisher DNS

The Registry's [DNS authentication](https://modelcontextprotocol.io/registry/authentication#dns-authentication)
uses a public TXT record of the form `v=MCPv1; k=…; p=…` to authenticate a publisher for a
namespace. The feed records the presence of a publishing key in DNS, independently of the
facts and tier of any remote. Registry authentication can also use HTTP.

The daily publication (started by the Cron Trigger or by the fallback schedule), or a manual
publication with `registry_dns` enabled, queries TXT at the
exact namespace domain D of each eligible server, as an absolute DNS name. Eligible entries are
active, have a Streamable HTTP remote, and have a
namespace domain with valid DNS labels under an ICANN TLD. Names under `home.arpa` are excluded.
Each distinct domain is queried once at most per run. A record is present when it contains a
Registry-format proof with a Base64-encoded Ed25519 key of 32 bytes or a valid compressed P-384
public key. A successful response with no such record, or an answer that the name or TXT record
does not exist, is absence. Other lookup failures are DNS errors. The cache keeps the observation
and its time, discards domains outside the eligible set, and holds no TXT data.

The daily sweep starts with domains awaiting a lookup, then refreshes the least recently
checked domains. Ties use a stable hash of the domain. The default budget is 6,000 lookups
or five minutes per run, with at most 24 in flight. A lookup interrupted by the run budget
keeps the domain's previous observation, if any. An observation counts for seven days from its
check time. A server with a recent positive observation has an optional
`registryDNSKey: {domain, checkedAt}` in its origin annotation. The server detail page shows
the badge, domain and time.

A publication with an observation cache adds `registryDNS` to its history row. The four counts
are `published`, `absent`, `errors` and `notChecked` (no recent observation), each measured in
eligible domains. The Statistics page uses the last such publication per UTC day from the
as-published history. Key publication rate is `published / (published + absent)` and conclusive
coverage is `(published + absent) / eligible`. A zero denominator leaves the corresponding value
empty. The series starts with recorded observations. The Registry versions snapshot and the
rejudged archive series provide earlier origin data. Publisher DNS counts come from the original
history rows.

## Definitions

- **Registrable domain**: eTLD+1 by the Public Suffix List, **private section included**. So
  `x.vercel.app` is its own registrable domain, never `vercel.app`'s. The overlay's *shared
  platforms* (`sharedPlatforms`: domains that hand out subdomains to unrelated people without
  being in the PSL) count as private-section suffixes too, so `app.alice.chatgpt.site` has the
  registrable domain `alice.chatgpt.site`, never `chatgpt.site`. A platform's own domain, like a
  public suffix, has none. Where the PSL has a suffix below a platform's domain
  (`*.compute.amazonaws.com` under `amazonaws.com`), the PSL decides for the names under it: the
  platform never joins two of the PSL's registrable domains into one.
- **A shared platform on an organisation's domain** hands out names under a domain the organisation
  keeps using itself. Its listed domain is a zone below the organisation's registrable domain
  (`search.ai.cloudflare.com`) or that domain itself (`typeform.com`). Two kinds of host are not
  handed out and keep their registrable domain by the PSL, the organisation's: the listed domain's
  own name, and each host the entry names in `own`. Every other name below is a customer's, with the
  registrable domain a tenant has (`<id>.search.ai.cloudflare.com`, `acme.typeform.com`), which is
  no organisation's. So:
  - with a zone, the rest of the organisation's domain is untouched (`docs.mcp.cloudflare.com`);
  - with the domain itself, only the apex and the `own` hosts are the organisation's, so `own` is
    required. An `own` host is that host alone: `x.api.typeform.com` is not Typeform's, and has the
    registrable domain `api.typeform.com`, as any name two labels down has its first label's. A zone
    deeper than one label is listed as a domain of its own (`api-fast.cloudinary.com`), and the most
    specific listed domain decides.

  The overlay is refused when a listed domain is a public suffix, when a zone or `own` is not on an
  organisation's domain (a zone of kind `ipWildcard` is on none), when an organisation's whole domain is listed without an `own` host below
  it, when an `own` host is not below one of its entry's domains (or is a listed domain, or within a
  more specific one), and when an `ipWildcard` platform is on an organisation's domain or has `own`.
- **Platform account**: a host whose registrable domain is directly under a suffix of the PSL's
  **private section** or under a shared platform, a customer's name on an organisation's domain
  included (`x.vercel.app`, `app.alice.workers.dev`, `app.alice.chatgpt.site`,
  `acme.typeform.com`). The domain names an account there, not who holds it. A host under an ICANN
  suffix or under a suffix the list does not have is not one, and neither is a suffix or a platform's
  own domain, which has no registrable domain. A host an organisation keeps on its own platform (its
  listed domain's name, an `own` host) is not one by that platform; where the PSL's private section
  makes it one all the same (`mcp.acme.vercel.app`), it is, and only O binds it.
  Every private-section suffix counts (Tiers, Platform accounts).
- **Path account**: a platform can publish other people's servers under its own namespace, on one
  host, and tell them apart by the path (`https://server.smithery.ai/@<account>/<server>/mcp`). The
  overlay lists it as a shared platform of kind `pathAccount`, with its `namespace`, its `host` and,
  under `own`, the accounts it keeps (`@smithery`). A platform whose accounts follow one fixed
  segment (`https://mcp.yomitasu.jp/s/<account>/mcp`) also lists that segment as its `prefix`
  (`s`), and writes its `own` accounts without the `@` (`yomitasu-jp`). A platform whose first segment
  names a listing and not an account (`https://mcp.jojapi.com/<api-slug>`, where the slug names an API
  that any publisher can own) writes its own listings as plain segments (`joj-image-search`); an
  `own` account that does not start with `@` is the same exact segment, and the platform is no
  different otherwise. `own` can also hold `/`, the platform's own server that names no account, and
  only that: without a `prefix` the host's root alone (`https://mcp.jojapi.com`, or with the slash),
  with one the prefix alone (`https://jojapi.com/mcp`, or with the slash). It makes no other URL own,
  and a URL with an account first, or anything after the root or the prefix, is not covered by it.
  An entry with `exact` set to `true` (JoJ's two) keeps nothing below an own account or listing: the
  documentation names one path shape for a listing, so `https://mcp.jojapi.com/joj-image-search/x` is
  not JoJ's. Without `exact`, what is below an own account is its own too (`@smithery/x/mcp`). A remote is a path account when the namespace
  domain D of its entry is the platform's namespace's domain or below it, its URL's host is the
  platform's, and the URL is not plainly one of the `own` accounts. The platform's host is `host`,
  the same behind `www.`, or any internationalised name within the namespace's domain (it could pass
  for `host`); other ASCII names there are not. A path that is not plainly an own account's, one with no
  account segment or none at all included (the root, unless `own` lists `/`), is an account too: its
  absence does not make a server the platform's. Every entry whose namespace covers D and whose
  platform host this is applies, whatever other entries list: one that does not cover D hides none.
  The remote is a path account when any applies, unless it is plainly an `own` account of the one
  that lists its host as written.

  An `own` account is what keeps such a remote bound, so the URL is read as written and nothing is
  normalised (unlike `userContent`, C, where a looser reading only withholds a claim): `https://`,
  `host` exactly, with no userinfo, port or other spelling; then one of `own` exactly, case included,
  as the first segment (with a `prefix`: the `prefix` exactly, case included, as the first segment
  and one of `own` as the second, so a path that stops at the prefix, or has the account first, is
  a path account, unless `own` lists `/` and nothing follows the prefix but a final slash); then further
  segments, if any (none with `exact`), and at most one final slash. `/` is own only as nothing at all
  after the host (and the prefix), or one slash: no query, fragment, userinfo, port or other spelling
  of the host, and no second slash. Each segment is
  made of ASCII letters, digits and `-._~@` and is not `.` or `..`, so no escape, backslash, space,
  control character, template or empty segment; and there is no query and no fragment. Anything else
  is a path account. The remote's registrable domain is unchanged, and with it H, R, O, C and L:
  only whether the namespace binds the remote changes (Tiers). Where Tiers speaks of a platform
  account, it means a host's or a path's; Readings speaks of hosts only.

  The overlay is refused when a `pathAccount` entry has `domains`; when its `host` is not a host
  name below a public suffix, is not within its namespace's domain, or is on an organisation's
  domain; when an `own` item is not `/` or one plain segment (`@` alone and a dot segment are not
  one; with a `prefix`, it does not start with `@` either); when `exact` is set on a platform of another kind or is not a boolean; when a `prefix` is not one plain segment that does not
  start with `@`, or is set on a platform of another kind; and when two entries list one host.
- **IP literal**: a host that is an IP address, or any name under a shared platform of kind
  `ipWildcard` other than the platform's own domain. Its names spell IP addresses: wildcard DNS
  that resolves any such name to its address, for anyone (`13-62-217-51.sslip.io`,
  `app.173.199.122.43.nip.io`), or the default names a hosting company gives its addresses
  (`static.1.113.0.203.clients.your-server.de`; the zone is listed, and the rest of the company's
  domain is untouched). Such a name is controlled by whoever holds the address, as the
  address itself is, and has no registrable domain. A name under the platform that spells no
  address is an IP literal too: the platform, not the spelling, is what is listed.
- **Namespace domain D**: for a reverse-DNS namespace, the part of `server.name` before `/`, read
  in reverse (`com.figma.mcp` gives `mcp.figma.com`). An `io.github.<account>` namespace proves a
  GitHub account and has no D.
- **Within D**: the host equals D, or ends with `.` followed by D.
- Hosts (the remote's and the issuer's) and namespace domains are compared in lower case and in
  their ASCII form: an internationalised or fullwidth host is converted by IDNA first, so
  `gооgle.рф` and `xn--ggle-55da.xn--p1ai` are one domain with the same facts, and an issuer on
  `team.ｓｕｐａｂａｓｅ.co` is on `team.supabase.co`. Then one root dot is dropped (`.`, or an
  ideographic `。` that IDNA maps to it). A host with an empty label left (`app..example.com`,
  `example.com..`) is not a host name: H fails and it has no registrable domain.

**Shared platforms count as suffixes** (decision 2026-12-07, issue #31). Without it, a tenant's
remote whose token comes from another tenant of the same platform would pass R (`sameDomain`), as
`x.vercel.app` would with `y.vercel.app` if the PSL did not list `vercel.app`, and L would read the
platform's label instead of the tenant's. Only the platform's owner can propose it to the PSL, so
the overlay lists it, with measured tenants as evidence. Rejudged on the readings of 2026-12-07,
the change touched only remotes on the four listed platforms: the 18 tenants of `chatgpt.site`
and `hstgr.cloud` that were `first-party` stay so (relative to their namespace domain, as
before); the 59 remotes on `sslip.io` and `nip.io` are `warning` like any IP literal, 13 of them
previously `first-party`. No remote had an issuer on another tenant.

**Platforms on an organisation's domain** (issue #63). An organisation that gives customers names
under its own domain was neither of the two things the overlay could say: listed as an organisation,
every customer's host was its own (a customer's server named for it passed C, a token from another
customer passed R as `sameDomain`); listed as a platform, it lost its own servers. The facts need no
rule of their own: they follow from the registrable domain, which the judge, the read schedule, the
shortlist and `relativeTo.registrableDomain` compute the same way. A customer's host passes neither
O nor R by the organisation's domains, a `websiteUrl` there is no claim to be the organisation, its
brand term in the name fails C as it does anywhere else, and L compares the customer's label. A
customer's server that takes its tokens from the organisation's own host fails R, as a tenant of
`vercel.app` does with `vercel.com`. H is the one fact with a rule of its own: the organisation's
namespace shows who published the entry, not that the customer serving the host is the organisation,
so containment alone would show a customer's server as `first-party` relative to the organisation's
domain; and a customer whose name has the organisation's own host below it (`eu.typeform.com` above
`api.eu.typeform.com`) would show that server as its own. Either is `unconfirmed`
(`host-not-in-namespace`). Platforms of no organisation are unchanged.
`own` is the host-level form of `userContent`'s `own` (C): there a
path segment, here a host, that stays the organisation's among what is other people's. `userContent`
remains for pages on a host the organisation does run. A missing `own` host errs towards distrust:
the organisation's server there is treated as a customer's (`unconfirmed`, `third-party` when its
name has the brand, or `warning` if its issuer is on another of the organisation's hosts).

Rejudged on the registry and readings of run 47964639854 (2026-12-08, 62,091 remotes), with
`cloudflare.com` (three zones) and `cloudinary.com`, `jotform.com`, `typeform.com` and `typeform.eu`
(their hosts) added: O passes on 64 active remotes, from 40; C fails on 570, from 554; L on 20, from
17. The 24 new O passes are those organisations' own servers: all were `first-party` already except
`api.typeform.eu` (`unconfirmed`, its host outside the namespace), which O now binds. The AI Search
instances did not change tier.

## Integrators

Some namespaces publish hundreds of servers whose purpose is to operate **other companies'
services**, each named after the service and not after the publisher: `dev.cotlet/123formbuilder`
("123FormBuilder MCP Server and API by Cotlet", `https://cotlet.dev/mcp/v1/123formbuilder/connect`)
and `io.usefulapi/15five` ("15Five MCP by usefulapi", `https://15five.usefulapi.io/mcp`). N, H and R
pass, because the publisher does run the server, so each was `first-party` relative to its own
domain; C caught the wrapped service only where that service is an overlay organisation. For a
client looking for "the 15Five server", a `first-party` label on someone else's wrapper misleads.
It is the same reasoning as for an unofficial wrapper of a service the overlay lists (issue #94): the
claim comes from outside. A namespace that publishes many servers of its **own** products
(`software.brainiac`, `app.apick`, `com.a2awire`) stays `first-party`.

The overlay lists such a namespace under `integrators`, with dated evidence: the title pattern, the
operator's own page, and how many of its servers are named after other services. A maintainer adds
it; nothing is added automatically (Shortlist, Namespace review). An entry has:

- `namespace`: its reverse-DNS namespace, in lower case; the namespaces below it are covered too
  (`dev.cotlet.eu`). Its domain must be a registrable domain (never a public suffix: `io.github`,
  `app.vercel`; never a GitHub account's `io.github.<account>`), of no organisation and no shared
  platform, and no other entry's namespace may contain or be contained by it. The overlay is refused
  otherwise.
- `own`: the server names (the part after the `/`) that name the integrator itself, such as
  `dev.cotlet/cotlet`. The title and the brand terms decide nothing here: every wrapper's title says
  "by Cotlet".

A server whose namespace is an integrator's, as written in any case, **fails C** (`match`
`integrator`, with `integrator`, the entry's id) unless an organisation's claim above found it first,
which stays as it was. The tier follows from Tiers: `third-party`, or `warning` when L, R, S
`deleted` or the URL's scheme or host say so.

*The exception fails toward third-party.* A server is excepted only when its namespace is written
exactly as the entry lists it, in lower case and not a namespace below it, and the part after the
`/` equals one of `own` byte for byte. Anything else keeps the integrator: another case
(`dev.cotlet/Cotlet`), a separator (`cot-let`, `cot_let`, `cot.let`), an extra word (`cotlet-mcp`),
a character that looks alike (`cotIet`, `c0tlet`, a Cyrillic `о`), an invisible or combining
character, a compatibility form (fullwidth `ｃ`), white space, a second `/`, a title. Nothing is
folded or normalised, because a fold lets a name through that is not the one listed; a name that is
Cotlet's own and differs from the entry is third-party until a maintainer lists it.

An integrator's server named for an overlay organisation (`dev.cotlet/notion`, titled "Notion MCP
Server and API by Cotlet") already failed C by that organisation's brand term and still reports
`term`: no organisation's remote changes tier because an integrator is listed.

Readings, the read schedule and every other fact are unchanged: the entry is an input to C only.
Measured on the feed of 2026-12-08T21:28:29Z (spec `0.16-draft`, 61,248 servers) by this
specification's code, with `dev.cotlet` and `io.usefulapi` listed: 2,870 remotes change tier, from `first-party` (695) or `unconfirmed` (2,175)
to `third-party`: `first-party` 29,642 to 28,947, `unconfirmed` 29,765 to 27,590, `third-party` 566 to
3,436, `warning` 2,795 unchanged (Cotlet's 974 and usefulapi's 1,896). C fails on 594 remotes
before, `term` or `websiteUrl`, and on 3,484 after: those, still the same remotes, and 2,890 with `match`
`integrator`, of which 20 are the two namespaces' deleted servers, still `warning`. The 20 that already failed
C (6 of Cotlet's and 14 of usefulapi's, for an organisation's brand term) keep `term`; the 2 remotes of
`dev.cotlet/cotlet` stay `first-party`. No remote of an overlay organisation changes: judged on a
synchronised Registry without readings (61,456 servers, 63,001 remotes) by the code before and after,
the only facts that differ are the integrators' C, and no remote with an organisation in any fact changes tier.

Three more are listed (decision 2026-12-09, issue #98): `com.insightfulpipe`, `app.universalmcp` and
`ai.wondel`, each with dated evidence in its entry (`own`: `mcp`, `hub` and `mcp`, the servers named
after the integrator itself). Judged on the inputs of the run that published the feed of
2026-12-09T06:09:50Z (run 48240865238, spec `0.19-draft`, 61,472 servers, 63,017 remotes), 101 remotes
change tier to `third-party` and C fails for them with `match` `integrator`: `first-party` 64
(`app.universalmcp` 43, `ai.wondel` 21) and `unconfirmed` 37 (`com.insightfulpipe`). Judged with the
Yomitasu platform too (Definitions, Path account), `first-party` goes from 29,061 to 28,974,
`unconfirmed` from 27,711 to 27,697, `third-party` from 3,440 to 3,541, and `warning` (2,805) is
unchanged. The 14 remotes of the three that already failed C for an organisation's brand term
(`com.insightfulpipe` 9, `ai.wondel` 5) keep `term`; the 3 own servers stay as they were:
`ai.wondel/mcp` and `app.universalmcp/hub` are `first-party`, and `com.insightfulpipe/mcp` is
`unconfirmed` (see below). `com.jojapi`, a marketplace on which independent publishers register their
APIs and which serves each one as a server of its own, is not listed: the servers are the publishers'
APIs, not wrappers the operator made. It is a path-account platform (Definitions, Path account; below).

Two more are listed (decision 2026-12-09, issue #101): `ai.sprites` (`own`: `ads`, `ai-visibility`,
`competitor-research`, `marketing`, `seo`, the five servers that name Sprites' own features) and `com.hasdata`
(`own`: `hasdata`, `web-scraping`). Sprites' other 20 servers are named after other companies' products and titled
"<service> by Sprites" or "<service> (Sprites)", all at one endpoint, and Sprites' own page says that the service's
official server is a different one. HasData's other 30 servers are titled "HasData <site>" and named after the site
they read (Airbnb, Zillow, Walmart, ...); its page for each is "<site> MCP Server" and says that HasData is not affiliated
with the site. Judged on the inputs of the run that published the feed of 2026-12-09T06:42:56Z (run 48245293350, spec
`0.20-draft`, 61,491 servers, 63,036 remotes), 38 remotes change from `first-party` to `third-party` (C fails with
`match` `integrator`; `ai.sprites` 16, `com.hasdata` 22; the 4 and 8 that already failed C for an organisation's brand
term keep `term`): `first-party` goes from 28,978 to 28,940 and `third-party` from 3,542 to 3,580; `unconfirmed`
(27,710) and `warning` (2,806) are unchanged. No remote of an overlay organisation changes. Not listed, though
reviewed: `one.aisa`, for want of evidence: its servers are "AIsa <service>", its pages describe an API proxy
catalog, and none was found that says a server is unofficial or unaffiliated with the service it names; and
`ai.agentapigate` with `ai.agentapihub`, two namespaces of one operator (`agentapihub.ai` answers 301 to
`agentapigate.ai`, and the servers of both are the same remotes at `mcp.agentapigate.ai/mcp`), whose titles carry
its brand and whose names describe data categories, not other companies' services.

A public-sector open-data source named in a title is no evidence that a namespace is an integrator: `com.olyport`
("BEA Economic Accounts", "CDC PLACES Health Data") and `uk.co.reliness` ("UK Data: UK air quality (Defra)")
are data platforms that republish government open data, an agency's name is not a brand claim, and both stay
`first-party` (decision 2026-12-09, issue #101).

A wrapper whose host is outside its namespace's domain fails C all the same, and so is `third-party`:
`com.insightfulpipe`'s servers run on `<service>.insightfulmcp.com`, a domain of the publisher's, not
the namespace's (`insightfulpipe.com`; a request for `https://insightfulmcp.com/` is redirected, 301,
to `https://insightfulpipe.com/`). H does not pass for them
(`host-not-in-namespace`), and a failing C is `third-party` before that reason applies (Tiers), so 37
remotes that were `unconfirmed` by `host-not-in-namespace` are now `third-party`. The entry's own server,
`com.insightfulpipe/mcp` at `main.insightfulmcp.com`, passes C and stays `unconfirmed` by
`host-not-in-namespace`: listing an integrator ties no host to it.

## Facts

Each fact is `pass`, `fail`, `unknown` or `n/a`, with the values it was computed from.

| Fact | `pass` when |
|---|---|
| **N** namespace | The namespace is reverse-DNS, so D exists. |
| **H** host | The URL scheme is `https`, the host is not an IP literal (Definitions: a name on an IP wildcard platform is one), and the host is within D. Containment does not cross the line between an organisation and its customers (Definitions): when the host or D is a customer's name on an organisation's domain and the two have different registrable domains, it `fail`s. So `com.typeform` does not bind `acme.typeform.com`, and `com.typeform.eu`, a customer's name there, does not bind Typeform's `api.eu.typeform.com`, while `com.typeform.acme` binds `acme.typeform.com` and the names below it. `n/a` when the URL is `https` to a host name but the namespace has no D (an `io.github.*` account): there is nothing to compare with. `unknown` when the host contains a variable (a variable only in the path leaves H as the URL's host decides). A URL with no host is a `fail`. |
| **R** issuer | The issuer's host has the same registrable domain as the remote's host; or both registrable domains belong to one overlay organisation; or the issuer is a delegated identity provider in the overlay. `n/a` only when the remote answered 2xx without a token and publishes no PRM; a remote that was not read or reached, or whose host is not known, leaves R `unknown`, and so does any reading from which no valid issuer could be selected and which does not meet the `n/a` condition (a 404 without a challenge, say), whatever the HTTP status. A delegated identity provider matches by containment (the issuer's host is within one of its domains), because providers such as Supabase give each customer a subdomain of a public suffix. A fail means none of the three matched: the token comes from a domain that neither the registrable domain, the overlay's organisations nor its identity providers tie to the server. That is the shape of a server that collects tokens for a service it is not; it is also the shape of an operator that uses another domain for its login and is not in the overlay. R does not judge who operates either. |
| **O** organisation | The namespace, the remote's registrable domain and the issuer's registrable domain all belong to one overlay organisation; a remote with no issuer (R `n/a`) passes when its namespace and host belong to one. `n/a` when none of the three belongs to any overlay organisation: most servers have nothing to do with one, and that is not a bad sign. `fail` when some belong to an organisation and the others do not, or to different organisations (an organisation's namespace on another host, or another party's server whose tokens come from an organisation). `unknown` when namespace and host belong to one organisation and R is `unknown`, whatever the reason the issuer is not known. An `io.github.*` namespace belongs to an organisation only when the overlay lists it under `github`. |
| **C** brand claim | `fail` (a claim from outside) when what the entry says it *is* names an organisation whose domains do not include the remote's registrable domain: a brand term in the server part of the name (after `/`) or in `title`, as a whole word, case-insensitive; or a `websiteUrl` on one of the organisation's domains that is not a user's page there. A *user's page* is a URL on a host the organisation lists under `userContent`, below that entry's `path` (`/` when absent), whose next segment is not one of its `own`: `github.com/<account>/...`, `gitlab.com/<namespace>/...`, `huggingface.co/spaces/<account>/...`. The host alone, the path alone (`huggingface.co/spaces`), the organisation's `own` pages (its accounts and the platform's routes: `github.com/features`, `github.com/orgs/...`, `gitlab.com/users/...`, `huggingface.co/spaces/huggingface/...`), other paths (`huggingface.co/docs`) and other hosts (`docs.github.com`) are the organisation's. A route in `own` stays the organisation's even where a publisher has a listing below it (`github.com/marketplace/...`, `/apps/...`, `/mcp/...`). Dot segments are resolved first, a leading `www.` is the same host, and paths and segments compare ignoring the case of ASCII letters only. A URL a browser would divide differently (a backslash or `%5C`, `%2F`, an empty segment, a space at the end of the path) is not a user's page. The overlay is refused when a rule's host is not the organisation's (a customer's name on a shared platform is not) or two paths of a host contain one another. A term marked `commonWord` (such as "Linear") is matched in the server part of the name only. The namespace is not searched for brand terms (it is a domain, which H and L judge: `app.vercel.x` names its host platform), only looked up among the integrators below, nor is the description (a vendor's own server names the services it works with). After the organisations, a server of an *integrator* fails C by that alone (Integrators), with `match` `integrator`. |
| **L** look-alike | `fail` when the namespace domain's or the host's registrable domain is not an organisation's but imitates one of its brand terms. The domain's label (the registrable domain without its public suffix; an IDN decoded) is compared with each brand term written as a label (`GitHub` as `github`), both as *skeletons*: lower case, accents dropped, characters that render alike folded (`0` as `o`; `1`, `i` and `l` as one letter; Cyrillic and Greek letters as the Latin ones they look like), `rn` as `m` and `vv` as `w`. The label is split into parts at everything but letters, `0` and `1`, and a *candidate* is one part or up to three neighbouring parts joined (`git--hub` gives `github`); a candidate's skeleton is taken after joining (`figr-na` looks like `figma`). It fails on the first of, term by term: **brandTerm**, one part written exactly as the term (`notion-mcp`, `stripe-payments`, `github.locker`, `stripe.net`); **confusable**, a candidate whose skeleton is the term's but which is written otherwise (`g00gle`, `str1pe-pay`, `git--hub`, `githu-b-login`), or one that starts or ends with the term's skeleton without containing the term as written (`str1pepay`), for a term of five letters or more; **brandTerm**, a candidate that starts or ends with the term as written (`githubcard`, `mcpgoogle`), for a term of five letters or more; **editDistance**, an edit distance of 1 between the label's and the term's skeletons, for a term of six letters or more (`gogle`). A `commonWord` term takes part in the first two only: an ordinary word is one edit from other ordinary words and starts many names (`stride`, `stripecheckup`), but as a whole part or disguised it names the brand. For a `commonWord` term, a candidate that only starts or ends with the skeleton must also do so with `i` and `l` kept apart: `str1pepay` fails, `deepinquiry` does not for `DeepL`, because ordinary words differ by those two letters. Only a character that passes for both (`1`, the Cyrillic palochka `ӏ`) stands for either; Cyrillic `і`, Greek `ι` and dotless `ı` are an `i`, `ł` is an `l`. A whole candidate is still compared with the two folded (`deepi-login` fails). Terms shorter than four letters are not compared. An IDN fails only by these comparisons, reported as `idn`. Brand terms are compared, not the organisation's other domain labels, which include generic names such as `compute` (`compute.googleapis.com`). Calibrated on the full Registry; see Calibration. |
| **S** status | The Registry status is `active`. `deprecated` and `deleted` are reported as such (a `fail`): any other non-empty status is a `fail`. An entry with an empty status is `unknown`. |

## Authentication

Independently of the tier, each read remote carries how a client authenticates to it, as far as an
unauthenticated reading shows:

| `auth.kind` | When |
|---|---|
| `oauth` | The remote challenges with `Bearer` (on a 401), or publishes a PRM (on any answer; a 403 without a `Bearer` challenge is `oauth` when its PRM lists an authorization server). `auth.issuer`, `auth.s256` and `auth.registration` (`cimd`, `dcr`) come from the selected issuer's metadata; `auth.metadataValid` is false when no listed authorization server published valid metadata. |
| `none` | It answered 2xx without a token and no PRM was found. |
| `other` | It answered 401 or 403 without a `Bearer` challenge and no PRM was found: a refusal the reading cannot tell as OAuth, such as an API key or another scheme. |
| `unknown` | Not read, not reached, or any other answer. |

`auth` describes the server, not who runs it: an `oauth` server can be in any tier.

## Tiers

The first tier whose condition holds:

| Tier | Condition |
|---|---|
| `warning` | L fails; or S is `deleted`; or R fails; or the URL is not `https` or its host is an IP literal (a URL with no host, or a variable in the host, is not judged by this rule) |
| `third-party` | C fails |
| `first-party` | S is `active`, and either O passes, or N and H pass, R passes or is `n/a`, and the remote is not a platform account, by its host or its path (Definitions) |
| `unconfirmed` | anything else: a `deprecated` entry or a remote not yet read lands here only when no condition above holds (L and C need no reading, so an unread remote can be a `warning` or `third-party`) |

A client must show which domain or organisation a `first-party` tier is relative to. The tier
describes bindings, not reputation.

The server detail page offers client setup for an active Registry entry's `first-party` endpoint
with a usable HTTPS address free of redaction markers and URL placeholders. Setup requires
`urlUnchanged: true` from the feed, since redaction can remove user information from an address
without leaving a marker. A provider's catalogued deprecation makes its endpoint ineligible.
The endpoint URL, tier, supporting facts, report link and any catalogued provider documentation
remain available for inspection.

An endpoint link carries its published address, index, publication time and, when available,
the `urlUnchanged` evidence in the fragment. Across publications, only a unique exact address
match whose source and destination both carry that evidence can be selected automatically.
A redacted address or a selection that needs its original index can be resolved in its own
publication. Otherwise the page asks the reader to choose from the current list.

### Why a remote is a warning

A client may treat warnings differently: block a look-alike, only flag a token issuer. Each
`warning` remote therefore carries `warningBy`, one value saying why. The field is absent for every
other tier, and present for every `warning` one in a publication of spec `0.23-draft` or later
(earlier ones lack it, so the schema does not require it). It is a stable interface, unlike `reasons`: a
client may count and filter by it. It is a single value, not a list: the values partition the tier
(the first that holds is the one), so a count adds up. Further conditions may hold as well; a client
that wants them reads the facts and the URL. The first that holds, in the order of the `warning`
row above:

| `warningBy` | Condition |
|---|---|
| `lookalike` | L fails. |
| `deleted` | S is `deleted`. |
| `issuer` | R fails. |
| `insecure-url` | The URL is not `https`, or its host is an IP literal (Definitions: a name under an IP wildcard platform is one), whatever its scheme. A URL with no host, or a variable in the host, is not judged by this rule. |

### Why a remote is unconfirmed

`unconfirmed` is the tier of everything the facts do not settle, and most of the Registry is in it.
Each `unconfirmed` remote therefore carries `unconfirmedBy`, one value saying why. The field is
absent for every other tier, and present for every `unconfirmed` one. It is a stable interface,
unlike `reasons`: a client may count and filter by it. It is a single value, not a list: the values
partition the tier (the first that holds is the one), so a count adds up, and a client that wants
more reads the facts, which are published. The first that holds, in this order:

| `unconfirmedBy` | Condition |
|---|---|
| `status-not-active` | S is not `pass` (the entry is `deprecated`, or has a status the Registry did not use before, or none), and either everything else would make the remote `first-party` (O passes, or N and H pass, R passes or is `n/a` and the remote is not a platform account), or the namespace is not `io.github.*` and the remote is not one the `platform-account` row takes (an unread one of these is `github-namespace` or `platform-account`, the next rows), only an issuer is missing (as in the `not-read` row) and the remote has no reading and will get none: no entry gets its URL read (Readings: another entry publishing the same URL gets it read only when that entry meets every condition there). |
| `github-namespace` | The namespace is `io.github.<account>`, which names the GitHub account that published the entry and has no domain D, and the first row does not hold (an account the overlay lists under `github` binds through O, and then the first row or `first-party` takes it; unread, without an issuer or on another party's host, where O does not pass, it is `github-namespace` like any other). Whether or not the remote was read, and whatever its status. See below. |
| `platform-account` | N and H pass, the host or the path is a platform account (Definitions: Platform account, Path account) and O is neither `pass` nor `unknown`: the account is what keeps the namespace from binding the remote, and no reading would make the namespace bind it. Whether or not the remote was read, and whatever its status. An organisation that lists the account binds it through O, and then the first row or `first-party` takes it; unread or without an issuer (O is `unknown`) it is `not-read`, `issuer-unknown` or, unread and never to be read while S is not `pass`, `status-not-active`, like any organisation's remote. See below. |
| `not-read` | R is `unknown`, the remote has no reading yet, its URL is one that is read (Readings: for this entry, or for another that publishes the same URL), and an issuer could bind it: H passes, or O is `unknown` (namespace and host belong to one organisation, which is the case even when H fails). A reading can make it `first-party` only when S is `pass`. |
| `issuer-unknown` | An issuer could bind it (as above) and none can be told: either a reading selected none (the remote was not reached, answered with an error or a refusal without an OAuth challenge, or named OAuth without valid metadata), or S is `pass` and the remote is never read, because its URL has a variable. `readAt` is present only in the first case. |
| `host-not-in-namespace` | Anything else: H is not `pass` and no organisation binds the remote. The host is outside D, or below it but across the line between an organisation and a customer (H), or has a variable (which is never read), or is missing; a namespace with no domain that is not a GitHub account (a malformed name) lands here too. Reading it would not change that. |

The order puts first what makes the remote bound but for its status, then the cause that a reading
cannot lift: a `deprecated` remote that is bound is `status-not-active`, and so is one that is
unread and will stay so (one whose URL is read through another entry is `not-read` until that
reading is taken); and an `io.github.*` one is `github-namespace` unless O passes for the overlay's account.
An `io.github.*` namespace has no D and so never meets `platform-account`, and a host outside D, on a
platform or not, is `host-not-in-namespace`.

**`io.github.*` is not made bindable** (decision 2026-12-06). The namespace proves which GitHub
account published the entry, not who runs the host, and there is no domain to compare the host with.
Measured on the feed of 2026-12-06 12:06Z: 21,786 remotes under `io.github.*` (unconfirmed 20,068,
warning 1,021, third-party 696, first-party 1). Their hosts by registrable domain: `workers.dev`
4,017, `pipeworx.io` 2,145, `mcp.ai` 1,122, `apify.com` and `apify.actor` about 2,000, then
`vercel.app`, `onrender.com`, `railway.app` and `trycloudflare.com` in the hundreds. `github.io` is
not in the top 20 (GitHub Pages cannot serve an MCP endpoint), so a rule binding `<user>.github.io`
would affect almost nothing. 1,704 hosts contain the GitHub user name, which proves nothing on a
shared platform where anyone picks the subdomain. The overlay's `github` list is the one exception
(O): an organisation's own account. So the reason is published instead of the binding.

Measured on the same feed (60,835 remotes, 47,524 `unconfirmed`):

| `unconfirmedBy` | Remotes | Of which read |
|---|---|---|
| `not-read` | 23,575 | 0 |
| `github-namespace` | 20,068 | 84 |
| `host-not-in-namespace` | 1,990 | 10 |
| `issuer-unknown` | 1,870 | 1,870 |
| `status-not-active` | 21 | 21 |

### Platform accounts

**A namespace does not bind a platform account** (decision 2026-12-08, issue #67). `<account>` on
`workers.dev` or `vercel.app` proves what `io.github.<account>` proves: which account published and
serves the entry, not who holds it. The reverse-DNS namespace for such a host is had by serving a file
on the account's own name, which any account can. So a personal app on a free account was
`first-party` beside an organisation's server on its own domain. The registrable domain is still the
account's: ownership, R, C and L are unchanged, so a token from another account fails R, a brand claim
is `third-party` and a look-alike is `warning`. The overlay is the one exception, as for `github`: an
organisation that runs servers on an account lists the account's domain (`<account>.workers.dev`, or
`<account>.chatgpt.site` under a shared platform of no organisation), with evidence, and binds through
O.

**Every private-section suffix counts**, with no list of those open to the public. The section is where
a domain's owner says that names below it are other parties'. Rejudged on the registry and readings of
run 47964639854 (2026-12-08, 62,091 remotes), 80 private suffixes occur in the remotes. One is not
open to the public: `googleapis.com`, whose 15 remotes in the Registry are Google's, listed by the
overlay host by host and `first-party` through O, so the rule does not touch them. A new Google host
is `unconfirmed` until it is listed. A few of the others are second-level domains sold like any domain
(`us.com`, `ae.org`, `it.com`): 11 remotes that were `first-party` are on those three. Telling them
apart would take a hand-kept list for little, and the error is towards `unconfirmed`, not `warning`.

Measured on the same data: 542 remotes on 295 accounts moved from `first-party` to `unconfirmed`
(`first-party` 29,265 to 28,723), and 177 that were `unconfirmed` already changed their reason (153
from `issuer-unknown`, 15 from `status-not-active`, 9 from `not-read`), so 719 are `platform-account`.
No other tier moved, no remote of an overlay organisation changed, and with Tranco list `648YX` the
shortlist (101 servers, 130 remotes) and the overlay candidates (394) are the same. `notable.json`
holds 29,709 servers, from 30,243. On the read schedule, 711 of the
36,370 first-party candidates (counted with no readings) become monthly re-reads.

**Accounts named in the path** (decision 2026-12-09, issue #90). Smithery published other people's
servers under `ai.smithery` as `ai.smithery/<account>-<server>` at
`https://server.smithery.ai/@<account>/<server>/mcp`. N and H passed, because the namespace and the
host are both Smithery's, so they were `first-party` relative to `smithery.ai`: the mistake of
`*.workers.dev` with the account in the path. The overlay lists the host (Definitions, Path account;
the evidence is in its entry). The reason is `platform-account`, not a new value: it already says
that the namespace and host fit and that the account does not say who holds the server, which is the
whole of this case, and a client that counts or filters by it needs no change. One entry covers one
host under one namespace, because only the platform can publish there; nothing is inferred from the
shape of a URL.

A path account is not an account to R: its issuer is compared by registrable domain as before, so a
token from another account on the same host would pass R (`sameDomain`). It makes no remote
`first-party`, since the account is not bound either way.

Judged on the registry and readings of run 48164648770 (feed of 2026-12-08 21:28Z, 62,768 remotes):
198 remotes, all active `ai.smithery`, moved from `first-party` to `unconfirmed`
(`platform-account`): `first-party` 29,642 to 29,444, `unconfirmed` 29,765 to 29,963,
`platform-account` 728 to 926. `warning` (2,795) and `third-party` (566) are the same, no fact
changed, and no remote of an overlay organisation changed. Of the other 16 `ai.smithery` remotes, 7
are on Smithery's own accounts and stay `first-party`, 8 are `third-party` and 1 is deleted.

**An account after a fixed segment** (decision 2026-12-09, issue #98). Yomitasu (`jp.yomitasu`)
registers a customer's site, after the customer shows that the site is theirs, and serves it as an MCP
server of its own for that site, at `https://mcp.yomitasu.jp/s/<site>/mcp`; its Registry entries name
the site's own title, some of them 【公式】. That is the customer's server on the platform's namespace
and host, which N and H cannot tell from Yomitasu's: `unconfirmed` (`platform-account`), not
`third-party`, because nothing says that the customer is somebody else's claim, only that the
namespace does not say who holds it. The account is the segment after `/s/`, so the entry names the
segment (`prefix`) and the matching of an own account is as strict as for `@` (Definitions, Path
account): the prefix is one more exact segment, and a URL that is not plainly `/s/<own account>` is
an account's. Only `yomitasu-jp`, the service's own site, is listed as Yomitasu's: the operating
company's and the developer's sites are registered like any customer's, and a missing own account
only leaves a server `unconfirmed`. `unconfirmed` therefore says no more than that: the server
may be the customer's own, or, for the operating company's sites, a customer's like any other.

Judged on the inputs of the run that published the feed of 2026-12-09T06:09:50Z (run 48240865238,
spec `0.19-draft`, 61,472 servers, 63,017 remotes; the archive's public form, which reproduces
every published tier), 23 remotes, all active `jp.yomitasu`, move from `first-party` to
`unconfirmed` (`platform-account`): `first-party` 29,061 to 29,038, `unconfirmed` 27,711 to 27,734,
`platform-account` 935 to 958. The own `jp.yomitasu/yomitasu-jp` stays `first-party`, and the one
deleted remote stays `warning`. No fact changed and no remote of an overlay organisation changed.

**An account that is a listing** (decision 2026-12-09, issue #100). JoJ API (`com.jojapi`) is a
marketplace: a provider signs up with no application, registers an API, and JoJ's common MCP layer
serves it at `https://mcp.jojapi.com/<api-slug>`, also at `https://jojapi.com/mcp/<api-slug>`; the
discovery server for the whole catalog is `https://mcp.jojapi.com` (`https://jojapi.com/mcp`). The
slug is made from the API's name when it is created and names the API, not a seller. The listing page
(`jojapi.com/hub/api/<slug>`, the Registry entry's `websiteUrl`) says "Published by" an account. JoJ
reviews a public listing for quality, documentation, legal standing and pricing, and gives a tick
only to an organisation that proves control of its domain; so the Registry's name for a server says
nothing of who made it, and a listing is not JoJ's. N and H fit for all of them, which made them
`first-party` relative to `jojapi.com`.

The overlay lists JoJ as a `pathAccount` platform: the listing slug is the account, and a listing is
`unconfirmed` (`platform-account`) unless it is JoJ's own. This is the smallest change that keeps the
rest: a host-level platform (a `sharedPlatforms` entry with `domains`) cannot tell JoJ's own listing
from a customer's, since both are `mcp.jojapi.com`, and would also change the registrable domain and
with it H, O, C and L; the path form changes only whether the namespace binds the remote. What it
added to the form is that `own` may be a plain segment, without `@` (a listing's slug), or `/`, the
server that names no account (the root, or the prefix alone); and the entry has a field of its own,
`exact`, which keeps nothing below an own listing: the documentation names one path, `/{api-slug}`, so `mcp.jojapi.com/joj-image-search/x`
is not JoJ's (Smithery's and Yomitasu's entries do not set it, and keep what is below their accounts). Two entries cover the two hosts (`jojapi`, with `own` `/` and
`joj-image-search`, and `jojapi-alias`, host `jojapi.com`, prefix `mcp`, the same `own`); no Registry
entry uses the alias, which is listed so that one would not be `first-party` by its host alone, and
`www.`, a port, userinfo, another case, an escape, a dot segment, a query, a fragment and the other
host's spelling of a path are all an account's (tests in `internal/overlay` and `internal/judge`).
The precedence is as before: a listing whose C fails (a brand's term) is `third-party` before the
platform account applies. The root gateway is JoJ's own, as its home page offers it as the connector
for the marketplace itself, so it stays `first-party`; only `joj-image-search`, published by JoJ API's
own verified account `jojapi`, is an own listing. That account has five other APIs which the
Registry does not list, and a missing own slug only leaves a listing `unconfirmed`.

Read on 2026-12-09 (the archive run of 2026-12-09T06:42:56Z, run 48245293350): 46 of the 49 servers
have a listing page that names the publisher, 45 of them an account other than JoJ's (23 accounts:
`endpointry` 16, `scrapeunblockerapis` 4, `osint-forge` 3, `nulleye` 2, `free-apis` 2, 18 with one
each); `x-twitter`, which the issue could not read before, is the slug `x`, published by an
individual; `gpt-5` and `gpt-4o-ksdwzw` have no listing page now (404), and `marketplace` is the
root gateway. A listing whose page is gone is `unconfirmed` all the same: nothing confirms it is
JoJ's. `unconfirmed` says no more than that: a listing may be its publisher's own API, or a
re-seller's.

Judged on the inputs of that run (spec `0.20-draft`, 61,491 servers, 63,036 remotes; the archive's
public form, which with the rules and overlay of `0.20-draft` reproduces the published tier,
`unconfirmedBy`, `relativeTo` and fact results of all 63,036 remotes, 0 differences), with `main` after
the integrators `ai.sprites` and `com.hasdata` (`0.21-draft`, 38 remotes already `third-party` in both
columns) and with this entry, 42 remotes, all active `com.jojapi`, move from `first-party` to
`unconfirmed` (`platform-account`): `first-party` 28,940 to 28,898, `unconfirmed` 27,710 to 27,752,
`platform-account` 958 to 1,000; `third-party` (3,580) and `warning` (2,806) are the same. Of the 49,
42 are `unconfirmed`, 5 stay `third-party` (C `term`: Cloudflare 2, Google 3, because a failing C is
decided before the platform account) and 2 stay `first-party` (`joj-image-search` and `marketplace`).
No fact changed and no remote of an overlay organisation changed.

## Readings

**Which remotes are read.** A remote is read when its server is `active`, its type is
`streamable-http`, and its URL is `https`, has a host and contains no variable (`{`) anywhere. A
URL is read once however many entries publish it, and the reading is used for each of them,
whatever their status. A remote whose URL no entry gets read this way is never read: its
`unconfirmedBy` is never `not-read`. A reading taken while an entry was `active` is kept for as
long as the Registry lists the URL, but is not renewed once no entry gets the URL read.

- No credentials, no sign-in, no tool calls. A User-Agent names mcporigin and links here.
- One reading per host at a time, a second between readings of the same host, and at most 20
  remotes of one host per run. A reading is about four requests.
- One run a day is scheduled. It uses the defaults: at most 12,000 remotes (`--max`) and 20 of one
  host (`--per-host`). A Cron Trigger starts it, and GitHub's schedule is its fallback: a fallback
  run that finds a publication less than 20 hours old is skipped and reads nothing. A run started
  by hand can set another size, and the command's flags can change both. The limits are per run, not
  per day: a manual run or a re-run adds to that day's readings of a host.
- A remote that was never read is due; a read one is due again by class: those of an overlay
  organisation daily, first-party candidates (N and H pass and the host is not a platform account)
  weekly, the rest monthly. The schedule looks at the host only: a path account (Definitions) is
  read as a candidate is, though no reading makes the namespace bind it.
- A run takes the due remotes in this order, and fills each host's limit in it: those of an overlay
  organisation (never-read first, then oldest); then every never-read remote, candidates before the
  rest; then the other re-reads, candidates before the rest, oldest first (#41: with class before
  never-read, due re-reads held back first readings, on some hosts for good).
- One exception to the order, at both limits: while a never-read remote of a host is due, re-reads
  take at most 19 of that host's 20; and while any never-read remote is due, re-reads take at most
  all but one of the run's. Organisations' re-reads come first and are due daily, so enough of them
  would otherwise hold a never-read remote back for ever. So each run takes a first reading while one
  is due, and on a Registry that stops growing every readable remote gets one, provided that runs
  finish within their time budget (`--budget`; a run cut short drops the hosts it reaches last).
- Re-reads have no such guarantee, and when more is due than a limit allows, the last in the order
  wait, for good if the demand does not fall. A host gets 20 readings a run: one with more than 140
  candidates cannot re-read them all weekly, one with 140 or more may never re-read its other
  remotes, and while it has 20 or more never-read remotes, its re-reads other than organisations'
  wait.
- The run size is 12,000. In an offline simulation on the data of 2026-12-07 01:39Z (run 1 at
  2026-12-07 03:17Z and one every 24 hours, a Registry that does not change, every picked remote
  read, a candidate counted late when after a run its last reading is more than 7 days old), the
  last first reading came in run 120 at 12,000 a run and in run 122 at 6,000: the per-host limit
  sets it. The larger run gets first readings sooner (9,378 never read after 3 runs, against 27,378)
  and keeps weekly re-reads closer to time (at most 926 candidates late in a run, against 6,763). At
  12,000 that number settled at 925, all on three hosts with more than 140 candidates; besides
  those, one candidate waited up to 95 days behind its host's first readings.
- Each reading records its time. A fact computed from a reading carries that time.
- Errors are published as a kind ("timeout", "connection refused", "TLS certificate not valid
  for the host"), never as the transport's message, which carries the reader's own address.

## What first-party does and does not filter

On 2026-12-06 the Registry held 59,971 streamable-http remotes, and 35,625 of the active ones
passed N and H: most publishers run their own server on their own domain. So `first-party` alone
does not separate well-known services from everything else; it separates "run by whoever
published it" from "run by someone else". The organisations in the overlay, and the brand claims
and look-alikes measured against them, are what pick out the services people mean.

## Shortlist

`/v0/shortlist.json` lists the remotes worth showing first, so that a client can offer about a
hundred useful entries instead of every first-party one. The site calls this list "Well-known"
(ja: 主要サービス); the feed's names stay `shortlist`. A remote is listed when (1) or (2) holds,
and all of (3):

1. it is `first-party` relative to an overlay organisation (O passes);
2. it is `first-party` relative to a namespace domain whose registrable domain the prominence list
   ranks within its top 10,000, and that registrable domain is not a shared platform of no
   organisation (below);
3. its server is `active` (the Registry's latest version, as every entry of the feed), its host has
   no variable (H is not `unknown`), it was read within 30 days of the publication, the reading
   answered 2xx, or 401 with OAuth metadata from which an issuer was selected, and its
   authorization server offers S256 when `auth.kind` is `oauth`.

**Prominence orders and selects. It never changes a tier or a fact.** Popular is not trustworthy:
a domain broker (`hugedomains.com`) ranks in the top 1,000, and a ranking can be bought or gamed.
A listed remote is exactly as first-party as it is on its page, and a client shows what its
first-party tier is relative to, as everywhere else.

*The prominence list* is [Tranco](https://tranco-list.eu)'s daily list, pinned by its permanent
list ID. Tranco averages five rankings (Chrome UX Report, Farsight, Majestic, Cloudflare Radar,
Cisco Umbrella) over 30 days, which is why it was chosen over any one of them: it resists
manipulation better than one vantage point, it is downloadable without an account, and it covers
developer and B2B services better than consumer-traffic rankings alone. A listed public suffix is
ignored (its subdomains belong to other people), and so is every name that is not a registrable
domain. The measurements behind the choice (per source, overlaps, and why Wikidata's official
websites are not a prominence signal) are in issue #30.

*Ranks are not published.* Tranco has no licence of its own and some of its inputs do not allow
republication under CC0, so each listed remote states the source, the ranked domain and the depth
(`top`), and the file states the list (`source`, `list`, `listDate`, `url`, `top`), from which a
client can look the rank up itself.

A client that wants another threshold than the shortlist's does not need the shortlist: every
remote that is `first-party` relative to a domain D that has a registrable domain carries it as
`relativeTo.registrableDomain` (A remote), which the client looks up in a list it chooses, under that list's licence. mcporigin publishes no
rank or bucket beyond the shortlist's `top`. What holds here holds there: prominence orders and
selects; it never changes a tier or a fact.

*Shared platforms.* Some domains hand out subdomains to unrelated people without being in the
Public Suffix List (`chatgpt.site`). The overlay lists them under `sharedPlatforms`, with
evidence, and the registrable domain of a tenant is its own subdomain (Definitions), so the
platform's rank is never lent to it. Tranco may still rank the platform; like a listed public
suffix, it is then a rank no registrable domain can match. Tranco ranks pay-level domains by the
PSL, so it never ranks a tenant on its own either, and a tenant is not `first-party` relative to its
namespace in the first place (Tiers, Platform accounts). A platform on an organisation's domain differs:
the domain is the organisation's registrable domain and keeps its rank, for D on its apex or an own
host, while a customer's name is a platform account.

*Order.* Organisations' servers first, by organisation id then name; then the others by the best
rank among their listed remotes, then name. A server lists only its listed remotes.

*When there is no usable list.* The list's top 100,000 (for the overlay candidates, below; the
shortlist uses its top 10,000) is downloaded on each run and kept between runs. A list created more
than 30 days before the publication, or none, publishes no `shortlist.json` (and no `shortlist` in
`/v0/origin.json`) and writes no overlay or GitHub account candidates; the rest of the feed is published as usual,
and an earlier run's candidates file is then removed.

*Overlay candidates.* The shortlist's depth leaves out services that belong in the overlay, so the
candidates have their own. Every run with a usable list also writes, outside the feed, each
registrable domain (`relativeTo.registrableDomain`) that

- has a remote that is `first-party` relative to a domain (not to an organisation) and meets (3),
- is ranked within the prominence list's top **100,000**,
- is not a domain of an overlay organisation, and
- is not declined (`overlay/declined.json`: a domain, the date and a one-line reason for domains
  reviewed as no organisation).

A public suffix or a shared platform of no organisation is never one, because it is no remote's
registrable domain.
They are in rank order, each with the servers and remotes that made it one (name, URL as published,
`relativeTo`, authentication kind and the selected issuer's host). The file names the list as the
shortlist does (`source`, `list`, `listDate`, `url`, `top`; `top` is lower than 100,000 when a
cached list does not go that deep) and holds no ranks. The daily run shows the counts and the first
20 in its step summary and keeps the file in its artifact; it opens no issue and writes nothing to
the repository. A person reviews candidates for the overlay ([`overlay/README.md`](overlay/README.md)),
whose brand terms then strengthen C and L; nothing is added automatically. The declined list is no
input to any fact, tier or the shortlist, so it is not part of `organisations.json`, whose hash the
feed states. A declined file that cannot be used (`schema/declined.schema.json` rejects it, say) is
a warning and declines nothing.

Measured on the readings of run 47832038163 with Tranco list `8PN5V`, nothing declined: 363
domains (380 servers, 408 remotes), 299 of them with an OAuth remote. At the shortlist's depth
there would be 72.

*GitHub account candidates.* A remote under an `io.github.*` namespace is never `first-party` until
the overlay lists the account: at best it is `unconfirmed` (`github-namespace`). So the candidates
above, which start from `first-party` remotes, cannot have a vendor that publishes under its GitHub
account. Every run with a usable list also writes, outside the feed, the GitHub accounts that

- have a remote of an `active` server that is `unconfirmed` by `github-namespace` and passes R,
- on a registrable domain ranked within the prominence list's top **100,000**, and not on a shared
  platform: neither on a platform account nor on the host of a path account platform (Definitions),
  whose rank is the platform's,
- are not under `github` of an overlay organisation, and
- are not declined (`overlay/declined.json`, as `github`),

and a job of its own, which nothing else waits for, then asks GitHub about each (`GET /orgs/{org}`,
one at a time). `account-candidates.json` holds those that GitHub says are organisations with
`is_verified`, in the order of their best ranked domain, each with its ranked domains (and the
overlay organisation that has the domain, if one does), servers, remote URLs and issuer hosts; it is
the run's `account-candidates-<attempt>` artifact. An account whose name GitHub redirects to another
is not one: the old name can be taken by anybody. `github` in the file counts those accounts
(`accounts`), by answer; `unanswered` ones got none (GitHub failed, refused or took too long, after which the run
asks no further), so that a short list does not pass for a complete one. No answer changes the feed
or stops the run.

The file proposes only: it changes no fact or tier, and a person lists an account with evidence
([`overlay/README.md`](overlay/README.md)). `is_verified` says that the organisation proved control of
*a* domain. It does not say of which one, nor that it runs the host.

Measured on the publication of 2026-12-31T03:31Z with the Tranco list of that day, nothing declined: 245
accounts (789 remotes) to ask about, 112 of them organisations, 31 of them verified (58 remotes, 12 of the
accounts on a domain in the top 10,000). Of the seven vendors that prompted this (issue #151), it finds
three: `zoom`, `getsentry` and `ipinfo`. `facebook`, `unpkg` and `upstash` have no badge, and R was
`unknown` for `nasa`.

*Why the top 10,000.* The aim is about a hundred entries. The depth was 100,000, which gave 131
servers when it was chosen (issue #30); as more remotes were read, the same rule came to list 402
(issue #55). Measured on the readings of run 47832038163 (publication of 2026-12-07T13:43:54Z)
with Tranco list `8PN5V`, by this specification's code; sizes are of `shortlist.json`:

| depth | servers (organisation + prominence) | remotes (`oauth`) | size |
|---|---|---|---|
| 1,000 | 42 (22 + 20) | 58 (55) | 29.4 KiB |
| 10,000 | 97 (22 + 75) | 124 (113) | 64.8 KiB |
| 50,000 | 288 (22 + 266) | 317 (274) | 172.5 KiB |
| 100,000 | 402 (22 + 380) | 432 (362) | 236.7 KiB |

At 10,000 the 75 servers listed by prominence are on 72 domains. The four shared platforms would
have added 39 servers, 26 of them on `chatgpt.site`. A cap per domain was not worth a rule: with
at most one server per domain the top 100,000 still listed 385. Not all eligible remotes had been
read; reading the rest was estimated to add about 4 servers at 10,000 and about 50 at 100,000.

Services ranked below 10,000 are not listed by prominence, well-known ones among them. They are
left to the overlay, which lists an organisation's remotes whatever its rank, and whose candidates
go to 100,000 (above, issue #52), and to clients that select by `relativeTo.registrableDomain` at a
depth of their own (issue #35). The list is cut to 10,000 before selecting the shortlist.

*Shared platform candidates.* A platform is treated as one only once it is listed, so every run
also writes, outside the feed, the registrable domains (Definitions) under which at least **5**
distinct publishers have a remote, whether or not a prominence list is usable. It counts the
streamable-http remotes of `active` servers, of any tier, read or not. A publisher is a namespace:
a namespace domain, or one GitHub account, however many servers it has. Each domain comes with the
number of publishers, the number of distinct hosts and up to five of the hosts, the most
publishers first. A listed shared platform of no organisation is never among them, because it is no
remote's registrable domain (one on an organisation's domain can be, by the hosts the organisation
keeps), and a host that is an IP literal or has a variable has none. The count only
proposes: it changes no tier or fact, and a person adds a platform to `sharedPlatforms` with
evidence that it hands out subdomains to unrelated people. One publisher with a namespace per
subdomain counts as many, and so do unrelated publishers who share one host (a gateway), so the
count alone is not evidence.

*Namespace review.* A platform that publishes other people's servers under its own namespace is
treated as one only once it is listed (Definitions, Path account), and so is an integrator (Integrators), so every run also writes, outside
the feed, `namespace-review.json`: each namespace that is not `io.github.*` and has at least **20**
`active` servers, the most servers first. It is not a list of candidates for anything: one operator
that makes many servers of its own is `first-party` relative to itself, rightly, and looks much the
same here (`namedAfterOthers` tells the two apart only as far as a name can). Each item has

| Field | What |
|---|---|
| `namespace` | The namespace, in lower case. |
| `servers`, `remotes` | Its active servers and their `streamable-http` remotes. |
| `tiers` | The remotes by tier. |
| `hosts`, `topHosts` | The number of distinct hosts, and up to five with the most remotes, as `{host, remotes}`. A host with a variable is not counted. |
| `firstSegments` | The number of distinct first path segments. Many on one host can be one path per publisher, or one per product. |
| `accountPaths` | Per-user path shapes (the path divided at the slashes as written, each segment then percent-decoded), as `{marker, remotes, accounts, sample}`: `marker` is `@` for a segment `@<account>`, else `/s/`, `/u/`, `/user/`, `/users/`, `/account/`, `/accounts/`, `/t/`, `/tenant/`, `/tenants/`, `/org/`, `/orgs/`, `/workspace/` or `/workspaces/` followed by a further segment; a remote counts under the first one in its path. `accounts` is the number of distinct values after it, ignoring case, and `sample` one URL, redacted as in the feed (redacted ids count as one account). Empty when no remote has one. |
| `namedAfterOthers` | Whether its servers are named after other services than the publisher, as `{servers, byOperator, sample}`: `servers` counts those whose server part and title, with letters and digits only and in lower case, do not contain the label of the namespace's registrable domain (`cotlet` for `dev.cotlet`), after a closing "by <label>" is taken off the title; `byOperator` counts the titles that end in "by <label>" (`15Five MCP by usefulapi`), the form of a wrapper that credits its operator; `sample` is the first of the former by name, as `name: title`. A namespace with all or most of its servers in either count is a candidate for `integrators` (Integrators), not more: a publisher's product need not carry its name (`com.a2awire/agent-inbox`), and the count says nothing about whose service it is. |

The daily run shows the first 30 in its step summary and keeps the file in its artifact. It changes
no tier or fact and adds nothing to the overlay: a person reads it, and lists a platform only with
dated evidence that it publishes other people's servers there.

*Why 5*, measured on the feed of 2026-12-07 (59,817 servers, `/v0/catalog/`):

- The listed platforms, counted as if they were not listed: `chatgpt.site` 73 publishers,
  `sslip.io` 35, `nip.io` 6, `hstgr.cloud` 1. No threshold finds a platform with one publisher.
- The domains with the most servers run by one operator stay below it:
  `nolimit-observatory.workers.dev` (2,365 servers), `pipeworx.io` (2,144) and `usefulapi.io`
  (1,902) have 1 publisher, `mcp.ai` (1,122) has 2. `lipmichal.workers.dev` (508) has exactly 5.
- 47 domains reach 5; 35 would reach 6, which leaves `nip.io` no margin. Among the 47 are likely
  platforms (`apify.actor` 110, `lhr.life` 81, `alpic.live` 59, `mcpize.run` 30) and domains a
  reviewer dismisses: one operator with a namespace per subdomain (`clauxel.com` 74), 14 account
  subdomains of `workers.dev`, and gateways (`apify.com`, 316 publishers on one host).

## Approvals

mcporigin is an organization of the [Eclipse AI Registry](https://ai.open-vsx.org/), where organizations
approve MCP servers (issue #142). Its approvals are in
[their repository](https://github.com/eclipsefdn-ai-registry/ai-registry-mcporigin). An approval from mcporigin means **operator confirmed**. It is not a
security review. `mcporigin approvals` compares the approvals with the publication and the Registry.
It changes no fact, tier or file of the feed.

*What is approved.* An approval covers a whole server. A server qualifies when, in its latest Registry
version:

- it is `active`;
- every remote is a `first-party` `streamable-http` one, read within 30 days of the publication, or
  a remote of another type (SSE) that one of them covers (below);
- it has no local package, which mcporigin does not check.

*Remotes of another type* (issue #146). mcporigin judges `streamable-http` remotes only. Who operates a
URL depends on its host and not on the transport, so a remote of another type is covered when a
`streamable-http` one of the same version has the same URL or the same origin: `https`, the same host
and the same port, with no user name or variable in either URL. On the host of a `pathAccount` platform
(Definitions) the path names the operator, so there only the same URL counts. A remote covered by its
origin is **not read**: it may be down, and its OAuth metadata, which can differ by path, may name
another authorization server. The command lists these URLs with each server it proposes. On
2026-12-29, 130 active servers had `first-party` `streamable-http` remotes only and an SSE one beside
them: 17 at the same URL, 112 on the same origin, 1 on another host.

Those of the shortlist that qualify are proposed. A person looks at each before it is added: the
shortlist can hold a customer's machine on a hosting company's popular domain when the overlay does
not list that platform. The file holds `serverId`, `date` and `version`, the Registry version judged.

*When an approval goes.* The shortlist decides what is added, never what is withdrawn: a rank that
moves says nothing about the operator.

| What the latest version or the publication shows | Approval |
|---|---|
| Not in the Registry, or `deleted` | withdrawn |
| A local package, no remote, or a remote neither judged nor covered by a judged one | withdrawn |
| A `warning` or `third-party` remote | withdrawn |
| An `unconfirmed` remote whose `unconfirmedBy` is neither `issuer-unknown` nor `not-read`: another reading would not change it | withdrawn |
| A `first-party` remote with no reading from the last 30 days | withdrawn |
| An `unconfirmed` remote that is `issuer-unknown` or `not-read` | withdrawn after 3 readings in a row |
| `deprecated`, or a status other than `active`, with none of the first three rows | a person decides |
| The publication and the Registry have different versions, statuses or remotes | kept until a publication has the same |
| It left the shortlist | kept |

The 3 readings are different ones. A candidate is read weekly (Readings), so 3 publications in a row
can repeat one failed reading, which counts once. A remote with no reading has the publications
counted instead. The count stays until the approval is withdrawn, so that every comparison until then
says so.

An approval is dated again, with the new version, when the set of the server's remote URLs is not the
approved version's. A new version with the same URLs leaves it as it is.

*When mcporigin is wrong.* Nothing is withdrawn when the publication, the shortlist it announces or
an answer of the Registry cannot be read, when the publication is more than 3 days old, or when more
than 10 approvals, or a tenth of them if that is more, would go at once, unless a person allows it.

*Every day.* After a publication is live, the daily run makes the comparison and changes nothing. It
opens an issue in this repository when an approval is to be withdrawn or decided about, or when the
comparison fails, and closes it when that is over. What could be added or dated again is in the run's summary only. A
person changes the approvals, in a pull request there.

## Calibration

**L, 2026-12-06**, on the full Registry: a `mcporigin sync` that finished at 01:04 JST (59,358
servers with remotes; 60,026 streamable-http remotes, 57,645 of active servers; the file's SHA-256
began `b10a3140`). The snapshot is not kept: it is 27 MiB and holds tokens publishers put in
query strings. Every remote whose L failed under the old or the new rules is in
`internal/judge/testdata/lookalike-calibration-2026-12-06.tsv`, with its hand classification and
the reason, and `TestCalibration` holds the rules to it. Each classification was made from the
entry's name, title, description and website: a true positive is a domain a user could take for
the organisation's; a false positive is an ordinary word, a name or a product of its own.
L needs no readings, so the counts can be reproduced from any snapshot:

```sh
go run ./cmd/mcporigin sync
go run ./cmd/mcporigin judge -readings none.json -out origin.json -summary summary.json
jq '[.[] | select(.status=="active") | .remotes[] | select(.facts.lookalike.result=="fail")] | length' origin.json
```

- **Before** (any IDN; an edit of 1 from any organisation domain label of five letters or more;
  a brand term anywhere inside a label): 31 fails, 10 true and 21 false positives. The false
  positives were ordinary words one edit from a brand (`stride`, `scripe` and `stripe`; `liner`
  and `linear`; `firma`, `eigma`, `figa` and `figma`), generic Google API labels (`c0mpute`,
  `compuute` and `compose` against `compute` and `composer.googleapis.com`), a brand across a
  word boundary (`kingmailer`), a given name (`jirawat`) and four IDNs in their own scripts.
- **After** (as in Facts): 14 fails, 11 true and 3 false positives. The rules found one look-alike
  the old ones missed (`github.locker`, the brand as a whole label on another suffix).
- The three that remain are accepted: `0dteconfluence.com` uses "confluence" as a trading term,
  and two `github-<hex>.workers.dev` account subdomains read as GitHub's without claiming it. A
  rule on the domain alone cannot tell them from imitations.
- Measured alternatives: edits for five-letter terms add 5 false positives and no true one
  (`firma` twice, `eigma`, `figa`, `grail` against `gmail`); seven letters loses `rithub`; affixes
  for four-letter terms add `jirawat`; whole tokens only lose 8 true positives (`githubcard`,
  `mcpgoogle`, `googlemapsapi`, ...); a brand anywhere in a token adds `kingmailer`; edits and
  affixes for `commonWord` terms add 6 false positives (`stride`, `liner`, `stripecheckup`, ...).
  Requiring C to fail as well would keep 7 of the 14 and lose true positives (`githubcard`,
  `rithub`): a look-alike domain is a warning without any claim.
- After review, commonWord terms as whole parts (`stripe-payments`, `stripe.net`), candidates
  joined across separators (`git--hub`) and disguised terms with something attached (`str1pepay`)
  were added. On the same snapshot they changed nothing: still 14 fails, so they cost no false
  positive there.

**L, `commonWord` disguised affixes, 2026-12-08** (#62), on a `mcporigin sync` of 61,355 servers
with remotes, counting active remotes:

- With `DeepL` (`commonWord`) as a brand term, the rules above failed two ordinary names,
  `deepinquiry.ai` and `deepidv.com`: the skeleton's `i` as `l` made them start with `deepl`.
  Keeping the two apart for those affixes removes both and no other fail: 17 fails, the same 17 as
  without the term. On the 100,000 domains of Tranco list `8PN5V` it removes five more of the kind
  (`deepin.org`, `deepinfra.com`, ...) and nothing else.
- Asking for two substituted characters, or dropping disguised affixes for `commonWord` terms, gave
  the same Registry counts but passes `str1pepay`.
- The price: an attached candidate in which anything reads as an `i` where the term has an `l`, or
  the other way round, now passes, whatever else is substituted in it (`strlpepay`, `strłpepay`,
  and `deeрιpro` with a Cyrillic `р` and a Greek `ι`).
- `DeepL` without `commonWord` fails 11 remotes, all false positives (`deeplead.io`, `deeplist.tech`,
  `deepledger.ai` and the two above): words start with it. `GitLab`, `NVIDIA` and `PayPal` keep
  `commonWord`: without it each fails one name one edit away (`gilab.rs`, `vidia.kr`,
  `payai.network`), which this change does not touch.

## Feed

Published as static files by `mcporigin publish`, computed from the same inputs as the judgement
(the Registry list, the overlay and the readings). `schema/feed.schema.json` defines every object;
its root is the object under `_meta["dev.mcporigin/origin"]`, and its `$defs` define a page, the
catalog, the publication info, the history, the changes and the manifest. `/v0/urlkeys.json` is test data, not a
feed object, and is not in it. The schema is published with the feed, at its `$id`.

### Layout

| Path | What |
|---|---|
| `/v0/servers/pages/<cursor>.json` | One page of the Registry's generic API (`$defs/page`). The first page's cursor is `0`; `metadata.nextCursor` names the next page and is absent on the last. 100 servers per page. |
| `/v0/by-name/<shard>.json` | Every server, by name (`$defs/shard`): `{info, servers: {name: entry}}`, each entry as on a page. |
| `/v0/by-url/<shard>.json` | Every judged remote, by URL (`$defs/byUrlShard`): `{info, urls: {normalised URL: [{name, index}]}}`. See By URL. |
| `/v0/urlkeys.json` | The conformance cases of URL normalisation (By URL), for a client that normalises URLs itself: `internal/feed/testdata/urlkeys.json` byte for byte, `{comment, cases}`, each case an `input` with its `host` and `key`, or `ok: false` (no key). No `info`: it states the rules of the code that published, whose `specVersion` is in `/v0/origin.json`. |
| `/v0/lookup?name=<name>`, `/v0/lookup?url=<url>` | Not files: a function over the two kinds of shard that answers one question with one server (or the servers that publish a URL). See Lookup. |
| `/v0/servers/{name}/versions/latest` | Not a file either: the Registry's own route for one server, answered from its by-name shard. See Lookup. |
| `/v0/notable/<n>.json` | What to show, in parts: every remote of an active or deprecated server whose tier is `first-party`, `third-party` or `warning`, with the fields a list shows (`$defs/notable`, see The catalog). Deleted servers are left out, and `info.deletedOmitted` counts their remotes, for the whole list in every part. `<n>` counts from `0`. `/v0/origin.json` lists the parts in `notableParts`. There is no `/v0/notable.json` since spec `0.25-draft`. They stay warnings on the pages, in the shards and in the catalog, where a client holding a stale reference finds them. |
| `/v0/catalog/<n>.json` | The catalog, in parts: every server in one unindented file per 10,000 servers, for search (`$defs/dump`). `<n>` counts from `0`. `/v0/origin.json` lists the parts. There is no `/api.json`: a client that read it reads `catalog` in `/v0/origin.json` (a top-level field: origin.json is the publication info itself, with no `info` wrapper) and each part it lists, every part being the old `{info, servers}` for a run of the servers. |
| `/v0/origin.json` | The publication info alone (`$defs/publication`: `$defs/info` with `catalog` required), with `catalog`, the list of the catalog's parts, and `notableParts`, the list of the notable list's parts, each `{path, servers, remotes, bytes}` (`publish` always writes it, the schema leaves it optional because it was added within `schemaVersion` 3), and `shortlist`, the size of `shortlist.json` as one such object, when one is published. No other file carries any of them: a figure kept in a file that was not replaced with the rest would outlive what it describes. |
| `/v0/shortlist.json` | The remotes worth showing first (`$defs/shortlist`, see Shortlist): `{info, prominence, servers}`, each server with `name`, `version`, `title`, `websiteUrl` and its listed remotes, each as in the catalog with `listedBy`: `{"organisation": "<id>"}` or `{"prominence": {"source", "domain", "top"}}`. Absent when there is no usable prominence list. |
| `/v0/history.json` | One row of aggregates for each run (`$defs/history`, see History). Not written by `publish`: it is carried on from the one published before. |
| `/v0/history-backfill.json` | Rows for the time before that series (`$defs/history`, see History: backfill). |
| `/v0/history-current.json` | The runs whose inputs are archived, counted again under the current rules (`$defs/history`, see History: current rules). Absent while no run is archived. |
| `/v0/changes.json` | The remotes that differ from the publication before (`$defs/changes`, see Changes). Not written by `publish`: it needs the publication that is live. |
| `/v0/changes.atom` | An Atom feed with one entry per publication, up to the last 30 (see Changes). Carried on from the one published before. |
| `/schema/feed.schema.json` | The schema. |
| `/v0/manifest.json` | The path, SHA-256 and size of every other file under `/v0/` and `/schema/` (`$defs/manifest`, see Manifest). Not written by `publish`: it is made over the deploy directory. |
| `/v0/manifest.json.sigstore.json` | The Sigstore bundle that signs the manifest (see Manifest). Not a feed object, and not in the schema. |

Static hosting cannot route on a query string, so there is deliberately no file at `/v0/servers`:
one that ignored `?cursor=` would send a generic client round page 1 forever. A function in front
of the files maps `/v0/servers` to page `0` and `/v0/servers?cursor=X` to page `X`. `limit` is not
honoured. An empty cursor is page `0`; a cursor that is not a page number as `nextCursor` writes it
(digits, no leading zero) answers 400, and one past the last page 404, both with a JSON body.

**Cursors hold within one publication.** Every page carries the publication's `generatedAt` in its
`_meta["dev.mcporigin/origin"]`. A client that pages compares it with the first page's; when it
differs, a new publication replaced the files mid-way (a server can have moved to another page),
and the client discards what it collected and restarts from page `0`.

**The catalog holds within one publication too.** A client reads `/v0/origin.json`, then every part it lists in `catalog` (`path`, `servers`, `bytes`), and uses them only when each part's `info.generatedAt` equals `origin.json`'s own `generatedAt` and the parts together hold `origin.json`'s `servers` servers; otherwise a new publication replaced the files mid-way, and it starts again (past its cache). A server is in exactly one part: the parts split the servers in the order of the pages, so their concatenation is the list the pages give.

**So does the notable list.** A client reads its parts the same way, from `notableParts`: each part's
`info.generatedAt` equals `origin.json`'s and each holds the `servers` its entry says. There is no
other figure to compare the total with, so a client that skips the check can show a part of the list
as the whole.

**By name.** A server's shard is the first two lower-case hex digits of the SHA-256 of its name's
UTF-8 bytes: `com.notion/mcp` hashes to `5604fe60…`, so it is in `/v0/by-name/56.json` under the
key `com.notion/mcp`. 256 shards hold every server exactly once, which a lookup by name needs
without one file per server (the host allows 20,000 files a site).

**By URL.** A remote's key is its URL, normalised (below), and its shard is the first two lower-case
hex digits of the SHA-256 of the key's *host* (lower case, ASCII, no port). 256 shards hold every
judged remote exactly once, as `{name, index}` (the server's name and the remote's index in the
Registry's `remotes[]`, as on a page), sorted by name then index; the keys of a shard are the
normalised URLs on the hosts that hash to it. Keying by host keeps a platform's thousand URLs in
one file with its other hosts' and lets a reader that finds no exact key look at the one host's keys
only. A remote whose URL has no key (below; a URL published as `…`) is not in the index; the by-url
shards hold `remotes` entries less those.

*Normalisation.* The URL is read as written, not through a URL parser, whose repairs differ from one
runtime to the next, and its key is its own normal form: normalising a key gives the key. The key
is `scheme://host[:port]`, the path and the query, where

- the scheme is `http` or `https` (any case); anything else has no key. The userinfo and the
  fragment are dropped;
- the host is built in this order, by hand in both implementations (a URL parser's repairs, such as
  turning `127.1` into `127.0.0.1`, are never applied): the ideographic and fullwidth full stops
  (U+3002, U+FF0E, U+FF61) become `.`; NFKC and lower case; one trailing dot is dropped; a host
  that is not ASCII or has an `xn--` label goes through IDNA to its ASCII form. Every label is 1 to
  63 letters, digits and hyphens, neither starting nor ending with a hyphen, with `--` at its third
  and fourth places only in `xn--`; the host is at most 253 characters. An IPv6 literal, a variable,
  `_` or a `%` have no key. A last label that starts with a digit is accepted only in a dotted quad
  of canonical octets (`1.2.3.4`: not `0x7f.1`, `127.1`, `01.2.3.4`), checked after NFKC and again
  after IDNA (so `１２７.１` and `127。0。0。1` are decided by what they say, not by a repair);
- a backslash in the authority, which a browser reads as the start of the path
  (`https://good.example\@other.example/` is good.example's), has no key, and `RedactURL`
  publishes such a URL as `…` instead of dropping the "userinfo" and naming another host; a `%5C`
  is an ordinary escape;
- the port is decimal, 0 to 65535 with leading zeros dropped, and left out when it is the scheme's
  default (`443` for `https`, `80` for `http`) or empty;
- the path is split at `/` and trailing empty segments are dropped, so `https://h.example/` is
  `https://h.example` and `/mcp/` is `/mcp`; `.` and `..` segments are not resolved;
- each path segment and query key is written as follows: a `%XX` escape of an unreserved character
  (letter, digit, `-`, `.`, `_`, `~`) is decoded, any other escape is kept with its hex in upper
  case (`%2F` stays), and every byte that is not printable ASCII or is one of `"`, `<`, `>`, `\`,
  `^`, `` ` ``, `|` (a space, UTF-8 bytes) is written as `%XX`; so a key has no space,
  no backslash and no control character, and reads back as itself. A `%` not followed by two hex
  digits has no key. The text `…` alone, as a whole segment or key, is the redaction marker and is
  kept as it is; `%E2%80%A6` is an ordinary escape;
- every query value is replaced by `…` and a query item without `=` is `…` whole, items being
  separated by `&` only (a `;` belongs to the key or the value it is in, as `URLSearchParams` reads it,
  so that no part of a value is ever published as a key) and written with `&`, in the order given. That is the published form
  (Redaction), so the key of a user's real URL with its real token is the key of the redacted one.

A key is at most 2,048 characters (`MaxKeyLength`); a URL whose key would be longer has none. The
same limit applies to what publish indexes, what the website sends and what the function accepts, so
a URL is refused or served alike by all three; the raw `url` parameter itself may be up to 8,192
characters.

`internal/feed/testdata/urlkeys.json` holds the cases; the publisher (`NormalizeURL`) and the
website and function (`site/assets/urlkey.js`) are both tested against it, and for every case that
the key normalises to itself. It is published as `/v0/urlkeys.json` (Layout). The cases cover
Normalisation only, not Matching.

*Matching.* A key matches an indexed one when they are equal, or when every difference is a
wildcard in the indexed key standing for the key's own: a path segment `…` (the
feed replaced a segment that may be a credential, Redaction) or a segment that is a template
variable written with literal braces (`{tenant}`, which the Registry allows in a remote's URL)
matches any one segment; a query item `…` matches any one item, and `…=…` any item with a value. A
literal `%7Btenant%7D` is not a variable. The scheme, the host and the port, the number of segments
and the number of query items must be equal. Matching stays within one host's keys.

A match is `exact` only when the keys are equal and the indexed key lost nothing to redaction: it
has no query (a query's values are never published, so `?a=1` and `?a=2` have one key), no `…`
segment and no template variable. Every other match is a `candidate`, equal keys included: the URL
may be another remote than the user's, and a client shows it as "may be". Order: exact, then
candidates whose key equals the URL's, then the wildcard ones; each by name, then index.

**Lookup.** `GET /v0/lookup?name=<name>` and `GET /v0/lookup?url=<url>` (a function; `_routes.json`
sends only `/v0/servers`, `/v0/servers/*` and `/v0/lookup` to it, and leaves `/v0/servers/pages/*`
to the files). Exactly one of the two parameters, once. The answer is JSON with the files'
headers: `{info, servers: [entry…]}`, `info` the publication's and each entry as on a page.

- By name: the by-name shard's entry for the name, matched exactly (one read). A name is 1 to 256
  characters without control characters.
- By URL: the URL (at most 2,048 characters, with a key as above) is normalised, the by-url shard of
  its host read, every indexed key that matches it collected, and the by-name shards of the first
  five servers read (each shard once). Servers with an exact match come first, then the others,
  each group by name. The answer adds `url` (the key it was matched as), `total` (every server
  that publishes a matching URL, which can be a thousand for a platform's own) and `matches`
  (`{name, index, match}` for the matched remotes of the servers shown, `match` being `exact` or
  `candidate`, so a URL with a query is never better than a candidate). At most five servers are shown, so that an answer costs at most six reads of files
  of about 300 KiB.
- The answer is trusted only when the files agree: every by-name shard read has the by-url shard's
  `info.generatedAt`, every server it names is there, and each matched remote is at its `index`
  with a URL whose key is the indexed key. Otherwise a deploy replaced the files between the reads
  and the answer is `502`, not a result.
- `404` when no server has the name, or no remote matches the URL; `400` for a missing, repeated or
  malformed query, or a URL with no key; `405` for anything but `GET` and `HEAD` (with `Allow`);
  `502` when a file that should be there is not, is not the JSON it should be, or the files
  disagree as above, or the index or an entry lacks what an answer needs (a list of `{name,
  index}` at the matched key; an entry with its server's name and version and remotes that each
  have an `index`, a `url` and a `tier`): a broken publication, never a missing server and never
  the client's fault. Errors are
  `{"status": …, "error": "…"}` with a fixed message for a 502, `Cache-Control: no-store`.
- The paths the function reads are `/v0/by-name/<xx>.json` and `/v0/by-url/<xx>.json` with `<xx>`
  from a digest: nothing in the request is ever part of a path. A client that sends a URL sends it
  in a request, which a host may log: the website's check box sends the key, whose query values are
  already `…`, and takes a link's URL from a fragment (`/#check=…`), never from the query, whose
  page request is the server's. A client that must not send the URL reads the shards itself,
  by the steps of Normalisation, Matching and the bullets above (the docs page, `/docs/`, shows
  them). A batch lookup (`POST`) is not planned: it would still send every URL, and cost up to six
  reads for each.

`GET /v0/servers/{name}/versions/latest` is the Registry's own route, for clients written for it:
`{name}` URL-encoded (`com.notion%2Fmcp`; a `/` that was not encoded is read too), the answer the
entry alone (`{server, _meta}`, as the Registry's route answers). Only the one version a
publication holds is served: `latest`, or that version's own string; any other version, and
`/versions` itself, answer 404.

**Host limits.** The host (Cloudflare Pages) serves at most 25 MiB a file and 20,000 files a site.
`publish` fails, leaving the previous publication in place, when any file would exceed either, and
warns when any file passes 20 MiB.

**Replacing a publication.** `publish` builds the new directory beside the old one and swaps them
with two renames: the old directory to `.<name>.old`, the new one into place. A failure between
the two moves the old directory back. A process that dies there leaves `.<name>.old` and no
directory; the next `publish` moves the old one back before anything else.

### Which servers

Every server version `sync` keeps (the latest version of every server with a remote, deleted and
deprecated ones included) that has at least one `streamable-http` remote. A server with only other
remote types is not judged and not published.

### A page

Each item has the Registry's shape:

- `server`: the subset of `server.json` mcporigin keeps: `name`, `version`, `title`,
  `description`, `websiteUrl`, and `remotes` with `type` and `url`. Packages, remote headers and
  variables are not kept. A client that needs them reads the full `server.json` from the Registry
  by name and version.
- `_meta["io.modelcontextprotocol.registry/official"]`: `status`, `updatedAt` and `isLatest`, as the
  Registry gave them when listed.
- `_meta["dev.mcporigin/origin"]`: `schemaVersion`, the server's `name` and `version` (so the object
  identifies itself when taken out of its entry), and one item in `remotes` per `streamable-http`
  remote.

Each page also carries the publication info under its own `_meta["dev.mcporigin/origin"]`:
`schemaVersion`, `specVersion` (the version this document states), `generatedAt`, the overlay's
`sha256` and, when known, its git `commit`, the counts, and `license` (`CC0-1.0`, the
licence the feed is published under) with `source` (`https://registry.modelcontextprotocol.io`,
the registry it enriches). `license` and `source` are optional in the schema: a feed without them
is still `schemaVersion` 3.

### A remote

A remote is identified by the server's name, its version and `index`, its position in the
Registry's `server.remotes[]` (other remote types keep their places, so indexes can skip).

| Field | What |
|---|---|
| `url` | The remote URL, redacted (below). |
| `urlUnchanged` | Present with value `true` when the nonempty published URL equals the original Registry URL before redaction. Earlier feeds can omit this evidence. |
| `tier` | The tier. |
| `relativeTo` | Present exactly when `tier` is `first-party`: `{organisation, name}` (an overlay organisation's id and name) when O passes, else `{domain}`, the namespace domain D, with `registrableDomain` when D has a registrable domain (below). |
| `auth` | As in Authentication: `kind`, and for `oauth` `issuer`, `metadataValid`, `s256`, `registration`. |
| `facts` | `namespace` (N), `host` (H), `issuer` (R), `organisation` (O), `brandClaim` (C), `lookalike` (L), `status` (S). |
| `reasons` | Why the tier is not `first-party`, for people. Not a stable interface. |
| `unconfirmedBy` | Present exactly when `tier` is `unconfirmed`: why (Tiers, Why a remote is unconfirmed), one of `status-not-active`, `github-namespace`, `platform-account`, `not-read`, `issuer-unknown`, `host-not-in-namespace`. |
| `warningBy` | Present exactly when `tier` is `warning` (in publications of spec `0.23-draft` or later; never on another tier): why (Tiers, Why a remote is a warning), one of `lookalike`, `deleted`, `issuer`, `insecure-url`. |
| `readAt` | When the reading was taken; absent when the remote has not been read. |
| `reading` | What the reading got: the tools/list's HTTP `status`, and an `error` with the `stage` it stopped at (`remote`, `protectedResourceMetadata`, `authorizationServerMetadata`), a `kind` from a closed list, and for an unexpected HTTP status that `status`. Absent when not read. |

`relativeTo.registrableDomain` is D's registrable domain (Definitions), computed as everywhere
else here: `cloudflare.com` for D `mcp.cloudflare.com`. A platform account's domain never appears,
because a namespace does not bind one (Tiers). It is for a client that
wants its own popularity threshold: it looks this domain up in a list it chooses, under that
list's licence. Every remote that is `first-party` relative to a domain D that has a registrable
domain has it, whether or not any list ranks that domain, and no ranking is consulted to compute
it: its presence says nothing about popularity. mcporigin publishes no rank or bucket, beyond the depth (`top`) the shortlist states
(Shortlist).

- It is absent when D has none: D is a public suffix, the own domain of a shared platform of no
  organisation, or an IP
  address (the namespace `4.3.2.1` gives D `1.2.3.4`, which the host name `mcp.1.2.3.4` is within).
  A client does not then look `domain` up in its place: a rank of a suffix or platform would be its
  tenants', not this server's, and an address is not a domain.
- A remote that is `first-party` relative to an organisation has none. The tier is relative to the
  organisation, which a client selects by `relativeTo.organisation`, as the shortlist does without
  a rank. One of its domains would answer a different question, and could drop an organisation
  because the domain its server happens to be on ranks low. The overlay lists every organisation's
  domains for a client that wants them.
- A remote of any other tier has no `relativeTo` at all, so a third-party server on a popular host
  cannot borrow the host's rank.

Measured on 2026-12-07 (60,201 servers): 20,236 of 20,260 first-party remotes have it (the other 24
are an organisation's), on 17,483 domains; on 19,227 it equals `domain`. It took `notable.json`
from 8.8 to 9.5 MiB and the seven catalog parts from 23.1 to 23.8 MiB together (the largest part
from 4.1 to 4.3 MiB), about 80 KiB more of each when gzipped.

Each fact has `result` (`pass`, `fail`, `unknown`, `n/a`), a `detail` for people (not a stable
interface), and the values it was computed from, when they exist:

| Fact | Values |
|---|---|
| N | `namespaceDomain` (D), or `githubAccount` |
| H | `host`, `namespaceDomain` |
| R | `issuer` (redacted), `issuerDomain`, `hostDomain`; on a pass `match`: `sameDomain`, `organisation` (with `organisation`), or `identityProvider` (with `identityProvider`, an overlay id) |
| O | `hostDomain`, `issuerDomain`; `organisation`, the one involved, unless the result is `n/a` |
| C | `hostDomain`; on a fail `match`: `term` (with `organisation` and `term`), `websiteUrl` (with `organisation` and `websiteDomain`) or `integrator` (with `integrator`, an overlay integrator's id) |
| L | on a fail `domain`, `match` (`idn`, `confusable`, `editDistance` or `brandTerm`), `organisation` and `term`, the brand term imitated |
| S | `status` |

### The catalog

The catalog is for clients that want every server at once, to search them. The Registry's shape
repeats much (each name and URL twice, the official metadata, descriptions of up to a few hundred
bytes): on 2026-12-06 it came to 33 MiB even without facts and descriptions, over the host's 25
MiB. So the catalog is flat: `{info, servers}`, each server with `name`, `version`, `title`,
`descriptionExcerpt`, `websiteUrl`, `status` and `remotes`, each remote with `index`, `url`, `urlUnchanged` (when present), `tier`, `relativeTo`,
`auth` (absent when its kind is `unknown`), `readAt`, and `facts`, each fact's result by letter:
`{"N":"pass","H":"pass","R":"unknown","O":"n/a","C":"pass","L":"pass","S":"pass"}`. A remote of
the `unconfirmed` tier also has `unconfirmedBy`, so that the catalog can say why without the pages: on
2026-12-06 that took the six parts from 20.1 to 21.5 MiB (the largest 3.7 MiB), and 16 KiB more when gzipped. A remote of
the `warning` tier likewise has `warningBy`. Full descriptions,
fact values, reasons and reading outcomes are on the pages, in the shards and, for notable remotes,
the reasons and the reading outcome in the notable list.

Even so one file grew with the Registry (20.1 MiB for 59,399 servers, weeks from the 25 MiB
cap), so the catalog is split by server count: part `n` holds servers `n * 10000` to
`n * 10000 + 9999` of the list the pages give, about 3.5 MiB a part. `catalog` in
`/v0/origin.json` (top level) lists them, in order, as `{path, servers, bytes}`; a part's own `info` is the
publication's, without that list. The count is fixed so that a part's size depends on its
servers alone, and the catalog grows by one file every 10,000 servers instead of by one file's
size. An empty feed has one empty part.

The notable list is what the home page shows, loaded on every visit, so it holds only what that
list shows: for each server `name`, `title`, `descriptionExcerpt` and `status`, and for each notable remote what the
catalog has (`index`, `url`, `urlUnchanged`, `tier`, `relativeTo`, `auth`, `readAt`, `facts` as results by
letter) plus `reasons` and `reading`; each `warning` one has its `warningBy`, and it holds no
`unconfirmed` remote, so no `unconfirmedBy`. The server's `version` and `websiteUrl`, and each fact's
values and detail, are on its page and in its shard.

It was one file, `/v0/notable.json`, until it outgrew the host's cap as `api.json` had: 24.8 MiB on
2026-12-26 for 42,846 servers and 25.1 MiB the day after, when `publish` refused it and the site kept
the publication before. So it is split as the catalog is: part `n` holds servers `n * 10000` to
`n * 10000 + 9999` of the notable servers, in the order of the pages, about 6 MiB a part, and
`notableParts` in `/v0/origin.json` lists the parts in order. An empty list has one empty part.

The two list formats include `descriptionExcerpt` when the redacted Registry description has text.
The excerpt collapses whitespace and takes at most 120 Unicode code points, including an ellipsis
when truncated. It is publisher-provided text. The cards show its source and link to the full
description on the server page. The excerpt travels with the list so that drawing or filtering
cards makes no additional feed requests. In a replay of the 2026-12-08 publication, the excerpts
added about 1.3 MiB gzipped to the notable list and 2.4 MiB gzipped across all catalog parts.

Measured on 2026-12-06 (59,399 servers, 60,835 remotes): the catalog 20.1 MiB in 6 parts of 3.2
to 3.6 MiB (2.0 MiB gzipped in all), where `api.json` was 20.1 MiB; `notable.json` 4.6 MiB
(0.4 MiB gzipped) for 11,581 remotes of 11,418 servers, where it was 10.9 MiB (0.9 MiB
gzipped); the by-url shards 5.8 MiB in all, the largest 0.33 MiB. The files are not shipped
compressed: the host compresses on the fly. `/v0/origin.json` states these sizes (`catalog[].bytes`
and `notableParts[].bytes`), so that no page needs to repeat a figure that would go stale.

### History

`/v0/history.json` is a series of aggregates, one row for each run, so that a change over time can
be seen without keeping the daily feeds. It is dedicated to the public domain like the rest of the
feed: `{historyVersion, license, source, rows}`, with `historyVersion` 1, `license` `CC0-1.0` and
`source` the Registry. `rows` are in the order of their `generatedAt`, strictly increasing.

A row is computed from the publication it describes. It holds counts only: no server, host or
domain, and no rank or bucket of a prominence list.

| Field | What |
|---|---|
| `source` | How the row was made. `run`: by the run that published what it counts, the only kind in `history.json`. `backfill` (History: backfill) and `rejudge` (History: current rules) are in files of their own. Others may be added, and a client ignores or sets apart a kind it does not know. |
| `runId` | The workflow run that made a `run` row. Absent when it was not made by a workflow. |
| `recovered` | `true` on a `run` row counted later, from the published files that its run kept. Absent otherwise. |
| `generatedAt`, `specVersion` | The publication's, as in its info. |
| `overlayCommit` | The overlay's git commit, when known. |
| `servers`, `remotes` | The publication's servers, and their `streamable-http` remotes, by the server's Registry status: `active`, `deprecated`, `deleted`, and `other` (any other status, or none). |
| `active` | The remotes of `active` servers only, as the fields below. |
| `active.tiers` | By tier. |
| `active.unconfirmedBy` | The `unconfirmed` ones by `unconfirmedBy`. |
| `active.auth` | By `auth.kind`. |
| `active.oauth` | Of those whose `auth.kind` is `oauth`: `metadataValid` and `s256`, how many have it true; `registration`, each remote once, as `cimd` (only), `dcr` (only), `both` or `none`, which includes those with no valid metadata. |
| `active.facts` | By letter (`N`, `H`, `R`, `O`, `C`, `L`, `S`), the number of each result (`pass`, `fail`, `unknown`, `n/a`). |
| `active.read`, `active.notRead` | The remotes with a reading in the publication, and without. |
| `shortlist` | `servers` and `remotes` of `shortlist.json`. Absent when the publication has none, which is not a shortlist of zero. |
| `overlay` | How much rests on the overlay's lists: for `organisations`, `sharedPlatforms`, `integrators` and `delegatedIdentityProviders`, `entries` (in the list) and `remotes` (that an entry applies to, as below); and `remotes`, those that an entry of any list applies to, each once. |

`overlay` counts remotes of `active` servers, as the judgement matched them. An entry applies to a
remote when:

- `organisations`: O passes.
- `sharedPlatforms`: the remote is on a listed platform, by its host (within a listed domain) or, for
  a `pathAccount`, by its namespace, host and path. What the entry keeps as `own` is not, nor is a
  remote whose H is `unknown` for a variable.
- `integrators`: its name is in a listed integrator's namespace or one below it, and not one of the
  entry's `own`, which are excepted only in the namespace exactly as listed. It counts also where C
  fails for a brand or a website first and does not name the integrator.
- `delegatedIdentityProviders`: R passes because of a listed provider.

That is not a verdict: the tier can be the same without the entry. The brands and domains of
`organisations` are also what C and L compare with. Failing either does not count a remote under
`organisations`, and does not keep out one whose O passes. A row of
`history.json` from before the field, a recovered row and a backfilled one have no `overlay`, which
is not zero; a `rejudge` row judged since the field was added has it, with the entries of
the overlay it was judged with.

A `run` row has every field above; only `runId`, `overlayCommit`, `shortlist` and `overlay` can be
absent, as described. `$defs/history` of the schema is what a series is held to before it is carried on or
published; keys it does not name, in any object of a row, are kept as they are.
A row of a later kind made without readings has `null` (or no field) where it could not compute: in
`active.tiers`, `unconfirmedBy`, `auth`, `oauth`, `read`, `notRead` and the facts `R` and `O`. `null`
is not zero.

**Recovered rows.** The series began at spec `0.14-draft`. Some publications from before it are
counted from the published files their runs kept as workflow artifacts, which expire, and have
`recovered`: of each day one deployed run, the one nearest to the time of day of the first appended
row (17:38 UTC). A day with an appended row gets none. Their counts are those of the feed as it was
published, under its `specVersion`. They are listed in the repository (`history/recovered.json`);
a run adds those the published series lacks, at the place of their time, and changes no other row.
`mcporigin history --from <directory of the published files> --run-id <run>` makes such a row.

**Backfill.** `/v0/history-backfill.json` is a series of its own, one row a day at 17:38 UTC from the
first version in the Registry up to the first appended row (the last day before it), with `source` `backfill`. It says what the rules of its `specVersion` and the overlay of its
`overlayCommit` make of the Registry as it then was, not what any feed said. `overlaySha256` is the overlay's hash. The state of a day is
put together from every version's `publishedAt`: of each server, the Registry's latest version if it
was published by then, else the newest that was. A status set after the day (`statusChangedAt`) says
nothing of the one before, which is taken to have been `active`; `statusAssumed` counts those
servers. What a publisher or the Registry has removed altogether is not there. Only what needs no
reading is counted: `servers`, `remotes` and the facts `N`, `H`, `C`, `L` and `S`. `active.tiers`,
`unconfirmedBy`, `auth`, `oauth`, `read` and `notRead` are `null`, never estimated, and there are no
`R` and `O`. The days that also have an appended or recovered row are in both series, there as the
feed said and here by one set of rules.

**When it is made again.** The backfill is made from the versions snapshot (Archive, Versions
snapshot), not from the Registry: every version up to the snapshot's cutoff, as one walk captured
them. Making it again is a rebuild from that file, about a minute (the file is read in a few seconds, the rest is judging each day), and needs no walk. The run's Registry
sync holds only the latest version of each server, with no `publishedAt`, and every version is some
340,000 entries (3,400 pages, about 22 minutes), so the run does not walk them; the snapshot is
captured by hand (`mcporigin snapshot capture`) and stored once.

- **In a run.** A run of the default branch that has the raw key, while the archive is on, makes the
  file from the current snapshot with its own `specVersion` and overlay and publishes that. So
  `specVersion`, `overlayCommit` (the run's commit) and `overlaySha256` of every row are those of the run that published it, and an
  edit of the rules or the overlay needs no other step. The last row is the last day before the
  snapshot's `cutoff`; the days after it are the appended series' own.
- **When it cannot be made** (the archive lists no snapshot, the key is not the archive's, the
  object does not match its manifest, R2 fails), the run does not fail: the backfill is not an
  input of the run. It publishes the committed file instead, `history/backfill.json`, as it is, and
  reports an error that names the cause. That file may have been made under older rules; its rows
  say which (`specVersion`, `overlaySha256`), and the statistics page treats it as it does any
  backfill older than the rules. A run with no key (a fork, another branch, the archive off)
  publishes the committed file the same way: it is what that run can do, and the run's summary says
  so, as it does when the rebuild failed, so that a green run shows which file it published.
- **The committed file** is made again by `mcporigin backfill --snapshot <file>` (or `--archive`, in
  a shell that has the raw key and the raw bucket's credentials) when someone wants the repository's
  copy current. Nothing fails when it is not: no test compares it with the rules. `mcporigin backfill
  --check` says whether it is current, by what its rows say and not by their bytes: the rebuilt
  series and the file are compared row by row, leaving out `overlaySha256` and `overlayCommit`,
  which name a file and a commit, so an edit that changes the overlay's whitespace only does not
  count, and a change of `specVersion`, of a count or of a day does.
- **Deletions.** A rebuild gives what the snapshot holds. A version the Registry has deleted since
  the capture, or a status it has set, is in the snapshot as it was captured, until an explicit
  update stores a newer one; the rows of days the update touches may then differ.

The statistics page charts the registry's counts from the backfill and then the appended rows. The
backfill is counted again with the `specVersion` and overlay recorded in its rows, not as published.
In the series of today's rules, an appended row of another `specVersion` is replaced by the backfill
only before the first appended row of the backfill's `specVersion`, and only where the backfill has
a row of its UTC day; every other appended row stays, and the change of `specVersion` is marked as
any other. In the series as published, the page keeps every appended row at its published value
(this is not the recovered rows, which the registry's charts leave out in both), and the part from
the backfill stays as counted again. Rows are told apart by `specVersion`: the same one can come
with another overlay.

**Append-only.** A run takes the published series, adds its own row at the end and publishes the
result with the rest of the deploy. Earlier rows are not recomputed, edited or removed: a row says
what the rules of its `specVersion` made of the Registry then, so a step where `specVersion` changes
can come from the rules, not the Registry. A publication whose `generatedAt` is not later than the
last row's adds nothing. A run has at most one row (a series with two of one `runId` is not valid): another attempt
of a run whose row is published fails, so that the published feed stays the one the row counts, while one whose earlier attempt did
not publish adds its row. Only a 404 for the published series starts a new one: when it cannot be
read for any other reason, or does not validate, the run fails and deploys nothing, and so does one
whose series would be shorter than the published one or would change a row of it. Just before the
deploy that is checked against the custom domain and against the files of the production deployment
itself; when the host cannot say which that is, or it cannot be read, nothing is deployed. The file is served
with `Cache-Control: no-store`, and a run ends only when the new series is what is served. Each run
also keeps the series as a workflow artifact, from which it can be restored.

**Current rules.** `/v0/history-current.json` is a series of its own: one row for each run whose
inputs are archived (Archive), counted again by `mcporigin rejudge` under one set of rules, so that
a step in it comes from the Registry and the readings, not from a change of rules. It has the
fields of a series and two more:

| Field | What |
|---|---|
| `inputs` | The form of the archive it was judged from: `raw` or `redacted`. The published file is judged from `raw`. |
| `rules` | `specVersion`, `overlaySha256` (as the publication info's overlay `sha256`) and `code`, the SHA-256 of the program that judged. |

Its rows have `source` `rejudge`, the run's own `runId` and `generatedAt`, the current
`specVersion`, and the counts as a `run` row has them. They have no `shortlist` (the prominence list
is not archived) and no `overlayCommit` (`rules.overlaySha256` says which overlay). The same inputs,
code and overlay give the same rows. So a run of the workflow keeps the published file's rows while
`rules` and `inputs` are the same and judges only what it lacks, and judges everything again when
any of them differs. It is derived, so its values may change from one publication to the next. Its
runs may not go missing: every run the published file has a row for, and the run just archived, must
be listed by the archive, else the series is not made. The published file is relied on, or kept,
only when it is a valid recomputed series (`inputs`, `rules` and `rejudge` rows); a redirect, a
broken answer or any failure but a 404 is an error, and a run that can neither recompute nor keep it
deploys nothing. A run of the workflow that cannot make it
keeps the published file; removing runs on purpose has to be said (`--allow-missing`). A run that was
archived and then failed to deploy has a row here and none in `history.json`.

`mcporigin rejudge` reads the private raw form by default; `--from` names a directory or the public
form (`https://archive.mcporigin.dev`), and `--since` and `--until` bound the runs by their
`generatedAt`. From the redacted form the rows **cannot reflect a change of the redaction rules**
(what they removed is not there), and can differ from the raw form's where redaction removed
something a rule looks at.

The statistics page shows this series where it can: the recomputed rows, with the published rows of
the runs before the first of them (and of any after the last), and a choice to see the series as
published. Spec changes are marked in both, so where published rows give way to recomputed ones is
marked when their versions differ.

A run is not a day: a run started by hand adds a row too, and a failed run leaves a gap. The series
starts with the first run that wrote it; earlier publications were not kept, and the measurements in
this document are not part of it. Fields may be added to later rows, and a client ignores those it
does not know; `historyVersion` changes when a field is removed or changes meaning.

### Changes

For a client that watches what the feed says (a server that stops being `first-party`, a new
warning), so that it need not download the notable list or the catalog and compare them itself. Both
files are made by `mcporigin changes`, after `publish`, from the publication just written and the
one that is live. There are no webhooks: the feed stays static and account-free.

**Latency.** One run a day is scheduled, so while the scheduled runs succeed a change in the Registry
or the overlay appears up to about a day after it is made. A change at a server (its issuer, its metadata) appears only after the remote
is read again: daily for an overlay organisation's, weekly for a first-party candidate, monthly or
later for the rest (Readings). A run that fails publishes nothing.

**What is compared.** The publication just written with the **one before it only**, the one live
when the run read it: there is no window of several days. A run started by hand is a publication
too. `info` holds the publication's `schemaVersion`, `specVersion`, `generatedAt`, `overlay`,
`license` and `source`, and:

| Field | What |
|---|---|
| `compared` | Whether the publication before was read and compared. |
| `notComparedReason` | When it was not: `no-previous-publication` (its `origin.json` answered 404) or `previous-unreadable` (anything else). |
| `previous` | When it was: the other publication's `generatedAt`, `specVersion` and `overlay`. |
| `specVersionChanged`, `overlayChanged` | When it was: whether `specVersion`, or the overlay's `sha256`, differs between the two. Then a row can come from the rules and not from the server. `false` does not prove the opposite: a change of the program that did not raise `specVersion` is not marked. |
| `rowsOmitted` | `too-large` when the rows are left out because the file would be over the host's 25 MiB (below). |

**Detecting a gap.** A `changes.json` that answers 404 or cannot be fetched compares nothing: the
client reads the current state, as below, and does not take it that nothing changed. A client keeps the `generatedAt` of the last `changes.json` it handled. When
the next one it reads has the same `generatedAt`, there is nothing new. When its
`info.previous.generatedAt` is not the kept one, or `compared` is `false`, or `rowsOmitted` is set,
the rows do not tell it everything that changed since: it reads the current state (the lookup, or the
catalog), or compares publications of the public archive (Archive).

**A comparison that was not made** has no `summary` and an empty `changes`. That does not mean
nothing changed. The publication before is used only whole: `origin.json` of the same
`schemaVersion`; every catalog part it lists, each with its `generatedAt`, `schemaVersion`,
`specVersion` and `overlay`, and the number of servers it lists for the part; together exactly its
`servers` and `remotes`, neither of them none; and every server and remote with what is compared as
the catalog's schema requires it (`name`, `version`, a remote's `url`, `tier`, `relativeTo`,
`unconfirmedBy`, `warningBy`, and an `index` that is there, not negative and no other's in the
server). A read that finds two publications mixed is tried again. All the reads of what is published
share three minutes. Nothing about the publication before fails the run, so a run never reports
every remote as added because it could not read, and never stops for it. Nor does the command's own
failure: the two files are then missing from that publication, and the run reports an error.

**The rows.** `changes` holds every remote that was `added`, `removed` or `changed`, of every server,
deleted ones included, from the fields of the catalog. A row is `changed` when `tier`,
`relativeTo`, `unconfirmedBy` or `warningBy` differs; a new `version` or another `index` alone is
not a change. A row has `name`, `url` (as published) and `change`, with `before` and `after` (only
`after` when added, only `before` when removed), each `{index, version, tier, relativeTo,
unconfirmedBy, warningBy}`, the last three when the publication has them. Rows are ordered by
`name`, then `url`, then `index` (`after`'s, else `before`'s). A server that left the publication
(removed from the Registry, or left without a `streamable-http` remote) has its remotes `removed`;
one the Registry marks `deleted` stays, and its remotes are `changed` to `warning`.

**Which remote is which.** Within one server `name`, a remote of the two publications is the same one
when its `index` and its published `url` are both the same. A new version can reorder `remotes`, so a
remote at another `index` is also the same one when its `url` has `urlUnchanged` in both and is the
only remote with that URL in both. A redacted URL is not followed: two addresses can be one once
redacted, so it is reported as `removed` and `added`. So is a remote whose URL changed, and, when
either publication lacks `urlUnchanged`, one that moved. Conversely, redacted twins that trade places
can show as `changed`.

**Summary.** `summary` is `{added, removed, changed, tiers}`, the rows counted by kind and, in
`tiers`, by `{from, to, remotes}`: the tier before and after (`from` absent for added, `to` for
removed). `from` equal to `to` is a change of `relativeTo`, `unconfirmedBy` or `warningBy`.

**Size.** Every row is listed: there is no cap on how many, and a change of the rules can list tens
of thousands (compare `specVersionChanged`). Measured on the publication of 2026-12-10 (63,893
remotes), every remote `changed` would be about 20 MiB. Only when the file would be over the host's
25 MiB, which would stop the deploy and every later one, are the rows left out: `changes` is empty,
`rowsOmitted` is `too-large`, and `summary` still counts them. Neither file is ever written over the
cap: should it be over even without the rows, or the feed with this publication's entry alone, the
command fails, and the publication has neither file.

**Redaction.** The files hold only what the feed publishes. The URLs of the publication before are
put through the current redaction rules again, so that a rule made stricter is not undone by a
`removed` row.

**The Atom feed.** `/v0/changes.atom` (RFC 4287) has one entry per publication, newest first, the
last **30** (fewer at first, and after the feed starts again). An entry's `id` is `tag:mcporigin.dev,2026:changes/<generatedAt>`, its title and text
give the counts, the moves between tiers, and whether the spec version or overlay changed, or that no
comparison was made; it links `/v0/changes.json`, which holds only the latest publication's rows.
The entries are carried on from the feed published before, which is served with `Cache-Control:
no-store`; `changes.json` is revalidated on every request (`max-age=0, must-revalidate`). It starts
again with this publication's entry alone on a 404; when it cannot be read or parsed; when an entry
is not of the shape written here (its `id` and time, a title, the link to `changes.json`, `text`
content); when, a comparison having been made, its newest entry is not of the publication compared
with (it is read again first); or when the file would be over the host's 25 MiB. Unlike
`history.json`, losing it loses only old summaries, so it does not stop the run.

### Manifest

So that a client can check that the files it fetched are the ones the publishing workflow produced.
`/v0/manifest.json` (named for what it is, and under `/v0/` with the files it lists) is
`{schemaVersion, specVersion, generatedAt, files}`: the three of the publication's
`/v0/origin.json`, and `files`, each `{path, sha256, size}`, sorted by `path`. `path` is the one
requested (`/v0/notable/0.json`), `sha256` the lower-case hex digest and `size` the number of bytes of
the file, after any transfer encoding is undone.

**What it covers.** Every file the deploy serves under `/v0/` and `/schema/`: the feed. Not the
manifest itself, nor its bundle. Every `path` is requested as it is written: each of its segments is
ASCII letters, digits, `.`, `_` and `-`, starting with a letter or digit. A file with another name,
an `.html` file (the host redirects it), one in `node_modules` (the host does not upload it) or one
at a path a function answers (`_routes.json`) is not listed around: no manifest is made. Nor is one
when a function answers the path of the manifest or of its bundle. Not the website (pages, scripts, `urlkey.js` included), `robots.txt`,
the sitemap or `/server-head/`. Not the responses of a function, which are made on request:
`/v0/lookup`, `/v0/servers` and `/v0/servers/{name}/versions/latest` (the pages under
`/v0/servers/pages/` are files, and covered). A client that needs a checked answer reads the files.

**The signature.** The workflow signs the manifest alone, with [Sigstore](https://www.sigstore.dev/)
cosign, keyless, and publishes the bundle as `/v0/manifest.json.sigstore.json`. There is no key of
mcporigin's: the certificate in the bundle names the workflow that signed, by the OIDC identity
GitHub Actions gave the run, and the signature is entered in Sigstore's public transparency log. A
client needs no account:

```sh
cosign verify-blob --bundle manifest.json.sigstore.json \
  --certificate-identity https://github.com/k-k1/mcporigin/.github/workflows/readings.yml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  manifest.json
```

It needs cosign **3.1.6 or later** (on the 2.x line, 2.6.6 or later). Before 3.1.3 and 2.6.5 a
bundle in the old format could pass without the identity being checked
([GHSA-fx35-mq7g-6g98](https://github.com/sigstore/cosign/security/advisories/GHSA-fx35-mq7g-6g98)),
and whoever serves the files chooses the bundle: what the workflow writes does not protect a client.

**What the signature trusts.** The workflow runs in three jobs. The one that builds the publication
makes the manifest. The one that signs is the only job that can obtain the workflow's identity: it
checks out nothing and runs no code of the repository, only a cosign binary of a pinned version and
digest, and it signs the manifest as the build job hands it over, without checking what it lists.
The one that deploys cannot sign; before deploying it checks that the files are those the signed
manifest lists. So a signature stands on the build as much as on the signing: whatever controls the
build job controls what is signed.

Then each file it reads must have the `sha256` its `path` has in the verified manifest; a file that
is not listed is not covered.

**What it proves, and what it does not.** A valid signature proves that this repository's workflow
published those bytes. It does not prove that a judgement is right, nor that the repository was not
compromised; it does not certify safety. Nor does it say that the publication is the latest: an
earlier manifest with its own files verifies too, so a client keeps the `generatedAt` it last
accepted and refuses an older one.

**Two publications.** The manifest and the bundle are both revalidated on every request, so neither
is answered from a cache unasked; a deploy between the two requests can still give one of each. The
other files may be a cached copy: those under `/v0/` for a few minutes (`max-age=300`), the schema
for an hour (`max-age=3600`). When the signature does not verify, or a file does not match, fetch
all of them again past the cache. A mismatch that stays is not to be used.

**When there is none.** Only a run that deploys signs. When the manifest cannot be made or signed,
the publication is deployed with neither file, and the run reports an error: one is never published
without the other, and both then answer 404. So too when the signed pair does not reach the deploy
job as it was signed. (When the files to deploy do not reach it as they were built, or are not those
of the signed manifest, nothing is deployed.) A client that requires verification treats that as
unverified, never as verified by an earlier manifest.

### Archive

Each run keeps its inputs, so that the series can be counted again when the rules change: the
Registry list as `sync` wrote it and the readings it was judged with. The overlay is not part of it
(it is in the repository), nor is the prominence list. There are two forms, in two buckets:

| Form | Where | What |
|---|---|---|
| `raw` | A **private** bucket, encrypted. | The two input files exactly as used. They hold what the Registry holds, URLs with tokens in them included, and the readings' unredacted URLs and error texts. Never published. |
| `redacted` | A public bucket of its own, `https://archive.mcporigin.dev`, dedicated to the public domain (CC0-1.0). | Of each server in the feed, what the feed says of its inputs, and nothing else. |

The redacted form is made from the feed's own objects, after Redaction, so it holds nothing that
the publication of that run does not. It is redacted by the rules of the run's `specVersion` and not
rewritten when they change.

**Layout**, the same in both buckets (the raw one also has `versions/`, below): `index.json`, and `runs/<time>.json.gz` for each run, `<time>`
being its `generatedAt` as `20261209T031700Z`. `index.json` is `{archiveVersion, form, runs}`, with
`archiveVersion` 1 and `form` `raw` or `redacted` (the public one adds `license` and `source`), and
`runs` oldest first, each `{generatedAt, runId, specVersion, overlayCommit, path, sha256, size}`:
`sha256` and `size` are of the object's bytes as stored (gzipped). `runId` and `overlayCommit` are
absent when unknown. A reader checks both figures. An object is created and never replaced (a
conditional write), read back, and only then listed; the index is written only over the content that
was read. A `runId` has one object: another attempt of a workflow run reads the Registry again, so it
is refused and a new run has to be started. Where an attempt stored the raw form and failed before
the public one, that run stays in the raw form only. An
attempt that failed before the index was written can leave an object that no index lists, which a
later attempt, with a time of its own, does not touch. Only what an index lists is the archive: it
lists each run once.

**Encryption.** Every object of the raw bucket is encrypted, so that a bucket made public by mistake
serves none of it: the eight bytes `MCPORAW1`, a 12-byte nonce, then AES-256-GCM of the gzipped JSON
with those eight bytes as additional data. The key is the repository's secret; the nonce is the first
12 bytes of HMAC-SHA-256, under the key, of `mcporigin raw nonce`, a zero byte and the gzipped JSON.
`sha256` and `size` are of the encrypted bytes. The raw index is not encrypted: it holds only what the
public one does, and the encrypted objects' figures. Objects and index there are written with
`Cache-Control: private, no-store`. The raw index has `keyId`, the first 16 bytes in hex of
HMAC-SHA-256, under the key, of `mcporigin raw key id`: an archive has one key, and a write or a
recount with another is refused before anything is written.

A run's object, gunzipped (the raw one decrypted first), is JSON with `archiveVersion`, `form` and `run` (`{generatedAt, runId,
specVersion, overlayCommit}`), and:

- `raw`: `registry`, the array `sync` wrote, and `readings`, the array of readings.
- `redacted`: `license`, `source` and `servers`, every server of the publication, in its order, as
  `{name, version, title, description, websiteUrl, status, updatedAt, remotes}`. Each remote of
  `remotes`, all of the Registry's in their order, is `{type, url}`, and for a judged remote that had
  a reading `readAt`, `auth` and `reading` as on a page (A remote). `variable` is `true` where the
  Registry's URL has a variable that redaction took out of `url` (one in a query), which the feed
  says in the details of H or R.

`archiveVersion` changes when a field is removed or changes meaning.

A run of the workflow archives only on the default branch and only while the repository variable
`ARCHIVE_ENABLED` is `true`; until then it says that it does not. While it is `true`, a missing
credential or a failed upload fails the run before the deploy, so that nothing is published whose
inputs are not kept. Nothing is removed by age.

**Versions snapshot.** The raw bucket also holds one more kind of object, apart from the runs: the
snapshot of every version of every server in the Registry up to a cutoff (History: backfill), from
which the backfill is made. It is not a run's input and has an index of its own, `versions/index.json`;
the runs' `index.json` and `runs/` are not changed by it (the one thing it does with them is to
read the index's `keyId`, below), and `archiveVersion` is not affected. It is in the raw form only: it holds the Registry's URLs as they are, so it is sealed as
every raw object is (Encryption), written with `Cache-Control: private, no-store`, and never
published, in any form. No public form is made. A stored object is read only sealed: a plain one is
refused even when the manifest describes it.

**One key for the raw bucket.** The manifest has a `keyId` as the runs' index has, and the bucket has
one object, `key-id.json` (`{keyId}`), created once with `If-None-Match`, which no run's object or
index depends on. A writer of either kind (a run's archive step, a snapshot's `put`) reads it first;
where it is absent it checks the key against the runs' index and the manifest, whichever exist (a
read only: it writes nothing to either), and creates it, and a writer that loses the creation reads the winner's and stops if its key differs. So
two writers with two keys on an empty bucket cannot both go on, and an archive made before the marker
gets it from the `keyId` it already has. A read (a rebuild, a recount) compares the key with the
`keyId` of the index it reads, as before. The formats of the runs' index and objects are unchanged.

**What is in the log.** The log of a run is public. An error of the walk or of reading a stored
snapshot names a page number, an HTTP status or what was wrong ("not a date and time"), and the
place of a version in the list: never the Registry's answer, a URL, a cursor, a name or a version,
and nothing of the manifest that was not checked first (its times, hash, counts and path have their
forms, or the manifest is refused).

The manifest is `{snapshotVersion, keyId, snapshots}`, with `snapshotVersion` 1 and `snapshots`
oldest first, each `{capturedAt, cutoff, source, path, sha256, size, versions, withoutRemotes}`:
`path` is `versions/<capturedAt>.json.gz` as `20261209T080000Z`, `sha256` and `size` are of the
stored (sealed) bytes, `versions` counts the entries and `withoutRemotes` those of them with no
remote. The last snapshot is the current one: the one a rebuild uses. The earlier ones are kept. A
reader checks size, hash and counts against the manifest, and opens an object only under a path of
that form.

The object, gunzipped and decrypted, is JSON `{snapshotVersion, capturedAt, cutoff, source,
versions}`. `capturedAt` is when the walk ended and `source` the Registry's base URL. `versions` is
every version the walk listed that was published before `cutoff`, in the Registry's own order, the
versions without a remote included (a server whose newer version dropped its remote has to leave
the later states). Each is `{name, version, title, description, websiteUrl, status, updatedAt,
remotes, publishedAt, statusChangedAt, isLatest}` as the Registry has it, `remotes` being `{type,
url}`. `isLatest`, `status` and `statusChangedAt` are as of `capturedAt`.

**The snapshot is written once, and changed only by an explicit update.** The object is created and
never replaced (a conditional write, `If-None-Match`), read back, and only then listed; the manifest
is written only over the content that was read (`If-Match` with a strong ETag: a weak one, which R2
gives a compressed answer, never matches, so requests ask for none) and read again on a conflict.
The same snapshot stored again changes nothing. Another one is refused while the manifest lists a
snapshot, unless the writer says it is an update (`mcporigin snapshot put --update`, the workflow's
`update` input); then it is added, as the newest, and the earlier ones stay. An update keeps the
cutoff of the snapshot it follows. The cutoff itself is not an input: it is the day the backfill ends
(`2026-12-09T00:00:00Z`, fixed in the program), no later than the capture, and `capture`, `put` and
the rebuild of a run refuse a snapshot of another one (`--any-cutoff` is for a local check); a
snapshot given as a local file to `backfill --snapshot` is not held to it. What the Registry
deletes or corrects later, a status set, a version removed, a remote changed, is not read by
any daily run: it enters the backfill only by a new capture and an update, and the update says how
many versions were added, removed and changed.

**Where the raw form may be.** The raw form is what the Registry holds, and the readings' own URLs
and error texts; some of those URLs hold tokens, which Redaction does not repeat. The repository is
public, and so are its workflow artifacts (anyone signed in can download them) and its Actions cache
(a workflow of a pull request from a fork can restore the base branch's). So:

- It may exist in the memory and the working directory of a run, which is deleted with it; in the
  private bucket of the archive, encrypted; and in the Actions cache, only encrypted with the same
  key and the same AES-256-GCM (`mcporigin cache seal`, `cache open`), never in the clear.
- It may not exist in a workflow artifact, whatever `ARCHIVE_ENABLED` says: not the Registry
  snapshot (`registry.json`), the judge's per-server results (`origin.json`) or the readings
  (`readings.json`), in any compression. An artifact holds what is published (`public`, `dist`,
  `history.json`) or what is derived from it after Redaction (`summary.json`, the candidate and
  review lists). A test of the workflow fails when an artifact path names a raw file.
- The cache of the readings is saved only by a run that has the key, which is a run of the default
  branch (compared exactly, by a step that has no secret) started by `schedule` or
  `workflow_dispatch` (by hand or by the Cron Trigger), and only after its own seal succeeded: a file the restore left is not saved again. A run without the
  key (a fork's, another branch's, a branch whose name differs only in case) saves none. An entry
  that cannot be opened (not encrypted, another key, damaged) is reported and not used, and the
  run starts with no readings: they are taken again on the schedule of Readings, with the same
  limits per host.
- One exception, once: when no sealed entry could be restored (there is none, or its download
  failed), a run whose key is set and valid (the cache step says so, before it looks at any file;
  the gate only says the branch and the event fit) restores the readings of the cache the workflow
  kept before, which held them in the clear, checks them, and saves them sealed. A sealed entry that
  was restored but cannot be opened does not lead to it: the run starts with no readings. A run
  whose key is missing or invalid never restores them, and never saves one in the clear. Once a
  sealed entry is saved, the owner deletes the former ones (README, Archive).

### Versions

`schemaVersion` changes when a field is removed or changes meaning; adding an optional field does
not change it. A client should ignore fields it does not know.

Adding `/v0/by-url/`, `/v0/lookup`, the Registry-shaped `/v0/servers/{name}/versions/latest` and
`notable` in `origin.json` changed no existing field, so `schemaVersion` stays 3.

Adding `/v0/shortlist.json` and `shortlist` in `origin.json` (spec `0.5-draft`) changed no
existing field, so `schemaVersion` stays 3.

Counting the overlay's shared platforms as suffixes (spec `0.6-draft`) changed values, not fields:
`hostDomain` and `issuerDomain` of a tenant name its subdomain, and a name on an IP wildcard
platform is an IP literal with neither, so `schemaVersion` stays 3.

Giving `not-read` only to remotes that are read (spec `0.7-draft`) changed values, not fields:
unread remotes that no run reads moved to `status-not-active` or `issuer-unknown`, whose
conditions widened to hold them, and no remote changed tier. `schemaVersion` stays 3.

Adding `unconfirmedBy` to a remote (pages, shards, the catalog and the Functions' answers, which
return an entry as stored) changed no existing field either: it is an optional field, present
only on an `unconfirmed` remote, so `schemaVersion` stays 3.

Adding `relativeTo.registrableDomain` (spec `0.8-draft`) changed no existing field: it is an
optional field beside `domain`, so `schemaVersion` stays 3.

Listing by prominence only within the top 10,000 (spec `0.9-draft`) changed which remotes the
shortlist holds and the value of `top`, not fields, and no remote changed tier. `schemaVersion`
stays 3.

Keeping `i` and `l` apart in a `commonWord` term's disguised affixes (spec `0.10-draft`) changed
values, not fields: such remotes no longer fail L. `schemaVersion` stays 3.

Passing C for a `websiteUrl` on a user's page of an organisation's domain (spec `0.11-draft`)
changed values, not fields: such remotes no longer fail C and take their tier from the other facts.
`schemaVersion` stays 3.

Making platform accounts `unconfirmed` (spec `0.13-draft`) added the value `platform-account` to
`unconfirmedBy` and changed values: such remotes have no `relativeTo` any more. No field changed, so
`schemaVersion` stays 3. A client that checks `unconfirmedBy` against a closed list needs the new
value.

Adding the archive and `/v0/history-current.json` (spec `0.18-draft`, which follows `0.17-draft`, the
accounts named in the path) added files and the value `rejudge` of a row's `source`, and changed no
fact or tier, so `schemaVersion` stays 3.

Listing integrators (spec `0.19-draft`, which follows `0.18-draft`, the archive) added the value `integrator` to C's `match` and its field
`integrator`, and the field `namedAfterOthers` to the namespace review, outside the feed. It changed
values: a remote of an integrator's namespace is `third-party` (or `warning`) instead of `first-party`
or `unconfirmed`, and has no `relativeTo`. `schemaVersion` stays 3. A client that checks C's `match`
against a closed list needs the new value.

Listing a platform whose first segment names a listing (spec `0.22-draft`, which follows `0.21-draft`)
allowed an `own` item of a `pathAccount` entry to be a plain segment without `@`, or `/` (the root, or the
prefix alone), and added the optional entry field `exact` (a field of the entry, not an `own` item), in the overlay, outside the feed. It changed
values: the 42 remotes of `com.jojapi` that are not its own and do not fail C are `unconfirmed`
(`platform-account`) instead of `first-party`, and have no `relativeTo`; the 5 that fail C stay
`third-party`. `schemaVersion` stays 3.

Declaring a segment before the account of a path-account platform (spec `0.20-draft`, which follows
`0.19-draft`) added the optional entry field `prefix` to the overlay, outside the feed, and changed
values: the remotes of `jp.yomitasu` that are not its own are `unconfirmed` (`platform-account`)
instead of `first-party`, and have no `relativeTo`. The three integrators it lists as well change
`first-party` or `unconfirmed` remotes to `third-party`. `schemaVersion` stays 3.

Listing `ai.sprites` and `com.hasdata` as integrators (spec `0.21-draft`, which follows `0.20-draft`) changed values,
not fields: 38 of their remotes are `third-party` instead of `first-party` and have no `relativeTo`. `schemaVersion` stays 3.

Counting accounts named in the path (spec `0.17-draft`) changed values, not fields: such remotes
are `unconfirmed` (`platform-account`) and have no `relativeTo`. `schemaVersion` stays 3.

Adding `/v0/history-backfill.json` (spec `0.16-draft`) added a file and the optional row field
`statusAssumed`, and changed no fact or tier, so `schemaVersion` stays 3.

Adding recovered rows to the history (spec `0.15-draft`) added the optional row field `recovered`
and changed no fact or tier, so `schemaVersion` stays 3.

Adding `/v0/history.json` (spec `0.14-draft`) added a file and changed no existing field, fact or
tier, so `schemaVersion` stays 3.

Shared platforms on an organisation's domain (spec `0.12-draft`) changed values, not fields:
`hostDomain` and `issuerDomain` of a customer's host name the customer's domain, and the facts and
tier follow. `schemaVersion` stays 3.

Adding `warningBy` to a remote (spec `0.23-draft`, which follows `0.22-draft`: pages, shards, the
catalog, `notable.json` and the Functions' answers) changed no existing field, fact or tier: it is an
optional field, present only on a `warning` remote, so `schemaVersion` stays 3. The schema refuses it
on another tier but does not require it on a `warning`, so that an answer published before (a cached
one, say) still validates.
`0.23-draft` also added `/v0/urlkeys.json` (test data, CC0; see Layout) and `/v0/changes.json` and
`/v0/changes.atom` (see Changes), and changed no existing field, fact or tier either, so
`schemaVersion` stays 3. No publication was made under `0.23-draft`: `0.24-draft` is the first
published version with these files and `warningBy`.

Adding `/v0/manifest.json` and its Sigstore bundle (spec `0.24-draft`, which follows `0.23-draft`)
added two files and changed no existing field, fact or tier, so `schemaVersion` stays 3.

Adding `overlay` to the rows of the history added an optional field of a row and changed no fact, tier
or rule, so `specVersion`, `schemaVersion` and `historyVersion` stay: a new `specVersion` would be
marked in every chart as a change of rules.

Splitting the notable list (spec `0.25-draft`) removed `/v0/notable.json` and, from `origin.json`, the
optional `notable` that sized it; `/v0/notable/<n>.json` and the optional `notableParts` replace them.
No field of a server, a remote or a publication's shared `info` was removed or changed meaning, and
`schemaVersion` 3 never promised `notable`, so `schemaVersion` stays 3: a new one would stop every
client that checks it, most of which never read this list. A client of the old file gets a 404, not a
part of the list that looks whole.

`schemaVersion` 3 (spec `0.4-draft`) removed `/api.json`, which the catalog's parts and the list
in `origin.json` replace, and removed `version`, `websiteUrl` and the facts' values and details
from `notable.json`; its facts are now results by letter, as in the catalog.

### Redaction

The feed never republishes a query string's values. Some publishers put a token in a remote's
URL (`?token=…`); the Registry publishes it, but mcporigin does not repeat it. Every URL in the
feed (remote, `websiteUrl`, issuer) is published without userinfo or fragment and with every
query value replaced by `…`, keys kept (`?token=…&x=…`); a query item without `=` is replaced
whole. A scheme-relative URL (`//user:secret@host/…`) loses its userinfo the same way. A URL that
still does not have the shape `$defs/redactedUrl` describes (a backslash, a single-slash
`https:/user@host`, any other scheme without `//`) is published as `…`.

Every URL's path segments and query keys are judged too, percent-decoded (up to three times, a
malformed escape left as it is) so that an escape cannot hide a shape; the decoded text is only
judged, never published. A segment or key that may be a credential is replaced whole by `…`
(`https://h.example/api/apps/…/functions/mcp`, `?…`). It may be one when, decoded, it holds:

- a known credential prefix followed by at least 16 token characters (letters, digits, `_`, `.`,
  `-`) of which one is a digit, the prefix at the start or after a character that is not a letter
  or digit: `sk-`, `sk_live_`, `sk_test_`, `rk_live_`, `rk_test_`, `ghp_`, `gho_`, `ghu_`, `ghs_`,
  `ghr_`, `github_pat_`, `glpat-`, `xoxa-`, `xoxb-`, `xoxp-`, `xoxr-`, `xoxs-`, `xapp-`, `AKIA`,
  `ASIA`, `AIza`, `ya29.`, `hf_`, `npm_`, `pplx-`, `gsk_`, `shpat_`, `shpss_`, `sq0atp-`, `sq0csp-`,
  `SG.`, `r8_`, `tvly-`, `lin_api_`, `ntn_`, `dop_v1_`;
- a JSON Web Token: `eyJ` and at least 8 base64url characters, a `.`, and at least 8 more;
- a run of 16 or more ASCII letters and digits in which six times the number of digit switches is
  at least the run's length; a digit switch is a pair of neighbouring characters of which exactly
  one is a digit (hex and base36 keys and ids);
- a run of 20 or more with an upper-case letter, a lower-case letter and a digit, in which three
  times the number of case switches is at least the run's length; a case switch is a pair of
  neighbouring characters of which exactly one is an upper-case letter, the other a lower-case
  letter or a digit (`A1` and `Ab` count, `a1` does not) (base62 keys);
- or, between two `/` (an encoded one, or one in a word of text), the runs concatenated with words
  left out, 20 or more characters that meet either of the last two conditions (a key split by `-`,
  `_` or `.`: a UUID, a base64url key). A word is three letters or more in lower case, or with
  only the first upper case (`app`, `audit`, `Opus`).

The counts are whole numbers compared as written, with no rounding and no window: the switches
are counted over the whole run, so a run whose switches cluster in one part (`aaaaaaaaaaaa1b2c3d`)
meets the condition as well as one whose switches are spread out.

The rule is deliberately broad: an id that looks like a key is lost rather than a key published.
Ids are not told from keys, so hexadecimal object ids, UUIDs and the like are replaced too. On
random keys of 32 characters it misses about 0.1% of hex and 1% of base36, base62 and base64url
ones; on keys of 16 to 20 characters it misses more (a third of base62 keys of 16, and half of the
base64url keys of 16 or 20 that have a `-` or `_` in them), and a key of letters only or digits only is not recognised. Calibrated on
a sync of the Registry of 2026-12-06 and the daily readings of that day: it replaced segments in
72 of 60,057 remotes, 26 of 48,524 `websiteUrl`s and 2 of 112 issuers, and a word in 4 of 58,635
descriptions. All were ids (24 documentation-site UUIDs, object ids of app builders, generated
benchmark ids, a 64-hex widget id, Atlassian's tenant id), addresses and hashes, but one: a signed
token in a remote's path. It changed no tier and no title. Words that read as names (`Bookstore4Agents`, `PresiTracker2027`, `SharePointListsTools`,
`claude-opus-4-5-20251101`) and lists (`AC04/AM04/BE04`) are kept.

The issuer is a URL like any other: its published form loses an opaque path segment too (Atlassian's
issuer has a 32-character tenant id), while the issuer's host, which R compares, is kept. A client
that needs the issuer verbatim reads it from the authorization server's metadata, as it has to
before sending a token anyway. Hosts are never redacted: the facts are about them.

A publisher can paste the same URL into its `title` or `description`. Those texts are not parsed
for URLs: a word (split at white space) is replaced whole by `…` when, percent-decoded, it holds a
scheme separator `://`, userinfo (an `@` with a `:` or `//` before it and anything after it,
whatever the host: `user:pass@host`, `//name@host`, `//p@localhost`), a query or fragment with a
value (a `?` or `#` followed later in the word by `=`), a fragment of a URL-like word (a `#` after a `.` or a
`/`, with something after it: `h.example/x#y`), or anything that may be a credential by the rule
for path segments. Ordinary words stay: `#1`, `C#`, `$0.01/query`, `ibl.ai/agent-chat`,
`X/Twitter`, and e-mail addresses, which are not secrets and which the Registry publishes. Public
addresses and digests written in a description (a `0x…` address, a 64-hex hash) are replaced too.
White space in a text that needed redaction is collapsed to single spaces.

Reading errors are published only as their kind: their text carries URLs and, for transport
errors, the reader's own address.
