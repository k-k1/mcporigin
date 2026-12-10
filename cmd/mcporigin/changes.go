package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
)

// changesBudget bounds all the reads of what is published together, so that a host that does not
// answer costs the comparison and little of the run's time. Tests shorten it.
var changesBudget = 3 * time.Minute

var errNotFound = errors.New("HTTP 404")

// runChanges writes changes.json and changes.atom (SPEC.md, Changes) from the publication publish
// wrote and the one that is live. Nothing about the live one fails the command: what cannot be read
// is said in the files.
func runChanges(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("changes", flag.ExitOnError)
	public := fs.String("public", "public", "the publication publish wrote, where the two files are added")
	live := fs.String("live", siteOrigin, "where the publication before is served")
	out := fs.String("out", "", "where to add the two files, as under the publication (default: --public)")
	_ = fs.Parse(args)
	if *out == "" {
		*out = *public
	}

	cur, err := feed.ReadPublication(func(path string) ([]byte, error) {
		return os.ReadFile(filepath.Join(*public, filepath.FromSlash(path)))
	})
	if err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	client := &http.Client{
		Timeout: 60 * time.Second,
		// A redirect is not the file: it fails like any other unexpected status.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	reads, cancel := context.WithTimeout(ctx, changesBudget)
	defer cancel()
	// The feed first: it is one small file, which a slow catalog must not leave without time.
	prevAtom := liveAtom(reads, client, *live)
	changes := compareWithLive(reads, client, *live, cur)
	if changes.Info.Compared && prevAtom != nil {
		prevAtom = atomOf(reads, client, *live, prevAtom, changes.Info.Previous.GeneratedAt)
	}
	b, err := changes.Encode()
	if err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	if err := writeFile(filepath.Join(*out, filepath.FromSlash(feed.ChangesFile)), b); err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	if changes.Info.RowsOmitted != "" {
		fmt.Fprintf(os.Stderr, "::warning::changes: the rows would take %s over %d bytes; it has the counts only\n", feed.ChangesFile, feed.MaxFileBytes)
	}
	if s := changes.Summary; s != nil {
		fmt.Fprintf(os.Stderr, "changes: since %s: %d changed, %d added, %d removed (%d bytes)\n",
			changes.Info.Previous.GeneratedAt, s.Changed, s.Added, s.Removed, len(b))
	}

	atom, err := feed.NextAtom(prevAtom, changes, siteOrigin)
	if err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	if err := writeFile(filepath.Join(*out, filepath.FromSlash(feed.AtomFile)), atom); err != nil {
		return fmt.Errorf("changes: %w", err)
	}
	return nil
}

func compareWithLive(ctx context.Context, client *http.Client, base string, cur *feed.Publication) *feed.Changes {
	var prev *feed.Publication
	var noPublication bool
	err := withRetries(ctx, func() (bool, error) {
		var err error
		prev, err = feed.ReadPublication(func(path string) ([]byte, error) {
			b, err := fetchLive(ctx, client, base+path)
			// Only a missing origin.json says there is no publication; a missing part says that the
			// one there is cannot be read.
			noPublication = path == "/"+feed.InfoFile && errors.Is(err, errNotFound)
			return b, err
		})
		// A deploy between two reads: another try reads the new one.
		return errors.Is(err, feed.ErrMixed), err
	})
	switch {
	case noPublication:
		fmt.Fprintf(os.Stderr, "::warning::changes: nothing is published at %s (404); no comparison\n", base)
		return feed.NotCompared(cur.Info, feed.NoPreviousPublication)
	case err == nil && (len(prev.Servers) == 0 || prev.Info.Remotes == 0):
		err = errors.New("it has no servers or no remotes")
		fallthrough
	case err != nil:
		fmt.Fprintf(os.Stderr, "::warning::changes: the publication before cannot be read; no comparison: %v\n", err)
		return feed.NotCompared(cur.Info, feed.PreviousUnreadable)
	}
	return feed.Compare(prev, cur)
}

// liveAtom is the published feed, or nil when it cannot be carried on: the feed then starts again,
// which loses old summaries and nothing else.
func liveAtom(ctx context.Context, client *http.Client, base string) *feed.Atom {
	b, err := fetchLive(ctx, client, base+"/"+feed.AtomFile)
	if errors.Is(err, errNotFound) {
		fmt.Fprintf(os.Stderr, "changes: no published %s (404); starting one\n", feed.AtomFile)
		return nil
	}
	if err == nil {
		var a *feed.Atom
		if a, err = feed.ParseAtom(b, siteOrigin); err == nil {
			return a
		}
	}
	fmt.Fprintf(os.Stderr, "::warning::changes: the published %s cannot be read; its entries are dropped: %v\n", feed.AtomFile, err)
	return nil
}

// atomOf returns the published feed that ends at the publication compared with, whose time is at.
// The two are read apart, so a cache or a deploy in between can give the feed of another one,
// which would lose an entry or take one that was withdrawn: it is read again, and then dropped.
func atomOf(ctx context.Context, client *http.Client, base string, a *feed.Atom, at string) *feed.Atom {
	err := withRetries(ctx, func() (bool, error) {
		if a == nil {
			a = liveAtom(ctx, client, base)
		}
		if a == nil {
			return false, errors.New("it cannot be read again")
		}
		if newest := a.Entries[0].Updated; newest != at {
			a = nil
			return true, fmt.Errorf("its newest entry is of %s, the publication compared with of %s", newest, at)
		}
		return false, nil
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "::warning::changes: the published %s is dropped: %v\n", feed.AtomFile, err)
		return nil
	}
	return a
}

// fetchLive reads one published file, past any cache, retrying what another attempt may mend.
func fetchLive(ctx context.Context, client *http.Client, url string) (body []byte, err error) {
	err = withRetries(ctx, func() (bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return false, err
		}
		q := req.URL.Query()
		q.Set("t", strconv.FormatInt(time.Now().UnixNano(), 10))
		req.URL.RawQuery = q.Encode()
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Cache-Control", "no-cache")
		res, err := client.Do(req)
		if err != nil {
			return true, err
		}
		defer res.Body.Close()
		switch {
		case res.StatusCode == http.StatusNotFound:
			return false, fmt.Errorf("GET %s: %w", url, errNotFound)
		case res.StatusCode != http.StatusOK:
			return res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests, fmt.Errorf("GET %s: HTTP %d", url, res.StatusCode)
		}
		body, err = io.ReadAll(io.LimitReader(res.Body, int64(feed.MaxFileBytes)+1))
		if err != nil {
			return true, fmt.Errorf("GET %s: %w", url, err)
		}
		if len(body) > feed.MaxFileBytes {
			return false, fmt.Errorf("GET %s: larger than the host serves", url)
		}
		return false, nil
	})
	return body, err
}
