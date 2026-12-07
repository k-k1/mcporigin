package feed

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/k-k1/mcporigin/internal/registry"
)

func platformEntry(name, status string, urls ...string) registry.Entry {
	e := registry.Entry{Name: name, Version: "1", Status: status}
	for _, u := range urls {
		e.Remotes = append(e.Remotes, registry.Remote{Type: "streamable-http", URL: u})
	}
	return e
}

func TestPlatformCandidates(t *testing.T) {
	ov := loadOverlay(t) // lists chatgpt.site, and nip.io as IP wildcard DNS
	var es []registry.Entry
	n := PlatformMinPublishers
	for i := range n + 1 {
		// n+1 publishers, one of them with a second server and a second host: counted once each.
		es = append(es, platformEntry(fmt.Sprintf("io.github.user%d/a", i), "active",
			fmt.Sprintf("https://app%d.new.example/mcp", i),
			// None of these may produce a candidate.
			fmt.Sprintf("https://t%d.chatgpt.site/mcp", i),
			fmt.Sprintf("https://10-0-0-%d.nip.io/mcp", i),
			"https://192.0.2.1/mcp",
			"https://{tenant}.variable.example/mcp",
			fmt.Sprintf("https://app%d..empty.example/mcp", i),
		))
	}
	es = append(es, platformEntry("io.github.USER0/b", "active", "https://APP0.new.example./mcp", "https://z.new.example/mcp"))
	// The same account again, with the namespace's prefix in another case.
	es = append(es, platformEntry("IO.GitHub.User0/c", "active", "https://z.new.example/mcp"))
	for i := range n {
		// Exactly n publishers, all on one host: a candidate that a reviewer can dismiss.
		es = append(es, platformEntry(fmt.Sprintf("com.p%d/a", i), "active", "https://mcp.gateway.example/mcp"))
		// One publisher short, with many servers: an organisation.
		es = append(es, platformEntry(fmt.Sprintf("com.org/s%d", i), "active", fmt.Sprintf("https://s%d.org.example/mcp", i)))
		if i < n-1 {
			es = append(es, platformEntry(fmt.Sprintf("com.q%d/a", i), "active", "https://short.example/mcp"))
		}
	}
	// A server that is not active does not make up the number.
	es = append(es, platformEntry("com.gone/a", "deprecated", "https://short.example/mcp"))

	got := PlatformCandidates(Build(es, ov, nil))
	want := []PlatformCandidate{
		{Domain: "new.example", Publishers: n + 1, Hosts: n + 2,
			SampleHosts: []string{"app0.new.example", "app1.new.example", "app2.new.example", "app3.new.example", "app4.new.example"}},
		{Domain: "gateway.example", Publishers: n, Hosts: 1, SampleHosts: []string{"mcp.gateway.example"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}
