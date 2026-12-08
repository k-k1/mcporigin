package overlay

import (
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
	check := func(owner, d string) {
		r, err := publicsuffix.EffectiveTLDPlusOne(d)
		if err != nil || r != d || d != strings.ToLower(d) {
			t.Errorf("%s: %q is not a registrable domain (eTLD+1 is %q, err %v)", owner, d, r, err)
		}
	}
	for _, o := range ov.Organisations {
		if len(o.Evidence) == 0 {
			t.Errorf("%s has no evidence", o.ID)
		}
		for _, d := range o.Domains {
			check(o.ID, d)
		}
	}
	// A shared platform is a registrable domain by definition: one that is a public suffix
	// already gives each tenant its own registrable domain and needs no entry.
	for _, p := range ov.SharedPlatforms {
		if len(p.Evidence) == 0 {
			t.Errorf("%s has no evidence", p.ID)
		}
		for _, d := range p.Domains {
			check(p.ID, d)
		}
	}
	// A delegated identity provider may list a public suffix: it gives each customer a subdomain,
	// and the entry matches by containment (overlay.IdentityProvider).
	for _, p := range ov.DelegatedIdentityProviders {
		if len(p.Evidence) == 0 {
			t.Errorf("%s has no evidence", p.ID)
		}
		for _, d := range p.Domains {
			if s, _ := publicsuffix.PublicSuffix(d); s != d {
				check(p.ID, d)
			}
		}
	}
}

// A user-content entry applies only to a URL that C would otherwise count for the organisation, in
// the form UserPage compares: a host on one of its domains without "www.", a path between slashes
// and single segments.
func TestUserContent(t *testing.T) {
	ov, err := Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ov.Organisations {
		for _, u := range o.UserContent {
			r, err := publicsuffix.EffectiveTLDPlusOne(u.Host)
			if err != nil || !o.Owns(r) || u.Host != strings.ToLower(u.Host) || strings.HasPrefix(u.Host, "www.") {
				t.Errorf("%s: user content host %q (eTLD+1 %q) is not a bare host of the organisation", o.ID, u.Host, r)
			}
			if u.Path != "" && (!strings.HasPrefix(u.Path, "/") || !strings.HasSuffix(u.Path, "/")) {
				t.Errorf("%s: user content path %q is not between slashes", o.ID, u.Path)
			}
			for _, s := range u.Own {
				if s == "" || strings.Contains(s, "/") {
					t.Errorf("%s: own %q is not one path segment", o.ID, s)
				}
			}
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
