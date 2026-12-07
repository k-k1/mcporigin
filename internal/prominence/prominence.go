// Package prominence fetches and loads the ranking the shortlist uses to pick prominent domains
// (SPEC.md, Shortlist): Tranco's daily list, pinned by its list ID. A rank orders and selects
// entries of the shortlist; it never changes a fact or a tier, and it is never published.
package prominence

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Source names the ranking, Top how deep into it a domain counts as prominent for the shortlist,
// and CandidateTop how deep the overlay candidates are taken from, which is also the depth that is
// downloaded (SPEC.md, Shortlist).
const (
	Source       = "tranco"
	Top          = 10000
	CandidateTop = 100000
)

// DefaultAPI is Tranco's API base.
const DefaultAPI = "https://tranco-list.eu"

// List is one ranking, reduced to registrable domains.
type List struct {
	Source string `json:"source"`
	// ID is the list's permanent ID; URL is the list's page, which states how it was made.
	ID   string `json:"id"`
	Date string `json:"date"` // YYYY-MM-DD, the day the list was created
	URL  string `json:"url"`
	Top  int    `json:"top"`
	// Ranks maps a registrable domain to its rank, 1 first. Only domains ranked within Top.
	Ranks map[string]int `json:"ranks"`
}

// Rank returns a registrable domain's rank, or 0 when it is not within Top.
func (l *List) Rank(registrable string) int {
	if l == nil {
		return 0
	}
	return l.Ranks[strings.ToLower(registrable)]
}

// Cut drops the domains ranked below top and lowers the list's depth to it. A list no deeper than
// top is left as it is.
func (l *List) Cut(top int) {
	if l.Top <= top {
		return
	}
	l.Top = top
	for d, r := range l.Ranks {
		if r > top {
			delete(l.Ranks, d)
		}
	}
}

// Age is how long before now the list was created.
func (l *List) Age(now time.Time) (time.Duration, error) {
	d, err := time.Parse(time.DateOnly, l.Date)
	if err != nil {
		return 0, fmt.Errorf("prominence list date %q: %w", l.Date, err)
	}
	return now.Sub(d), nil
}

// Validate checks a loaded list: a hand-edited or truncated file must not shape the shortlist.
// No error of this package names a ranked domain or its rank: the run's log shows them, and no rank
// is published.
func (l *List) Validate() error {
	switch {
	case l.Source != Source:
		return fmt.Errorf("prominence list source %q, want %q", l.Source, Source)
	case !listID.MatchString(l.ID):
		return fmt.Errorf("prominence list ID %q", l.ID)
	case l.Top < 1 || len(l.Ranks) == 0:
		return fmt.Errorf("prominence list %s is empty", l.ID)
	}
	if _, err := time.Parse(time.DateOnly, l.Date); err != nil {
		return fmt.Errorf("prominence list date %q: %w", l.Date, err)
	}
	for _, r := range l.Ranks {
		if r < 1 || r > l.Top {
			return fmt.Errorf("prominence list %s has a rank outside 1..%d", l.ID, l.Top)
		}
	}
	return nil
}

// listID is the shape of a Tranco list ID; it goes into URLs, so nothing else is accepted.
var listID = regexp.MustCompile(`^[A-Z0-9]{4,8}$`)

// latest is the part of Tranco's answer to /api/lists/date/latest that is used.
type latest struct {
	ListID    string `json:"list_id"`
	Available bool   `json:"available"`
	Failed    bool   `json:"failed"`
	CreatedOn string `json:"created_on"`
}

// Fetch asks Tranco for its latest daily list and downloads its first top entries: two requests.
func Fetch(ctx context.Context, c *http.Client, api, userAgent string, top int) (*List, error) {
	api = strings.TrimSuffix(api, "/")
	body, err := get(ctx, c, api+"/api/lists/date/latest", userAgent, 1<<16)
	if err != nil {
		return nil, err
	}
	var lt latest
	if err := json.Unmarshal(body, &lt); err != nil {
		return nil, fmt.Errorf("tranco latest: %w", err)
	}
	if !lt.Available || lt.Failed || !listID.MatchString(lt.ListID) {
		return nil, fmt.Errorf("tranco latest: list %q not available", lt.ListID)
	}
	date, _, _ := strings.Cut(lt.CreatedOn, "T")
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return nil, fmt.Errorf("tranco latest: created_on %q", lt.CreatedOn)
	}
	csv, err := get(ctx, c, fmt.Sprintf("%s/download/%s/%d", api, lt.ListID, top), userAgent, 64<<20)
	if err != nil {
		return nil, err
	}
	l := &List{Source: Source, ID: lt.ListID, Date: date, URL: fmt.Sprintf("%s/list/%s/1000000", api, lt.ListID), Top: top}
	if l.Ranks, err = Parse(strings.NewReader(string(csv)), top); err != nil {
		return nil, fmt.Errorf("tranco list %s: %w", lt.ListID, err)
	}
	if len(l.Ranks) < top/2 {
		return nil, fmt.Errorf("tranco list %s: %d domains, want about %d", lt.ListID, len(l.Ranks), top)
	}
	return l, nil
}

func get(ctx context.Context, c *http.Client, url, userAgent string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GET %s: more than %d bytes", url, limit)
	}
	return b, nil
}

// Parse reads "rank,domain" lines and keeps the domains ranked within top that are registrable
// domains by the Public Suffix List, private section included. A listed public suffix (Tranco's
// own domain extraction may stop at "vercel.app") is dropped: its subdomains belong to other
// people, so its rank says nothing about any of them.
func Parse(r io.Reader, top int) (map[string]int, error) {
	ranks := map[string]int{}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		rs, d, ok := strings.Cut(line, ",")
		rank, err := strconv.Atoi(rs)
		if !ok || err != nil || rank < 1 {
			return nil, fmt.Errorf("line %d is not rank,domain", n)
		}
		if rank > top {
			continue
		}
		d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
		if reg, err := publicsuffix.EffectiveTLDPlusOne(d); err != nil || reg != d {
			continue
		}
		if prev, ok := ranks[d]; !ok || rank < prev {
			ranks[d] = rank
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(ranks) == 0 {
		return nil, errors.New("no domains")
	}
	return ranks, nil
}
