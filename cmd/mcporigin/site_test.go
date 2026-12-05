package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func sources(t *testing.T) (dir, site, pub string) {
	dir = t.TempDir()
	site, pub = filepath.Join(dir, "site"), filepath.Join(dir, "public")
	writeFiles(t, site, map[string]string{"index.html": "page", "_routes.json": "{}", "assets/a.js": "js"})
	writeFiles(t, pub, map[string]string{feed.InfoFile: "{}", "api.json": "[]"})
	return dir, site, pub
}

func TestAssembleCombinesBoth(t *testing.T) {
	dir, site, pub := sources(t)
	out := filepath.Join(dir, "dist")
	n, err := assemble(out, site, pub)
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("files = %d, want 5", n)
	}
	for _, rel := range []string{"index.html", "_routes.json", "assets/a.js", feed.InfoFile, "api.json"} {
		if _, err := os.Stat(filepath.Join(out, rel)); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}
	// A second run replaces the first, dropping files that are gone from the sources.
	os.Remove(filepath.Join(pub, "api.json"))
	if _, err := assemble(out, site, pub); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "api.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale api.json kept: %v", err)
	}
}

func TestAssembleRefusesCollision(t *testing.T) {
	dir, site, pub := sources(t)
	writeFiles(t, pub, map[string]string{"index.html": "feed"})
	out := filepath.Join(dir, "dist")
	if _, err := assemble(out, site, pub); err == nil || !strings.Contains(err.Error(), "index.html") {
		t.Fatalf("err = %v, want a collision on index.html", err)
	}
	if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("out created on failure: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".dist.site-*")); len(left) > 0 {
		t.Errorf("temporary directory left: %v", left)
	}
}

func TestAssembleKeepsForeignDirectories(t *testing.T) {
	dir, site, pub := sources(t)
	out := filepath.Join(dir, "precious")
	writeFiles(t, out, map[string]string{"notes.txt": "keep"})
	if _, err := assemble(out, site, pub); err == nil {
		t.Fatal("replaced a directory that is not an assembly")
	}
	if _, err := os.Stat(filepath.Join(out, "notes.txt")); err != nil {
		t.Errorf("foreign file gone: %v", err)
	}
	// The website's own directory carries the marker, so it must be refused by path.
	for _, o := range []string{site, pub, dir, filepath.Join(site, "dist")} {
		if _, err := assemble(o, site, pub); err == nil {
			t.Errorf("assemble into %s succeeded", o)
		}
	}
	if _, err := os.Stat(filepath.Join(site, "index.html")); err != nil {
		t.Errorf("site damaged: %v", err)
	}
}

func TestAssembleNeedsBothSources(t *testing.T) {
	dir, site, pub := sources(t)
	if _, err := assemble(filepath.Join(dir, "dist"), pub, pub); err == nil {
		t.Error("accepted a site directory without _routes.json")
	}
	os.Remove(filepath.Join(pub, feed.InfoFile))
	if _, err := assemble(filepath.Join(dir, "dist"), site, pub); err == nil {
		t.Error("accepted a feed without origin.json")
	}
}
