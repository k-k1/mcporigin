// Command mcporigin builds mcporigin's data: sync lists the Registry, read takes the unauthenticated
// readings, judge computes the facts and tiers of SPEC.md, prominence downloads the ranking the
// shortlist is selected with, publish writes the feed, history
// adds this run's aggregates to the published series, changes says what differs from the publication
// before, archive stores the run's inputs, cache seals the readings for the Actions cache, rejudge
// recomputes the series from them, site
// combines the feed with the website into the directory the host deploys, manifest lists the bytes of
// the feed in that directory, for the workflow to sign, approvals compares mcporigin's approvals in the
// Eclipse AI Registry with the publication, accounts asks GitHub which accounts to review for the overlay.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/k-k1/mcporigin/internal/registry"
)

// userAgent names the project so that an operator who sees a reading in their logs can find out
// what it was (SPEC.md, Readings).
const userAgent = "mcporigin/0 (+https://mcporigin.dev; unauthenticated metadata readings)"

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var err error
	switch os.Args[1] {
	case "snapshot":
		err = runSnapshot(ctx, os.Args[2:])
	case "sync":
		err = runSync(ctx, os.Args[2:])
	case "read":
		err = runRead(ctx, os.Args[2:])
	case "registry-dns":
		err = runRegistryDNS(ctx, os.Args[2:])
	case "judge":
		err = runJudge(os.Args[2:])
	case "prominence":
		err = runProminence(ctx, os.Args[2:])
	case "publish":
		err = runPublish(os.Args[2:])
	case "history":
		err = runHistory(ctx, os.Args[2:])
	case "changes":
		err = runChanges(ctx, os.Args[2:])
	case "backfill":
		err = runBackfill(ctx, os.Args[2:])
	case "archive":
		err = runArchive(ctx, os.Args[2:])
	case "cache":
		err = runCache(os.Args[2:])
	case "rejudge":
		err = runRejudge(ctx, os.Args[2:])
	case "site":
		err = runSite(os.Args[2:])
	case "manifest":
		err = runManifest(os.Args[2:])
	case "accounts":
		err = runAccounts(ctx, os.Args[2:])
	case "approvals":
		err = runApprovals(ctx, os.Args[2:], os.Stdout)
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mcporigin:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: mcporigin sync|snapshot|read|registry-dns|judge|prominence|publish|history|changes|backfill|archive|cache|rejudge|site|manifest|approvals|accounts [flags]")
	os.Exit(2)
}

func runSync(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	base := fs.String("registry", registry.DefaultBaseURL, "registry base URL")
	out := fs.String("out", "data/registry.json", "output file")
	_ = fs.Parse(args)

	c := &registry.Client{
		BaseURL:   *base,
		HTTP:      &http.Client{Timeout: 60 * time.Second},
		UserAgent: userAgent,
		PageDelay: 200 * time.Millisecond,
	}
	entries, err := c.ListLatest(ctx)
	if err != nil {
		return err
	}
	remotes := 0
	for _, e := range entries {
		remotes += len(e.Remotes)
	}
	fmt.Fprintf(os.Stderr, "sync: %d servers with remotes, %d remotes\n", len(entries), remotes)
	return writeJSON(*out, entries)
}

// writeJSON writes indented JSON through a temporary file, so that a failed run never leaves a
// truncated data file for the next step or for a commit.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}
