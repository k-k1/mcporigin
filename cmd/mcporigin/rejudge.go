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
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/archive"
)

// publicArchiveURL is where the public form is served.
const publicArchiveURL = "https://archive.mcporigin.dev"

const redactedLimit = "judged from redacted inputs: the rows cannot reflect changes of the redaction rules, and can differ from the raw form's where redaction removed what a rule looks at"

// rejudgeSource opens what --from names: "r2", the private bucket with the raw form; an https URL,
// the public form; or a directory holding either.
func rejudgeSource(getenv func(string) string, from string) (archive.Reader, error) {
	switch {
	case from == "r2":
		if err := missingEnv(getenv, envArchiveAccount, envRawBucket, envRawKeyID, envRawSecret); err != nil {
			return nil, err
		}
		return r2Store(getenv, envRawBucket, envRawKeyID, envRawSecret), nil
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

// previousSeries reads an earlier output, to take the rows it has under the same rules. It is
// derived data, so one that cannot be read is only a reason to judge everything again.
func previousSeries(ctx context.Context, w io.Writer, from string) *archive.Series {
	if from == "" {
		return nil
	}
	var b []byte
	var err error
	if strings.HasPrefix(from, "https://") {
		dir, file := path.Split(from)
		b, err = archive.HTTP{Base: dir, Client: &http.Client{Timeout: time.Minute}, UserAgent: userAgent}.Get(ctx, file)
	} else {
		b, err = os.ReadFile(from)
	}
	var s archive.Series
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		if !errors.Is(err, archive.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(w, "rejudge: earlier series not used: %v\n", err)
		}
		return nil
	}
	return &s
}

// runRejudge recomputes the series from the archive under this program's rules and the overlay
// (SPEC.md, History: current rules).
func runRejudge(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("rejudge", flag.ExitOnError)
	from := fs.String("from", "r2", "the archive: r2 (the raw form, private), an https URL such as "+publicArchiveURL+" (the redacted form) or a directory")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	since := fs.String("since", "", "first run to judge (date or RFC 3339)")
	until := fs.String("until", "", "last run to judge (date or RFC 3339)")
	reuse := fs.String("reuse", "", "an earlier output (file or https URL) whose rows are kept where the rules are the same")
	out := fs.String("out", "data/history-current.json", "output file")
	_ = fs.Parse(args)
	if err := rejudge(ctx, os.Getenv, os.Stderr, *from, *ovPath, *since, *until, *reuse, *out); err != nil {
		return fmt.Errorf("rejudge: %w", err)
	}
	return nil
}

func rejudge(ctx context.Context, getenv func(string) string, w io.Writer, from, ovPath, since, until, reuse, out string) error {
	src, err := rejudgeSource(getenv, from)
	if err != nil {
		return err
	}
	ov, rules, err := overlayAndRules(ovPath)
	if err != nil {
		return err
	}
	o := archive.Options{Overlay: ov, Rules: rules, Previous: previousSeries(ctx, w, reuse)}
	if o.Since, err = parseBound(since, false); err != nil {
		return fmt.Errorf("--since: %w", err)
	}
	if o.Until, err = parseBound(until, true); err != nil {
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
	if err := writeFile(out, b); err != nil {
		return err
	}
	if series.Inputs == archive.FormRedacted {
		fmt.Fprintf(w, "rejudge: %s\n", redactedLimit)
	}
	fmt.Fprintf(w, "rejudge: %d rows in %s (%d judged, %d kept), spec %s\n", len(series.Rows), out, judged, len(series.Rows)-judged, rules.SpecVersion)
	return nil
}
