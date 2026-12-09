package feed

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
)

// NamespaceMinServers is how many active servers put a namespace on the review list (SPEC.md,
// Shortlist, Namespace review).
const NamespaceMinServers = 20

// namespaceTopHosts is how many of a namespace's hosts are listed for the reviewer.
const namespaceTopHosts = 5

// accountWords are the path segments after which a URL commonly names an account.
var accountWords = []string{"s", "u", "user", "users", "account", "accounts", "t", "tenant", "tenants", "org", "orgs", "workspace", "workspaces"}

// NamespaceReview is a namespace with many servers: a person reviews whether it is a platform that
// publishes other people's servers, which belongs in the overlay's sharedPlatforms, or one operator
// that makes many of its own.
type NamespaceReview struct {
	Namespace string `json:"namespace"`
	Servers   int    `json:"servers"`
	Remotes   int    `json:"remotes"`
	// Tiers counts the remotes by tier.
	Tiers map[string]int `json:"tiers"`
	// Hosts counts the distinct hosts; TopHosts are those with the most remotes.
	Hosts    int         `json:"hosts"`
	TopHosts []HostCount `json:"topHosts"`
	// FirstSegments counts the distinct first path segments: many on few hosts are one path per
	// something.
	FirstSegments int `json:"firstSegments"`
	// AccountPaths are the shapes of path that commonly name an account, the most remotes first;
	// empty when no remote has one.
	AccountPaths []AccountPath `json:"accountPaths"`
	// NamedAfterOthers suggests an integrator (SPEC.md, Integrators): servers named after other
	// services than the publisher.
	NamedAfterOthers NamedAfterOthers `json:"namedAfterOthers"`
}

// NamedAfterOthers counts the active servers of a namespace that do not carry its own label in
// their server part or title, and those whose title says "... by <label>", the form of a wrapper
// that credits its operator. Sample is the first of the former by name, "name: title". It only
// proposes: a person decides.
type NamedAfterOthers struct {
	Servers    int    `json:"servers"`
	ByOperator int    `json:"byOperator"`
	Sample     string `json:"sample,omitempty"`
}

// ownLabel is the label of a namespace's registrable domain ("cotlet" for dev.cotlet), in letters
// and digits only, as the judge reads the domain: a shared platform of the overlay counts as a
// suffix, so site.chatgpt.alice gives the account, "alice". "" when the namespace has no
// registrable domain.
func ownLabel(ov *overlay.Overlay, ns string) string {
	d, _ := judge.NamespaceDomain(ns + "/")
	reg := judge.Registrable(ov, d)
	label, _, _ := strings.Cut(reg, ".")
	return alnum(label)
}

// alnum keeps the letters and digits of s, lower case, so that "Cot-Let" and "cot_let" are one.
func alnum(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// byOperatorRe matches a title that ends by crediting the label: "15Five MCP by usefulapi".
func byOperatorRe(label string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\s+by\s+` + regexp.QuoteMeta(label) + `[\s.!]*$`)
}

type HostCount struct {
	Host    string `json:"host"`
	Remotes int    `json:"remotes"`
}

// AccountPath is the remotes whose path has a marker: "@" for a segment "@<account>", or "/u/" and
// the like for a word followed by a further segment. Accounts counts the distinct values (ids the
// feed redacted count as one), and Sample is the first such URL.
type AccountPath struct {
	Marker   string `json:"marker"`
	Remotes  int    `json:"remotes"`
	Accounts int    `json:"accounts"`
	Sample   string `json:"sample"`
}

// accountSegment returns the first marker of a path and the account after it, or "" and "".
func accountSegment(segments []string) (marker, account string) {
	for i, s := range segments {
		if len(s) > 1 && s[0] == '@' {
			return "@", strings.ToLower(s[1:])
		}
		if w := strings.ToLower(s); slices.Contains(accountWords, w) && i+1 < len(segments) {
			return "/" + w + "/", strings.ToLower(segments[i+1])
		}
	}
	return "", ""
}

// NamespaceReviews returns the namespaces with at least NamespaceMinServers active servers, the
// most servers first. io.github.* namespaces are accounts already and bind no host, so they are left
// out. It proposes only: no tier or fact depends on it.
func NamespaceReviews(servers []Server, ov *overlay.Overlay) []NamespaceReview {
	type seen struct {
		servers, remotes int
		tiers, hosts     map[string]int
		first            map[string]bool
		paths            map[string]*AccountPath
		accounts         map[string]map[string]bool
		others           NamedAfterOthers
		label            string
		by               *regexp.Regexp
	}
	byNS := map[string]*seen{}
	for _, s := range servers {
		if s.Meta.Official.Status != "active" {
			continue
		}
		name := strings.ToLower(s.Server.Name)
		ns, _, _ := strings.Cut(name, "/")
		if ns == "" || judge.IsGitHubNamespace(name) {
			continue
		}
		c := byNS[ns]
		if c == nil {
			c = &seen{tiers: map[string]int{}, hosts: map[string]int{}, first: map[string]bool{},
				paths: map[string]*AccountPath{}, accounts: map[string]map[string]bool{}}
			if c.label = ownLabel(ov, ns); c.label != "" {
				c.by = byOperatorRe(c.label)
			}
			byNS[ns] = c
		}
		c.servers++
		if c.label != "" {
			_, server, _ := strings.Cut(name, "/")
			title := s.Server.Title
			if c.by.MatchString(title) {
				c.others.ByOperator++
				title = c.by.ReplaceAllString(title, "")
			}
			if !strings.Contains(alnum(server), c.label) && !strings.Contains(alnum(title), c.label) {
				c.others.Servers++
				if sample := s.Server.Name + ": " + s.Server.Title; c.others.Sample == "" || sample < c.others.Sample {
					c.others.Sample = sample
				}
			}
		}
		for _, r := range s.Meta.Origin.Remotes {
			c.remotes++
			c.tiers[r.Tier]++
			// The judge's own host; none when it has a variable or is missing.
			if h := r.Facts.H.Host; h != "" {
				c.hosts[h]++
			}
			u, err := url.Parse(r.URL)
			if err != nil {
				continue
			}
			// Divided at the slashes as written, then decoded: "%2F" is no separator.
			segments := strings.FieldsFunc(u.EscapedPath(), func(c rune) bool { return c == '/' })
			for i, s := range segments {
				if d, err := url.PathUnescape(s); err == nil {
					segments[i] = d
				}
			}
			if len(segments) > 0 {
				c.first[segments[0]] = true
			}
			marker, account := accountSegment(segments)
			if marker == "" {
				continue
			}
			p := c.paths[marker]
			if p == nil {
				p = &AccountPath{Marker: marker, Sample: r.URL}
				c.paths[marker], c.accounts[marker] = p, map[string]bool{}
			}
			p.Remotes++
			p.Sample = min(p.Sample, r.URL)
			c.accounts[marker][account] = true
		}
	}
	out := []NamespaceReview{}
	for ns, c := range byNS {
		if c.servers < NamespaceMinServers {
			continue
		}
		v := NamespaceReview{Namespace: ns, Servers: c.servers, Remotes: c.remotes, Tiers: c.tiers,
			Hosts: len(c.hosts), TopHosts: []HostCount{}, FirstSegments: len(c.first), AccountPaths: []AccountPath{}, NamedAfterOthers: c.others}
		for h, n := range c.hosts {
			v.TopHosts = append(v.TopHosts, HostCount{h, n})
		}
		slices.SortFunc(v.TopHosts, func(a, b HostCount) int {
			return cmp.Or(cmp.Compare(b.Remotes, a.Remotes), strings.Compare(a.Host, b.Host))
		})
		v.TopHosts = v.TopHosts[:min(len(v.TopHosts), namespaceTopHosts)]
		for marker, p := range c.paths {
			p.Accounts = len(c.accounts[marker])
			v.AccountPaths = append(v.AccountPaths, *p)
		}
		slices.SortFunc(v.AccountPaths, func(a, b AccountPath) int {
			return cmp.Or(cmp.Compare(b.Remotes, a.Remotes), strings.Compare(a.Marker, b.Marker))
		})
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b NamespaceReview) int {
		return cmp.Or(cmp.Compare(b.Servers, a.Servers), strings.Compare(a.Namespace, b.Namespace))
	})
	return out
}
