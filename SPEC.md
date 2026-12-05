# mcporigin specification (draft)

This document defines the facts mcporigin computes for each remote of each Registry server version,
and the tier derived from them. It is the contract: implementations, in this repository or in a
client that re-checks, follow it.

## Inputs

- **The Registry entry.** `server.name`, `title`, `description`, `websiteUrl`, `remotes[]`
  (`type`, `url`, `variables`), and `_meta["io.modelcontextprotocol.registry/official"].status`.
  Text under `io.modelcontextprotocol.registry/publisher-provided` is never an input. It is the
  publisher's own claim.
- **The overlay** (`overlay/organisations.json`).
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

Only `streamable-http` remotes are read. A remote whose host contains a variable is not read, and
every fact that needs the host is `unknown`.

## Definitions

- **Registrable domain**: eTLD+1 by the Public Suffix List, **private section included**. So
  `x.vercel.app` is its own registrable domain, never `vercel.app`'s.
- **Namespace domain D**: for a reverse-DNS namespace, the part of `server.name` before `/`, read
  in reverse (`com.figma.mcp` gives `mcp.figma.com`). An `io.github.<account>` namespace proves a
  GitHub account and has no D.
- **Within D**: the host equals D, or ends with `.` followed by D.

## Facts

Each fact is `pass`, `fail`, `unknown` or `n/a`, with the values it was computed from.

| Fact | `pass` when |
|---|---|
| **N** namespace | The namespace is reverse-DNS, so D exists. |
| **H** host | The URL scheme is `https`, the host is not an IP literal, and the host is within D. |
| **R** issuer | The issuer's host has the same registrable domain as the remote's host; or both registrable domains belong to one overlay organisation; or the issuer is a delegated identity provider in the overlay. `n/a` only when the remote answered 2xx without a token and publishes no PRM; a remote that was not reached, or answered anything else without a challenge, leaves R `unknown`. A delegated identity provider matches by containment (the issuer's host is within one of its domains), because providers such as Supabase give each customer a subdomain of a public suffix. A fail means the token comes from another party than the server: the shape of a server that collects tokens for a service it is not. |
| **O** organisation | The namespace, the remote's registrable domain and the issuer's registrable domain all belong to one overlay organisation. An `io.github.*` namespace belongs to an organisation only when the overlay lists it under `github`. |
| **C** brand claim | `fail` (a claim from outside) when what the entry says it *is* names an organisation whose domains do not include the remote's registrable domain: a brand term in the server part of the name (after `/`) or in `title`, as a whole word, case-insensitive; or a `websiteUrl` on one of the organisation's domains. A term marked `commonWord` (such as "Linear") is matched in the server part of the name only. The namespace is not searched (it is a domain, which H and L judge: `app.vercel.x` names its host platform), nor the description (a vendor's own server names the services it works with). |
| **L** look-alike | `fail` when the namespace domain's or the host's registrable domain is not an organisation's but is confusable with one: an IDN label the organisation does not list; an edit distance of 1 from an organisation's label of five characters or more; or a brand term inside another registrable domain's label. Thresholds are to be calibrated on the full Registry. |
| **S** status | The Registry status is `active`. `deprecated` and `deleted` are reported as such. |

## Authentication

Independently of the tier, each read remote carries how a client authenticates to it, as far as an
unauthenticated reading shows:

| `auth.kind` | When |
|---|---|
| `oauth` | The remote challenges with `Bearer`, or publishes a PRM. `auth.issuer`, `auth.s256` and `auth.registration` (`cimd`, `dcr`) come from the selected issuer's metadata; `auth.metadataValid` is false when no listed authorization server published valid metadata. |
| `none` | It answered 2xx without a token and publishes no PRM. |
| `other` | It answered 401 or 403 without a `Bearer` challenge: an API key or another scheme. |
| `unknown` | Not read, not reached, or any other answer. |

`auth` describes the server, not who runs it: an `oauth` server can be in any tier.

## Tiers

The first tier whose condition holds:

| Tier | Condition |
|---|---|
| `warning` | L fails; or S is `deleted`; or R fails; or the URL is not `https` or its host is an IP literal |
| `third-party` | C fails |
| `first-party` | S is `active`, and (N, H and R pass or R is `n/a`) or O passes |
| `unconfirmed` | anything else, including every `deprecated` entry and every remote not yet read |

A client must show which domain or organisation a `first-party` tier is relative to. The tier
describes bindings, not reputation.

## Readings

- No credentials, no sign-in, no tool calls. A User-Agent names mcporigin and links here.
- One reading per host at a time, a second between readings of the same host, and at most 20
  remotes of one host per run. A reading is about four requests.
- Remotes are re-read by class: those of an overlay organisation daily, first-party candidates
  (N and H pass) weekly, the rest monthly. Within a class, never-read first, then oldest.
- Each reading records its time. A fact computed from a reading carries that time.
- Errors are published as a kind ("timeout", "connection refused", "TLS certificate not valid
  for the host"), never as the transport's message, which carries the reader's own address.

## What first-party does and does not filter

On 2026-12-06 the Registry held 59,971 streamable-http remotes, and 35,625 of the active ones
passed N and H: most publishers run their own server on their own domain. So `first-party` alone
does not separate well-known services from everything else; it separates "run by whoever
published it" from "run by someone else". The organisations in the overlay, and the brand claims
and look-alikes measured against them, are what pick out the services people mean.

## Feed

Published as static files, in two shapes:

- `/v0/servers`: the Registry's generic API, with each entry's
  `_meta["dev.mcporigin/origin"]` holding the facts, the readings and the tier for each remote.
- `/api.json`: the whole set in one file.

The exact object is defined by `schema/feed.schema.json`, which is not written yet.

The feed never republishes a query string's values. Some publishers put a token in a remote's
URL (`?token=…`); the Registry publishes it, but mcporigin does not repeat it. A remote is
identified in the feed by the server's name, its version and the remote's index, and its URL is
published with every query value replaced by `…`.
