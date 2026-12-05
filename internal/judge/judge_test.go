package judge

import (
	"path/filepath"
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
		// A public-suffix subdomain binds to itself, never to the platform.
		{"app.vercel.stripecheckup/stripecheckup", "", "active", "https://stripecheckup.vercel.app/api/mcp", open, ov, TierFirstParty, "stripecheckup.vercel.app"},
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
		got := Judge(e, registry.Remote{Type: "streamable-http", URL: c.url}, c.ov, c.rd)
		if got.Tier != c.tier || got.RelativeTo != c.relativeTo {
			t.Errorf("%s %s: got %s (%q), want %s (%q); reasons %v; facts %+v", c.name, c.url, got.Tier, got.RelativeTo, c.tier, c.relativeTo, got.Reasons, got.Facts)
		}
	}
}

func TestRegistrable(t *testing.T) {
	for in, want := range map[string]string{
		"mcp.notion.com":           "notion.com",
		"stripecheckup.vercel.app": "stripecheckup.vercel.app",
		"x.workers.dev":            "x.workers.dev",
		"vercel.app":               "",
		"MCP.Linear.App.":          "linear.app",
	} {
		if got := Registrable(in); got != want {
			t.Errorf("Registrable(%q) = %q, want %q", in, got, want)
		}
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
		got := Judge(registry.Entry{Name: c.name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd).Facts.O
		if got.Result != c.want || got.Organisation != c.org {
			t.Errorf("%s %s: O %+v, want %s %q", c.name, c.url, got, c.want, c.org)
		}
	}
}
