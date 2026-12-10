// Package registrydns observes the Official MCP Registry's publisher keys in public DNS.
package registrydns

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/registry"
	"golang.org/x/net/publicsuffix"
)

const (
	Published = "published"
	Absent    = "absent"
	Failed    = "error"
	MaxAge    = 7 * 24 * time.Hour
)

// Observation deliberately retains no TXT contents.
type Observation struct {
	Result    string    `json:"result"`
	CheckedAt time.Time `json:"checkedAt"`
}

type Observations map[string]Observation

// Counts holds one result per eligible domain. The four counts sum to the eligible population.
type Counts struct {
	Published  int `json:"published"`
	Absent     int `json:"absent"`
	Errors     int `json:"errors"`
	NotChecked int `json:"notChecked"`
}

func (r Observation) Fresh(now time.Time) bool {
	return (r.Result == Published || r.Result == Absent || r.Result == Failed) &&
		!r.CheckedAt.After(now) && now.Sub(r.CheckedAt) < MaxAge
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Domain returns the exact namespace domain used for an observation. The terminal label must
// belong to an ICANN suffix, even when the namespace is on a shared platform.
func Domain(name string) string {
	domain, _ := judge.NamespaceDomain(name)
	labels := strings.Split(domain, ".")
	if len(labels) < 2 || len(domain) > 253 || strings.HasSuffix("."+domain, ".home.arpa") {
		return ""
	}
	// A label under the TLD also covers public-suffix rules that are wildcards.
	if _, icann := publicsuffix.PublicSuffix("mcp." + labels[len(labels)-1]); !icann {
		return ""
	}
	for _, label := range labels {
		if !dnsLabel.MatchString(label) {
			return ""
		}
	}
	return domain
}

func Domains(entries []registry.Entry) map[string]struct{} {
	domains := make(map[string]struct{})
	for _, e := range entries {
		if e.Status != "active" || !slices.ContainsFunc(e.Remotes, func(r registry.Remote) bool {
			return r.Type == "streamable-http"
		}) {
			continue
		}
		if domain := Domain(e.Name); domain != "" {
			domains[domain] = struct{}{}
		}
	}
	return domains
}

func (observations Observations) Count(domains map[string]struct{}, now time.Time) Counts {
	var counts Counts
	for domain := range domains {
		r := observations[domain]
		switch {
		case !r.Fresh(now):
			counts.NotChecked++
		case r.Result == Published:
			counts.Published++
		case r.Result == Absent:
			counts.Absent++
		case r.Result == Failed:
			counts.Errors++
		}
	}
	return counts
}

// The Registry's proof record pattern also allows optional space after the separators.
var proofRecord = regexp.MustCompile(`v=MCPv1;\s*k=([^;]+);\s*p=([A-Za-z0-9+/=]+)`)

func hasKey(records []string) bool {
	for _, record := range records {
		for _, match := range proofRecord.FindAllStringSubmatch(record, -1) {
			key, err := base64.StdEncoding.DecodeString(match[2])
			if err != nil {
				continue
			}
			switch match[1] {
			case "ed25519":
				if len(key) == ed25519.PublicKeySize {
					return true
				}
			case "ecdsap384":
				if x, _ := elliptic.UnmarshalCompressed(elliptic.P384(), key); x != nil {
					return true
				}
			}
		}
	}
	return false
}

type lookupTXT func(context.Context, string) ([]string, error)

func check(ctx context.Context, lookup lookupTXT, domain string) Observation {
	queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	txt, err := lookup(queryCtx, domain+".")
	result := Absent
	var dnsErr *net.DNSError
	if err != nil && !(errors.As(err, &dnsErr) && dnsErr.IsNotFound) {
		// An interrupted sweep leaves the previous observation in place. A timeout
		// of the individual lookup still counts as a DNS error.
		if ctx.Err() != nil {
			return Observation{}
		}
		result = Failed
	} else if err == nil && hasKey(txt) {
		result = Published
	}
	return Observation{Result: result, CheckedAt: time.Now().UTC().Truncate(time.Second)}
}

// Observe keeps the previous observations for eligible domains and refreshes the oldest
// first, after domains without an observation. max limits the number started in one run.
func Observe(ctx context.Context, domains map[string]struct{}, previous Observations, max int, lookup lookupTXT) Observations {
	observations := make(Observations, len(domains))
	order := make([]string, 0, len(domains))
	ranks := make(map[string][sha256.Size]byte, len(domains))
	for domain := range domains {
		if r, ok := previous[domain]; ok {
			observations[domain] = r
		}
		order = append(order, domain)
		ranks[domain] = sha256.Sum256([]byte(domain))
	}
	slices.SortFunc(order, func(a, b string) int {
		if c := observations[a].CheckedAt.Compare(observations[b].CheckedAt); c != 0 {
			return c
		}
		ra, rb := ranks[a], ranks[b]
		if c := bytes.Compare(ra[:], rb[:]); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	})
	if max <= 0 || len(order) == 0 {
		return observations
	}

	jobs := make(chan string)
	var workers sync.WaitGroup
	var mu sync.Mutex
	for range min(24, max, len(order)) {
		workers.Go(func() {
			for domain := range jobs {
				r := check(ctx, lookup, domain)
				if r.CheckedAt.IsZero() {
					continue
				}
				mu.Lock()
				observations[domain] = r
				mu.Unlock()
			}
		})
	}
	ticks := time.NewTicker(25 * time.Millisecond)
	defer ticks.Stop()
dispatch:
	for _, domain := range order[:min(max, len(order))] {
		select {
		case <-ctx.Done():
			break dispatch
		case <-ticks.C:
		}
		select {
		case <-ctx.Done():
			break dispatch
		case jobs <- domain:
		}
	}
	close(jobs)
	workers.Wait()
	return observations
}
