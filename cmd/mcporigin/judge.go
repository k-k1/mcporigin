package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

type originEntry struct {
	Name    string         `json:"name"`
	Version string         `json:"version"`
	Status  string         `json:"status"`
	Remotes []judge.Result `json:"remotes"`
}

type summary struct {
	Servers int            `json:"servers"`
	Remotes int            `json:"remotes"`
	Read    int            `json:"read"`
	Tiers   map[string]int `json:"tiers"`
	// Auth counts the authentication kind of every read remote.
	Auth map[string]int `json:"auth"`
	// Reasons counts the first reason of each non-first-party remote, to calibrate the facts
	// (SPEC.md: L thresholds are to be calibrated on the full Registry).
	Reasons map[string]int `json:"reasons"`
	// Unconfirmed counts the unconfirmed remotes by why (SPEC.md, Tiers).
	Unconfirmed map[string]int `json:"unconfirmed"`
	// Organisations lists every remote judged first-party relative to an overlay organisation.
	Organisations map[string][]string `json:"organisations"`
}

func runJudge(args []string) error {
	fs := flag.NewFlagSet("judge", flag.ExitOnError)
	regPath := fs.String("registry", "data/registry.json", "registry file from sync")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	statePath := fs.String("readings", "data/readings.json", "readings file")
	out := fs.String("out", "data/origin.json", "per-server results")
	sumPath := fs.String("summary", "data/summary.json", "counts")
	_ = fs.Parse(args)

	var entries []registry.Entry
	if err := readJSON(*regPath, &entries); err != nil {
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

	sum := summary{Tiers: map[string]int{}, Auth: map[string]int{}, Reasons: map[string]int{}, Unconfirmed: map[string]int{}, Organisations: map[string][]string{}}
	var res []originEntry
	read := judge.ReadURLs(entries)
	for _, e := range entries {
		oe := originEntry{Name: e.Name, Version: e.Version, Status: e.Status}
		for _, rem := range e.Remotes {
			if rem.Type != "streamable-http" {
				continue
			}
			r := judge.Judge(e, rem, ov, byURL[rem.URL], read)
			oe.Remotes = append(oe.Remotes, r)
			sum.Remotes++
			if r.ReadAt != "" {
				sum.Read++
				sum.Auth[r.Auth.Kind]++
			}
			sum.Tiers[r.Tier]++
			if r.UnconfirmedBy != "" {
				sum.Unconfirmed[r.UnconfirmedBy]++
			}
			if r.Tier == judge.TierFirstParty && r.Facts.O.Result == judge.Pass {
				sum.Organisations[r.RelativeTo] = append(sum.Organisations[r.RelativeTo], e.Name+" "+feed.RedactURL(rem.URL))
			}
			if len(r.Reasons) > 0 {
				sum.Reasons[r.Tier+": "+reasonKind(r.Reasons[0])]++
			}
		}
		if len(oe.Remotes) > 0 {
			res = append(res, oe)
			sum.Servers++
		}
	}
	for _, v := range sum.Organisations {
		sort.Strings(v)
	}
	fmt.Fprintf(os.Stderr, "judge: %d servers, %d remotes, %d read; tiers %v\n", sum.Servers, sum.Remotes, sum.Read, sum.Tiers)
	if err := writeJSON(*out, res); err != nil {
		return err
	}
	return writeJSON(*sumPath, sum)
}

// reasonKind strips the specifics from a reason so that the counts group by kind.
func reasonKind(s string) string {
	for i, c := range s {
		if c == ':' {
			return s[:i]
		}
	}
	return s
}
