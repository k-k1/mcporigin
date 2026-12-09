package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// RawKeyFile names the key of the whole raw bucket: the runs' index and the snapshots' manifest are
// two objects with two conditional writes, which alone cannot agree on one key when both are
// empty. This one is created once (If-None-Match) and every writer reads it first.
const RawKeyFile = "key-id.json"

type rawKeyDoc struct {
	KeyID string `json:"keyId"`
}

var errOtherKey = errors.New("the raw key is not the one this archive is sealed with: nothing is written (README, Archive)")

// ensureRawKey makes sure the raw bucket is sealed with keyID: the marker names it, an archive that
// has none yet (it was made before the marker) is checked against the runs' index and the
// snapshots' manifest, which keep the key id they always had, and the marker is then created. Two
// writers with two keys on an empty bucket meet at the marker's creation: one of them loses it,
// reads the other's and stops. The formats of the index and of the objects are not touched.
func ensureRawKey(ctx context.Context, s Store, keyID string) error {
	if keyID == "" {
		return nil
	}
	for range 2 {
		b, err := s.Get(ctx, RawKeyFile)
		switch {
		case err == nil:
			var doc rawKeyDoc
			if json.Unmarshal(b, &doc) != nil || !keyIDForm.MatchString(doc.KeyID) {
				return fmt.Errorf("%s is not a key id marker", RawKeyFile)
			}
			if doc.KeyID != keyID {
				return errOtherKey
			}
			return nil
		case !errors.Is(err, ErrNotFound):
			return fmt.Errorf("%s: %w", RawKeyFile, err)
		}
		// No marker: what was written before it names the key.
		if b, err := s.Get(ctx, IndexKey); err == nil {
			idx, err := parseIndex(b)
			if err != nil {
				return err
			}
			if idx.KeyID != keyID {
				return errOtherKey
			}
		} else if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%s: %w", IndexKey, err)
		}
		if b, err := s.Get(ctx, SnapshotIndexKey); err == nil {
			idx, err := parseSnapshotIndex(b)
			if err != nil {
				return err
			}
			if idx.KeyID != keyID {
				return errOtherKey
			}
		} else if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%s: %w", SnapshotIndexKey, err)
		}
		doc, _ := json.Marshal(rawKeyDoc{KeyID: keyID})
		err = s.Put(ctx, RawKeyFile, append(doc, '\n'), PutOptions{ContentType: "application/json", CacheControl: "private, no-store", IfNoneMatch: true})
		if err != nil && !errors.Is(err, ErrPrecondition) {
			return fmt.Errorf("%s: %w", RawKeyFile, err)
		}
		// Created, or lost to another writer: read it back either way.
	}
	return fmt.Errorf("%s: it changed under every attempt", RawKeyFile)
}
