package feed

import (
	"cmp"
	"slices"
	"strings"

	"github.com/k-k1/mcporigin/internal/judge"
)

// PlatformMinPublishers is how many distinct publishers make a registrable domain a shared
// platform candidate (SPEC.md, Shortlist, Shared platform candidates, which has the measurement).
const PlatformMinPublishers = 5

// platformSampleHosts is how many of a candidate's hosts are listed for the reviewer.
const platformSampleHosts = 5

// PlatformCandidate is a registrable domain with the remotes of many publishers: a person reviews
// whether it hands out subdomains to unrelated people and belongs in the overlay's
// sharedPlatforms.
type PlatformCandidate struct {
	Domain     string `json:"domain"`
	Publishers int    `json:"publishers"`
	// Hosts counts the distinct hosts: one host for all publishers is a gateway, not a platform
	// that gives out subdomains.
	Hosts       int      `json:"hosts"`
	SampleHosts []string `json:"sampleHosts"`
}

// PlatformCandidates returns the registrable domains under which at least PlatformMinPublishers
// distinct publishers of active servers have a remote, the most publishers first. The domain is
// the one the judge computed, so it already counts the overlay's shared platforms as suffixes: a
// listed platform is never returned, and an IP literal or a host with a variable has no domain.
func PlatformCandidates(servers []Server) []PlatformCandidate {
	type seen struct{ publishers, hosts map[string]bool }
	byDomain := map[string]*seen{}
	for _, s := range servers {
		if s.Meta.Official.Status != "active" {
			continue
		}
		// A publisher is a namespace: its domain, or its GitHub account.
		// Lower case first: NamespaceDomain matches the io.github. prefix as written.
		d, account := judge.NamespaceDomain(strings.ToLower(s.Server.Name))
		publisher := d
		if account != "" {
			publisher = "io.github." + account
		}
		if publisher == "" {
			continue
		}
		for _, r := range s.Meta.Origin.Remotes {
			// The judge's own values: normalising the host again here could disagree with it.
			reg, host := r.Facts.C.HostDomain, r.Facts.H.Host
			if reg == "" {
				continue
			}
			c := byDomain[reg]
			if c == nil {
				c = &seen{map[string]bool{}, map[string]bool{}}
				byDomain[reg] = c
			}
			c.publishers[publisher] = true
			c.hosts[host] = true
		}
	}
	out := []PlatformCandidate{}
	for reg, c := range byDomain {
		if len(c.publishers) < PlatformMinPublishers {
			continue
		}
		hosts := make([]string, 0, len(c.hosts))
		for h := range c.hosts {
			hosts = append(hosts, h)
		}
		slices.Sort(hosts)
		out = append(out, PlatformCandidate{Domain: reg, Publishers: len(c.publishers), Hosts: len(hosts),
			SampleHosts: hosts[:min(len(hosts), platformSampleHosts)]})
	}
	slices.SortFunc(out, func(a, b PlatformCandidate) int {
		return cmp.Or(cmp.Compare(b.Publishers, a.Publishers), strings.Compare(a.Domain, b.Domain))
	})
	return out
}
