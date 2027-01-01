// Package feed builds and writes mcporigin's published feed (SPEC.md, Feed): pages shaped like the
// Registry's generic API, with each server's facts under _meta["dev.mcporigin/origin"], and the
// whole set in one file. Everything in it is computed from the same inputs as judge; no URL is
// published without RedactURL.
package feed

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// SchemaVersion is the version of schema/feed.schema.json. It changes when a field is removed or
// changes meaning; adding an optional field does not change it.
const SchemaVersion = 3

// SpecVersion is the version of SPEC.md the feed is computed by; SPEC.md states the same value.
const SpecVersion = "0.25-draft"

// Meta keys, as the Registry names its own.
const (
	OfficialKey = "io.modelcontextprotocol.registry/official"
	OriginKey   = "dev.mcporigin/origin"
)

// DataLicense is the licence the feed is published under (LICENSE-DATA), and DataSource the
// Registry it enriches, whose data is itself dedicated to the public domain under CC0 1.0.
const (
	DataLicense = "CC0-1.0"
	DataSource  = "https://registry.modelcontextprotocol.io"
)

// Info describes one publication of the feed.
type Info struct {
	SchemaVersion int         `json:"schemaVersion"`
	SpecVersion   string      `json:"specVersion"`
	GeneratedAt   string      `json:"generatedAt"`
	Overlay       OverlayInfo `json:"overlay"`
	// License and Source are optional, so a feed without them still has the same schemaVersion.
	License  string `json:"license,omitempty"`
	Source   string `json:"source,omitempty"`
	Servers  int    `json:"servers"`
	Remotes  int    `json:"remotes"`
	PageSize int    `json:"pageSize,omitempty"`
	Pages    int    `json:"pages,omitempty"`
	// DeletedOmitted is set in the notable list's parts only: the notable remotes of deleted servers
	// the whole list leaves out, the same in every part.
	DeletedOmitted *int `json:"deletedOmitted,omitempty"`
	// Catalog is set in v0/origin.json only: the parts of the catalog, in order.
	Catalog []CatalogPart `json:"catalog,omitempty"`
	// NotableParts is set in v0/origin.json only: the parts of the notable list, in order.
	NotableParts []NotablePart `json:"notableParts,omitempty"`
	// Shortlist is set in v0/origin.json only, when shortlist.json is published.
	Shortlist *ShortlistInfo `json:"shortlist,omitempty"`
}

// NotablePart names one file of the notable list (SPEC.md, The catalog): its path, how many servers
// and remotes it lists and its size.
type NotablePart struct {
	Path    string `json:"path"`
	Servers int    `json:"servers"`
	Remotes int    `json:"remotes"`
	Bytes   int    `json:"bytes"`
}

// CatalogPart names one file of the catalog (SPEC.md, The catalog): its path, how many servers
// it holds and its size, so a client can find every part and say what it is about to load.
type CatalogPart struct {
	Path    string `json:"path"`
	Servers int    `json:"servers"`
	Bytes   int    `json:"bytes"`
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
	SchemaVersion  int             `json:"schemaVersion"`
	Name           string          `json:"name"`
	Version        string          `json:"version"`
	Remotes        []RemoteOrigin  `json:"remotes"`
	RegistryDNSKey *RegistryDNSKey `json:"registryDNSKey,omitempty"`
}

// RegistryDNSKey records where and when a Registry publishing key was observed.
type RegistryDNSKey struct {
	Domain    string `json:"domain"`
	CheckedAt string `json:"checkedAt"`
}

// RemoteOrigin is the judgement of one remote, identified by its index in the Registry's
// remotes[] together with the server's name and version.
type RemoteOrigin struct {
	Index        int         `json:"index"`
	URL          string      `json:"url"`
	URLUnchanged bool        `json:"urlUnchanged,omitempty"`
	Tier         string      `json:"tier"`
	RelativeTo   *RelativeTo `json:"relativeTo,omitempty"`
	Auth         judge.Auth  `json:"auth"`
	Facts        judge.Facts `json:"facts"`
	Reasons      []string    `json:"reasons,omitempty"`
	// UnconfirmedBy is present exactly when Tier is unconfirmed (SPEC.md, Tiers).
	UnconfirmedBy string `json:"unconfirmedBy,omitempty"`
	// WarningBy is present exactly when Tier is warning (SPEC.md, Tiers).
	WarningBy string   `json:"warningBy,omitempty"`
	ReadAt    string   `json:"readAt,omitempty"`
	Reading   *Outcome `json:"reading,omitempty"`
	// Overlay is for the history's counts (CountOverlay) and is not published.
	Overlay judge.OverlayMatch `json:"-"`
}

// RelativeTo is what a first-party tier is relative to: an overlay organisation or a namespace
// domain. SPEC.md requires a client to show it.
type RelativeTo struct {
	Organisation string `json:"organisation,omitempty"`
	Name         string `json:"name,omitempty"`
	Domain       string `json:"domain,omitempty"`
	// RegistrableDomain is Domain's registrable domain (SPEC.md, Definitions), for a client to
	// look up in a ranking of its own choosing. No ranking decides it or whether it is there.
	RegistrableDomain string `json:"registrableDomain,omitempty"`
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
	return BuildWith(entries, ov, func(e, i int) *reading.Reading { return readings[entries[e].Remotes[i].URL] })
}

// BuildWith is Build with the reading of each remote given by its place: of(e, i) is the reading of
// entries[e].Remotes[i], or nil. The redacted form of the archive keeps readings by place, because
// two remotes can have one URL once redacted (SPEC.md, Archive).
func BuildWith(entries []registry.Entry, ov *overlay.Overlay, of func(e, i int) *reading.Reading) []Server {
	var out []Server
	read := judge.ReadURLs(entries)
	for ei, e := range entries {
		if s, ok := BuildEntry(e, ov, func(i int) *reading.Reading { return of(ei, i) }, read); ok {
			out = append(out, s)
		}
	}
	return out
}

// BuildEntry judges one entry of a list whose read set is read; of(i) is the reading of its remote
// i. It says false for an entry that is not published: one without a streamable-http remote.
func BuildEntry(e registry.Entry, ov *overlay.Overlay, of func(i int) *reading.Reading, read judge.ReadSet) (Server, bool) {
	s := Server{
		Server: ServerJSON{
			Name: e.Name, Version: e.Version, Title: RedactText(e.Title), Description: RedactText(e.Description),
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
		s.Meta.Origin.Remotes = append(s.Meta.Origin.Remotes, judgeRemote(e, i, rem, ov, of(i), read))
	}
	return s, len(s.Meta.Origin.Remotes) > 0
}

func judgeRemote(e registry.Entry, index int, rem registry.Remote, ov *overlay.Overlay, rd *reading.Reading, read judge.ReadSet) RemoteOrigin {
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
	res := judge.Judge(e, rem, ov, safe, read)
	publicURL := RedactURL(rem.URL)
	ro := RemoteOrigin{
		Index: index, URL: publicURL, URLUnchanged: publicURL != "" && publicURL == rem.URL,
		Tier: res.Tier, Auth: res.Auth,
		Facts: res.Facts, Reasons: res.Reasons, UnconfirmedBy: res.UnconfirmedBy, WarningBy: res.WarningBy, ReadAt: res.ReadAt, Reading: outcome,
		Overlay: res.Overlay,
	}
	if res.Tier == judge.TierFirstParty {
		if res.Facts.O.Result == judge.Pass {
			ro.RelativeTo = &RelativeTo{Organisation: res.Facts.O.Organisation, Name: res.RelativeTo}
		} else {
			ro.RelativeTo = &RelativeTo{Domain: res.RelativeTo, RegistrableDomain: judge.Registrable(ov, res.RelativeTo)}
		}
	}
	return ro
}

// CatalogServer is one server in a catalog part, with the fields the list shows.
type CatalogServer struct {
	Name               string          `json:"name"`
	Version            string          `json:"version"`
	Title              string          `json:"title,omitempty"`
	DescriptionExcerpt string          `json:"descriptionExcerpt,omitempty"`
	WebsiteURL         string          `json:"websiteUrl,omitempty"`
	Status             string          `json:"status"`
	Remotes            []CatalogRemote `json:"remotes"`
}

// CatalogRemote is one remote in a catalog part: the facts are reduced to their results, and auth is
// left out when its kind is unknown.
type CatalogRemote struct {
	Index        int         `json:"index"`
	URL          string      `json:"url"`
	URLUnchanged bool        `json:"urlUnchanged,omitempty"`
	Tier         string      `json:"tier"`
	RelativeTo   *RelativeTo `json:"relativeTo,omitempty"`
	Auth         *judge.Auth `json:"auth,omitempty"`
	// UnconfirmedBy is why an unconfirmed remote is unconfirmed (SPEC.md, Tiers).
	UnconfirmedBy string `json:"unconfirmedBy,omitempty"`
	// WarningBy is why a warning remote is a warning (SPEC.md, Tiers).
	WarningBy string         `json:"warningBy,omitempty"`
	Facts     CatalogResults `json:"facts"`
	ReadAt    string         `json:"readAt,omitempty"`
}

// CatalogResults are the seven facts' results, keyed by SPEC.md's letters.
type CatalogResults struct {
	N string `json:"N"`
	H string `json:"H"`
	R string `json:"R"`
	O string `json:"O"`
	C string `json:"C"`
	L string `json:"L"`
	S string `json:"S"`
}

// Catalog returns s as a catalog part lists it.
func Catalog(s Server) CatalogServer {
	c := CatalogServer{
		Name: s.Server.Name, Version: s.Server.Version, Title: s.Server.Title, WebsiteURL: s.Server.WebsiteURL,
		DescriptionExcerpt: descriptionExcerpt(s.Server.Description),
		Status:             s.Meta.Official.Status, Remotes: make([]CatalogRemote, len(s.Meta.Origin.Remotes)),
	}
	for i, r := range s.Meta.Origin.Remotes {
		c.Remotes[i] = catalogRemote(r)
	}
	return c
}

// descriptionExcerpt fits the redacted Registry description on a result card.
func descriptionExcerpt(description string) string {
	const limit = 120
	text := strings.Join(strings.Fields(description), " ")
	runes := []rune(text)
	if len(runes) > limit {
		return strings.TrimSpace(string(runes[:limit-1])) + "…"
	}
	return text
}

func catalogRemote(r RemoteOrigin) CatalogRemote {
	f := r.Facts
	c := CatalogRemote{
		Index: r.Index, URL: r.URL, URLUnchanged: r.URLUnchanged, Tier: r.Tier,
		RelativeTo: r.RelativeTo, UnconfirmedBy: r.UnconfirmedBy, WarningBy: r.WarningBy, ReadAt: r.ReadAt,
		Facts: CatalogResults{N: f.N.Result, H: f.H.Result, R: f.R.Result, O: f.O.Result, C: f.C.Result, L: f.L.Result, S: f.S.Result},
	}
	if r.Auth.Kind != judge.AuthUnknown {
		a := r.Auth
		c.Auth = &a
	}
	return c
}

// NotableServer is one server in the notable list: the fields the catalog's list shows, for its
// remotes that are first-party, third-party or a warning. Its version, website, full description
// and each fact's values and detail are in its page and by-name shard.
// Deleted servers are left out: the list is what to show, and a deleted entry is not; pages,
// shards and the catalog keep it as a warning.
type NotableServer struct {
	Name               string          `json:"name"`
	Title              string          `json:"title,omitempty"`
	DescriptionExcerpt string          `json:"descriptionExcerpt,omitempty"`
	Status             string          `json:"status"`
	Remotes            []NotableRemote `json:"remotes"`
}

// NotableRemote is a catalog remote with the two things only a notable remote shows beside it:
// why its tier is what it is, and what its reading got.
type NotableRemote struct {
	CatalogRemote
	Reasons []string `json:"reasons,omitempty"`
	Reading *Outcome `json:"reading,omitempty"`
}

// Notable returns s as the notable list has it, and false when none of its remotes is notable. A
// deleted server is never listed; omitted counts the notable remotes it would have had.
func Notable(s Server) (n NotableServer, ok bool, omitted int) {
	if s.Meta.Official.Status == "deleted" {
		for _, r := range s.Meta.Origin.Remotes {
			if r.Tier != judge.TierUnconfirmed {
				omitted++
			}
		}
		return NotableServer{}, false, omitted
	}
	n = NotableServer{
		Name: s.Server.Name, Title: s.Server.Title, Status: s.Meta.Official.Status,
		DescriptionExcerpt: descriptionExcerpt(s.Server.Description),
	}
	for _, r := range s.Meta.Origin.Remotes {
		if r.Tier != judge.TierUnconfirmed {
			n.Remotes = append(n.Remotes, NotableRemote{CatalogRemote: catalogRemote(r), Reasons: r.Reasons, Reading: r.Reading})
		}
	}
	return n, len(n.Remotes) > 0, 0
}

// Shard returns the by-name shard of a server name: the first two hex digits of the SHA-256 of
// the name's UTF-8 bytes. "com.notion/mcp" is in shard "56" (its SHA-256 begins 5604fe60).
func Shard(name string) string {
	h := sha256.Sum256([]byte(name))
	return hex.EncodeToString(h[:1])
}
