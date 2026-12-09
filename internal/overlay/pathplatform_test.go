package overlay

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// A pathAccount platform, and the entries that are refused: by the loader, and by the schema where
// the schema can tell.
func TestPathPlatformEntries(t *testing.T) {
	good := SharedPlatform{ID: "p", Kind: KindPathAccount, Namespace: "ai.platform", Host: "server.platform.ai", Own: []string{"@platform"}}
	load := func(ps ...SharedPlatform) error {
		o := &Overlay{Organisations: []Organisation{{ID: "acme", Domains: []string{"acme.com"}}}, SharedPlatforms: ps}
		return o.index()
	}
	if err := load(good); err != nil {
		t.Fatal(err)
	}
	with := func(f func(*SharedPlatform)) SharedPlatform {
		p := good
		f(&p)
		return p
	}
	for name, bad := range map[string][]SharedPlatform{
		"domains as well":              {with(func(p *SharedPlatform) { p.Domains = []string{"platform.ai"} })},
		"no host":                      {with(func(p *SharedPlatform) { p.Host = "" })},
		"a public suffix as host":      {with(func(p *SharedPlatform) { p.Host, p.Namespace = "vercel.app", "app.vercel" })},
		"a public suffix as namespace": {with(func(p *SharedPlatform) { p.Namespace = "ai" })},
		"no namespace":                 {with(func(p *SharedPlatform) { p.Namespace = "" })},
		"a GitHub namespace":           {with(func(p *SharedPlatform) { p.Namespace, p.Host = "io.github.alice", "alice.github.io" })},
		"host outside the namespace":   {with(func(p *SharedPlatform) { p.Host = "server.other.ai" })},
		"an organisation's host":       {with(func(p *SharedPlatform) { p.Namespace, p.Host = "com.acme", "server.acme.com" })},
		"own without @":                {with(func(p *SharedPlatform) { p.Own = []string{"platform"} })},
		"own with a slash":             {with(func(p *SharedPlatform) { p.Own = []string{"@a/b"} })},
		"own with an escape":           {with(func(p *SharedPlatform) { p.Own = []string{"@a%2f"} })},
		"the host twice":               {good, with(func(p *SharedPlatform) { p.ID = "q" })},
		"a host on a domain platform":  {{ID: "x", Domains: []string{"x.ai"}, Host: "server.x.ai"}},
	} {
		if err := load(bad...); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	schema, err := jsonschema.NewCompiler().Compile(filepath.Join("..", "..", "schema", "overlay.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	valid := func(platform string) error {
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(
			`{"organisations":[],"delegatedIdentityProviders":[],"sharedPlatforms":[{"id":"x","name":"X","evidence":[{"date":"2026-12-09","note":"x"}],` + platform + `}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return schema.Validate(doc)
	}
	const base = `"kind":"pathAccount","namespace":"ai.platform","host":"server.platform.ai"`
	for _, ok := range []string{base, base + `,"own":["@platform"]`} {
		if err := valid(ok); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []string{
		`"kind":"pathAccount","namespace":"ai.platform"`,
		`"kind":"pathAccount","host":"server.platform.ai"`,
		base + `,"domains":["platform.ai"]`,
		base + `,"own":["platform"]`,
		base + `,"own":["@a/b"]`,
		base + `,"own":["www.platform.ai"]`,
		`"domains":["platform.ai"],"host":"server.platform.ai"`,
		`"domains":["platform.ai"],"own":["@platform"]`,
		`"namespace":"ai.platform","host":"server.platform.ai"`,
	} {
		if err := valid(bad); err == nil {
			t.Errorf("the schema accepted %s", bad)
		}
	}
}
