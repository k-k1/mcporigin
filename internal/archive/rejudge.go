package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// Rules names what a recomputed series was judged by. Rows of an earlier series are used again only
// when all of it is the same.
type Rules struct {
	SpecVersion   string `json:"specVersion"`
	OverlaySHA256 string `json:"overlaySha256"`
	// Code identifies the program that judged, so that a change of it that states no new
	// specVersion (a fix, a newer Public Suffix List) recomputes too.
	Code string `json:"code"`
}

// Series is v0/history-current.json: a series as v0/history.json is, with what made it.
type Series struct {
	HistoryVersion int    `json:"historyVersion"`
	License        string `json:"license"`
	Source         string `json:"source"`
	// Inputs is the form of the archive the rows were judged from.
	Inputs string            `json:"inputs"`
	Rules  Rules             `json:"rules"`
	Rows   []json.RawMessage `json:"rows"`
}

// Options of a rejudge.
type Options struct {
	Overlay *overlay.Overlay
	Rules   Rules
	// Since and Until bound the runs by their generatedAt, both inclusive; zero is no bound.
	Since, Until time.Time
	// Previous is an earlier series, or nil. A run it has a row for has to be in the archive still,
	// unless AllowMissing: an index that lost entries must not shorten the series unnoticed.
	Previous     *Series
	AllowMissing bool
	// Required is a run that has to be in the archive (the one just archived), or nil.
	Required *Run
	// RawKey opens the objects of the raw form.
	RawKey []byte
}

type rowKey struct {
	Source      string `json:"source"`
	RunID       string `json:"runId"`
	GeneratedAt string `json:"generatedAt"`
}

func (o *Options) inRange(t time.Time) bool {
	return (o.Since.IsZero() || !t.Before(o.Since)) && (o.Until.IsZero() || !t.After(o.Until))
}

// checkNothingLost holds the index to what is known to have been archived.
func (o *Options) checkNothingLost(idx *Index) error {
	listed := map[rowID]bool{}
	for _, e := range idx.Runs {
		listed[rowID{e.GeneratedAt, e.RunID}] = true
	}
	if r := o.Required; r != nil && !listed[rowID{r.GeneratedAt, r.RunID}] {
		return fmt.Errorf("the archive does not list the run of %s", r.GeneratedAt)
	}
	if o.Previous == nil || o.AllowMissing {
		return nil
	}
	for _, raw := range o.Previous.Rows {
		var r rowKey
		if err := json.Unmarshal(raw, &r); err != nil {
			return fmt.Errorf("earlier series: %w", err)
		}
		t, err := time.Parse(time.RFC3339, r.GeneratedAt)
		if err != nil {
			return fmt.Errorf("earlier series: generatedAt %q is not a date and time", r.GeneratedAt)
		}
		if o.inRange(t) && !listed[rowID{r.GeneratedAt, r.RunID}] {
			return fmt.Errorf("the archive no longer lists the run of %s, which the earlier series has", r.GeneratedAt)
		}
	}
	return nil
}

// ErrNoRuns is returned when the archive has no run in the range: a series has at least one row.
var ErrNoRuns = errors.New("the archive has no run in the range")

type rowID struct{ generatedAt, runID string }

// Rejudge returns one row for each run of s in the range, judged by o's rules. It says how many it
// judged; the others are taken from o.Previous. The same inputs, code and overlay give the same
// rows, so which way a row was got makes no difference.
func Rejudge(ctx context.Context, s Reader, o Options) (*Series, int, error) {
	idx, err := ReadIndex(ctx, s)
	if errors.Is(err, ErrNotFound) {
		return nil, 0, ErrNoRuns
	}
	if err != nil {
		return nil, 0, err
	}
	// Even when every row is kept: a wrong key has to show now, not at the next recount.
	if idx.KeyID != "" && idx.KeyID != KeyID(o.RawKey) {
		return nil, 0, errors.New("the raw key is not the one this archive is sealed with (README, Archive)")
	}
	if err := o.checkNothingLost(idx); err != nil {
		return nil, 0, err
	}
	have := map[rowID]json.RawMessage{}
	if p := o.Previous; p != nil && p.Rules == o.Rules && p.Inputs == idx.Form && p.HistoryVersion == feed.HistoryVersion {
		for _, raw := range p.Rows {
			var r rowKey
			if json.Unmarshal(raw, &r) == nil && r.Source == feed.HistorySourceRejudge {
				have[rowID{r.GeneratedAt, r.RunID}] = raw
			}
		}
	}
	type run struct {
		e Entry
		t time.Time
	}
	var runs []run
	for _, e := range idx.Runs {
		t, err := time.Parse(time.RFC3339, e.GeneratedAt)
		if err != nil {
			return nil, 0, fmt.Errorf("index: generatedAt %q is not a date and time", e.GeneratedAt)
		}
		if !o.inRange(t) {
			continue
		}
		runs = append(runs, run{e, t})
	}
	if len(runs) == 0 {
		return nil, 0, ErrNoRuns
	}
	slices.SortFunc(runs, func(a, b run) int { return a.t.Compare(b.t) })

	m := &memo{overlay: o.Overlay}
	out := &Series{HistoryVersion: feed.HistoryVersion, License: feed.DataLicense, Source: feed.DataSource, Inputs: idx.Form, Rules: o.Rules}
	judged := 0
	for i, r := range runs {
		if i > 0 && !r.t.After(runs[i-1].t) {
			return nil, 0, fmt.Errorf("index: two runs of %s", r.e.GeneratedAt)
		}
		if raw, ok := have[rowID{r.e.GeneratedAt, r.e.RunID}]; ok {
			var b bytes.Buffer
			if err := json.Compact(&b, raw); err != nil {
				return nil, 0, err
			}
			out.Rows = append(out.Rows, b.Bytes())
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		row, err := judgeRun(ctx, s, idx.Form, r.e, m, o.Rules, o.RawKey)
		if err != nil {
			return nil, 0, err
		}
		out.Rows = append(out.Rows, row)
		judged++
	}
	return out, judged, nil
}

// judgeRun counts one run's inputs. The row has no shortlist: the prominence list it is selected
// with is not part of the archive.
func judgeRun(ctx context.Context, s Reader, form string, e Entry, m *memo, rules Rules, key []byte) (json.RawMessage, error) {
	b, err := fetch(ctx, s, e)
	if err != nil {
		return nil, err
	}
	var servers []feed.Server
	switch form {
	case FormRaw:
		if b, err = open(key, b); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Path, err)
		}
		var raw Raw
		if err := decode(b, &raw); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Path, err)
		}
		if raw.Form != form || raw.ArchiveVersion != Version || raw.Run != e.Run {
			return nil, fmt.Errorf("%s is not the run the index says", e.Path)
		}
		entries, readings, err := ParseInputs(raw.Registry, raw.Readings)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Path, err)
		}
		servers = m.build(entries, func(n, i int) *reading.Reading { return readings[entries[n].Remotes[i].URL] })
	default:
		var red Redacted
		if err := decode(b, &red); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Path, err)
		}
		if red.Form != form || red.ArchiveVersion != Version || red.Run != e.Run {
			return nil, fmt.Errorf("%s is not the run the index says", e.Path)
		}
		entries, of := red.inputs()
		servers = m.build(entries, of)
	}
	row := feed.Summarize(feed.Info{GeneratedAt: e.GeneratedAt, SpecVersion: rules.SpecVersion}, servers, nil)
	row.Source, row.RunID = feed.HistorySourceRejudge, e.RunID
	row.Overlay = feed.CountOverlay(m.overlay, servers)
	return json.Marshal(row)
}

// memo judges runs one after the other, and keeps each server's judgement for the next: from one
// day to the next nearly every server is as it was, and judging is what takes the time.
type memo struct {
	overlay *overlay.Overlay
	last    map[[sha256.Size]byte]memoised
}

type memoised struct {
	server    feed.Server
	published bool
}

// build is feed.BuildWith for counting: what it returns has the counts right, and times of a run
// before. The key is everything the judgement of an entry reads, with the times it does not count by
// left out.
func (m *memo) build(entries []registry.Entry, of func(e, i int) *reading.Reading) []feed.Server {
	read := judge.ReadURLs(entries)
	next := make(map[[sha256.Size]byte]memoised, len(entries))
	var out []feed.Server
	for n, e := range entries {
		key := struct {
			Entry    registry.Entry
			Readings []*reading.Reading
			Selected []bool
		}{Entry: e}
		key.Entry.UpdatedAt = ""
		for i, rem := range e.Remotes {
			var rd *reading.Reading
			if p := of(n, i); p != nil {
				c := *p
				if c.At != "" {
					c.At = "read"
				}
				rd = &c
			}
			key.Readings = append(key.Readings, rd)
			key.Selected = append(key.Selected, read[rem.URL])
		}
		// Strings, bools and numbers only: it cannot fail.
		b, _ := json.Marshal(key)
		sum := sha256.Sum256(b)
		v, ok := m.last[sum]
		if !ok {
			v.server, v.published = feed.BuildEntry(e, m.overlay, func(i int) *reading.Reading { return of(n, i) }, read)
		}
		next[sum] = v
		if v.published {
			out = append(out, v.server)
		}
	}
	m.last = next
	return out
}

// ParseInputs reads the two input files as publish does.
func ParseInputs(registryJSON, readingsJSON []byte) ([]registry.Entry, map[string]*reading.Reading, error) {
	var entries []registry.Entry
	if err := json.Unmarshal(registryJSON, &entries); err != nil {
		return nil, nil, fmt.Errorf("registry: %w", err)
	}
	var rs []reading.Reading
	if err := json.Unmarshal(readingsJSON, &rs); err != nil {
		return nil, nil, fmt.Errorf("readings: %w", err)
	}
	byURL := map[string]*reading.Reading{}
	for i := range rs {
		byURL[rs[i].URL] = &rs[i]
	}
	return entries, byURL, nil
}

// ParseSeries reads and validates a recomputed series: a series by the schema, with at least one
// row, what it was judged from and by, and rejudged rows only. What is read back is held to this
// before it is relied on or published again.
func ParseSeries(b []byte) (*Series, error) {
	if _, err := feed.ParseHistory(b); err != nil {
		return nil, err
	}
	var s Series
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Inputs != FormRaw && s.Inputs != FormRedacted {
		return nil, errors.New("not a recomputed series: no inputs")
	}
	if s.Rules.SpecVersion == "" || s.Rules.OverlaySHA256 == "" || s.Rules.Code == "" {
		return nil, errors.New("not a recomputed series: no rules")
	}
	for i, raw := range s.Rows {
		var r rowKey
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		if r.Source != feed.HistorySourceRejudge {
			return nil, fmt.Errorf("not a recomputed series: row %d is not a rejudged one", i)
		}
	}
	return &s, nil
}

// Encode writes the series with one row a line.
func (s *Series) Encode() ([]byte, error) {
	head := *s
	head.Rows = []json.RawMessage{}
	h, err := json.Marshal(head)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.Write(bytes.TrimSuffix(h, []byte("]}")))
	for i, row := range s.Rows {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		b.Write(row)
	}
	b.WriteString("\n]}\n")
	if b.Len() > feed.MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes, over %d", feed.ErrLimit, feed.CurrentFile, b.Len(), feed.MaxFileBytes)
	}
	// Held to the schema of a series before it is published.
	if _, err := feed.ParseHistory(b.Bytes()); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
