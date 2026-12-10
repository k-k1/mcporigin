package feed

import (
	"os"
	"path/filepath"
	"testing"
)

// The naming rule refuses nothing a publication really has: the manifest of what publish writes
// lists every file, the shards, pages and the other kinds of file included.
func TestManifestAcceptsWhatPublishWrites(t *testing.T) {
	dir := publish(t, 10, 4)
	for _, name := range []string{HistoryFile, "v0/history-backfill.json", "v0/history-current.json", ChangesFile, AtomFile} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// As in the deploy directory: the pages are under a path the functions take, and excluded.
	routes, err := os.ReadFile(filepath.Join("..", "..", "site", "_routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "_routes.json"), routes, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := BuildManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// All but _routes.json, which is not part of the feed.
	if len(m.Files) != n-1 {
		t.Errorf("%d files listed of %d", len(m.Files), n-1)
	}
}
