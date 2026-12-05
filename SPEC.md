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
  3. the authorization server metadata (RFC 8414, then OpenID Connect discovery) of the first
     listed authorization server whose document states the issuer it was fetched for.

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
| **R** issuer | The issuer's host has the same registrable domain as the remote's host, or is a delegated identity provider in the overlay. `n/a` when the remote does not challenge for OAuth. |
| **O** organisation | The namespace, the remote's registrable domain and the issuer's registrable domain all belong to one overlay organisation. An `io.github.*` namespace belongs to an organisation only when the overlay lists it under `github`. |
| **C** brand claim | `fail` (a claim from outside) when `title`, the name, `description` or `websiteUrl` contains an organisation's brand term (as a whole word, case-insensitive) or domain, and the remote's registrable domain is not one of that organisation's. A term marked `commonWord` (such as "Linear") is matched in the name and `title` only. |
| **L** look-alike | `fail` when the namespace domain's or the host's registrable domain is not an organisation's but is confusable with one: an IDN label the organisation does not list; an edit distance of 1 from an organisation's label of five characters or more; or a brand term inside another registrable domain's label. Thresholds are to be calibrated on the full Registry. |
| **S** status | The Registry status is `active`. `deprecated` and `deleted` are reported as such. |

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

- At most a few requests per host per day, with a User-Agent that names mcporigin and links here.
- No credentials, no sign-in, no tool calls.
- Each reading records its time. A fact computed from a reading carries that time.

## Feed

Published as static files, in two shapes:

- `/v0/servers`: the Registry's generic API, with each entry's
  `_meta["dev.mcporigin/origin"]` holding the facts, the readings and the tier for each remote.
- `/api.json`: the whole set in one file.

The exact object is defined by `schema/feed.schema.json`, which is not written yet.
