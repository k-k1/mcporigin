package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"time"

	"github.com/k-k1/mcporigin/internal/archive"
	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
)

// backfillTimeOfDay is the time of day of a backfilled row, that of the first appended one.
const backfillTimeOfDay = 17*time.Hour + 38*time.Minute

// runBackfill writes the series of one row a day from the first version in the Registry up to the
// cutoff of the versions snapshot it is made from (SPEC.md, History: backfill). The snapshot is a
// local file from `snapshot capture`, or the one in the raw archive.
func runBackfill(ctx context.Context, args []string) error {
	return backfillRun(ctx, os.Getenv, os.Stderr, args)
}

func backfillRun(ctx context.Context, getenv func(string) string, w io.Writer, args []string) error {
	fs := flag.NewFlagSet("backfill", flag.ExitOnError)
	file := fs.String("snapshot", "", "a snapshot file from `snapshot capture` (or a sealed one, with the raw key)")
	fromArchive := fs.Bool("archive", false, "the current snapshot of the raw archive (needs the raw key and the raw bucket's credentials)")
	dir := fs.String("archive-dir", "", "the current snapshot of a directory standing in for the raw bucket")
	anyCutoff := fs.Bool("any-cutoff", false, "with --archive-dir: accept a snapshot whose cutoff is not the backfill's")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	commit := fs.String("commit", "", "git commit of the overlay")
	out := fs.String("out", "history/backfill.json", "output file; with --check, the file that is compared")
	check := fs.Bool("check", false, "only check that --out is what the snapshot makes under today's rules, and exit 1 if not")
	_ = fs.Parse(args)

	if *anyCutoff && *dir == "" {
		return errors.New("backfill: --any-cutoff is for --archive-dir only")
	}
	snap, e, err := loadSnapshot(ctx, getenv, *file, *fromArchive, *dir)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	if *file == "" {
		if err := checkCutoff(snap.Cutoff, *anyCutoff); err != nil {
			return fmt.Errorf("backfill: %w", err)
		}
	}
	fmt.Fprintf(w, "backfill: snapshot %s\n", e)
	encoded, rows, err := makeBackfill(snap, *ovPath, *commit)
	if err != nil {
		return fmt.Errorf("backfill: %w", err)
	}
	if *check {
		b, err := os.ReadFile(*out)
		if err != nil {
			return fmt.Errorf("backfill: %w", err)
		}
		if err := sameBackfill(b, encoded); err != nil {
			return fmt.Errorf("backfill: %s is not what the snapshot makes under today's rules: %w; make it again (README, History)", *out, err)
		}
		fmt.Fprintf(w, "backfill: %s is current (%d rows)\n", *out, rows)
		return nil
	}
	fmt.Fprintf(w, "backfill: %d rows, %d bytes\n", rows, len(encoded))
	return writeFile(*out, encoded)
}

// loadSnapshot reads the snapshot from exactly one place. The entry says which: only what the
// archive lists has a path in it.
func loadSnapshot(ctx context.Context, getenv func(string) string, file string, fromArchive bool, dir string) (*archive.Snapshot, archive.SnapshotEntry, error) {
	n := 0
	for _, set := range []bool{file != "", fromArchive, dir != ""} {
		if set {
			n++
		}
	}
	if n != 1 {
		return nil, archive.SnapshotEntry{}, errors.New("give exactly one of --snapshot, --archive and --archive-dir")
	}
	if file != "" {
		key, err := rawKey(getenv)
		if err != nil {
			return nil, archive.SnapshotEntry{}, err
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, archive.SnapshotEntry{}, err
		}
		snap, err := archive.OpenSnapshot(key, b)
		if err != nil {
			return nil, archive.SnapshotEntry{}, fmt.Errorf("%s: %w", file, err)
		}
		e, err := snap.Entry(b)
		return snap, e, err
	}
	store, key, err := rawArchive(getenv, dir)
	if err != nil {
		return nil, archive.SnapshotEntry{}, err
	}
	return archive.CurrentSnapshot(ctx, store, key)
}

// makeBackfill judges the snapshot's versions of every day from the first one up to its cutoff and
// returns the series as it is published, and its rows.
func makeBackfill(snap *archive.Snapshot, ovPath, commit string) ([]byte, int, error) {
	end, err := time.Parse(time.RFC3339, snap.Cutoff)
	if err != nil {
		return nil, 0, err
	}
	first := end
	for _, v := range snap.Versions {
		t, err := time.Parse(time.RFC3339, v.PublishedAt)
		if err != nil {
			return nil, 0, errors.New("a version's publishedAt is not a date and time")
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
	b, err := os.ReadFile(ovPath)
	if err != nil {
		return nil, 0, err
	}
	ov, err := overlay.Load(ovPath)
	if err != nil {
		return nil, 0, err
	}
	sum := sha256.Sum256(b)
	info := feed.Info{SpecVersion: feed.SpecVersion, Overlay: feed.OverlayInfo{SHA256: hex.EncodeToString(sum[:]), Commit: commit}}
	rows, err := feed.Backfill(info, snap.Versions, ov, times)
	if err != nil {
		return nil, 0, err
	}
	if len(rows) == 0 {
		return nil, 0, errors.New("the snapshot makes no row")
	}
	h := feed.NewHistory()
	for _, row := range rows {
		if h, _, err = h.Append(row); err != nil {
			return nil, 0, err
		}
	}
	encoded, err := h.Encode()
	return encoded, len(h.Rows), err
}

// sameBackfill compares two series by what their rows say, not by their bytes: the overlay's hash
// and commit are left out, since they name a file and a commit, so that an edit of the overlay's
// whitespace, or of what no domain of the snapshot reaches, does not count. Another count, another
// day or another specVersion does.
func sameBackfill(have, want []byte) error {
	hh, err := feed.ParseHistory(have)
	if err != nil {
		return err
	}
	wh, err := feed.ParseHistory(want)
	if err != nil {
		return err
	}
	if len(hh.Rows) != len(wh.Rows) {
		return fmt.Errorf("%d rows, not %d", len(hh.Rows), len(wh.Rows))
	}
	for i := range hh.Rows {
		var a, b map[string]any
		if err := json.Unmarshal(hh.Rows[i], &a); err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		if err := json.Unmarshal(wh.Rows[i], &b); err != nil {
			return fmt.Errorf("row %d: %w", i, err)
		}
		for _, m := range []map[string]any{a, b} {
			delete(m, "overlaySha256")
			delete(m, "overlayCommit")
		}
		if !reflect.DeepEqual(a, b) {
			return fmt.Errorf("row %d (%v) differs (specVersion %v, want %v)", i, a["generatedAt"], a["specVersion"], b["specVersion"])
		}
	}
	return nil
}
