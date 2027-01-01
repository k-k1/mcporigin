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

// SharedPlatform is a domain that hands out subdomains to unrelated people without being a public
// suffix. Registrable domains are computed as if it were one (SPEC.md, Definitions), so each tenant
// is its own registrable domain, as on vercel.app; a host on an IPWildcard platform names an IP
// address and is treated as an IP literal.
//
// A domain is either a registrable domain that is nobody's organisation, or one on an
// organisation's domain: a zone below it (search.ai.cloudflare.com), or the domain itself. The
// organisation keeps the listed domain's own name and the hosts in Own, as UserContent.Own keeps
// pages among other people's.
//
// A KindPathAccount platform shares one host instead, and has Namespace and Host in place of
// Domains: it publishes other people's servers under its own namespace and names the account in the
// URL's path. Its Own are the accounts it keeps ("@smithery"), or, when Prefix is set, the plain
// account segments after that prefix ("yomitasu-jp" in /s/yomitasu-jp/mcp). A segment that is no
// account but names a listing is written as it is ("joj-image-search" in mcp.jojapi.com/<slug>),
// and OwnRoot is the platform's own server at the root. With Exact, an own URL ends at its account or
// listing (one final slash allowed): nothing is below it, because the platform serves nothing there.
type SharedPlatform struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Domains   []string   `json:"domains,omitempty"`
	Namespace string     `json:"namespace,omitempty"`
	Host      string     `json:"host,omitempty"`
	Prefix    string     `json:"prefix,omitempty"`
	Exact     bool       `json:"exact,omitempty"`
	Own       []string   `json:"own,omitempty"`
	Kind      string     `json:"kind,omitempty"`
	Evidence  []Evidence `json:"evidence"`
}

// The kinds of shared platform. KindSubdomains, the default, gives each tenant the label below
// the platform's domain (<user>.chatgpt.site). KindIPWildcard is a domain whose names spell IP
// addresses: wildcard DNS that resolves any such name to its address, for anyone (sslip.io,
// nip.io), or a hosting company's default names (static.<reversed address>.clients.your-server.de).
// Who controls such a host is whoever holds the address. KindPathAccount is one host that serves many accounts' servers,
// told apart by the path (server.smithery.ai/@<account>/...).
const (
	KindSubdomains  = ""
	KindIPWildcard  = "ipWildcard"
	KindPathAccount = "pathAccount"
)

// OwnRoot, in the Own of a KindPathAccount platform, is the platform's own server that names no
// account: the host's root (https://mcp.jojapi.com, with or without the slash) or, with a Prefix,
// the prefix alone (https://jojapi.com/mcp). Nothing may follow it.
const OwnRoot = "/"

// Integrator is a namespace that a maintainer has confirmed publishes servers for other people's
// services, each named after the service and not after the publisher ("15Five MCP by usefulapi").
// The servers run where the namespace says, so N and H pass, but they are an outside party's
// wrappers of someone else's service: C fails for them (SPEC.md, C). Namespace is its reverse-DNS
// namespace, covering the namespaces below it. Own are the server names, the part after the "/",
// that name the integrator itself and keep the usual rules; each is matched exactly as written.
type Integrator struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Namespace string     `json:"namespace"`
	Own       []string   `json:"own,omitempty"`
	Evidence  []Evidence `json:"evidence"`
}

type Overlay struct {
	Organisations              []Organisation     `json:"organisations"`
	DelegatedIdentityProviders []IdentityProvider `json:"delegatedIdentityProviders"`
	SharedPlatforms            []SharedPlatform   `json:"sharedPlatforms,omitempty"`
	Integrators                []Integrator       `json:"integrators,omitempty"`

	byDomain map[string]*Organisation
	byGitHub map[string]*Organisation
	idp      map[string]*IdentityProvider
	platform map[string]*SharedPlatform
	pathHost map[string]*SharedPlatform // KindPathAccount platforms by host
}

// Load reads and indexes an overlay file. A domain or account listed under two organisations is an
// error: it would make O depend on the order of the file. So is a shared platform that could give
// an organisation a customer's host or never apply (indexPlatforms), and a user-content rule that
// is not in the form UserPage compares (checkUserContent).
func Load(path string) (*Overlay, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var o Overlay
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := checkExplicitPrefix(b); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &o, o.index()
}

// checkExplicitPrefix refuses a prefix that is written and is not a non-empty string: "" and null
// read as absent into the struct, which would pass for a platform without one.
func checkExplicitPrefix(b []byte) error {
	var raw struct {
		SharedPlatforms []map[string]json.RawMessage `json:"sharedPlatforms"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	for _, p := range raw.SharedPlatforms {
		for k, v := range p {
			// The struct decoder reads a field name in any case, the schema only the exact one.
			if !strings.EqualFold(k, "prefix") {
				continue
			}
			var s string
			if k != "prefix" || json.Unmarshal(v, &s) != nil || s == "" || string(v) == "null" {
				return fmt.Errorf("shared platform %s: %q is not a prefix written as a non-empty string", string(p["id"]), k)
			}
		}
		// The kind as the struct decoder reads it: a JSON string, escapes and field name case included.
		var kind string
		for k, v := range p {
			if strings.EqualFold(k, "kind") {
				_ = json.Unmarshal(v, &kind)
			}
		}
		for k, v := range p {
			var b bool
			if strings.EqualFold(k, "exact") && (k != "exact" || json.Unmarshal(v, &b) != nil || string(v) == "null") {
				return fmt.Errorf("shared platform %s: %q is not exact written as true or false", string(p["id"]), k)
			}
			if k == "exact" && kind != KindPathAccount {
				return fmt.Errorf("shared platform %s: exact is for kind %q", string(p["id"]), KindPathAccount)
			}
		}
	}
	return nil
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
		for _, g := range org.GitHub {
			g = strings.ToLower(g)
			if prev, ok := o.byGitHub[g]; ok {
				return fmt.Errorf("github account %s is listed under %s and %s", g, prev.ID, org.ID)
			}
			o.byGitHub[g] = org
		}
	}
	if err := o.indexPlatforms(); err != nil {
		return err
	}
	if err := o.checkIntegrators(); err != nil {
		return err
	}
	for i := range o.Organisations {
		org := &o.Organisations[i]
		for _, d := range org.Domains {
			if d = strings.ToLower(d); !o.listable(d) {
				return fmt.Errorf("organisation %s: domain %q is not a registrable domain", org.ID, d)
			}
		}
	}
	// After the platforms: a customer's host is not the organisation's.
	for i := range o.Organisations {
		org := &o.Organisations[i]
		if err := org.checkUserContent(o.Registrable); err != nil {
			return fmt.Errorf("organisation %s: %w", org.ID, err)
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

// listable reports whether an organisation may list d: a registrable domain by the PSL, or an
// account directly under a shared platform of no organisation, which counts as one. Never a public
// suffix, which a shared platform's domain can have below it (a.run.app under run.app). Any other name
// below a registrable domain is refused: it would never match, or, on an organisation's domain, make
// a customer's name pass as an organisation.
func (o *Overlay) listable(d string) bool {
	r, err := publicsuffix.EffectiveTLDPlusOne(d)
	if err != nil || !hostName.MatchString(d) {
		return false
	}
	if p, pd := o.SharedPlatform(d); p != nil && d != pd {
		pr, err := publicsuffix.EffectiveTLDPlusOne(pd)
		return err == nil && pr == pd && o.byDomain[pr] == nil && o.Registrable(d) == d
	}
	return r == d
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

// indexPlatforms indexes and checks the shared platforms; the organisations are indexed already.
// Domains and own hosts are lower-case host names that are not public suffixes. A zone below a
// registrable domain is for an organisation's domain or a KindIPWildcard platform of none
// (clients.your-server.de), and Own for an organisation's domain only; the whole domain of an
// organisation needs Own, or none of its hosts but the apex would be left to it. An own host is
// below one of its entry's domains and not another listed domain or within a more specific one,
// where it would never apply.
func (o *Overlay) indexPlatforms() error {
	o.platform, o.pathHost = map[string]*SharedPlatform{}, map[string]*SharedPlatform{}
	for i := range o.SharedPlatforms {
		p := &o.SharedPlatforms[i]
		if p.Kind == KindPathAccount {
			continue // below: it is checked against the domain platforms
		}
		if p.Kind != KindSubdomains && p.Kind != KindIPWildcard {
			return fmt.Errorf("shared platform %s has unknown kind %q", p.ID, p.Kind)
		}
		if p.Namespace != "" || p.Host != "" || p.Prefix != "" || p.Exact {
			return fmt.Errorf("shared platform %s: namespace, host, prefix and exact are for kind %q", p.ID, KindPathAccount)
		}
		for _, d := range p.Domains {
			d = strings.ToLower(d)
			r, err := publicsuffix.EffectiveTLDPlusOne(d)
			if err != nil || !hostName.MatchString(d) {
				return fmt.Errorf("shared platform %s: domain %q is not a host name below a public suffix", p.ID, d)
			}
			org := o.byDomain[r]
			switch {
			case p.Kind == KindIPWildcard && (org != nil || len(p.Own) > 0):
				return fmt.Errorf("shared platform %s: an IP wildcard platform is on no organisation's domain, without own hosts", p.ID)
			case d != r && org == nil && p.Kind != KindIPWildcard:
				return fmt.Errorf("shared platform %s: %s is below %s, which is no organisation's domain", p.ID, d, r)
			case len(p.Own) > 0 && org == nil:
				return fmt.Errorf("shared platform %s lists own hosts, but %s is no organisation's domain", p.ID, r)
			case d == r && org != nil && !slices.ContainsFunc(p.Own, func(h string) bool { return strings.HasSuffix(h, "."+d) }):
				return fmt.Errorf("domain %s is listed under organisation %s and shared platform %s, which lists no own host below it", d, org.ID, p.ID)
			}
			if prev, ok := o.platform[d]; ok {
				return fmt.Errorf("domain %s is listed under shared platforms %s and %s", d, prev.ID, p.ID)
			}
			o.platform[d] = p
		}
	}
	for i := range o.SharedPlatforms {
		p := &o.SharedPlatforms[i]
		if p.Kind == KindPathAccount {
			if err := o.indexPathPlatform(p); err != nil {
				return fmt.Errorf("shared platform %s: %w", p.ID, err)
			}
			continue
		}
		for _, h := range p.Own {
			q, d := o.SharedPlatform(h)
			r, err := publicsuffix.EffectiveTLDPlusOne(h)
			if err != nil || !hostName.MatchString(h) || q != p || h == d || !strings.HasSuffix(d, r) {
				return fmt.Errorf("shared platform %s: own %q is not a lower-case host below one of its domains", p.ID, h)
			}
		}
	}
	return nil
}

// indexPathPlatform indexes and checks a KindPathAccount platform. Its host is a name below a
// public suffix, never one, within its namespace's domain (or no namespace could bind a remote
// there, and the entry would never apply) and on no organisation's domain, whose servers O binds
// whatever the path says. Its own are OwnRoot or single plain path segments: an account, "@<account>"
// or, after a prefix, "<account>" (which does not start with "@"), or a listing's slug.
func (o *Overlay) indexPathPlatform(p *SharedPlatform) error {
	if len(p.Domains) > 0 {
		return fmt.Errorf("a %s platform has a namespace and a host, not domains", KindPathAccount)
	}
	r, err := publicsuffix.EffectiveTLDPlusOne(p.Host)
	if err != nil || !hostName.MatchString(p.Host) {
		return fmt.Errorf("host %q is not a lower-case host name below a public suffix", p.Host)
	}
	if o.byDomain[r] != nil || o.byDomain[o.Registrable(p.Host)] != nil {
		return fmt.Errorf("host %s is on an organisation's domain", p.Host)
	}
	d := namespaceDomain(p.Namespace)
	if _, err := publicsuffix.EffectiveTLDPlusOne(d); err != nil || !hostName.MatchString(d) || strings.HasPrefix(p.Namespace, "io.github.") {
		return fmt.Errorf("namespace %q is not a lower-case reverse-DNS namespace of a domain", p.Namespace)
	}
	if !within(p.Host, d) {
		return fmt.Errorf("host %s is not within %s, the domain of namespace %s", p.Host, d, p.Namespace)
	}
	if p.Prefix != "" && (p.Prefix[0] == '@' || !plainPathSegment(p.Prefix)) {
		return fmt.Errorf("prefix %q is not one plain path segment that does not start with \"@\"", p.Prefix)
	}
	for _, own := range p.Own {
		switch {
		case own == OwnRoot:
		case own == "@" || !plainPathSegment(own):
			return fmt.Errorf("own %q is not %q or one plain path segment", own, OwnRoot)
		case p.Prefix != "" && own[0] == '@':
			return fmt.Errorf("own %q starts with \"@\": an account after a prefix is written without it", own)
		}
	}
	if prev, ok := o.pathHost[p.Host]; ok {
		return fmt.Errorf("host %s is listed under shared platform %s too", p.Host, prev.ID)
	}
	o.pathHost[p.Host] = p
	return nil
}

// integratorNamespace is a lower-case reverse-DNS namespace.
var integratorNamespace = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// integratorOwn is a server name as the Registry writes one: no separator that is read two ways.
var integratorOwn = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// checkIntegrators refuses an entry that could make another party's servers third-party or never
// apply: a namespace whose domain is not a registrable domain (a public suffix, which is other
// people's: io.github, app.vercel), is an organisation's or a shared platform's, or is listed twice
// or within another entry.
func (o *Overlay) checkIntegrators() error {
	for i := range o.Integrators {
		g := &o.Integrators[i]
		for _, prev := range o.Integrators[:i] {
			if prev.ID == g.ID {
				return fmt.Errorf("integrator id %s is listed twice", g.ID)
			}
			if nsWithin(g.Namespace, prev.Namespace) || nsWithin(prev.Namespace, g.Namespace) {
				return fmt.Errorf("integrators %s and %s list one namespace within the other", prev.ID, g.ID)
			}
		}
		d := namespaceDomain(g.Namespace)
		if !integratorNamespace.MatchString(g.Namespace) || strings.HasPrefix(g.Namespace, "io.github.") {
			return fmt.Errorf("integrator %s: namespace %q is not a lower-case reverse-DNS namespace", g.ID, g.Namespace)
		}
		if r, err := publicsuffix.EffectiveTLDPlusOne(d); err != nil || r != d {
			return fmt.Errorf("integrator %s: namespace %q is not a registrable domain (a public suffix is other people's)", g.ID, g.Namespace)
		}
		if o.byDomain[d] != nil {
			return fmt.Errorf("integrator %s: %s is organisation %s's domain", g.ID, d, o.byDomain[d].ID)
		}
		if p, _ := o.SharedPlatform(d); p != nil {
			return fmt.Errorf("integrator %s: %s is within shared platform %s", g.ID, d, p.ID)
		}
		for _, p := range o.pathHost {
			if within(d, namespaceDomain(p.Namespace)) || within(namespaceDomain(p.Namespace), d) {
				return fmt.Errorf("integrator %s: namespace %s overlaps shared platform %s", g.ID, g.Namespace, p.ID)
			}
		}
		for _, own := range g.Own {
			if !integratorOwn.MatchString(own) {
				return fmt.Errorf("integrator %s: own %q is not a server name written plainly", g.ID, own)
			}
		}
	}
	return nil
}

// Integrator returns the integrator whose servers the Registry entry called name is, or nil:
// a name in the integrator's namespace or one below it, as written in any case. The exception is
// narrower than the rule, so that a doubt falls on the side of third-party: a server named after the
// integrator itself is excepted only in the namespace exactly as listed, and only when the part
// after the "/" is, byte for byte, one of Own. A different case, a separator ("cot-let"), another
// letter that looks alike ("cоtlet" with a Cyrillic "о", "cotIet") or an extra word ("cotlet-mcp") is
// another name, so is the title, which says "by Cotlet" on every server it wraps.
func (o *Overlay) Integrator(name string) *Integrator {
	if o == nil {
		return nil
	}
	ns, server, _ := strings.Cut(name, "/")
	lower := strings.ToLower(ns)
	for i := range o.Integrators {
		g := &o.Integrators[i]
		if !nsWithin(lower, g.Namespace) {
			continue
		}
		if ns == g.Namespace && slices.Contains(g.Own, server) {
			return nil
		}
		return g
	}
	return nil
}

// namespaceDomain reads a reverse-DNS namespace backwards: "ai.smithery" gives "smithery.ai".
func namespaceDomain(ns string) string {
	labels := strings.Split(ns, ".")
	slices.Reverse(labels)
	return strings.Join(labels, ".")
}

// nsWithin reports whether namespace ns is namespace parent or below it ("dev.cotlet.x" in "dev.cotlet").
func nsWithin(ns, parent string) bool { return ns == parent || strings.HasPrefix(ns, parent+".") }

func within(host, d string) bool { return host == d || strings.HasSuffix(host, "."+d) }

// PathAccount reports whether the remote written raw, of an entry whose namespace domain is d, is an
// account's on a platform that names accounts in the path (SPEC.md, Definitions): its host is a
// listed KindPathAccount platform's or a variant of it, d is the platform's namespace domain or
// below it, and the URL is not plainly one of the platform's own accounts. host is raw's host and d
// is in the same form: lower-case ASCII without a root dot.
func (o *Overlay) PathAccount(d, host, raw string) bool {
	if o == nil {
		return false
	}
	account := false
	for _, p := range o.pathHost {
		// The namespace first: an entry that does not cover d must not hide one that does.
		if !within(d, namespaceDomain(p.Namespace)) || !isPlatformHost(p, host) {
			continue
		}
		// Only the entry that lists the host as written can find an own account there.
		if ownURL(p, raw) {
			return false
		}
		account = true
	}
	return account
}

// SharesHost reports whether the path of a URL on host, a lower-case ASCII name without a root dot,
// can say whose server it is: host is a KindPathAccount platform's, whatever the namespace. The
// platform's own accounts count too.
func (o *Overlay) SharesHost(host string) bool {
	if o == nil {
		return false
	}
	for _, p := range o.pathHost {
		if isPlatformHost(p, host) {
			return true
		}
	}
	return false
}

// isPlatformHost reports whether host is a KindPathAccount platform's: the listed one, the same
// behind "www.", or any internationalised name within the platform's namespace domain, which could
// pass for the listed host. Other ASCII names there are not the platform's host.
func isPlatformHost(p *SharedPlatform, host string) bool {
	bare := host
	for bare != p.Host && strings.HasPrefix(bare, "www.") {
		bare = strings.TrimPrefix(bare, "www.")
	}
	left, ok := strings.CutSuffix(host, "."+namespaceDomain(p.Namespace))
	return bare == p.Host || ok && internationalised(left)
}

func internationalised(labels string) bool {
	return strings.ContainsFunc(labels, func(r rune) bool { return r > 0x7f }) ||
		slices.ContainsFunc(strings.Split(labels, "."), func(l string) bool { return strings.HasPrefix(l, "xn--") })
}

// plainSegment is a path segment that every client and server reads one way: no escape, backslash,
// space, control character or template, and no dot segment.
var plainSegment = regexp.MustCompile(`^[A-Za-z0-9._~@-]+$`)

// ownURL reports whether raw is plainly one of the platform's own accounts. It reads the URL as
// written and normalises nothing, because this is the one thing that makes a remote on the host
// first-party: "https://", the listed host exactly (no userinfo, port or other spelling), an own
// account exactly, case included, then plain segments, with no query or fragment.
func ownURL(p *SharedPlatform, raw string) bool {
	rest, ok := strings.CutPrefix(raw, "https://"+p.Host)
	if !ok {
		return false
	}
	// The host's root, with no path: an own account only where own says so (OwnRoot).
	if rest == "" || rest == "/" {
		return p.Prefix == "" && slices.Contains(p.Own, OwnRoot)
	}
	path, ok := strings.CutPrefix(rest, "/")
	if !ok {
		return false
	}
	segments := strings.Split(strings.TrimSuffix(path, "/"), "/")
	if slices.ContainsFunc(segments, func(s string) bool { return !plainPathSegment(s) }) {
		return false
	}
	// A platform with a prefix puts the account after it (/s/<account>/...): the prefix is matched
	// exactly like an account. A path that stops at the prefix has no account, and is an own one
	// only where own says so (OwnRoot).
	if p.Prefix != "" {
		if len(segments) == 1 && segments[0] == p.Prefix {
			return slices.Contains(p.Own, OwnRoot)
		}
		if len(segments) < 2 || segments[0] != p.Prefix {
			return false
		}
		segments = segments[1:]
	}
	return slices.Contains(p.Own, segments[0]) && (!p.Exact || len(segments) == 1)
}

// plainPathSegment is a plainSegment that is not a dot segment.
func plainPathSegment(s string) bool { return s != "." && s != ".." && plainSegment.MatchString(s) }

// Registrable returns the registrable domain of a host in lower-case ASCII form without a root
// dot or empty label (SPEC.md, Definitions), and "" when it has none. judge.Registrable takes a
// host as written.
func (o *Overlay) Registrable(host string) string {
	if p, d := o.SharedPlatform(host); p != nil && !o.keeps(p, d, host) && !suffixBelow(host, d) {
		if p.Kind == KindIPWildcard || host == d {
			return ""
		}
		rest := strings.TrimSuffix(host, "."+d)
		return rest[strings.LastIndex(rest, ".")+1:] + "." + d
	}
	r, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return r
}

// suffixBelow reports whether the PSL's suffix for host is below d, a shared platform's domain
// (*.compute.amazonaws.com under amazonaws.com): it then divides the names there more finely than
// the platform does, and decides, or two of its tenants would share a registrable domain.
func suffixBelow(host, d string) bool {
	suffix, _ := publicsuffix.PublicSuffix(host)
	return strings.HasSuffix(suffix, "."+d)
}

// PlatformAccount reports whether host, in the same form, is on an account of a hosting platform:
// its registrable domain is directly under a suffix of the PSL's private section or under a shared
// platform, a customer's name on an organisation's domain included (SPEC.md, Definitions). The
// domain names the account and not who holds it. A host with no registrable domain is on none.
func (o *Overlay) PlatformAccount(host string) bool {
	if o.Registrable(host) == "" {
		return false
	}
	if o.OnSharedPlatform(host) {
		return true
	}
	// A suffix the list does not have is a single label; a private one is not.
	suffix, icann := publicsuffix.PublicSuffix(host)
	return !icann && strings.Contains(suffix, ".")
}

// OnSharedPlatform reports whether host, in the same form, is on a listed platform that names
// accounts in the host: within one of its domains, and not a host the organisation there keeps.
func (o *Overlay) OnSharedPlatform(host string) bool {
	p, d := o.SharedPlatform(host)
	return p != nil && !o.keeps(p, d, host)
}

// HandedOut reports whether host, in the same form, is a customer's name on an organisation's
// domain: within a shared platform there, and neither its listed domain nor one of the own hosts.
func (o *Overlay) HandedOut(host string) bool {
	p, d := o.SharedPlatform(host)
	if p == nil || o.keeps(p, d, host) {
		return false
	}
	r, err := publicsuffix.EffectiveTLDPlusOne(d)
	return err == nil && o.byDomain[r] != nil
}

// keeps reports whether host, on platform p under its domain d, was not handed out: p is on an
// organisation's domain and host is d itself or one of the organisation's own hosts.
func (o *Overlay) keeps(p *SharedPlatform, d, host string) bool {
	r, err := publicsuffix.EffectiveTLDPlusOne(d)
	return err == nil && o.byDomain[r] != nil && (host == d || slices.Contains(p.Own, host))
}

// SharedPlatform returns the shared platform whose domain host is or is within, and that
// domain, the most specific one; nil and "" when there is none. host is expected in lower-case
// ASCII form.
func (o *Overlay) SharedPlatform(host string) (*SharedPlatform, string) {
	if o == nil {
		return nil, ""
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	// From the host upwards, so that a zone within another listed domain wins.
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
func (org *Organisation) checkUserContent(registrable func(string) string) error {
	segment := func(s string) bool {
		return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\%`)
	}
	for i, u := range org.UserContent {
		if !org.Owns(registrable(u.Host)) || !hostName.MatchString(u.Host) || strings.HasPrefix(u.Host, "www.") {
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
