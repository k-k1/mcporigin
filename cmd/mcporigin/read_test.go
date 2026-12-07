package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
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

// TestNotReadIsScheduled pins SPEC.md, Readings against "Why a remote is unconfirmed": a remote
// published (publish) or counted (judge) as not-read is one read will select, and the others that
// miss only an issuer say why no reading will come.
func TestNotReadIsScheduled(t *testing.T) {
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	entry := func(name, status, url string) registry.Entry {
		return registry.Entry{Name: name, Status: status, Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}}
	}
	entries := []registry.Entry{
		entry("com.example/active", "active", "https://mcp.example.com/mcp"),
		entry("com.example/duplicate", "active", "https://mcp.example.com/mcp"),
		entry("com.example/shared", "deprecated", "https://mcp.example.com/mcp"),
		entry("com.example/deprecated", "deprecated", "https://old.example.com/mcp"),
		entry("com.example/variable", "active", "https://mcp.example.com/{tenant}"),
	}
	want := map[string]string{
		"com.example/active":     judge.UnconfirmedNotRead,
		"com.example/duplicate":  judge.UnconfirmedNotRead,
		"com.example/shared":     judge.UnconfirmedNotRead,
		"com.example/deprecated": judge.UnconfirmedStatus,
		"com.example/variable":   judge.UnconfirmedIssuerUnknown,
	}

	queue := schedule(entries, ov, map[string]reading.Reading{}, time.Now())
	if len(queue) != 1 || queue[0].url != "https://mcp.example.com/mcp" {
		t.Fatalf("schedule: %+v, want the shared URL once and nothing else", queue)
	}
	scheduled := map[string]bool{queue[0].url: true}
	servers := feed.Build(entries, ov, nil)
	if len(servers) != len(entries) {
		t.Fatalf("publish: %d servers, want %d", len(servers), len(entries))
	}
	for _, s := range servers {
		r := s.Meta.Origin.Remotes[0]
		if r.UnconfirmedBy != want[s.Server.Name] {
			t.Errorf("publish: %s: unconfirmedBy %q, want %q", s.Server.Name, r.UnconfirmedBy, want[s.Server.Name])
		}
		if r.UnconfirmedBy == judge.UnconfirmedNotRead && !scheduled[r.URL] {
			t.Errorf("%s: not-read, but %s is not scheduled", s.Server.Name, r.URL)
		}
	}

	dir := t.TempDir()
	path := func(n string) string { return filepath.Join(dir, n) }
	if err := writeJSON(path("registry.json"), entries); err != nil {
		t.Fatal(err)
	}
	if err := runJudge([]string{"--registry", path("registry.json"), "--overlay", filepath.Join("..", "..", "overlay", "organisations.json"),
		"--readings", path("readings.json"), "--out", path("origin.json"), "--summary", path("summary.json")}); err != nil {
		t.Fatal(err)
	}
	var res []originEntry
	if err := readJSON(path("origin.json"), &res); err != nil {
		t.Fatal(err)
	}
	if len(res) != len(entries) {
		t.Fatalf("judge: %d servers, want %d", len(res), len(entries))
	}
	for _, e := range res {
		if got := e.Remotes[0].UnconfirmedBy; got != want[e.Name] {
			t.Errorf("judge: %s: unconfirmedBy %q, want %q", e.Name, got, want[e.Name])
		}
	}
}
