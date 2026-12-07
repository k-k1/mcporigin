package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
)

// Without a usable prominence list the feed is still published, with no shortlist and a warning.
func TestLoadShortlistFallsBack(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	fresh := prominence.List{Source: prominence.Source, ID: "AB12C", Date: "2026-12-06", Top: 10, Ranks: map[string]int{"google.com": 1}}
	old := fresh
	old.Date = "2026-10-01"
	bad := fresh
	bad.Ranks = map[string]int{"google.com": 99}
	for name, c := range map[string]struct {
		list *prominence.List
		warn string
	}{
		"missing": {nil, "no prominence list"},
		"old":     {&old, "older than 30 days"},
		"invalid": {&bad, "outside 1..10"},
		"fresh":   {&fresh, ""},
	} {
		p := filepath.Join(dir, name+".json")
		if c.list != nil {
			if err := writeJSON(p, c.list); err != nil {
				t.Fatal(err)
			}
		}
		var w bytes.Buffer
		sl, _ := loadShortlist(p, nil, nil, now, &w)
		if (sl == nil) != (c.warn != "") || !strings.Contains(w.String(), c.warn) {
			t.Errorf("%s: shortlist %v, warning %q", name, sl != nil, w.String())
		}
	}
}

// The shortlist goes no deeper than SPEC.md's top 10,000, even with a deeper list, which a failed
// download leaves in the cache of a run before the depth changed.
func TestLoadShortlistDepth(t *testing.T) {
	ov, err := overlay.Load("../../overlay/organisations.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	server := func(domain string) feed.Server {
		return feed.Server{
			Server: feed.ServerJSON{Name: domain},
			Meta: feed.ServerMeta{
				Official: feed.Official{Status: "active"},
				Origin: feed.Origin{Remotes: []feed.RemoteOrigin{{
					Tier:       judge.TierFirstParty,
					RelativeTo: &feed.RelativeTo{Domain: domain},
					Facts:      judge.Facts{H: judge.Fact{Result: judge.Pass}},
					ReadAt:     now.Format(time.RFC3339),
					Reading:    &feed.Outcome{Status: 200},
				}}},
			},
		}
	}
	p := filepath.Join(t.TempDir(), "prominence.json")
	deeper := prominence.List{Source: prominence.Source, ID: "AB12C", Date: "2026-12-06", Top: 100000,
		Ranks: map[string]int{"at-the-depth.com": 10000, "below-it.com": 10001}}
	if err := writeJSON(p, deeper); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	sl, cands := loadShortlist(p, []feed.Server{server("at-the-depth.com"), server("below-it.com")}, ov, now, &w)
	if sl == nil {
		t.Fatalf("no shortlist: %s", w.String())
	}
	if len(sl.Servers) != 1 || sl.Servers[0].Name != "at-the-depth.com" || len(cands) != 1 {
		t.Fatalf("listed %+v, candidates %+v; want at-the-depth.com alone", sl.Servers, cands)
	}
	if got := sl.Servers[0].Remotes[0].ListedBy.Prominence.Top; sl.Prominence.Top != 10000 || got != 10000 {
		t.Errorf("top %d in the file, %d in listedBy; want 10000", sl.Prominence.Top, got)
	}
}
