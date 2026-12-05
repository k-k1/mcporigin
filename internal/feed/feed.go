// Package feed builds and writes mcporigin's published feed (SPEC.md, Feed): pages shaped like the
// Registry's generic API, with each server's facts under _meta["dev.mcporigin/origin"], and the
// whole set in one file. Everything in it is computed from the same inputs as judge; no URL is
// published without RedactURL.
package feed

import (
	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// SchemaVersion is the version of schema/feed.schema.json. It changes when a field is removed or
// changes meaning; adding an optional field does not change it.
const SchemaVersion = 1

// SpecVersion is the version of SPEC.md the feed is computed by; SPEC.md states the same value.
const SpecVersion = "0.1-draft"

// Meta keys, as the Registry names its own.
const (
	OfficialKey = "io.modelcontextprotocol.registry/official"
	OriginKey   = "dev.mcporigin/origin"
)

// Info describes one publication of the feed.
type Info struct {
	SchemaVersion int         `json:"schemaVersion"`
	SpecVersion   string      `json:"specVersion"`
	GeneratedAt   string      `json:"generatedAt"`
	Overlay       OverlayInfo `json:"overlay"`
	Servers       int         `json:"servers"`
	Remotes       int         `json:"remotes"`
	PageSize      int         `json:"pageSize,omitempty"`
	Pages         int         `json:"pages,omitempty"`
}

// OverlayInfo identifies the overlay the feed was judged with.
type OverlayInfo struct {
	SHA256 string `json:"sha256"`
	Commit string `json:"commit,omitempty"`
}

// Server is one entry of a page: the Registry's shape, with mcporigin's _meta.
type Server struct {
	Server ServerJSON `json:"server"`
	Meta   ServerMeta `json:"_meta"`
}

// ServerJSON is the subset of the Registry's server.json that mcporigin keeps. Clients that need
// the rest (packages, variables, headers) read it from the Registry by name and version.
type ServerJSON struct {
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Title       string       `json:"title,omitempty"`
	Description string       `json:"description,omitempty"`
	WebsiteURL  string       `json:"websiteUrl,omitempty"`
	Remotes     []RemoteJSON `json:"remotes"`
}

type RemoteJSON struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

type ServerMeta struct {
	Official Official `json:"io.modelcontextprotocol.registry/official"`
	Origin   Origin   `json:"dev.mcporigin/origin"`
}

// Official repeats what the Registry said about the entry when it was listed.
type Official struct {
	Status    string `json:"status"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	IsLatest  bool   `json:"isLatest"`
}

// Origin is mcporigin's annotation of one server version.
type Origin struct {
	SchemaVersion int            `json:"schemaVersion"`
	Name          string         `json:"name"`
	Version       string         `json:"version"`
	Remotes       []RemoteOrigin `json:"remotes"`
}

// RemoteOrigin is the judgement of one remote, identified by its index in the Registry's
// remotes[] together with the server's name and version.
type RemoteOrigin struct {
	Index      int         `json:"index"`
	URL        string      `json:"url"`
	Tier       string      `json:"tier"`
	RelativeTo *RelativeTo `json:"relativeTo,omitempty"`
	Auth       judge.Auth  `json:"auth"`
	Facts      judge.Facts `json:"facts"`
	Reasons    []string    `json:"reasons,omitempty"`
	ReadAt     string      `json:"readAt,omitempty"`
	Reading    *Outcome    `json:"reading,omitempty"`
}

// RelativeTo is what a first-party tier is relative to: an overlay organisation or a namespace
// domain. SPEC.md requires a client to show it.
type RelativeTo struct {
	Organisation string `json:"organisation,omitempty"`
	Name         string `json:"name,omitempty"`
	Domain       string `json:"domain,omitempty"`
}

// Outcome is what a reading's first request got: the HTTP status, and where and how it stopped.
type Outcome struct {
	Status int           `json:"status,omitempty"`
	Error  *OutcomeError `json:"error,omitempty"`
}

type OutcomeError struct {
	Stage  string `json:"stage"`
	Kind   string `json:"kind"`
	Status int    `json:"status,omitempty"`
}

// Build judges every streamable-http remote of every entry and returns the entries that have one,
// in the order given. Readings are keyed by the raw remote URL, as read stores them.
func Build(entries []registry.Entry, ov *overlay.Overlay, readings map[string]*reading.Reading) []Server {
	var out []Server
	for _, e := range entries {
		s := Server{
			Server: ServerJSON{
				Name: e.Name, Version: e.Version, Title: e.Title, Description: e.Description,
				WebsiteURL: RedactURL(e.WebsiteURL), Remotes: []RemoteJSON{},
			},
			Meta: ServerMeta{
				Official: Official{Status: e.Status, UpdatedAt: e.UpdatedAt, IsLatest: true},
				Origin:   Origin{SchemaVersion: SchemaVersion, Name: e.Name, Version: e.Version},
			},
		}
		for i, rem := range e.Remotes {
			s.Server.Remotes = append(s.Server.Remotes, RemoteJSON{Type: rem.Type, URL: RedactURL(rem.URL)})
			if rem.Type != "streamable-http" {
				continue
			}
			s.Meta.Origin.Remotes = append(s.Meta.Origin.Remotes, judgeRemote(e, i, rem, ov, readings[rem.URL]))
		}
		if len(s.Meta.Origin.Remotes) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func judgeRemote(e registry.Entry, index int, rem registry.Remote, ov *overlay.Overlay, rd *reading.Reading) RemoteOrigin {
	// The judgement sees the reading as it may be published: an issuer is redacted like any URL,
	// and an error is reduced to its kind, because both reach facts' details and reasons.
	var safe *reading.Reading
	var outcome *Outcome
	if rd != nil {
		c := *rd
		c.URL = RedactURL(rd.URL)
		c.Issuer = RedactURL(rd.Issuer)
		c.PRMURL, c.Resource, c.AuthorizationServers = "", "", nil
		if len(rd.AuthorizationServers) > 0 {
			c.AuthorizationServers = []string{""} // only their presence is judged
		}
		outcome = &Outcome{Status: rd.Status}
		if stage, kind, status := reading.ErrorKind(rd.Error); kind != "" {
			outcome.Error = &OutcomeError{Stage: stage, Kind: kind, Status: status}
			c.Error = kind
		}
		safe = &c
	}
	res := judge.Judge(e, rem, ov, safe)
	ro := RemoteOrigin{
		Index: index, URL: RedactURL(rem.URL), Tier: res.Tier, Auth: res.Auth,
		Facts: res.Facts, Reasons: res.Reasons, ReadAt: res.ReadAt, Reading: outcome,
	}
	if res.Tier == judge.TierFirstParty {
		if res.Facts.O.Result == judge.Pass {
			ro.RelativeTo = &RelativeTo{Organisation: res.Facts.O.Organisation, Name: res.RelativeTo}
		} else {
			ro.RelativeTo = &RelativeTo{Domain: res.RelativeTo}
		}
	}
	return ro
}

// CatalogServer is one server in api.json: what a catalog lists, flat, without the Registry's
// nesting and without anything a page already repeats. SPEC.md, Feed, says why.
type CatalogServer struct {
	Name       string          `json:"name"`
	Version    string          `json:"version"`
	Title      string          `json:"title,omitempty"`
	WebsiteURL string          `json:"websiteUrl,omitempty"`
	Status     string          `json:"status"`
	Remotes    []CatalogRemote `json:"remotes"`
}

// CatalogRemote is one remote in api.json: the facts are reduced to their results.
type CatalogRemote struct {
	Index      int         `json:"index"`
	URL        string      `json:"url"`
	Tier       string      `json:"tier"`
	RelativeTo *RelativeTo `json:"relativeTo,omitempty"`
	Auth       judge.Auth  `json:"auth"`
	Results    string      `json:"results"`
	ReadAt     string      `json:"readAt,omitempty"`
}

// Catalog returns s as api.json lists it.
func Catalog(s Server) CatalogServer {
	c := CatalogServer{
		Name: s.Server.Name, Version: s.Server.Version, Title: s.Server.Title, WebsiteURL: s.Server.WebsiteURL,
		Status: s.Meta.Official.Status, Remotes: make([]CatalogRemote, len(s.Meta.Origin.Remotes)),
	}
	for i, r := range s.Meta.Origin.Remotes {
		c.Remotes[i] = CatalogRemote{
			Index: r.Index, URL: r.URL, Tier: r.Tier, RelativeTo: r.RelativeTo, Auth: r.Auth,
			Results: Results(&r.Facts), ReadAt: r.ReadAt,
		}
	}
	return c
}

// Results encodes the seven facts' results in the order N H R O C L S, one character each:
// "p" pass, "f" fail, "u" unknown, "-" n/a. "ppp-ppp" reads: R is n/a, everything else passes.
func Results(f *judge.Facts) string {
	b := make([]byte, 0, 7)
	for _, x := range []judge.Fact{f.N, f.H, f.R, f.O, f.C, f.L, f.S} {
		switch x.Result {
		case judge.Pass:
			b = append(b, 'p')
		case judge.Fail:
			b = append(b, 'f')
		case judge.NA:
			b = append(b, '-')
		default:
			b = append(b, 'u')
		}
	}
	return string(b)
}
