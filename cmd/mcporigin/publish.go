package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// warnBytes is where publish starts warning about any file's size.
const warnBytes = 20 << 20

func runPublish(args []string) error {
	fs := flag.NewFlagSet("publish", flag.ExitOnError)
	regPath := fs.String("registry", "data/registry.json", "registry file from sync")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	statePath := fs.String("readings", "data/readings.json", "readings file")
	schemaPath := fs.String("schema", "schema/feed.schema.json", "feed schema, published alongside the feed")
	out := fs.String("out", "public", "output directory, replaced whole")
	pageSize := fs.Int("page-size", 100, "servers per page")
	promPath := fs.String("prominence", "data/prominence.json", "prominence list from the prominence command; without it no shortlist is published")
	candPath := fs.String("candidates", "data/overlay-candidates.json", "where to write the ranked first-party domains that are not overlay organisations yet")
	declPath := fs.String("declined", "overlay/declined.json", "reviewed domains that are not an organisation, left out of the candidates")
	platPath := fs.String("platform-candidates", "data/platform-candidates.json", "where to write the domains with many publishers that are not shared platforms yet")
	commit := fs.String("commit", os.Getenv("GITHUB_SHA"), "git commit of the overlay, recorded in the feed")
	_ = fs.Parse(args)

	// An earlier run's candidates must not pass for this run's when it writes none.
	if err := os.Remove(*candPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(os.Stderr, "publish: warning: earlier overlay candidates not removed: %v\n", err)
	}

	var entries []registry.Entry
	if err := readJSON(*regPath, &entries); err != nil {
		return err
	}
	ovBytes, err := os.ReadFile(*ovPath)
	if err != nil {
		return err
	}
	ov, err := overlay.Load(*ovPath)
	if err != nil {
		return err
	}
	var rs []reading.Reading
	if err := readJSON(*statePath, &rs); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	byURL := map[string]*reading.Reading{}
	for i := range rs {
		byURL[rs[i].URL] = &rs[i]
	}
	schema, err := os.ReadFile(*schemaPath)
	if err != nil {
		return err
	}

	sum := sha256.Sum256(ovBytes)
	now := time.Now().UTC().Truncate(time.Second)
	info := feed.Info{
		SchemaVersion: feed.SchemaVersion,
		SpecVersion:   feed.SpecVersion,
		GeneratedAt:   now.Format(time.RFC3339),
		Overlay:       feed.OverlayInfo{SHA256: hex.EncodeToString(sum[:]), Commit: *commit},
		License:       feed.DataLicense,
		Source:        feed.DataSource,
	}
	servers := feed.Build(entries, ov, byURL)
	// Only the candidates use it: a file that cannot be read declines nothing.
	declined, err := overlay.LoadDeclined(*declPath, ov)
	if err != nil {
		fmt.Fprintf(os.Stderr, "publish: warning: declined candidates not applied: %v\n", err)
	}
	sl, cands := loadShortlist(*promPath, servers, ov, declined, now, os.Stderr)
	if err := feed.WriteWith(*out, servers, info, *pageSize, map[string][]byte{"schema/feed.schema.json": schema}, sl); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "publish: %d servers in %s\n", len(servers), *out)
	if sl != nil {
		fmt.Fprintf(os.Stderr, "publish: shortlist of %d servers\n", len(sl.Servers))
	}
	// For a reviewer, like the shared platform candidates below: failing to write them is a warning.
	if cands != nil {
		if err := writeJSON(*candPath, cands); err != nil {
			fmt.Fprintf(os.Stderr, "publish: warning: overlay candidates not written: %v\n", err)
		} else {
			fmt.Fprintf(os.Stderr, "publish: %d overlay candidates in %s\n", len(cands.Candidates), *candPath)
		}
	}
	// Needs no prominence list: written on every run. It is for a reviewer, not part of the
	// publication, which is already in place: failing to write it is a warning.
	plats := feed.PlatformCandidates(servers)
	if err := writeJSON(*platPath, plats); err != nil {
		fmt.Fprintf(os.Stderr, "publish: warning: shared platform candidates not written: %v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "publish: %d shared platform candidates in %s\n", len(plats), *platPath)
	}
	// Write refuses a file over the host's cap; warn well before any file gets there.
	// The publication is already in place: a failed walk is a missed warning, not a failed publish.
	if err := warnLarge(*out, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "publish: warning: could not check file sizes: %v\n", err)
	}
	return nil
}

// warnLarge reports every file under dir larger than warnBytes.
func warnLarge(dir string, w io.Writer) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > warnBytes {
			rel, _ := filepath.Rel(dir, p)
			fmt.Fprintf(w, "publish: warning: %s is %.1f MiB, over %d MiB; the host's cap is %d MiB (SPEC.md, Feed)\n",
				filepath.ToSlash(rel), float64(fi.Size())/(1<<20), warnBytes>>20, feed.MaxFileBytes>>20)
		}
		return nil
	})
}
