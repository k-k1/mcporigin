// Package archive keeps the inputs of each run (SPEC.md, Archive): the Registry snapshot and the
// readings, as they were used (raw, private) and as far as the feed publishes them (redacted,
// public), and recomputes the series of aggregates from them (rejudge).
package archive

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// Version is the version of the archive's index and run objects. It changes when a field is removed
// or changes meaning.
const Version = 1

// The two forms of a run's inputs.
const (
	FormRaw      = "raw"
	FormRedacted = "redacted"
)

// IndexKey is where a store lists its runs.
const IndexKey = "index.json"

// maxObject bounds what is read of one run, decompressed.
const maxObject = 1 << 30

// Run names the publication whose inputs these are. Every value of it is published already.
type Run struct {
	GeneratedAt   string `json:"generatedAt"`
	RunID         string `json:"runId,omitempty"`
	SpecVersion   string `json:"specVersion"`
	OverlayCommit string `json:"overlayCommit,omitempty"`
}

// Index lists the runs a store holds, oldest first.
type Index struct {
	ArchiveVersion int    `json:"archiveVersion"`
	Form           string `json:"form"`
	License        string `json:"license,omitempty"`
	Source         string `json:"source,omitempty"`
	// KeyID, in the raw index, names the key every object is sealed with (KeyID); absent when they
	// are not sealed.
	KeyID string  `json:"keyId,omitempty"`
	Runs  []Entry `json:"runs"`
}

// Entry is one run of an index: its object, with the SHA-256 and size of the bytes stored.
type Entry struct {
	Run
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size"`
}

// Raw is the raw form: the two input files as the run used them.
type Raw struct {
	ArchiveVersion int             `json:"archiveVersion"`
	Form           string          `json:"form"`
	Run            Run             `json:"run"`
	Registry       json.RawMessage `json:"registry"`
	Readings       json.RawMessage `json:"readings"`
}

// Redacted is the public form: of each published server what the feed publishes of its inputs.
type Redacted struct {
	ArchiveVersion int      `json:"archiveVersion"`
	Form           string   `json:"form"`
	License        string   `json:"license"`
	Source         string   `json:"source"`
	Run            Run      `json:"run"`
	Servers        []Server `json:"servers"`
}

type Server struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	WebsiteURL  string   `json:"websiteUrl,omitempty"`
	Status      string   `json:"status"`
	UpdatedAt   string   `json:"updatedAt,omitempty"`
	Remotes     []Remote `json:"remotes"`
}

// Remote is a remote with the reading's part of the feed: readAt, auth and reading as a page has
// them, all absent when the remote had no reading.
type Remote struct {
	Type string `json:"type"`
	URL  string `json:"url"`
	// Variable says that the Registry's URL has a variable that redaction took out of url (one in a
	// query), as the feed says in the details of H or R.
	Variable bool          `json:"variable,omitempty"`
	ReadAt   string        `json:"readAt,omitempty"`
	Auth     *judge.Auth   `json:"auth,omitempty"`
	Reading  *feed.Outcome `json:"reading,omitempty"`
}

// Redact returns the public form of a publication's servers, as feed.Build made them. It takes the
// feed's own objects and not the inputs, so that it cannot hold anything the feed does not.
func Redact(run Run, servers []feed.Server) Redacted {
	out := Redacted{ArchiveVersion: Version, Form: FormRedacted, License: feed.DataLicense, Source: feed.DataSource, Run: run, Servers: []Server{}}
	for _, s := range servers {
		r := Server{
			Name: s.Server.Name, Version: s.Server.Version, Title: s.Server.Title, Description: s.Server.Description,
			WebsiteURL: s.Server.WebsiteURL, Status: s.Meta.Official.Status, UpdatedAt: s.Meta.Official.UpdatedAt,
		}
		for _, rem := range s.Server.Remotes {
			r.Remotes = append(r.Remotes, Remote{Type: rem.Type, URL: rem.URL})
		}
		for _, o := range s.Meta.Origin.Remotes {
			rem := &r.Remotes[o.Index]
			rem.Variable = !strings.Contains(rem.URL, "{") && (o.Facts.H.Detail == judge.DetailHostVariable || o.Facts.R.Detail == judge.DetailURLVariable)
			if o.Reading == nil {
				continue
			}
			auth := o.Auth
			rem.ReadAt, rem.Auth, rem.Reading = o.ReadAt, &auth, o.Reading
		}
		out.Servers = append(out.Servers, r)
	}
	return out
}

// inputs puts the public form back into what feed.BuildWith judges. A reading holds only what the
// feed said of it, which is all the judgement counts.
func (r *Redacted) inputs() ([]registry.Entry, func(e, i int) *reading.Reading) {
	entries := make([]registry.Entry, len(r.Servers))
	readings := make([][]*reading.Reading, len(r.Servers))
	for n, s := range r.Servers {
		e := registry.Entry{
			Name: s.Name, Version: s.Version, Title: s.Title, Description: s.Description,
			WebsiteURL: s.WebsiteURL, Status: s.Status, UpdatedAt: s.UpdatedAt,
		}
		readings[n] = make([]*reading.Reading, len(s.Remotes))
		for i, rem := range s.Remotes {
			url := rem.URL
			if rem.Variable {
				// A fragment: the judgement sees a variable and nothing else changes.
				url += "#{}"
			}
			e.Remotes = append(e.Remotes, registry.Remote{Type: rem.Type, URL: url})
			if rem.Reading == nil {
				continue
			}
			rd := &reading.Reading{URL: url, At: rem.ReadAt, Status: rem.Reading.Status}
			if rem.Reading.Error != nil {
				rd.Error = rem.Reading.Error.Kind
			}
			if a := rem.Auth; a != nil && a.Kind == judge.AuthOAuth {
				// Without an issuer, the feed says only that OAuth was asked for.
				rd.Challenge = a.Issuer == ""
				rd.Issuer, rd.S256 = a.Issuer, a.S256
				rd.CIMD, rd.DCR = slices.Contains(a.Registration, "cimd"), slices.Contains(a.Registration, "dcr")
			}
			readings[n][i] = rd
		}
		entries[n] = e
	}
	return entries, func(e, i int) *reading.Reading { return readings[e][i] }
}

// Encode returns v as the bytes of an object: gzipped JSON with nothing of the time or the machine
// in the gzip header, so that the same inputs give the same bytes.
func Encode(v any) ([]byte, error) {
	var b bytes.Buffer
	z, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if err := json.NewEncoder(z).Encode(v); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func decode(b []byte, v any) error {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(z, maxObject+1))
	if err != nil {
		return err
	}
	if len(data) > maxObject {
		return errors.New("larger than a run can be")
	}
	return json.Unmarshal(data, v)
}

// runPath is what the path of a run's object looks like. An index is data: no path of it that is
// not one of these is read.
var runPath = regexp.MustCompile(`^runs/[0-9]{8}T[0-9]{6}Z\.json\.gz$`)

func pathOf(generatedAt string) (string, error) {
	t, err := time.Parse(time.RFC3339, generatedAt)
	if err != nil {
		return "", fmt.Errorf("generatedAt %q is not a date and time", generatedAt)
	}
	return "runs/" + t.UTC().Format("20060102T150405Z") + ".json.gz", nil
}

// ReadIndex returns the index of s, or ErrNotFound when it has none.
func ReadIndex(ctx context.Context, s Reader) (*Index, error) {
	b, err := s.Get(ctx, IndexKey)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", IndexKey, err)
	}
	return parseIndex(b)
}

func readIndexVersion(ctx context.Context, s Store) (*Index, string, error) {
	b, version, err := s.GetVersion(ctx, IndexKey)
	if err != nil {
		return nil, "", fmt.Errorf("%s: %w", IndexKey, err)
	}
	idx, err := parseIndex(b)
	return idx, version, err
}

func parseIndex(b []byte) (*Index, error) {
	var idx Index
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("%s: %w", IndexKey, err)
	}
	if idx.ArchiveVersion != Version || idx.Form != FormRaw && idx.Form != FormRedacted {
		return nil, fmt.Errorf("%s: not an index of archive version %d", IndexKey, Version)
	}
	return &idx, nil
}

// indexAttempts is how often an index that another writer changed is read again.
const indexAttempts = 5

// Add stores a run's object, which for the raw form is sealed, and lists it. The object is created,
// never replaced, and read back before the index names it. The index is written only over what was
// read, so that no other writer's run is lost. A store holds one form: an index of the other is
// refused.
//
// keyID is the KeyID of the key a raw object was sealed with, "" for one that is not sealed. An
// archive of another key is refused before anything is written: with two, no one key could read it.
//
// A run has one set of inputs. Adding the same object again completes what is missing; another one
// under a run id that is listed is refused, since another attempt of a workflow run reads the
// Registry again and the two would both be counted.
func Add(ctx context.Context, s Store, form string, run Run, object []byte, keyID string) error {
	path, err := pathOf(run.GeneratedAt)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(object)
	entry := Entry{Run: run, Path: path, SHA256: hex.EncodeToString(sum[:]), Size: len(object)}
	objectCache, indexCache, contentType := "public, max-age=31536000, immutable", "no-cache", "application/gzip"
	if form == FormRaw {
		objectCache, indexCache, contentType = "private, no-store", "private, no-store", "application/octet-stream"
	}
	if form == FormRaw {
		if err := ensureRawKey(ctx, s, keyID); err != nil {
			return err
		}
	}
	for range indexAttempts {
		idx, version, err := readIndexVersion(ctx, s)
		switch {
		case errors.Is(err, ErrNotFound):
			idx = &Index{ArchiveVersion: Version, Form: form, KeyID: keyID}
			if form == FormRedacted {
				idx.License, idx.Source = feed.DataLicense, feed.DataSource
			}
		case err != nil:
			return err
		case idx.Form != form:
			return fmt.Errorf("the store holds the %s form, not the %s one: check the bucket", idx.Form, form)
		case idx.KeyID != keyID:
			return errors.New("the raw key is not the one this archive is sealed with: nothing is written (README, Archive)")
		}
		listed := false
		for _, e := range idx.Runs {
			same := e.Path == path && e.SHA256 == entry.SHA256
			switch {
			case same:
				listed = true
			case run.RunID != "" && e.RunID == run.RunID:
				return fmt.Errorf("run %s has other inputs archived already (%s): do not run it again, start a new run", run.RunID, e.Path)
			case e.Path == path:
				return fmt.Errorf("%s is already listed with other content", path)
			}
		}

		err = s.Put(ctx, path, object, PutOptions{ContentType: contentType, CacheControl: objectCache, IfNoneMatch: true})
		if err != nil && !errors.Is(err, ErrPrecondition) {
			return fmt.Errorf("%s: %w", path, err)
		}
		stored, err := s.Get(ctx, path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !bytes.Equal(stored, object) {
			return fmt.Errorf("%s: what is stored is not this run's object", path)
		}
		if listed {
			return nil
		}

		idx.Runs = append(idx.Runs, entry)
		slices.SortFunc(idx.Runs, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
		b, err := json.MarshalIndent(idx, "", "  ")
		if err != nil {
			return err
		}
		err = s.Put(ctx, IndexKey, append(b, '\n'), PutOptions{ContentType: "application/json", CacheControl: indexCache, IfMatch: version, IfNoneMatch: version == ""})
		if errors.Is(err, ErrPrecondition) {
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", IndexKey, err)
		}
		return nil
	}
	return fmt.Errorf("%s: it changed under every attempt", IndexKey)
}

// fetch returns the object e lists, checked against the index.
func fetch(ctx context.Context, s Reader, e Entry) ([]byte, error) {
	if !runPath.MatchString(e.Path) {
		return nil, fmt.Errorf("index names %q, which is not a run's object", e.Path)
	}
	b, err := s.Get(ctx, e.Path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", e.Path, err)
	}
	if sum := sha256.Sum256(b); len(b) != e.Size || hex.EncodeToString(sum[:]) != e.SHA256 {
		return nil, fmt.Errorf("%s does not match the index (size or sha256)", e.Path)
	}
	return b, nil
}
