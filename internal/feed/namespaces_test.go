package feed

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/k-k1/mcporigin/internal/registry"
)

func TestNamespaceReviews(t *testing.T) {
	ov := loadOverlay(t)
	var es []registry.Entry
	n := NamespaceMinServers
	for i := range n {
		es = append(es, platformEntry(fmt.Sprintf("com.example/s%d", i), "active",
			fmt.Sprintf("https://api.example.com/@User%d/s/mcp", i%3)))
		// Neither a GitHub account's namespace nor one short of the minimum is listed.
		es = append(es, platformEntry(fmt.Sprintf("io.github.alice/s%d", i), "active", "https://a.example.org/mcp"))
		if i > 0 {
			es = append(es, platformEntry(fmt.Sprintf("com.few/s%d", i), "active", "https://few.com/mcp"))
		}
	}
	es = append(es,
		platformEntry("COM.Example/extra", "active", "https://b.example.com/u/42/mcp", "https://b.example.com/users", "https://{t}.example.com/mcp"),
		// An encoded slash divides nothing: one segment, no marker.
		platformEntry("com.example/slash", "active", "https://b.example.com/u%2F42"),
		platformEntry("com.example/old", "deprecated", "https://c.example.com/u/1/mcp"),
	)
	got := NamespaceReviews(Build(es, ov, nil), ov)
	want := []NamespaceReview{{
		Namespace: "com.example", Servers: n + 2, Remotes: n + 4,
		Tiers: map[string]int{"unconfirmed": n + 4},
		Hosts: 2, TopHosts: []HostCount{{"api.example.com", n}, {"b.example.com", 3}},
		// @User0, @User1, @User2, u, users, u/42 as one; a URL with a variable in the host does not parse.
		FirstSegments: 6,
		AccountPaths: []AccountPath{
			{Marker: "@", Remotes: n, Accounts: 3, Sample: "https://api.example.com/@User0/s/mcp"},
			{Marker: "/u/", Remotes: 1, Accounts: 1, Sample: "https://b.example.com/u/42/mcp"},
		},
		// None of them carries "example" in its name; the sample is the first by name, as written.
		NamedAfterOthers: NamedAfterOthers{Servers: n + 2, Sample: "COM.Example/extra: "},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

// A namespace whose servers are named after other services is suggested (SPEC.md, Integrators): by
// the share that leaves its own label out of the server part and the title, and by the titles that
// credit it ("X by <operator>"), which carry the label themselves.
func TestNamespaceReviewNamedAfterOthers(t *testing.T) {
	ov := loadOverlay(t)
	var es []registry.Entry
	add := func(name, title string) {
		e := platformEntry(name, "active", "https://h.example/mcp")
		e.Title = title
		es = append(es, e)
	}
	for i := range NamespaceMinServers {
		add(fmt.Sprintf("dev.cotlet/svc%d", i), fmt.Sprintf("Service %d MCP Server and API by Cotlet", i))
		add(fmt.Sprintf("com.mine/a%d", i), fmt.Sprintf("Mine Accounts %d", i))
		// A product of its own that does not carry the label, and "by" in the middle.
		add(fmt.Sprintf("io.usefulapi/x%d", i), fmt.Sprintf("X by usefulapi %d", i))
	}
	add("dev.cotlet/cotlet", "Cotlet")
	add("dev.cotlet/Cot-Let-mcp", "")
	// One word credited to another label is not the operator.
	add("com.mine/other", "Thing by Someone")
	by := map[string]NamedAfterOthers{}
	for _, r := range NamespaceReviews(Build(es, ov, nil), ov) {
		by[r.Namespace] = r.NamedAfterOthers
	}
	n := NamespaceMinServers
	for ns, want := range map[string]NamedAfterOthers{
		// The title's "by Cotlet" does not count as the server carrying the label, and the servers
		// that do carry it in their name ("cotlet", "Cot-Let-mcp") are not named after others.
		"dev.cotlet": {Servers: n, ByOperator: n, Sample: "dev.cotlet/svc0: Service 0 MCP Server and API by Cotlet"},
		"com.mine":   {Servers: 1, Sample: "com.mine/other: Thing by Someone"},
		// "by usefulapi" sits mid-title: no operator credit, and the label is in the title.
		"io.usefulapi": {},
	} {
		got, ok := by[ns]
		if !ok || got != want {
			t.Errorf("%s: listed %v, got %+v, want %+v", ns, ok, got, want)
		}
	}
}

func TestOwnLabel(t *testing.T) {
	ov := loadOverlay(t)
	for ns, want := range map[string]string{
		"dev.cotlet": "cotlet", "com.figma.mcp": "figma", "uk.co.example": "example", "io.usefulapi": "usefulapi",
		"com.a2a-wire": "a2awire", "com": "", "": "",
		// The overlay lists chatgpt.site as a shared platform, which counts as a suffix: the account
		// is the label, not the platform.
		"site.chatgpt.alice": "alice", "site.chatgpt": "", "app.vercel.bob": "bob",
	} {
		if got := ownLabel(ov, ns); got != want {
			t.Errorf("ownLabel(%q) = %q, want %q", ns, got, want)
		}
	}
}
