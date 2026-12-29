package overlay

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// A shared platform on an organisation's domain, in both forms, and the entries that are refused:
// by the loader, and by the schema where the schema can tell.
func TestOwnedPlatformEntries(t *testing.T) {
	org := func(rules ...UserContent) *Overlay {
		return &Overlay{Organisations: []Organisation{
			{ID: "acme", Domains: []string{"acme.com"}, UserContent: rules},
		}}
	}
	load := func(ps ...SharedPlatform) error {
		o := org()
		o.SharedPlatforms = ps
		return o.index()
	}
	p := func(own []string, domains ...string) SharedPlatform {
		return SharedPlatform{ID: "x", Domains: domains, Own: own}
	}
	for name, good := range map[string][]SharedPlatform{
		"a zone":                     {p(nil, "search.ai.acme.com")},
		"a zone with an own host":    {p([]string{"www.u.acme.com"}, "u.acme.com")},
		"the domain, with its hosts": {p([]string{"www.acme.com", "api.eu.acme.com"}, "acme.com")},
		"a zone within the domain":   {p([]string{"www.acme.com"}, "acme.com", "fast.acme.com")},
		"that zone in another entry": {p([]string{"www.acme.com"}, "acme.com"), {ID: "y", Domains: []string{"fast.acme.com"}}},
		"two zones":                  {p(nil, "a.acme.com", "b.acme.com")},
	} {
		if err := load(good...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, bad := range map[string][]SharedPlatform{
		"the domain without its hosts":     {p(nil, "acme.com")},
		"a zone of no organisation":        {p(nil, "u.other.com")},
		"a zone below another platform":    {p(nil, "other.com"), p(nil, "u.other.com")},
		"own hosts on no organisation":     {p([]string{"www.other.com"}, "other.com")},
		"an own host outside the domain":   {p([]string{"www.other.com"}, "acme.com")},
		"an own host outside the zone":     {p([]string{"www.acme.com"}, "u.acme.com")},
		"the domain as an own host":        {p([]string{"acme.com"}, "acme.com")},
		"a zone as an own host":            {p([]string{"u.acme.com"}, "acme.com", "u.acme.com")},
		"an own host within another zone":  {p([]string{"a.u.acme.com"}, "acme.com"), {ID: "y", Domains: []string{"u.acme.com"}}},
		"an own host in upper case":        {p([]string{"WWW.acme.com"}, "acme.com")},
		"an own host with a root dot":      {p([]string{"www.acme.com."}, "acme.com")},
		"an own URL":                       {p([]string{"www.acme.com/x"}, "acme.com")},
		"a wildcard own host":              {p([]string{"*.acme.com"}, "acme.com")},
		"a public suffix":                  {p(nil, "vercel.app")},
		"a suffix below a registrable one": {p(nil, "googleapis.com")},
		"a zone with an empty label":       {p(nil, "u..acme.com")},
		"a zone with a root dot":           {p(nil, "u.acme.com.")},
		"an organisation's IP wildcard":    {{ID: "x", Domains: []string{"u.acme.com"}, Kind: KindIPWildcard}},
		"an IP wildcard with own hosts":    {{ID: "x", Domains: []string{"acme.com"}, Own: []string{"www.acme.com"}, Kind: KindIPWildcard}},
		"a zone listed twice":              {p(nil, "u.acme.com"), {ID: "y", Domains: []string{"U.acme.com"}}},
	} {
		if err := load(bad...); err == nil {
			t.Errorf("accepted %s: %+v", name, bad)
		}
	}
	if err := load(SharedPlatform{ID: "x", Domains: []string{"u.other.com"}, Kind: KindIPWildcard}); err != nil {
		t.Errorf("an IP wildcard zone of no organisation: %v", err)
	}
	// A user-content rule is about the organisation's own host, never a customer's.
	o := org(UserContent{Host: "u.acme.com"})
	o.SharedPlatforms = []SharedPlatform{p([]string{"www.acme.com"}, "acme.com")}
	if err := o.index(); err == nil {
		t.Error("accepted user content on a customer's host")
	}
	o = org(UserContent{Host: "www2.acme.com"})
	o.SharedPlatforms = []SharedPlatform{p([]string{"www2.acme.com"}, "acme.com")}
	if err := o.index(); err != nil {
		t.Error(err)
	}
}

// An organisation's domain is a registrable domain by the PSL: a name below one, listed by mistake,
// would match once it is a tenant of a platform, and a customer would pass as the organisation.
func TestOrganisationDomainRefused(t *testing.T) {
	for _, d := range []string{"tenant.acme.com", "vercel.app", "acme.com.", "u..acme.com", "x.alice.vercel.app"} {
		o := &Overlay{
			Organisations:   []Organisation{{ID: "acme", Domains: []string{"acme.com", d}}},
			SharedPlatforms: []SharedPlatform{{ID: "x", Domains: []string{"acme.com"}, Own: []string{"www.acme.com"}}},
		}
		if err := o.index(); err == nil {
			t.Errorf("accepted %q", d)
		}
	}
}

func TestOwnedPlatformSchema(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile(filepath.Join("..", "..", "schema", "overlay.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	repo, err := os.ReadFile(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	valid := func(platform string) error {
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(
			`{"organisations":[],"delegatedIdentityProviders":[],"sharedPlatforms":[{"id":"x","name":"X","evidence":[{"date":"2026-12-08","note":"x"}],` + platform + `}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return schema.Validate(doc)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(repo)))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(doc); err != nil {
		t.Errorf("the repository's overlay: %v", err)
	}
	if err := valid(`"domains":["acme.com"],"own":["www.acme.com"]`); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{
		`"domains":["acme.com"],"own":[]`,
		`"domains":["acme.com"],"own":["www.acme.com","www.acme.com"]`,
		`"domains":["acme.com"],"own":["WWW.acme.com"]`,
		`"domains":["acme.com"],"own":["www.acme.com/x"]`,
		`"domains":["acme.com"],"own":["*.acme.com"]`,
		`"domains":["acme.com"],"own":["www.acme.com"],"kind":"ipWildcard"`,
	} {
		if err := valid(bad); err == nil {
			t.Errorf("the schema accepted %s", bad)
		}
	}
}
