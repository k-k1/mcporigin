package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// Refresh classes. A reading only matters where it can change a tier: an organisation's server
// (first-party via O) and a candidate first-party server (N and H pass, not on a platform account) need R; anything else can
// only move to warning, which is worth knowing but not daily.
type class int

const (
	classOrg class = iota
	classCandidate
	classOther
)

var refreshAfter = map[class]time.Duration{
	classOrg:       24 * time.Hour,
	classCandidate: 7 * 24 * time.Hour,
	classOther:     30 * 24 * time.Hour,
}

type due struct {
	url, host string
	cls       class
	lastAt    string
}

func runRead(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("read", flag.ExitOnError)
	regPath := fs.String("registry", "data/registry.json", "registry file from sync")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	statePath := fs.String("readings", "data/readings.json", "readings file, read and rewritten")
	max := fs.Int("max", 12000, "most remotes to read in this run")
	perHost := fs.Int("per-host", 20, "most remotes of one host to read in this run")
	workers := fs.Int("workers", 32, "readings in flight at once (one per host at a time)")
	budget := fs.Duration("budget", 25*time.Minute, "stop starting new readings after this long")
	timeout := fs.Duration("timeout", 10*time.Second, "timeout of each request")
	dryRun := fs.Bool("dry-run", false, "print the first due remotes and their class, read nothing")
	_ = fs.Parse(args)

	var entries []registry.Entry
	if err := readJSON(*regPath, &entries); err != nil {
		return err
	}
	ov, err := overlay.Load(*ovPath)
	if err != nil {
		return err
	}
	state := map[string]reading.Reading{}
	var prev []reading.Reading
	if err := readJSON(*statePath, &prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, r := range prev {
		state[r.URL] = r
	}

	now := time.Now()
	queue := schedule(entries, ov, state, now)
	fmt.Fprintf(os.Stderr, "read: %d remotes due\n", len(queue))
	if *dryRun {
		counts := map[class]int{}
		for _, d := range queue {
			counts[d.cls]++
		}
		fmt.Fprintf(os.Stderr, "read: due by class (org, candidate, other): %d %d %d\n", counts[classOrg], counts[classCandidate], counts[classOther])
		for i, d := range queue {
			if i == *max {
				break
			}
			fmt.Printf("%d %s\n", d.cls, d.url)
		}
		return nil
	}

	hosts, byHost, picked := pick(queue, *max, *perHost)

	rd := reading.NewReader(userAgent, *timeout)
	deadline := now.Add(*budget)
	var mu sync.Mutex
	var wg sync.WaitGroup
	hostCh := make(chan string)
	done := 0
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each worker owns a host's whole list, so one host never sees two readings at once.
			for h := range hostCh {
				for i, d := range byHost[h] {
					if ctx.Err() != nil || time.Now().After(deadline) {
						break
					}
					if i > 0 {
						time.Sleep(time.Second)
					}
					r := rd.Read(ctx, d.url, time.Now())
					mu.Lock()
					state[d.url] = r
					done++
					mu.Unlock()
				}
			}
		}()
	}
	for _, h := range hosts {
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		hostCh <- h
	}
	close(hostCh)
	wg.Wait()
	fmt.Fprintf(os.Stderr, "read: %d readings taken (%d picked) in %s\n", done, picked, time.Since(now).Round(time.Second))

	// Keep only readings of remotes still in the registry, so that the file does not grow forever.
	live := map[string]bool{}
	for _, e := range entries {
		for _, r := range e.Remotes {
			live[r.URL] = true
		}
	}
	out := make([]reading.Reading, 0, len(state))
	for u, r := range state {
		if live[u] {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return writeJSON(*statePath, out)
}

// pick takes up to max remotes off the queue, at most perHost per host, keeping the queue's order,
// with one exception at each limit: while a first reading is due and none is taken yet, a host (or
// the run) does not give its last slot to a re-read. Only organisations' re-reads come before first
// readings, and they are due daily, so enough of them would otherwise keep a never-read remote
// waiting for ever. It returns the hosts in the order they were first picked, each with its remotes.
func pick(queue []due, max, perHost int) (hosts []string, byHost map[string][]due, picked int) {
	byHost = map[string][]due{}
	waiting := map[string]bool{} // hosts with a never-read remote none of which is picked yet
	runWaiting := false          // the same for the run as a whole
	for _, d := range queue {
		if d.lastAt == "" {
			waiting[d.host], runWaiting = true, true
		}
	}
	for _, d := range queue {
		if picked >= max {
			break
		}
		reread := d.lastAt != ""
		if n := len(byHost[d.host]); n >= perHost || (reread && n == perHost-1 && waiting[d.host]) {
			continue
		}
		if reread && picked == max-1 && runWaiting {
			continue
		}
		if !reread {
			waiting[d.host], runWaiting = false, false
		}
		if len(byHost[d.host]) == 0 {
			hosts = append(hosts, d.host)
		}
		byHost[d.host] = append(byHost[d.host], d)
		picked++
	}
	return hosts, byHost, picked
}

func schedule(entries []registry.Entry, ov *overlay.Overlay, state map[string]reading.Reading, now time.Time) []due {
	seen := map[string]bool{}
	var q []due
	for _, e := range entries {
		d, gh := judge.NamespaceDomain(e.Name)
		for _, rem := range e.Remotes {
			if judge.NotReadable(e, rem) != "" || seen[rem.URL] {
				continue
			}
			u, err := url.Parse(rem.URL)
			if err != nil {
				continue
			}
			seen[rem.URL] = true
			host := strings.ToLower(u.Hostname())
			hostReg := judge.Registrable(ov, host)
			cls := classOther
			switch {
			case ov.ByDomain(hostReg) != nil || (gh != "" && ov.ByGitHub(gh) != nil) || (d != "" && ov.ByDomain(judge.Registrable(ov, d)) != nil):
				cls = classOrg
			case judge.HostBinds(ov, host, d) && !judge.OnPlatformAccount(ov, host):
				// H passes (SPEC.md, Readings): https (above), and the host binds to D. On a platform
				// account that binds nothing, so no reading can make the remote first-party.
				cls = classCandidate
			}
			last := state[rem.URL].At
			if last != "" {
				if t, err := time.Parse(time.RFC3339, last); err == nil && now.Sub(t) < refreshAfter[cls] {
					continue
				}
			}
			q = append(q, due{url: rem.URL, host: host, cls: cls, lastAt: last})
		}
	}
	// Organisations first, then never-read before read, then by class, then oldest first (SPEC.md,
	// Readings); URL breaks ties so that a run is reproducible. Class must not come before
	// never-read: due re-reads of candidates fill every run, and every slot of a large host, so a
	// never-read remote of a later class would wait for ever.
	sort.Slice(q, func(i, j int) bool {
		a, b := q[i], q[j]
		if (a.cls == classOrg) != (b.cls == classOrg) {
			return a.cls == classOrg
		}
		if (a.lastAt == "") != (b.lastAt == "") {
			return a.lastAt == ""
		}
		if a.cls != b.cls {
			return a.cls < b.cls
		}
		if a.lastAt != b.lastAt {
			return a.lastAt < b.lastAt
		}
		return a.url < b.url
	})
	return q
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}
