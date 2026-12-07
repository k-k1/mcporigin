package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
