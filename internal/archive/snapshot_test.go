package archive

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/registry"
)

var snapKey = bytes.Repeat([]byte{9}, KeySize)

func snapVersions() []registry.Version {
	v := func(name, ver, at string, remotes ...string) registry.Version {
		out := registry.Version{Entry: registry.Entry{Name: name, Version: ver, Status: "active"}, PublishedAt: at}
		for _, u := range remotes {
			out.Remotes = append(out.Remotes, registry.Remote{Type: "streamable-http", URL: u})
		}
		return out
	}
	a2 := v("com.example/a", "2", "2026-12-02T00:00:00Z", "https://a.example.com/mcp?token=SNAPSECRET")
	a2.IsLatest = true
	return []registry.Version{
		v("com.example/a", "1", "2026-12-01T00:00:00Z", "https://a.example.com/mcp"),
		a2,
		v("com.example/none", "1", "2026-12-03T00:00:00Z"), // no remote
		v("com.example/late", "1", "2026-12-10T00:00:00Z", "https://late.example.com/mcp"),
	}
}

func newSnap(t *testing.T, captured string, cutoff string) *Snapshot {
	t.Helper()
	at, _ := time.Parse(time.RFC3339, captured)
	end, _ := time.Parse(time.RFC3339, cutoff)
	s, _, err := NewSnapshot(snapVersions(), "https://registry.example", at, end)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestNewSnapshotKeepsOrderAndLeavesOutTheCutoffAndAfter(t *testing.T) {
	at, _ := time.Parse(time.RFC3339, "2026-12-09T08:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-12-09T00:00:00Z")
	s, after, err := NewSnapshot(snapVersions(), "src", at, end)
	if err != nil || after != 1 {
		t.Fatalf("%d left out, %v", after, err)
	}
	n, none := s.Counts()
	if n != 3 || none != 1 || s.Versions[0].Version != "1" || s.Versions[1].Version != "2" || !s.Versions[1].IsLatest {
		t.Errorf("%d versions, %d without a remote, in order %v", n, none, s.Versions)
	}
	// A version at the cutoff exactly is left out too.
	end2, _ := time.Parse(time.RFC3339, "2026-12-02T00:00:00Z")
	if s2, _, _ := NewSnapshot(snapVersions(), "src", at, end2); len(s2.Versions) != 1 {
		t.Errorf("%d versions before 2026-12-02", len(s2.Versions))
	}
	bad := *s
	bad.Cutoff = "2026-12-02T00:00:00Z"
	if err := bad.Validate(); err == nil {
		t.Error("a version after the cutoff passed")
	}
}

func TestSnapshotIsSealedListedAndKeptApartFromTheRuns(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	// A run is archived first: its index must stay as it is.
	run := Run{GeneratedAt: "2026-12-05T03:17:00Z", RunID: "1", SpecVersion: "s"}
	if err := Add(ctx, store, FormRaw, run, []byte("first"), KeyID(snapKey)); err != nil {
		t.Fatal(err)
	}
	before, _ := store.Get(ctx, IndexKey)

	first := newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z")
	e, err := PutSnapshot(ctx, store, first, snapKey, false)
	if err != nil {
		t.Fatal(err)
	}
	if e.Path != "versions/20261209T080000Z.json.gz" || e.Versions != 3 || e.WithoutRemotes != 1 || e.Cutoff != "2026-12-09T00:00:00Z" {
		t.Errorf("entry %+v", e)
	}
	stored, err := store.Get(ctx, e.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !IsSealed(stored) || bytes.Contains(stored, []byte("SNAPSECRET")) || len(stored) != e.Size {
		t.Error("the object is not sealed")
	}
	if after, _ := store.Get(ctx, IndexKey); !bytes.Equal(before, after) {
		t.Error("the runs' index changed")
	}
	if _, err := os.Stat(filepath.Join(string(store), "runs", "20261205T031700Z.json.gz")); err != nil {
		t.Error("a run's object is gone")
	}
	got, ge, err := CurrentSnapshot(ctx, store, snapKey)
	if err != nil || ge != e || len(got.Versions) != 3 || got.Versions[1].Remotes[0].URL != "https://a.example.com/mcp?token=SNAPSECRET" {
		t.Fatalf("%+v %v", ge, err)
	}

	// The same snapshot again is nothing to do; another one is refused without --update.
	if _, err := PutSnapshot(ctx, store, first, snapKey, false); err != nil {
		t.Errorf("the same again: %v", err)
	}
	second := newSnap(t, "2026-12-10T08:00:00Z", "2026-12-09T00:00:00Z")
	second.Versions[0].Status = "deleted"
	if _, err := PutSnapshot(ctx, store, second, snapKey, false); err == nil || !strings.Contains(err.Error(), "explicit update") {
		t.Errorf("a second without update: %v", err)
	}
	if d := Compare(first, second); d != (Diff{Changed: 1}) {
		t.Errorf("diff %v", d)
	}
	// Not an older one, and not with another key (the runs' index has this one too).
	other := bytes.Repeat([]byte{1}, KeySize)
	if _, err := PutSnapshot(ctx, Dir(t.TempDir()), second, other, false); err != nil {
		t.Errorf("a new bucket: %v", err)
	}
	fresh := Dir(t.TempDir())
	if err := Add(ctx, fresh, FormRaw, run, []byte("first"), KeyID(snapKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := PutSnapshot(ctx, fresh, second, other, false); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("a first snapshot under another key than the runs': %v", err)
	}
	if _, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-08T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, true); err == nil {
		t.Error("an older snapshot was listed as the newest")
	}
	if _, err := PutSnapshot(ctx, store, second, bytes.Repeat([]byte{1}, KeySize), true); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("another key: %v", err)
	}
	if _, err := PutSnapshot(ctx, store, second, nil, true); err == nil {
		t.Error("stored without a key")
	}
	if _, err := PutSnapshot(ctx, store, second, snapKey, true); err != nil {
		t.Fatal(err)
	}
	idx, _ := ReadSnapshotIndex(ctx, store)
	if len(idx.Snapshots) != 2 || idx.KeyID != KeyID(snapKey) {
		t.Fatalf("%+v", idx)
	}
	cur, _, err := CurrentSnapshot(ctx, store, snapKey)
	if err != nil || cur.Versions[0].Status != "deleted" || cur.CapturedAt != "2026-12-10T08:00:00Z" {
		t.Errorf("current is not the update: %v", err)
	}
	// The first one is kept as it was.
	if old, err := store.Get(ctx, first2path(first)); err != nil || !IsSealed(old) {
		t.Errorf("the earlier snapshot: %v", err)
	}
	if _, _, err := CurrentSnapshot(ctx, store, bytes.Repeat([]byte{1}, KeySize)); err == nil {
		t.Error("opened with another key")
	}
	if _, _, err := CurrentSnapshot(ctx, store, nil); err == nil {
		t.Error("opened without a key")
	}
}

func first2path(s *Snapshot) string {
	e, _ := s.Entry(nil)
	return e.Path
}

func TestCurrentSnapshotChecksTheManifest(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	if _, _, err := CurrentSnapshot(ctx, store, snapKey); !errors.Is(err, ErrNoSnapshot) {
		t.Errorf("empty: %v", err)
	}
	e, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := store.Get(ctx, e.Path)
	for name, bad := range map[string][]byte{
		"truncated": stored[:len(stored)-1],
		"flipped":   append(append([]byte{}, stored[:len(stored)-1]...), stored[len(stored)-1]^1),
	} {
		if err := os.WriteFile(filepath.Join(string(store), filepath.FromSlash(e.Path)), bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := CurrentSnapshot(ctx, store, snapKey); err == nil {
			t.Errorf("%s object was accepted", name)
		}
	}
	// A manifest is data: a path that is not a snapshot's is never read.
	if err := os.WriteFile(filepath.Join(string(store), "versions", "index.json"),
		[]byte(`{"snapshotVersion":1,"keyId":"`+KeyID(snapKey)+`","snapshots":[{"path":"runs/x.json.gz","cutoff":"c","capturedAt":"c"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CurrentSnapshot(ctx, store, snapKey); err == nil || !strings.Contains(err.Error(), "not a snapshot") {
		t.Errorf("a foreign path: %v", err)
	}
}

// racingManifest is a store whose manifest another writer changes just before the first write of it.
type racingManifest struct {
	Dir
	other func()
}

func (r *racingManifest) Put(ctx context.Context, key string, body []byte, o PutOptions) error {
	if key == SnapshotIndexKey && r.other != nil {
		other := r.other
		r.other = nil
		other()
	}
	return r.Dir.Put(ctx, key, body, o)
}

func TestSnapshotManifestKeepsAnotherWritersEntry(t *testing.T) {
	ctx := context.Background()
	dir := Dir(t.TempDir())
	// Both write the first entry: the one that loses sees the other's and, without --update, stops.
	r := &racingManifest{Dir: dir, other: func() {
		if _, err := PutSnapshot(ctx, dir, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err != nil {
			t.Fatal(err)
		}
	}}
	_, err := PutSnapshot(ctx, r, newSnap(t, "2026-12-09T09:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false)
	if err == nil || !strings.Contains(err.Error(), "explicit update") {
		t.Errorf("the second writer: %v", err)
	}
	idx, _ := ReadSnapshotIndex(ctx, dir)
	if len(idx.Snapshots) != 1 || idx.Snapshots[0].CapturedAt != "2026-12-09T08:00:00Z" {
		t.Errorf("%+v", idx)
	}
}
