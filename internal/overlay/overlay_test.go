package overlay

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/publicsuffix"
)

// TestDomainsAreRegistrable enforces AGENTS.md: an overlay domain that is a public suffix, or a
// subdomain of a registrable domain, would either cover hosts other people control or never match.
// googleapis.com is the case that made this a test: it is a private-section public suffix.
func TestDomainsAreRegistrable(t *testing.T) {
	ov, err := Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range badDomains(ov) {
		t.Error(bad)
	}
}

// badDomains is the check of the overlay file's domains and evidence.
func badDomains(ov *Overlay) (bad []string) {
	fail := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }
	for _, o := range ov.Organisations {
		if len(o.Evidence) == 0 {
			fail("%s has no evidence", o.ID)
		}
		// Registrable as the overlay counts it: an account on a shared platform is one.
		for _, d := range o.Domains {
			if _, err := publicsuffix.EffectiveTLDPlusOne(d); err != nil || d != strings.ToLower(d) || !ov.listable(d) {
				fail("%s: %q is not a registrable domain (err %v)", o.ID, d, err)
			}
		}
	}
	// A shared platform that is a public suffix already gives each tenant its own registrable
	// domain and needs no entry. A zone is below an organisation's registrable domain, or
	// holds names that spell IP addresses (Load).
	for _, p := range ov.SharedPlatforms {
		if len(p.Evidence) == 0 {
			fail("%s has no evidence", p.ID)
		}
		for _, d := range p.Domains {
			r, err := publicsuffix.EffectiveTLDPlusOne(d)
			if err != nil || d != strings.ToLower(d) || (r != d && ov.ByDomain(r) == nil && p.Kind != KindIPWildcard) {
				fail("%s: %q is neither a registrable domain nor a zone of an organisation's (eTLD+1 %q, err %v)", p.ID, d, r, err)
			}
		}
	}
	// A delegated identity provider may list a public suffix: it gives each customer a subdomain,
	// and the entry matches by containment (overlay.IdentityProvider).
	for _, p := range ov.DelegatedIdentityProviders {
		if len(p.Evidence) == 0 {
			fail("%s has no evidence", p.ID)
		}
		for _, d := range p.Domains {
			if s, _ := publicsuffix.PublicSuffix(d); s != d {
				if r, err := publicsuffix.EffectiveTLDPlusOne(d); err != nil || r != d || d != strings.ToLower(d) {
					fail("%s: %q is not a registrable domain (eTLD+1 is %q, err %v)", p.ID, d, r, err)
				}
			}
		}
	}
	return bad
}

// The file's check accepts what Load accepts for an organisation, an account on a shared platform
// included, and still refuses a public suffix, upper case and a missing evidence.
func TestBadDomains(t *testing.T) {
	ev := []Evidence{{Date: "2026-12-08", Note: "x"}}
	for _, c := range []struct {
		domain string
		ev     []Evidence
		ok     bool
	}{
		{"acme.chatgpt.site", ev, true},
		{"acme.vercel.app", ev, true},
		{"vercel.app", ev, false},
		{"Acme.com", ev, false},
		{"mcp.acme.com", ev, false},
		{"acme.com", nil, false},
	} {
		o := &Overlay{
			Organisations:   []Organisation{{ID: "acme", Domains: []string{c.domain}, Evidence: c.ev}},
			SharedPlatforms: []SharedPlatform{{ID: "sites", Domains: []string{"chatgpt.site"}, Evidence: ev}},
		}
		_ = o.index() // the check is also held against what Load refuses
		if bad := badDomains(o); (len(bad) == 0) != c.ok {
			t.Errorf("%s: %v, want ok %v", c.domain, bad, c.ok)
		}
	}
}

// A user-content rule that could not apply, or that would take back what another rule keeps as the
// organisation's, is refused when the overlay is loaded.
func TestUserContentRefused(t *testing.T) {
	load := func(rules ...UserContent) error {
		o := &Overlay{Organisations: []Organisation{
			{ID: "acme", Domains: []string{"acme.com", "x.googleapis.com"}, UserContent: rules},
			{ID: "other", Domains: []string{"other.com"}},
		}}
		return o.index()
	}
	good := []UserContent{{Host: "acme.com", Path: "/a/", Own: []string{"acme", "-"}}, {Host: "acme.com", Path: "/b/"}, {Host: "git.acme.com"}, {Host: "x.googleapis.com"}}
	if err := load(good...); err != nil {
		t.Errorf("%+v: %v", good, err)
	}
	for _, bad := range [][]UserContent{
		{{Host: ""}},
		{{Host: "other.com"}},
		{{Host: "ACME.com"}},
		{{Host: "www.acme.com"}},
		{{Host: "acme.com."}},
		{{Host: "acme.com/u"}},
		{{Host: "acme.com", Path: "u/"}},
		{{Host: "acme.com", Path: "/u"}},
		{{Host: "acme.com", Path: "//"}},
		{{Host: "acme.com", Path: "/./"}},
		{{Host: "acme.com", Path: "/a/../"}},
		{{Host: "acme.com", Path: `/a\b/`}},
		{{Host: "acme.com", Path: "/a%2Fb/"}},
		{{Host: "acme.com", Own: []string{""}}},
		{{Host: "acme.com", Own: []string{"a/b"}}},
		{{Host: "acme.com", Own: []string{".."}}},
		{{Host: "acme.com", Own: []string{`a\b`}}},
		{{Host: "acme.com", Own: []string{"a%20b"}}},
		{{Host: "acme.com"}, {Host: "acme.com"}},
		{{Host: "acme.com", Own: []string{"features"}}, {Host: "acme.com", Path: "/features/"}},
		{{Host: "acme.com", Path: "/Features/"}, {Host: "acme.com", Own: []string{"features"}}},
	} {
		if err := load(bad...); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// Paths and segments ignore the case of ASCII letters only, the same way when a URL is matched and
// when two rules are checked for overlap: the Kelvin sign and the long s are other characters.
func TestUserContentCase(t *testing.T) {
	org := Organisation{ID: "acme", Domains: []string{"acme.com"}, UserContent: []UserContent{
		{Host: "acme.com", Path: "/k/", Own: []string{"acme"}},
		{Host: "acme.com", Path: "/s/", Own: []string{"k"}},
		{Host: "acme.com", Path: "/ſ/"},
	}}
	if err := org.checkUserContent((&Overlay{}).Registrable); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		"/k/x": true, "/K/x": true, "/\u212a/x": false, // Kelvin sign
		"/k/ACME": false, "/S/x": true, "/ſ/x": true,
		"/s/K": false, "/s/\u212a": true,
	} {
		if got := org.UserPage("acme.com", &url.URL{Path: p}); got != want {
			t.Errorf("UserPage(%q) = %v, want %v", p, got, want)
		}
	}
}

func TestDomainsAreRegistrableCatchesSuffix(t *testing.T) {
	if r, err := publicsuffix.EffectiveTLDPlusOne("googleapis.com"); err == nil && r == "googleapis.com" {
		t.Fatal("the public suffix list no longer treats googleapis.com as a suffix; the check above lost its known positive")
	}
}

func TestSharedPlatformNotAnOrganisation(t *testing.T) {
	o := &Overlay{
		Organisations:   []Organisation{{ID: "acme", Domains: []string{"acme.com"}}},
		SharedPlatforms: []SharedPlatform{{ID: "acme-hosting", Domains: []string{"ACME.com"}}},
	}
	if err := o.index(); err == nil {
		t.Fatal("a domain listed as both an organisation's and a shared platform was accepted")
	}
	o.SharedPlatforms[0].Domains = []string{"acme.site"}
	if err := o.index(); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"Acme.Site":          "acme.site",
		"x.y.acme.site.":     "acme.site",
		"acme.com":           "",
		"notacme.site":       "",
		"acme.site.evil.com": "",
	} {
		p, d := o.SharedPlatform(host)
		if d != want || (p != nil) != (want != "") {
			t.Errorf("SharedPlatform(%q) = %v, %q; want %q", host, p, d, want)
		}
	}
	var none *Overlay
	if p, _ := none.SharedPlatform("x.acme.site"); p != nil {
		t.Error("a nil overlay lists a shared platform")
	}
}

func TestSharedPlatformKind(t *testing.T) {
	o := &Overlay{SharedPlatforms: []SharedPlatform{{ID: "x", Domains: []string{"x.io"}, Kind: "ipwildcard"}}}
	if err := o.index(); err == nil {
		t.Fatal("an unknown shared platform kind was accepted")
	}
	o.SharedPlatforms[0].Kind = KindIPWildcard
	if err := o.index(); err != nil {
		t.Fatal(err)
	}
}

// An organisation may list its own account on a shared platform of no organisation, as it may one
// under a public suffix, so that its servers there bind through O (SPEC.md, Tiers). Nothing deeper,
// and no customer's name on an organisation's domain.
func TestOrganisationAccountOnSharedPlatform(t *testing.T) {
	load := func(domain string) error {
		o := &Overlay{
			Organisations: []Organisation{{ID: "acme", Domains: []string{domain}}, {ID: "formco", Domains: []string{"formco.com"}}},
			SharedPlatforms: []SharedPlatform{
				{ID: "sites", Domains: []string{"chatgpt.site"}},
				{ID: "wild", Domains: []string{"sslip.io"}, Kind: KindIPWildcard},
				{ID: "formco-accounts", Domains: []string{"formco.com"}, Own: []string{"api.formco.com"}},
			},
		}
		return o.index()
	}
	for domain, ok := range map[string]bool{
		"acme.chatgpt.site":     true,
		"acme.vercel.app":       true,
		"app.acme.chatgpt.site": false,
		"acme.sslip.io":         false,
		"acme.formco.com":       false,
		"mcp.acme.com":          false,
	} {
		if err := load(domain); (err == nil) != ok {
			t.Errorf("%s: %v, want accepted %v", domain, err, ok)
		}
	}
}

// run.app is a registrable domain, so it can be listed as a shared platform, and a.run.app below it
// is a public suffix: an organisation listing it would own every service there.
func TestOrganisationNeverPublicSuffix(t *testing.T) {
	o := &Overlay{
		Organisations:   []Organisation{{ID: "acme", Domains: []string{"a.run.app"}}},
		SharedPlatforms: []SharedPlatform{{ID: "run", Domains: []string{"run.app"}}},
	}
	if err := o.index(); err == nil {
		t.Fatal("a public suffix below a shared platform was accepted as an organisation's domain")
	}
}
