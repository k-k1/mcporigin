package feed

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
)

// Candidates is the overlay candidates file (SPEC.md, Shortlist, Overlay candidates). It is not
// part of the feed. It names the list and its depth, and holds no ranks.
type Candidates struct {
	Prominence ProminenceInfo `json:"prominence"`
	Candidates []Candidate    `json:"candidates"`
}

// Candidate is a ranked domain that is not an overlay organisation yet, with what made it one: a
// person reviews it for the overlay (overlay/README.md).
type Candidate struct {
	Domain  string            `json:"domain"`
	Servers []CandidateServer `json:"servers"`
}

// CandidateServer is a server with its remotes that are first-party relative to the domain.
type CandidateServer struct {
	Name    string            `json:"name"`
	Remotes []CandidateRemote `json:"remotes"`
}

// CandidateRemote is one such remote: its URL as published, what it is first-party relative to,
// and, when it uses OAuth, the host of the selected issuer.
type CandidateRemote struct {
	URL        string      `json:"url"`
	RelativeTo *RelativeTo `json:"relativeTo"`
	Auth       string      `json:"auth"`
	IssuerHost string      `json:"issuerHost,omitempty"`
}

// OverlayCandidates returns the registrable domains of the first-party remotes that meet the
// shortlist's reading condition and that list ranks, in rank order, without the domains of the
// overlay's organisations and the declined ones. A public suffix or a shared platform is no
// remote's registrable domain, so neither is ever returned.
func OverlayCandidates(servers []Server, ov *overlay.Overlay, declined []overlay.Declined, list *prominence.List, now time.Time) Candidates {
	skip := map[string]bool{}
	for _, d := range declined {
		skip[d.Domain] = true
	}
	byDomain := map[string]map[string][]CandidateRemote{} // domain, then server name
	for _, s := range servers {
		if s.Meta.Official.Status != "active" {
			continue
		}
		for _, r := range s.Meta.Origin.Remotes {
			if !shortlistable(r, now) {
				continue
			}
			// Empty for a remote that is first-party relative to an organisation.
			reg := r.RelativeTo.RegistrableDomain
			if reg == "" || skip[reg] || ov.ByDomain(reg) != nil || list.Rank(reg) == 0 {
				continue
			}
			if byDomain[reg] == nil {
				byDomain[reg] = map[string][]CandidateRemote{}
			}
			c := CandidateRemote{URL: r.URL, RelativeTo: r.RelativeTo, Auth: r.Auth.Kind}
			if u, err := url.Parse(r.Auth.Issuer); err == nil {
				c.IssuerHost = strings.ToLower(u.Hostname())
			}
			byDomain[reg][s.Server.Name] = append(byDomain[reg][s.Server.Name], c)
		}
	}
	out := Candidates{Prominence: prominenceInfo(list), Candidates: make([]Candidate, 0, len(byDomain))}
	for reg, byName := range byDomain {
		c := Candidate{Domain: reg}
		for name, remotes := range byName {
			c.Servers = append(c.Servers, CandidateServer{Name: name, Remotes: remotes})
		}
		slices.SortFunc(c.Servers, func(a, b CandidateServer) int { return strings.Compare(a.Name, b.Name) })
		out.Candidates = append(out.Candidates, c)
	}
	slices.SortFunc(out.Candidates, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(list.Rank(a.Domain), list.Rank(b.Domain)), strings.Compare(a.Domain, b.Domain))
	})
	return out
}
