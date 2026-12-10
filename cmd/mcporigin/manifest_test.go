package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The identity the documented verification expects, and the issuer.
const (
	signerIdentity = "https://github.com/k-k1/mcporigin/.github/workflows/readings.yml@refs/heads/main"
	signerIssuer   = "https://token.actions.githubusercontent.com"
)

const testInfo = `{"schemaVersion":3,"specVersion":"9.9-draft","generatedAt":"2026-12-10T03:17:00Z"}`

// manifestDist is a deploy directory in small, with the site's own _routes.json.
func manifestDist(t *testing.T) string {
	t.Helper()
	routes, err := os.ReadFile(filepath.Join("..", "..", "site", "_routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"_routes.json":            string(routes),
		feed.InfoFile:             testInfo,
		"v0/servers/pages/0.json": "page",
		"v0/servers.json":         "sorts before the directory's files",
		"v0/changes.atom":         "",
		"schema/feed.schema.json": "schema",
		"index.html":              "the website is not covered",
		"assets/urlkey.js":        "nor its scripts",
		"server-head/00.json":     "nor what the server pages read",
		"_headers":                "nor the host's rules",
	})
	return dir
}

func readManifest(t *testing.T, dir string) (feed.Manifest, []byte) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(feed.ManifestFile)))
	if err != nil {
		t.Fatal(err)
	}
	var m feed.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m, b
}

func TestManifestListsTheFeed(t *testing.T) {
	dir := manifestDist(t)
	if err := runManifest([]string{"--dir", dir}); err != nil {
		t.Fatal(err)
	}
	m, raw := readManifest(t, dir)
	if m.SchemaVersion != 3 || m.SpecVersion != "9.9-draft" || m.GeneratedAt != "2026-12-10T03:17:00Z" {
		t.Errorf("not the publication's own: %+v", m)
	}
	var paths []string
	for _, f := range m.Files {
		paths = append(paths, f.Path)
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if f.SHA256 != hex.EncodeToString(sum[:]) || f.Size != int64(len(b)) {
			t.Errorf("%s: %s, %d bytes", f.Path, f.SHA256, f.Size)
		}
	}
	want := []string{"/schema/feed.schema.json", "/v0/changes.atom", "/v0/origin.json", "/v0/servers.json", "/v0/servers/pages/0.json"}
	if !slices.Equal(paths, want) {
		t.Errorf("files %q, want %q", paths, want)
	}
	// The empty file keeps its size: the schema requires it.
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	schema, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	const id = "https://mcporigin.dev/schema/feed.schema.json"
	if err := c.AddResource(id, schema); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(id + "#/$defs/manifest")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(doc); err != nil {
		t.Error(err)
	}

	// A second run over its own output and a bundle lists neither, and writes the same bytes.
	writeFiles(t, dir, map[string]string{feed.ManifestBundleFile: "{}"})
	if err := runManifest([]string{"--dir", dir}); err != nil {
		t.Fatal(err)
	}
	if _, again := readManifest(t, dir); string(again) != string(raw) {
		t.Errorf("the second manifest differs:\n%s", again)
	}
}

func TestManifestRefuses(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, dir string){
		"no origin.json": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(feed.InfoFile))); err != nil {
				t.Fatal(err)
			}
		},
		"no generatedAt": func(t *testing.T, dir string) {
			writeFiles(t, dir, map[string]string{feed.InfoFile: `{"schemaVersion":3,"specVersion":"9.9-draft"}`})
		},
		"a link": func(t *testing.T, dir string) {
			if err := os.Symlink("origin.json", filepath.Join(dir, "v0", "link.json")); err != nil {
				t.Fatal(err)
			}
		},
		"a fragment in a name": func(t *testing.T, dir string) {
			writeFiles(t, dir, map[string]string{"v0/extra#draft.json": "{}"})
		},
		"a query in a name":   func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/a?b.json": "{}"}) },
		"an escape in a name": func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/a%20.json": "{}"}) },
		"a space in a name":   func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/a b.json": "{}"}) },
		"a dot file":          func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/.DS_Store": "x"}) },
		"a temporary file":    func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/.tmp-1": "x"}) },
		"a page":              func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/index.html": "x"}) },
		"a page, upper case":  func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/A.HTML": "x"}) },
		"node_modules": func(t *testing.T, dir string) {
			writeFiles(t, dir, map[string]string{"v0/node_modules/a.json": "x"})
		},
		"the lookup's path": func(t *testing.T, dir string) { writeFiles(t, dir, map[string]string{"v0/lookup": "{}"}) },
		"the list's path": func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, "v0", "servers")); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, "v0", "servers.json")); err != nil {
				t.Fatal(err)
			}
			writeFiles(t, dir, map[string]string{"v0/servers": "{}"})
		},
		"a path under the list's": func(t *testing.T, dir string) {
			writeFiles(t, dir, map[string]string{"v0/servers/x/versions/latest": "{}"})
		},
		"no _routes.json": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "_routes.json")); err != nil {
				t.Fatal(err)
			}
		},
		"no schema directory": func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, "schema")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		dir := manifestDist(t)
		spoil(t, dir)
		if err := runManifest([]string{"--dir", dir}); err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(feed.ManifestFile))); !os.IsNotExist(err) {
			t.Errorf("%s: a manifest was written", name)
		}
	}
}

// --check passes on the directory the manifest was made of, with the bundle beside it, and fails
// when a file changed, went or appeared, writing nothing.
func TestManifestCheck(t *testing.T) {
	for name, spoil := range map[string]map[string]string{
		"":        nil,
		"changed": {"v0/servers/pages/0.json": "pagE"},
		"added":   {"v0/new.json": "{}"},
	} {
		dir := manifestDist(t)
		if err := runManifest([]string{"--dir", dir}); err != nil {
			t.Fatal(err)
		}
		_, before := readManifest(t, dir)
		writeFiles(t, dir, map[string]string{feed.ManifestBundleFile: "{}"})
		writeFiles(t, dir, spoil)
		if err := runManifest([]string{"--dir", dir, "--check"}); (err != nil) != (spoil != nil) {
			t.Errorf("%q: %v", name, err)
		}
		if _, after := readManifest(t, dir); string(after) != string(before) {
			t.Errorf("%q: --check wrote the manifest", name)
		}
	}
	dir := manifestDist(t)
	if err := runManifest([]string{"--dir", dir}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "v0", "changes.atom")); err != nil {
		t.Fatal(err)
	}
	if err := runManifest([]string{"--dir", dir, "--check"}); err == nil {
		t.Error("a file is gone: no error")
	}
}

// The rules of _routes.json as the host reads them: a "*" anywhere stands for any text. The
// manifest's own two paths must reach their files too, though they are not listed.
func TestManifestReadsTheRoutes(t *testing.T) {
	for _, c := range []struct {
		routes string
		ok     bool
	}{
		{`{"include":["/v0/servers/*.json"]}`, false},
		{`{"include":["/*/pages/*"]}`, false},
		{`{"include":["/*"],"exclude":["/v0/*.json","/v0/*.atom","/schema/*"]}`, true},
		// A rule's "." is only a dot.
		{`{"include":["/v0/originxjson","/v0/*.jso"]}`, true},
		{`{"include":["/v0/manifest.json"]}`, false},
		{`{"include":["/v0/manifest.json.sigstore.json"]}`, false},
		// Everything but the listed files goes to a function: the pair too.
		{`{"include":["/*"],"exclude":["/v0/origin.json","/v0/servers*","/v0/changes.atom","/schema/*"]}`, false},
	} {
		dir := manifestDist(t)
		writeFiles(t, dir, map[string]string{"_routes.json": c.routes})
		if err := runManifest([]string{"--dir", dir}); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.routes, err)
		}
	}
}

// The manifest and its bundle count towards the host's limit of files: over it, the deploy would
// fail, so no manifest is made and the publication goes out without one.
func TestManifestKeepsRoomForItselfAndItsBundle(t *testing.T) {
	dir := manifestDist(t)
	n, err := countFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := feed.MaxFiles
	t.Cleanup(func() { feed.MaxFiles = old })
	feed.MaxFiles = n + 1
	if err := runManifest([]string{"--dir", dir}); !errors.Is(err, feed.ErrLimit) {
		t.Errorf("room for one file: %v", err)
	}
	feed.MaxFiles = n + 2
	if err := runManifest([]string{"--dir", dir}); err != nil {
		t.Errorf("room for two: %v", err)
	}
}

// The manifest and its bundle are cached alike, and never served without asking again.
func TestManifestHeaders(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "site", "_headers"))
	if err != nil {
		t.Fatal(err)
	}
	rules := map[string][]string{}
	cur := ""
	for line := range strings.SplitSeq(string(raw), "\n") {
		switch {
		case strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, " "):
			rules[cur] = append(rules[cur], strings.TrimSpace(line))
		default:
			cur = strings.TrimSpace(line)
		}
	}
	want := []string{"! Cache-Control", "Cache-Control: public, max-age=0, must-revalidate"}
	for _, name := range []string{feed.ManifestFile, feed.ManifestBundleFile} {
		if got := rules["/"+name]; !slices.Equal(got, want) {
			t.Errorf("/%s: %q, want %q", name, got, want)
		}
	}
}

// The documents give the command the workflow's own identity passes, and the same one everywhere,
// with a cosign that checks it: before 3.1.3 and 2.6.5 an old-format bundle skipped the identity.
func TestVerificationCommandIsDocumented(t *testing.T) {
	for _, rel := range []string{"SPEC.md", "site/docs/index.html", "site/ja/docs/index.html"} {
		b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"cosign verify-blob --bundle manifest.json.sigstore.json", "--certificate-identity " + signerIdentity, "--certificate-oidc-issuer " + signerIssuer, "3.1.6", "2.6.6", "GHSA-fx35-mq7g-6g98"} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s lacks %q", rel, want)
			}
		}
		// curl reports the last transfer only: without this a failed manifest download goes on.
		if strings.HasSuffix(rel, ".html") && !strings.Contains(string(b), "curl -fsS --fail-early --compressed --remote-name-all") {
			t.Errorf("%s: the two downloads do not stop at a failure", rel)
		}
	}
}
