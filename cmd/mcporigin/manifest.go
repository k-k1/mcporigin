package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/k-k1/mcporigin/internal/feed"
)

// runManifest writes v0/manifest.json into the deploy directory (SPEC.md, Feed, Manifest). The
// workflow runs it after everything that writes there, and signs the file. With --check it writes
// nothing and fails unless the directory still is what its manifest says, which the deploy asks.
func runManifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	dir := fs.String("dir", "dist", "the deploy directory, complete")
	check := fs.Bool("check", false, "write nothing; fail unless the directory's manifest is the one it would get")
	_ = fs.Parse(args)

	m, err := feed.BuildManifest(*dir)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	b = append(b, '\n')
	if *check {
		have, err := os.ReadFile(filepath.Join(*dir, filepath.FromSlash(feed.ManifestFile)))
		if err != nil {
			return fmt.Errorf("manifest: %w", err)
		}
		if !bytes.Equal(have, b) {
			return fmt.Errorf("manifest: %s does not describe the files in %s", feed.ManifestFile, *dir)
		}
		return nil
	}
	if len(b) > feed.MaxFileBytes {
		return fmt.Errorf("manifest: %w: %d bytes, over %d", feed.ErrLimit, len(b), feed.MaxFileBytes)
	}
	// The manifest and its bundle are two more files of the site.
	n, err := countFiles(*dir)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	for _, name := range []string{feed.ManifestFile, feed.ManifestBundleFile} {
		if _, err := os.Stat(filepath.Join(*dir, filepath.FromSlash(name))); os.IsNotExist(err) {
			n++
		}
	}
	if n > feed.MaxFiles {
		return fmt.Errorf("manifest: %w: %d files with the manifest and its bundle, over %d", feed.ErrLimit, n, feed.MaxFiles)
	}
	if err := writeFile(filepath.Join(*dir, filepath.FromSlash(feed.ManifestFile)), b); err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	fmt.Fprintf(os.Stderr, "manifest: %d files in %s (%d bytes)\n", len(m.Files), feed.ManifestFile, len(b))
	return nil
}

func countFiles(dir string) (int, error) {
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	return n, err
}
