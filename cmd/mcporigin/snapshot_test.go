package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/archive"
)

// The raw bucket, kept apart from the runs' own objects: its key is versions/index.json.
const snapIndex = rawPath + "versions/index.json"

// useCutoff makes the cutoff of the fixture snapshots the backfill's.
func useCutoff(t *testing.T) {
	t.Helper()
	old := backfillCutoff
	backfillCutoff = "2026-12-05T00:00:00Z"
	t.Cleanup(func() { backfillCutoff = old })
}

func TestSnapshotThroughTheRawBucket(t *testing.T) {
	useCutoff(t)
	ctx := context.Background()
	buckets := newBuckets()
	server := httptest.NewServer(buckets)
	defer server.Close()
	defer func(f func(string) string) { archiveEndpoint = f }(archiveEndpoint)
	archiveEndpoint = func(string) string { return server.URL }

	// The runs' index is there already, and has to stay as it is.
	key, _ := archive.ParseKey(testRawKey)
	runIndex := []byte(`{"archiveVersion":1,"form":"raw","keyId":"` + archive.KeyID(key) + `","runs":[]}`)
	buckets.objects[rawPath+"index.json"] = runIndex

	env := fullEnv()
	getenv := func(k string) string { return env[k] }
	snap := snapshotFile(t, nil)

	var out bytes.Buffer
	put := func(args ...string) error {
		out.Reset()
		return snapshotPut(ctx, getenv, &out, append([]string{"--file", snap}, args...))
	}
	if err := put(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "4 versions (1 without a remote)") {
		t.Errorf("put said %q", out.String())
	}
	if !bytes.Equal(buckets.objects[rawPath+"index.json"], runIndex) {
		t.Error("the runs' index was written")
	}
	for path, b := range buckets.objects {
		if strings.Contains(path, "/versions/") && strings.HasSuffix(path, ".gz") {
			if !archive.IsSealed(b) || bytes.Contains(b, []byte("SNAPSECRET")) {
				t.Errorf("%s is not sealed", path)
			}
		}
		if strings.Contains(path, "/versions/") && buckets.caching[path] != "private, no-store" {
			t.Errorf("%s: Cache-Control %q", path, buckets.caching[path])
		}
	}
	if len(buckets.objects[pubPath+"index.json"]) != 0 || len(buckets.objects) != 4 {
		t.Errorf("the public bucket, or too much, was written: %d objects", len(buckets.objects))
	}

	// The same file again is nothing to do; a newer capture is stored only with --update, whose
	// ETag handling is the weak-ETag trap of #97: the fake answers a gzip request with a weak one.
	if err := put(); err != nil {
		t.Errorf("again: %v", err)
	}
	snap2 := snapshotFile(t, func(s *archive.Snapshot) {
		s.CapturedAt = "2026-12-10T08:00:00Z"
		s.Versions[0].Status = "deleted"
	})
	if err := snapshotPut(ctx, getenv, &out, []string{"--file", snap2}); err == nil || !strings.Contains(err.Error(), "explicit update") {
		t.Errorf("a second without --update: %v", err)
	}
	out.Reset()
	if err := snapshotPut(ctx, getenv, &out, []string{"--file", snap2, "--update"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "0 added, 0 removed, 1 changed") {
		t.Errorf("update said %q", out.String())
	}
	var idx archive.SnapshotIndex
	if err := json.Unmarshal(buckets.objects[snapIndex], &idx); err != nil || len(idx.Snapshots) != 2 {
		t.Fatalf("manifest: %d snapshots, %v", len(idx.Snapshots), err)
	}

	if buckets.unconditional != 0 {
		t.Errorf("%d PUTs had no condition", buckets.unconditional)
	}
	if !strings.Contains(string(buckets.objects[rawPath+"key-id.json"]), `"keyId"`) {
		t.Error("no key marker")
	}

	// info needs no key and prints no secret.
	out.Reset()
	noKey := map[string]string{"ARCHIVE_R2_ACCOUNT_ID": env["ARCHIVE_R2_ACCOUNT_ID"], "ARCHIVE_RAW_ACCESS_KEY_ID": env["ARCHIVE_RAW_ACCESS_KEY_ID"], "ARCHIVE_RAW_SECRET_ACCESS_KEY": env["ARCHIVE_RAW_SECRET_ACCESS_KEY"]}
	if err := snapshotInfo(ctx, func(k string) string { return noKey[k] }, &out, nil); err != nil || strings.Count(out.String(), "captured") != 2 || !strings.Contains(out.String(), "(current)") {
		t.Errorf("info: %q, %v", out.String(), err)
	}

	// backfill --archive rebuilds from the current one, and equals a rebuild of the file.
	fromR2 := filepath.Join(t.TempDir(), "r2.json")
	if err := backfillRun(ctx, getenv, &out, []string{"--archive", "--overlay", overlayFile, "--commit", "c", "--out", fromR2}); err != nil {
		t.Fatal(err)
	}
	fromFile := filepath.Join(t.TempDir(), "file.json")
	if err := backfillRun(ctx, noEnv, &out, []string{"--snapshot", snap2, "--overlay", overlayFile, "--commit", "c", "--out", fromFile}); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(fromR2)
	b, _ := os.ReadFile(fromFile)
	if len(a) == 0 || !bytes.Equal(a, b) {
		t.Error("the archive's snapshot and the file give different series")
	}
	// A sealed file is opened with the key.
	sealed := filepath.Join(t.TempDir(), "sealed")
	if err := os.WriteFile(sealed, buckets.objects[rawPath+idx.Snapshots[1].Path], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backfillRun(ctx, noEnv, &out, []string{"--snapshot", sealed, "--overlay", overlayFile, "--out", filepath.Join(t.TempDir(), "x.json")}); err == nil {
		t.Error("a sealed file was read without the key")
	}
	if err := backfillRun(ctx, getenv, &out, []string{"--snapshot", sealed, "--overlay", overlayFile, "--commit", "c", "--out", filepath.Join(t.TempDir(), "x.json")}); err != nil {
		t.Errorf("sealed file with the key: %v", err)
	}
}

func TestSnapshotRefusals(t *testing.T) {
	useCutoff(t)
	ctx := context.Background()
	buckets := newBuckets()
	server := httptest.NewServer(buckets)
	defer server.Close()
	defer func(f func(string) string) { archiveEndpoint = f }(archiveEndpoint)
	archiveEndpoint = func(string) string { return server.URL }
	snap := snapshotFile(t, nil)

	// Anything missing is named, and no value is printed.
	for name := range fullEnv() {
		if name == "ARCHIVE_ENABLED" || strings.HasPrefix(name, "ARCHIVE_PUBLIC") {
			continue // the public bucket's credentials and the switch are not this command's
		}
		env := fullEnv()
		delete(env, name)
		err := snapshotPut(ctx, func(k string) string { return env[k] }, new(bytes.Buffer), []string{"--file", snap})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	// Not the key the archive is sealed with: nothing is written over it.
	env := fullEnv()
	getenv := func(k string) string { return env[k] }
	if err := snapshotPut(ctx, getenv, new(bytes.Buffer), []string{"--file", snap}); err != nil {
		t.Fatal(err)
	}
	before := len(buckets.objects)
	env["ARCHIVE_RAW_KEY"] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	var out bytes.Buffer
	err := snapshotPut(ctx, getenv, &out, []string{"--file", snap, "--update"})
	if err == nil || len(buckets.objects) != before || strings.Contains(err.Error()+out.String(), env["ARCHIVE_RAW_KEY"]) {
		t.Errorf("another key: %v (%d objects, was %d)", err, len(buckets.objects), before)
	}
	if err := backfillRun(ctx, getenv, &out, []string{"--archive", "--overlay", overlayFile, "--out", filepath.Join(t.TempDir(), "x.json")}); err == nil {
		t.Error("rebuilt with another key")
	}
	// An archive with no snapshot says so.
	empty := newBuckets()
	server2 := httptest.NewServer(empty)
	defer server2.Close()
	archiveEndpoint = func(string) string { return server2.URL }
	env = fullEnv()
	err = backfillRun(ctx, getenv, &out, []string{"--archive", "--overlay", overlayFile, "--out", filepath.Join(t.TempDir(), "x.json")})
	if err == nil || !strings.Contains(err.Error(), "no versions snapshot") {
		t.Errorf("no snapshot: %v", err)
	}
}

// The backfill's range is the program's, not an input: another cutoff is refused where it would be
// stored or published.
func TestSnapshotCutoffIsTheBackfills(t *testing.T) {
	ctx := context.Background()
	snap := snapshotFile(t, nil) // cutoff 2026-12-05, which is not the backfill's
	env := fullEnv()
	getenv := func(k string) string { return env[k] }
	dir := t.TempDir()
	var out bytes.Buffer
	if err := snapshotPut(ctx, getenv, &out, []string{"--file", snap, "--dir", dir}); err == nil || !strings.Contains(err.Error(), "cutoff") {
		t.Errorf("put: %v", err)
	}
	if err := snapshotCapture(ctx, []string{"--cutoff", "2026-12-08T00:00:00Z", "--out", filepath.Join(t.TempDir(), "x")}); err == nil || !strings.Contains(err.Error(), "cutoff") {
		t.Errorf("capture: %v", err)
	}
	if err := snapshotPut(ctx, getenv, &out, []string{"--file", snap, "--dir", dir, "--any-cutoff"}); err != nil {
		t.Fatal(err)
	}
	// The exception is for a directory, never for the real bucket.
	if err := snapshotPut(ctx, getenv, &out, []string{"--file", snap, "--any-cutoff"}); err == nil || !strings.Contains(err.Error(), "--dir") {
		t.Errorf("--any-cutoff without --dir: %v", err)
	}
	if err := backfillRun(ctx, getenv, &out, []string{"--archive", "--any-cutoff", "--overlay", overlayFile, "--out", filepath.Join(t.TempDir(), "y")}); err == nil || !strings.Contains(err.Error(), "--archive-dir") {
		t.Errorf("--any-cutoff with --archive: %v", err)
	}
	x := filepath.Join(t.TempDir(), "x.json")
	if err := backfillRun(ctx, getenv, &out, []string{"--archive-dir", dir, "--overlay", overlayFile, "--out", x}); err == nil || !strings.Contains(err.Error(), "cutoff") {
		t.Errorf("rebuild from the archive: %v", err)
	}
	if _, err := os.Stat(x); err == nil {
		t.Error("a file was written")
	}
	// A file given by hand is for local checks: it is not held to it.
	if err := backfillRun(ctx, getenv, &out, []string{"--snapshot", snap, "--overlay", overlayFile, "--out", x}); err != nil {
		t.Errorf("local file: %v", err)
	}
}
