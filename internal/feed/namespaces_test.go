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
	got := NamespaceReviews(Build(es, ov, nil))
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
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
