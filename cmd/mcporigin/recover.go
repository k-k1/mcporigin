package main

import (
	"fmt"
	"path/filepath"

	"github.com/k-k1/mcporigin/internal/feed"
)

// recoveredRow counts a publication from its published files (SPEC.md, History: recovered rows):
// dir is the directory publish wrote, as a run's artifact keeps it, and runID that run.
func recoveredRow(dir, runID string) (feed.HistoryRow, error) {
	var none feed.HistoryRow
	if runID == "" {
		return none, fmt.Errorf("a recovered row names its run: --run-id is needed")
	}
	var info feed.Info
	if err := readJSON(filepath.Join(dir, feed.InfoFile), &info); err != nil {
		return none, err
	}
	var servers []feed.Server
	for n := range info.Pages {
		var page struct {
			Servers []feed.Server `json:"servers"`
		}
		if err := readJSON(filepath.Join(dir, feed.PagePath(n)), &page); err != nil {
			return none, err
		}
		servers = append(servers, page.Servers...)
	}
	if len(servers) != info.Servers {
		return none, fmt.Errorf("the pages hold %d servers, %s says %d", len(servers), feed.InfoFile, info.Servers)
	}
	var sl *feed.Shortlist
	if info.Shortlist != nil {
		sl = new(feed.Shortlist)
		if err := readJSON(filepath.Join(dir, feed.ShortlistFile), sl); err != nil {
			return none, err
		}
	}
	row := feed.Summarize(info, servers, sl)
	row.RunID, row.Recovered = runID, true
	return row, nil
}
