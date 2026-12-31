package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
)

// runProminence downloads the prominence list the shortlist and the overlay candidates are selected
// with (SPEC.md, Shortlist): two requests to Tranco. It writes only on success, so a failed download leaves
// the previous list, which publish uses while it is recent enough.
func runProminence(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("prominence", flag.ExitOnError)
	api := fs.String("api", prominence.DefaultAPI, "Tranco base URL")
	out := fs.String("out", "data/prominence.json", "output file")
	top := fs.Int("top", prominence.CandidateTop, "keep the domains ranked within this")
	_ = fs.Parse(args)

	l, err := prominence.Fetch(ctx, &http.Client{Timeout: 2 * time.Minute}, *api, userAgent, *top)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "prominence: %s list %s of %s, %d registrable domains within the top %d\n", l.Source, l.ID, l.Date, len(l.Ranks), l.Top)
	return writeJSON(*out, l)
}

// loadShortlist builds the shortlist, the overlay candidates and the GitHub accounts to ask about from the prominence list at path,
// or returns nils with a warning when there is no usable list: the rest of the feed is published
// either way. A nil declined excludes nothing.
func loadShortlist(path string, servers []feed.Server, ov *overlay.Overlay, declined []overlay.Declined, now time.Time, warn io.Writer) (*feed.Shortlist, *feed.Candidates, *feed.AccountCandidates) {
	var l prominence.List
	if err := readJSON(path, &l); err != nil {
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.Is(err, os.ErrNotExist):
			fmt.Fprintf(warn, "publish: warning: no prominence list at %s; shortlist not published\n", path)
		case errors.As(err, &typeErr):
			// The error quotes the value, which may be a rank.
			fmt.Fprintf(warn, "publish: warning: prominence list at %s has a value of the wrong type; shortlist not published\n", path)
		default:
			fmt.Fprintf(warn, "publish: warning: prominence list: %v; shortlist not published\n", err)
		}
		return nil, nil, nil
	}
	if err := l.Validate(); err != nil {
		fmt.Fprintf(warn, "publish: warning: %v; shortlist not published\n", err)
		return nil, nil, nil
	}
	if age, _ := l.Age(now); age > feed.ShortlistMaxListAge {
		fmt.Fprintf(warn, "publish: warning: prominence list %s is from %s, older than %d days; shortlist not published\n",
			l.ID, l.Date, int(feed.ShortlistMaxListAge.Hours()/24))
		return nil, nil, nil
	}
	// Candidates first: the cuts remove ranks from the list, and the shortlist's is the shallower.
	// A list cached by a run that downloaded less is used as deep as it goes, and says so.
	l.Cut(prominence.CandidateTop)
	if l.Top < prominence.CandidateTop {
		fmt.Fprintf(warn, "publish: warning: prominence list %s goes only to %d; overlay candidates stop there, not at %d\n",
			l.ID, l.Top, prominence.CandidateTop)
	}
	cands := feed.OverlayCandidates(servers, ov, declined, &l, now)
	accounts := feed.GitHubAccounts(servers, ov, declined, &l)
	// A failed download keeps the cached list, which may be deeper than the shortlist goes.
	l.Cut(prominence.Top)
	sl := feed.BuildShortlist(servers, ov, &l, now)
	return &sl, &cands, &accounts
}
