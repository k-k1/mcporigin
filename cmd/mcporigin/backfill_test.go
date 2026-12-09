package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/archive"
	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/registry"
)

// The committed backfill is the fallback of a run that cannot rebuild it from the snapshot: it
// has to be a series of backfilled rows. That it is current is for `backfill --check`, which needs
// the snapshot.
func TestCommittedBackfillIsASeries(t *testing.T) {
	b, err := os.ReadFile("../../history/backfill.json")
	if err != nil {
		t.Fatal(err)
	}
	h, err := feed.ParseHistory(b)
	if err != nil || len(h.Rows) == 0 {
		t.Fatalf("%d rows, %v", len(h.Rows), err)
	}
	for i, raw := range h.Rows {
		var row feed.HistoryRow
		if err := json.Unmarshal(raw, &row); err != nil || row.Source != feed.HistorySourceBackfill || row.SpecVersion == "" || row.OverlaySHA256 == "" {
			t.Fatalf("row %d: %+v, %v", i, row, err)
		}
	}
}

// snapshotFile writes a snapshot of a few versions, as `snapshot capture` does, and returns its path.
func snapshotFile(t *testing.T, mutate func(*archive.Snapshot)) string {
	t.Helper()
	v := func(name, ver, at string, remotes ...string) registry.Version {
		out := registry.Version{Entry: registry.Entry{Name: name, Version: ver, Status: "active"}, PublishedAt: at}
		for _, u := range remotes {
			out.Remotes = append(out.Remotes, registry.Remote{Type: "streamable-http", URL: u})
		}
		return out
	}
	a2 := v("com.example/a", "2", "2026-12-03T10:00:00Z", "https://a.example.com/mcp?token=SNAPSECRET")
	a2.IsLatest = true
	versions := []registry.Version{
		v("com.example/a", "1", "2026-12-01T10:00:00Z", "https://a.example.com/mcp"), a2,
		v("com.example/b", "1", "2026-12-02T10:00:00Z", "https://b.example.com/mcp"),
		v("com.example/none", "1", "2026-12-02T12:00:00Z"),
	}
	at, _ := time.Parse(time.RFC3339, "2026-12-09T08:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-12-05T00:00:00Z")
	snap, _, err := archive.NewSnapshot(versions, "https://registry.example", at, end)
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(snap)
	}
	b, err := archive.Encode(snap)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "snapshot.json.gz")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func noEnv(string) string { return "" }

func TestBackfillFromASnapshotAndTheSemanticCheck(t *testing.T) {
	ctx := context.Background()
	snap := snapshotFile(t, nil)
	out := filepath.Join(t.TempDir(), "backfill.json")
	var said bytes.Buffer
	if err := backfillRun(ctx, noEnv, &said, []string{"--snapshot", snap, "--overlay", overlayFile, "--commit", "abc", "--out", out}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	h, err := feed.ParseHistory(b)
	// 2026-12-01 17:38, 02, 03, 04: the cutoff is the 5th, 00:00.
	if err != nil || len(h.Rows) != 4 {
		t.Fatalf("%d rows, %v", len(h.Rows), err)
	}
	var last feed.HistoryRow
	if err := json.Unmarshal(h.Rows[3], &last); err != nil {
		t.Fatal(err)
	}
	if last.GeneratedAt != "2026-12-04T17:38:00Z" || last.OverlayCommit != "abc" || last.Servers["active"] != 2 || last.Remotes["active"] != 2 {
		t.Errorf("last row %+v", last)
	}
	// Again: the same bytes.
	again := filepath.Join(t.TempDir(), "again.json")
	if err := backfillRun(ctx, noEnv, &said, []string{"--snapshot", snap, "--overlay", overlayFile, "--commit", "abc", "--out", again}); err != nil {
		t.Fatal(err)
	}
	if b2, _ := os.ReadFile(again); !bytes.Equal(b, b2) {
		t.Error("two rebuilds differ")
	}

	check := func(args ...string) error {
		return backfillRun(ctx, noEnv, &said, append([]string{"--check", "--snapshot", snap, "--out", out}, args...))
	}
	if err := check("--overlay", overlayFile); err != nil {
		t.Errorf("current: %v", err)
	}
	// Only the whitespace of the overlay changes: the bytes, so the hash, differ, the rows do not.
	raw, err := os.ReadFile(overlayFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	spaced, _ := json.MarshalIndent(doc, "    ", "      ")
	ov := filepath.Join(t.TempDir(), "organisations.json")
	if err := os.WriteFile(ov, spaced, 0o644); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(raw, spaced) {
		t.Fatal("the overlay did not change")
	}
	if err := check("--overlay", ov, "--commit", "other"); err != nil {
		t.Errorf("a whitespace edit of the overlay failed the check: %v", err)
	}
	// Another rule's result, another day, or another count does.
	for name, edit := range map[string]func(string) string{
		"specVersion": func(s string) string {
			return strings.Replace(s, `"specVersion":"`+feed.SpecVersion+`"`, `"specVersion":"0.1-draft"`, 1)
		},
		"count": func(s string) string { return strings.Replace(s, `"servers":{"active":2`, `"servers":{"active":3`, 1) },
		"rows":  func(s string) string { i := strings.LastIndex(s, "\n{"); return s[:i-1] + "\n]}\n" },
	} {
		edited := edit(string(b))
		if edited == string(b) {
			t.Fatalf("%s: nothing to edit", name)
		}
		p := filepath.Join(t.TempDir(), "edited.json")
		if err := os.WriteFile(p, []byte(edited), 0o644); err != nil {
			t.Fatal(err)
		}
		err := backfillRun(ctx, noEnv, &said, []string{"--check", "--snapshot", snap, "--overlay", overlayFile, "--out", p})
		if err == nil || !strings.Contains(err.Error(), "make it again") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBackfillNeedsExactlyOneSnapshotSource(t *testing.T) {
	ctx := context.Background()
	snap := snapshotFile(t, nil)
	out := filepath.Join(t.TempDir(), "backfill.json")
	for _, args := range [][]string{
		{"--overlay", overlayFile, "--out", out},
		{"--snapshot", snap, "--archive", "--overlay", overlayFile, "--out", out},
		{"--archive", "--overlay", overlayFile, "--out", out}, // no key, no credentials
	} {
		if err := backfillRun(ctx, noEnv, new(bytes.Buffer), args); err == nil {
			t.Errorf("%v made a backfill", args)
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("a failed rebuild left a file")
	}
}
