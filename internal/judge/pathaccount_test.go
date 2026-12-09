package judge

import (
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// A platform that publishes other people's servers under its own namespace, with the account in
// the path (SPEC.md, Definitions; issue #90), as the repository's overlay lists Smithery.
func TestPathAccount(t *testing.T) {
	ov, err := overlay.Load("../../overlay/organisations.json")
	if err != nil {
		t.Fatal(err)
	}
	bad := &reading.Reading{At: "2026-12-06T00:00:00Z", Status: 502}
	const host = "https://server.smithery.ai"
	for _, c := range []struct {
		what, name, status, url string
		rd                      *reading.Reading
		tier, why, relativeTo   string
	}{
		{"a user's server", "ai.smithery/alice-x", "active", host + "/@alice/x/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"an issuer on the platform", "ai.smithery/alice-x", "active", host + "/@alice/x/mcp", oauth("https://auth.smithery.ai"), TierUnconfirmed, UnconfirmedPlatform, ""},
		{"unread", "ai.smithery/alice-x", "active", host + "/@alice/x/mcp", nil, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"read without an issuer", "ai.smithery/alice-x", "active", host + "/@alice/x/mcp", bad, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"deprecated", "ai.smithery/alice-x", "deprecated", host + "/@alice/x/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a namespace below the platform's", "ai.smithery.server/x", "active", host + "/@alice/x/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"host in another spelling", "ai.smithery/x", "active", "https://Server.Smithery.AI./@alice/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		// No "@" is no account of the platform's own either.
		{"an account without @", "ai.smithery/brave", "active", host + "/brave/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the platform's account without @", "ai.smithery/x", "active", host + "/smithery/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"no path", "ai.smithery/x", "active", host, open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"variable account", "ai.smithery/x", "active", host + "/@{user}/mcp", nil, TierUnconfirmed, UnconfirmedPlatform, ""},

		// The platform's own accounts, written plainly.
		{"own account", "ai.smithery/smithery-toolbox", "active", host + "/@smithery/toolbox/mcp", open, TierFirstParty, "", "smithery.ai"},
		{"other own account", "ai.smithery/x", "active", host + "/@smithery-ai/fetch/mcp", open, TierFirstParty, "", "smithery.ai"},
		{"final slash", "ai.smithery/x", "active", host + "/@smithery/unicorn/", open, TierFirstParty, "", "smithery.ai"},
		{"own account with an issuer", "ai.smithery/x", "active", host + "/@smithery/x", oauth("https://auth.smithery.ai"), TierFirstParty, "", "smithery.ai"},

		// Only that host under that namespace, and the other facts as anywhere.
		{"the platform's other hosts", "ai.smithery/x", "active", "https://mcp.smithery.ai/@alice/x", open, TierFirstParty, "", "smithery.ai"},
		{"another namespace", "com.example/x", "active", host + "/@alice/x", open, TierUnconfirmed, UnconfirmedHost, ""},
		{"GitHub namespace", "io.github.alice/x", "active", host + "/@alice/x", open, TierUnconfirmed, UnconfirmedGitHub, ""},
		{"brand claim", "ai.smithery/alice-notion", "active", host + "/@alice/notion/mcp", open, TierThirdParty, "", ""},
		{"another issuer", "ai.smithery/x", "active", host + "/@alice/x", oauth("https://login.example.com"), TierWarning, "", ""},
		{"deleted", "ai.smithery/x", "deleted", host + "/@alice/x", open, TierWarning, "", ""},
		{"http", "ai.smithery/x", "active", "http://server.smithery.ai/@smithery/x", open, TierWarning, "", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: c.status}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || got.RelativeTo != c.relativeTo {
			t.Errorf("%s: %s by %q relative to %q, want %s %q %q; facts %+v", c.what, got.Tier, got.UnconfirmedBy, got.RelativeTo, c.tier, c.why, c.relativeTo, got.Facts)
		}
	}

	// Anything but a plain own URL on the host is another's, with R n/a and with R pass.
	for _, u := range []string{
		// Another spelling of the account.
		host + "/@Smithery/x", host + "/@SMITHERY-AI/x", host + "/%40smithery/x", host + "/@smith%65ry/x",
		host + "/@smithery-ai-fan/x", host + "/@smithery-evil/x", host + "/@smithery-a\u212a/x",
		// Dot segments, either way.
		host + "/@alice/../@smithery/x", host + "/@smithery/../@alice/x", host + "/./@smithery/x",
		host + "/@smithery/%2e%2E/@alice/x", host + "/@smithery/..", host + "/@smithery/%252e%252e/@alice",
		// Ambiguous separators, escapes, templates and further accounts.
		host + "/@smithery%2F..%2F@alice/x", host + "/@smithery/..%2f..%2f@alice/x", host + `/@smithery\..\@alice`,
		host + "/@smithery/..%5c..%5C@alice", host + "//@smithery/x", host + "/@smithery//x", host + "/@smithery//",
		host + "/@smithery/x y", host + "/@smithery/x%00", host + "/@smithery/{path}", host + "/@smithery/..;/x",
		host + "/@alice/@smithery/x",
		// Userinfo, a port, a query or a fragment.
		"https://login@server.smithery.ai/@smithery/x", "https://server.smithery.ai:444/@smithery/x",
		"https://server.smithery.ai:443/@smithery/x", "https://server.smithery.ai:/@smithery/x",
		host + "/@smithery/x?a=1", host + "/@smithery/x?", host + "/@smithery/x#a", host + "/@smithery/x#",
		host + "/@alice/x?/@smithery/", host + "/@alice/x#/@smithery/",
		// Another spelling of the host, and its variants: www. and internationalised names.
		"https://Server.Smithery.AI/@smithery/x", "https://server.smithery.ai./@smithery/x",
		"https://ｓｅｒｖｅｒ.smithery.ai/@smithery/x", "https://www.server.smithery.ai/@alice/x",
		"https://www.server.smithery.ai/@smithery/x", "https://\u0455erver.smithery.ai/@alice/x",
		"https://\u0455erver.smithery.ai/@smithery/x", "https://xn--erver-wjf.smithery.ai/@alice/x",
	} {
		for _, rd := range []*reading.Reading{open, oauth("https://auth.smithery.ai")} {
			got := Judge(registry.Entry{Name: "ai.smithery/x", Status: "active"}, registry.Remote{Type: "streamable-http", URL: u}, ov, rd, nil)
			if got.Tier != TierUnconfirmed || got.UnconfirmedBy != UnconfirmedPlatform || got.RelativeTo != "" || got.Facts.H.Result != Pass {
				t.Errorf("%q: %s by %q relative to %q; facts %+v", u, got.Tier, got.UnconfirmedBy, got.RelativeTo, got.Facts)
			}
		}
	}

	// The listed host only in the userinfo of another host: not the platform's at all.
	got := Judge(registry.Entry{Name: "ai.smithery/x", Status: "active"},
		registry.Remote{Type: "streamable-http", URL: "https://server.smithery.ai@evil.example/@smithery/x"}, ov, open, nil)
	if got.UnconfirmedBy != UnconfirmedHost {
		t.Errorf("listed host in the userinfo: %s by %q", got.Tier, got.UnconfirmedBy)
	}
}
