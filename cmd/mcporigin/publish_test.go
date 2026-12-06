package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// publish warns about any file over warnBytes, whatever its name, and about nothing else.
func TestWarnLarge(t *testing.T) {
	dir := t.TempDir()
	for rel, size := range map[string]int64{
		"v0/catalog/3.json": warnBytes + 1,
		"v0/notable.json":   warnBytes + 1,
		"v0/catalog/0.json": warnBytes,
		"v0/origin.json":    10,
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil { // sparse: no disk used
			t.Fatal(err)
		}
		f.Close()
	}
	var out bytes.Buffer
	if err := warnLarge(dir, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"v0/catalog/3.json is 20.0 MiB", "v0/notable.json is 20.0 MiB"} {
		if !strings.Contains(got, want) {
			t.Errorf("no warning %q in %q", want, got)
		}
	}
	if n := strings.Count(got, "warning"); n != 2 {
		t.Errorf("%d warnings, want 2: %q", n, got)
	}
}
