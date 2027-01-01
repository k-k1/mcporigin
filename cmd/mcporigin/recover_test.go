package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/registry"
)

// The committed rows are a valid series of marked rows, all before the first appended one.
func TestRecoveredRowsFile(t *testing.T) {
	b, err := os.ReadFile("../../history/recovered.json")
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := feed.ParseHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := feed.NewHistory().Recover(recovered); err != nil {
		t.Fatal(err)
	}
	for _, raw := range recovered.Rows {
		var r feed.HistoryRow
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		if r.GeneratedAt >= "2026-12-08T17:38:17Z" {
			t.Errorf("%s is not before the first appended row", r.GeneratedAt)
		}
	}
}

// A published series gets the rows it lacks before its own, once, and keeps its own as they are.
func TestHistoryRecovered(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	old := historyRow("2026-12-05T17:00:00Z")
	old.RunID, old.Recovered = "1", true
	h, _, err := feed.NewHistory().Append(old)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Encode()
	if err != nil {
		t.Fatal(err)
	}
	recovered := write("recovered.json", b)
	rowPath := filepath.Join(dir, "row.json")
	if err := writeJSON(rowPath, historyRow("2026-12-07T03:17:00Z")); err != nil {
		t.Fatal(err)
	}
	live := encodedHistory(t, "2026-12-06T03:17:00Z")
	url, _ := serve(t, 200, live)
	out := filepath.Join(dir, "history.json")
	if err := runHistory(context.Background(), []string{"-live", url, "-row", rowPath, "-out", out, "-recovered", recovered}); err != nil {
		t.Fatal(err)
	}
	next := readHistory(t, out)
	if len(next.Rows) != 3 {
		t.Fatalf("%d rows", len(next.Rows))
	}
	published, err := feed.ParseHistory(live)
	if err != nil {
		t.Fatal(err)
	}
	if string(next.Rows[1]) != string(published.Rows[0]) {
		t.Errorf("the published row changed: %s", next.Rows[1])
	}
	verify := func(url string, extra ...string) error {
		return runHistory(context.Background(), append([]string{"-live", url, "-verify", out}, extra...))
	}
	if err := verify(url, "-recovered", recovered); err != nil {
		t.Error(err)
	}
	if err := verify(url); err == nil {
		t.Error("rows were added before the published ones without --recovered")
	}
	// Once they are published, nothing more is added.
	b, err = os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := serve(t, 200, b)
	if err := verify(after, "-recovered", recovered); err != nil {
		t.Error(err)
	}
	// A row not marked as recovered cannot get in this way.
	unmarked := write("unmarked.json", encodedHistory(t, "2026-12-01T00:00:00Z"))
	if err := verify(url, "-recovered", unmarked); err == nil {
		t.Error("an unmarked row was accepted")
	}
}

// What is counted from the published files is what publish counted when it wrote them.
func TestRecoveredRowMatchesPublish(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	public := filepath.Join(dir, "public")
	rowPath := filepath.Join(dir, "row.json")
	publishFixture(t, data, public, rowPath)

	var want feed.HistoryRow
	if err := readJSON(rowPath, &want); err != nil {
		t.Fatal(err)
	}
	got, err := recoveredRow(public, "42")
	if err != nil {
		t.Fatal(err)
	}
	// Except what no published file says: which entries of the overlay applied.
	if want.Overlay == nil || got.Overlay != nil {
		t.Errorf("overlay: publish counted %+v, the files give %+v", want.Overlay, got.Overlay)
	}
	want.Overlay = nil
	want.RunID, want.Recovered = "42", true
	a, _ := json.Marshal(want)
	b, _ := json.Marshal(got)
	if string(a) != string(b) {
		t.Errorf("from the files %s, publish counted %s", b, a)
	}
	if _, err := recoveredRow(public, ""); err == nil {
		t.Error("a recovered row without its run")
	}
}

// publishFixture publishes more than a page of servers of every status.
func publishFixture(t *testing.T, data, public, rowPath string) {
	t.Helper()
	var entries []registry.Entry
	for i := range 105 { // a page holds 100
		status := []string{"active", "active", "deprecated", "deleted"}[i%4]
		entries = append(entries, registry.Entry{Name: fmt.Sprintf("com.example%d/a", i), Version: "1", Status: status,
			Remotes: []registry.Remote{{Type: "streamable-http", URL: fmt.Sprintf("https://mcp.example%d.com/mcp", i)}}})
	}
	reg := filepath.Join(data, "registry.json")
	if err := writeJSON(reg, entries); err != nil {
		t.Fatal(err)
	}
	if err := runPublish([]string{
		"-registry", reg, "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
		"-readings", filepath.Join(data, "none.json"), "-prominence", filepath.Join(data, "none.json"),
		"-out", public, "-candidates", filepath.Join(data, "overlay-candidates.json"),
		"-platform-candidates", filepath.Join(data, "platform-candidates.json"), "-history-row", rowPath,
		"-namespace-review", filepath.Join(data, "namespace-review.json"), "-github-accounts", filepath.Join(data, "github-accounts.json"),
	}); err != nil {
		t.Fatal(err)
	}
}

// The committed backfill is a valid series of backfilled days, all before the first appended row.
func TestBackfillFile(t *testing.T) {
	read := func(path string) *feed.History {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		h, err := feed.ParseHistory(b)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	var row feed.HistoryRow
	for _, raw := range read("../../history/backfill.json").Rows {
		row = feed.HistoryRow{}
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		if row.Source != feed.HistorySourceBackfill || row.GeneratedAt >= "2026-12-08T17:38:17Z" || row.Active.Tiers != nil {
			t.Fatalf("not a backfilled day before the first appended row: %s", raw)
		}
	}
}
