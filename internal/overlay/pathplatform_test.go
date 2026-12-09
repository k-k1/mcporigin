package overlay

import (
	"os"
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
		"domains as well":               {with(func(p *SharedPlatform) { p.Domains = []string{"platform.ai"} })},
		"no host":                       {with(func(p *SharedPlatform) { p.Host = "" })},
		"a public suffix as host":       {with(func(p *SharedPlatform) { p.Host, p.Namespace = "vercel.app", "app.vercel" })},
		"a public suffix as namespace":  {with(func(p *SharedPlatform) { p.Namespace = "ai" })},
		"no namespace":                  {with(func(p *SharedPlatform) { p.Namespace = "" })},
		"a GitHub namespace":            {with(func(p *SharedPlatform) { p.Namespace, p.Host = "io.github.alice", "alice.github.io" })},
		"host outside the namespace":    {with(func(p *SharedPlatform) { p.Host = "server.other.ai" })},
		"an organisation's host":        {with(func(p *SharedPlatform) { p.Namespace, p.Host = "com.acme", "server.acme.com" })},
		"own a bare @":                  {with(func(p *SharedPlatform) { p.Own = []string{"@"} })},
		"own a dot segment":             {with(func(p *SharedPlatform) { p.Own = []string{".."} })},
		"own empty":                     {with(func(p *SharedPlatform) { p.Own = []string{""} })},
		"own a root with a path":        {with(func(p *SharedPlatform) { p.Own = []string{"/a"} })},
		"own a root twice":              {with(func(p *SharedPlatform) { p.Own = []string{"//"} })},
		"exact on a domain platform":    {{ID: "x", Domains: []string{"x.ai"}, Exact: true}},
		"own with a slash":              {with(func(p *SharedPlatform) { p.Own = []string{"@a/b"} })},
		"own with an escape":            {with(func(p *SharedPlatform) { p.Own = []string{"@a%2f"} })},
		"prefix and own with @":         {with(func(p *SharedPlatform) { p.Prefix = "s" })},
		"prefix starting with @":        {with(func(p *SharedPlatform) { p.Prefix, p.Own = "@s", []string{"a"} })},
		"prefix with a slash":           {with(func(p *SharedPlatform) { p.Prefix, p.Own = "s/t", []string{"a"} })},
		"prefix with an escape":         {with(func(p *SharedPlatform) { p.Prefix, p.Own = "%73", []string{"a"} })},
		"prefix a dot segment":          {with(func(p *SharedPlatform) { p.Prefix, p.Own = "..", []string{"a"} })},
		"prefix and own a dot segment":  {with(func(p *SharedPlatform) { p.Prefix, p.Own = "s", []string{".."} })},
		"prefix and own with a slash":   {with(func(p *SharedPlatform) { p.Prefix, p.Own = "s", []string{"a/b"} })},
		"prefix and own with an escape": {with(func(p *SharedPlatform) { p.Prefix, p.Own = "s", []string{"a%2f"} })},
		"prefix on a domain platform":   {{ID: "x", Domains: []string{"x.ai"}, Prefix: "s"}},
		"the host twice":                {good, with(func(p *SharedPlatform) { p.ID = "q" })},
		"a host on a domain platform":   {{ID: "x", Domains: []string{"x.ai"}, Host: "server.x.ai"}},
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
	for _, ok := range []string{base, base + `,"own":["@platform"]`, base + `,"own":["platform","/","a.b_c~d-e"]`, base + `,"prefix":"s","own":["/"]`, base + `,"prefix":"s"`, base + `,"prefix":"s","own":["platform","a.b_c~d-e"]`} {
		if err := valid(ok); err != nil {
			t.Error(err)
		}
	}
	for _, bad := range []string{
		`"kind":"pathAccount","namespace":"ai.platform"`,
		`"kind":"pathAccount","host":"server.platform.ai"`,
		base + `,"domains":["platform.ai"]`,
		base + `,"own":["@"]`,
		base + `,"own":["."]`,
		base + `,"own":[".."]`,
		base + `,"own":["//"]`,
		base + `,"own":["/a"]`,
		base + `,"own":["@a/b"]`,
		base + `,"own":["a%2f"]`,
		base + `,"prefix":"s","own":["/a"]`,
		base + `,"prefix":"@s"`, base + `,"prefix":".."`, base + `,"prefix":"."`, base + `,"prefix":"a/b"`, base + `,"prefix":"%73"`, base + `,"prefix":""`,
		base + `,"prefix":"s","own":["@platform"]`, base + `,"prefix":"s","own":[".."]`, base + `,"prefix":"s","own":["a/b"]`, base + `,"prefix":"s","own":["a%2f"]`,
		`"domains":["platform.ai"],"prefix":"s"`,
		`"domains":["platform.ai"],"host":"server.platform.ai"`,
		`"domains":["platform.ai"],"own":["@platform"]`,
		`"namespace":"ai.platform","host":"server.platform.ai"`,
	} {
		if err := valid(bad); err == nil {
			t.Errorf("the schema accepted %s", bad)
		}
	}
}

// Two entries whose hosts are variants of one another: the one whose namespace does not cover the
// entry's does not hide the one that does, and only the entry listing the host finds an own account.
func TestPathAccountOverlappingEntries(t *testing.T) {
	o := &Overlay{SharedPlatforms: []SharedPlatform{
		{ID: "a", Kind: KindPathAccount, Namespace: "ai.platform", Host: "server.platform.ai", Own: []string{"@a"}},
		{ID: "b", Kind: KindPathAccount, Namespace: "ai.platform.server.www", Host: "www.server.platform.ai", Own: []string{"@b"}},
		{ID: "c", Kind: KindPathAccount, Namespace: "ai.platform.xn--erver-wjf", Host: "xn--erver-wjf.platform.ai", Own: []string{"@c"}},
	}}
	if err := o.index(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		d, host, account string
		want             bool
	}{
		{"platform.ai", "www.server.platform.ai", "@alice", true},
		{"platform.ai", "www.server.platform.ai", "@a", true},
		{"platform.ai", "www.server.platform.ai", "@b", true},
		{"platform.ai", "xn--erver-wjf.platform.ai", "@alice", true},
		{"platform.ai", "xn--erver-wjf.platform.ai", "@c", true},
		{"platform.ai", "server.platform.ai", "@a", false},
		{"www.server.platform.ai", "www.server.platform.ai", "@alice", true},
		{"www.server.platform.ai", "www.server.platform.ai", "@b", false},
		{"xn--erver-wjf.platform.ai", "xn--erver-wjf.platform.ai", "@c", false},
		{"platform.ai", "mcp.platform.ai", "@alice", false},
	} {
		// Many times: the entries are kept in a map, whose order must not matter.
		for range 20 {
			if got := o.PathAccount(c.d, c.host, "https://"+c.host+"/"+c.account+"/x"); got != c.want {
				t.Errorf("%s on %s under %s: %v, want %v", c.account, c.host, c.d, got, c.want)
				break
			}
		}
	}
}

// A platform that names the account after a fixed segment (mcp.yomitasu.jp/s/<account>/mcp): the
// segment is matched like the account is, exactly and plainly, and whatever is not plainly an own
// account's URL is an account's.
func TestPathAccountPrefix(t *testing.T) {
	o := &Overlay{SharedPlatforms: []SharedPlatform{
		{ID: "a", Kind: KindPathAccount, Namespace: "jp.platform", Host: "mcp.platform.jp", Prefix: "s", Own: []string{"own", "Own-2"}},
		{ID: "b", Kind: KindPathAccount, Namespace: "ai.other", Host: "server.other.ai", Own: []string{"@other"}},
	}}
	if err := o.index(); err != nil {
		t.Fatal(err)
	}
	const h = "https://mcp.platform.jp"
	for u, want := range map[string]bool{
		// Own accounts, plainly: with a further path, and with a final slash.
		h + "/s/own": false, h + "/s/own/": false, h + "/s/own/mcp": false, h + "/s/Own-2/mcp/": false, h + "/s/own/a/b.c": false,
		// Another account, another prefix, none, or the account where the prefix is.
		h + "/s/alice/mcp": true, h + "/s/owner/mcp": true, h + "/s/own-2/mcp": true, h + "/s/Own/mcp": true,
		h + "/own/mcp": true, h + "/s": true, h + "/s/": true, h + "/": true, h: true,
		h + "/t/own/mcp": true, h + "/S/own/mcp": true, h + "/s/s/own": true, h + "/x/s/own/mcp": true,
		// Dot segments, escapes, separators and empty segments, around the prefix and the account.
		h + "/s/alice/../own/mcp": true, h + "/s/own/../alice/mcp": true, h + "/./s/own/mcp": true, h + "/s/./own/mcp": true,
		h + "/s/../s/own/mcp": true, h + "/s/own/..": true, h + "/s/%2e%2e/own": true, h + "/s/own/%2E%2e/alice": true,
		h + "/%73/own/mcp": true, h + "/s/%6fwn/mcp": true, h + "/s/own%2f..%2falice": true, h + "/s%2fown/mcp": true,
		h + `/s/own\..\alice`: true, h + "/s/own%5c..%5calice": true, h + "//s/own/mcp": true, h + "/s//own/mcp": true,
		h + "/s/own//mcp": true, h + "/s/own//": true, h + "/s/own/ ": true, h + "/s/own/mcp y": true, h + "/s/own/{x}": true,
		h + "/s/own%00": true, h + "/s/own;x/mcp": true, h + "/s/own@x": true, h + "/s/@own": true,
		// Query, fragment, userinfo, port, case and other spellings of the host.
		h + "/s/own/mcp?a=1": true, h + "/s/own/mcp?": true, h + "/s/own/mcp#a": true, h + "/s/alice?/s/own": true,
		"https://u@mcp.platform.jp/s/own/mcp": true, "https://mcp.platform.jp:443/s/own/mcp": true, "https://mcp.platform.jp./s/own/mcp": true,
		"https://MCP.platform.jp/s/own/mcp": true, "https://www.mcp.platform.jp/s/own/mcp": true, "http://mcp.platform.jp/s/own/mcp": true,
		"https://xn--mcp-wjf.platform.jp/s/own/mcp": true, // an internationalised name could pass for the host
	} {
		host := strings.TrimPrefix(u, "https://")
		host = strings.TrimPrefix(host, "http://")
		host, _, _ = strings.Cut(host, "/")
		host = strings.ToLower(strings.TrimSuffix(host[strings.LastIndex(host, "@")+1:], "."))
		host = strings.TrimSuffix(host, ":443")
		if got := o.PathAccount("platform.jp", host, u); got != want {
			t.Errorf("%q: path account %v, want %v", u, got, want)
		}
	}
	// Without exact, what is below an own account is its own (as for Yomitasu's /s/yomitasu-jp/mcp), and
	// with it, nothing is.
	o2 := &Overlay{SharedPlatforms: []SharedPlatform{
		{ID: "e", Kind: KindPathAccount, Namespace: "jp.exact", Host: "mcp.exact.jp", Prefix: "s", Exact: true, Own: []string{"own"}},
	}}
	if err := o2.index(); err != nil {
		t.Fatal(err)
	}
	for u, want := range map[string]bool{
		"https://mcp.exact.jp/s/own": false, "https://mcp.exact.jp/s/own/": false, "https://mcp.exact.jp/s/own/mcp": true, "https://mcp.exact.jp/s/own//": true,
	} {
		if got := o2.PathAccount("exact.jp", "mcp.exact.jp", u); got != want {
			t.Errorf("exact %q: path account %v, want %v", u, got, want)
		}
	}
	// A platform without a prefix does not take the prefix form for an own account, nor the reverse.
	for u, want := range map[string]bool{
		"https://server.other.ai/@other/x": false, "https://server.other.ai/s/@other/x": true, "https://server.other.ai/other/x": true,
	} {
		if got := o.PathAccount("other.ai", "server.other.ai", u); got != want {
			t.Errorf("%q: path account %v, want %v", u, got, want)
		}
	}
	// The prefix is no account: the other platform's accounts are not own under this one's prefix.
	if !o.PathAccount("platform.jp", "mcp.platform.jp", h+"/s/@other/x") {
		t.Error("an account of another platform is own here")
	}
}

// The same JSON through Load and through the schema: the loader refuses what the schema does, a
// written-but-empty or null prefix and own item included, and neither panics.
func TestPathPlatformJSON(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile(filepath.Join("..", "..", "schema", "overlay.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	const base = `"kind":"pathAccount","namespace":"ai.platform","host":"server.platform.ai"`
	for _, c := range []struct {
		platform string
		ok       bool
	}{
		{base, true},
		{base + `,"own":["@a"]`, true},
		{base + `,"exact":true,"own":["a"]`, true},
		{`"kind":"path\u0041ccount","namespace":"ai.platform","host":"server.platform.ai","exact":true`, true},
		{`"kind":"ipWildcard","domains":["platform.ai"],"exact":true`, false},
		{`"kind":"ipW\u0069ldcard","domains":["platform.ai"],"exact":true`, false},
		{base + `,"exact":false`, true},
		{base + `,"exact":null`, false},
		{base + `,"exact":"true"`, false},
		{base + `,"Exact":true`, false},
		{base + `,"EXACT":false`, false},
		{`"domains":["platform.ai"],"exact":true`, false},
		{`"domains":["platform.ai"],"exact":false`, false},
		{base + `,"own":["a","@b","/","c.d_e~f-g","a@b"]`, true},
		{base + `,"prefix":"s","own":["/","a"]`, true},
		{base + `,"own":["@"]`, false},
		{base + `,"own":["."]`, false},
		{base + `,"own":[".."]`, false},
		{base + `,"own":["a/b"]`, false},
		{base + `,"own":["a%2f"]`, false},
		{base + `,"own":["//"]`, false},
		{base + `,"own":["/a"]`, false},
		{base + `,"prefix":"s","own":["/a"]`, false},
		{base + `,"prefix":"s"`, true},
		{base + `,"prefix":"s","own":["a","b.c_d~e-f","a@b"]`, true},
		{base + `,"prefix":"s@x"`, true},
		{base + `,"prefix":"s","own":[""]`, false},
		{base + `,"prefix":"s","own":[null]`, false},
		{base + `,"own":[""]`, false},
		{base + `,"own":[null]`, false},
		{base + `,"own":[" "]`, false},
		{base + `,"prefix":""`, false},
		{base + `,"prefix":null`, false},
		{base + `,"Prefix":"s","own":["x"]`, false},
		{base + `,"Prefix":"","own":["@x"]`, false},
		{base + `,"Prefix":null,"own":["@x"]`, false},
		{base + `,"PREFIX":"s"`, false},
		{base + `,"prefix":"s","Prefix":"t"`, false},
		{base + `,"prefix":"s","Prefix":""`, false},
		{`"domains":["platform.ai"],"Prefix":""`, false},
		{base + `,"prefix":"@s"`, false},
		{base + `,"prefix":"."`, false},
		{base + `,"prefix":".."`, false},
		{base + `,"prefix":"a/b"`, false},
		{base + `,"prefix":"s","own":["@a"]`, false},
		{base + `,"prefix":"s","own":["."]`, false},
		{base + `,"prefix":"s","own":[".."]`, false},
		{base + `,"prefix":"s","own":["a/b"]`, false},
		{`"domains":["platform.ai"],"prefix":""`, false},
		{`"domains":["platform.ai"],"prefix":null`, false},
		{`"domains":["platform.ai"],"prefix":"s"`, false},
		{`"kind":"ipWildcard","domains":["platform.ai"],"prefix":""`, false},
	} {
		doc := `{"organisations":[],"delegatedIdentityProviders":[],"sharedPlatforms":[{"id":"x","name":"X","evidence":[{"date":"2026-12-09","note":"x"}],` + c.platform + `}]}`
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(doc))
		if err != nil {
			t.Fatal(err)
		}
		if got := schema.Validate(v) == nil; got != c.ok {
			t.Errorf("the schema on %s: valid %v, want %v", c.platform, got, c.ok)
		}
		file := filepath.Join(t.TempDir(), "overlay.json")
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(file); (err == nil) != c.ok {
			t.Errorf("Load on %s: %v, want ok %v", c.platform, err, c.ok)
		}
	}
}

// A platform whose first segment names a listing, not an account (mcp.jojapi.com/<slug>), with the
// same server also under a prefix on another host (jojapi.com/mcp/<slug>). Own listings and the
// root gateway are plain, and every other spelling is an account's.
func TestPathAccountListing(t *testing.T) {
	o := &Overlay{SharedPlatforms: []SharedPlatform{
		{ID: "a", Kind: KindPathAccount, Namespace: "com.platform", Host: "mcp.platform.com", Exact: true, Own: []string{"/", "mine"}},
		{ID: "b", Kind: KindPathAccount, Namespace: "com.platform", Host: "platform.com", Prefix: "mcp", Exact: true, Own: []string{"/", "mine"}},
		{ID: "c", Kind: KindPathAccount, Namespace: "ai.other", Host: "server.other.ai", Own: []string{"@other"}},
	}}
	if err := o.index(); err != nil {
		t.Fatal(err)
	}
	const h, a = "https://mcp.platform.com", "https://platform.com/mcp"
	for u, want := range map[string]bool{
		// Own: the listing, with a final slash or without, and the root gateway.
		h + "/mine": false, h + "/mine/": false, h: false, h + "/": false,
		a + "/mine": false, a + "/mine/": false, a: false, a + "/": false,
		// Exact: nothing below the own listing is its own, at either host.
		h + "/mine/mcp": true, h + "/mine/other": true, h + "/mine/a/b": true, a + "/mine/other": true, a + "/mine/mcp": true, a + "/mine/a/b": true,
		// Another listing, and the own listing in another spelling.
		h + "/other": true, h + "/mine2": true, h + "/Mine": true, h + "/mine%2f": true, h + "/%6dine": true,
		h + "/x/mine": true, h + "//mine": true, h + "/mine//": true, h + "/mine/..": true, h + "/./mine": true,
		h + "/mine/../other": true, h + "/mine?a=1": true, h + "/mine#a": true, h + "/?mine": true, h + "/#": true, h + "?": true, h + "#": true,
		h + "//": true, h + "/ ": true, h + "/mine ": true, h + `/mine\..\other`: true, h + "/mine;x": true,
		// The alias: the prefix alone is the root, every other path is a listing or not one.
		a + "/other": true, a + "/Mine": true, a + "/mine/../other": true, a + "//": true, a + "//mine": true, a + "/mcp/mine": true,
		a + "?": true, a + "#": true, a + "/?x": true, "https://platform.com/mine": true, "https://platform.com/": true, "https://platform.com": true,
		"https://platform.com/MCP/mine": true, "https://platform.com/mcp%2fmine": true, "https://platform.com/./mcp/mine": true,
		"https://platform.com/mcp/./mine": true, "https://platform.com/mcpx/mine": true,
		// The same under another host: one spelling of the host is an own one.
		"https://www.mcp.platform.com/mine": true, "https://www.mcp.platform.com": true, "https://www.platform.com/mcp/mine": true, "https://www.platform.com/mcp": true,
		"https://u@mcp.platform.com/mine": true, "https://mcp.platform.com:443/mine": true, "https://mcp.platform.com:443": true, "https://mcp.platform.com./mine": true,
		"https://MCP.platform.com/mine": true, "http://mcp.platform.com/mine": true,
		"https://u@platform.com/mcp/mine": true, "https://platform.com:443/mcp/mine": true, "https://platform.com./mcp/mine": true,
		"https://Platform.com/mcp/mine": true, "http://platform.com/mcp/mine": true, "https://xn--mcp-wjf.platform.com/mine": true,
	} {
		host := strings.TrimPrefix(u, "https://")
		host = strings.TrimPrefix(host, "http://")
		host, _, _ = strings.Cut(host, "/")
		host, _, _ = strings.Cut(host, "?")
		host, _, _ = strings.Cut(host, "#")
		host = strings.ToLower(strings.TrimSuffix(host[strings.LastIndex(host, "@")+1:], "."))
		host = strings.TrimSuffix(host, ":443")
		if got := o.PathAccount("platform.com", host, u); got != want {
			t.Errorf("%q: path account %v, want %v", u, got, want)
		}
	}
	// Another platform's own is not own here, and a root is nobody's where own does not list it.
	for u, want := range map[string]bool{
		"https://server.other.ai": true, "https://server.other.ai/": true, "https://server.other.ai/@other": false, "https://server.other.ai/other": true,
	} {
		if got := o.PathAccount("other.ai", "server.other.ai", u); got != want {
			t.Errorf("%q: path account %v, want %v", u, got, want)
		}
	}
}
