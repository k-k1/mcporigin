package feed

import (
	"cmp"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
)

// AccountCandidates is a file of GitHub accounts to review for the overlay (SPEC.md, Shortlist,
// GitHub account candidates). publish writes the accounts to ask GitHub about, without GitHub; the
// accounts command writes the verified organisations among them, with what GitHub answered. Neither
// is part of the feed. It names the list and its depth, and holds no ranks.
type AccountCandidates struct {
	Prominence ProminenceInfo     `json:"prominence"`
	GitHub     *GitHubAnswers     `json:"github,omitempty"`
	Accounts   []AccountCandidate `json:"accounts"`
}

// GitHubAnswers counts what GitHub said of the accounts. Accounts is their number: each is an
// organisation, not one, or has no answer (Unanswered), so that a short list cannot pass for a
// complete one.
type GitHubAnswers struct {
	Accounts         int `json:"accounts"`
	Organisations    int `json:"organisations"`
	NotOrganisations int `json:"notOrganisations"`
	Unanswered       int `json:"unanswered"`
}

// AccountCandidate is a GitHub account the overlay does not list, with the ranked domains its
// remotes are on, the best ranked first, and the servers that made it one.
type AccountCandidate struct {
	Account string          `json:"account"`
	Domains []AccountDomain `json:"domains"`
	Servers []AccountServer `json:"servers"`
}

// AccountDomain is a registrable domain, and the overlay organisation that has it, if one does.
type AccountDomain struct {
	Domain       string `json:"domain"`
	Organisation string `json:"organisation,omitempty"`
}

// AccountServer is a server with its remotes that only the GitHub namespace holds back.
type AccountServer struct {
	Name    string          `json:"name"`
	Remotes []AccountRemote `json:"remotes"`
}

// AccountRemote is one such remote: its URL as published and, when it uses OAuth, the host of the
// selected issuer.
type AccountRemote struct {
	URL        string `json:"url"`
	Auth       string `json:"auth"`
	IssuerHost string `json:"issuerHost,omitempty"`
}

// githubAccount is what an account of the Registry's io.github.* names can be. Anything else in that
// place has no page to review.
var githubAccount = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// IsGitHubAccount reports whether s, in any case, has the form of a GitHub account's name. Ask it
// before folding the case: the lower case of some letters outside ASCII is an ASCII letter (U+212A,
// the Kelvin sign, gives "k").
func IsGitHubAccount(s string) bool { return githubAccount.MatchString(s) }

// GitHubAccounts returns the GitHub accounts with a remote of an active server that is unconfirmed
// because of its namespace alone, whose issuer passes R and whose registrable domain list ranks, in
// the order of their best ranked domain. The accounts the overlay lists and the declined ones are
// left out, and so is a remote on a shared platform: on an account's host, or on a host where the path
// names the account, whose domain and rank are the platform's. The hosts an organisation keeps for
// itself on its domain count.
func GitHubAccounts(servers []Server, ov *overlay.Overlay, declined []overlay.Declined, list *prominence.List) AccountCandidates {
	skip := map[string]bool{}
	for _, d := range declined {
		if d.GitHub != "" {
			skip[d.GitHub] = true
		}
	}
	type found struct {
		domains map[string]bool
		servers map[string][]AccountRemote
	}
	byAccount := map[string]*found{}
	for _, s := range servers {
		if s.Meta.Official.Status != "active" {
			continue
		}
		// Lower case first: NamespaceDomain matches the io.github. prefix as written.
		_, account := judge.NamespaceDomain(strings.ToLower(s.Server.Name))
		ns, _, _ := strings.Cut(s.Server.Name, "/")
		if !IsGitHubAccount(ns[strings.LastIndex(ns, ".")+1:]) || !IsGitHubAccount(account) || skip[account] || ov.ByGitHub(account) != nil {
			continue
		}
		for _, r := range s.Meta.Origin.Remotes {
			reg := r.Facts.C.HostDomain // the judge's own value, as in PlatformCandidates
			if r.UnconfirmedBy != judge.UnconfirmedGitHub || r.Facts.R.Result != judge.Pass || reg == "" || list.Rank(reg) == 0 {
				continue
			}
			if host := r.Facts.H.Host; judge.OnPlatformAccount(ov, host) || ov.SharesHost(host) {
				continue
			}
			f := byAccount[account]
			if f == nil {
				f = &found{map[string]bool{}, map[string][]AccountRemote{}}
				byAccount[account] = f
			}
			f.domains[reg] = true
			c := AccountRemote{URL: r.URL, Auth: r.Auth.Kind}
			if u, err := url.Parse(r.Auth.Issuer); err == nil {
				c.IssuerHost = strings.ToLower(u.Hostname())
			}
			f.servers[s.Server.Name] = append(f.servers[s.Server.Name], c)
		}
	}
	out := AccountCandidates{Prominence: prominenceInfo(list), Accounts: make([]AccountCandidate, 0, len(byAccount))}
	for account, f := range byAccount {
		c := AccountCandidate{Account: account}
		for reg := range f.domains {
			d := AccountDomain{Domain: reg}
			if org := ov.ByDomain(reg); org != nil {
				d.Organisation = org.ID
			}
			c.Domains = append(c.Domains, d)
		}
		slices.SortFunc(c.Domains, func(a, b AccountDomain) int {
			return cmp.Or(cmp.Compare(list.Rank(a.Domain), list.Rank(b.Domain)), strings.Compare(a.Domain, b.Domain))
		})
		for name, remotes := range f.servers {
			c.Servers = append(c.Servers, AccountServer{Name: name, Remotes: remotes})
		}
		slices.SortFunc(c.Servers, func(a, b AccountServer) int { return strings.Compare(a.Name, b.Name) })
		out.Accounts = append(out.Accounts, c)
	}
	slices.SortFunc(out.Accounts, func(a, b AccountCandidate) int {
		return cmp.Or(cmp.Compare(list.Rank(a.Domains[0].Domain), list.Rank(b.Domains[0].Domain)), strings.Compare(a.Account, b.Account))
	})
	return out
}
