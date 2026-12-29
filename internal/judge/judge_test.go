package judge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

func loadOverlay(t *testing.T) *overlay.Overlay {
	t.Helper()
	// go test runs in the package directory.
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

func oauth(issuer string) *reading.Reading {
	return &reading.Reading{At: "2026-12-05T00:00:00Z", Challenge: true, AuthorizationServers: []string{issuer}, Issuer: issuer}
}

var open = &reading.Reading{At: "2026-12-05T00:00:00Z", Status: 200}

// The first nine rows are the servers measured on 2026-12-05 (see the overlay's evidence).
func TestJudge(t *testing.T) {
	ov := loadOverlay(t)
	empty := &overlay.Overlay{}
	cases := []struct {
		name, title, status, url string
		rd                       *reading.Reading
		ov                       *overlay.Overlay
		tier, relativeTo         string
	}{
		{"com.notion/mcp", "Notion", "active", "https://mcp.notion.com/mcp", oauth("https://mcp.notion.com"), ov, TierFirstParty, "Notion"},
		{"app.linear/linear", "Linear", "active", "https://mcp.linear.app/mcp", oauth("https://mcp.linear.app"), ov, TierFirstParty, "Linear"},
		{"com.atlassian/atlassian-mcp-server", "Atlassian", "active", "https://mcp.atlassian.com/v2/mcp", oauth("https://auth.atlassian.com/abc"), ov, TierFirstParty, "Atlassian"},
		{"com.figma.mcp/mcp", "Figma", "active", "https://mcp.figma.com/mcp", oauth("https://api.figma.com"), ov, TierFirstParty, "Figma"},
		{"com.stripe/mcp", "Stripe", "active", "https://mcp.stripe.com", oauth("https://access.stripe.com/mcp"), ov, TierFirstParty, "Stripe"},
		{"com.vercel/vercel-mcp", "Vercel", "active", "https://mcp.vercel.com", oauth("https://vercel.com"), ov, TierFirstParty, "Vercel"},
		{"io.github.github/github-mcp-server", "GitHub", "active", "https://api.githubcopilot.com/mcp/", oauth("https://github.com/login/oauth"), ov, TierFirstParty, "GitHub"},
		{"com.insightfulpipe/notion", "Notion", "active", "https://notion.insightfulmcp.com/", oauth("https://notion.insightfulmcp.com/"), ov, TierThirdParty, ""},
		{"io.github.pipeworx-io/notion_connect", "", "active", "https://gateway.pipeworx.io/notion_connect/mcp", open, ov, TierThirdParty, ""},

		// Without the overlay GitHub's own server binds nothing, and its token comes from another
		// domain than the server: exactly the shape of a server that collects tokens for a service
		// it is not. The gateway claims nothing anyone can check. Neither is ever first-party.
		{"io.github.github/github-mcp-server", "GitHub", "active", "https://api.githubcopilot.com/mcp/", oauth("https://github.com/login/oauth"), empty, TierWarning, ""},
		{"io.github.pipeworx-io/notion_connect", "", "active", "https://gateway.pipeworx.io/notion_connect/mcp", open, empty, TierUnconfirmed, ""},

		// A small vendor's own server is first-party relative to its own domain.
		{"ac.compare/air-conditioners", "", "active", "https://compare.ac/api/mcp", open, ov, TierFirstParty, "compare.ac"},
		{"ac.compare/air-conditioners", "", "active", "https://compare.ac/api/mcp", nil, ov, TierUnconfirmed, ""},
		// A public-suffix subdomain is its own domain, never the platform's, and an account there
		// says nothing about who holds it (#67).
		{"app.vercel.stripecheckup/stripecheckup", "", "active", "https://stripecheckup.vercel.app/api/mcp", open, ov, TierUnconfirmed, ""},
		// The publisher lists a host outside its namespace.
		{"com.example/x", "", "active", "https://mcp.other.com/mcp", open, ov, TierUnconfirmed, ""},

		{"com.notlon/mcp", "", "active", "https://mcp.notlon.com/mcp", open, ov, TierWarning, ""},
		{"com.notion-mcp/x", "", "active", "https://notion-mcp.com/mcp", open, ov, TierWarning, ""},
		{"com.example/x", "", "active", "https://mcp.example.com/mcp", oauth("https://auth.other.com"), ov, TierWarning, ""},
		{"com.example/x", "", "deleted", "https://mcp.example.com/mcp", open, ov, TierWarning, ""},
		{"com.example/x", "", "active", "http://mcp.example.com/mcp", nil, ov, TierWarning, ""},
		{"com.example/x", "", "deprecated", "https://mcp.example.com/mcp", open, ov, TierUnconfirmed, ""},
		{"com.example/x", "", "active", "https://{env}.example.com/mcp", nil, ov, TierUnconfirmed, ""},
		// No answer says nothing about authentication: never first-party on it.
		{"com.example/x", "", "active", "https://mcp.example.com/mcp", &reading.Reading{At: "2026-12-06T00:00:00Z", Status: 502}, ov, TierUnconfirmed, ""},
		{"com.example/x", "", "active", "https://mcp.example.com/mcp", &reading.Reading{At: "2026-12-06T00:00:00Z", Error: "remote: timeout"}, ov, TierUnconfirmed, ""},
		{"com.example/x", "", "active", "https://mcp.example.com/mcp", &reading.Reading{At: "2026-12-06T00:00:00Z", Status: 429}, ov, TierUnconfirmed, ""},
		// Delegated identity providers measured on 2026-12-06.
		{"app.aalto/aalto", "", "active", "https://aalto.app/mcp", oauth("https://uqyjtcyyaidbciovhpcm.supabase.co/auth/v1"), ov, TierFirstParty, "aalto.app"},
		{"ai.kottos/account", "", "active", "https://account.kottos.ai/mcp", oauth("https://kottos-ai.cloudflareaccess.com"), ov, TierFirstParty, "kottos.ai"},
		{"app.aalto/aalto", "", "active", "https://aalto.app/mcp", oauth("https://uqyjtcyyaidbciovhpcm.supabase.co/auth/v1"), empty, TierWarning, ""},
		// "Linear" is an ordinary word: a title using it claims nothing.
		{"com.example/algebra", "Linear algebra", "active", "https://mcp.example.com/mcp", open, ov, TierFirstParty, "example.com"},
		{"io.github.x/linear", "", "active", "https://mcp.example.com/mcp", open, ov, TierThirdParty, ""},
	}
	for _, c := range cases {
		e := registry.Entry{Name: c.name, Title: c.title, Status: c.status}
		got := Judge(e, registry.Remote{Type: "streamable-http", URL: c.url}, c.ov, c.rd, nil)
		if got.Tier != c.tier || got.RelativeTo != c.relativeTo {
			t.Errorf("%s %s: got %s (%q), want %s (%q); reasons %v; facts %+v", c.name, c.url, got.Tier, got.RelativeTo, c.tier, c.relativeTo, got.Reasons, got.Facts)
		}
	}
}

func TestRegistrable(t *testing.T) {
	ov := loadOverlay(t)
	for in, want := range map[string]string{
		"mcp.notion.com":           "notion.com",
		"stripecheckup.vercel.app": "stripecheckup.vercel.app",
		"x.workers.dev":            "x.workers.dev",
		"vercel.app":               "",
		"MCP.Linear.App.":          "linear.app",
		// Shared platforms of the overlay count as private-section suffixes.
		"accessgraph.snugguppy5.chatgpt.site": "snugguppy5.chatgpt.site",
		"Snugguppy5.ChatGPT.site.":            "snugguppy5.chatgpt.site",
		"chatgpt.site":                        "",
		"aval.srv1024618.hstgr.cloud":         "srv1024618.hstgr.cloud",
		"vmi3880219.contaboserver.net":        "vmi3880219.contaboserver.net",
		"notchatgpt.site":                     "notchatgpt.site",
		// A name on an IP wildcard platform is an IP literal and has none.
		"13-62-217-51.sslip.io":            "",
		"agentproof.173.199.122.43.nip.io": "",
		"nip.io":                           "",
		// So is a hosting company's default name; the rest of its domain is untouched.
		"static.1.113.0.203.clients.your-server.de": "",
		"clients.your-server.de":                    "",
		"www.your-server.de":                        "your-server.de",
		// Root dots, ASCII or ideographic, and empty labels.
		"alice.chatgpt.site。":      "alice.chatgpt.site",
		"app.alice.chatgpt.site.":  "alice.chatgpt.site",
		"chatgpt.site..":           "",
		"chatgpt.site。":            "",
		".chatgpt.site":            "",
		"app..chatgpt.site":        "",
		"app..alice.chatgpt.site":  "",
		"app.alice.chatgpt.site..": "",
		"mcp.example.com..":        "",
	} {
		if got := Registrable(ov, in); got != want {
			t.Errorf("Registrable(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]bool{
		"1.2.3.4": true, "::1": true, "13-62-217-51.sslip.io": true, "docs.sslip.io": true,
		"agentproof.173.199.122.43.nip.io。": true, "sslip.io": false, "sslip.io.": false,
		"a..sslip.io":            false,
		"app.alice.chatgpt.site": false, "mcp.notion.com": false,
	} {
		if got := IPLiteral(ov, in); got != want {
			t.Errorf("IPLiteral(%q) = %v, want %v", in, got, want)
		}
	}
	// Without the overlay the PSL alone decides.
	if got := Registrable(nil, "a.b.chatgpt.site"); got != "chatgpt.site" {
		t.Errorf("Registrable(nil, a.b.chatgpt.site) = %q, want chatgpt.site", got)
	}
}

// TestSharedPlatforms covers issue #31: a shared platform outside the PSL must not bind its
// tenants to each other, as vercel.app's PSL entry keeps x.vercel.app from binding to y.vercel.app.
func TestSharedPlatforms(t *testing.T) {
	ov := loadOverlay(t)
	cases := []struct {
		label, name, url string
		rd               *reading.Reading
		tier, relativeTo string
		reason           string // a substring of one of the reasons, when not first-party
	}{
		{"tenant, no OAuth", "site.chatgpt.snugguppy5.accessgraph/mcp", "https://accessgraph.snugguppy5.chatgpt.site/mcp", open,
			TierUnconfirmed, "", "account on a hosting platform"},
		{"issuer on the same tenant", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site/mcp", oauth("https://auth.alice.chatgpt.site"),
			TierUnconfirmed, "", "account on a hosting platform"},
		{"issuer on another tenant", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site/mcp", oauth("https://auth.mallory.chatgpt.site"),
			TierWarning, "", "is not on alice.chatgpt.site"},
		{"issuer on the platform itself", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site/mcp", oauth("https://chatgpt.site"),
			TierWarning, "", "token issuer"},
		{"VPS host name", "cloud.hstgr.srv1024618.aval/trust", "https://aval.srv1024618.hstgr.cloud/mcp", open,
			TierUnconfirmed, "", "account on a hosting platform"},
		{"VPS host name as the namespace", "net.contaboserver.vmi3880219/small-tools", "https://vmi3880219.contaboserver.net/mcp", open,
			TierUnconfirmed, "", "account on a hosting platform"},
		// The tenant's own label is what L reads, not the platform's: "gogle" is one edit from
		// Google, "gogle.chatgpt" is not.
		{"tenant imitating a brand", "site.chatgpt.gogle.app/mcp", "https://app.gogle.chatgpt.site/mcp", open,
			TierWarning, "", "look-alike"},
		{"IP wildcard, dashed", "io.sslip.149-56-208-69/x", "https://149-56-208-69.sslip.io/mcp", oauth("https://149-56-208-69.sslip.io"),
			TierWarning, "", "an IP literal: a name under sslip.io, whose names stand for IP addresses"},
		{"IP wildcard, dotted", "io.nip.43.122.199.173.agentproof/x", "https://agentproof.173.199.122.43.nip.io/mcp", open,
			TierWarning, "", "a name under nip.io"},
		{"hosting company's default name", "de.your-server.clients.203.0.113.1.static/x", "https://static.1.113.0.203.clients.your-server.de/mcp", open,
			TierWarning, "", "a name under Hetzner"},
		// Every name under the platform is one, not only those that spell an address.
		{"IP wildcard, any name", "io.sslip.docs/x", "https://docs.sslip.io/mcp", open,
			TierWarning, "", "a name under sslip.io"},
		// R names the host when it has no registrable domain, instead of an empty one.
		{"IP wildcard, issuer on the same name", "io.sslip.149-56-208-69/x", "https://149-56-208-69.sslip.io/mcp", oauth("https://149-56-208-69.sslip.io"),
			TierWarning, "", "the remote's host 149-56-208-69.sslip.io has no registrable domain to tie"},
		// One root dot is dropped, not two; an empty label anywhere is not a host name, and an
		// issuer on its tenant does not bind it.
		{"two root dots", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site../mcp", open,
			TierUnconfirmed, "", ""},
		{"two root dots, plain domain", "com.example/x", "https://mcp.example.com../mcp", open,
			TierUnconfirmed, "", ""},
		// Judge normalises once: a second root dot is never dropped by the registrable domain,
		// so neither R nor O binds a host or an issuer that H refuses.
		{"two root dots, issuer on the tenant", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site../mcp", oauth("https://auth.alice.chatgpt.site"),
			TierWarning, "", "has no registrable domain to tie"},
		{"issuer with two root dots", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site/mcp", oauth("https://auth.alice.chatgpt.site.."),
			TierWarning, "", "token issuer"},
		{"organisation host with two root dots", "com.notion/mcp", "https://mcp.notion.com../mcp", open,
			TierUnconfirmed, "", ""},
		// A delegated identity provider matches a valid issuer host only.
		{"identity provider, empty label", "com.example/x", "https://mcp.example.com/mcp", oauth("https://team..supabase.co/auth/v1"),
			TierWarning, "", "token issuer"},
		{"identity provider, two root dots", "com.example/x", "https://mcp.example.com/mcp", oauth("https://team.supabase.co../auth/v1"),
			TierWarning, "", "token issuer"},
		{"identity provider, one root dot", "com.example/x", "https://mcp.example.com/mcp", oauth("https://team.supabase.co./auth/v1"),
			TierFirstParty, "example.com", ""},
		{"empty label left of the tenant", "site.chatgpt.alice.app/mcp", "https://app..alice.chatgpt.site/mcp", oauth("https://auth.alice.chatgpt.site"),
			TierWarning, "", "has no registrable domain to tie"},
		// A root dot, ASCII or ideographic, changes nothing.
		{"tenant with a root dot", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site./mcp", oauth("https://auth.alice.chatgpt.site。"),
			TierUnconfirmed, "", "account on a hosting platform"},
		{"tenant with an ideographic root dot", "site.chatgpt.alice.app/mcp", "https://app.alice.chatgpt.site。/mcp", open,
			TierUnconfirmed, "", "account on a hosting platform"},
		// The platform's own domain is not a name under it, with or without a root dot.
		{"IP wildcard apex", "io.sslip/x", "https://sslip.io。/mcp", open,
			TierFirstParty, "sslip.io", ""},
		{"IP wildcard over http", "io.nip.43.122.199.173/x", "http://173.199.122.43.nip.io/mcp", nil,
			TierWarning, "", "not https, or an IP literal"},
	}
	for _, c := range cases {
		got := Judge(registry.Entry{Name: c.name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.RelativeTo != c.relativeTo {
			t.Errorf("%s: got %s (%q), want %s (%q); reasons %v", c.label, got.Tier, got.RelativeTo, c.tier, c.relativeTo, got.Reasons)
			continue
		}
		if c.reason != "" && !strings.Contains(strings.Join(got.Reasons, "\n"), c.reason) {
			t.Errorf("%s: reasons %v, want one to contain %q", c.label, got.Reasons, c.reason)
		}
	}
	// Facts, not only tiers: a host H refuses publishes no registrable domain, and O does not pass.
	got := Judge(registry.Entry{Name: "com.notion/mcp", Status: "active"},
		registry.Remote{Type: "streamable-http", URL: "https://mcp.notion.com../mcp"}, ov, oauth("https://mcp.notion.com"), nil)
	if f := got.Facts; f.H.Result != Fail || f.O.Result == Pass || f.R.Result == Pass || f.R.HostDomain != "" || f.O.HostDomain != "" {
		t.Errorf("mcp.notion.com..: H %s, O %s (%q), R %s (%q, %q)", f.H.Result, f.O.Result, f.O.HostDomain, f.R.Result, f.R.Match, f.R.HostDomain)
	}
	got = Judge(registry.Entry{Name: "site.chatgpt.alice.app/mcp", Status: "active"},
		registry.Remote{Type: "streamable-http", URL: "https://app.alice.chatgpt.site/mcp"}, ov, oauth("https://auth.alice.chatgpt.site.."), nil)
	if f := got.Facts.R; f.Result != Fail || f.IssuerDomain != "" || f.HostDomain != "alice.chatgpt.site" {
		t.Errorf("issuer auth.alice.chatgpt.site..: R %s, issuerDomain %q, hostDomain %q", f.Result, f.IssuerDomain, f.HostDomain)
	}
	// C names the host when it has no registrable domain, not "an unknown host".
	got = Judge(registry.Entry{Name: "io.sslip.13-62-217-51/notion", Title: "Notion", Status: "active"},
		registry.Remote{Type: "streamable-http", URL: "https://13-62-217-51.sslip.io/mcp"}, ov, open, nil)
	if want := "run on 13-62-217-51.sslip.io, which has no registrable domain"; !strings.Contains(got.Facts.C.Detail, want) {
		t.Errorf("C detail %q, want it to contain %q", got.Facts.C.Detail, want)
	}
}

func TestNamespaceDomain(t *testing.T) {
	if d, g := NamespaceDomain("com.figma.mcp/mcp"); d != "mcp.figma.com" || g != "" {
		t.Errorf("got %q %q", d, g)
	}
	if d, g := NamespaceDomain("io.github.github/github-mcp-server"); d != "" || g != "github" {
		t.Errorf("got %q %q", d, g)
	}
}

func TestAuthOf(t *testing.T) {
	full := oauth("https://mcp.notion.com")
	full.S256, full.DCR, full.CIMD = true, true, true
	for _, c := range []struct {
		rd   *reading.Reading
		want string
	}{
		{nil, AuthUnknown},
		{full, AuthOAuth},
		{&reading.Reading{Challenge: true, Status: 401}, AuthOAuth},
		{&reading.Reading{Status: 200}, AuthNone},
		{&reading.Reading{Status: 401}, AuthOther},
		{&reading.Reading{Status: 502}, AuthUnknown},
		{&reading.Reading{Error: "remote: timeout"}, AuthUnknown},
	} {
		if got := AuthOf(c.rd); got.Kind != c.want {
			t.Errorf("AuthOf(%+v) = %s, want %s", c.rd, got.Kind, c.want)
		}
	}
	if a := AuthOf(full); !a.MetadataValid || !a.S256 || len(a.Registration) != 2 || a.Registration[0] != "cimd" {
		t.Errorf("AuthOf(full) = %+v", a)
	}
}

// O is n/a when no organisation is involved, and fails only when one is but not every part
// belongs to it.
func TestOrganisationFact(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct {
		name, url string
		rd        *reading.Reading
		want, org string
	}{
		{"com.qovery/mcp-server", "https://mcp-api-ai.qovery.com/mcp", nil, NA, ""},
		{"com.example/x", "https://mcp.example.com/mcp", open, NA, ""},
		{"com.notion/mcp", "https://mcp.notion.com/mcp", oauth("https://mcp.notion.com"), Pass, "notion"},
		{"com.notion/mcp", "https://mcp.notion.com/mcp", nil, Unknown, "notion"},
		// A Notion namespace on someone else's host.
		{"com.notion/mcp", "https://notion.example.com/mcp", open, Fail, "notion"},
		// Someone's server whose tokens come from Google.
		{"com.example/x", "https://mcp.example.com/mcp", oauth("https://accounts.google.com"), Fail, "google"},
		// Notion's namespace and host, an issuer outside Notion.
		{"com.notion/mcp", "https://mcp.notion.com/mcp", oauth("https://auth.other.com"), Fail, "notion"},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil).Facts.O
		if got.Result != c.want || got.Organisation != c.org {
			t.Errorf("%s %s: O %+v, want %s %q", c.name, c.url, got, c.want, c.org)
		}
	}
}

// L, calibrated on the full Registry of 2026-12-06 (SPEC.md, Calibration). The first group are
// measured false positives of the earlier rules and must never be warnings again; the second are
// measured look-alikes that must stay warnings; the third are spellings the Registry does not
// hold yet, one per rule, so that removing a rule fails a test.
func TestLookalike(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct {
		name, url   string
		match, term string // match "" means L passes
	}{
		// Measured false positives.
		{"info.stride/stride", "https://stride.simmons-simmons.com/mcp/", "", ""},         // one edit from "stripe", an ordinary word
		{"page.stride/stride", "https://www.stride.page/api/mcp/stride", "", ""},          // the same
		{"io.scripe/mcp", "https://mcp.scripe.io/mcp", "", ""},                            // the same
		{"com.liner/search", "https://platform.liner.com/api/v1/mcp", "", ""},             // one edit from "linear", an ordinary word
		{"com.kingsmtp/email", "https://kingmailer.org/mcp", "", ""},                      // "gmail" only inside "kingmailer"
		{"com.profullstack/c0mpute", "https://c0mpute.com/api/mcp", "", ""},               // imitates compute.googleapis.com's label, not a brand
		{"io.github.Compuute/compuute-scan-api", "https://scan.compuute.se/mcp/", "", ""}, // the same
		{"land.compose.routepot/routepot", "https://routepot.compose.land/mcp", "", ""},   // one edit from "composer", a Google API name
		{"de.firma/rechner", "https://www.firma.de/api/mcp/", "", ""},                     // German for "company", one edit from "figma"
		{"dev.firma/mcp", "https://mcp.firma.dev/mcp", "", ""},                            // the same
		{"app.eigma/eigma", "https://my.eigma.app/api/mcp", "", ""},                       // a wiki app, one edit from "figma"
		{"cc.figa/figa", "https://api.figa.cc/mcp", "", ""},                               // a bills app, one edit from "figma"
		{"io.github.jirawatp/billing-tracker", "https://bills.jirawat.dev/mcp", "", ""},   // a Thai given name that starts with "jira"
		{"com.xn--5kvtwv52d/jizhineng-mcp", "https://mcp.xn--5kvtwv52d.com/mcp", "", ""},  // an IDN in its own script
		{"xn--p1ai.xn--80aidomdaqek/prime-model-spb", "https://xn--80aidomdaqek.xn--p1ai/mcp", "", ""},
		{"xn--3ds443g.xn--s7y/duan-online", "https://xn--s7y.xn--3ds443g/mcp", "", ""},
		{"com.xn--5ckxa2e4ez471abqo49zn6s/mcp", "https://xn--5ckxa2e4ez471abqo49zn6s.com/mcp", "", ""},

		// Measured look-alikes.
		{"com.githubcard/mcp", "https://githubcard.com/mcp", "brandTerm", "GitHub"},
		{"com.mcpgoogle/search-console", "https://mcpgoogle.com/mcp", "brandTerm", "Google"},
		{"io.googlemapsapi/mcp-server", "https://api.googlemapsapi.io/mcp", "brandTerm", "Google"},
		{"com.0dteconfluence/confluence", "https://mcp.0dteconfluence.com/mcp", "brandTerm", "Confluence"},
		{"io.github.Sagar27888/google-maps-mcp-server", "https://google-maps-mcp-server.vercel.app/mcp", "brandTerm", "Google"},
		{"locker.github/catalog", "https://github.locker/mcp", "brandTerm", "GitHub"},
		{"dev.rithub/rithub", "https://rithub.dev/mcp", "editDistance", "GitHub"},

		// One per rule.
		{"com.g00gle/x", "https://mcp.g00gle.com/mcp", "confusable", "Google"},
		{"com.str1pe/x", "https://mcp.str1pe.com/mcp", "confusable", "Stripe"}, // an ordinary word, spelt to imitate
		{"com.figrna/x", "https://mcp.figrna.com/mcp", "confusable", "Figma"},
		{"com.notlon/mcp", "https://mcp.notlon.com/mcp", "confusable", "Notion"},
		{"com.gogle/x", "https://mcp.gogle.com/mcp", "editDistance", "Google"},
		{"com.notion-mcp/x", "https://notion-mcp.com/mcp", "brandTerm", "Notion"},
		{"com.jira-cloud/x", "https://jira-cloud.com/mcp", "brandTerm", "Jira"},
		{"com.xn--ggle-55da/x", "https://xn--ggle-55da.com/mcp", "idn", "Google"}, // Cyrillic о in "gооgle"
		// Ordinary-word brands, used whole or disguised (review of #2).
		{"com.example/x", "https://stripe-payments.example/mcp", "brandTerm", "Stripe"},
		{"com.example/x", "https://str1pe-payments.example/mcp", "confusable", "Stripe"},
		{"com.example/x", "https://str1pepay.example/mcp", "confusable", "Stripe"},
		{"com.example/x", "https://mcp.stripe.net/mcp", "brandTerm", "Stripe"}, // the brand on another suffix
		{"com.example/x", "https://linear-login.example/mcp", "brandTerm", "Linear"},
		{"com.example/x", "https://l1near-login.example/mcp", "confusable", "Linear"},
		// ...but an ordinary word attached to another stays ordinary.
		{"app.vercel.stripedwall/x", "https://stripedwall.vercel.app/mcp", "", ""},
		{"io.linearb/x", "https://mcp.linearb.io/mcp", "", ""}, // LinearB, an engineering-metrics company
		// ...and so do an i and an l where the brand has the other: the skeleton folds them, but
		// ordinary words differ by them (#62). The first two failed L when DeepL was added.
		{"ai.deepinquiry/verified-facts", "https://www.deepinquiry.ai/mcp", "", ""},
		{"io.github.Deep-Identity-Inc/agent-skill", "https://mcp.deepidv.com/v1/mcp", "", ""},
		{"com.example/x", "https://deepinfra.example/mcp", "", ""},
		{"com.example/x", "https://deep-intent.example/mcp", "", ""},
		{"com.example/x", "https://strlpepay.example/mcp", "", ""}, // the price: l where the brand has i
		// The price holds for whatever reads as the wrong one of the two, other substitutions or not:
		// ł is an l, Greek ι an i (with a Cyrillic р beside them).
		{"com.example/x", "https://strłpepay.example/mcp", "", ""},
		{"com.example/x", "https://strlрepay.example/mcp", "", ""},
		{"com.example/x", "https://deeрιpro.example/mcp", "", ""},
		{"io.deeplead/deeplead", "https://www.deeplead.io/api/mcp", "", ""},
		// One edit from a brand whose term is commonWord for that reason (#60).
		{"io.github.srpp011/dailymeteo-mcp", "https://mcp.gilab.rs/mcp", "", ""},
		{"kr.vidia/vidia", "https://vidia.kr/mcp", "", ""},
		{"network.payai/facilitator", "https://facilitator.payai.network/mcp", "", ""},
		// A disguise with something attached stays one: a digit, accent or letter pair, and an i
		// for an l as a whole part.
		{"com.example/x", "https://l1nearapp.example/mcp", "confusable", "Linear"},
		{"com.example/x", "https://mystr1pe.example/mcp", "confusable", "Stripe"},
		{"com.example/x", "https://deep1pro.example/mcp", "confusable", "DeepL"},
		{"com.example/x", "https://strípepay.example/mcp", "idn", "Stripe"},
		{"com.example/x", "https://arnplitudehq.example/mcp", "confusable", "Amplitude"},
		{"com.example/x", "https://deepi-login.example/mcp", "confusable", "DeepL"},
		// The right one of the two, or a glyph that passes for both, in another script.
		{"com.example/x", "https://strіpepay.example/mcp", "idn", "Stripe"}, // Cyrillic і
		{"com.example/x", "https://strӏpepay.example/mcp", "idn", "Stripe"}, // palochka for i
		{"com.example/x", "https://deeрӏpro.example/mcp", "idn", "DeepL"},   // Cyrillic р, palochka for l
		// A term that is no ordinary word keeps the full fold.
		{"com.example/x", "https://glthubcard.example/mcp", "confusable", "GitHub"},
		// Separators inserted into a brand.
		{"com.example/x", "https://git-hub.example/mcp", "confusable", "GitHub"},
		{"com.example/x", "https://git--hub.example/mcp", "confusable", "GitHub"},
		{"com.example/x", "https://githu-b-login.example/mcp", "confusable", "GitHub"},
		{"com.example/x", "https://no-tion.example/mcp", "confusable", "Notion"},
		// A letter pair that renders as one letter, split by a separator (review of #2).
		{"com.example/x", "https://fig-rna.example/mcp", "confusable", "Figma"},
		{"com.example/x", "https://figr-na.example/mcp", "confusable", "Figma"},
		// Ordinary words beside each other stay ordinary.
		{"com.example/x", "https://fig-tree.example/mcp", "", ""},
		{"com.example/x", "https://learn-more.example/mcp", "", ""},
		{"com.example/x", "https://turn-key.example/mcp", "", ""},
		// The organisation's own domain, and a label one edit from a five-letter brand, pass.
		{"com.figma.mcp/mcp", "https://mcp.figma.com/mcp", "", ""},
		{"com.fignma/x", "https://mcp.fignma.com/mcp", "", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, nil, nil)
		L := got.Facts.L
		want := Pass
		if c.match != "" {
			want = Fail
		}
		if L.Result != want || L.Match != c.match || L.Term != c.term {
			t.Errorf("%s %s: L %+v, want %s %q %q", c.name, c.url, L, want, c.match, c.term)
		}
		if (got.Tier == TierWarning) != (c.match != "") {
			t.Errorf("%s %s: tier %s, reasons %v", c.name, c.url, got.Tier, got.Reasons)
		}
	}
}

func TestSkeleton(t *testing.T) {
	for in, want := range map[string]string{
		"g00gle":  "google",
		"gооgle":  "google", // Cyrillic о
		"github":  "glthub",
		"g1thub":  "glthub",
		"figrna":  "flgma",
		"nötion":  "notlon",
		"vvercel": "wercel",
	} {
		if got := skeleton(in); got != want {
			t.Errorf("skeleton(%q) = %q, want %q", in, got, want)
		}
	}
}

// L runs skeleton for every brand term and candidate of every remote, so it must not build its
// replacers on each call (that alone took 17 allocations here).
func TestSkeletonAllocations(t *testing.T) {
	if n := testing.AllocsPerRun(100, func() { skeleton("www-weather-forecast") }); n > 8 {
		t.Errorf("skeleton: %v allocations, want at most 8", n)
	}
}

// A Unicode host and its punycode spelling are the same domain and give the same L, reported as
// an IDN, under an ASCII and under an internationalised public suffix alike.
func TestLookalikeIDNSpellings(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct {
		unicode, punycode, domain, term string
	}{
		{"https://gооgle.com/mcp", "https://xn--ggle-55da.com/mcp", "xn--ggle-55da.com", "Google"},
		{"https://mcp.gооgle.рф/mcp", "https://mcp.xn--ggle-55da.xn--p1ai/mcp", "xn--ggle-55da.xn--p1ai", "Google"},
		{"https://nоtion-mcp.com/mcp", "https://xn--ntion-mcp-02h.com/mcp", "xn--ntion-mcp-02h.com", "Notion"},
		{"https://прайм.рф/mcp", "https://xn--80asjjf.xn--p1ai/mcp", "", ""},
		{"https://短.在线/mcp", "https://xn--s7y.xn--3ds443g/mcp", "", ""},
	} {
		var facts [2]Fact
		for i, u := range []string{c.unicode, c.punycode} {
			facts[i] = Judge(registry.Entry{Name: "com.example/x", Status: "active"}, registry.Remote{Type: "streamable-http", URL: u}, ov, nil, nil).Facts.L
		}
		if facts[0] != facts[1] {
			t.Errorf("%s and %s differ: %+v, %+v", c.unicode, c.punycode, facts[0], facts[1])
		}
		L := facts[1]
		if c.term == "" {
			if L.Result != Pass {
				t.Errorf("%s: L %+v, want pass", c.punycode, L)
			}
			continue
		}
		if L.Result != Fail || L.Match != "idn" || L.Domain != c.domain || L.Term != c.term {
			t.Errorf("%s: L %+v, want idn %s %s", c.punycode, L, c.domain, c.term)
		}
	}
}

// Every remote of the calibration (SPEC.md, Calibration) keeps the L its classification was made
// against: a measured false positive cannot come back unnoticed.
func TestCalibration(t *testing.T) {
	ov := loadOverlay(t)
	b, err := os.ReadFile(filepath.Join("testdata", "lookalike-calibration-2026-12-06.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 8 {
			t.Fatalf("%d fields: %q", len(f), line)
		}
		class, name, url, match, term := f[0], f[3], f[4], f[5], f[6]
		n++
		L := Judge(registry.Entry{Name: name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: url}, ov, nil, nil).Facts.L
		got, gotTerm := L.Match, L.Term
		if L.Result == Pass {
			got, gotTerm = "pass", "-"
		}
		if got != match || gotTerm != term {
			t.Errorf("%s %s: L %s %q, calibrated as %s %q", name, url, got, gotTerm, match, term)
		}
		if (class == "FP") != (match == "pass") {
			t.Errorf("%s: class %s but calibrated L %s", name, class, match)
		}
	}
	if n != 32 {
		t.Errorf("%d rows, want 32 (31 old fails and one new)", n)
	}
}

// A websiteUrl on somebody's own page under an organisation's domain is not a claim to be the
// organisation; one on the organisation's own pages still is (#61).
func TestBrandClaimUserContent(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct {
		website, org string // org "" means C passes
	}{
		// The five of #60.
		{"https://huggingface.co/spaces/joe-you-know/crt-evaluation-mcp", ""},
		{"https://huggingface.co/spaces/lcm3/ega-v9-mcp", ""},
		{"https://huggingface.co/spaces/srikarjy025/biolab-mcp", ""},
		{"https://huggingface.co/spaces/Hoyant-Su/Agentic-RL", ""},
		{"https://gitlab.com/thorchain/thorchain-mcp", ""},
		// Accounts, repositories, gists, and the spellings of one URL.
		{"https://github.com/someone", ""},
		{"https://github.com/someone/server/tree/main/docs#readme", ""},
		{"https://www.GitHub.com./Someone/Server", ""},
		{"https://gist.github.com/someone/686cb5288678c521510c4d51d8ec60a7", ""},
		// The organisation's own pages.
		{"https://huggingface.co", "huggingface"},
		{"https://huggingface.co/docs/hub/agents-mcp", "huggingface"},
		{"https://huggingface.co/spaces", "huggingface"},
		{"https://huggingface.co/spaces/huggingface/mcp", "huggingface"},
		{"https://huggingface.co/spaces/../docs", "huggingface"},
		{"https://github.com", "github"},
		{"https://github.com/", "github"},
		{"https://github.com/GitHub/github-mcp-server", "github"},
		{"https://github.com/features/copilot", "github"},
		{"https://github.com/someone/../features", "github"},
		{"https://docs.github.com/en/copilot", "github"},
		{"https://gitlab.com/gitlab-org/gitlab", "gitlab"},
		{"https://docs.gitlab.com/user/model_context_protocol/", "gitlab"},
		// Platform routes, which no account can have.
		{"https://github.com/orgs/github/people", "github"},
		{"https://github.com/mcp", "github"},
		{"https://github.com/copilot", "github"},
		{"https://gist.github.com/discover", "github"},
		{"https://gist.github.com/search?q=mcp", "github"},
		{"https://gist.github.com/starred", "github"},
		{"https://github.com/login", "github"},
		{"https://github.com/marketplace/actions/x", "github"},
		{"https://gitlab.com/users/sign_in", "gitlab"},
		{"https://gitlab.com/-/snippets/1", "gitlab"},
		// A path a browser would divide differently than it reads here is not taken as a user's.
		{`https://github.com/someone\..\features`, "github"},
		{`https://github.com/features\copilot`, "github"},
		{"https://github.com/someone%5C..%5Cfeatures", "github"},
		{"https://huggingface.co/spaces%2Fx", "huggingface"},
		{"https://huggingface.co/spaces%2fx/é y", "huggingface"},
		{"https://github.com/features//../someone", "github"},
		{"https://github.com/features ", "github"},
		{"https://github.com/someone/%2e%2e/features", "github"},
		// An organisation that lists no user content: every page is its own.
		{"https://www.google.com/someone/server", "google"},
	} {
		e := registry.Entry{Name: "com.example/x", Status: "active", WebsiteURL: c.website}
		C := Judge(e, registry.Remote{Type: "streamable-http", URL: "https://mcp.example.com/mcp"}, ov, nil, nil).Facts.C
		want := Pass
		if c.org != "" {
			want = Fail
		}
		if C.Result != want || C.Organisation != c.org {
			t.Errorf("%s: C %+v, want %s %q", c.website, C, want, c.org)
		}
	}
}

// An issuer is read in the same ASCII form as the remote's host: a fullwidth or Unicode spelling
// of the same issuer gives the same R and tier (review of #2).
func TestIssuerSpellings(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct {
		name, url, ascii, other, match, tier string
	}{
		{"app.aalto/aalto", "https://aalto.app/mcp", "https://team.supabase.co/auth/v1", "https://team.ｓｕｐａｂａｓｅ.co/auth/v1", "identityProvider", TierFirstParty},
		{"com.notion/mcp", "https://mcp.notion.com/mcp", "https://mcp.notion.com", "https://mcp.ＮＯＴＩＯＮ.com", "sameDomain", TierFirstParty},
		{"com.example/x", "https://mcp.example.com/mcp", "https://accounts.google.com", "https://accounts.ｇｏｏｇｌｅ.com", "", TierWarning},
	} {
		var got [2]Result
		for i, iss := range []string{c.ascii, c.other} {
			got[i] = Judge(registry.Entry{Name: c.name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, oauth(iss), nil)
		}
		for i, r := range got {
			if r.Facts.R.Match != c.match || r.Tier != c.tier || r.Facts.R.IssuerDomain != got[0].Facts.R.IssuerDomain {
				t.Errorf("%s issuer %d: R %+v, tier %s; want match %q, tier %s", c.name, i, r.Facts.R, r.Tier, c.match, c.tier)
			}
		}
	}
}

// TestUnconfirmedBy holds SPEC.md's reasons and their order (Tiers): status only when everything
// else would bind the remote, then the GitHub namespace, then a missing issuer (not read, or read
// without one) where an issuer would bind it, else the host. Each case names what it pins.
func TestUnconfirmedBy(t *testing.T) {
	ov := loadOverlay(t)
	unreached := &reading.Reading{At: "2026-12-06T00:00:00Z", Error: "remote: timeout"}
	bad := &reading.Reading{At: "2026-12-06T00:00:00Z", Status: 502}
	cases := []struct {
		what, name, status, url string
		rd                      *reading.Reading
		want                    string
	}{
		{"deprecated, bound by namespace and issuer", "com.example/x", "deprecated", "https://mcp.example.com/mcp", open, UnconfirmedStatus},
		{"deprecated, bound by an organisation", "io.github.github/x", "deprecated", "https://api.githubcopilot.com/mcp/", oauth("https://github.com/login/oauth"), UnconfirmedStatus},
		// No reading will come for a remote read never selects, so it is not "not-read".
		{"deprecated and unread: never read", "com.example/x", "deprecated", "https://mcp.example.com/mcp", nil, UnconfirmedStatus},
		{"deprecated organisation, unread", "com.github/x", "deprecated", "https://mcp.githubcopilot.com/mcp", nil, UnconfirmedStatus},
		{"no status, unread", "com.example/x", "", "https://mcp.example.com/mcp", nil, UnconfirmedStatus},
		{"overlay-listed GitHub account, deprecated and unread: GitHub comes first", "io.github.github/x", "deprecated", "https://api.githubcopilot.com/mcp/", nil, UnconfirmedGitHub},
		{"variable in the fragment", "com.example/x", "active", "https://mcp.example.com/mcp#{tenant}", nil, UnconfirmedIssuerUnknown},
		{"variable in the path", "com.example/x", "active", "https://mcp.example.com/{tenant}/mcp", nil, UnconfirmedIssuerUnknown},
		{"variable in the query", "com.example/x", "active", "https://mcp.example.com/mcp?key={key}", nil, UnconfirmedIssuerUnknown},
		{"organisation, variable in the path", "com.github/x", "active", "https://mcp.githubcopilot.com/{x}", nil, UnconfirmedIssuerUnknown},
		{"deprecated with a variable in the path: S comes first", "com.example/x", "deprecated", "https://mcp.example.com/{tenant}", nil, UnconfirmedStatus},
		{"variable in the path, host outside the namespace", "com.example/x", "active", "https://mcp.other.com/{tenant}", nil, UnconfirmedHost},
		{"deprecated, host outside the namespace", "com.example/x", "deprecated", "https://mcp.other.com/mcp", nil, UnconfirmedHost},
		{"deprecated, but the GitHub namespace binds nothing: that comes first", "io.github.someone/x", "deprecated", "https://x.example.org/mcp", open, UnconfirmedGitHub},
		{"empty status binds like deprecated", "com.example/x", "", "https://mcp.example.com/mcp", open, UnconfirmedStatus},

		{"GitHub namespace, unread", "io.github.someone/x", "active", "https://x.workers.dev/mcp", nil, UnconfirmedGitHub},
		{"GitHub namespace, read with OAuth", "io.github.someone/x", "active", "https://x.workers.dev/mcp", oauth("https://x.workers.dev"), UnconfirmedGitHub},
		{"GitHub namespace, read without an issuer", "io.github.someone/x", "active", "https://x.workers.dev/mcp", bad, UnconfirmedGitHub},
		// N fails for a namespace with no domain that is no GitHub account either (the Registry's
		// names are not validated here): that is the host's reason, not the GitHub one.
		{"empty namespace, unread", "./mcp", "active", "https://x.example.org/mcp", nil, UnconfirmedHost},
		{"no domain and no GitHub account, read", "/mcp", "active", "https://x.example.org/mcp", open, UnconfirmedHost},
		// An overlay-listed account binds through O only with an issuer: unread or without one it
		// is a GitHub namespace like any other, and so is one whose host is another party's (O fails).
		{"overlay-listed GitHub account, unread", "io.github.github/x", "active", "https://api.githubcopilot.com/mcp/", nil, UnconfirmedGitHub},
		{"overlay-listed GitHub account, read without an issuer", "io.github.github/x", "active", "https://api.githubcopilot.com/mcp/", bad, UnconfirmedGitHub},
		{"overlay-listed GitHub account, another party's host", "io.github.github/x", "active", "https://mcp.example.org/mcp", open, UnconfirmedGitHub},
		{"GitHub namespace, variable host", "io.github.someone/x", "active", "https://{env}.workers.dev/mcp", nil, UnconfirmedGitHub},

		{"namespace and host agree, unread", "com.example/x", "active", "https://mcp.example.com/mcp", nil, UnconfirmedNotRead},
		{"organisation's namespace and host, unread", "com.github/x", "active", "https://mcp.githubcopilot.com/mcp", nil, UnconfirmedNotRead},
		{"organisation's namespace and host, read without an issuer", "com.github/x", "active", "https://mcp.githubcopilot.com/mcp", bad, UnconfirmedIssuerUnknown},

		{"read, 5xx", "com.example/x", "active", "https://mcp.example.com/mcp", bad, UnconfirmedIssuerUnknown},
		{"read, not reached", "com.example/x", "active", "https://mcp.example.com/mcp", unreached, UnconfirmedIssuerUnknown},
		{"read, OAuth found without valid metadata", "com.example/x", "active", "https://mcp.example.com/mcp", &reading.Reading{At: "2026-12-06T00:00:00Z", Status: 401, Challenge: true, AuthorizationServers: []string{"https://a.example.net"}, Error: "no valid metadata"}, UnconfirmedIssuerUnknown},

		{"host outside the namespace, unread", "com.example/x", "active", "https://mcp.other.com/mcp", nil, UnconfirmedHost},
		{"host outside the namespace, read", "com.example/x", "active", "https://mcp.other.com/mcp", open, UnconfirmedHost},
		{"host outside the namespace, not reached", "com.example/x", "active", "https://mcp.other.com/mcp", unreached, UnconfirmedHost},
		{"variable in the host", "com.example/x", "active", "https://{env}.example.com/mcp", nil, UnconfirmedHost},
		{"no host", "com.example/x", "active", "https:///mcp", nil, UnconfirmedHost},
	}
	for _, c := range cases {
		e := registry.Entry{Name: c.name, Status: c.status}
		got := Judge(e, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != TierUnconfirmed || got.UnconfirmedBy != c.want {
			t.Errorf("%s: tier %s by %q, want unconfirmed by %q; facts %+v", c.what, got.Tier, got.UnconfirmedBy, c.want, got.Facts)
		}
	}

	// Any other tier has none.
	for _, c := range []struct{ name, url string }{
		{"com.example/x", "https://mcp.example.com/mcp"},        // first-party
		{"com.notlon/mcp", "https://mcp.notlon.com/mcp"},        // warning
		{"com.example/x", "http://mcp.example.com/mcp"},         // warning
		{"com.insightfulpipe/notion", "https://x.example.org/"}, // third-party
	} {
		e := registry.Entry{Name: c.name, Title: "Notion", Status: "active"}
		got := Judge(e, registry.Remote{Type: "streamable-http", URL: c.url}, ov, open, nil)
		if got.Tier == TierUnconfirmed || got.UnconfirmedBy != "" {
			t.Errorf("%s %s: tier %s by %q", c.name, c.url, got.Tier, got.UnconfirmedBy)
		}
	}
}

// A reading is kept by URL: a deprecated entry whose URL read selects through another entry is
// "not-read" until it is. An unselected one says in R's detail that no reading will come.
func TestUnreadRemote(t *testing.T) {
	ov := loadOverlay(t)
	rem := registry.Remote{Type: "streamable-http", URL: "https://mcp.example.com/mcp"}
	old := registry.Entry{Name: "com.example/old", Status: "deprecated", Remotes: []registry.Remote{rem}}
	cur := registry.Entry{Name: "com.example/new", Status: "active", Remotes: []registry.Remote{rem}}
	for _, c := range []struct {
		what, by, detail string
		read             ReadSet
	}{
		{"alone", UnconfirmedStatus, "not read: the server is not active", ReadURLs([]registry.Entry{old})},
		{"URL shared with an active entry", UnconfirmedNotRead, "not read yet", ReadURLs([]registry.Entry{old, cur})},
	} {
		got := Judge(old, rem, ov, nil, c.read)
		if got.Tier != TierUnconfirmed || got.UnconfirmedBy != c.by || got.Facts.R.Detail != c.detail {
			t.Errorf("%s: %s by %q, R %q; want unconfirmed by %q, R %q", c.what, got.Tier, got.UnconfirmedBy, got.Facts.R.Detail, c.by, c.detail)
		}
	}

	// Sharing with an active entry is not enough: that entry's remote must be one read selects.
	rem.URL = "https://mcp.example.com/{tenant}"
	old.Remotes, cur.Remotes = []registry.Remote{rem}, []registry.Remote{rem}
	read := ReadURLs([]registry.Entry{old, cur})
	for _, c := range []struct {
		e  registry.Entry
		by string
	}{{old, UnconfirmedStatus}, {cur, UnconfirmedIssuerUnknown}} {
		if got := Judge(c.e, rem, ov, nil, read); got.UnconfirmedBy != c.by {
			t.Errorf("%s sharing a URL with a variable: %q, want %q", c.e.Name, got.UnconfirmedBy, c.by)
		}
	}
}

// TestWarningBy holds SPEC.md's values and their order (Tiers, Why a remote is a warning): the
// first condition that holds, of look-alike, deleted, issuer and the URL. Each case names what it
// pins, and gives the number of conditions that hold (one reason each).
func TestWarningBy(t *testing.T) {
	ov := loadOverlay(t)
	other := oauth("https://auth.other.net")
	cases := []struct {
		what, name, status, url string
		rd                      *reading.Reading
		want                    string
		conditions              int
	}{
		{"look-alike", "com.notlon/mcp", "active", "https://mcp.notlon.com/mcp", open, WarningLookalike, 1},
		{"deleted", "com.example/x", "deleted", "https://mcp.example.com/mcp", open, WarningDeleted, 1},
		{"issuer", "com.example/x", "active", "https://mcp.example.com/mcp", other, WarningIssuer, 1},
		{"http", "com.example/x", "active", "http://mcp.example.com/mcp", open, WarningInsecureURL, 1},
		{"https on an IPv4 literal", "com.example/x", "active", "https://192.0.2.1/mcp", open, WarningInsecureURL, 1},
		{"https on an IPv6 literal, unread", "com.example/x", "active", "https://[2001:db8::1]/mcp", nil, WarningInsecureURL, 1},
		{"https on an IP wildcard name", "com.example/x", "active", "https://192-0-2-1.sslip.io/mcp", open, WarningInsecureURL, 1},
		{"http, variable in the path", "com.example/x", "active", "http://mcp.example.com/{tenant}", nil, WarningInsecureURL, 1},

		{"look-alike before deleted", "com.notlon/mcp", "deleted", "https://mcp.notlon.com/mcp", open, WarningLookalike, 2},
		{"look-alike before issuer", "com.notlon/mcp", "active", "https://mcp.notlon.com/mcp", other, WarningLookalike, 2},
		{"look-alike before the URL", "com.notlon/mcp", "active", "http://mcp.notlon.com/mcp", open, WarningLookalike, 2},
		{"deleted before issuer", "com.example/x", "deleted", "https://mcp.example.com/mcp", other, WarningDeleted, 2},
		{"deleted before the URL", "com.example/x", "deleted", "http://mcp.example.com/mcp", open, WarningDeleted, 2},
		{"issuer before the URL", "com.example/x", "active", "http://mcp.example.com/mcp", other, WarningIssuer, 2},
		{"all four", "com.notlon/mcp", "deleted", "http://mcp.notlon.com/mcp", other, WarningLookalike, 4},

		// The URL rule does not judge these, but another condition still makes them warnings.
		{"deleted, variable in an http host", "com.example/x", "deleted", "http://{env}.example.com/mcp", nil, WarningDeleted, 1},
		{"deleted, no host", "com.example/x", "deleted", "http:///mcp", nil, WarningDeleted, 1},
	}
	for _, c := range cases {
		e := registry.Entry{Name: c.name, Status: c.status}
		got := Judge(e, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != TierWarning || got.WarningBy != c.want || len(got.Reasons) != c.conditions {
			t.Errorf("%s: tier %s by %q with %d reasons %q, want warning by %q with %d", c.what, got.Tier, got.WarningBy, len(got.Reasons), got.Reasons, c.want, c.conditions)
		}
	}

	// Any other tier has none.
	for _, c := range []struct{ what, name, status, url, tier string }{
		{"first-party", "com.example/x", "active", "https://mcp.example.com/mcp", TierFirstParty},
		{"third-party", "com.insightfulpipe/notion", "active", "https://x.example.org/", TierThirdParty},
		{"deprecated", "com.example/x", "deprecated", "https://mcp.example.com/mcp", TierUnconfirmed},
		{"variable in an http host", "com.example/x", "active", "http://{env}.example.com/mcp", TierUnconfirmed},
		{"no host", "com.example/x", "active", "http:///mcp", TierUnconfirmed},
	} {
		e := registry.Entry{Name: c.name, Status: c.status}
		if c.tier == TierThirdParty {
			e.Title = "Notion"
		}
		got := Judge(e, registry.Remote{Type: "streamable-http", URL: c.url}, ov, open, nil)
		if got.Tier != c.tier || got.WarningBy != "" {
			t.Errorf("%s: tier %s by %q, want %s by none", c.what, got.Tier, got.WarningBy, c.tier)
		}
	}
}
