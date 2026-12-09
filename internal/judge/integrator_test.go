package judge

import (
	"testing"

	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// An integrator's wrapper is a claim from outside (SPEC.md, C and Integrators; issue #94): the
// remote runs where its namespace says, and is the integrator's, but names another company's service.
func TestIntegrator(t *testing.T) {
	ov := loadOverlay(t)
	cotlet := "https://cotlet.dev/mcp/v1/123formbuilder/connect"
	useful := "https://15five.usefulapi.io/mcp"
	for _, c := range []struct {
		what, name, title, status, url string
		rd                             *reading.Reading
		tier, why, relativeTo          string
		integrator                     string // C's integrator, "" when C does not fail for it
	}{
		{"cotlet wrapper", "dev.cotlet/123formbuilder", "123FormBuilder MCP Server and API by Cotlet", "active", cotlet, nil, TierThirdParty, "", "", "cotlet"},
		{"cotlet wrapper read", "dev.cotlet/123formbuilder", "123FormBuilder MCP Server and API by Cotlet", "active", cotlet, open, TierThirdParty, "", "", "cotlet"},
		{"usefulapi wrapper", "io.usefulapi/15five", "15Five MCP by usefulapi", "active", useful, nil, TierThirdParty, "", "", "usefulapi"},
		{"usefulapi wrapper, issuer on its own host", "io.usefulapi/15five", "15Five MCP by usefulapi", "active", useful, oauth("https://15five.usefulapi.io"), TierThirdParty, "", "", "usefulapi"},
		{"a namespace below", "io.usefulapi.eu/15five", "15Five MCP by usefulapi", "active", "https://15five.eu.usefulapi.io/mcp", nil, TierThirdParty, "", "", "usefulapi"},
		{"upper-case namespace", "IO.UsefulAPI/15five", "", "active", useful, nil, TierThirdParty, "", "", "usefulapi"},
		{"deprecated", "io.usefulapi/15five", "", "deprecated", useful, open, TierThirdParty, "", "", "usefulapi"},

		// The integrator's own server keeps the usual rules.
		{"own server", "dev.cotlet/cotlet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/cotlet", open, TierFirstParty, "", "cotlet.dev", ""},
		{"own server, unread", "dev.cotlet/cotlet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/cotlet", nil, TierUnconfirmed, UnconfirmedNotRead, "", ""},
		// A title that credits the integrator is the wrappers' form; it excepts nothing.
		{"own server named in the title", "dev.cotlet/123formbuilder", "Cotlet", "active", cotlet, open, TierThirdParty, "", "", "cotlet"},

		// Bypasses: what looks like the integrator's own name is another name.
		{"case", "dev.cotlet/Cotlet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"separator", "dev.cotlet/cot-let", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"underscore", "dev.cotlet/cot_let", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"an extra word", "dev.cotlet/cotlet-123formbuilder", "123FormBuilder by Cotlet", "active", cotlet, open, TierThirdParty, "", "", "cotlet"},
		{"confusable digit", "dev.cotlet/c0tlet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"confusable capital i", "dev.cotlet/cotIet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"confusable Cyrillic", "dev.cotlet/cоtlet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"trailing space", "dev.cotlet/cotlet ", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"namespace in another case", "DEV.COTLET/cotlet", "Cotlet", "active", "https://cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"a namespace below", "dev.cotlet.eu/cotlet", "Cotlet", "active", "https://eu.cotlet.dev/mcp/v1/x", open, TierThirdParty, "", "", "cotlet"},
		{"another integrator's own name", "io.usefulapi/cotlet", "Cotlet", "active", useful, open, TierThirdParty, "", "", "usefulapi"},

		// An integrator that wraps an overlay organisation: the organisation's claim is the one
		// reported, as before the integrator was listed.
		{"wraps an organisation", "dev.cotlet/notion", "Notion MCP Server and API by Cotlet", "active", "https://cotlet.dev/mcp/v1/notion", open, TierThirdParty, "", "", ""},
		{"wraps an organisation by title", "io.usefulapi/x", "Notion MCP by usefulapi", "active", useful, open, TierThirdParty, "", "", ""},

		// Warnings still come first, and other namespaces are untouched.
		{"issuer elsewhere", "io.usefulapi/15five", "", "active", useful, oauth("https://login.example.com"), TierWarning, "", "", "usefulapi"},
		{"look-alike host", "dev.cotlet/x", "", "active", "https://notion-mcp.net/mcp", open, TierWarning, "", "", "cotlet"},
		{"insecure", "io.usefulapi/15five", "", "active", "http://15five.usefulapi.io/mcp", open, TierWarning, "", "", "usefulapi"},
		{"other namespace of the same host", "com.example/15five", "15Five MCP by usefulapi", "active", useful, open, TierUnconfirmed, UnconfirmedHost, "", ""},
		{"similar namespace", "io.usefulapi2/x", "", "active", "https://x.usefulapi2.io/mcp", open, TierFirstParty, "", "usefulapi2.io", ""},
		{"a product of its own elsewhere", "software.brainiac/accounts-payable", "BRAINIAC Accounts Payable", "active", "https://brainiac.software/mcp", open, TierFirstParty, "", "brainiac.software", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Title: c.title, Status: c.status}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || got.RelativeTo != c.relativeTo || got.Facts.C.Integrator != c.integrator {
			t.Errorf("%s: %s by %q relative to %q, integrator %q; want %s %q %q %q; C %+v", c.what, got.Tier, got.UnconfirmedBy, got.RelativeTo, got.Facts.C.Integrator, c.tier, c.why, c.relativeTo, c.integrator, got.Facts.C)
		}
		if c.integrator != "" {
			if f := got.Facts.C; f.Result != Fail || f.Match != "integrator" || f.Organisation != "" || f.Detail == "" {
				t.Errorf("%s: C is %+v", c.what, f)
			}
		} else if got.Facts.C.Match == "integrator" {
			t.Errorf("%s: C is %+v", c.what, got.Facts.C)
		}
	}
}

// The reason a tier gives is C's detail, which says whose wrapper it is.
func TestIntegratorReason(t *testing.T) {
	ov := loadOverlay(t)
	got := Judge(registry.Entry{Name: "dev.cotlet/123formbuilder", Status: "active"},
		registry.Remote{Type: "streamable-http", URL: "https://cotlet.dev/mcp/v1/123formbuilder"}, ov, open, nil)
	want := "published by Cotlet, which publishes servers for other services, run on cotlet.dev"
	if len(got.Reasons) != 1 || got.Reasons[0] != want {
		t.Errorf("reasons %q, want %q", got.Reasons, want)
	}
}

// The order C reports in (SPEC.md, C): an organisation's brand term, then its website, then the
// integrator; what is still C pass for an integrator's own server follows the other facts.
func TestIntegratorPrecedence(t *testing.T) {
	ov := loadOverlay(t)
	const useful = "https://15five.usefulapi.io/mcp"
	for _, c := range []struct {
		what, name, title, site, status, url string
		tier, why                            string
		cResult, match, org, integrator      string
	}{
		{"brand term first", "dev.cotlet/notion", "Notion MCP Server and API by Cotlet", "", "active", "https://cotlet.dev/mcp/v1/notion", TierThirdParty, "", Fail, "term", "notion", ""},
		{"website before the integrator", "io.usefulapi/x", "X MCP by usefulapi", "https://www.notion.com/product", "active", useful, TierThirdParty, "", Fail, "websiteUrl", "notion", ""},
		{"integrator", "io.usefulapi/15five", "15Five MCP by usefulapi", "https://usefulapi.io/15five/", "active", useful, TierThirdParty, "", Fail, "integrator", "", "usefulapi"},
		{"deleted", "io.usefulapi/15five", "", "", "deleted", useful, TierWarning, "", Fail, "integrator", "", "usefulapi"},
		// The own server on a host outside its namespace: C passes, H fails.
		{"own server elsewhere", "dev.cotlet/cotlet", "Cotlet", "", "active", "https://cotlet.example.net/mcp", TierUnconfirmed, UnconfirmedHost, Pass, "", "", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Title: c.title, WebsiteURL: c.site, Status: c.status},
			registry.Remote{Type: "streamable-http", URL: c.url}, ov, open, nil)
		f := got.Facts.C
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || f.Result != c.cResult || f.Match != c.match || f.Organisation != c.org || f.Integrator != c.integrator {
			t.Errorf("%s: %s by %q, C %+v; want %s %q, C %s %q %q %q", c.what, got.Tier, got.UnconfirmedBy, f, c.tier, c.why, c.cResult, c.match, c.org, c.integrator)
		}
	}
}

// The integrators the repository's overlay lists besides Cotlet and UsefulAPI (issues #98 and #101): their
// wrappers are third-party, their own servers keep the usual rules, and a host outside the
// namespace (insightfulmcp.com) does not stop C failing. match and integrator are C's, always
// compared: "" is a C that does not fail.
func TestListedIntegrators(t *testing.T) {
	ov := loadOverlay(t)
	const ins = "https://airtable.insightfulmcp.com/"
	for _, c := range []struct {
		what, name, title, url string
		rd                     *reading.Reading
		tier, why, relativeTo  string
		match, integrator      string
	}{
		{"insightfulpipe wrapper", "com.insightfulpipe/airtable", "Airtable MCP by InsightfulPipe", ins, open, TierThirdParty, "", "", "integrator", "insightfulpipe"},
		{"insightfulpipe wrapper, unread", "com.insightfulpipe/airtable", "Airtable MCP by InsightfulPipe", ins, nil, TierThirdParty, "", "", "integrator", "insightfulpipe"},
		{"insightfulpipe wrapper on the namespace's domain", "com.insightfulpipe/airtable", "", "https://insightfulpipe.com/airtable", open, TierThirdParty, "", "", "integrator", "insightfulpipe"},
		{"insightfulpipe own server", "com.insightfulpipe/mcp", "InsightfulPipe", "https://main.insightfulmcp.com/", open, TierUnconfirmed, UnconfirmedHost, "", "", ""},
		{"insightfulpipe own server on its domain", "com.insightfulpipe/mcp", "InsightfulPipe", "https://insightfulpipe.com/mcp", open, TierFirstParty, "", "insightfulpipe.com", "", ""},
		{"insightfulpipe own name in another case", "com.insightfulpipe/MCP", "InsightfulPipe", "https://main.insightfulmcp.com/", open, TierThirdParty, "", "", "integrator", "insightfulpipe"},
		{"universalmcp wrapper", "app.universalmcp/big-cartel", "Big Cartel by UniversalMCP", "https://api.universalmcp.app/mcp/big-cartel", open, TierThirdParty, "", "", "integrator", "universalmcp"},
		{"universalmcp own server", "app.universalmcp/hub", "Universal MCP", "https://api.universalmcp.app/mcp/hub", open, TierFirstParty, "", "universalmcp.app", "", ""},
		{"universalmcp own name with a separator", "app.universalmcp/h-ub", "Universal MCP", "https://api.universalmcp.app/mcp/hub", open, TierThirdParty, "", "", "integrator", "universalmcp"},
		{"wondel wrapper", "ai.wondel/nbp", "NBP MCP", "https://mcp.wondel.ai/nbp/mcp", open, TierThirdParty, "", "", "integrator", "wondel"},
		{"wondel own server", "ai.wondel/mcp", "Wondel.ai MCP servers", "https://mcp.wondel.ai/mcp", open, TierFirstParty, "", "wondel.ai", "", ""},
		{"sprites wrapper", "ai.sprites/attio", "Attio by Sprites", "https://mcp.sprites.ai/mcp", open, TierThirdParty, "", "", "integrator", "sprites"},
		{"sprites wrapper, titled in brackets", "ai.sprites/pipedrive", "Pipedrive (Sprites)", "https://mcp.sprites.ai/mcp", open, TierThirdParty, "", "", "integrator", "sprites"},
		{"sprites own server", "ai.sprites/ads", "Sprites Ads", "https://mcp.sprites.ai/mcp", open, TierFirstParty, "", "sprites.ai", "", ""},
		{"sprites own feature", "ai.sprites/seo", "SEO by Sprites", "https://mcp.sprites.ai/mcp", open, TierFirstParty, "", "sprites.ai", "", ""},
		{"sprites own name in another case", "ai.sprites/Ads", "Sprites Ads", "https://mcp.sprites.ai/mcp", open, TierThirdParty, "", "", "integrator", "sprites"},
		{"hasdata wrapper", "com.hasdata/zillow", "HasData Zillow", "https://mcp.hasdata.com/mcp?apis=zillow", open, TierThirdParty, "", "", "integrator", "hasdata"},
		{"hasdata own server", "com.hasdata/hasdata", "HasData", "https://mcp.hasdata.com/mcp", open, TierFirstParty, "", "hasdata.com", "", ""},
		{"hasdata own feature", "com.hasdata/web-scraping", "HasData Web Scraping", "https://mcp.hasdata.com/mcp?apis=web-scraping", open, TierFirstParty, "", "hasdata.com", "", ""},
		{"hasdata own name in another case", "com.hasdata/HasData", "HasData", "https://mcp.hasdata.com/mcp", open, TierThirdParty, "", "", "integrator", "hasdata"},
		// aisa and agentapigate are not listed (SPEC.md, Integrators).
		{"aisa", "one.aisa/apollo", "AIsa Apollo", "https://mcp.aisa.one/apollo/mcp", open, TierFirstParty, "", "aisa.one", "", ""},
		{"agentapigate", "ai.agentapigate/domain-whois", "AgentAPIGate — Domain WHOIS, RDAP, DNS & SSL Lookup API", "https://mcp.agentapigate.ai/mcp", open, TierFirstParty, "", "agentapigate.ai", "", ""},
		// An organisation's brand term is reported first, as before the integrator was listed.
		{"wondel wrapper of a brand", "ai.wondel/notion", "Notion MCP", "https://mcp.wondel.ai/notion/mcp", open, TierThirdParty, "", "", "term", ""},
		// jojapi is no integrator: its servers are other publishers' APIs, so a listing is a platform
		// account's (TestPathAccountListing).
		{"jojapi", "com.jojapi/similarweb", "", "https://mcp.jojapi.com/similarweb", open, TierUnconfirmed, UnconfirmedPlatform, "", "", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Title: c.title, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || got.RelativeTo != c.relativeTo || got.Facts.C.Match != c.match || got.Facts.C.Integrator != c.integrator {
			t.Errorf("%s: %s by %q relative to %q, C %+v; want %s %q %q, match %q integrator %q", c.what, got.Tier, got.UnconfirmedBy, got.RelativeTo, got.Facts.C, c.tier, c.why, c.relativeTo, c.match, c.integrator)
		}
	}
}
