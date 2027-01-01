package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
	"github.com/k-k1/mcporigin/internal/prominence"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
	"github.com/k-k1/mcporigin/internal/registrydns"
)

// warnBytes is where publish starts warning about any file's size.
const warnBytes = 20 << 20

func runPublish(args []string) error {
	fs := flag.NewFlagSet("publish", flag.ExitOnError)
	regPath := fs.String("registry", "data/registry.json", "registry file from sync")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	statePath := fs.String("readings", "data/readings.json", "readings file")
	dnsPath := fs.String("registry-dns", registryDNSFile, "Registry DNS publishing key observations")
	schemaPath := fs.String("schema", "schema/feed.schema.json", "feed schema, published alongside the feed")
	out := fs.String("out", "public", "output directory, replaced whole")
	pageSize := fs.Int("page-size", 100, "servers per page")
	promPath := fs.String("prominence", "data/prominence.json", "prominence list from the prominence command; without it no shortlist is published")
	candPath := fs.String("candidates", "data/overlay-candidates.json", "where to write the ranked first-party domains that are not overlay organisations yet")
	declPath := fs.String("declined", "overlay/declined.json", "reviewed domains and GitHub accounts that are not an organisation's, left out of the candidates")
	accPath := fs.String("github-accounts", "data/github-accounts.json", "where to write the GitHub accounts on ranked domains that the overlay does not list, for the accounts command")
	platPath := fs.String("platform-candidates", "data/platform-candidates.json", "where to write the domains with many publishers that are not shared platforms yet")
	nsPath := fs.String("namespace-review", "data/namespace-review.json", "where to write the namespaces with many servers, for review")
	rowPath := fs.String("history-row", "data/history-row.json", "where to write this publication's aggregates, which history appends to the series")
	runID := fs.String("run-id", os.Getenv("GITHUB_RUN_ID"), "the workflow run, recorded in the history row")
	commit := fs.String("commit", os.Getenv("GITHUB_SHA"), "git commit of the overlay, recorded in the feed")
	_ = fs.Parse(args)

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
	var dnsCounts *registrydns.Counts
	if *dnsPath != "" {
		var observations registrydns.Observations
		if err := readJSON(*dnsPath, &observations); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(os.Stderr, "publish: warning: Registry DNS observations not applied: %v\n", err)
			}
		} else if observations != nil {
			domains := registrydns.Domains(entries)
			counts := observations.Count(domains, now)
			dnsCounts = &counts
			for i := range servers {
				s := &servers[i]
				if s.Meta.Official.Status != "active" {
					continue
				}
				domain := registrydns.Domain(s.Server.Name)
				if r := observations[domain]; domain != "" && r.Result == registrydns.Published && r.Fresh(now) {
					s.Meta.Origin.RegistryDNSKey = &feed.RegistryDNSKey{Domain: domain, CheckedAt: r.CheckedAt.Format(time.RFC3339)}
				}
			}
		}
	}
	// Only the candidates use it: a file that cannot be read declines nothing.
	declined, err := overlay.LoadDeclined(*declPath, ov)
	if err != nil {
		fmt.Fprintf(os.Stderr, "publish: warning: declined candidates not applied: %v\n", err)
	}
	sl, cands, accounts := loadShortlist(*promPath, servers, ov, declined, now, os.Stderr)
	if err := feed.WriteWith(*out, servers, info, *pageSize, map[string][]byte{"schema/feed.schema.json": schema}, sl); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "publish: %d servers in %s\n", len(servers), *out)
	if sl != nil {
		fmt.Fprintf(os.Stderr, "publish: shortlist of %d servers\n", len(sl.Servers))
	}
	// Not a warning: a run whose row is missing must not look like a complete one.
	row := feed.Summarize(info, servers, sl)
	row.RunID = *runID
	row.RegistryDNS = dnsCounts
	row.Overlay = feed.CountOverlay(ov, servers)
	if err := writeJSON(*rowPath, row); err != nil {
		return fmt.Errorf("history row: %w", err)
	}
	// For a reviewer, like the shared platform candidates below: failing to write them is a warning.
	written := false
	if cands != nil {
		if err := writeJSON(*candPath, cands); err != nil {
			fmt.Fprintf(os.Stderr, "publish: warning: overlay candidates not written: %v\n", err)
		} else {
			written = true
			fmt.Fprintf(os.Stderr, "publish: %d overlay candidates in %s\n", len(cands.Candidates), *candPath)
		}
	}
	if !written {
		if err := removeEarlier(*candPath, func(c feed.Candidates) bool {
			return c.Prominence.Source == prominence.Source && c.Candidates != nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "publish: warning: earlier overlay candidates not removed: %v\n", err)
		}
	}
	// What the accounts command asks GitHub about, on the same terms.
	written = false
	if accounts != nil {
		if err := writeJSON(*accPath, accounts); err != nil {
			fmt.Fprintf(os.Stderr, "publish: warning: GitHub accounts not written: %v\n", err)
		} else {
			written = true
			fmt.Fprintf(os.Stderr, "publish: %d GitHub accounts to ask about in %s\n", len(accounts.Accounts), *accPath)
		}
	}
	if !written {
		if err := removeEarlier(*accPath, func(c feed.AccountCandidates) bool {
			return c.Prominence.Source == prominence.Source && c.Accounts != nil
		}); err != nil {
			fmt.Fprintf(os.Stderr, "publish: warning: earlier GitHub accounts not removed: %v\n", err)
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
	// For a reviewer too, on the same terms.
	reviews := feed.NamespaceReviews(servers, ov)
	if err := writeJSON(*nsPath, reviews); err != nil {
		fmt.Fprintf(os.Stderr, "publish: warning: namespace review not written: %v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "publish: %d namespaces to review in %s\n", len(reviews), *nsPath)
	}
	// Write refuses a file over the host's cap; warn well before any file gets there.
	// The publication is already in place: a failed walk is a missed warning, not a failed publish.
	if err := warnLarge(*out, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "publish: warning: could not check file sizes: %v\n", err)
	}
	return nil
}

// removeEarlier removes an earlier run's candidates, which must not pass for this run's. The path
// comes from a flag, so only a file that reads as a T and that is accepts is removed: whatever else
// is there, an input named by mistake for one, is left alone.
func removeEarlier[T any](path string, is func(T) bool) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) || err == nil && !fi.Mode().IsRegular() {
		return nil
	}
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var c T
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&c) != nil || !is(c) {
		return nil
	}
	return os.Remove(path)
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
