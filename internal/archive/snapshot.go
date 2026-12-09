package archive

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/registry"
)

// SnapshotVersion is the version of the versions snapshot and of its manifest. It changes when a
// field is removed or changes meaning.
const SnapshotVersion = 1

// SnapshotIndexKey is the manifest of the versions snapshots, in the raw bucket and apart from the
// runs' own index (IndexKey), which it never touches.
const SnapshotIndexKey = "versions/index.json"

// Snapshot is every version of every server the Registry had listed up to a cutoff, as it was
// walked once (SPEC.md, Archive, Versions snapshot). It holds the Registry's URLs as they are, so it
// is kept in the raw form only.
type Snapshot struct {
	SnapshotVersion int `json:"snapshotVersion"`
	// CapturedAt is when the walk ended.
	CapturedAt string `json:"capturedAt"`
	// Cutoff bounds PublishedAt: a version published at or after it is not in the snapshot.
	Cutoff string `json:"cutoff"`
	Source string `json:"source"`
	// Versions is in the order of the walk, which is the Registry's own. Versions without a remote
	// are in it: a server whose newer version dropped its remote has to leave the later states.
	Versions []registry.Version `json:"versions"`
}

// SnapshotEntry is one snapshot of the manifest: its object, with the SHA-256 and size of the bytes
// stored (sealed, gzipped), and what the object holds.
type SnapshotEntry struct {
	CapturedAt string `json:"capturedAt"`
	Cutoff     string `json:"cutoff"`
	Source     string `json:"source"`
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	Size       int    `json:"size"`
	// Versions and WithoutRemotes count the entries of the snapshot and those of them with no
	// remote, so that a reader can tell a truncated walk from the list.
	Versions       int `json:"versions"`
	WithoutRemotes int `json:"withoutRemotes"`
}

// SnapshotIndex lists the snapshots a store holds, oldest first. The last one is the current one:
// what a rebuild uses. Earlier ones are kept.
type SnapshotIndex struct {
	SnapshotVersion int `json:"snapshotVersion"`
	// KeyID names the key every object is sealed with (KeyID).
	KeyID     string          `json:"keyId"`
	Snapshots []SnapshotEntry `json:"snapshots"`
}

// snapshotPath is what the path of a snapshot's object looks like, from its capture time.
var snapshotPath = regexp.MustCompile(`^versions/[0-9]{8}T[0-9]{6}Z\.json\.gz$`)

// Counts says how many versions s has, and how many of them have no remote.
func (s *Snapshot) Counts() (versions, withoutRemotes int) {
	for _, v := range s.Versions {
		if len(v.Remotes) == 0 {
			withoutRemotes++
		}
	}
	return len(s.Versions), withoutRemotes
}

// Validate checks what a rebuild relies on: the times parse, no version is at or after the cutoff,
// and the cutoff is not later than the capture. Its errors name an item by its place in the list
// and never print a value of the Registry's: they end up in the log of a public repository.
func (s *Snapshot) Validate() error {
	if s.SnapshotVersion != SnapshotVersion {
		return fmt.Errorf("not a versions snapshot of version %d", SnapshotVersion)
	}
	captured, err := time.Parse(time.RFC3339, s.CapturedAt)
	if err != nil {
		return errors.New("capturedAt is not a date and time")
	}
	cutoff, err := time.Parse(time.RFC3339, s.Cutoff)
	if err != nil {
		return errors.New("cutoff is not a date and time")
	}
	if cutoff.After(captured) {
		return errors.New("the cutoff is later than the capture: versions after the capture are not in it")
	}
	if !sourceForm(s.Source) {
		return errors.New("source is not a base URL")
	}
	if len(s.Versions) == 0 {
		return errors.New("no version")
	}
	for i, v := range s.Versions {
		t, err := time.Parse(time.RFC3339, v.PublishedAt)
		if err != nil {
			return fmt.Errorf("version #%d: publishedAt is not a date and time", i)
		}
		if !t.Before(cutoff) {
			return fmt.Errorf("version #%d was published at or after the cutoff", i)
		}
		if v.StatusChangedAt != "" {
			if _, err := time.Parse(time.RFC3339, v.StatusChangedAt); err != nil {
				return fmt.Errorf("version #%d: statusChangedAt is not a date and time", i)
			}
		}
	}
	return nil
}

// NewSnapshot makes a snapshot of the walk's versions, left in their order and without those
// published at or after cutoff, which says how many it left out.
func NewSnapshot(versions []registry.Version, source string, capturedAt, cutoff time.Time) (*Snapshot, int, error) {
	s := &Snapshot{
		SnapshotVersion: SnapshotVersion, CapturedAt: capturedAt.UTC().Format(time.RFC3339),
		Cutoff: cutoff.UTC().Format(time.RFC3339), Source: source, Versions: make([]registry.Version, 0, len(versions)),
	}
	after := 0
	for i, v := range versions {
		t, err := time.Parse(time.RFC3339, v.PublishedAt)
		if err != nil {
			return nil, 0, fmt.Errorf("version #%d of the walk: publishedAt is not a date and time", i)
		}
		if !t.Before(cutoff) {
			after++
			continue
		}
		s.Versions = append(s.Versions, v)
	}
	return s, after, s.Validate()
}

// DecodeSnapshot reads the gzipped JSON of a snapshot object (unsealed).
func DecodeSnapshot(b []byte) (*Snapshot, error) {
	var s Snapshot
	if err := decode(b, &s); err != nil {
		return nil, err
	}
	return &s, s.Validate()
}

// Entry returns the manifest entry of a snapshot stored as object (sealed or not).
func (s *Snapshot) Entry(object []byte) (SnapshotEntry, error) {
	t, err := time.Parse(time.RFC3339, s.CapturedAt)
	if err != nil {
		return SnapshotEntry{}, err
	}
	sum := sha256.Sum256(object)
	n, none := s.Counts()
	return SnapshotEntry{
		CapturedAt: s.CapturedAt, Cutoff: s.Cutoff, Source: s.Source,
		Path:   "versions/" + t.UTC().Format("20060102T150405Z") + ".json.gz",
		SHA256: hex.EncodeToString(sum[:]), Size: len(object), Versions: n, WithoutRemotes: none,
	}, nil
}

func parseSnapshotIndex(b []byte) (*SnapshotIndex, error) {
	var idx SnapshotIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("%s: %w", SnapshotIndexKey, err)
	}
	if idx.SnapshotVersion != SnapshotVersion {
		return nil, fmt.Errorf("%s: not a manifest of snapshot version %d", SnapshotIndexKey, SnapshotVersion)
	}
	if !keyIDForm.MatchString(idx.KeyID) {
		return nil, fmt.Errorf("%s: keyId is not a key id", SnapshotIndexKey)
	}
	// What is printed of the manifest later was checked here: it is data, not trusted.
	for i, e := range idx.Snapshots {
		if err := e.validate(); err != nil {
			return nil, fmt.Errorf("%s: snapshot #%d: %w", SnapshotIndexKey, i, err)
		}
	}
	return &idx, nil
}

var (
	keyIDForm = regexp.MustCompile(`^[0-9a-f]{32}$`)
	sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// sourceForm is what the manifest and the log may hold of the Registry's address: short, one line.
func sourceForm(s string) bool {
	return len(s) <= 200 && !strings.ContainsAny(s, "\n\r")
}

func (e SnapshotEntry) validate() error {
	captured, err := time.Parse(time.RFC3339, e.CapturedAt)
	if err != nil {
		return errors.New("capturedAt is not a date and time")
	}
	if _, err := time.Parse(time.RFC3339, e.Cutoff); err != nil {
		return errors.New("cutoff is not a date and time")
	}
	if e.Path != "versions/"+captured.UTC().Format("20060102T150405Z")+".json.gz" || !snapshotPath.MatchString(e.Path) {
		return errors.New("path is not a snapshot's object")
	}
	if !sha256Hex.MatchString(e.SHA256) || e.Size <= 0 || e.Versions <= 0 || e.WithoutRemotes < 0 || e.WithoutRemotes > e.Versions {
		return errors.New("sha256, size or counts are not what an entry has")
	}
	if !sourceForm(e.Source) {
		return errors.New("source is not a base URL")
	}
	return nil
}

// ReadSnapshotIndex returns the manifest of s, or ErrNotFound when it has none.
func ReadSnapshotIndex(ctx context.Context, s Reader) (*SnapshotIndex, error) {
	b, err := s.Get(ctx, SnapshotIndexKey)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", SnapshotIndexKey, err)
	}
	return parseSnapshotIndex(b)
}

// PutSnapshot stores a snapshot, sealed with key (never without one), and lists it as the current
// one. The object is created and never replaced, read back, and only then listed; the manifest is
// written only over the content that was read (a strong ETag, If-Match), so that no other writer's
// entry is lost. Like Add it adds nothing the manifest lists already.
//
// A manifest that lists a snapshot is changed only when update is true: the later deletions and
// status changes of the Registry come in through that explicit step and no other. The snapshot is
// then the one a rebuild uses.
func PutSnapshot(ctx context.Context, s Store, snap *Snapshot, key []byte, update bool) (SnapshotEntry, error) {
	if len(key) == 0 {
		return SnapshotEntry{}, errors.New("the raw key is needed: a snapshot is kept sealed only")
	}
	if err := snap.Validate(); err != nil {
		return SnapshotEntry{}, err
	}
	plain, err := Encode(snap)
	if err != nil {
		return SnapshotEntry{}, err
	}
	object, err := Seal(key, plain)
	if err != nil {
		return SnapshotEntry{}, err
	}
	entry, err := snap.Entry(object)
	if err != nil {
		return SnapshotEntry{}, err
	}
	// What the manifest will be read with later is checked now, before anything is written: an
	// entry that every later read refuses would stop the daily rebuild and the next update.
	if err := entry.validate(); err != nil {
		return SnapshotEntry{}, err
	}
	keyID := KeyID(key)
	if err := ensureRawKey(ctx, s, keyID); err != nil {
		return SnapshotEntry{}, err
	}

	for range indexAttempts {
		b, version, err := s.GetVersion(ctx, SnapshotIndexKey)
		var idx *SnapshotIndex
		switch {
		case errors.Is(err, ErrNotFound):
			idx, version = &SnapshotIndex{SnapshotVersion: SnapshotVersion, KeyID: keyID}, ""
		case err != nil:
			return SnapshotEntry{}, fmt.Errorf("%s: %w", SnapshotIndexKey, err)
		default:
			if idx, err = parseSnapshotIndex(b); err != nil {
				return SnapshotEntry{}, err
			}
			if idx.KeyID != keyID {
				return SnapshotEntry{}, errOtherKey
			}
		}
		listed := false
		for _, e := range idx.Snapshots {
			switch {
			case e.Path == entry.Path && e.SHA256 == entry.SHA256:
				listed = true
			case e.Path == entry.Path:
				return SnapshotEntry{}, fmt.Errorf("%s is already listed with other content", entry.Path)
			}
		}
		if len(idx.Snapshots) > 0 && !listed && !update {
			cur := idx.Snapshots[len(idx.Snapshots)-1]
			return SnapshotEntry{}, fmt.Errorf("a snapshot is listed already (captured %s, cutoff %s): a later one comes in only through an explicit update", cur.CapturedAt, cur.Cutoff)
		}
		if n := len(idx.Snapshots); update && !listed && n > 0 {
			// Times, not strings: an offset is valid RFC 3339, and the manifest was validated.
			cur := idx.Snapshots[n-1]
			curCut, _ := time.Parse(time.RFC3339, cur.Cutoff)
			newCut, _ := time.Parse(time.RFC3339, entry.Cutoff)
			if !curCut.Equal(newCut) {
				return SnapshotEntry{}, fmt.Errorf("the cutoff differs from the current snapshot's (%s): an update keeps the backfill's range", cur.Cutoff)
			}
			curAt, _ := time.Parse(time.RFC3339, cur.CapturedAt)
			newAt, _ := time.Parse(time.RFC3339, entry.CapturedAt)
			if !newAt.After(curAt) {
				return SnapshotEntry{}, fmt.Errorf("the snapshot is not newer than the current one (captured %s)", cur.CapturedAt)
			}
		}

		err = s.Put(ctx, entry.Path, object, PutOptions{ContentType: "application/octet-stream", CacheControl: "private, no-store", IfNoneMatch: true})
		if err != nil && !errors.Is(err, ErrPrecondition) {
			return SnapshotEntry{}, fmt.Errorf("%s: %w", entry.Path, err)
		}
		stored, err := s.Get(ctx, entry.Path)
		if err != nil {
			return SnapshotEntry{}, fmt.Errorf("%s: %w", entry.Path, err)
		}
		if !bytes.Equal(stored, object) {
			return SnapshotEntry{}, fmt.Errorf("%s: what is stored is not this snapshot", entry.Path)
		}
		if listed {
			return entry, nil
		}

		idx.Snapshots = append(idx.Snapshots, entry)
		out, err := json.MarshalIndent(idx, "", "  ")
		if err != nil {
			return SnapshotEntry{}, err
		}
		err = s.Put(ctx, SnapshotIndexKey, append(out, '\n'), PutOptions{
			ContentType: "application/json", CacheControl: "private, no-store", IfMatch: version, IfNoneMatch: version == "",
		})
		if errors.Is(err, ErrPrecondition) {
			continue
		}
		if err != nil {
			return SnapshotEntry{}, fmt.Errorf("%s: %w", SnapshotIndexKey, err)
		}
		return entry, nil
	}
	return SnapshotEntry{}, fmt.Errorf("%s: it changed under every attempt", SnapshotIndexKey)
}

// ErrNoSnapshot is returned when a store lists no snapshot.
var ErrNoSnapshot = errors.New("the archive has no versions snapshot")

// CurrentSnapshot returns the snapshot a rebuild uses: the last one the manifest lists, checked
// against the manifest (size, SHA-256, counts, times) and opened with key.
func CurrentSnapshot(ctx context.Context, s Reader, key []byte) (*Snapshot, SnapshotEntry, error) {
	idx, err := ReadSnapshotIndex(ctx, s)
	if errors.Is(err, ErrNotFound) || err == nil && len(idx.Snapshots) == 0 {
		return nil, SnapshotEntry{}, ErrNoSnapshot
	}
	if err != nil {
		return nil, SnapshotEntry{}, err
	}
	if idx.KeyID != KeyID(key) {
		return nil, SnapshotEntry{}, errors.New("the raw key is not the one this archive is sealed with (README, Archive)")
	}
	e := idx.Snapshots[len(idx.Snapshots)-1]
	stored, err := s.Get(ctx, e.Path)
	if err != nil {
		return nil, SnapshotEntry{}, fmt.Errorf("%s: %w", e.Path, err)
	}
	if sum := sha256.Sum256(stored); len(stored) != e.Size || hex.EncodeToString(sum[:]) != e.SHA256 {
		return nil, SnapshotEntry{}, fmt.Errorf("%s does not match the manifest (size or sha256)", e.Path)
	}
	// Sealed only: a plain object that the manifest happens to describe is not the archive's.
	plain, err := Open(key, stored)
	if err != nil {
		return nil, SnapshotEntry{}, fmt.Errorf("%s: %w", e.Path, err)
	}
	snap, err := DecodeSnapshot(plain)
	if err != nil {
		return nil, SnapshotEntry{}, fmt.Errorf("%s: %w", e.Path, err)
	}
	if n, none := snap.Counts(); n != e.Versions || none != e.WithoutRemotes || snap.CapturedAt != e.CapturedAt || snap.Cutoff != e.Cutoff {
		return nil, SnapshotEntry{}, fmt.Errorf("%s does not hold what the manifest says", e.Path)
	}
	return snap, e, nil
}

// OpenSnapshot reads a snapshot object as stored: sealed, or, for a local copy, not.
func OpenSnapshot(key, stored []byte) (*Snapshot, error) {
	plain, err := open(key, stored)
	if err != nil {
		return nil, err
	}
	return DecodeSnapshot(plain)
}

// Diff says how a newer snapshot differs from an older one, by (name, version): what was added,
// removed (the Registry deleted it), and changed in status or time.
type Diff struct{ Added, Removed, Changed int }

func (d Diff) String() string {
	return fmt.Sprintf("%d added, %d removed, %d changed", d.Added, d.Removed, d.Changed)
}

// Compare returns what changed from old to now.
func Compare(old, now *Snapshot) Diff {
	type id struct{ name, version string }
	have := make(map[id]registry.Version, len(old.Versions))
	for _, v := range old.Versions {
		have[id{v.Name, v.Version}] = v
	}
	var d Diff
	for _, v := range now.Versions {
		o, ok := have[id{v.Name, v.Version}]
		switch {
		case !ok:
			d.Added++
		case o.Status != v.Status || o.StatusChangedAt != v.StatusChangedAt || o.IsLatest != v.IsLatest || o.PublishedAt != v.PublishedAt ||
			o.UpdatedAt != v.UpdatedAt || !slices.Equal(o.Remotes, v.Remotes):
			d.Changed++
		}
		delete(have, id{v.Name, v.Version})
	}
	d.Removed = len(have)
	return d
}

// SnapshotSummary is one line about an entry, with nothing secret in it.
func (e SnapshotEntry) String() string {
	return fmt.Sprintf("captured %s, cutoff %s, %d versions (%d without a remote), %d bytes, sha256 %s",
		e.CapturedAt, e.Cutoff, e.Versions, e.WithoutRemotes, e.Size, strings.TrimSpace(e.SHA256))
}
