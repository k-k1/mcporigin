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
	"time"

	"github.com/k-k1/mcporigin/internal/archive"
	"github.com/k-k1/mcporigin/internal/registry"
)

// backfillCutoff is where the backfill ends, and so the cutoff of the snapshot the operations use:
// the first row the appended series has is of the day after (SPEC.md, History: backfill). A
// snapshot of another cutoff would shorten or lengthen the published range without anyone saying
// so, so capture, put and the rebuild of a run refuse it; --any-cutoff is for local checks.
var backfillCutoff = "2026-12-09T00:00:00Z"

// checkCutoff refuses a snapshot whose cutoff is not the backfill's.
func checkCutoff(cutoff string, anyCutoff bool) error {
	if anyCutoff {
		return nil
	}
	if a, err := time.Parse(time.RFC3339, cutoff); err == nil {
		if b, _ := time.Parse(time.RFC3339, backfillCutoff); a.Equal(b) {
			return nil
		}
	}
	return fmt.Errorf("the cutoff is not the backfill's, %s (--any-cutoff for a local check)", backfillCutoff)
}

// runSnapshot is the versions snapshot (SPEC.md, Archive, Versions snapshot): capture walks the
// Registry once, put stores the file in the raw archive, info says what the archive holds.
func runSnapshot(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("snapshot: capture|put|info")
	}
	var err error
	switch args[0] {
	case "capture":
		err = snapshotCapture(ctx, args[1:])
	case "put":
		err = snapshotPut(ctx, os.Getenv, os.Stdout, args[1:])
	case "info":
		err = snapshotInfo(ctx, os.Getenv, os.Stdout, args[1:])
	default:
		err = errors.New("capture|put|info")
	}
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	return nil
}

// snapshotCapture walks every version of the Registry, which takes about 22 minutes, and writes the
// versions published before --cutoff. The file holds the Registry's URLs as they are: it is private
// to the user (mode 0600), never committed or uploaded as an artifact, and not encrypted: put seals
// it with the archive's key.
func snapshotCapture(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("snapshot capture", flag.ExitOnError)
	base := fs.String("registry", registry.DefaultBaseURL, "registry base URL")
	cutoff := fs.String("cutoff", backfillCutoff, "the versions published before this time are kept (RFC 3339): the time the backfill ends at")
	anyCutoff := fs.Bool("any-cutoff", false, "accept a cutoff that is not the backfill's (a local check)")
	out := fs.String("out", "data/versions-snapshot.json.gz", "output file (private)")
	_ = fs.Parse(args)
	end, err := time.Parse(time.RFC3339, *cutoff)
	if err != nil {
		return errors.New("--cutoff is not a date and time")
	}
	if err := checkCutoff(*cutoff, *anyCutoff); err != nil {
		return err
	}
	c := &registry.Client{
		BaseURL:   *base,
		HTTP:      &http.Client{Timeout: 60 * time.Second},
		UserAgent: userAgent,
		PageDelay: 200 * time.Millisecond,
	}
	versions, err := c.ListVersions(ctx)
	if err != nil {
		return err
	}
	snap, after, err := archive.NewSnapshot(versions, *base, time.Now(), end)
	if err != nil {
		return err
	}
	object, err := archive.Encode(snap)
	if err != nil {
		return err
	}
	e, err := snap.Entry(object)
	if err != nil {
		return err
	}
	if err := writePrivate(*out, object); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "snapshot: %d versions walked, %d published at or after the cutoff left out\nsnapshot: %s\n", len(versions), after, e)
	return nil
}

// writePrivate writes a file only its user can read: it holds what the Registry holds, unredacted.
func writePrivate(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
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
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// rawArchive is the raw bucket, which needs the raw credentials, the account and the key and not
// the public bucket's: nothing else of the archive's environment is read. dir is a directory
// standing in for it (a dry run).
func rawArchive(getenv func(string) string, dir string) (archive.Store, []byte, error) {
	key, err := rawKey(getenv)
	if err != nil {
		return nil, nil, err
	}
	if key == nil {
		return nil, nil, fmt.Errorf("not set: %s (README, Archive)", envRawKey)
	}
	if dir != "" {
		return archive.Dir(dir), key, nil
	}
	if err := missingEnv(getenv, envArchiveAccount, envRawKeyID, envRawSecret); err != nil {
		return nil, nil, err
	}
	s, err := r2Store(getenv, rawBucket, envRawKeyID, envRawSecret)
	return s, key, err
}

// snapshotPut stores a captured file in the raw archive, sealed. A second one is stored only with
// --update.
func snapshotPut(ctx context.Context, getenv func(string) string, w io.Writer, args []string) error {
	fs := flag.NewFlagSet("snapshot put", flag.ExitOnError)
	file := fs.String("file", "data/versions-snapshot.json.gz", "file from snapshot capture")
	anyCutoff := fs.Bool("any-cutoff", false, "with --dir: accept a snapshot whose cutoff is not the backfill's")
	update := fs.Bool("update", false, "add a snapshot to an archive that has one: later deletions and status changes come in only so")
	dir := fs.String("dir", "", "dry run: store under this directory instead of R2")
	_ = fs.Parse(args)
	store, key, err := rawArchive(getenv, *dir)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(*file)
	if err != nil {
		return err
	}
	snap, err := archive.OpenSnapshot(nil, b)
	if err != nil {
		return fmt.Errorf("%s: %w", *file, err)
	}
	// The exception is for a directory standing in for the bucket: never for the real one, where a
	// range of its own would be refused by every later read and could not be updated away.
	if *anyCutoff && *dir == "" {
		return errors.New("--any-cutoff is for a dry run (--dir) only")
	}
	if err := checkCutoff(snap.Cutoff, *anyCutoff); err != nil {
		return err
	}
	// What the new one changes, for whoever reads the log. A current one that cannot be read does
	// not stop an update: it may be the reason for it.
	if prev, _, err := archive.CurrentSnapshot(ctx, store, key); err == nil {
		fmt.Fprintf(w, "snapshot: against the current one (captured %s): %s\n", prev.CapturedAt, archive.Compare(prev, snap))
	} else if !errors.Is(err, archive.ErrNoSnapshot) {
		fmt.Fprintf(w, "::warning::snapshot: the current snapshot cannot be compared: %v\n", err)
	}
	e, err := archive.PutSnapshot(ctx, store, snap, key, *update)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "snapshot: stored: %s\n", e)
	return nil
}

// snapshotInfo lists what the manifest says, which needs no key.
func snapshotInfo(ctx context.Context, getenv func(string) string, w io.Writer, args []string) error {
	fs := flag.NewFlagSet("snapshot info", flag.ExitOnError)
	dir := fs.String("dir", "", "read this directory instead of R2")
	_ = fs.Parse(args)
	var store archive.Reader
	if *dir != "" {
		store = archive.Dir(*dir)
	} else {
		if err := missingEnv(getenv, envArchiveAccount, envRawKeyID, envRawSecret); err != nil {
			return err
		}
		s, err := r2Store(getenv, rawBucket, envRawKeyID, envRawSecret)
		if err != nil {
			return err
		}
		store = s
	}
	idx, err := archive.ReadSnapshotIndex(ctx, store)
	if errors.Is(err, archive.ErrNotFound) {
		fmt.Fprintln(w, "snapshot: the archive lists no snapshot")
		return nil
	}
	if err != nil {
		return err
	}
	for i, e := range idx.Snapshots {
		cur := ""
		if i == len(idx.Snapshots)-1 {
			cur = " (current)"
		}
		fmt.Fprintf(w, "snapshot: %s%s\n", e, cur)
	}
	return nil
}
