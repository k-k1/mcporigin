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
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/archive"
	"github.com/k-k1/mcporigin/internal/feed"
)

// publicArchiveURL is where the public form is served.
const publicArchiveURL = "https://archive.mcporigin.dev"

const redactedLimit = "judged from redacted inputs: the rows cannot reflect changes of the redaction rules, and can differ from the raw form's where redaction removed what a rule looks at"

// rejudgeSource opens what --from names: "r2", the private bucket with the raw form; an https URL,
// the public form; or a directory holding either.
func rejudgeSource(getenv func(string) string, from string) (archive.Reader, error) {
	switch {
	case from == "r2":
		if err := missingEnv(getenv, envArchiveAccount, envRawKey, envRawKeyID, envRawSecret); err != nil {
			return nil, err
		}
		s, err := r2Store(getenv, rawBucket, envRawKeyID, envRawSecret)
		if err != nil {
			return nil, err
		}
		return s, nil
	case strings.HasPrefix(from, "https://"):
		return archive.HTTP{Base: from, Client: &http.Client{Timeout: 5 * time.Minute}, UserAgent: userAgent}, nil
	case strings.Contains(from, "://"):
		return nil, fmt.Errorf("--from %s: only https", from)
	}
	if fi, err := os.Stat(from); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("--from %s: not r2, an https URL or a directory", from)
	}
	return archive.Dir(from), nil
}

// parseBound reads --since or --until: a time, or a date, which as an end includes its whole day.
func parseBound(s string, end bool) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		if end {
			t = t.Add(24*time.Hour - time.Second)
		}
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}

// previousSeries reads an earlier output: the rows to keep under the same rules, and the runs the
// archive has to have still. Only its absence means there is none; one that cannot be read is an
// error, or a failed request would switch that check off.
func previousSeries(ctx context.Context, from string) (*archive.Series, error) {
	if from == "" {
		return nil, nil
	}
	var b []byte
	var err error
	if strings.HasPrefix(from, "https://") {
		dir, file := path.Split(from)
		// Past any cache.
		file += "?t=" + strconv.FormatInt(time.Now().UnixNano(), 10)
		b, err = archive.HTTP{Base: dir, Client: &http.Client{Transport: historyTransport, Timeout: time.Minute}, UserAgent: userAgent}.Get(ctx, file)
	} else {
		b, err = os.ReadFile(from)
	}
	if errors.Is(err, archive.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var s archive.Series
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		return nil, fmt.Errorf("earlier series: %w", err)
	}
	return &s, nil
}

// rejudgeArgs are the flags of rejudge.
type rejudgeArgs struct {
	from, overlay, since, until, reuse, requireRow, out string
	allowMissing                                        bool
}

// runRejudge recomputes the series from the archive under this program's rules and the overlay
// (SPEC.md, History: current rules).
func runRejudge(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("rejudge", flag.ExitOnError)
	var a rejudgeArgs
	fs.StringVar(&a.from, "from", "r2", "the archive: r2 (the raw form, private), an https URL such as "+publicArchiveURL+" (the redacted form) or a directory")
	fs.StringVar(&a.overlay, "overlay", "overlay/organisations.json", "overlay file")
	fs.StringVar(&a.since, "since", "", "first run to judge (date or RFC 3339)")
	fs.StringVar(&a.until, "until", "", "last run to judge (date or RFC 3339)")
	fs.StringVar(&a.reuse, "reuse", "", "an earlier output (file or https URL): its rows are kept where the rules are the same, and its runs must be archived still")
	fs.BoolVar(&a.allowMissing, "allow-missing", false, "accept that runs of the earlier output are gone from the archive (removed on purpose)")
	fs.StringVar(&a.requireRow, "require-row", "", "a history row whose run must be in the archive")
	fs.StringVar(&a.out, "out", "data/history-current.json", "output file")
	_ = fs.Parse(args)
	if err := rejudge(ctx, os.Getenv, os.Stderr, a); err != nil {
		return fmt.Errorf("rejudge: %w", err)
	}
	return nil
}

func rejudge(ctx context.Context, getenv func(string) string, w io.Writer, a rejudgeArgs) error {
	src, err := rejudgeSource(getenv, a.from)
	if err != nil {
		return err
	}
	ov, rules, err := overlayAndRules(a.overlay)
	if err != nil {
		return err
	}
	o := archive.Options{Overlay: ov, Rules: rules, AllowMissing: a.allowMissing}
	if o.RawKey, err = rawKey(getenv); err != nil {
		return err
	}
	if o.Previous, err = previousSeries(ctx, a.reuse); err != nil {
		return err
	}
	if a.requireRow != "" {
		var row feed.HistoryRow
		if err := readJSON(a.requireRow, &row); err != nil {
			return err
		}
		o.Required = &archive.Run{GeneratedAt: row.GeneratedAt, RunID: row.RunID}
	}
	if o.Since, err = parseBound(a.since, false); err != nil {
		return fmt.Errorf("--since: %w", err)
	}
	if o.Until, err = parseBound(a.until, true); err != nil {
		return fmt.Errorf("--until: %w", err)
	}
	series, judged, err := archive.Rejudge(ctx, src, o)
	if err != nil {
		return err
	}
	b, err := series.Encode()
	if err != nil {
		return err
	}
	if err := writeFile(a.out, b); err != nil {
		return err
	}
	if series.Inputs == archive.FormRedacted {
		fmt.Fprintf(w, "rejudge: %s\n", redactedLimit)
	}
	fmt.Fprintf(w, "rejudge: %d rows in %s (%d judged, %d kept), spec %s\n", len(series.Rows), a.out, judged, len(series.Rows)-judged, rules.SpecVersion)
	return nil
}
