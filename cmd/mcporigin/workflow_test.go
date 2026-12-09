package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// rawNames are the files that hold the Registry's URLs as they are (SPEC.md, Archive, Where the raw
// form may be): the Registry snapshot, the judge's per-server results and the readings, in any
// compression and as the cache's sealed copy.
var rawNames = regexp.MustCompile(`(^|/)(registry|origin|readings)(\.|-|$)`)

// workflowPaths returns, for each step of the workflow that uses the action, its `path:` lines.
func workflowPaths(t *testing.T, action string) [][]string {
	t.Helper()
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, step := range regexp.MustCompile(`(?m)^      - `).Split(string(b), -1) {
		if !strings.Contains(step, "uses: "+action) {
			continue
		}
		var paths []string
		lines := strings.Split(step, "\n")
		for i, l := range lines {
			v, ok := strings.CutPrefix(strings.TrimSpace(l), "path:")
			if !ok {
				continue
			}
			if v = strings.TrimSpace(v); v != "" && v != "|" && v != ">" && v != "|-" {
				paths = append(paths, v)
				continue
			}
			for _, n := range lines[i+1:] {
				if strings.TrimSpace(n) == "" || !strings.HasPrefix(n, "            ") {
					break
				}
				paths = append(paths, strings.TrimSpace(n))
			}
		}
		out = append(out, paths)
	}
	return out
}

// Anyone signed in can download an artifact of a public repository: no raw file is uploaded,
// whatever ARCHIVE_ENABLED says.
func TestWorkflowUploadsNoRawFile(t *testing.T) {
	steps := workflowPaths(t, "actions/upload-artifact")
	if len(steps) == 0 {
		t.Fatal("no upload-artifact step was found: the parser or the workflow changed")
	}
	for _, paths := range steps {
		if len(paths) == 0 {
			t.Fatal("an upload-artifact step has no path the test could read")
		}
		for _, p := range paths {
			if rawNames.MatchString(p) || strings.Contains(p, "*") {
				t.Errorf("artifact path %q is a raw file or a pattern that could match one", p)
			}
		}
	}
}

// The cache is readable by pull requests from forks: it keeps the sealed file only.
func TestWorkflowCachesNoRawFile(t *testing.T) {
	var all [][]string
	for _, a := range []string{"actions/cache/save", "actions/cache@", "actions/cache/restore"} {
		all = append(all, workflowPaths(t, a)...)
	}
	sealed := false
	for _, paths := range all {
		for _, p := range paths {
			if p == "data/readings.sealed" {
				sealed = true
			}
			if rawNames.MatchString(p) && p != "data/readings.sealed" && p != "data/readings.json" {
				t.Errorf("cache path %q is a raw file", p)
			}
		}
	}
	if !sealed {
		t.Error("the readings are not cached as data/readings.sealed")
	}
	// The unsealed file is only restored (from a cache of the former form), never saved.
	for _, paths := range workflowPaths(t, "actions/cache/save") {
		for _, p := range paths {
			if p == "data/readings.json" {
				t.Error("data/readings.json is saved to the cache unsealed")
			}
		}
	}
}

func TestRawNamesMatch(t *testing.T) {
	for p, want := range map[string]bool{
		"data/registry.json.gz": true, "data/origin.json.gz": true, "data/readings.json": true,
		"data/readings.json.gz": true, "data/readings.sealed": true, "registry.json": true,
		"data/summary.json": false, "data/public.tar.gz": false, "data/overlay-candidates.json": false,
		"data/dist.tar.gz": false, "public/v0/history.json": false, "data/prominence.json": false,
	} {
		if rawNames.MatchString(p) != want {
			t.Errorf("%s: want %v", p, want)
		}
	}
}
