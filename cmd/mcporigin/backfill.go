package main

import (
	"crypto/sha256"
	"encoding/hex"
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
	_ = fs.Parse(args)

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
