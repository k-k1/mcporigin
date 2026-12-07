package feed

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
)

// ShortlistFile is where the shortlist is published (SPEC.md, Shortlist).
const ShortlistFile = "v0/shortlist.json"

// ShortlistMaxReadAge is how old a reading may be for its remote to be shortlisted, and
// ShortlistMaxListAge how old the prominence list may be before no shortlist is published.
const (
	ShortlistMaxReadAge = 30 * 24 * time.Hour
	ShortlistMaxListAge = 30 * 24 * time.Hour
)

// Shortlist is v0/shortlist.json: the first-party remotes worth showing first.
type Shortlist struct {
	Info       Info            `json:"info"`
	Prominence ProminenceInfo  `json:"prominence"`
	Servers    []ShortlistItem `json:"servers"`
}

// ProminenceInfo names the ranking the shortlist was selected with. The ranks themselves are not
// published: the list's own terms do not allow it to be republished under CC0 (SPEC.md).
type ProminenceInfo struct {
	Source   string `json:"source"`
	List     string `json:"list"`
	ListDate string `json:"listDate"`
	URL      string `json:"url"`
	Top      int    `json:"top"`
}

// ShortlistItem is one server of the shortlist with its shortlisted remotes.
type ShortlistItem struct {
	Name       string            `json:"name"`
	Version    string            `json:"version"`
	Title      string            `json:"title,omitempty"`
	WebsiteURL string            `json:"websiteUrl,omitempty"`
	Remotes    []ShortlistRemote `json:"remotes"`
}

// ShortlistRemote is a catalog remote with why it is shortlisted.
type ShortlistRemote struct {
	CatalogRemote
	ListedBy ListedBy `json:"listedBy"`
}

// ListedBy says why a remote is shortlisted: it is first-party relative to an overlay
// organisation, or relative to a domain the prominence list ranks within its top.
type ListedBy struct {
	Organisation string            `json:"organisation,omitempty"`
	Prominence   *ListedProminence `json:"prominence,omitempty"`
}

// ListedProminence is the ranked registrable domain and the depth of the list it is within.
type ListedProminence struct {
	Source string `json:"source"`
	Domain string `json:"domain"`
	Top    int    `json:"top"`
}

// ShortlistInfo describes shortlist.json in v0/origin.json.
type ShortlistInfo struct {
	Path    string `json:"path"`
	Servers int    `json:"servers"`
	Remotes int    `json:"remotes"`
	Bytes   int    `json:"bytes"`
}

// Candidate is a shortlisted domain that is not an overlay organisation yet: a person reviews it
// for the overlay, which would add its brand terms to C and L.
type Candidate struct {
	Domain  string   `json:"domain"`
	Servers []string `json:"servers"`
}

// BuildShortlist selects the shortlist from the judged servers (SPEC.md, Shortlist), ordered:
// organisations' servers first, by organisation, then the others by their domain's rank. now is
// the publication's time, from which a reading's age is counted. It also returns the overlay
// candidates, in rank order.
func BuildShortlist(servers []Server, ov *overlay.Overlay, list *prominence.List, now time.Time) (Shortlist, []Candidate) {
	type ranked struct {
		item ShortlistItem
		org  string // the first organisation listed, "" when none
		rank int    // the best rank among the remotes listed by prominence
	}
	var items []ranked
	byDomain := map[string]*Candidate{}
	candRank := map[string]int{}
	for _, s := range servers {
		if s.Meta.Official.Status != "active" {
			continue
		}
		r := ranked{item: ShortlistItem{Name: s.Server.Name, Version: s.Server.Version, Title: s.Server.Title, WebsiteURL: s.Server.WebsiteURL}}
		for _, rem := range s.Meta.Origin.Remotes {
			if !shortlistable(rem, now) {
				continue
			}
			var by ListedBy
			if org := rem.RelativeTo.Organisation; org != "" {
				by.Organisation = org
				if r.org == "" || org < r.org {
					r.org = org
				}
			} else {
				// A tenant of a shared platform is its own registrable domain, so the
				// platform's rank is never lent to it (SPEC.md, Shortlist).
				reg := judge.Registrable(ov, rem.RelativeTo.Domain)
				rank := list.Rank(reg)
				if reg == "" || rank == 0 {
					continue
				}
				by.Prominence = &ListedProminence{Source: list.Source, Domain: reg, Top: list.Top}
				if r.rank == 0 || rank < r.rank {
					r.rank = rank
				}
				c := byDomain[reg]
				if c == nil {
					c = &Candidate{Domain: reg}
					byDomain[reg], candRank[reg] = c, rank
				}
				if !slices.Contains(c.Servers, s.Server.Name) {
					c.Servers = append(c.Servers, s.Server.Name)
				}
			}
			r.item.Remotes = append(r.item.Remotes, ShortlistRemote{CatalogRemote: catalogRemote(rem), ListedBy: by})
		}
		if len(r.item.Remotes) > 0 {
			items = append(items, r)
		}
	}
	slices.SortStableFunc(items, func(a, b ranked) int {
		switch {
		case a.org != "" && b.org != "":
			return cmp.Or(strings.Compare(a.org, b.org), strings.Compare(a.item.Name, b.item.Name))
		case a.org != "":
			return -1
		case b.org != "":
			return 1
		}
		return cmp.Or(cmp.Compare(a.rank, b.rank), strings.Compare(a.item.Name, b.item.Name))
	})
	sl := Shortlist{
		Prominence: ProminenceInfo{Source: list.Source, List: list.ID, ListDate: list.Date, URL: list.URL, Top: list.Top},
		Servers:    make([]ShortlistItem, len(items)),
	}
	for i, it := range items {
		sl.Servers[i] = it.item
	}
	cands := make([]Candidate, 0, len(byDomain))
	for _, c := range byDomain {
		slices.Sort(c.Servers)
		cands = append(cands, *c)
	}
	slices.SortFunc(cands, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(candRank[a.Domain], candRank[b.Domain]), strings.Compare(a.Domain, b.Domain))
	})
	return sl, cands
}

// shortlistable is condition (3) of SPEC.md, Shortlist, for a remote of an active server: it is
// first-party, its host has no variable, and it was read within ShortlistMaxReadAge of now with a
// usable outcome (2xx, or 401 with OAuth metadata naming an issuer), with S256 when it uses OAuth.
func shortlistable(r RemoteOrigin, now time.Time) bool {
	if r.Tier != judge.TierFirstParty || r.RelativeTo == nil || r.Facts.H.Result == judge.Unknown || r.Reading == nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, r.ReadAt)
	if err != nil || now.Sub(at) > ShortlistMaxReadAge {
		return false
	}
	switch st := r.Reading.Status; {
	case st >= 200 && st < 300:
	case st == 401 && r.Auth.Kind == judge.AuthOAuth && r.Auth.Issuer != "":
	default:
		return false
	}
	return r.Auth.Kind != judge.AuthOAuth || r.Auth.S256
}
