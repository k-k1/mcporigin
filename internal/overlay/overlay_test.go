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

func TestDomainsAreRegistrableCatchesSuffix(t *testing.T) {
	if r, err := publicsuffix.EffectiveTLDPlusOne("googleapis.com"); err == nil && r == "googleapis.com" {
		t.Fatal("the public suffix list no longer treats googleapis.com as a suffix; the check above lost its known positive")
	}
}
