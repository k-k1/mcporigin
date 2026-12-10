package feed

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/judge"
)

// What changed since the publication before (SPEC.md, Changes). Neither file is written by publish:
// both need what is published now, as history.json does.
const (
	ChangesFile = "v0/changes.json"
	AtomFile    = "v0/changes.atom"
)

// Why a comparison was not made.
const (
	NoPreviousPublication = "no-previous-publication"
	PreviousUnreadable    = "previous-unreadable"
)

// RowsTooLarge says the rows were left out because the file would be over the host's cap.
const RowsTooLarge = "too-large"

// The kinds of a change.
const (
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
	ChangeChanged = "changed"
)

// ErrMixed is returned by ReadPublication when the files are not of one publication, as happens
// when a deploy replaces them between two reads.
var ErrMixed = errors.New("the files are not of one publication")

// Publication is what a comparison reads of one: its info and every server of its catalog.
type Publication struct {
	Info    Info
	Servers []CatalogServer
}

var (
	catalogPath = regexp.MustCompile(`^/v0/catalog/(0|[1-9][0-9]*)\.json$`)
	sha256Hex   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitHex   = regexp.MustCompile(`^([0-9a-f]{40})?$`)
)

// ReadPublication reads origin.json and the catalog parts it lists through get, which is given a
// path such as "/v0/origin.json". Anything short of one whole publication is an error: a comparison
// with part of one would report the rest as added.
func ReadPublication(get func(path string) ([]byte, error)) (*Publication, error) {
	read := func(path string, v any) error {
		b, err := get(path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		return nil
	}
	p := &Publication{}
	if err := read("/"+InfoFile, &p.Info); err != nil {
		return nil, err
	}
	i := p.Info
	if i.SchemaVersion != SchemaVersion {
		return nil, fmt.Errorf("schemaVersion %d, not %d", i.SchemaVersion, SchemaVersion)
	}
	if _, err := time.Parse(time.RFC3339, i.GeneratedAt); err != nil || i.SpecVersion == "" ||
		!sha256Hex.MatchString(i.Overlay.SHA256) || !commitHex.MatchString(i.Overlay.Commit) {
		return nil, errors.New("the publication info lacks its time, spec version or overlay")
	}
	if len(i.Catalog) == 0 {
		return nil, errors.New("the publication info lists no catalog")
	}
	names := map[string]bool{}
	remotes := 0
	for _, part := range i.Catalog {
		if !catalogPath.MatchString(part.Path) {
			return nil, fmt.Errorf("%q is not a catalog part", part.Path)
		}
		b, err := get(part.Path)
		if err != nil {
			return nil, err
		}
		var d Dump
		// A missing index would read as 0, and pair the remote with another.
		var indexes struct {
			Servers []struct {
				Remotes []struct {
					Index *int `json:"index"`
				} `json:"remotes"`
			} `json:"servers"`
		}
		if err := errors.Join(json.Unmarshal(b, &d), json.Unmarshal(b, &indexes)); err != nil {
			return nil, fmt.Errorf("%s: %w", part.Path, err)
		}
		// generatedAt has whole seconds, so what else names the publication is compared too.
		if d.Info.GeneratedAt != i.GeneratedAt || d.Info.SchemaVersion != i.SchemaVersion ||
			d.Info.SpecVersion != i.SpecVersion || d.Info.Overlay != i.Overlay {
			return nil, fmt.Errorf("%w: %s is of %s %s, origin.json of %s %s", ErrMixed, part.Path,
				d.Info.GeneratedAt, d.Info.SpecVersion, i.GeneratedAt, i.SpecVersion)
		}
		if len(d.Servers) != part.Servers {
			return nil, fmt.Errorf("%s holds %d servers, origin.json says %d", part.Path, len(d.Servers), part.Servers)
		}
		for n, s := range d.Servers {
			if s.Name == "" || s.Version == "" || len(s.Remotes) == 0 || names[s.Name] {
				return nil, fmt.Errorf("%s: a server without a name, version or remote, or twice (%q)", part.Path, s.Name)
			}
			names[s.Name] = true
			seen := map[int]bool{}
			for m, r := range s.Remotes {
				index := indexes.Servers[n].Remotes[m].Index
				if index == nil || *index < 0 || seen[*index] || !wholeRemote(r) {
					return nil, fmt.Errorf("%s: a remote of %q lacks what a comparison reads, or its index is another's", part.Path, s.Name)
				}
				seen[*index] = true
			}
			remotes += len(s.Remotes)
		}
		p.Servers = append(p.Servers, d.Servers...)
	}
	if len(p.Servers) != i.Servers || remotes != i.Remotes {
		return nil, fmt.Errorf("the catalog holds %d servers and %d remotes, origin.json says %d and %d", len(p.Servers), remotes, i.Servers, i.Remotes)
	}
	return p, nil
}

// wholeRemote reports whether r has what the catalog's schema requires of the fields compared.
func wholeRemote(r CatalogRemote) bool {
	firstParty := r.Tier == judge.TierFirstParty
	return r.URL != "" && knownTier(r.Tier) &&
		firstParty == (r.RelativeTo != nil) &&
		(r.RelativeTo == nil || (r.RelativeTo.Organisation != "") != (r.RelativeTo.Domain != "")) &&
		(r.Tier == judge.TierUnconfirmed) == (r.UnconfirmedBy != "") &&
		(r.WarningBy == "" || r.Tier == judge.TierWarning)
}

// tierOrder is the order the summary lists tiers in; "" (no remote) comes first.
var tierOrder = []string{"", judge.TierFirstParty, judge.TierThirdParty, judge.TierUnconfirmed, judge.TierWarning}

func knownTier(t string) bool { return t != "" && slices.Contains(tierOrder, t) }

// Changes is v0/changes.json.
type Changes struct {
	Info ChangesInfo `json:"info"`
	// Summary is absent when no comparison was made: counts of zero would read as "nothing changed".
	Summary *ChangesSummary `json:"summary,omitempty"`
	Changes []Change        `json:"changes"`
}

// ChangesInfo names the two publications compared.
type ChangesInfo struct {
	SchemaVersion int         `json:"schemaVersion"`
	SpecVersion   string      `json:"specVersion"`
	GeneratedAt   string      `json:"generatedAt"`
	Overlay       OverlayInfo `json:"overlay"`
	License       string      `json:"license,omitempty"`
	Source        string      `json:"source,omitempty"`

	Compared          bool   `json:"compared"`
	NotComparedReason string `json:"notComparedReason,omitempty"`
	// The rest is present exactly when Compared.
	Previous           *PreviousPublication `json:"previous,omitempty"`
	SpecVersionChanged *bool                `json:"specVersionChanged,omitempty"`
	OverlayChanged     *bool                `json:"overlayChanged,omitempty"`
	// RowsOmitted is set when the rows are left out of a comparison that was made.
	RowsOmitted string `json:"rowsOmitted,omitempty"`
}

// PreviousPublication identifies the publication compared with.
type PreviousPublication struct {
	GeneratedAt string      `json:"generatedAt"`
	SpecVersion string      `json:"specVersion"`
	Overlay     OverlayInfo `json:"overlay"`
}

// ChangesSummary counts the rows: by kind, and by the tier before and after.
type ChangesSummary struct {
	Added   int          `json:"added"`
	Removed int          `json:"removed"`
	Changed int          `json:"changed"`
	Tiers   []TierChange `json:"tiers"`
}

// TierChange counts the rows of one move. From is absent for added remotes, To for removed ones.
type TierChange struct {
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Remotes int    `json:"remotes"`
}

// Change is one remote that was added, removed or judged differently.
type Change struct {
	Name   string      `json:"name"`
	URL    string      `json:"url"`
	Change string      `json:"change"`
	Before *ChangeSide `json:"before,omitempty"`
	After  *ChangeSide `json:"after,omitempty"`
}

// ChangeSide is the remote as one publication has it.
type ChangeSide struct {
	Index         int         `json:"index"`
	Version       string      `json:"version"`
	Tier          string      `json:"tier"`
	RelativeTo    *RelativeTo `json:"relativeTo,omitempty"`
	UnconfirmedBy string      `json:"unconfirmedBy,omitempty"`
	WarningBy     string      `json:"warningBy,omitempty"`
}

func newChanges(cur Info) *Changes {
	return &Changes{
		Info: ChangesInfo{
			SchemaVersion: cur.SchemaVersion, SpecVersion: cur.SpecVersion, GeneratedAt: cur.GeneratedAt,
			Overlay: cur.Overlay, License: cur.License, Source: cur.Source,
		},
		Changes: []Change{},
	}
}

// NotCompared is the changes of a run that has nothing to compare cur with: no rows, and why.
func NotCompared(cur Info, reason string) *Changes {
	c := newChanges(cur)
	c.Info.NotComparedReason = reason
	return c
}

// Compare lists what differs from prev to cur, by server name, then URL, then index.
func Compare(prev, cur *Publication) *Changes {
	c := newChanges(cur.Info)
	c.Info.Compared = true
	c.Info.Previous = &PreviousPublication{GeneratedAt: prev.Info.GeneratedAt, SpecVersion: prev.Info.SpecVersion, Overlay: prev.Info.Overlay}
	spec := prev.Info.SpecVersion != cur.Info.SpecVersion
	ov := prev.Info.Overlay.SHA256 != cur.Info.Overlay.SHA256
	c.Info.SpecVersionChanged, c.Info.OverlayChanged = &spec, &ov

	before, after := byName(prev.Servers), byName(cur.Servers)
	names := make([]string, 0, len(after))
	for n := range after {
		names = append(names, n)
	}
	for n := range before {
		if _, ok := after[n]; !ok {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		// The publication before may have been redacted by older rules: its URLs are published
		// again only as today's rules allow.
		c.Changes = append(c.Changes, compareServer(redactAgain(before[n]), after[n])...)
	}
	c.Summary = summarizeChanges(c.Changes)
	return c
}

func byName(servers []CatalogServer) map[string]CatalogServer {
	m := make(map[string]CatalogServer, len(servers))
	for _, s := range servers {
		m[s.Name] = s
	}
	return m
}

func redactAgain(s CatalogServer) CatalogServer {
	s.Remotes = slices.Clone(s.Remotes)
	for i, r := range s.Remotes {
		if u := RedactURL(r.URL); u != r.URL {
			s.Remotes[i].URL, s.Remotes[i].URLUnchanged = u, false
		}
	}
	return s
}

// compareServer pairs the remotes of one server. A remote is the same one when its index and its
// published URL are. One that moved is followed only by a URL that was published unchanged and is
// the only such one on both sides: two addresses can be one once redacted (SPEC.md, Changes).
func compareServer(before, after CatalogServer) []Change {
	pair := make([]int, len(after.Remotes)) // the index in before.Remotes, or -1
	used := make([]bool, len(before.Remotes))
	for i, a := range after.Remotes {
		pair[i] = -1
		for j, b := range before.Remotes {
			if !used[j] && b.Index == a.Index && b.URL == a.URL {
				pair[i], used[j] = j, true
				break
			}
		}
	}
	only := func(remotes []CatalogRemote, url string) int {
		found := -1
		for i, r := range remotes {
			if r.URL == url {
				if found >= 0 {
					return -1
				}
				found = i
			}
		}
		return found
	}
	for i, a := range after.Remotes {
		if pair[i] >= 0 || !a.URLUnchanged || only(after.Remotes, a.URL) < 0 {
			continue
		}
		if j := only(before.Remotes, a.URL); j >= 0 && !used[j] && before.Remotes[j].URLUnchanged {
			pair[i], used[j] = j, true
		}
	}

	var out []Change
	for i, a := range after.Remotes {
		na := side(after.Version, a)
		if pair[i] < 0 {
			out = append(out, Change{Name: after.Name, URL: a.URL, Change: ChangeAdded, After: na})
			continue
		}
		nb := side(before.Version, before.Remotes[pair[i]])
		if !sameJudgement(nb, na) {
			out = append(out, Change{Name: after.Name, URL: a.URL, Change: ChangeChanged, Before: nb, After: na})
		}
	}
	for j, b := range before.Remotes {
		if !used[j] {
			out = append(out, Change{Name: before.Name, URL: b.URL, Change: ChangeRemoved, Before: side(before.Version, b)})
		}
	}
	slices.SortStableFunc(out, func(x, y Change) int {
		return cmp.Or(strings.Compare(x.URL, y.URL), x.index()-y.index(), strings.Compare(x.Change, y.Change))
	})
	return out
}

func (c Change) index() int {
	if c.After != nil {
		return c.After.Index
	}
	return c.Before.Index
}

func side(version string, r CatalogRemote) *ChangeSide {
	return &ChangeSide{
		Index: r.Index, Version: version, Tier: r.Tier, RelativeTo: r.RelativeTo,
		UnconfirmedBy: r.UnconfirmedBy, WarningBy: r.WarningBy,
	}
}

// sameJudgement ignores the index and the version: neither is a change of what is said of a remote.
func sameJudgement(a, b *ChangeSide) bool {
	if a.Tier != b.Tier || a.UnconfirmedBy != b.UnconfirmedBy || a.WarningBy != b.WarningBy {
		return false
	}
	if a.RelativeTo == nil || b.RelativeTo == nil {
		return a.RelativeTo == b.RelativeTo
	}
	return *a.RelativeTo == *b.RelativeTo
}

func summarizeChanges(rows []Change) *ChangesSummary {
	s := &ChangesSummary{Tiers: []TierChange{}}
	counts := map[[2]string]int{}
	for _, c := range rows {
		var move [2]string
		if c.Before != nil {
			move[0] = c.Before.Tier
		}
		if c.After != nil {
			move[1] = c.After.Tier
		}
		counts[move]++
		switch c.Change {
		case ChangeAdded:
			s.Added++
		case ChangeRemoved:
			s.Removed++
		default:
			s.Changed++
		}
	}
	for _, from := range tierOrder {
		for _, to := range tierOrder {
			if n := counts[[2]string{from, to}]; n > 0 {
				s.Tiers = append(s.Tiers, TierChange{From: from, To: to, Remotes: n})
			}
		}
	}
	return s
}

// Encode writes c as the feed's files are. Rows that would take the file over the host's cap are
// left out, and said to be: a file that cannot be deployed would stop every publication until the
// one before it caught up, which it never would. The summary stays. A file that is over the cap even
// so is an error (ErrLimit), never returned to be published.
func (c *Changes) Encode() ([]byte, error) {
	encode := func() ([]byte, error) {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		err := enc.Encode(c)
		return buf.Bytes(), err
	}
	b, err := encode()
	if err != nil || len(b) <= MaxFileBytes {
		return b, err
	}
	c.Changes, c.Info.RowsOmitted = []Change{}, RowsTooLarge
	if b, err = encode(); err == nil && len(b) > MaxFileBytes {
		return nil, fmt.Errorf("%w: %s is %d bytes without its rows", ErrLimit, ChangesFile, len(b))
	}
	return b, err
}
