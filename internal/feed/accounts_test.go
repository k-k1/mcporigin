package feed

import (
	"reflect"
	"slices"
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// One account for each rule of SPEC.md, Shortlist, GitHub account candidates: those that end in
// "-in" are found, every other one is left out for the reason its name gives.
func TestGitHubAccounts(t *testing.T) {
	var es []registry.Entry
	rs := map[string]*reading.Reading{}
	add := func(name, status, url, issuer string) {
		es = append(es, registry.Entry{Name: name, Version: "1.0.0", Status: status,
			Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}})
		rd := &reading.Reading{At: "2026-12-05T00:00:00Z", URL: url, Status: 404} // R unknown
		if issuer != "" {
			rd = &reading.Reading{At: rd.At, URL: url, Status: 401, Challenge: true, PRMURL: "x",
				AuthorizationServers: []string{issuer}, Issuer: issuer, S256: true}
		}
		rs[url] = rd
	}
	add("io.github.Vendor-In/b", "active", "https://mcp.fifth.com/b", "https://auth.fifth.com")
	add("io.github.vendor-in/a", "active", "https://mcp.second.com/a", "https://mcp.second.com")
	add("io.github.vendor-in/unranked", "active", "https://mcp.unranked.com/mcp", "https://mcp.unranked.com")
	add("io.github.first-in/a", "active", "https://mcp.first.com/mcp", "https://mcp.first.com")
	// On the domain of an organisation that does not list the account: the file says whose it is.
	add("io.github.partner-in/a", "active", "https://mcp.stripe.com/partner", "https://mcp.stripe.com")

	// A host the organisation keeps for itself on a domain where customers get names.
	add("io.github.own-host-in/a", "active", "https://api.typeform.com/mcp", "https://api.typeform.com")

	add("com.first/domain-namespace", "active", "https://mcp.first.com/ns", "https://mcp.first.com")
	add("io.github.deprecated/a", "deprecated", "https://mcp.first.com/dep", "https://mcp.first.com")
	add("io.github.no-issuer/a", "active", "https://mcp.first.com/404", "")
	add("io.github.other-issuer/a", "active", "https://mcp.first.com/other", "https://login.elsewhere.com")
	add("io.github.unranked/a", "active", "https://mcp.unranked.com/a", "https://mcp.unranked.com")
	add("io.github.tenant/a", "active", "https://app.alice.chatgpt.site/mcp", "https://app.alice.chatgpt.site")
	// Platforms whose own domain is ranked, or a tenant's: the rank is not the account's.
	add("io.github.listing/a", "active", "https://mcp.jojapi.com/some-api", "https://jojapi.com")
	add("io.github.path-account/a", "active", "https://server.smithery.ai/@someone/x/mcp", "https://auth.smithery.ai")
	add("io.github.customer/a", "active", "https://acme.typeform.com/mcp", "https://acme.typeform.com")
	add("io.github.not_an_account/a", "active", "https://mcp.first.com/underscore", "https://mcp.first.com")
	add("io.github.\u212aite/a", "active", "https://mcp.first.com/kelvin", "https://mcp.first.com")
	add("io.github.github/a", "active", "https://api.githubcopilot.com/mcp/", "https://github.com/login/oauth")
	// A listed account's server on a host that is not the organisation's is unconfirmed by its
	// namespace too, and there is nothing left to list.
	add("io.github.github/elsewhere", "active", "https://mcp.first.com/gh", "https://mcp.first.com")
	// Named for a service it does not run: third-party, which listing the account would not change.
	add("io.github.wrapper/notion", "active", "https://mcp.first.com/notion", "https://mcp.first.com")
	add("io.github.declined/a", "active", "https://mcp.first.com/declined", "https://mcp.first.com")

	ov := loadOverlay(t)
	l := &prominence.List{Source: prominence.Source, ID: "TEST1", Date: "2026-12-06", URL: "u", Top: 100,
		Ranks: map[string]int{"first.com": 1, "second.com": 2, "stripe.com": 3, "fifth.com": 5, "typeform.com": 6, "acme.typeform.com": 1,
			"chatgpt.site": 1, "alice.chatgpt.site": 1, "jojapi.com": 1, "smithery.ai": 1, "githubcopilot.com": 1}}
	declined := []overlay.Declined{{GitHub: "declined"}, {Domain: "second.com"}}
	got := GitHubAccounts(Build(es, ov, rs), ov, declined, l)

	var names []string
	for _, a := range got.Accounts {
		names = append(names, a.Account)
	}
	if want := []string{"first-in", "vendor-in", "partner-in", "own-host-in"}; !slices.Equal(names, want) {
		t.Fatalf("accounts %v, want %v in rank order", names, want)
	}
	want := AccountCandidate{Account: "vendor-in", Domains: []AccountDomain{{Domain: "second.com"}, {Domain: "fifth.com"}}, Servers: []AccountServer{
		{Name: "io.github.Vendor-In/b", Remotes: []AccountRemote{{URL: "https://mcp.fifth.com/b", Auth: "oauth", IssuerHost: "auth.fifth.com"}}},
		{Name: "io.github.vendor-in/a", Remotes: []AccountRemote{{URL: "https://mcp.second.com/a", Auth: "oauth", IssuerHost: "mcp.second.com"}}},
	}}
	if !reflect.DeepEqual(got.Accounts[1], want) {
		t.Errorf("got %+v\nwant %+v", got.Accounts[1], want)
	}
	if d := got.Accounts[2].Domains; len(d) != 1 || d[0] != (AccountDomain{Domain: "stripe.com", Organisation: "stripe"}) {
		t.Errorf("partner-in's domains %+v", d)
	}
	if got.Prominence != (ProminenceInfo{Source: "tranco", List: "TEST1", ListDate: "2026-12-06", URL: "u", Top: 100}) || got.GitHub != nil {
		t.Errorf("%+v, %+v", got.Prominence, got.GitHub)
	}
	// None is an empty list in the file, not null.
	if GitHubAccounts(nil, ov, nil, &prominence.List{}).Accounts == nil {
		t.Error("accounts is nil")
	}
}
