package feed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registrydns"
	"github.com/k-k1/mcporigin/schema"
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

// HistorySourceRejudge marks a row recomputed from the archived inputs of a run under the rules of
// a later time (SPEC.md, History: current rules).
const HistorySourceRejudge = "rejudge"

// CurrentFile is where the recomputed series is published, a series of its own.
const CurrentFile = "v0/history-current.json"

// HistoryRow is the aggregates of one publication (SPEC.md, History). It holds counts only: no
// server, host or domain, and nothing derived from a prominence list's ranks.
type HistoryRow struct {
	Source string `json:"source"`
	// RunID names the workflow run, so that a re-run of one that published is told apart.
	RunID string `json:"runId,omitempty"`
	// Recovered marks a row counted later from the published files of its run.
	Recovered     bool   `json:"recovered,omitempty"`
	GeneratedAt   string `json:"generatedAt"`
	SpecVersion   string `json:"specVersion"`
	OverlayCommit string `json:"overlayCommit,omitempty"`
	// OverlaySHA256 is the overlay's own hash, in a backfilled row, which a check of the file against
	// the overlay of today reads (SPEC.md, History: backfill).
	OverlaySHA256 string `json:"overlaySha256,omitempty"`
	// StatusAssumed, in a backfilled row, is how many servers had their status assumed.
	StatusAssumed *int           `json:"statusAssumed,omitempty"`
	Servers       map[string]int `json:"servers"`
	Remotes       map[string]int `json:"remotes"`
	Active        *HistoryActive `json:"active"`
	// Shortlist is absent when the publication has no shortlist, which is not an empty one.
	Shortlist *HistoryShortlist `json:"shortlist,omitempty"`
	// RegistryDNS is the publisher DNS observations available at publication.
	RegistryDNS *registrydns.Counts `json:"registryDNS,omitempty"`
	// Overlay is absent where the judgements themselves are not at hand: in a row counted from
	// published files, and in the backfill, which has no readings.
	Overlay *HistoryOverlay `json:"overlay,omitempty"`
}

// HistoryOverlay is how much of a publication rests on the lists kept by hand (SPEC.md, History):
// each list's entries, and the remotes of active servers that an entry of it applies to.
type HistoryOverlay struct {
	Organisations              OverlayCount `json:"organisations"`
	SharedPlatforms            OverlayCount `json:"sharedPlatforms"`
	Integrators                OverlayCount `json:"integrators"`
	DelegatedIdentityProviders OverlayCount `json:"delegatedIdentityProviders"`
	// Remotes counts each remote once, however many lists apply to it.
	Remotes int `json:"remotes"`
}

type OverlayCount struct {
	Entries int `json:"entries"`
	Remotes int `json:"remotes"`
}

// CountOverlay counts what ov's entries apply to in servers, which Build has to have made with ov:
// the matches are not in the published form of a server.
func CountOverlay(ov *overlay.Overlay, servers []Server) *HistoryOverlay {
	c := &HistoryOverlay{
		Organisations:              OverlayCount{Entries: len(ov.Organisations)},
		SharedPlatforms:            OverlayCount{Entries: len(ov.SharedPlatforms)},
		Integrators:                OverlayCount{Entries: len(ov.Integrators)},
		DelegatedIdentityProviders: OverlayCount{Entries: len(ov.DelegatedIdentityProviders)},
	}
	for _, s := range servers {
		if s.Meta.Official.Status != "active" {
			continue
		}
		for _, r := range s.Meta.Origin.Remotes {
			m := r.Overlay
			for _, l := range []struct {
				applies bool
				count   *OverlayCount
			}{
				{m.Organisation, &c.Organisations},
				{m.SharedPlatform, &c.SharedPlatforms},
				{m.Integrator, &c.Integrators},
				{m.IdentityProvider, &c.DelegatedIdentityProviders},
			} {
				if l.applies {
					l.count.Remotes++
				}
			}
			if m.Any() {
				c.Remotes++
			}
		}
	}
	return c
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
	runs  []string    // each run row's runId, "" where it has none
}

// NewHistory is the series before its first row.
func NewHistory() *History {
	return &History{HistoryVersion: HistoryVersion, License: DataLicense, Source: DataSource}
}

// ErrRunPublished is returned for a second attempt of a run whose row is published: the feed it
// built is not the one the row counts.
var ErrRunPublished = errors.New("this run's row is already published; start a new run instead of running it again")

// historySchemas are $defs/history and $defs/historyRow, which a series is held to before it is
// published, so that what is accepted is what the schema promises.
var historySchemas = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.Feed))
	if err != nil {
		return nil, err
	}
	const id = "https://mcporigin.dev/schema/feed.schema.json"
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(id, doc); err != nil {
		return nil, err
	}
	out := map[string]*jsonschema.Schema{}
	for _, def := range []string{"history", "historyRow"} {
		if out[def], err = c.Compile(id + "#/$defs/" + def); err != nil {
			return nil, err
		}
	}
	return out, nil
})

func checkSchema(def string, b []byte) error {
	schemas, err := historySchemas()
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		return err
	}
	return schemas[def].Validate(inst)
}

// ParseHistory reads and validates a published series. A published series has at least one row, so
// an empty one is as invalid as a damaged one: neither is ever taken as a place to start over.
// Fields the schema does not know are let through, so that a series written by a later version is
// carried on unchanged.
func ParseHistory(b []byte) (*History, error) {
	var in History
	if err := json.Unmarshal(b, &in); err != nil {
		return nil, fmt.Errorf("history is not valid JSON of the series: %w", err)
	}
	if err := checkSchema("history", b); err != nil {
		return nil, fmt.Errorf("history does not fit its schema: %w", err)
	}
	h := NewHistory()
	for i, raw := range in.Rows {
		t, run, err := rowKey(raw)
		if err != nil {
			return nil, fmt.Errorf("history row %d: %w", i, err)
		}
		if i > 0 && !t.After(h.times[i-1]) {
			return nil, fmt.Errorf("history row %d: generatedAt is not after the row before", i)
		}
		if run != "" && slices.Contains(h.runs, run) {
			return nil, fmt.Errorf("history row %d: run %s has a row already", i, run)
		}
		h.Rows = append(h.Rows, raw)
		h.times = append(h.times, t)
		h.runs = append(h.runs, run)
	}
	return h, nil
}

// rowKey is what tells a row apart: its time, and for a run's row the run.
func rowKey(raw []byte) (time.Time, string, error) {
	var r struct {
		Source      string `json:"source"`
		RunID       string `json:"runId"`
		GeneratedAt string `json:"generatedAt"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return time.Time{}, "", err
	}
	t, err := time.Parse(time.RFC3339, r.GeneratedAt)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("generatedAt %q is not a date and time", r.GeneratedAt)
	}
	if r.Source != HistorySourceRun {
		r.RunID = ""
	}
	return t, r.RunID, nil
}

// Append returns h with row at its end. A row of a run that has one is ErrRunPublished, whatever
// its time: a run has one row. Any other row that is not later than the last one is not appended,
// and appended says so.
func (h *History) Append(row HistoryRow) (next *History, appended bool, err error) {
	raw, err := json.Marshal(row)
	if err != nil {
		return nil, false, err
	}
	if err := checkSchema("historyRow", raw); err != nil {
		return nil, false, fmt.Errorf("new history row: %w", err)
	}
	t, run, err := rowKey(raw)
	if err != nil {
		return nil, false, fmt.Errorf("new history row: %w", err)
	}
	if run != "" && slices.Contains(h.runs, run) {
		return nil, false, fmt.Errorf("run %s: %w", run, ErrRunPublished)
	}
	if n := len(h.times); n > 0 && !t.After(h.times[n-1]) {
		return h, false, nil
	}
	c := *h
	c.Rows = append(slices.Clip(h.Rows), raw)
	c.times = append(slices.Clip(h.times), t)
	c.runs = append(slices.Clip(h.runs), run)
	return &c, true, nil
}

// Recover returns h with the rows of recovered it lacks, each at the place of its time. They are
// publications from before their rows could be appended. A row h has, by its run, stays as h has it.
// Every row of recovered has to be marked as recovered and name its run.
func (h *History) Recover(recovered *History) (*History, error) {
	c := *h
	c.Rows, c.times, c.runs = slices.Clone(h.Rows), slices.Clone(h.times), slices.Clone(h.runs)
	for i, raw := range recovered.Rows {
		var r struct {
			Recovered bool `json:"recovered"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		t, run := recovered.times[i], recovered.runs[i]
		if !r.Recovered || run == "" {
			return nil, fmt.Errorf("recovered row %d: not a run's row marked recovered", i)
		}
		if slices.Contains(c.runs, run) {
			continue
		}
		at, taken := slices.BinarySearchFunc(c.times, t, time.Time.Compare)
		if taken {
			return nil, fmt.Errorf("recovered row %d: another run's row has its generatedAt", i)
		}
		c.Rows = slices.Insert(c.Rows, at, raw)
		c.times = slices.Insert(c.times, at, t)
		c.runs = slices.Insert(c.runs, at, run)
	}
	return &c, nil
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
