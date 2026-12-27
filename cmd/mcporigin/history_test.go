package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
)

func historyRow(at string) feed.HistoryRow {
	return feed.Summarize(feed.Info{GeneratedAt: at, SpecVersion: feed.SpecVersion}, nil, nil)
}

func encodedHistory(t *testing.T, times ...string) []byte {
	t.Helper()
	h := feed.NewHistory()
	for _, at := range times {
		next, _, err := h.Append(historyRow(at))
		if err != nil {
			t.Fatal(err)
		}
		h = next
	}
	b, err := h.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readHistory(t *testing.T, path string) *feed.History {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := feed.ParseHistory(b)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// serve answers every request with the status and body, and counts the requests.
func serve(t *testing.T, status int, body []byte) (string, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s.URL + "/v0/history.json", &n
}

func TestHistoryCommand(t *testing.T) {
	old := historyRetryWait
	historyRetryWait = 0
	t.Cleanup(func() { historyRetryWait = old })

	dir := t.TempDir()
	rowPath := filepath.Join(dir, "row.json")
	if err := writeJSON(rowPath, historyRow("2026-12-08T03:17:00Z")); err != nil {
		t.Fatal(err)
	}
	run := func(url, out string) error {
		return runHistory(context.Background(), []string{"-live", url, "-row", rowPath, "-out", out})
	}
	published := encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z")

	for name, tc := range map[string]struct {
		status int
		body   []byte
		rows   int
	}{
		"a 404 starts a series":       {404, []byte("<!DOCTYPE html>"), 1},
		"the row is appended":         {200, published, 3},
		"the same run is not":         {200, encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-08T03:17:00Z"), 2},
		"nor one older than the last": {200, encodedHistory(t, "2026-12-09T03:17:00Z"), 1},
	} {
		url, _ := serve(t, tc.status, tc.body)
		out := filepath.Join(dir, name, "history.json")
		if err := run(url, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := len(readHistory(t, out).Rows); got != tc.rows {
			t.Errorf("%s: %d rows, want %d", name, got, tc.rows)
		}
	}

	for name, tc := range map[string]struct {
		status   int
		body     []byte
		requests int32
	}{
		"a server error":  {500, nil, historyAttempts},
		"too many":        {429, nil, historyAttempts},
		"forbidden":       {403, nil, 1},
		"gone":            {410, nil, 1},
		"a redirect":      {302, nil, 1},
		"not the series":  {200, []byte("<!DOCTYPE html>"), 1},
		"an empty series": {200, []byte(`{"historyVersion":1,"license":"CC0-1.0","rows":[]}`), 1},
		"an empty body":   {200, nil, 1},
	} {
		url, n := serve(t, tc.status, tc.body)
		out := filepath.Join(dir, name, "history.json")
		if err := run(url, out); err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: a series was written", name)
		}
		if n.Load() != tc.requests {
			t.Errorf("%s: %d requests, want %d", name, n.Load(), tc.requests)
		}
	}

	// A redirect is not followed, whatever is at its end.
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Add(1)
		http.NotFound(w, r)
	}))
	defer target.Close()
	for name, h := range map[string]http.HandlerFunc{
		"redirect to a 404": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) },
		"a partial answer": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(published)
		},
		"a body cut short": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(published)+100))
			_, _ = w.Write(published)
		},
	} {
		s := httptest.NewServer(h)
		out := filepath.Join(dir, name, "history.json")
		if err := run(s.URL, out); err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: a series was written", name)
		}
		s.Close()
	}
	if followed.Load() != 0 {
		t.Error("a redirect was followed")
	}

	// A published series that lacks what the schema requires is neither appended to nor extended.
	damaged := bytes.ReplaceAll(published, []byte(`"s256":0,`), nil)
	url0, _ := serve(t, 200, damaged)
	if err := run(url0, filepath.Join(dir, "damaged.json")); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Errorf("appending to a damaged series: %v", err)
	}
	whole := filepath.Join(dir, "whole.json")
	if err := os.WriteFile(whole, published, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runHistory(context.Background(), []string{"-live", url0, "-verify", whole}); err == nil {
		t.Error("verified against a damaged series")
	}
	if err := os.WriteFile(whole, damaged, 0o644); err != nil {
		t.Fatal(err)
	}
	url404, _ := serve(t, 404, nil)
	if err := runHistory(context.Background(), []string{"-live", url404, "-verify", whole}); err == nil {
		t.Error("a damaged series verified for a first publication")
	}

	// A second attempt of a run: refused once its row is published, appended while it is not.
	retry := historyRow("2026-12-08T03:17:00Z")
	retry.RunID = "7"
	if err := writeJSON(rowPath, retry); err != nil {
		t.Fatal(err)
	}
	unpublished, _ := serve(t, 200, published)
	if err := run(unpublished, filepath.Join(dir, "retry.json")); err != nil {
		t.Errorf("a retry of a run that did not publish: %v", err)
	}
	first := historyRow("2026-12-07T09:00:00Z")
	first.RunID = "7"
	h, err := feed.ParseHistory(published)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err = h.Append(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Encode()
	if err != nil {
		t.Fatal(err)
	}
	after, _ := serve(t, 200, b)
	if err := run(after, filepath.Join(dir, "second.json")); !errors.Is(err, feed.ErrRunPublished) {
		t.Errorf("a retry of a run that published: %v", err)
	}

	// A host that cannot be reached is not a missing file.
	gone := httptest.NewServer(http.NotFoundHandler())
	url := gone.URL
	gone.Close()
	if err := run(url, filepath.Join(dir, "unreachable.json")); err == nil {
		t.Error("an unreachable host started a series")
	}
}

// After a deploy the series is waited for until the host serves the new one.
func TestHistoryPublished(t *testing.T) {
	old := historyRetryWait
	historyRetryWait = 0
	t.Cleanup(func() { historyRetryWait = old })

	before, after := encodedHistory(t, "2026-12-06T03:17:00Z"), encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z")
	built := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(built, after, 0o644); err != nil {
		t.Fatal(err)
	}
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if n.Add(1) < 3 {
			_, _ = w.Write(before)
			return
		}
		_, _ = w.Write(after)
	}))
	defer s.Close()
	if err := runHistory(context.Background(), []string{"-live", s.URL, "-published", built}); err != nil || n.Load() != 3 {
		t.Errorf("%v after %d requests", err, n.Load())
	}
	stale, _ := serve(t, 200, before)
	if err := runHistory(context.Background(), []string{"-live", stale, "-published", built}); err == nil {
		t.Error("a stale series passed for the deployed one")
	}
}

func TestHistoryVerify(t *testing.T) {
	dir := t.TempDir()
	built := filepath.Join(dir, "history.json")
	if err := os.WriteFile(built, encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		status int
		body   []byte
		want   string
	}{
		"nothing published": {404, nil, ""},
		"extends it":        {200, encodedHistory(t, "2026-12-06T03:17:00Z"), ""},
		"shorter than it":   {200, encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z", "2026-12-08T03:17:00Z"), "fewer"},
		"another series":    {200, encodedHistory(t, "2026-12-05T03:17:00Z"), "would change"},
		"unreadable":        {403, nil, "HTTP 403"},
	} {
		url, _ := serve(t, tc.status, tc.body)
		err := runHistory(context.Background(), []string{"-live", url, "-verify", built})
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The workflow keeps contents: read, appends before the site is assembled, checks again before the
// deploy, and lets no failure of the history step pass.
func TestWorkflowHistory(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	w := string(b)
	if !strings.Contains(w, "\npermissions:\n  contents: read\n") || strings.Contains(w, "git commit") || strings.Contains(w, "git push") {
		t.Error("the workflow must keep contents: read and commit nothing")
	}
	order := []string{"run: ./mcporigin publish", "run: ./mcporigin history --recovered history/recovered.json\n", "path: public/v0/history.json", "run: ./mcporigin site",
		"./mcporigin history --recovered history/recovered.json --verify dist/v0/history.json", "pages deploy dist", "./mcporigin history --published dist/v0/history.json"}
	last := -1
	for _, s := range order {
		i := strings.Index(w, s)
		if i <= last {
			t.Fatalf("%q is missing or out of order", s)
		}
		last = i
	}
	if !strings.Contains(w, "history --recovered history/recovered.json --verify dist/v0/history.json --pages-project mcporigin\n") {
		t.Error("the deploy must be checked against the production deployment's own files")
	}
	if !strings.Contains(w, "cp history/backfill.json public/v0/history-backfill.json\n") {
		t.Error("the backfilled rows are not published")
	}
	// The workflow of a run from before the history reads these names, and would deploy without it.
	if strings.Contains(w, "secrets.CLOUDFLARE_API_TOKEN") {
		t.Error("the deploy token is under the name older workflows read")
	}
	for _, name := range []string{"name: history-${{ github.run_attempt }}", "name: data-${{ github.run_attempt }}"} {
		if !strings.Contains(w, name) {
			t.Errorf("no artifact %q: a re-run cannot reuse a name", name)
		}
	}
	n := 0
	for _, s := range workflowSteps(t) {
		if !strings.Contains(s.Run, "mcporigin history") {
			continue
		}
		n++
		if s.ContinueOnError || strings.Contains(s.If, "always()") {
			t.Errorf("a history failure must stop the run: %+v", s)
		}
	}
	if n < 2 {
		t.Errorf("%d steps run history: the build and the deploy both do", n)
	}
}
