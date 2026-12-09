package archive

import (
	"bytes"
	"context"
	"encoding/json"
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
	if _, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-09T07:00:00Z", "2026-12-09T00:00:00Z"), snapKey, true); err == nil {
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
	// A manifest is data: a path that is not a snapshot's is never read, and nothing of it is
	// printed that was not checked.
	h := strings.Repeat("a", 64)
	manifest := func(entry string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(string(store), "versions", "index.json"),
			[]byte(`{"snapshotVersion":1,"keyId":"`+KeyID(snapKey)+`","snapshots":[`+entry+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manifest(`{"path":"runs/SECRETPATH.json.gz","cutoff":"2026-12-09T00:00:00Z","capturedAt":"2026-12-09T08:00:00Z","sha256":"` + h + `","size":5,"versions":1}`)
	if _, _, err := CurrentSnapshot(ctx, store, snapKey); err == nil || strings.Contains(err.Error(), "SECRETPATH") || !strings.Contains(err.Error(), "path is not a snapshot") {
		t.Errorf("a foreign path: %v", err)
	}
	manifest(`{"path":"` + e.Path + `","cutoff":"SECRETCUT","capturedAt":"2026-12-09T08:00:00Z","sha256":"SECRETSUM","size":5,"versions":1}`)
	if _, err := ReadSnapshotIndex(ctx, store); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("an unchecked value: %v", err)
	}
}

// A plain object that the manifest describes truthfully is not the archive's: the stored one is
// sealed or it is not read.
func TestCurrentSnapshotRefusesAnUnsealedObject(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	snap := newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z")
	plain, _ := Encode(snap)
	e, _ := snap.Entry(plain)
	if err := store.Put(ctx, e.Path, plain, PutOptions{}); err != nil {
		t.Fatal(err)
	}
	idx := SnapshotIndex{SnapshotVersion: 1, KeyID: KeyID(snapKey), Snapshots: []SnapshotEntry{e}}
	b, _ := json.Marshal(idx)
	if err := store.Put(ctx, SnapshotIndexKey, b, PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CurrentSnapshot(ctx, store, snapKey); err == nil || !strings.Contains(err.Error(), "sealed") {
		t.Errorf("a plain object was used: %v", err)
	}
}

func TestValidateSaysNothingOfTheRegistrysValues(t *testing.T) {
	s := newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z")
	s.Versions[1].Name, s.Versions[1].PublishedAt = "com.example/SECRETNAME", "SECRETTIME https://x/?token=T"
	if err := s.Validate(); err == nil || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "example") {
		t.Errorf("%v", err)
	}
	at, _ := time.Parse(time.RFC3339, "2026-12-09T08:00:00Z")
	end, _ := time.Parse(time.RFC3339, "2026-12-10T00:00:00Z")
	if _, _, err := NewSnapshot(snapVersions(), "src", at, end); err == nil {
		t.Error("a cutoff after the capture was accepted")
	}
	v := snapVersions()
	v[0].PublishedAt = "SECRETTIME"
	end2, _ := time.Parse(time.RFC3339, "2026-12-09T00:00:00Z")
	if _, _, err := NewSnapshot(v, "src", at, end2); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("%v", err)
	}
}

func TestUpdateKeepsTheCutoff(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	if _, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err != nil {
		t.Fatal(err)
	}
	if _, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-10T08:00:00Z", "2026-12-08T00:00:00Z"), snapKey, true); err == nil || !strings.Contains(err.Error(), "cutoff") {
		t.Errorf("an update with another cutoff: %v", err)
	}
}

// The runs' index and the snapshots' manifest are two objects: one key for both, whichever comes
// first, and two writers with two keys on an empty bucket do not both succeed.
func TestOneKeyForTheRunsAndTheSnapshots(t *testing.T) {
	ctx := context.Background()
	other := bytes.Repeat([]byte{1}, KeySize)
	run := Run{GeneratedAt: "2026-12-05T03:17:00Z", RunID: "1", SpecVersion: "s"}

	// The snapshot first: a run under another key is refused, with the same key it is let in.
	store := Dir(t.TempDir())
	if _, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err != nil {
		t.Fatal(err)
	}
	if err := Add(ctx, store, FormRaw, run, []byte("x"), KeyID(other)); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("a run under another key: %v", err)
	}
	if _, err := store.Get(ctx, "runs/20261205T031700Z.json.gz"); !errors.Is(err, ErrNotFound) {
		t.Error("the refused run left an object")
	}
	if err := Add(ctx, store, FormRaw, run, []byte("x"), KeyID(snapKey)); err != nil {
		t.Errorf("a run under the same key: %v", err)
	}

	// An archive from before the marker: the runs' index names the key.
	old := Dir(t.TempDir())
	if err := Add(ctx, old, FormRaw, run, []byte("x"), KeyID(snapKey)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(string(old), RawKeyFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := PutSnapshot(ctx, old, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), other, false); err == nil {
		t.Error("a snapshot under another key than an old archive's")
	}
	if _, err := PutSnapshot(ctx, old, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err != nil {
		t.Errorf("the same key: %v", err)
	}

	// Two writers on an empty bucket: the other one creates the marker between this one's reads and
	// its own creation. Only one key wins.
	empty := &racingMarker{Dir: Dir(t.TempDir())}
	empty.other = func() {
		if err := ensureRawKey(ctx, empty.Dir, KeyID(other)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := PutSnapshot(ctx, empty, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("the loser of the marker: %v", err)
	}
	if _, err := empty.Get(ctx, SnapshotIndexKey); !errors.Is(err, ErrNotFound) {
		t.Error("the loser wrote a manifest")
	}
}

// racingMarker is a store where another writer creates the key marker just before this one's.
type racingMarker struct {
	Dir
	other func()
}

func (r *racingMarker) Put(ctx context.Context, key string, body []byte, o PutOptions) error {
	if key == RawKeyFile && r.other != nil {
		other := r.other
		r.other = nil
		other()
	}
	return r.Dir.Put(ctx, key, body, o)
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

// An existing manifest is changed under If-Match: another writer's update between this one's read
// and write is not lost, and this one is listed after it.
func TestSnapshotUpdateKeepsAnotherWritersUpdate(t *testing.T) {
	ctx := context.Background()
	dir := Dir(t.TempDir())
	if _, err := PutSnapshot(ctx, dir, newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err != nil {
		t.Fatal(err)
	}
	r := &racingManifest{Dir: dir, other: func() {
		if _, err := PutSnapshot(ctx, dir, newSnap(t, "2026-12-10T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, true); err != nil {
			t.Fatal(err)
		}
	}}
	if _, err := PutSnapshot(ctx, r, newSnap(t, "2026-12-11T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, true); err != nil {
		t.Fatal(err)
	}
	idx, _ := ReadSnapshotIndex(ctx, dir)
	if len(idx.Snapshots) != 3 || idx.Snapshots[2].CapturedAt != "2026-12-11T08:00:00Z" {
		t.Errorf("%+v", idx.Snapshots)
	}
}

// An entry that every later read of the manifest would refuse is refused before anything is
// written: no marker, no object, no manifest.
func TestPutSnapshotChecksItsEntryBeforeWriting(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	snap := newSnap(t, "2026-12-09T08:00:00Z", "2026-12-09T00:00:00Z")
	snap.Source = "https://" + strings.Repeat("a", 250) + ".example"
	if _, err := PutSnapshot(ctx, store, snap, snapKey, false); err == nil || !strings.Contains(err.Error(), "source") {
		t.Errorf("a long source: %v", err)
	}
	entries, _ := os.ReadDir(string(store))
	if len(entries) != 0 {
		t.Errorf("%d things were written", len(entries))
	}
}

// RFC 3339 allows an offset: the newer snapshot is the later instant, not the larger string.
func TestUpdateComparesInstants(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	if _, err := PutSnapshot(ctx, store, newSnap(t, "2026-12-10T08:00:00Z", "2026-12-09T00:00:00Z"), snapKey, false); err != nil {
		t.Fatal(err)
	}
	// 16:00+09:00 is 07:00Z: older, though its string is larger.
	older := newSnap(t, "2026-12-10T16:00:00+09:00", "2026-12-09T00:00:00Z")
	if _, err := PutSnapshot(ctx, store, older, snapKey, true); err == nil || !strings.Contains(err.Error(), "not newer") {
		t.Errorf("an older instant: %v", err)
	}
	// 2026-12-11T01:00+09:00 is 12-10T16:00Z: newer, though it sorts before "2026-12-10T08".
	newer := newSnap(t, "2026-12-11T01:00:00+09:00", "2026-12-09T09:00:00+09:00")
	if _, err := PutSnapshot(ctx, store, newer, snapKey, true); err != nil {
		t.Errorf("a newer instant, the same cutoff in another offset: %v", err)
	}
}
