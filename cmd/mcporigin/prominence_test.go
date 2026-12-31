package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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
		sl, _, _ := loadShortlist(p, nil, &overlay.Overlay{}, nil, now, &w)
		if (sl == nil) != (c.warn != "") || !strings.Contains(w.String(), c.warn) {
			t.Errorf("%s: shortlist %v, warning %q", name, sl != nil, w.String())
		}
	}
}

// The shortlist goes no deeper than SPEC.md's top 10,000 although the list does, and the overlay
// candidates go to its top 100,000.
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
					RelativeTo: &feed.RelativeTo{Domain: domain, RegistrableDomain: domain},
					Facts:      judge.Facts{H: judge.Fact{Result: judge.Pass}},
					ReadAt:     now.Format(time.RFC3339),
					Reading:    &feed.Outcome{Status: 200},
				}}},
			},
		}
	}
	p := filepath.Join(t.TempDir(), "prominence.json")
	deeper := prominence.List{Source: prominence.Source, ID: "AB12C", Date: "2026-12-06", Top: 200000,
		Ranks: map[string]int{"at-the-depth.com": 10000, "below-it.com": 10001, "last-candidate.com": 100000, "too-deep.com": 100001}}
	if err := writeJSON(p, deeper); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	var servers []feed.Server
	for d := range deeper.Ranks {
		servers = append(servers, server(d))
	}
	sl, cands, _ := loadShortlist(p, servers, ov, nil, now, &w)
	if sl == nil {
		t.Fatalf("no shortlist: %s", w.String())
	}
	if len(sl.Servers) != 1 || sl.Servers[0].Name != "at-the-depth.com" {
		t.Fatalf("listed %+v; want at-the-depth.com alone", sl.Servers)
	}
	if got, want := domains(cands), []string{"at-the-depth.com", "below-it.com", "last-candidate.com"}; !slices.Equal(got, want) {
		t.Errorf("candidates %v, want %v", got, want)
	}
	if cands.Prominence.Top != 100000 || cands.Prominence.List != "AB12C" || w.Len() != 0 {
		t.Errorf("candidates %+v, warning %q", cands.Prominence, w.String())
	}
	if got := sl.Servers[0].Remotes[0].ListedBy.Prominence.Top; sl.Prominence.Top != 10000 || got != 10000 {
		t.Errorf("top %d in the file, %d in listedBy; want 10000", sl.Prominence.Top, got)
	}

	// A list cached by a run that downloaded only 10,000 gives candidates that deep, and says so.
	shallow := prominence.List{Source: prominence.Source, ID: "AB12C", Date: "2026-12-06", Top: 10000,
		Ranks: map[string]int{"at-the-depth.com": 10000}}
	if err := writeJSON(p, shallow); err != nil {
		t.Fatal(err)
	}
	w.Reset()
	_, cands, _ = loadShortlist(p, servers, ov, nil, now, &w)
	if cands == nil || cands.Prominence.Top != 10000 || !strings.Contains(w.String(), "only to 10000") {
		t.Errorf("candidates %+v, warning %q", cands, w.String())
	}
}

func domains(c *feed.Candidates) []string {
	var ds []string
	for _, x := range c.Candidates {
		ds = append(ds, x.Domain)
	}
	return ds
}

// The command downloads as deep as the overlay candidates go, not only as deep as the shortlist.
func TestProminenceDefaultDepth(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/lists/date/latest" {
			fmt.Fprint(w, `{"list_id":"AB12C","available":true,"created_on":"2026-12-06T00:00:00"}`)
			return
		}
		asked = r.URL.Path
		for i := 1; i <= 100000; i++ {
			fmt.Fprintf(w, "%d,d%d.com\n", i, i)
		}
	}))
	defer srv.Close()
	out := filepath.Join(t.TempDir(), "prominence.json")
	if err := runProminence(context.Background(), []string{"-api", srv.URL, "-out", out}); err != nil {
		t.Fatal(err)
	}
	var l prominence.List
	if err := readJSON(out, &l); err != nil {
		t.Fatal(err)
	}
	if asked != "/download/AB12C/100000" || l.Top != 100000 || l.Rank("d100000.com") != 100000 {
		t.Errorf("asked %s, top %d", asked, l.Top)
	}
}

// A cached list whose rank is not an integer: the JSON error would quote the number.
func TestLoadShortlistWarningHoldsNoRanks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "prominence.json")
	if err := os.WriteFile(p, []byte(`{"source":"tranco","ranks":{"secret.com":54321.5}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var w bytes.Buffer
	sl, _, _ := loadShortlist(p, nil, &overlay.Overlay{}, nil, time.Now(), &w)
	if sl != nil || !strings.Contains(w.String(), "warning") || strings.Contains(w.String(), "54321") || strings.Contains(w.String(), "secret") {
		t.Errorf("shortlist %v, warning %q", sl != nil, w.String())
	}
}
