// Package judge computes the facts and the tier of SPEC.md for one remote. It is pure: the
// registry entry, the overlay and an optional reading in, a Result out.
package judge

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// Fact results.
const (
	Pass    = "pass"
	Fail    = "fail"
	Unknown = "unknown"
	NA      = "n/a"
)

// Details of H and R that say a URL has a variable. The redacted form of the archive reads them
// (SPEC.md, Archive).
const (
	DetailHostVariable = "variable in host"
	DetailURLVariable  = "not read: " + urlHasVariable
)

// Tiers, in the order SPEC.md tries them.
const (
	TierWarning     = "warning"
	TierThirdParty  = "third-party"
	TierFirstParty  = "first-party"
	TierUnconfirmed = "unconfirmed"
)

// Why a remote is unconfirmed (Result.UnconfirmedBy), in the order SPEC.md tries them. The values
// are a stable interface: a client may count and filter by them.
const (
	// UnconfirmedStatus: the Registry status is not active, and everything else would make the
	// remote first-party, or only an issuer is missing and the remote is never read (an unread
	// io.github.* one stays UnconfirmedGitHub, and one on a platform account whose O is not unknown UnconfirmedPlatform).
	UnconfirmedStatus = "status-not-active"
	// UnconfirmedGitHub: the namespace is io.github.*: a GitHub account, so no domain to bind the host.
	UnconfirmedGitHub = "github-namespace"
	// UnconfirmedPlatform: the host is within the namespace's domain, but the host, or the path on a
	// platform that names accounts there, is an account on a hosting platform, which does not say who
	// holds it.
	UnconfirmedPlatform = "platform-account"
	// UnconfirmedNotRead: the remote has not been read yet, read selects its URL, and an issuer
	// would bind it.
	UnconfirmedNotRead = "not-read"
	// UnconfirmedIssuerUnknown: no issuer could be told: it was read without finding one, or its
	// URL is never read.
	UnconfirmedIssuerUnknown = "issuer-unknown"
	// UnconfirmedHost: the host is not within the namespace's domain (or is not known).
	UnconfirmedHost = "host-not-in-namespace"
)

// Why a remote is a warning (Result.WarningBy), in the order of SPEC.md's warning condition, which
// is the order tier tries them. The values are a stable interface: a client may count and filter
// by them.
const (
	// WarningLookalike: L fails.
	WarningLookalike = "lookalike"
	// WarningDeleted: the Registry status is deleted.
	WarningDeleted = "deleted"
	// WarningIssuer: R fails.
	WarningIssuer = "issuer"
	// WarningInsecureURL: the URL is not https, or its host is an IP literal.
	WarningInsecureURL = "insecure-url"
)

// Fact is one fact's result, a human-readable detail, and the values it was computed from. Which
// values a fact carries is listed in SPEC.md (Feed) and schema/feed.schema.json.
type Fact struct {
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`

	NamespaceDomain  string `json:"namespaceDomain,omitempty"`
	GitHubAccount    string `json:"githubAccount,omitempty"`
	Host             string `json:"host,omitempty"`
	HostDomain       string `json:"hostDomain,omitempty"`
	Issuer           string `json:"issuer,omitempty"`
	IssuerDomain     string `json:"issuerDomain,omitempty"`
	WebsiteDomain    string `json:"websiteDomain,omitempty"`
	Domain           string `json:"domain,omitempty"`
	Organisation     string `json:"organisation,omitempty"` // an overlay organisation's id
	Integrator       string `json:"integrator,omitempty"`   // an overlay integrator's id
	IdentityProvider string `json:"identityProvider,omitempty"`
	Match            string `json:"match,omitempty"` // how a pass or fail was reached
	Term             string `json:"term,omitempty"`
	Status           string `json:"status,omitempty"`
}

type Facts struct {
	N Fact `json:"namespace"`
	H Fact `json:"host"`
	R Fact `json:"issuer"`
	O Fact `json:"organisation"`
	C Fact `json:"brandClaim"`
	L Fact `json:"lookalike"`
	S Fact `json:"status"`
}

// Authentication kinds a reading can show.
const (
	AuthOAuth   = "oauth"   // challenges for OAuth, or publishes OAuth metadata
	AuthNone    = "none"    // answered without a token and publishes no OAuth metadata
	AuthOther   = "other"   // refused without a Bearer challenge: an API key or another scheme
	AuthUnknown = "unknown" // not read, not reached, or an answer that says nothing
)

// Auth is how a client authenticates to the remote, as far as an unauthenticated reading shows.
type Auth struct {
	Kind string `json:"kind"`
	// For OAuth: the selected issuer, and what its metadata offers. MetadataValid is false when
	// the remote asks for OAuth but no listed authorization server published valid metadata.
	Issuer        string   `json:"issuer,omitempty"`
	MetadataValid bool     `json:"metadataValid,omitempty"`
	S256          bool     `json:"s256,omitempty"`
	Registration  []string `json:"registration,omitempty"` // "cimd", "dcr"
}

// AuthOf reads the authentication kind from a reading.
func AuthOf(rd *reading.Reading) Auth {
	switch {
	case rd == nil:
		return Auth{Kind: AuthUnknown}
	case rd.Issuer != "":
		a := Auth{Kind: AuthOAuth, Issuer: rd.Issuer, MetadataValid: true, S256: rd.S256}
		if rd.CIMD {
			a.Registration = append(a.Registration, "cimd")
		}
		if rd.DCR {
			a.Registration = append(a.Registration, "dcr")
		}
		return a
	case rd.Challenge || len(rd.AuthorizationServers) > 0:
		return Auth{Kind: AuthOAuth}
	case rd.Status >= 200 && rd.Status < 300:
		return Auth{Kind: AuthNone}
	case rd.Status == 401 || rd.Status == 403:
		return Auth{Kind: AuthOther}
	default:
		return Auth{Kind: AuthUnknown}
	}
}

type Result struct {
	URL  string `json:"url"`
	Tier string `json:"tier"`
	// RelativeTo names the domain or organisation a first-party tier is relative to (SPEC.md:
	// a client must show it).
	RelativeTo string   `json:"relativeTo,omitempty"`
	Auth       Auth     `json:"auth"`
	Reasons    []string `json:"reasons,omitempty"`
	// UnconfirmedBy is why the tier is unconfirmed, one of the Unconfirmed* values; empty for
	// every other tier. Reasons is for people, this is the stable one.
	UnconfirmedBy string `json:"unconfirmedBy,omitempty"`
	// WarningBy is why the tier is warning, one of the Warning* values: the first condition that
	// holds; empty for every other tier. Stable, as UnconfirmedBy is.
	WarningBy string `json:"warningBy,omitempty"`
	Facts     Facts  `json:"facts"`
	ReadAt    string `json:"readAt,omitempty"`
	// Overlay is which of the overlay's lists have an entry that applies to the remote. It is
	// counted in the history and not published for a remote.
	Overlay OverlayMatch `json:"-"`
}

// OverlayMatch says, for each list of the overlay, whether an entry of it applies to a remote
// (SPEC.md, History). It is not a verdict: an entry can apply and leave the tier as it was.
type OverlayMatch struct {
	Organisation     bool // O passes
	SharedPlatform   bool // the host, or the host and path, is an account on a listed platform
	Integrator       bool // the name is a listed integrator's, not one of its own servers
	IdentityProvider bool // R passes because of a listed provider
}

// Any reports whether an entry of any list applies.
func (m OverlayMatch) Any() bool {
	return m.Organisation || m.SharedPlatform || m.Integrator || m.IdentityProvider
}

// Registrable returns the registrable domain of host (SPEC.md, Definitions): its eTLD+1 by the
// Public Suffix List, private section included, with the overlay's shared platforms counted as
// further private-section suffixes, so that <app>.<user>.chatgpt.site gives <user>.chatgpt.site as
// x.vercel.app gives itself; a platform on an organisation's domain keeps the organisation's own
// hosts out of that. It is "" when host has none: an IP literal, a host on an IP wildcard platform
// (an IP literal spelled as a name), a bare public suffix or shared platform of no organisation.
func Registrable(ov *overlay.Overlay, host string) string {
	return registrable(ov, asciiHost(host))
}

// registrable is Registrable of a host already in asciiHost's form. Judge's hosts and namespace
// domains are, and normalising them again would drop a second root dot ("x.com.." would pass).
func registrable(ov *overlay.Overlay, host string) string {
	if !validHost(host) {
		return ""
	}
	return ov.Registrable(host)
}

// OnPlatformAccount reports whether host is on an account of a hosting platform (SPEC.md,
// Definitions). No namespace binds a remote there, so read does not take it for a first-party
// candidate.
func OnPlatformAccount(ov *overlay.Overlay, host string) bool {
	return onPlatformAccount(ov, asciiHost(host))
}

// onPlatformAccount is OnPlatformAccount of a host already in asciiHost's form.
func onPlatformAccount(ov *overlay.Overlay, host string) bool {
	return validHost(host) && ov.PlatformAccount(host)
}

// IPLiteral reports whether host is an IP literal (SPEC.md, Definitions): an IP address, or a
// name under an IP wildcard platform of the overlay. H fails for one, so it is never a
// first-party candidate (SPEC.md, Readings).
func IPLiteral(ov *overlay.Overlay, host string) bool {
	return ipLiteral(ov, asciiHost(host))
}

// ipLiteral is IPLiteral of a host already in asciiHost's form.
func ipLiteral(ov *overlay.Overlay, host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	ok, _ := ipName(ov, host)
	return ok
}

// ipName reports whether host is a name under an IP wildcard platform of the overlay
// (13-62-217-51.sslip.io), which SPEC.md treats as an IP literal: such a name belongs to whoever
// holds the address. The platform's own domain is not one.
func ipName(ov *overlay.Overlay, host string) (bool, string) {
	if !validHost(host) {
		return false, ""
	}
	p, d := ov.SharedPlatform(host)
	if p == nil || p.Kind != overlay.KindIPWildcard || host == d {
		return false, ""
	}
	return true, p.Name
}

// asciiHost lower-cases a host, spells an internationalised one in its ASCII (punycode) form, so
// that a Unicode host and its punycode spelling give the same facts, and drops one root dot. IDNA
// runs first because it maps an ideographic full stop to ".". A host IDNA refuses is kept as
// written. What is left with an empty label ("x..com", "x.com.." ) is not a host name (validHost).
func asciiHost(host string) string {
	host = strings.ToLower(host)
	if a, err := idna.Lookup.ToASCII(host); err == nil {
		host = a
	}
	return strings.TrimSuffix(host, ".")
}

// validHost reports whether a host from asciiHost has no empty label: DNS cannot resolve
// "app..example.com", and containment in D would otherwise accept it.
func validHost(host string) bool {
	return host != "" && !strings.Contains("."+host+".", "..")
}

// HostBinds reports whether a host passes H apart from the URL's scheme (SPEC.md, Facts): a
// valid host name, not an IP literal, within the namespace domain d. read uses it to pick the
// first-party candidates (SPEC.md, Readings), so it and H cannot disagree.
func HostBinds(ov *overlay.Overlay, host, d string) bool {
	host = asciiHost(host)
	return d != "" && validHost(host) && !ipLiteral(ov, host) && within(host, d) && !handedAway(ov, host, d)
}

// handedAway reports whether a host within D is nevertheless another party's: the host or D is a
// name an organisation hands out on its domain, and their registrable domains differ (SPEC.md, H).
func handedAway(ov *overlay.Overlay, host, d string) bool {
	return (ov.HandedOut(host) || ov.HandedOut(d)) && registrable(ov, host) != registrable(ov, d)
}

// IsGitHubNamespace reports whether a name's namespace is an io.github.* one.
func IsGitHubNamespace(name string) bool {
	ns, _, _ := strings.Cut(name, "/")
	return strings.HasPrefix(ns, "io.github.")
}

// NamespaceDomain returns D for a reverse-DNS namespace, or the GitHub account for an
// io.github.* one.
func NamespaceDomain(name string) (domain, githubAccount string) {
	ns, _, _ := strings.Cut(name, "/")
	if acct, ok := strings.CutPrefix(ns, "io.github."); ok {
		return "", acct
	}
	labels := strings.Split(strings.ToLower(ns), ".")
	for i, j := 0, len(labels)-1; i < j; i, j = i+1, j-1 {
		labels[i], labels[j] = labels[j], labels[i]
	}
	return asciiHost(strings.Join(labels, ".")), ""
}

func within(host, d string) bool {
	return host == d || strings.HasSuffix(host, "."+d)
}

// Judge computes one remote's result. read is ReadURLs of the list e comes from: it tells whether a
// remote that e itself does not get read is read for another entry with the same URL. With nil,
// only e's own remote counts.
func Judge(e registry.Entry, rem registry.Remote, ov *overlay.Overlay, rd *reading.Reading, read ReadSet) Result {
	res := Result{URL: rem.URL, Auth: AuthOf(rd)}
	f := &res.Facts
	if rd != nil {
		res.ReadAt = rd.At
	}

	switch e.Status {
	case "active":
		f.S = Fact{Result: Pass, Status: e.Status}
	case "":
		f.S = Fact{Result: Unknown}
	default:
		f.S = Fact{Result: Fail, Detail: e.Status, Status: e.Status}
	}

	u, err := url.Parse(rem.URL)
	hostVar := strings.Contains(hostPart(rem.URL), "{")
	host := ""
	if err == nil && !hostVar {
		host = asciiHost(u.Hostname())
	}
	hostReg := registrable(ov, host)
	_, ipErr := netip.ParseAddr(host)
	onIPName, ipPlatform := ipName(ov, host)
	isIP := host != "" && (ipErr == nil || onIPName)
	https := err == nil && u.Scheme == "https"

	d, gh := NamespaceDomain(e.Name)
	isGitHub := IsGitHubNamespace(e.Name)
	switch {
	case d != "":
		f.N = Fact{Result: Pass, Detail: d, NamespaceDomain: d}
	case isGitHub:
		f.N = Fact{Result: Fail, Detail: "GitHub account " + gh, GitHubAccount: gh}
	default:
		// The Registry's names are not validated here: a namespace with no domain that is not a
		// GitHub account (an empty or malformed one) binds nothing either.
		f.N = Fact{Result: Fail, Detail: "the namespace is not a domain"}
	}

	switch {
	case hostVar:
		f.H = Fact{Result: Unknown, Detail: DetailHostVariable}
	case host == "":
		f.H = Fact{Result: Fail, Detail: "no host"}
	case https && onIPName:
		// The host is in the fact, not the detail: reasons are counted by their text (summary).
		f.H = Fact{Result: Fail, Detail: "an IP literal: a name under " + ipPlatform + ", whose names stand for IP addresses", Host: host, NamespaceDomain: d}
	case !https || isIP:
		f.H = Fact{Result: Fail, Detail: "not https, or an IP literal", Host: host, NamespaceDomain: d}
	case !validHost(host):
		// After the scheme rule, so that tier()'s reason for an http URL stays H's detail.
		f.H = Fact{Result: Fail, Detail: "not a host name: " + host + " has an empty label", Host: host, NamespaceDomain: d}
	case d == "":
		f.H = Fact{Result: NA, Detail: host, Host: host}
	case within(host, d) && handedAway(ov, host, d):
		f.H = Fact{Result: Fail, Detail: host + " is below " + d + " but not the same party's: a customer's name lies between", Host: host, NamespaceDomain: d}
	case within(host, d):
		f.H = Fact{Result: Pass, Detail: host + " is within " + d, Host: host, NamespaceDomain: d}
	default:
		f.H = Fact{Result: Fail, Detail: host + " is not within " + d, Host: host, NamespaceDomain: d}
	}

	notReadable := NotReadable(e, rem)
	selected := notReadable == "" || read[rem.URL]

	issuerReg := ""
	switch {
	case hostVar || host == "":
		f.R = Fact{Result: Unknown}
	case rd == nil && selected:
		f.R = Fact{Result: Unknown, Detail: "not read yet"}
	case rd == nil:
		f.R = Fact{Result: Unknown, Detail: "not read: " + notReadable}
	case rd.Issuer == "" && !rd.Challenge && len(rd.AuthorizationServers) == 0:
		// "No OAuth" is a finding only when the remote actually answered. An unreachable remote,
		// a gateway error or a rate limit says nothing about its authentication.
		if rd.Status >= 200 && rd.Status < 300 {
			f.R = Fact{Result: NA, Detail: "answered without a token and publishes no OAuth metadata"}
		} else if rd.Status == 0 {
			f.R = Fact{Result: Unknown, Detail: "remote not reached: " + rd.Error}
		} else {
			f.R = Fact{Result: Unknown, Detail: "remote answered " + strconv.Itoa(rd.Status) + " without an OAuth challenge"}
		}
	case rd.Issuer == "":
		f.R = Fact{Result: Unknown, Detail: "OAuth found but no valid authorization server metadata: " + rd.Error}
	default:
		issuerHost := ""
		if iu, err := url.Parse(rd.Issuer); err == nil {
			// The same ASCII form as the remote's host, or a fullwidth or Unicode spelling of a
			// delegated identity provider's domain would fail containment and R with it.
			issuerHost = asciiHost(iu.Hostname())
			issuerReg = registrable(ov, issuerHost)
		}
		base := Fact{Issuer: rd.Issuer, IssuerDomain: issuerReg, HostDomain: hostReg}
		switch {
		case issuerReg != "" && issuerReg == hostReg:
			f.R = base
			f.R.Result, f.R.Match, f.R.Detail = Pass, "sameDomain", rd.Issuer+" shares "+hostReg
		case issuerReg != "" && ov.ByDomain(issuerReg) != nil && ov.ByDomain(issuerReg) == ov.ByDomain(hostReg):
			org := ov.ByDomain(issuerReg)
			f.R = base
			f.R.Result, f.R.Match, f.R.Organisation = Pass, "organisation", org.ID
			f.R.Detail = rd.Issuer + " and " + hostReg + " are both " + org.Name
		case validHost(issuerHost) && ov.IdentityProvider(issuerHost) != nil:
			// validHost first: containment alone would accept "team..supabase.co".
			idp := ov.IdentityProvider(issuerHost)
			f.R = base
			f.R.Result, f.R.Match, f.R.IdentityProvider = Pass, "identityProvider", idp.ID
			f.R.Detail = rd.Issuer + " is delegated identity provider " + idp.Name
		default:
			f.R = base
			f.R.Result, f.R.Detail = Fail, rd.Issuer+" is not on "+hostReg
			if hostReg == "" {
				// The issuer may be on the very same host: nothing ties them without a domain.
				f.R.Detail = "the remote's host " + host + " has no registrable domain to tie " + rd.Issuer + " to"
			}
		}
	}

	f.O = organisationFact(ov, d, gh, hostReg, issuerReg, f.R)
	f.C = brandClaim(ov, e, host, hostReg)
	f.L = lookalike(ov, d, hostReg)

	// An account named in the host, or in the path (a platform publishing under its namespace).
	hostAccount := onPlatformAccount(ov, host)
	pathAccount := validHost(host) && ov.PathAccount(d, host, rem.URL)
	account := hostAccount || pathAccount
	res.Tier, res.RelativeTo, res.Reasons, res.WarningBy = tier(f, d, account, hostVar, https, isIP, host == "")
	if pathAccount && !hostAccount {
		// tier() speaks of the host, which here is the platform's own: say what holds instead.
		for i, r := range res.Reasons {
			if r == hostAccountReason {
				res.Reasons[i] = "a platform publishes other people's servers on this host, and the URL is not confirmed as its own account"
			}
		}
	}
	if res.Tier == TierUnconfirmed {
		res.UnconfirmedBy = unconfirmedBy(f, isGitHub, account, rd != nil, selected)
	}
	res.Overlay = OverlayMatch{
		Organisation:     f.O.Result == Pass,
		SharedPlatform:   validHost(host) && ov.OnSharedPlatform(host) || pathAccount,
		Integrator:       ov.Integrator(e.Name) != nil,
		IdentityProvider: f.R.Result == Pass && f.R.Match == "identityProvider",
	}
	return res
}

func hostPart(raw string) string {
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return ""
	}
	h, _, _ := strings.Cut(rest, "/")
	return h
}

func organisationFact(ov *overlay.Overlay, d, gh, hostReg, issuerReg string, r Fact) Fact {
	var nsOrg *overlay.Organisation
	if d != "" {
		nsOrg = ov.ByDomain(registrable(ov, d))
	} else {
		nsOrg = ov.ByGitHub(gh)
	}
	hostOrg := ov.ByDomain(hostReg)
	var issuerOrg *overlay.Organisation
	if issuerReg != "" {
		issuerOrg = ov.ByDomain(issuerReg)
	}
	if nsOrg == nil && hostOrg == nil && issuerOrg == nil {
		// No organisation is involved: O says nothing, which is not a bad sign.
		return Fact{Result: NA, HostDomain: hostReg}
	}
	if nsOrg == nil || hostOrg == nil || nsOrg != hostOrg {
		f := Fact{Result: Fail, HostDomain: hostReg, IssuerDomain: issuerReg}
		for _, o := range []*overlay.Organisation{nsOrg, hostOrg, issuerOrg} {
			if o != nil {
				f.Organisation, f.Detail = o.ID, "not every part belongs to "+o.Name
				break
			}
		}
		return f
	}
	f := Fact{Organisation: nsOrg.ID, HostDomain: hostReg, IssuerDomain: issuerReg}
	switch {
	case r.Result == NA:
		f.Result, f.Detail = Pass, nsOrg.Name
	case r.Result == Unknown:
		f.Result, f.Detail = Unknown, nsOrg.Name+", issuer not read"
	case ov.ByDomain(issuerReg) == nsOrg:
		f.Result, f.Detail = Pass, nsOrg.Name
	default:
		f.Result, f.Detail = Fail, "issuer outside "+nsOrg.Name
	}
	return f
}

var wordCache = map[string]*regexp.Regexp{}

// wordRe matches term as a whole word: bounded by anything that is not a letter or digit. The
// regexp word boundary treats "_" as a letter and would miss "notion_connect".
func wordRe(term string) *regexp.Regexp {
	if re, ok := wordCache[term]; ok {
		return re
	}
	re := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(term) + `($|[^\p{L}\p{N}])`)
	wordCache[term] = re
	return re
}

// brandClaim looks only at what an entry says it *is*: its name and title, and the site it points
// to (unless that is a user's page on an organisation's domain). Descriptions are left out because a vendor's own server routinely names the services it
// works with, and that is not a claim to be them.
func brandClaim(ov *overlay.Overlay, e registry.Entry, host, hostReg string) Fact {
	// The namespace is left out: it is a domain, which H and L judge. "app.vercel.x" names the
	// platform it is hosted on, not a claim to be the platform.
	_, server, _ := strings.Cut(e.Name, "/")
	nameTitle := server + " " + e.Title
	siteReg, siteHost := "", ""
	site, err := url.Parse(e.WebsiteURL)
	if err == nil {
		siteHost = asciiHost(site.Hostname())
		siteReg = registrable(ov, siteHost)
	}
	for i := range ov.Organisations {
		org := &ov.Organisations[i]
		if hostReg != "" && org.Owns(hostReg) {
			continue
		}
		for _, b := range org.Brands {
			text := nameTitle
			if b.CommonWord {
				text = server
			}
			if wordRe(b.Term).MatchString(text) {
				return Fact{Result: Fail, Detail: "named for " + org.Name + " (" + b.Term + "), run on " + domainOf(hostReg, host),
					Match: "term", Organisation: org.ID, Term: b.Term, HostDomain: hostReg}
			}
		}
		// Somebody's own page on the organisation's domain (a repository, a Space) is not a
		// claim to be the organisation.
		if siteReg != "" && org.Owns(siteReg) && !org.UserPage(siteHost, site) {
			return Fact{Result: Fail, Detail: "website on " + siteReg + ", run on " + domainOf(hostReg, host),
				Match: "websiteUrl", Organisation: org.ID, WebsiteDomain: siteReg, HostDomain: hostReg}
		}
	}
	// An integrator's wrapper of another service names that service, not the publisher, and no
	// brand term of the overlay need say which.
	if g := ov.Integrator(e.Name); g != nil {
		return Fact{Result: Fail, Detail: "published by " + g.Name + ", which publishes servers for other services, run on " + domainOf(hostReg, host),
			Match: "integrator", Integrator: g.ID, HostDomain: hostReg}
	}
	return Fact{Result: Pass, HostDomain: hostReg}
}

// domainOf names what a fact compared the remote with: its registrable domain, or the host
// itself when it has none (an IP literal, a bare public suffix or shared platform).
func domainOf(hostReg, host string) string {
	switch {
	case hostReg != "":
		return hostReg
	case host != "":
		return host + ", which has no registrable domain"
	}
	return "an unknown host"
}

// label returns the registrable domain without its public suffix: "notion" for "notion.com",
// "alice" for "alice.chatgpt.site" (a shared platform of the overlay counts as a suffix).
func label(ov *overlay.Overlay, reg string) string {
	suffix, _ := publicsuffix.PublicSuffix(reg)
	// Unless the PSL's suffix is the longer one, which then decided the registrable domain.
	if p, d := ov.SharedPlatform(reg); p != nil && reg != d && len(d) > len(suffix) {
		suffix = d
	}
	return strings.TrimSuffix(strings.TrimSuffix(reg, suffix), ".")
}

// minEditLen is the shortest brand term an arbitrary one-letter edit is measured against.
// Calibrated on the full Registry (SPEC.md, Calibration): against five-letter terms an edit
// mostly lands on another real word ("figma" gives "firma", German for "company"; "gmail" gives
// "grail"), and no five-letter edit in the Registry imitated its brand.
const minEditLen = 6

// minAffixLen is the shortest brand term matched as the start or end of a longer token. Shorter
// terms begin and end ordinary words and names too often: "jira" starts the Thai name "Jirawat".
const minAffixLen = 5

// maxJoin bounds how many separated parts are joined back into one candidate, so that
// "git--hub" and "githu-b-login" are read as "github" without every pair of neighbouring words
// becoming a brand.
const maxJoin = 3

// lookalike reports whether a registrable domain that no organisation lists imitates one of the
// organisations' brands. Every comparison is between brand terms and the domain's skeleton
// (confusables folded), never against the organisations' other domain labels: those include
// generic Google API names such as "compute", which a look-alike of Google does not imitate.
func lookalike(ov *overlay.Overlay, d, hostReg string) Fact {
	for _, reg := range []string{registrable(ov, d), hostReg} {
		if reg == "" || ov.ByDomain(reg) != nil {
			continue
		}
		// Registrable returns the ASCII form, so a Unicode host and its punycode spelling reach
		// this point identically and are both reported as an IDN.
		l := label(ov, reg)
		idn := false
		if strings.HasPrefix(l, "xn--") || strings.Contains(l, ".xn--") {
			u, err := idna.ToUnicode(l)
			if err != nil {
				continue
			}
			l, idn = u, true
		}
		org, b, match := imitation(ov, l)
		if org == nil {
			continue
		}
		f := Fact{Result: Fail, Match: match, Domain: reg, Organisation: org.ID, Term: b.Term}
		switch {
		case idn:
			// An IDN is a look-alike only when it renders like a brand. Most are ordinary names in
			// their own script, and flagging every one would warn about whole languages.
			f.Match, f.Detail = "idn", reg+" ("+l+") renders like "+org.Name+"'s brand "+b.Term
		case match == "brandTerm":
			f.Detail = reg + " is named for " + org.Name + "'s brand " + b.Term
		default:
			f.Detail = reg + " imitates " + org.Name + "'s brand " + b.Term
		}
		return f
	}
	return Fact{Result: Pass}
}

// parts splits a label at everything that is not a letter, except the digits that imitate one
// ("0", "1"). The parts are kept as written: a candidate's skeleton is taken after joining, because
// a letter pair that renders as one letter can straddle a separator ("fig-rna" looks like "figma").
func parts(l string) []string {
	return strings.FieldsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) && r != '0' && r != '1' })
}

// imitation finds the first brand term a label imitates, and how. A candidate is up to maxJoin
// neighbouring parts joined, so separators inserted into a brand do not hide it.
func imitation(ov *overlay.Overlay, l string) (*overlay.Organisation, overlay.Brand, string) {
	s := skeleton(l)
	ps := parts(l)
	for i := range ov.Organisations {
		org := &ov.Organisations[i]
		for _, b := range org.Brands {
			t := brandLabel(b.Term)
			ts := skeleton(t)
			if len(t) < 4 {
				continue
			}
			for i := range ps {
				raw := ""
				for j := i; j < len(ps) && j < i+maxJoin; j++ {
					raw += ps[j]
					skel := skeleton(raw)
					plain := j == i && raw == t
					switch {
					case skel == ts && plain:
						// The brand as a whole word: "notion-mcp", "stripe-payments", "github.locker".
						// This holds for commonWord terms too: a whole label or hyphenated word
						// "stripe" means the brand far more often than an ordinary stripe.
						return org, b, "brandTerm"
					case skel == ts:
						// Written to look like the brand: "g00gle", "str1pe", "git--hub".
						return org, b, "confusable"
					case len(t) < minAffixLen || skel == ts || !(strings.HasPrefix(skel, ts) || strings.HasSuffix(skel, ts)):
					case b.CommonWord && !attachedAsDrawn(raw, t):
						// For an ordinary word, an i where the brand has an l (or the other way
						// round) is another word, not a disguise: "deepinquiry" is not "deepl"
						// with something attached.
					case !strings.Contains(raw, t):
						// A disguised brand with something attached: "str1pe-payments" is caught
						// above, "str1pepay" here.
						return org, b, "confusable"
					case !b.CommonWord:
						// The brand plainly attached to another word: "githubcard", "mcpgoogle".
						// Not for an ordinary word, which starts and ends many names
						// ("stripecheckup", "stripedwall").
						return org, b, "brandTerm"
					}
				}
			}
			// After the parts, so that an inserted separator ("git-hub") is reported as a disguise
			// rather than as an edit.
			if !b.CommonWord && len(t) >= minEditLen && editDistance(s, ts) == 1 {
				return org, b, "editDistance"
			}
		}
	}
	return nil, overlay.Brand{}, ""
}

// brandLabel spells a brand term as a domain label would: "GitHub" gives "github".
func brandLabel(term string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, term)
}

// eitherIL stands, in drawn's result, for a glyph that passes for an i and for an l: "1" and the
// palochka. It is only a marker: a "|" written in a label splits it in parts and never gets here.
const eitherIL = '|'

// The replacers are shared: skeleton runs for every brand term and candidate of every remote.
var (
	letterPairs = strings.NewReplacer("rn", "m", "vv", "w")
	foldIL      = strings.NewReplacer("i", "l", string(eitherIL), "l")
)

// confusables maps characters that render like a Latin letter to that letter. Digits are mapped
// only to the letters they imitate; other digits stay and split tokens ("github-453").
var confusables = map[rune]rune{
	'0': 'o', '1': eitherIL,
	// Cyrillic.
	'а': 'a', 'е': 'e', 'о': 'o', 'р': 'p', 'с': 'c', 'у': 'y', 'х': 'x', 'і': 'i', 'ј': 'j',
	'ѕ': 's', 'ԁ': 'd', 'һ': 'h', 'ӏ': eitherIL, 'ԛ': 'q', 'ԝ': 'w', 'к': 'k',
	// Greek.
	'α': 'a', 'ε': 'e', 'ι': 'i', 'κ': 'k', 'ν': 'v', 'ο': 'o', 'ρ': 'p', 'τ': 't', 'υ': 'u',
	'χ': 'x',
	// Latin.
	'ı': 'i', 'ł': 'l', 'ø': 'o', 'ɡ': 'g',
}

// skeleton is how a label looks rather than how it is spelled: drawn, with i and l folded into
// one letter. Two labels with one skeleton are hard to tell apart on screen.
func skeleton(s string) string {
	return foldIL.Replace(drawn(s))
}

// drawn is a skeleton that keeps i and l apart: accents dropped, confusable characters mapped,
// and the letter pairs that render as one letter ("rn" as "m", "vv" as "w") joined.
func drawn(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if c, ok := confusables[r]; ok {
			r = c
		}
		b.WriteRune(r)
	}
	return letterPairs.Replace(b.String())
}

// attachedAsDrawn reports whether s starts or ends with term when i and l are kept apart: only
// a glyph that passes for both ("1") stands for either.
func attachedAsDrawn(s, term string) bool {
	r, t := []rune(drawn(s)), []rune(drawn(term))
	n := len(r) - len(t)
	if n < 0 {
		return false
	}
	same := func(a, b rune) bool {
		return a == b || a == eitherIL && (b == 'i' || b == 'l') || b == eitherIL && (a == 'i' || a == 'l')
	}
	return slices.EqualFunc(r[:len(t)], t, same) || slices.EqualFunc(r[n:], t, same)
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// namespaceBinds reports whether the namespace makes a remote first-party apart from S: N and H
// pass, R passes or is n/a, and the remote is not a platform account.
func namespaceBinds(f *Facts, account bool) bool {
	return !account && f.N.Result == Pass && f.H.Result == Pass && (f.R.Result == Pass || f.R.Result == NA)
}

// onlyAccount reports whether the platform account is what keeps the remote from being bound: H
// passes, and O, as it is now, neither passes nor waits for an issuer. No reading makes the
// namespace bind it; one with an organisation's issuer could still make O pass.
func onlyAccount(f *Facts, account bool) bool {
	return account && f.H.Result == Pass && f.O.Result != Pass && f.O.Result != Unknown
}

const hostAccountReason = "the host is an account on a hosting platform, which does not say who holds it"

func tier(f *Facts, d string, account, hostVar, https, isIP, noHost bool) (name, relativeTo string, reasons []string, warningBy string) {
	var warn []string
	// warned keeps the first condition that holds as warningBy: the order of these ifs is
	// SPEC.md's.
	warned := func(by, reason string) {
		if warningBy == "" {
			warningBy = by
		}
		warn = append(warn, reason)
	}
	if f.L.Result == Fail {
		warned(WarningLookalike, "look-alike: "+f.L.Detail)
	}
	if f.S.Detail == "deleted" {
		warned(WarningDeleted, "deleted from the Registry")
	}
	if f.R.Result == Fail {
		warned(WarningIssuer, "token issuer: "+f.R.Detail)
	}
	if !hostVar && !noHost && (!https || isIP) {
		// H failed for the same reason, and its detail says which.
		warned(WarningInsecureURL, f.H.Detail)
	}
	if len(warn) > 0 {
		return TierWarning, "", warn, warningBy
	}
	if f.C.Result == Fail {
		return TierThirdParty, "", []string{f.C.Detail}, ""
	}
	if f.S.Result == Pass {
		if f.O.Result == Pass {
			return TierFirstParty, f.O.Detail, nil, ""
		}
		if namespaceBinds(f, account) {
			return TierFirstParty, d, nil, ""
		}
	}
	var why []string
	switch {
	case f.S.Result == Fail:
		why = append(why, "Registry status "+f.S.Detail)
	case onlyAccount(f, account):
		why = append(why, hostAccountReason)
	case f.R.Result == Unknown && f.H.Result == Pass:
		why = append(why, "token issuer not confirmed: "+strings.TrimSpace(f.R.Detail))
	case f.N.Result == Fail:
		why = append(why, "the namespace is a GitHub account, which does not bind a host")
	case f.H.Result != Pass:
		why = append(why, "host: "+f.H.Detail)
	}
	return TierUnconfirmed, "", why, ""
}

// unconfirmedBy says why a remote whose tier is unconfirmed is not first-party: the first of
// SPEC.md's reasons that holds. The reasons partition the tier, so every unconfirmed remote has
// exactly one.
func unconfirmedBy(f *Facts, isGitHub, account, hasReading, selected bool) string {
	switch {
	case f.O.Result == Pass || namespaceBinds(f, account):
		// Bound by an organisation or by its namespace: only S keeps it from first-party.
		return UnconfirmedStatus
	case isGitHub:
		// An account the overlay lists, with a host and issuer of the same organisation, passed O
		// and was taken by the row above.
		return UnconfirmedGitHub
	case onlyAccount(f, account):
		return UnconfirmedPlatform
	case f.R.Result == Unknown && (f.H.Result == Pass || f.O.Result == Unknown):
		// An issuer would bind it: the namespace's host, or the organisation's.
		switch {
		case hasReading:
			return UnconfirmedIssuerUnknown
		case selected:
			return UnconfirmedNotRead
		case f.S.Result != Pass:
			// No reading will come, and S alone already keeps it from first-party.
			return UnconfirmedStatus
		default:
			// Active, but never read (a variable in the URL): no issuer can be told.
			return UnconfirmedIssuerUnknown
		}
	default:
		return UnconfirmedHost
	}
}
