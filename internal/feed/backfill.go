package feed

import (
	"slices"
	"time"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registry"
)

// HistorySourceBackfill is the source of a row put together long after its day, from the times the
// Registry keeps for each version (SPEC.md, History: backfill).
const HistorySourceBackfill = "backfill"

// BackfillFile is where the backfilled rows are published, a series of its own.
const BackfillFile = "v0/history-backfill.json"

// Backfill returns a row for each of times, which are in order: the Registry as it was then, judged
// by this version's rules and ov. info gives the rules' version and the overlay's commit. Nothing
// that needs a reading is counted.
func Backfill(info Info, versions []registry.Version, ov *overlay.Overlay, times []time.Time) ([]HistoryRow, error) {
	type version struct {
		v               *registry.Version
		published       time.Time
		statusChanged   time.Time
		judged, assumed []Server // as the Registry has its status now, and as active
		done, doneA     bool
	}
	byName := map[string][]*version{}
	var names []string
	for i := range versions {
		v := &version{v: &versions[i]}
		var err error
		if v.published, err = time.Parse(time.RFC3339, v.v.PublishedAt); err != nil {
			return nil, err
		}
		if v.v.StatusChangedAt != "" {
			if v.statusChanged, err = time.Parse(time.RFC3339, v.v.StatusChangedAt); err != nil {
				return nil, err
			}
		}
		if byName[v.v.Name] == nil {
			names = append(names, v.v.Name)
		}
		byName[v.v.Name] = append(byName[v.v.Name], v)
	}
	slices.Sort(names)

	var rows []HistoryRow
	for _, t := range times {
		var servers []Server
		assumed := 0
		for _, name := range names {
			// The latest then: the Registry's latest now if it was out, else the newest that was.
			var then *version
			for _, v := range byName[name] {
				if v.published.After(t) {
					continue
				}
				if v.v.IsLatest {
					then = v
					break
				}
				if then == nil || v.published.After(then.published) {
					then = v
				}
			}
			if then == nil {
				continue
			}
			// A status set after t says nothing of the one before it: it is taken to have been active.
			later := then.statusChanged.After(t)
			judged, done := &then.judged, &then.done
			if later {
				judged, done = &then.assumed, &then.doneA
			}
			if !*done {
				e := then.v.Entry
				if later {
					e.Status = "active"
				}
				*judged, *done = Build([]registry.Entry{e}, ov, nil), true
			}
			if later && len(*judged) > 0 {
				assumed++
			}
			servers = append(servers, *judged...)
		}
		info.GeneratedAt = t.UTC().Format(time.RFC3339)
		row := Summarize(info, servers, nil)
		row.Source, row.StatusAssumed, row.OverlaySHA256 = HistorySourceBackfill, &assumed, info.Overlay.SHA256
		a := row.Active
		a.Tiers, a.UnconfirmedBy, a.Auth, a.OAuth, a.Read, a.NotRead = nil, nil, nil, nil, nil, nil
		delete(a.Facts, "R")
		delete(a.Facts, "O")
		rows = append(rows, row)
	}
	return rows, nil
}
