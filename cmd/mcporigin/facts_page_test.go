package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// The facts pages (site/facts/index.html and its Japanese twin site/ja/facts/index.html) explain
// the facts and tiers for people. These tests keep each in step with schema/feed.schema.json: the
// page names every fact letter, result, tier and auth kind the schema has, and nothing the schema
// does not, and with the language's catalogue (site/assets/i18n), which every other page takes its
// labels from.

func readRepoJSON(t *testing.T, rel string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// headingText is the text of a row's header cell as a reader sees it: the decorative marks
// (aria-hidden) are left out.
func headingText(row *html.Node) string {
	var sb strings.Builder
	var collect func(n *html.Node)
	collect = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if v, _ := attr(n, "aria-hidden"); v == "true" {
				return
			}
		}
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	for c := row.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "th" {
			collect(c)
			break
		}
	}
	return strings.TrimSpace(sb.String())
}

// pageNames is what the page says about the schema's vocabulary, by data attribute.
type pageNames struct {
	facts   map[string]string   // letter -> data-key
	results map[string][]string // letter -> data-result values of its section
	ids     map[string]int      // every id, counted
	tiers   []string
	auths   []string
	whys    []string // data-unconfirmed-by, in the page's order
}

func readPage(t *testing.T, rel string, cat catalogue) pageNames {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := html.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	p := pageNames{facts: map[string]string{}, results: map[string][]string{}, ids: map[string]int{}}
	var section string
	var visit func(n *html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if id, ok := attr(n, "id"); ok {
				p.ids[id]++
			}
			if letter, ok := attr(n, "data-fact"); ok {
				key, _ := attr(n, "data-key")
				if id, _ := attr(n, "id"); id != letter {
					t.Errorf("section of fact %s has id %q: the server page links to #%s", letter, id, letter)
				}
				p.facts[letter] = key
				section = letter
				defer func() { section = "" }()
			}
			if v, _ := attr(n, "class"); v == "fact-letter" {
				if got := textOf(n); got != section {
					t.Errorf("the heading of fact %s shows %q", section, got)
				}
			}
			if n.Data == "section" && section != "" {
				if got, want := sectionHeading(n), section+" "+cat.str(t, "facts", section, "name"); got != want {
					t.Errorf("fact %s: the heading is %q, the catalogue says %q", section, got, want)
				}
			}
			if r, ok := attr(n, "data-result"); ok {
				if section == "" {
					t.Errorf("data-result %q outside a fact section", r)
				}
				if got := headingText(n); got != r {
					t.Errorf("fact %s: the row for %q is headed %q", section, r, got)
				}
				p.results[section] = append(p.results[section], r)
			}
			if v, ok := attr(n, "data-tier"); ok {
				if got, want := headingText(n), cat.str(t, "tiers", v); got != want {
					t.Errorf("tier %q is headed %q, the catalogue labels it %q", v, got, want)
				}
				p.tiers = append(p.tiers, v)
			}
			if v, ok := attr(n, "data-unconfirmed-by"); ok {
				if got := headingText(n); got != v {
					t.Errorf("unconfirmedBy %q is headed %q", v, got)
				}
				// The second cell is the catalogue's label, as the filter and the badge show it.
				cells := children(n, "td")
				if len(cells) != 3 {
					t.Errorf("unconfirmedBy %q: %d cells after the heading, want 3", v, len(cells))
				} else if got, want := textOf(cells[0]), cat.str(t, "unconfirmedBy", v, "label"); got != want {
					t.Errorf("unconfirmedBy %q is labelled %q, the catalogue %q", v, got, want)
				}
				p.whys = append(p.whys, v)
			}
			if v, ok := attr(n, "data-auth-kind"); ok {
				if got := headingText(n); got != v {
					t.Errorf("auth.kind %q is headed %q", v, got)
				}
				p.auths = append(p.auths, v)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(doc)
	return p
}

func textOf(n *html.Node) string {
	var sb strings.Builder
	var collect func(n *html.Node)
	collect = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(n)
	return strings.TrimSpace(sb.String())
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

func strs(t *testing.T, v any) []string {
	t.Helper()
	list, ok := v.([]any)
	if !ok {
		t.Fatalf("not a list: %v", v)
	}
	var out []string
	for _, e := range list {
		s, ok := e.(string)
		if !ok {
			t.Fatalf("not a string: %v", e)
		}
		out = append(out, s)
	}
	return out
}

func obj(t *testing.T, v any, path ...string) map[string]any {
	t.Helper()
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("no object at %v", path)
		}
		v = m[k]
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("no object at %v", path)
	}
	return m
}

func TestFactsPageMatchesSchema(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			factsPageMatchesSchema(t, pagePathOf(lang, "facts"), loadCatalogues(t)[lang])
		})
	}
}

func factsPageMatchesSchema(t *testing.T, rel string, cat catalogue) {
	var schema map[string]any
	readRepoJSON(t, "schema/feed.schema.json", &schema)
	defs := obj(t, schema, "$defs")
	page := readPage(t, rel, cat)

	// Fact letters: the catalog's results are keyed by letter, the full facts by name, and each
	// name's description says its letter ("N.").
	letters := sorted(strs(t, obj(t, defs, "catalogRemote", "properties", "facts")["required"]))
	var pageLetters []string
	for l := range page.facts {
		pageLetters = append(pageLetters, l)
	}
	if got := sorted(pageLetters); !slices.Equal(got, letters) {
		t.Errorf("fact letters: page %v, schema %v", got, letters)
	}
	props := obj(t, defs, "facts", "properties")
	for key, v := range props {
		letter := strings.TrimSuffix(obj(t, v)["description"].(string), ".")
		if page.facts[letter] != key {
			t.Errorf("fact %s: page names key %q, schema %q", letter, page.facts[letter], key)
		}
	}
	if len(props) != len(page.facts) {
		t.Errorf("page has %d facts, schema %d", len(page.facts), len(props))
	}

	// Results: every fact section lists every result the schema allows, once.
	want := sorted(strs(t, obj(t, defs, "fact", "properties", "result")["enum"]))
	catalog := obj(t, defs, "catalogRemote", "properties", "facts", "properties")
	for letter := range page.facts {
		if got := sorted(strs(t, obj(t, catalog[letter])["enum"])); !slices.Equal(got, want) {
			t.Errorf("schema: catalog result of %s is %v, a full fact's is %v", letter, got, want)
		}
		if got := sorted(page.results[letter]); !slices.Equal(got, want) {
			t.Errorf("fact %s: page explains results %v, schema has %v", letter, got, want)
		}
	}

	// Tiers and authentication kinds.
	if got, want := sorted(page.tiers), sorted(strs(t, obj(t, defs, "remote", "properties", "tier")["enum"])); !slices.Equal(got, want) {
		t.Errorf("tiers: page %v, schema %v", got, want)
	}
	if got, want := sorted(page.auths), sorted(strs(t, obj(t, defs, "auth", "properties", "kind")["enum"])); !slices.Equal(got, want) {
		t.Errorf("auth.kind: page %v, schema %v", got, want)
	}

	// Why a remote is unconfirmed: every value of the schema, once, in the spec's order, and the
	// catalogue's labels (the filter's options and the badge's text) say the same.
	whys := strs(t, obj(t, defs, "unconfirmedBy")["enum"])
	if !slices.Equal(page.whys, whys) {
		t.Errorf("unconfirmedBy: page %v, schema %v", page.whys, whys)
	}
	for _, kind := range []string{"remote", "catalogRemote"} {
		if got := obj(t, defs, kind, "properties", "unconfirmedBy")["$ref"]; got != "#/$defs/unconfirmedBy" {
			t.Errorf("%s.unconfirmedBy refers to %v", kind, got)
		}
	}
	for _, v := range whys {
		if got, want := cat.str(t, "whyOptions", v), cat.str(t, "unconfirmedBy", v, "label"); got != want {
			t.Errorf("filter option %q reads %q, its label %q", v, got, want)
		}
	}

	for id, n := range page.ids {
		if n > 1 {
			t.Errorf("id %q appears %d times", id, n)
		}
	}

	// The summary table names every fact as the catalogue does, and each fact's link says the same.
	doc := parseRepoHTML(t, rel)
	rows := 0
	walk(doc, func(n *html.Node) {
		if n.Data != "tr" || !hasAncestorClass(n, "summary") {
			return
		}
		cells := children(n, "th", "td")
		if len(cells) != 3 {
			return
		}
		a := firstElement(cells[0], "a")
		if a == nil {
			return
		}
		rows++
		letter := textOf(a)
		name := cat.str(t, "facts", letter, "name")
		if got := textOf(cells[1]); got != name {
			t.Errorf("summary row %s names the fact %q, the catalogue %q", letter, got, name)
		}
		if got, _ := attr(a, "aria-label"); got != letter+" "+name {
			t.Errorf("summary row %s: aria-label %q, want %q", letter, got, letter+" "+name)
		}
	})
	if rows != len(page.facts) {
		t.Errorf("the summary table has %d facts, the page %d", rows, len(page.facts))
	}
}

// sectionHeading is a fact section's h2 as read: "N Namespace".
func sectionHeading(section *html.Node) string {
	h2 := firstElement(section, "h2")
	if h2 == nil {
		return ""
	}
	return strings.Join(strings.Fields(textOf(h2)), " ")
}

// /facts/ is a static file: the Function only answers the paths _routes.json includes. A site
// that carries the page must assemble with a feed without a collision.
func TestFactsPageIsStatic(t *testing.T) {
	// The Japanese page is as static, and both are carried by the assembled site.
	var routes struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	}
	readRepoJSON(t, "site/_routes.json", &routes)
	for _, r := range routes.Include {
		if strings.HasPrefix("/facts/", strings.TrimSuffix(r, "*")) {
			t.Errorf("_routes.json includes %q: /facts/ would reach the Function", r)
		}
	}
	dir := t.TempDir()
	pub := filepath.Join(dir, "public")
	writeFiles(t, pub, map[string]string{"v0/origin.json": `{"generatedAt":"2026-12-06T00:00:00Z"}`, "api.json": "[]"})
	out := filepath.Join(dir, "dist")
	if _, err := assemble(out, filepath.Join("..", "..", "site"), pub); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"facts/index.html", "ja/facts/index.html"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(rel))); err != nil {
			t.Error(err)
		}
	}
}
