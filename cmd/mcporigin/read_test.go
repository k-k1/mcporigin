package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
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
		"https://app.alice.chatgpt.site/mcp":    classOther,
		"https://13-62-217-51.sslip.io/mcp":     classOther,
		"https://agentproof.1.2.3.4.nip.io/mcp": classOther,
		"https://mcp.other.com/mcp":             classOther,
		"https://x.vercel.app/mcp":              classOther,
		"https://app.alice.chatgpt.site./mcp":   classOther,
		"https://app.alice.chatgpt.site。/mcp":   classOther,
		"https://app.alice.chatgpt.site../mcp":  classOther,
	}
	names := map[string]string{
		"https://mcp.notion.com/mcp":            "com.notion/mcp",
		"https://mcp.example.com/mcp":           "com.example/x",
		"https://app.alice.chatgpt.site/mcp":    "site.chatgpt.alice.app/x",
		"https://13-62-217-51.sslip.io/mcp":     "io.sslip.13-62-217-51/x",
		"https://agentproof.1.2.3.4.nip.io/mcp": "io.nip.4.3.2.1.agentproof/x",
		"https://mcp.other.com/mcp":             "com.example.other/x",
		"https://x.vercel.app/mcp":              "app.vercel.x/x",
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

// TestScheduleOrder checks the order of SPEC.md, Readings: organisations, then every never-read
// remote whatever its class, then re-reads by class and oldest first; and that a host's slots
// therefore go to its never-read remotes before its re-reads.
func TestScheduleOrder(t *testing.T) {
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	var es []registry.Entry
	state := map[string]reading.Reading{}
	add := func(name, url string, daysAgo int) {
		es = append(es, registry.Entry{Name: name, Status: "active", Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}})
		if daysAgo > 0 {
			state[url] = reading.Reading{URL: url, At: now.AddDate(0, 0, -daysAgo).Format(time.RFC3339)}
		}
	}
	// Listed against the wanted order. mcp.example.com has candidates (its own namespace) and
	// others (another's).
	add("org.other/read-old", "https://mcp.example.com/other-read", 90)
	add("com.example/read-newer", "https://mcp.example.com/cand-read-newer", 8)
	add("com.example/read-older", "https://mcp.example.com/cand-read-older", 9)
	add("org.other/new", "https://mcp.example.com/other-new", 0)
	add("com.example/new", "https://mcp.example.com/cand-new", 0)
	add("com.notion/read", "https://mcp.notion.com/read", 2)
	add("com.notion/new", "https://mcp.notion.com/new", 0)

	want := []string{
		"https://mcp.notion.com/new",
		"https://mcp.notion.com/read",
		"https://mcp.example.com/cand-new",
		"https://mcp.example.com/other-new",
		"https://mcp.example.com/cand-read-older",
		"https://mcp.example.com/cand-read-newer",
		"https://mcp.example.com/other-read",
	}
	queue := schedule(es, ov, state, now)
	var got []string
	for _, d := range queue {
		got = append(got, d.url)
	}
	if !slices.Equal(got, want) {
		t.Errorf("queue:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// Two slots of the host: both never-read remotes, the other-class one included.
	_, byHost, _ := pick(queue, 100, 2)
	got = nil
	for _, d := range byHost["mcp.example.com"] {
		got = append(got, d.url)
	}
	if !slices.Equal(got, want[2:4]) {
		t.Errorf("picked %v, want %v", got, want[2:4])
	}
}

// TestPickBusyHost checks SPEC.md, Readings, on a host with more due than its limit: organisations'
// daily re-reads leave one slot to a never-read remote, and re-reads that do not fit are dropped
// from the last class up.
func TestPickBusyHost(t *testing.T) {
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	picked := func(namespace string, daysAgo int, extra string, extraDaysAgo int) (n int, hasExtra bool) {
		var es []registry.Entry
		state := map[string]reading.Reading{}
		add := func(name, url string, days int) {
			es = append(es, registry.Entry{Name: name, Status: "active", Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}})
			if days > 0 {
				state[url] = reading.Reading{URL: url, At: now.AddDate(0, 0, -days).Format(time.RFC3339)}
			}
		}
		for i := range 20 {
			add(fmt.Sprintf("%s/s%d", namespace, i), fmt.Sprintf("https://mcp.example.com/%d", i), daysAgo)
		}
		add("org.other/x", extra, extraDaysAgo)
		_, byHost, n := pick(schedule(es, ov, state, now), 12000, 20)
		for _, d := range byHost["mcp.example.com"] {
			hasExtra = hasExtra || d.url == extra
		}
		return n, hasExtra
	}
	const extra = "https://mcp.example.com/extra"
	if n, ok := picked("com.notion", 1, extra, 0); n != 20 || !ok {
		t.Errorf("organisations' re-reads and one never-read: %d picked, never-read %v; want 20 with it", n, ok)
	}
	if n, ok := picked("com.example", 8, extra, 31); n != 20 || ok {
		t.Errorf("candidates' re-reads and one other re-read: %d picked, other %v; want 20 without it", n, ok)
	}
}

// TestPickKeepsAFirstReading checks both exceptions of SPEC.md, Readings: re-reads that alone would
// fill a host's limit and the run's still leave one slot to a never-read remote, on that host or on
// another.
func TestPickKeepsAFirstReading(t *testing.T) {
	read := func(host, path string) due { return due{url: host + path, host: host, lastAt: "2026-12-06T00:00:00Z"} }
	full := []due{read("a", "/1"), read("a", "/2"), read("b", "/1"), read("b", "/2")}
	for _, host := range []string{"a", "c"} {
		unread := due{url: host + "/new", host: host}
		_, byHost, n := pick(append(slices.Clone(full), unread), 4, 2)
		if n != 4 || !slices.Contains(byHost[host], unread) {
			t.Errorf("never-read on %s: %d picked, %v; want 4 with it", host, n, byHost)
		}
	}
	// With none due, re-reads take every slot.
	if _, _, n := pick(full, 4, 2); n != 4 {
		t.Errorf("re-reads only: %d picked, want 4", n)
	}
}
