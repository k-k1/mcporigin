// Package overlay loads overlay/organisations.json and answers which organisation a registrable
// domain or a GitHub account belongs to.
package overlay

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

type Brand struct {
	Term       string `json:"term"`
	CommonWord bool   `json:"commonWord,omitempty"`
}

type Evidence struct {
	Date string `json:"date"`
	Note string `json:"note"`
	URL  string `json:"url,omitempty"`
}

type Organisation struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Domains     []string      `json:"domains"`
	GitHub      []string      `json:"github,omitempty"`
	UserContent []UserContent `json:"userContent,omitempty"`
	Brands      []Brand       `json:"brands"`
	Evidence    []Evidence    `json:"evidence"`
}

// UserContent is a place on one of an organisation's hosts where other people have pages: what is
// below Path (default "/") is theirs, unless its first segment is one of Own.
type UserContent struct {
	Host string   `json:"host"`
	Path string   `json:"path,omitempty"`
	Own  []string `json:"own,omitempty"`
}

type IdentityProvider struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Domains  []string   `json:"domains"`
	Evidence []Evidence `json:"evidence"`
}

// SharedPlatform is a registrable domain that hands out subdomains to unrelated people without
// being a public suffix. Registrable domains are computed as if it were one (SPEC.md,
// Definitions), so each tenant is its own registrable domain, as on vercel.app; a host on an
// IPWildcard platform names an IP address and is treated as an IP literal.
type SharedPlatform struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Domains  []string   `json:"domains"`
	Kind     string     `json:"kind,omitempty"`
	Evidence []Evidence `json:"evidence"`
}

// The kinds of shared platform. KindSubdomains, the default, gives each tenant the label below
// the platform's domain (<user>.chatgpt.site). KindIPWildcard is wildcard DNS that resolves any
// name spelling an IP address to that address, for anyone (sslip.io, nip.io): who controls such a
// host is whoever holds the address.
const (
	KindSubdomains = ""
	KindIPWildcard = "ipWildcard"
)

type Overlay struct {
	Organisations              []Organisation     `json:"organisations"`
	DelegatedIdentityProviders []IdentityProvider `json:"delegatedIdentityProviders"`
	SharedPlatforms            []SharedPlatform   `json:"sharedPlatforms,omitempty"`

	byDomain map[string]*Organisation
	byGitHub map[string]*Organisation
	idp      map[string]*IdentityProvider
	platform map[string]*SharedPlatform
}

// Load reads and indexes an overlay file. A domain or account listed under two organisations is an
// error: it would make O depend on the order of the file. So is a user-content rule that is not in
// the form UserPage compares (checkUserContent).
func Load(path string) (*Overlay, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var o Overlay
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &o, o.index()
}

func (o *Overlay) index() error {
	o.byDomain, o.byGitHub, o.idp = map[string]*Organisation{}, map[string]*Organisation{}, map[string]*IdentityProvider{}
	for i := range o.Organisations {
		org := &o.Organisations[i]
		for _, d := range org.Domains {
			d = strings.ToLower(d)
			if prev, ok := o.byDomain[d]; ok {
				return fmt.Errorf("domain %s is listed under %s and %s", d, prev.ID, org.ID)
			}
			o.byDomain[d] = org
		}
		if err := org.checkUserContent(); err != nil {
			return fmt.Errorf("organisation %s: %w", org.ID, err)
		}
		for _, g := range org.GitHub {
			g = strings.ToLower(g)
			if prev, ok := o.byGitHub[g]; ok {
				return fmt.Errorf("github account %s is listed under %s and %s", g, prev.ID, org.ID)
			}
			o.byGitHub[g] = org
		}
	}
	o.platform = map[string]*SharedPlatform{}
	for i := range o.SharedPlatforms {
		p := &o.SharedPlatforms[i]
		if p.Kind != KindSubdomains && p.Kind != KindIPWildcard {
			return fmt.Errorf("shared platform %s has unknown kind %q", p.ID, p.Kind)
		}
		for _, d := range p.Domains {
			d = strings.ToLower(d)
			if org, ok := o.byDomain[d]; ok {
				return fmt.Errorf("domain %s is listed under organisation %s and shared platform %s", d, org.ID, p.ID)
			}
			if prev, ok := o.platform[d]; ok {
				return fmt.Errorf("domain %s is listed under shared platforms %s and %s", d, prev.ID, p.ID)
			}
			o.platform[d] = p
		}
	}
	for i := range o.DelegatedIdentityProviders {
		p := &o.DelegatedIdentityProviders[i]
		for _, d := range p.Domains {
			o.idp[strings.ToLower(d)] = p
		}
	}
	return nil
}

// ByDomain returns the organisation that owns a registrable domain, or nil.
func (o *Overlay) ByDomain(registrable string) *Organisation {
	return o.byDomain[strings.ToLower(registrable)]
}

// ByGitHub returns the organisation that owns a GitHub account, or nil.
func (o *Overlay) ByGitHub(account string) *Organisation {
	return o.byGitHub[strings.ToLower(account)]
}

// IdentityProvider returns the delegated identity provider whose domain contains host, or nil.
// Matching is by containment, not by registrable domain: providers such as Supabase give each
// customer a subdomain of a public suffix, so the customer's issuer host is its own registrable
// domain and would never equal the provider's.
func (o *Overlay) IdentityProvider(host string) *IdentityProvider {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for d, p := range o.idp {
		if host == d || strings.HasSuffix(host, "."+d) {
			return p
		}
	}
	return nil
}

// SharedPlatform returns the shared platform whose domain host is or is within, and that
// domain; nil and "" when there is none. host is expected in lower-case ASCII form.
func (o *Overlay) SharedPlatform(host string) (*SharedPlatform, string) {
	if o == nil {
		return nil, ""
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	// A platform's domain is a registrable domain by the PSL (overlay_test.go), so no listed
	// domain is within another and the first match is the only one.
	for d := host; d != ""; {
		if p, ok := o.platform[d]; ok {
			return p, d
		}
		_, rest, ok := strings.Cut(d, ".")
		if !ok {
			break
		}
		d = rest
	}
	return nil, ""
}

// checkUserContent refuses a rule that could not apply (a host that is not the organisation's, a
// path or segment no URL gives UserPage) and two rules for one host with one path within the other:
// the inner one would take back what the outer keeps as the organisation's own.
func (org *Organisation) checkUserContent() error {
	segment := func(s string) bool {
		return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\%`)
	}
	for i, u := range org.UserContent {
		r, err := publicsuffix.EffectiveTLDPlusOne(u.Host)
		if err != nil || !org.Owns(r) || !hostName.MatchString(u.Host) || strings.HasPrefix(u.Host, "www.") {
			return fmt.Errorf("user content host %q is not a lower-case host of the organisation without www.", u.Host)
		}
		if p := u.prefix(); p != "/" {
			inner, ok := strings.CutPrefix(p, "/")
			inner, ok2 := strings.CutSuffix(inner, "/")
			if !ok || !ok2 || slices.ContainsFunc(strings.Split(inner, "/"), func(s string) bool { return !segment(s) }) {
				return fmt.Errorf("user content path %q is not plain segments between slashes", u.Path)
			}
		}
		for _, own := range u.Own {
			if !segment(own) {
				return fmt.Errorf("user content own %q is not one plain path segment", own)
			}
		}
		for _, v := range org.UserContent[:i] {
			a, b := lowerASCII(u.prefix()), lowerASCII(v.prefix())
			if u.Host == v.Host && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a)) {
				return fmt.Errorf("user content paths %q and %q on %s overlap", v.prefix(), u.prefix(), u.Host)
			}
		}
	}
	return nil
}

var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z0-9-]*[a-z0-9]$`)

// lowerASCII lowers the ASCII letters only: how user-content paths and segments are compared, both
// against a URL and between rules. Unicode case folding would also take the Kelvin sign for a "k",
// which a site's routes do not.
func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

func (u UserContent) prefix() string {
	if u.Path == "" {
		return "/"
	}
	return u.Path
}

// UserPage reports whether a URL on one of the organisation's domains is somebody else's page
// (SPEC.md, C). host is the URL's host in lower-case ASCII form; a leading "www." is the same host.
// A path a browser would divide into other segments than are read here (a backslash, an encoded
// slash, an empty segment, a space at the end) is never a user's page.
func (org *Organisation) UserPage(host string, u *url.URL) bool {
	if strings.Contains(u.Path, `\`) || strings.Contains(strings.ToLower(u.RawPath), "%2f") ||
		strings.Contains(u.Path, "//") || strings.HasSuffix(u.Path, " ") {
		return false
	}
	host = strings.TrimPrefix(host, "www.")
	clean := lowerASCII(path.Clean("/" + u.Path)) // resolves dot segments, "%2e" ones included
	for _, rule := range org.UserContent {
		rest, ok := strings.CutPrefix(clean, lowerASCII(rule.prefix()))
		if rule.Host != host || !ok || rest == "" {
			continue
		}
		first, _, _ := strings.Cut(rest, "/")
		return !slices.ContainsFunc(rule.Own, func(own string) bool { return lowerASCII(own) == first })
	}
	return false
}

// Owns reports whether the organisation lists the registrable domain.
func (org *Organisation) Owns(registrable string) bool {
	for _, d := range org.Domains {
		if strings.EqualFold(d, registrable) {
			return true
		}
	}
	return false
}
