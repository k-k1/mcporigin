package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"slices"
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
	writeFiles(t, pub, map[string]string{feed.InfoFile: `{"generatedAt":"2026-12-06T03:04:05Z"}`, "api.json": "[]"})
	return dir, site, pub
}

func TestAssembleCombinesBoth(t *testing.T) {
	dir, site, pub := sources(t)
	out := filepath.Join(dir, "dist")
	n, err := assemble(out, site, pub)
	if err != nil {
		t.Fatal(err)
	}
	if n != 7 { // the five copied, one versioned asset and sitemap.xml
		t.Errorf("files = %d, want 7", n)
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

func TestAssembleVersionsAssetGraph(t *testing.T) {
	dir, site, pub := sources(t)
	const module = `import "./i18n/en.js";`
	writeFiles(t, site, map[string]string{
		"index.html":        `<script src="/assets/theme.js"></script><link rel="stylesheet" href="/assets/main.css"><script type="module" src="/assets/a.js"></script><a href="/assets/a.js">Source</a>`,
		"ja/index.html":     `<script src="/assets/theme.js"></script><script type="module" src="/assets/a.js"></script><a href="/assets/a.js">ソース</a>`,
		"assets/a.js":       module,
		"assets/i18n/en.js": `export const label = "old";`,
		"assets/main.css":   "body { color: red; }",
		"assets/theme.js":   "/* Bootstrap */",
	})
	out := filepath.Join(dir, "dist")
	build := func(label string) string {
		t.Helper()
		if _, err := assemble(out, site, pub); err != nil {
			t.Fatal(err)
		}
		releases, err := os.ReadDir(filepath.Join(out, siteAssetDir))
		if err != nil || len(releases) != 1 {
			t.Fatalf("asset releases = %v, err = %v, want one", releases, err)
		}
		release := releases[0].Name()
		prefix := "/" + siteAssetDir + "/" + release + "/"
		read := func(rel string) string {
			t.Helper()
			b, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		for _, page := range []string{"index.html", "ja/index.html"} {
			html := read(page)
			if !strings.Contains(html, `src="`+prefix+`a.js"`) {
				t.Errorf("%s did not use the versioned script: %s", page, html)
			}
			if !strings.Contains(html, `src="/assets/theme.js"`) || !strings.Contains(html, `<a href="/assets/a.js">`) {
				t.Errorf("%s did not keep the stable bootstrap and source link: %s", page, html)
			}
		}
		if html := read("index.html"); !strings.Contains(html, `href="`+prefix+`main.css"`) {
			t.Errorf("index.html did not use the versioned style: %s", html)
		}
		if got := read(prefix + "a.js"); got != module {
			t.Errorf("versioned module changed its relative import: %q", got)
		}
		if got := read(prefix + "i18n/en.js"); !strings.Contains(got, label) {
			t.Errorf("versioned dependency = %q, want %q", got, label)
		}
		return release
	}
	before := build("old")
	writeFiles(t, site, map[string]string{"assets/i18n/en.js": `export const label = "new";`})
	after := build("new")
	if before == after {
		t.Errorf("changing only a dependency reused asset release %s", before)
	}
	if got := build("new"); got != after {
		t.Errorf("unchanged assets produced release %s, want %s", got, after)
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

func TestAssembleWritesTheSitemap(t *testing.T) {
	dir, site, pub := sources(t)
	out := filepath.Join(dir, "dist")
	if _, err := assemble(out, site, pub); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "sitemap.xml"))
	if err != nil {
		t.Fatal(err)
	}
	// Well-formed XML in the sitemaps.org namespace, with the xhtml one declared for the alternates.
	var doc struct {
		XMLName xml.Name
		URLs    []struct {
			Loc     string `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 loc"`
			Lastmod string `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 lastmod"`
			Links   []struct {
				Rel      string `xml:"rel,attr"`
				Hreflang string `xml:"hreflang,attr"`
				Href     string `xml:"href,attr"`
			} `xml:"http://www.w3.org/1999/xhtml link"`
		} `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 url"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("sitemap.xml is not well-formed: %v\n%s", err, raw)
	}
	if doc.XMLName.Space != "http://www.sitemaps.org/schemas/sitemap/0.9" || doc.XMLName.Local != "urlset" {
		t.Errorf("root is %v, want sitemaps.org urlset", doc.XMLName)
	}
	if !strings.Contains(string(raw), `xmlns:xhtml="http://www.w3.org/1999/xhtml"`) {
		t.Error("the xhtml namespace is not declared")
	}
	var locs []string
	for _, u := range doc.URLs {
		locs = append(locs, u.Loc)
		page, ja := strings.CutPrefix(u.Loc, "https://mcporigin.dev/ja")
		if !ja {
			page = strings.TrimPrefix(u.Loc, "https://mcporigin.dev")
		}
		if u.Lastmod != "2026-12-06T03:04:05Z" {
			t.Errorf("%s: lastmod %q, want the publication's generatedAt", u.Loc, u.Lastmod)
		}
		var got []string
		for _, l := range u.Links {
			if l.Rel != "alternate" {
				t.Errorf("%s: link rel %q", u.Loc, l.Rel)
			}
			got = append(got, l.Hreflang+"="+l.Href)
		}
		want := []string{"en=https://mcporigin.dev" + page, "ja=https://mcporigin.dev/ja" + page, "x-default=https://mcporigin.dev" + page}
		if !slices.Equal(got, want) {
			t.Errorf("%s: alternates %v, want %v", u.Loc, got, want)
		}
	}
	wantLocs := []string{
		"https://mcporigin.dev/", "https://mcporigin.dev/facts/", "https://mcporigin.dev/docs/", "https://mcporigin.dev/stats/",
		"https://mcporigin.dev/ja/", "https://mcporigin.dev/ja/facts/", "https://mcporigin.dev/ja/docs/", "https://mcporigin.dev/ja/stats/",
	}
	if !slices.Equal(locs, wantLocs) {
		t.Errorf("urls %v, want exactly %v", locs, wantLocs)
	}
}

func TestSitemapNeedsADatedPublicationAndIsNeverShadowed(t *testing.T) {
	dir, site, pub := sources(t)
	out := filepath.Join(dir, "dist")
	for _, info := range []string{`{}`, `{"generatedAt":"yesterday"}`, `{"generatedAt":"2026-12-06"}`, `[`} {
		writeFiles(t, pub, map[string]string{feed.InfoFile: info})
		if _, err := assemble(out, site, pub); err == nil || !strings.Contains(err.Error(), feed.InfoFile) {
			t.Errorf("info %s: err = %v, want a refusal naming %s", info, err, feed.InfoFile)
		}
	}
	writeFiles(t, pub, map[string]string{feed.InfoFile: `{"generatedAt":"2026-12-06T03:04:05+09:00"}`})
	if _, err := assemble(out, site, pub); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(out, "sitemap.xml")); !strings.Contains(string(raw), "<lastmod>2026-12-05T18:04:05Z</lastmod>") {
		t.Errorf("an offset is not turned into UTC:\n%s", raw)
	}
	// A hand-written sitemap in the site would be overwritten silently: it is refused instead.
	writeFiles(t, site, map[string]string{"sitemap.xml": "stale"})
	if _, err := assemble(filepath.Join(dir, "dist2"), site, pub); err == nil || !strings.Contains(err.Error(), "sitemap.xml") {
		t.Errorf("err = %v, want a collision on sitemap.xml", err)
	}
}

// The docs name /v0/urlkeys.json as the conformance suite of a client that normalises URLs itself:
// the deploy directory must hold the very cases this repository is tested with.
func TestAssembledSiteServesTheURLKeyCases(t *testing.T) {
	want, err := os.ReadFile(filepath.Join("..", "..", "internal", "feed", "testdata", "urlkeys.json"))
	if err != nil {
		t.Fatal(err)
	}
	pub := filepath.Join(t.TempDir(), "public")
	info := feed.Info{SchemaVersion: feed.SchemaVersion, SpecVersion: feed.SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z"}
	if err := feed.Write(pub, nil, info, 100, nil); err != nil {
		t.Fatal(err)
	}
	dist := filepath.Join(t.TempDir(), "dist")
	if _, err := assemble(dist, filepath.Join("..", "..", "site"), pub); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dist, "v0", "urlkeys.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("v0/urlkeys.json is %d bytes and differs from internal/feed/testdata/urlkeys.json (%d bytes)", len(got), len(want))
	}
}
