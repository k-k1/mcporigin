package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registry"
)

// backfillTimeOfDay is the time of day of a backfilled row, that of the first appended one.
const backfillTimeOfDay = 17*time.Hour + 38*time.Minute

// runBackfill writes a series of one row a day from the first version in the Registry up to --before
// (SPEC.md, History: backfill). It is run by hand, and what it writes is committed.
func runBackfill(args []string) error {
	fs := flag.NewFlagSet("backfill", flag.ExitOnError)
	versionsPath := fs.String("versions", "data/versions.json", "every version, from the versions command")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	commit := fs.String("commit", "", "git commit of the overlay")
	before := fs.String("before", "", "rows are made for times before this one (RFC 3339)")
	out := fs.String("out", "history/backfill.json", "output file")
	check := fs.Bool("check", false, "only check that --out was made by today's rules and overlay, and exit 1 if not")
	_ = fs.Parse(args)

	if *check {
		return checkBackfill(*out, *ovPath)
	}

	end, err := time.Parse(time.RFC3339, *before)
	if err != nil {
		return fmt.Errorf("backfill: --before: %w", err)
	}
	var versions []registry.Version
	if err := readJSON(*versionsPath, &versions); err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	first := end
	for _, v := range versions {
		t, err := time.Parse(time.RFC3339, v.PublishedAt)
		if err != nil {
			return fmt.Errorf("backfill: %s %s: publishedAt: %w", v.Name, v.Version, err)
		}
		if t.Before(first) {
			first = t
		}
	}
	var times []time.Time
	for t := first.UTC().Truncate(24 * time.Hour).Add(backfillTimeOfDay); t.Before(end); t = t.Add(24 * time.Hour) {
		if !t.Before(first) {
			times = append(times, t)
		}
	}
	b, err := os.ReadFile(*ovPath)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	ov, err := overlay.Load(*ovPath)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	sum := sha256.Sum256(b)
	info := feed.Info{SpecVersion: feed.SpecVersion, Overlay: feed.OverlayInfo{SHA256: hex.EncodeToString(sum[:]), Commit: *commit}}
	rows, err := feed.Backfill(info, versions, ov, times)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	h := feed.NewHistory()
	for _, row := range rows {
		if h, _, err = h.Append(row); err != nil {
			return fmt.Errorf("backfill: %w", err)
		}
	}
	encoded, err := h.Encode()
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	fmt.Fprintf(os.Stderr, "backfill: %d rows, %d bytes\n", len(h.Rows), len(encoded))
	return writeFile(*out, encoded)
}

// checkBackfill fails when the series in path was not made by this program's specVersion and the
// overlay in ovPath: the committed backfill is published as it is (SPEC.md, History: backfill), so
// a change of rules has to come with it made again.
func checkBackfill(path, ovPath string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	h, err := feed.ParseHistory(b)
	if err != nil {
		return fmt.Errorf("backfill: %s: %w", path, err)
	}
	ob, err := os.ReadFile(ovPath)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	sum := sha256.Sum256(ob)
	want := hex.EncodeToString(sum[:])
	if len(h.Rows) == 0 {
		return fmt.Errorf("backfill: %s has no row", path)
	}
	for i, raw := range h.Rows {
		var row feed.HistoryRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("backfill: row %d: %w", i, err)
		}
		if row.SpecVersion != feed.SpecVersion || row.OverlaySHA256 != want {
			return fmt.Errorf("backfill: row %d (%s) is of spec %s and overlay %.12s, the rules are spec %s and overlay %.12s: make %s again (README, History)",
				i, row.GeneratedAt, row.SpecVersion, row.OverlaySHA256, feed.SpecVersion, want, path)
		}
	}
	return nil
}
