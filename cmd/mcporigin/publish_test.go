package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/registry"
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

// The shared platform candidates are written on every run, with no prominence list too.
func TestPublishWritesPlatformCandidates(t *testing.T) {
	dir := t.TempDir()
	var entries []registry.Entry
	for i := range feed.PlatformMinPublishers {
		entries = append(entries, registry.Entry{Name: fmt.Sprintf("io.github.u%d/a", i), Version: "1", Status: "active",
			Remotes: []registry.Remote{{Type: "streamable-http", URL: fmt.Sprintf("https://a%d.new.example/mcp", i)}}})
	}
	reg := filepath.Join(dir, "registry.json")
	if err := writeJSON(reg, entries); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "platform-candidates.json")
	if err := runPublish([]string{
		"-registry", reg, "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
		"-readings", filepath.Join(dir, "none.json"), "-prominence", filepath.Join(dir, "none.json"),
		"-out", filepath.Join(dir, "public"), "-candidates", filepath.Join(dir, "overlay-candidates.json"),
		"-platform-candidates", out,
	}); err != nil {
		t.Fatal(err)
	}
	var got []feed.PlatformCandidate
	if err := readJSON(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Domain != "new.example" || got[0].Publishers != feed.PlatformMinPublishers {
		t.Fatalf("got %+v", got)
	}
}

// The candidates are for a reviewer: failing to write them must not fail the publication.
func TestPublishPlatformCandidatesUnwritable(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "registry.json")
	if err := writeJSON(reg, []registry.Entry{}); err != nil {
		t.Fatal(err)
	}
	if err := runPublish([]string{
		"-registry", reg, "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
		"-readings", filepath.Join(dir, "none.json"), "-prominence", filepath.Join(dir, "none.json"),
		"-out", filepath.Join(dir, "public"),
		"-platform-candidates", dir, // a directory
	}); err != nil {
		t.Fatal(err)
	}
}

// Whatever the candidate list holds, showing it must not stop the upload and the deploy: the
// workflow reads it only in steps that may fail.
func TestWorkflowPlatformCandidatesCannotStopDeploy(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	readers := 0
	for _, step := range strings.Split(string(b), "\n      - ") {
		if !strings.Contains(step, `open("data/platform-candidates.json")`) {
			continue
		}
		readers++
		if !strings.Contains(step, "\n        continue-on-error: true\n") {
			t.Errorf("step reads the candidates without continue-on-error:\n%s", step)
		}
	}
	if readers == 0 {
		t.Fatal("no step shows the shared platform candidates")
	}
}

// A re-run keeps run_id: without the attempt the save is refused, and a restore key naming only the
// run would prefix-match that run's older attempts ahead of newer runs' entries.
func TestWorkflowCacheKeysNameTheAttempt(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"readings", "prominence"} {
		found := map[string]int{}
		for _, step := range strings.Split(string(b), "\n      - ") {
			if !strings.Contains(step, "path: data/"+name+".json\n") || !strings.Contains(step, "uses: actions/cache/") {
				continue
			}
			// A fragment holding several steps would let one step's lines answer for another's.
			if strings.Count(step, "uses:") != 1 {
				t.Fatalf("cannot tell the workflow's steps apart:\n%s", step)
			}
			for _, action := range []string{"restore", "save"} {
				if strings.Contains(step, "uses: actions/cache/"+action+"@") {
					found[action]++
				}
			}
			if !strings.Contains(step, "\n          key: "+name+"-${{ github.run_id }}-${{ github.run_attempt }}\n") {
				t.Errorf("%s cache key does not name the attempt:\n%s", name, step)
			}
		}
		if found["restore"] != 1 || found["save"] != 1 {
			t.Fatalf("want one restore and one save step for %s, found %v", name, found)
		}
	}
}
