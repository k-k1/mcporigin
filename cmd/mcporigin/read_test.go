package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// TestScheduleClasses checks the refresh classes of SPEC.md, Readings: a first-party candidate
// is one whose H can pass, so a name under an IP wildcard platform (an IP literal) is not one,
// and a host is compared as H compares it (one root dot dropped, an empty label refused).
func TestScheduleClasses(t *testing.T) {
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]class{
		"https://mcp.notion.com/mcp":            classOrg,
		"https://mcp.example.com/mcp":           classCandidate,
		"https://app.alice.chatgpt.site/mcp":    classCandidate,
		"https://13-62-217-51.sslip.io/mcp":     classOther,
		"https://agentproof.1.2.3.4.nip.io/mcp": classOther,
		"https://mcp.other.com/mcp":             classOther,
		"https://app.alice.chatgpt.site./mcp":   classCandidate,
		"https://app.alice.chatgpt.site。/mcp":   classCandidate,
		"https://app.alice.chatgpt.site../mcp":  classOther,
	}
	names := map[string]string{
		"https://mcp.notion.com/mcp":            "com.notion/mcp",
		"https://mcp.example.com/mcp":           "com.example/x",
		"https://app.alice.chatgpt.site/mcp":    "site.chatgpt.alice.app/x",
		"https://13-62-217-51.sslip.io/mcp":     "io.sslip.13-62-217-51/x",
		"https://agentproof.1.2.3.4.nip.io/mcp": "io.nip.4.3.2.1.agentproof/x",
		"https://mcp.other.com/mcp":             "com.example.other/x",
		"https://app.alice.chatgpt.site./mcp":   "site.chatgpt.alice.app/dot",
		"https://app.alice.chatgpt.site。/mcp":   "site.chatgpt.alice.app/ideographic",
		"https://app.alice.chatgpt.site../mcp":  "site.chatgpt.alice.app/dots",
	}
	var es []registry.Entry
	for u, n := range names {
		es = append(es, registry.Entry{Name: n, Status: "active", Remotes: []registry.Remote{{Type: "streamable-http", URL: u}}})
	}
	got := map[string]class{}
	for _, d := range schedule(es, ov, map[string]reading.Reading{}, time.Now()) {
		got[d.url] = d.cls
	}
	for u, c := range want {
		if g, ok := got[u]; !ok || g != c {
			t.Errorf("%s: class %v (scheduled %v), want %v", u, g, ok, c)
		}
	}
}
