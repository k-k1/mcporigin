package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
)

// publication writes a feed of the named servers, one unread remote each, as publish does.
func publication(t *testing.T, at string, names ...string) string {
	t.Helper()
	var servers []feed.Server
	for _, n := range names {
		servers = append(servers, feed.Server{
			Server: feed.ServerJSON{Name: n, Version: "1", Remotes: []feed.RemoteJSON{}},
			Meta: feed.ServerMeta{
				Official: feed.Official{Status: "active"},
				Origin: feed.Origin{Name: n, Version: "1", Remotes: []feed.RemoteOrigin{
					{URL: "https://a.example/mcp", Tier: "unconfirmed", UnconfirmedBy: "not-read"},
				}},
			},
		})
	}
	dir := filepath.Join(t.TempDir(), "public")
	info := feed.Info{SchemaVersion: feed.SchemaVersion, SpecVersion: feed.SpecVersion, GeneratedAt: at,
		Overlay: feed.OverlayInfo{SHA256: strings.Repeat("ab", 32)}, License: feed.DataLicense, Source: feed.DataSource}
	if err := feed.Write(dir, servers, info, 100, nil); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestChangesCommand(t *testing.T) {
	old := historyRetryWait
	historyRetryWait = 0
	t.Cleanup(func() { historyRetryWait = old })

	// run publishes dir against a live site that serves live, with broken answering for some paths,
	// and returns the two files it wrote.
	run := func(t *testing.T, dir, live string, broken map[string]int) (feed.Changes, *feed.Atom) {
		t.Helper()
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if status := broken[r.URL.Path]; status != 0 {
				w.WriteHeader(status)
				return
			}
			if live == "" {
				http.NotFound(w, r)
				return
			}
			http.FileServer(http.Dir(live)).ServeHTTP(w, r)
		}))
		defer s.Close()
		if err := runChanges(context.Background(), []string{"-public", dir, "-live", s.URL}); err != nil {
			t.Fatal(err)
		}
		var c feed.Changes
		b, err := os.ReadFile(filepath.Join(dir, "v0", "changes.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		b, err = os.ReadFile(filepath.Join(dir, "v0", "changes.atom"))
		if err != nil {
			t.Fatal(err)
		}
		a, err := feed.ParseAtom(b, siteOrigin)
		if err != nil {
			t.Fatal(err)
		}
		return c, a
	}

	// The first publication with the files: there is none before.
	first := publication(t, "2026-12-08T03:00:00Z", "com.a/x", "com.b/x")
	c, a := run(t, first, "", nil)
	if c.Info.Compared || c.Info.NotComparedReason != feed.NoPreviousPublication || len(c.Changes) != 0 || c.Summary != nil || len(a.Entries) != 1 {
		t.Errorf("nothing published: %+v, %d entries", c, len(a.Entries))
	}

	second := publication(t, "2026-12-09T03:00:00Z", "com.a/x", "com.c/x")
	c, a = run(t, second, first, nil)
	if !c.Info.Compared || c.Info.Previous.GeneratedAt != "2026-12-08T03:00:00Z" || len(c.Changes) != 2 ||
		c.Changes[0].Change != "removed" || c.Changes[1].Change != "added" {
		t.Errorf("the second: %+v", c)
	}
	if len(a.Entries) != 2 || a.Entries[0].Updated != "2026-12-09T03:00:00Z" {
		t.Errorf("the feed is not carried on: %+v", a.Entries)
	}

	// A publication before that cannot be read whole is never taken for an empty one.
	for name, broken := range map[string]map[string]int{
		"origin.json fails":   {"/v0/origin.json": 500},
		"a part is missing":   {"/v0/catalog/0.json": 404},
		"a part is forbidden": {"/v0/catalog/0.json": 403},
		"origin.json moved":   {"/v0/origin.json": 302},
	} {
		c, a = run(t, publication(t, "2026-12-10T03:00:00Z", "com.a/x"), second, broken)
		if c.Info.Compared || c.Info.NotComparedReason != feed.PreviousUnreadable || len(c.Changes) != 0 || c.Summary != nil {
			t.Errorf("%s: %+v", name, c)
		}
		if len(a.Entries) != 3 {
			t.Errorf("%s: %d entries, want the two published and this one", name, len(a.Entries))
		}
	}
	c, _ = run(t, publication(t, "2026-12-10T03:00:00Z", "com.a/x"), publication(t, "2026-12-09T03:00:00Z"), nil)
	if c.Info.Compared || len(c.Changes) != 0 {
		t.Errorf("an empty publication before: %+v", c)
	}

	// A feed that cannot be read starts again; the comparison does not depend on it.
	for _, status := range []int{404, 500} {
		c, a = run(t, publication(t, "2026-12-10T03:00:00Z", "com.a/x"), second, map[string]int{"/v0/changes.atom": status})
		if !c.Info.Compared || len(a.Entries) != 1 {
			t.Errorf("feed %d: %+v, %d entries", status, c.Info, len(a.Entries))
		}
	}

	// A feed of another publication than the one compared with (a cache, a deploy in between) is not
	// carried on.
	stale := publication(t, "2026-12-09T03:00:00Z", "com.a/x")
	b, err := os.ReadFile(filepath.Join(first, "v0", "changes.atom"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "v0", "changes.atom"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	c, a = run(t, publication(t, "2026-12-10T03:00:00Z", "com.a/x"), stale, nil)
	if !c.Info.Compared || len(a.Entries) != 1 {
		t.Errorf("a feed of another publication: %+v, %d entries", c.Info, len(a.Entries))
	}
}

// A host that does not answer costs the comparison, within one budget for all the reads.
func TestChangesCommandGivesUpOnAHostThatDoesNotAnswer(t *testing.T) {
	oldBudget, oldWait := changesBudget, historyRetryWait
	changesBudget, historyRetryWait = 200*time.Millisecond, 0
	t.Cleanup(func() { changesBudget, historyRetryWait = oldBudget, oldWait })
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer s.Close()
	dir, out := publication(t, "2026-12-10T03:00:00Z", "com.a/x"), t.TempDir()
	start := time.Now()
	if err := runChanges(context.Background(), []string{"-public", dir, "-live", s.URL, "-out", out}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %s", d)
	}
	b, err := os.ReadFile(filepath.Join(out, "v0", "changes.json"))
	if err != nil || !strings.Contains(string(b), `"notComparedReason":"previous-unreadable"`) {
		t.Errorf("%v: %s", err, b)
	}
	if _, err := os.Stat(filepath.Join(dir, "v0", "changes.json")); !os.IsNotExist(err) {
		t.Error("written into the publication, not --out")
	}
}
