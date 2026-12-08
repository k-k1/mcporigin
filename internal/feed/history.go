package feed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/k-k1/mcporigin/internal/judge"
)

// HistoryFile is where the series is published (SPEC.md, History).
const HistoryFile = "v0/history.json"

// HistoryVersion changes when a field of the series is removed or changes meaning.
const HistoryVersion = 1

// otherStatus counts every Registry status that is not one of the three the Registry uses, an
// empty one included, so that no text of the Registry's becomes a key of the series.
const otherStatus = "other"

// HistorySourceRun marks a row computed by the run that published what it counts. Rows made
// another way get another value.
const HistorySourceRun = "run"

// HistoryRow is the aggregates of one publication (SPEC.md, History). It holds counts only: no
// server, host or domain, and nothing derived from a prominence list's ranks.
type HistoryRow struct {
	Source        string         `json:"source"`
	GeneratedAt   string         `json:"generatedAt"`
	SpecVersion   string         `json:"specVersion"`
	OverlayCommit string         `json:"overlayCommit,omitempty"`
	Servers       map[string]int `json:"servers"`
	Remotes       map[string]int `json:"remotes"`
	Active        *HistoryActive `json:"active"`
	// Shortlist is absent when the publication has no shortlist, which is not an empty one.
	Shortlist *HistoryShortlist `json:"shortlist,omitempty"`
}

// HistoryActive counts the remotes of the servers whose Registry status is active. What needs a
// reading is null in a row made without readings (never in a run's), as are the results of R and O
// in Facts: null is "not computed", which is not zero.
type HistoryActive struct {
	Tiers         map[string]int            `json:"tiers"`
	UnconfirmedBy map[string]int            `json:"unconfirmedBy"`
	Auth          map[string]int            `json:"auth"`
	OAuth         *HistoryOAuth             `json:"oauth"`
	Facts         map[string]map[string]int `json:"facts"`
	Read          *int                      `json:"read"`
	NotRead       *int                      `json:"notRead"`
}

// HistoryOAuth counts, among the remotes whose auth.kind is oauth, those with valid metadata,
// those offering S256, and each remote once by the registration it offers.
type HistoryOAuth struct {
	MetadataValid int            `json:"metadataValid"`
	S256          int            `json:"s256"`
	Registration  map[string]int `json:"registration"`
}

type HistoryShortlist struct {
	Servers int `json:"servers"`
	Remotes int `json:"remotes"`
}

func zeroes(keys ...string) map[string]int {
	m := make(map[string]int, len(keys))
	for _, k := range keys {
		m[k] = 0
	}
	return m
}

// Summarize returns the row of the publication that info, servers and sl make. It reads nothing
// but its arguments, so it can be run over the data of any publication.
func Summarize(info Info, servers []Server, sl *Shortlist) HistoryRow {
	statuses := []string{"active", "deprecated", "deleted", otherStatus}
	a := &HistoryActive{
		Tiers: zeroes(judge.TierFirstParty, judge.TierThirdParty, judge.TierWarning, judge.TierUnconfirmed),
		UnconfirmedBy: zeroes(judge.UnconfirmedStatus, judge.UnconfirmedGitHub, judge.UnconfirmedPlatform,
			judge.UnconfirmedNotRead, judge.UnconfirmedIssuerUnknown, judge.UnconfirmedHost),
		Auth:  zeroes(judge.AuthOAuth, judge.AuthNone, judge.AuthOther, judge.AuthUnknown),
		OAuth: &HistoryOAuth{Registration: zeroes("cimd", "dcr", "both", "none")},
		Facts: map[string]map[string]int{},
		Read:  new(int), NotRead: new(int),
	}
	for _, letter := range []string{"N", "H", "R", "O", "C", "L", "S"} {
		a.Facts[letter] = zeroes(judge.Pass, judge.Fail, judge.Unknown, judge.NA)
	}
	row := HistoryRow{
		Source:      HistorySourceRun,
		GeneratedAt: info.GeneratedAt, SpecVersion: info.SpecVersion, OverlayCommit: info.Overlay.Commit,
		Servers: zeroes(statuses...), Remotes: zeroes(statuses...), Active: a,
	}
	for _, s := range servers {
		status := s.Meta.Official.Status
		if status != "active" && status != "deprecated" && status != "deleted" {
			status = otherStatus
		}
		row.Servers[status]++
		row.Remotes[status] += len(s.Meta.Origin.Remotes)
		if status != "active" {
			continue
		}
		for _, r := range s.Meta.Origin.Remotes {
			a.add(r)
		}
	}
	if sl != nil {
		row.Shortlist = &HistoryShortlist{Servers: len(sl.Servers)}
		for _, s := range sl.Servers {
			row.Shortlist.Remotes += len(s.Remotes)
		}
	}
	return row
}

func (a *HistoryActive) add(r RemoteOrigin) {
	a.Tiers[r.Tier]++
	if r.UnconfirmedBy != "" {
		a.UnconfirmedBy[r.UnconfirmedBy]++
	}
	a.Auth[r.Auth.Kind]++
	if r.Auth.Kind == judge.AuthOAuth {
		if r.Auth.MetadataValid {
			a.OAuth.MetadataValid++
		}
		if r.Auth.S256 {
			a.OAuth.S256++
		}
		registration := "none"
		switch len(r.Auth.Registration) {
		case 1:
			registration = r.Auth.Registration[0]
		case 2:
			registration = "both"
		}
		a.OAuth.Registration[registration]++
	}
	f := r.Facts
	for letter, fact := range map[string]judge.Fact{"N": f.N, "H": f.H, "R": f.R, "O": f.O, "C": f.C, "L": f.L, "S": f.S} {
		a.Facts[letter][fact.Result]++
	}
	if r.ReadAt != "" {
		*a.Read++
	} else {
		*a.NotRead++
	}
}

// History is v0/history.json. Rows are kept as they were first written: a later run appends one
// and never re-encodes the others through this version's fields.
type History struct {
	HistoryVersion int               `json:"historyVersion"`
	License        string            `json:"license"`
	Source         string            `json:"source"`
	Rows           []json.RawMessage `json:"rows"`

	times []time.Time // each row's generatedAt, strictly increasing
}

// NewHistory is the series before its first row.
func NewHistory() *History {
	return &History{HistoryVersion: HistoryVersion, License: DataLicense, Source: DataSource}
}

// ParseHistory reads and validates a published series. A published series has at least one row, so
// an empty one is as invalid as a damaged one: neither is ever taken as a place to start over.
func ParseHistory(b []byte) (*History, error) {
	var in History
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, fmt.Errorf("history is not valid JSON of the series: %w", err)
	}
	if in.HistoryVersion != HistoryVersion {
		return nil, fmt.Errorf("historyVersion %d, want %d", in.HistoryVersion, HistoryVersion)
	}
	if in.License != DataLicense {
		return nil, fmt.Errorf("history license %q, want %q", in.License, DataLicense)
	}
	if len(in.Rows) == 0 {
		return nil, errors.New("history has no rows")
	}
	h := NewHistory()
	for i, raw := range in.Rows {
		t, err := checkRow(raw)
		if err != nil {
			return nil, fmt.Errorf("history row %d: %w", i, err)
		}
		if i > 0 && !t.After(h.times[i-1]) {
			return nil, fmt.Errorf("history row %d: generatedAt is not after the row before", i)
		}
		h.Rows = append(h.Rows, raw)
		h.times = append(h.times, t)
	}
	return h, nil
}

// checkRow validates one row and returns its time. Fields it does not know are let through, so
// that a series written by a later version is carried on unchanged.
func checkRow(raw []byte) (time.Time, error) {
	var r HistoryRow
	if err := json.Unmarshal(raw, &r); err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339, r.GeneratedAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("generatedAt %q is not a date and time", r.GeneratedAt)
	}
	a := r.Active
	if r.Source == "" || r.SpecVersion == "" || r.Servers == nil || r.Remotes == nil || a == nil || a.Facts == nil {
		return time.Time{}, errors.New("a required field is missing")
	}
	// A run has readings, so its row has everything that needs one.
	if r.Source == HistorySourceRun && (a.Tiers == nil || a.UnconfirmedBy == nil || a.Auth == nil || a.OAuth == nil ||
		a.OAuth.Registration == nil || a.Facts["R"] == nil || a.Facts["O"] == nil || a.Read == nil || a.NotRead == nil) {
		return time.Time{}, errors.New("a required field of a run's row is missing")
	}
	counts := []map[string]int{r.Servers, r.Remotes, a.Tiers, a.UnconfirmedBy, a.Auth}
	if o := a.OAuth; o != nil {
		counts = append(counts, o.Registration, map[string]int{"metadataValid": o.MetadataValid, "s256": o.S256})
	}
	for name, n := range map[string]*int{"read": a.Read, "notRead": a.NotRead} {
		if n != nil {
			counts = append(counts, map[string]int{name: *n})
		}
	}
	for _, f := range a.Facts {
		counts = append(counts, f)
	}
	if s := r.Shortlist; s != nil {
		counts = append(counts, map[string]int{"servers": s.Servers, "remotes": s.Remotes})
	}
	for _, m := range counts {
		for k, n := range m {
			if n < 0 {
				return time.Time{}, fmt.Errorf("count %q is negative", k)
			}
		}
	}
	return t, nil
}

// Append returns h with row at its end. A row that is not later than the last one (the same run
// again, or an older one) is not appended, and appended says so.
func (h *History) Append(row HistoryRow) (next *History, appended bool, err error) {
	raw, err := json.Marshal(row)
	if err != nil {
		return nil, false, err
	}
	t, err := checkRow(raw)
	if err != nil {
		return nil, false, fmt.Errorf("new history row: %w", err)
	}
	if n := len(h.times); n > 0 && !t.After(h.times[n-1]) {
		return h, false, nil
	}
	c := *h
	c.Rows = append(h.Rows[:len(h.Rows):len(h.Rows)], raw)
	c.times = append(h.times[:len(h.times):len(h.times)], t)
	return &c, true, nil
}

// CheckExtends refuses next as a replacement of live when it is shorter, or when a row of live is
// not at its place in next.
func CheckExtends(live, next *History) error {
	if len(next.Rows) < len(live.Rows) {
		return fmt.Errorf("the series has %d rows, fewer than the %d published", len(next.Rows), len(live.Rows))
	}
	for i, row := range live.Rows {
		var a, b bytes.Buffer
		if err := json.Compact(&a, row); err != nil {
			return err
		}
		if err := json.Compact(&b, next.Rows[i]); err != nil {
			return err
		}
		if !bytes.Equal(a.Bytes(), b.Bytes()) {
			return fmt.Errorf("published row %d would change", i)
		}
	}
	return nil
}

// Encode writes the series with one row a line.
func (h *History) Encode() ([]byte, error) {
	head, err := json.Marshal(struct {
		HistoryVersion int    `json:"historyVersion"`
		License        string `json:"license"`
		Source         string `json:"source"`
	}{h.HistoryVersion, h.License, h.Source})
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	b.Write(head[:len(head)-1])
	b.WriteString(`,"rows":[`)
	for i, row := range h.Rows {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
		if err := json.Compact(&b, row); err != nil {
			return nil, err
		}
	}
	b.WriteString("\n]}\n")
	if b.Len() > MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes, over %d", ErrLimit, HistoryFile, b.Len(), MaxFileBytes)
	}
	return b.Bytes(), nil
}
