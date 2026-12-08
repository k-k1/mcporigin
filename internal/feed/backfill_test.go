package feed

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registry"
)

// A day holds the versions published by then, with a later status not carried back, and nothing a
// reading would be needed for.
func TestBackfill(t *testing.T) {
	version := func(name, v, published, status, changed, url string, latest bool) registry.Version {
		e := registry.Entry{Name: name, Version: v, Status: status}
		if url != "" {
			e.Remotes = []registry.Remote{{Type: "streamable-http", URL: url}}
		}
		return registry.Version{Entry: e, PublishedAt: published, StatusChangedAt: changed, IsLatest: latest}
	}
	versions := []registry.Version{
		version("com.example/a", "1", "2026-01-01T00:00:00Z", "active", "", "https://mcp.example.com/mcp", false),
		// Its newer version has no remote: the server leaves the later days.
		version("com.example/a", "2", "2026-01-03T00:00:00Z", "active", "", "", true),
		// Deleted on the third day.
		version("com.other/b", "1", "2026-01-01T00:00:00Z", "deleted", "2026-01-03T00:00:00Z", "https://elsewhere.test/mcp", true),
	}
	day := func(d int) time.Time { return time.Date(2026, 1, d, 17, 38, 0, 0, time.UTC) }
	rows, err := Backfill(Info{SpecVersion: SpecVersion}, versions, &overlay.Overlay{}, []time.Time{day(2), day(3)})
	if err != nil {
		t.Fatal(err)
	}
	first, second := rows[0], rows[1]
	if first.Servers["active"] != 2 || *first.StatusAssumed != 1 || first.Active.Facts["H"]["pass"] != 1 || first.Active.Facts["H"]["fail"] != 1 {
		t.Errorf("first day: %+v %+v", first, first.Active.Facts["H"])
	}
	if second.Servers["active"] != 0 || second.Servers["deleted"] != 1 || *second.StatusAssumed != 0 {
		t.Errorf("second day: %+v", second)
	}
	h := NewHistory()
	for _, r := range rows {
		if h, _, err = h.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	var raw struct{ Active map[string]any }
	if err := json.Unmarshal(h.Rows[0], &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"tiers", "unconfirmedBy", "auth", "oauth", "read", "notRead"} {
		if v, ok := raw.Active[k]; !ok || v != nil {
			t.Errorf("%s is %v, not null", k, v)
		}
	}
	facts := raw.Active["facts"].(map[string]any)
	if len(facts) != 5 || facts["R"] != nil || facts["O"] != nil {
		t.Errorf("facts: %v", facts)
	}
}
