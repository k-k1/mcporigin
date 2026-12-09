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

// A platform whose accounts follow a fixed segment (issue #98), as the repository's overlay lists
// Yomitasu: mcp.yomitasu.jp/s/<site>/mcp. Customers' sites are `unconfirmed`, never `first-party`.
func TestPathAccountPrefix(t *testing.T) {
	ov, err := overlay.Load("../../overlay/organisations.json")
	if err != nil {
		t.Fatal(err)
	}
	const host = "https://mcp.yomitasu.jp"
	for _, c := range []struct {
		what, name, status, url string
		rd                      *reading.Reading
		tier, why, relativeTo   string
	}{
		{"a customer's site", "jp.yomitasu/ai-star-co-jp", "active", host + "/s/ai-star-co-jp/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a customer's site, unread", "jp.yomitasu/ai-star-co-jp", "active", host + "/s/ai-star-co-jp/mcp", nil, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"an issuer on the platform", "jp.yomitasu/x", "active", host + "/s/x/mcp", oauth("https://auth.yomitasu.jp"), TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a namespace below", "jp.yomitasu.mcp/y", "active", host + "/s/y/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"deprecated", "jp.yomitasu/x", "deprecated", host + "/s/x/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"no account", "jp.yomitasu/x", "active", host + "/s/", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"no path", "jp.yomitasu/x", "active", host, open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the account without the prefix", "jp.yomitasu/yomitasu-jp", "active", host + "/yomitasu-jp/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},

		// The service's own site, written plainly.
		{"own site", "jp.yomitasu/yomitasu-jp", "active", host + "/s/yomitasu-jp/mcp", open, TierFirstParty, "", "yomitasu.jp"},
		{"own site, final slash", "jp.yomitasu/yomitasu-jp", "active", host + "/s/yomitasu-jp/", open, TierFirstParty, "", "yomitasu.jp"},

		// The platform's other hosts, other namespaces and the other facts, as anywhere.
		{"the platform's other host", "jp.yomitasu/x", "active", "https://www.yomitasu.jp/sites/x/", open, TierFirstParty, "", "yomitasu.jp"},
		{"another namespace", "com.example/x", "active", host + "/s/x/mcp", open, TierUnconfirmed, UnconfirmedHost, ""},
		{"another issuer", "jp.yomitasu/x", "active", host + "/s/x/mcp", oauth("https://login.example.com"), TierWarning, "", ""},
		{"deleted", "jp.yomitasu/x", "deleted", host + "/s/x/mcp", open, TierWarning, "", ""},
		{"http", "jp.yomitasu/yomitasu-jp", "active", "http://mcp.yomitasu.jp/s/yomitasu-jp/mcp", open, TierWarning, "", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: c.status}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || got.RelativeTo != c.relativeTo {
			t.Errorf("%s: %s by %q relative to %q, want %s %q %q; facts %+v", c.what, got.Tier, got.UnconfirmedBy, got.RelativeTo, c.tier, c.why, c.relativeTo, got.Facts)
		}
	}

	// Anything but the plain own URL is a customer's, with R n/a and with R pass: another spelling
	// of the prefix, the account or the host, dot segments, separators, escapes, and what follows.
	for _, u := range []string{
		host + "/S/yomitasu-jp/mcp", host + "/s/Yomitasu-jp/mcp", host + "/s/YOMITASU-JP/mcp", host + "/%73/yomitasu-jp/mcp",
		host + "/s/yomitasu%2Djp/mcp", host + "/s/yomitasu-j%70/mcp", host + "/s/yomitasu-jp-fan/mcp", host + "/s/yomitasu-jp.evil/mcp",
		host + "/s/s/yomitasu-jp/mcp", host + "/x/s/yomitasu-jp/mcp", host + "/s/alice/s/yomitasu-jp/mcp", host + "/yomitasu-jp/s/mcp",
		host + "/s/alice/../yomitasu-jp/mcp", host + "/s/yomitasu-jp/../alice/mcp", host + "/./s/yomitasu-jp/mcp", host + "/s/./yomitasu-jp/mcp",
		host + "/s/../s/yomitasu-jp/mcp", host + "/s/yomitasu-jp/..", host + "/s/yomitasu-jp/%2e%2E/alice", host + "/s/yomitasu-jp/%252e%252e/alice",
		host + "/s%2fyomitasu-jp/mcp", host + "/s/yomitasu-jp%2f..%2falice", host + `/s/yomitasu-jp\..\alice`, host + "/s/yomitasu-jp%5c..%5Calice",
		host + "//s/yomitasu-jp/mcp", host + "/s//yomitasu-jp/mcp", host + "/s/yomitasu-jp//mcp", host + "/s/yomitasu-jp//",
		host + "/s/yomitasu-jp/x y", host + "/s/yomitasu-jp/x%00", host + "/s/yomitasu-jp/{x}", host + "/s/yomitasu-jp/..;/x",
		host + "/s/yomitasu-jp/mcp?a=1", host + "/s/yomitasu-jp/mcp?", host + "/s/yomitasu-jp/mcp#a", host + "/s/alice/mcp?/s/yomitasu-jp/",
		"https://login@mcp.yomitasu.jp/s/yomitasu-jp/mcp", "https://mcp.yomitasu.jp:443/s/yomitasu-jp/mcp", "https://mcp.yomitasu.jp:/s/yomitasu-jp/mcp",
		"https://MCP.Yomitasu.JP/s/yomitasu-jp/mcp", "https://mcp.yomitasu.jp./s/yomitasu-jp/mcp", "https://www.mcp.yomitasu.jp/s/alice/mcp",
		"https://www.mcp.yomitasu.jp/s/yomitasu-jp/mcp", "https://xn--cp-yoa.yomitasu.jp/s/alice/mcp", "https://xn--cp-yoa.yomitasu.jp/s/yomitasu-jp/mcp",
	} {
		for _, rd := range []*reading.Reading{open, oauth("https://auth.yomitasu.jp")} {
			got := Judge(registry.Entry{Name: "jp.yomitasu/x", Status: "active"}, registry.Remote{Type: "streamable-http", URL: u}, ov, rd, nil)
			if got.Tier != TierUnconfirmed || got.UnconfirmedBy != UnconfirmedPlatform || got.RelativeTo != "" || got.Facts.H.Result != Pass {
				t.Errorf("%q: %s by %q relative to %q; facts %+v", u, got.Tier, got.UnconfirmedBy, got.RelativeTo, got.Facts)
			}
		}
	}
}

// JoJ API (issue #100), as the repository's overlay lists it: mcp.jojapi.com/<listing-slug>, also at
// jojapi.com/mcp/<listing-slug>. The slug names an API, which another publisher may own, so a listing
// is a platform account's unless it is JoJ's own or the root gateway; a listing that fails C stays
// third-party, and the other facts are the same as anywhere.
func TestPathAccountListing(t *testing.T) {
	ov, err := overlay.Load("../../overlay/organisations.json")
	if err != nil {
		t.Fatal(err)
	}
	const host, alias = "https://mcp.jojapi.com", "https://jojapi.com/mcp"
	for _, c := range []struct {
		what, name, status, title, url string
		rd                             *reading.Reading
		tier, why, relativeTo          string
	}{
		{"another publisher's API", "com.jojapi/similarweb", "active", "", host + "/similarweb", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"another publisher's API, unread", "com.jojapi/similarweb", "active", "", host + "/similarweb", nil, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a listing that no longer exists", "com.jojapi/gpt-5", "active", "", host + "/gpt-5", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a listing with a final slash", "com.jojapi/similarweb", "active", "", host + "/similarweb/", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the slug x", "com.jojapi/x-twitter", "active", "", host + "/x", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"an issuer on the platform", "com.jojapi/similarweb", "active", "", host + "/similarweb", oauth("https://auth.jojapi.com"), TierUnconfirmed, UnconfirmedPlatform, ""},
		{"deprecated", "com.jojapi/similarweb", "deprecated", "", host + "/similarweb", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the alias", "com.jojapi/similarweb", "active", "", alias + "/similarweb", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the alias, unread", "com.jojapi/similarweb", "active", "", alias + "/similarweb", nil, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the alias, www", "com.jojapi/joj-image-search", "active", "", "https://www.jojapi.com/mcp/joj-image-search", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"a namespace below", "com.jojapi.mcp/similarweb", "active", "", host + "/similarweb", open, TierUnconfirmed, UnconfirmedPlatform, ""},

		// JoJ's own listing and its discovery gateway, written plainly, at either host.
		{"own listing", "com.jojapi/joj-image-search", "active", "", host + "/joj-image-search", open, TierFirstParty, "", "jojapi.com"},
		{"own listing, final slash", "com.jojapi/joj-image-search", "active", "", host + "/joj-image-search/", open, TierFirstParty, "", "jojapi.com"},
		{"own listing, unread", "com.jojapi/joj-image-search", "active", "", host + "/joj-image-search", nil, TierUnconfirmed, UnconfirmedNotRead, ""},
		{"own listing at the alias", "com.jojapi/joj-image-search", "active", "", alias + "/joj-image-search", open, TierFirstParty, "", "jojapi.com"},
		{"root gateway", "com.jojapi/marketplace", "active", "", host, open, TierFirstParty, "", "jojapi.com"},
		{"root gateway, slash", "com.jojapi/marketplace", "active", "", host + "/", open, TierFirstParty, "", "jojapi.com"},
		{"root gateway at the alias", "com.jojapi/marketplace", "active", "", alias, open, TierFirstParty, "", "jojapi.com"},
		{"root gateway at the alias, slash", "com.jojapi/marketplace", "active", "", alias + "/", open, TierFirstParty, "", "jojapi.com"},

		// What is not an account's, and the other facts, as anywhere.
		{"the platform's other host", "com.jojapi/x", "active", "", "https://docs.jojapi.com/x", open, TierFirstParty, "", "jojapi.com"},
		{"another namespace", "com.example/x", "active", "", host + "/similarweb", open, TierUnconfirmed, UnconfirmedHost, ""},
		{"another issuer", "com.jojapi/similarweb", "active", "", host + "/similarweb", oauth("https://login.example.com"), TierWarning, "", ""},
		{"deleted", "com.jojapi/similarweb", "deleted", "", host + "/similarweb", open, TierWarning, "", ""},
		{"http", "com.jojapi/joj-image-search", "active", "", "http://mcp.jojapi.com/joj-image-search", open, TierWarning, "", ""},
		// A listing that fails C stays third-party, which is decided before the platform account.
		{"another brand's name", "com.jojapi/spotify", "active", "Notion MCP", host + "/spotify", open, TierThirdParty, "", ""},
		{"another brand's name, own listing's slug", "com.jojapi/joj-image-search", "active", "Notion MCP", host + "/joj-image-search", open, TierThirdParty, "", ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Title: c.title, Status: c.status}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || got.RelativeTo != c.relativeTo {
			t.Errorf("%s: %s by %q relative to %q, want %s %q %q; facts %+v", c.what, got.Tier, got.UnconfirmedBy, got.RelativeTo, c.tier, c.why, c.relativeTo, got.Facts)
		}
	}

	// Anything but the plain own URL is a platform account's, with R n/a and with R pass: another
	// spelling of the slug, the host or the prefix, dot segments, separators, escapes, and what follows.
	for _, u := range []string{
		host + "/Joj-image-search", host + "/JOJ-IMAGE-SEARCH", host + "/joj-image-search-2", host + "/joj-image-searc", host + "/joj-image-search.evil",
		host + "/%6aoj-image-search", host + "/joj%2Dimage-search", host + "/joj-image-search%2f..%2fsimilarweb", host + `/joj-image-search\..\similarweb`,
		// Nothing below the own listing is its own: the documentation names one path, /{api-slug}.
		host + "/joj-image-search/similarweb", host + "/joj-image-search/mcp", host + "/joj-image-search/a/b", "https://jojapi.com/mcp/joj-image-search/similarweb",
		"https://jojapi.com/mcp/joj-image-search/mcp", "https://jojapi.com/mcp/joj-image-search/a/b",
		host + "/x/joj-image-search", host + "/joj-image-search/../similarweb", host + "/similarweb/../joj-image-search", host + "/./joj-image-search",
		host + "/joj-image-search/..", host + "/joj-image-search/%2e%2E/similarweb", host + "//joj-image-search", host + "/joj-image-search//",
		host + "/joj-image-search/x y", host + "/joj-image-search/{x}", host + "/joj-image-search?a=1", host + "/joj-image-search?", host + "/joj-image-search#a",
		host + "/?/joj-image-search", host + "?", host + "#", host + "//", host + "/..", host + "/.", host + "/%2e",
		"https://login@mcp.jojapi.com/joj-image-search", "https://mcp.jojapi.com:443/joj-image-search", "https://mcp.jojapi.com:/joj-image-search",
		"https://mcp.jojapi.com:443", "https://MCP.JoJAPI.com/joj-image-search", "https://mcp.jojapi.com./joj-image-search", "https://mcp.jojapi.com./",
		"https://www.mcp.jojapi.com/joj-image-search", "https://www.mcp.jojapi.com", "https://xn--cp-yoa.jojapi.com/joj-image-search",
		"https://jojapi.com/joj-image-search", "https://jojapi.com", "https://jojapi.com/", "https://www.jojapi.com/mcp", "https://www.jojapi.com/mcp/joj-image-search",
		"https://jojapi.com/MCP/joj-image-search", "https://jojapi.com/mcp%2fjoj-image-search", "https://jojapi.com/mcp/mcp/joj-image-search",
		"https://jojapi.com/mcp/../joj-image-search", "https://jojapi.com/./mcp/joj-image-search", "https://jojapi.com/mcp/./joj-image-search",
		"https://jojapi.com/mcp//joj-image-search", "https://jojapi.com/mcp//", "https://jojapi.com/mcp?", "https://jojapi.com/mcp#a", "https://jojapi.com/mcp/..",
		"https://login@jojapi.com/mcp", "https://login@jojapi.com/mcp/joj-image-search", "https://jojapi.com:443/mcp", "https://jojapi.com:443/mcp/joj-image-search",
		"https://jojapi.com./mcp", "https://JoJAPI.com/mcp", "https://jojapi.com/mcpx/joj-image-search", "https://jojapi.com/mcp/Joj-image-search",
	} {
		for _, rd := range []*reading.Reading{open, oauth("https://auth.jojapi.com")} {
			got := Judge(registry.Entry{Name: "com.jojapi/x", Status: "active"}, registry.Remote{Type: "streamable-http", URL: u}, ov, rd, nil)
			if got.Tier != TierUnconfirmed || got.UnconfirmedBy != UnconfirmedPlatform || got.RelativeTo != "" || got.Facts.H.Result != Pass {
				t.Errorf("%q: %s by %q relative to %q; facts %+v", u, got.Tier, got.UnconfirmedBy, got.RelativeTo, got.Facts)
			}
		}
	}
}
