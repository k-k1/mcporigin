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
	"path/filepath"
	"strconv"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
)

const liveHistoryURL = siteOrigin + "/" + feed.HistoryFile

// historyTransport carries history's requests; tests replace it.
var historyTransport http.RoundTripper

// historyRetryWait is the pause before the next attempt; tests shorten it.
var historyRetryWait = 5 * time.Second

const historyAttempts = 3

// After a deploy the new series is waited for this many times, historyRetryWait apart (5 minutes).
const confirmAttempts = 60

// runHistory carries the published series on (SPEC.md, History): the live series plus the row
// publish wrote. With --verify it only checks, before a deploy, that a series extends the live one;
// with --published it waits, after a deploy, until that series is the live one.
func runHistory(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("history", flag.ExitOnError)
	live := fs.String("live", liveHistoryURL, "the published series")
	rowPath := fs.String("row", "data/history-row.json", "this run's row, from publish")
	out := fs.String("out", "public/"+feed.HistoryFile, "where to write the series")
	verify := fs.String("verify", "", "write nothing; fail unless this file extends the published series")
	published := fs.String("published", "", "write nothing; wait until the published series is this file")
	project := fs.String("pages-project", "", "with --verify: also hold the file to what this Cloudflare Pages project's production deployment serves")
	recoveredPath := fs.String("recovered", "", "rows counted later (a series), added where the published one lacks them")
	from := fs.String("from", "", "print the recovered row of the published files in this directory, and do nothing else")
	runID := fs.String("run-id", "", "with --from: the run that published them")
	_ = fs.Parse(args)

	if *from != "" {
		row, err := recoveredRow(*from, *runID)
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
		return json.NewEncoder(os.Stdout).Encode(row)
	}
	var recovered *feed.History
	if *recoveredPath != "" {
		b, err := os.ReadFile(*recoveredPath)
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
		if recovered, err = feed.ParseHistory(b); err != nil {
			return fmt.Errorf("history: %s: %w", *recoveredPath, err)
		}
	}
	// withRecovered is a published series as the next one has to carry it on.
	withRecovered := func(h *feed.History) (*feed.History, error) {
		if recovered == nil {
			return h, nil
		}
		return h.Recover(recovered)
	}

	client := &http.Client{
		Transport: historyTransport,
		Timeout:   60 * time.Second,
		// A redirect is not the series: it fails like any other unexpected status.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if *published != "" {
		return confirmHistory(ctx, client, *live, *published)
	}
	live0, err := fetchHistory(ctx, client, *live)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	prev, err := withRecovered(live0)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}

	if *verify != "" {
		b, err := os.ReadFile(*verify)
		if err != nil {
			return fmt.Errorf("history: %w", err)
		}
		next, err := feed.ParseHistory(b)
		if err != nil {
			return fmt.Errorf("history: %s: %w", *verify, err)
		}
		if err := feed.CheckExtends(prev, next); err != nil {
			return fmt.Errorf("history: refusing to publish %s: %w", *verify, err)
		}
		fmt.Fprintf(os.Stderr, "history: %s extends the published series (%d rows, %d published)\n", *verify, len(next.Rows), len(live0.Rows))
		if *project == "" {
			return nil
		}
		return verifyDeployment(ctx, client, *project, *verify, next, withRecovered)
	}

	var row feed.HistoryRow
	if err := readJSON(*rowPath, &row); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	next, appended, err := prev.Append(row)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := feed.CheckExtends(prev, next); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	b, err := next.Encode()
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := writeFile(*out, b); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	switch {
	case !appended:
		fmt.Fprintf(os.Stderr, "history: row of %s not appended (not later than the last row); %d rows in %s\n", row.GeneratedAt, len(next.Rows), *out)
	case len(live0.Rows) == 0:
		fmt.Fprintf(os.Stderr, "history: no published series (404); started one in %s\n", *out)
	default:
		fmt.Fprintf(os.Stderr, "history: %d rows in %s (%d bytes)\n", len(next.Rows), *out, len(b))
	}
	return nil
}

// verifyDeployment holds next to the series of the production deployment itself. The custom domain
// can still serve the one before after a run that ended without seeing its deploy served.
func verifyDeployment(ctx context.Context, client *http.Client, project, path string, next *feed.History, withRecovered func(*feed.History) (*feed.History, error)) error {
	base, err := productionDeployment(ctx, client, pagesAPI, os.Getenv("CLOUDFLARE_ACCOUNT_ID"), os.Getenv("CLOUDFLARE_API_TOKEN"), project)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	prev, err := fetchHistory(ctx, client, base+"/"+feed.HistoryFile)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	// A 404 for the series means something only where the deployment's other files are served.
	if len(prev.Rows) == 0 {
		if err := checkServed(ctx, client, base+"/"+feed.InfoFile); err != nil {
			return fmt.Errorf("history: %w", err)
		}
	}
	deployed := len(prev.Rows)
	if prev, err = withRecovered(prev); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := feed.CheckExtends(prev, next); err != nil {
		return fmt.Errorf("history: refusing to publish %s over %s: %w", path, base, err)
	}
	fmt.Fprintf(os.Stderr, "history: %s extends the series of %s (%d rows)\n", path, base, deployed)
	return nil
}

func checkServed(ctx context.Context, client *http.Client, url string) error {
	return withRetries(ctx, func() (bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return false, err
		}
		req.Header.Set("User-Agent", userAgent)
		res, err := client.Do(req)
		if err != nil {
			return true, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return res.StatusCode >= 500, fmt.Errorf("GET %s: HTTP %d", url, res.StatusCode)
		}
		return false, nil
	})
}

// confirmHistory waits until the host serves the series in path, so that the next run, which waits
// for this one to end, does not append to the series of the deploy before.
func confirmHistory(ctx context.Context, client *http.Client, url, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	want, err := feed.ParseHistory(b)
	if err != nil {
		return fmt.Errorf("history: %s: %w", path, err)
	}
	var last error
	for attempt := range confirmAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(historyRetryWait):
			}
		}
		got, _, err := fetchHistoryOnce(ctx, client, url)
		if err == nil && len(got.Rows) != len(want.Rows) {
			err = fmt.Errorf("it has %d rows, %d deployed", len(got.Rows), len(want.Rows))
		}
		if err == nil {
			err = feed.CheckExtends(want, got)
		}
		if err == nil {
			fmt.Fprintf(os.Stderr, "history: the published series is the deployed one (%d rows)\n", len(got.Rows))
			return nil
		}
		last = err
	}
	return fmt.Errorf("history: deployed, but %s does not serve the new series: %w", url, last)
}

// fetchHistory reads the published series. Only a 404 means there is none yet: any other failure,
// and a series that does not validate, is an error, never an empty series.
func fetchHistory(ctx context.Context, client *http.Client, url string) (h *feed.History, err error) {
	err = withRetries(ctx, func() (retry bool, err error) {
		h, retry, err = fetchHistoryOnce(ctx, client, url)
		return retry, err
	})
	if err != nil {
		return nil, err
	}
	return h, nil
}

// withRetries runs try again, up to historyAttempts times, while it says another attempt may help.
func withRetries(ctx context.Context, try func() (retry bool, err error)) error {
	var last error
	for attempt := range historyAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(historyRetryWait):
			}
		}
		retry, err := try()
		if err == nil {
			return nil
		}
		last = err
		if !retry {
			break
		}
	}
	return last
}

func fetchHistoryOnce(ctx context.Context, client *http.Client, url string) (h *feed.History, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	// Past any cache: a series one deploy old would drop that deploy's row.
	q := req.URL.Query()
	q.Set("t", strconv.FormatInt(time.Now().UnixNano(), 10))
	req.URL.RawQuery = q.Encode()
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Cache-Control", "no-cache")
	res, err := client.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound:
		return feed.NewHistory(), false, nil
	case res.StatusCode != http.StatusOK:
		retry = res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests
		return nil, retry, fmt.Errorf("GET %s: HTTP %d", url, res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, int64(feed.MaxFileBytes)+1))
	if err != nil {
		return nil, true, fmt.Errorf("GET %s: %w", url, err)
	}
	if len(b) > feed.MaxFileBytes {
		return nil, false, errors.New("the published series is larger than the host serves")
	}
	h, err = feed.ParseHistory(b)
	if err != nil {
		return nil, false, fmt.Errorf("GET %s: %w", url, err)
	}
	return h, false, nil
}

// writeFile writes through a temporary file, as writeJSON does.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	// CreateTemp makes it private; a published file is not.
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
