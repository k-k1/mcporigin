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

		// The platform's own accounts.
		{"own account", "ai.smithery/smithery-toolbox", "active", host + "/@smithery/toolbox/mcp", open, TierFirstParty, "", "smithery.ai"},
		{"other own account", "ai.smithery/x", "active", host + "/@smithery-ai/fetch/mcp", open, TierFirstParty, "", "smithery.ai"},
		{"ASCII case", "ai.smithery/x", "active", host + "/@Smithery/toolbox", open, TierFirstParty, "", "smithery.ai"},
		{"dot segments to an own account", "ai.smithery/x", "active", host + "/@alice/../@smithery/x", open, TierFirstParty, "", "smithery.ai"},
		{"escaped @", "ai.smithery/x", "active", host + "/%40smithery/x", open, TierFirstParty, "", "smithery.ai"},

		// Everything that only looks like an own account stays another's.
		{"dot segments away", "ai.smithery/x", "active", host + "/@smithery/../@alice/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"encoded dot segments away", "ai.smithery/x", "active", host + "/@smithery/%2e%2E/@alice/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"own account further down", "ai.smithery/x", "active", host + "/@alice/@smithery/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a longer name", "ai.smithery/x", "active", host + "/@smithery-evil/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"encoded slash", "ai.smithery/x", "active", host + "/@smithery%2F..%2F@alice/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"encoded slash later", "ai.smithery/x", "active", host + "/@smithery/..%2f..%2f@alice/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"backslash", "ai.smithery/x", "active", host + `/@smithery\..\@alice`, open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"encoded backslash", "ai.smithery/x", "active", host + "/@smithery/..%5c..%5C@alice", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"double encoding", "ai.smithery/x", "active", host + "/@smithery/%252e%252e/@alice", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"empty segment", "ai.smithery/x", "active", host + "//@smithery/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"Kelvin sign is no k", "ai.smithery/x", "active", host + "/@smithery-aK/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},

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
}
