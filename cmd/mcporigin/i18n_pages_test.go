package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/html"
)

// The site is in two languages: English at the root and Japanese under /ja/, as static files. These
// tests keep the two in step: the same structure, the same code and links, the labels of the
// catalogue (site/assets/i18n, the one place the scripts and the pages take them from), and the
// host's rules (_routes.json, _headers) that make /ja/ static, cached and script-safe.

const siteURL = "https://mcporigin.dev"

// pageNames are the pages of the site that exist in both languages, by path.
var languagePages = map[string]string{"home": "/", "server": "/server/", "facts": "/facts/", "docs": "/docs/", "stats": "/stats/"}

func pagePathOf(lang, name string) string {
	p := languagePages[name]
	if name == "home" {
		p = "/"
	}
	rel := "site" + p + "index.html"
	if lang == "ja" {
		rel = "site/ja" + p + "index.html"
	}
	return rel
}

// ---- the catalogues, read from the scripts themselves ----------------------------------------

type catalogue map[string]any

var (
	cataloguesOnce sync.Once
	catalogues     map[string]catalogue
	cataloguesErr  error
)

// loadCatalogues asks node for the catalogues (the scripts are the source of truth, there is no
// second copy): functions come out as "__fn__". The test is skipped where node is not installed,
// as the snippet tests are.
func loadCatalogues(t *testing.T) map[string]catalogue {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed; the catalogues are scripts")
	}
	cataloguesOnce.Do(func() {
		entry, err := filepath.Abs(filepath.Join("..", "..", "site", "assets", "i18n", "index.js"))
		if err != nil {
			cataloguesErr = err
			return
		}
		script := fmt.Sprintf(`import(%q).then((m) => process.stdout.write(JSON.stringify(m.CATALOGUES, (k, v) => (typeof v === "function" ? "__fn__" : v))))`, "file://"+entry)
		out, err := exec.Command(node, "--input-type=module", "-e", script).Output()
		if err != nil {
			cataloguesErr = fmt.Errorf("node: %w", err)
			return
		}
		cataloguesErr = json.Unmarshal(out, &catalogues)
	})
	if cataloguesErr != nil {
		t.Fatal(cataloguesErr)
	}
	return catalogues
}

// str reads a string of the catalogue by its path.
func (c catalogue) str(t *testing.T, path ...string) string {
	t.Helper()
	var v any = map[string]any(c)
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("catalogue has no %v", path)
		}
		v = m[k]
	}
	s, ok := v.(string)
	if !ok || s == "__fn__" {
		t.Fatalf("catalogue %v is not a plain string: %v", path, v)
	}
	return s
}

// ---- HTML helpers -----------------------------------------------------------------------------

func parseRepoHTML(t *testing.T, rel string) *html.Node {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := html.Parse(f)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return doc
}

func walk(n *html.Node, f func(*html.Node)) {
	if n.Type == html.ElementNode {
		f(n)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, f)
	}
}

func children(n *html.Node, tags ...string) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && slices.Contains(tags, c.Data) {
			out = append(out, c)
		}
	}
	return out
}

func firstElement(n *html.Node, tag string) *html.Node {
	var found *html.Node
	walk(n, func(e *html.Node) {
		if found == nil && e != n && e.Data == tag {
			found = e
		}
	})
	return found
}

func hasClass(n *html.Node, class string) bool {
	v, _ := attr(n, "class")
	return slices.Contains(strings.Fields(v), class)
}

func hasAncestorClass(n *html.Node, class string) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Type == html.ElementNode && hasClass(p, class) {
			return true
		}
	}
	return false
}

// pageFacts is what one page of the site says about itself.
type pageFacts struct {
	lang       string
	skeleton   []string // the block structure: tags with their ids, classes and data attributes
	links      []string // every href of an <a>, but the language switch's, as it would read in English
	rawLinks   []string // the same, as written
	code       []string // the text of every <code> and <pre>
	scripts    []string
	alternates []string // hreflang=href of the <link rel=alternate>
	canonical  []string // href of every <link rel=canonical>
	switches   []*html.Node
}

var blockTags = map[string]bool{
	"main": true, "header": true, "footer": true, "section": true, "aside": true, "nav": true, "details": true, "summary": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "p": true, "ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true,
	"table": true, "caption": true, "thead": true, "tbody": true, "tr": true, "th": true, "td": true, "pre": true, "form": true,
	"button": true, "select": true, "option": true, "input": true, "label": true,
}

// normaliseLink maps a link of a Japanese page to the English page it stands for.
func normaliseLink(href string) string {
	if href == "/ja" {
		return "/"
	}
	if rest, ok := strings.CutPrefix(href, "/ja/"); ok {
		return "/" + rest
	}
	return href
}

func readFacts(t *testing.T, rel string) pageFacts {
	t.Helper()
	doc := parseRepoHTML(t, rel)
	var p pageFacts
	walk(doc, func(n *html.Node) {
		switch n.Data {
		case "html":
			p.lang, _ = attr(n, "lang")
		case "a":
			href, ok := attr(n, "href")
			if !ok {
				return
			}
			if hasClass(n, "lang-switch") {
				p.switches = append(p.switches, n)
				return
			}
			p.rawLinks = append(p.rawLinks, href)
			p.links = append(p.links, normaliseLink(href))
		case "code", "pre":
			if n.Data == "code" && n.Parent != nil && n.Parent.Data == "pre" {
				return // the <pre> already holds it
			}
			p.code = append(p.code, textOf(n))
		case "script":
			src, _ := attr(n, "src")
			p.scripts = append(p.scripts, src)
		case "link":
			rel, _ := attr(n, "rel")
			h, _ := attr(n, "href")
			switch rel {
			case "alternate":
				l, _ := attr(n, "hreflang")
				p.alternates = append(p.alternates, l+"="+h)
			case "canonical":
				p.canonical = append(p.canonical, h)
			}
		}
		if blockTags[n.Data] {
			s := n.Data
			if id, ok := attr(n, "id"); ok {
				s += "#" + id
			}
			if c, ok := attr(n, "class"); ok {
				s += "." + strings.Join(strings.Fields(c), ".")
			}
			for _, a := range n.Attr {
				if strings.HasPrefix(a.Key, "data-") || a.Key == "type" || a.Key == "value" || a.Key == "scope" {
					s += "[" + a.Key + "=" + a.Val + "]"
				}
			}
			p.skeleton = append(p.skeleton, s)
		}
	})
	return p
}

// ---- the pages in both languages --------------------------------------------------------------

func TestJapanesePagesMirrorTheEnglishOnes(t *testing.T) {
	for name, path := range languagePages {
		t.Run(name, func(t *testing.T) {
			en, ja := readFacts(t, pagePathOf("en", name)), readFacts(t, pagePathOf("ja", name))
			if en.lang != "en" || ja.lang != "ja" {
				t.Errorf("<html lang>: en page %q, ja page %q", en.lang, ja.lang)
			}
			if !slices.Equal(en.skeleton, ja.skeleton) {
				t.Errorf("the structure differs:\n%s", diff(en.skeleton, ja.skeleton))
			}
			// Same links (the ja ones read as English), same sections and anchors.
			if a, b := sorted(en.links), sorted(ja.links); !slices.Equal(a, b) {
				t.Errorf("the links differ:\n%s", diff(a, b))
			}
			// Code, field names and examples are not translated: byte for byte the same.
			if only, extra := multisetDiff(en.code, ja.code); len(only)+len(extra) > 0 {
				t.Errorf("the code differs: only in en %q, only in ja %q", only, extra)
			}
			if !slices.Equal(en.scripts, ja.scripts) {
				t.Errorf("scripts: en %v, ja %v", en.scripts, ja.scripts)
			}
			// hreflang: the same three alternates on both pages, whatever the page's own language.
			want := []string{"en=" + siteURL + path, "ja=" + siteURL + "/ja" + path, "x-default=" + siteURL + path}
			for lang, p := range map[string]pageFacts{"en": en, "ja": ja} {
				if got := sorted(p.alternates); !slices.Equal(got, sorted(want)) {
					t.Errorf("%s page: alternates %v, want %v", lang, got, want)
				}
			}
			// canonical: each page names itself, in its own language, and is one of the alternates.
			for lang, p := range map[string]pageFacts{"en": en, "ja": ja} {
				self := siteURL + path
				if lang == "ja" {
					self = siteURL + "/ja" + path
				}
				want := []string{self}
				if name == "server" {
					want = nil // one file serves every ?name=; see TestServerPagesHaveNoCanonical
				}
				if !slices.Equal(p.canonical, want) {
					t.Errorf("%s page: canonical %v, want %v", lang, p.canonical, want)
				}
				if len(want) == 1 && !slices.Contains(p.alternates, map[string]string{"en": "en", "ja": "ja"}[lang]+"="+self) {
					t.Errorf("%s page: canonical %s is not among its hreflang alternates %v", lang, self, p.alternates)
				}
			}
			// The switch leads to the other language's page, and says so.
			for lang, p := range map[string]pageFacts{"en": en, "ja": ja} {
				if len(p.switches) != 1 {
					t.Fatalf("%s page has %d language switches", lang, len(p.switches))
				}
				href, _ := attr(p.switches[0], "href")
				hl, _ := attr(p.switches[0], "hreflang")
				wantHref, wantLang := "/ja"+path, "ja"
				if lang == "ja" {
					wantHref, wantLang = path, "en"
				}
				if href != wantHref || hl != wantLang {
					t.Errorf("%s page: switch is %q (%q), want %q (%q)", lang, href, hl, wantHref, wantLang)
				}
			}
			// A link inside a page stays in the page's language.
			for _, l := range en.rawLinks {
				if strings.HasPrefix(l, "/ja") {
					t.Errorf("English page links into /ja/: %s", l)
				}
			}
			for _, l := range ja.rawLinks {
				if strings.HasPrefix(l, "/") && !strings.HasPrefix(l, "/ja/") && !isSharedPath(l) {
					t.Errorf("Japanese page leaves /ja/: %s", l)
				}
			}
		})
	}
}

// isSharedPath is a path both languages serve from the same file: assets and data.
func isSharedPath(p string) bool {
	for _, prefix := range []string{"/assets/", "/v0/", "/schema/"} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// multisetDiff returns what a has that b lacks, and the reverse, counting repeats.
func multisetDiff(a, b []string) (onlyA, onlyB []string) {
	count := map[string]int{}
	for _, s := range a {
		count[s]++
	}
	for _, s := range b {
		count[s]--
	}
	for s, n := range count {
		for ; n > 0; n-- {
			onlyA = append(onlyA, s)
		}
		for ; n < 0; n++ {
			onlyB = append(onlyB, s)
		}
	}
	slices.Sort(onlyA)
	slices.Sort(onlyB)
	return
}

func diff(a, b []string) string {
	var sb strings.Builder
	n := max(len(a), len(b))
	shown := 0
	for i := 0; i < n && shown < 8; i++ {
		var x, y string
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			fmt.Fprintf(&sb, "  #%d en: %q\n       ja: %q\n", i, x, y)
			shown++
		}
	}
	return sb.String()
}

// The labels the static pages repeat are the catalogue's: the badges, the filters, the legend.
func TestStaticLabelsAreTheCataloguesOwn(t *testing.T) {
	cats := loadCatalogues(t)
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			cat := cats[lang]
			doc := parseRepoHTML(t, pagePathOf(lang, "home"))
			badges, options, legends, views := 0, 0, 0, 0
			walk(doc, func(n *html.Node) {
				switch {
				case n.Data == "span" && hasClass(n, "badge"):
					for _, c := range strings.Fields(mustAttr(n, "class")) {
						if tier, ok := strings.CutPrefix(c, "tier-"); ok {
							badges++
							if got, want := textOf(n), cat.str(t, "tiers", tier); got != want {
								t.Errorf("badge %s reads %q, the catalogue %q", tier, got, want)
							}
						}
					}
				case n.Data == "option" && n.Parent != nil && n.Parent.Data == "select":
					group := map[string]string{"tier": "tierOptions", "auth": "authOptions", "why": "whyOptions", "theme": "theme"}[mustAttr(n.Parent, "id")]
					options++
					if got, want := textOf(n), cat.str(t, group, mustAttr(n, "value")); got != want {
						t.Errorf("%s option %q reads %q, the catalogue %q", group, mustAttr(n, "value"), got, want)
					}
				case n.Data == "button" && mustAttr(n, "data-view") != "":
					views++
					if got, want := textOf(n), cat.str(t, "views", mustAttr(n, "data-view")); got != want {
						t.Errorf("view button %q reads %q, the catalogue %q", mustAttr(n, "data-view"), got, want)
					}
				case mustAttr(n, "id") == "toggle-filters":
					if got, want := textOf(n), cat.str(t, "catalog", "moreFilters"); got != want {
						t.Errorf("filter button reads %q, the catalogue %q", got, want)
					}
				case n.Data == "summary" && n.Parent != nil && mustAttr(n.Parent, "id") == "why-breakdown":
					if got, want := textOf(n), cat.str(t, "catalog", "whyBreakdown"); got != want {
						t.Errorf("breakdown summary reads %q, the catalogue %q", got, want)
					}
				case n.Data == "div" && n.Parent != nil && hasClass(n.Parent, "legend"):
					legends++
					dt, dd := firstElement(n, "dt"), firstElement(n, "dd")
					tier := strings.TrimPrefix(mustAttr(firstElement(dt, "span"), "class"), "badge tier-")
					if got, want := textOf(dd), cat.str(t, "tierMeaning", tier); got != want {
						t.Errorf("legend %s reads %q, the catalogue %q", tier, got, want)
					}
				}
			})
			if badges != 4 || options != 20 || legends != 4 || views != 3 {
				t.Errorf("found %d tier badges, %d select options, %d legend rows, %d view buttons; want 4, 20, 4, 3", badges, options, legends, views)
			}
		})
	}
}

func mustAttr(n *html.Node, key string) string {
	v, _ := attr(n, key)
	return v
}

// The 404 page serves both languages, whatever the address: each in its own section, each
// linking within its language.
func TestNotFoundPageHasBothLanguages(t *testing.T) {
	doc := parseRepoHTML(t, "site/404.html")
	langs := map[string][]string{}
	walk(doc, func(n *html.Node) {
		if n.Data != "section" {
			return
		}
		lang := mustAttr(n, "lang")
		walk(n, func(a *html.Node) {
			if a.Data == "a" {
				langs[lang] = append(langs[lang], mustAttr(a, "href"))
			}
		})
	})
	if len(langs["en"]) == 0 || len(langs["ja"]) == 0 {
		t.Fatalf("404.html needs a section for each language: %v", langs)
	}
	for _, l := range langs["ja"] {
		if !strings.HasPrefix(l, "/ja/") {
			t.Errorf("Japanese part of 404.html links to %s", l)
		}
	}
	for _, l := range langs["en"] {
		if strings.HasPrefix(l, "/ja") {
			t.Errorf("English part of 404.html links to %s", l)
		}
	}
}

// ---- the host's rules ---------------------------------------------------------------------------

// sitePages lists every HTML page of the site as the address it is served at.
func sitePages(t *testing.T) []string {
	t.Helper()
	var pages []string
	root := filepath.Join("..", "..", "site")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".html" {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel == "404.html" {
			return nil
		}
		pages = append(pages, "/"+strings.TrimSuffix(rel, "index.html"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(pages, "/ja/") || !slices.Contains(pages, "/ja/facts/") {
		t.Fatalf("site pages %v lack the Japanese ones", pages)
	}
	return pages
}

// matches is how _routes.json and _headers write a path: exact, or a prefix ending in "*".
func matches(pattern, path string) bool {
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return strings.HasPrefix(path, prefix)
	}
	return pattern == path
}

func TestJapanesePagesAreStaticAndCachedLikeTheEnglishOnes(t *testing.T) {
	var routes struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	}
	readRepoJSON(t, "site/_routes.json", &routes)
	headers, err := os.ReadFile(filepath.Join("..", "..", "site", "_headers"))
	if err != nil {
		t.Fatal(err)
	}
	// A rule is a path line, then its indented headers.
	type rule struct {
		pattern string
		headers []string
	}
	var rules []rule
	for _, line := range strings.Split(string(headers), "\n") {
		switch {
		case strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, " "):
			rules[len(rules)-1].headers = append(rules[len(rules)-1].headers, strings.TrimSpace(line))
		default:
			rules = append(rules, rule{pattern: strings.TrimSpace(line)})
		}
	}
	for _, page := range sitePages(t) {
		// The server pages alone go through a Function, which writes each server's tags.
		server := strings.HasSuffix(page, "/server/")
		for _, inc := range routes.Include {
			if matches(inc, page) && !(server && inc == page) {
				t.Errorf("_routes.json includes %q: %s would reach a Function", inc, page)
			}
		}
		if server && !slices.Contains(routes.Include, page) {
			t.Errorf("_routes.json does not send %s to its Function", page)
		}
		// Exactly one rule sets Cache-Control (two would be joined with a comma), and it is a
		// revalidating one, like the English pages'.
		var cache []string
		for _, r := range rules {
			for _, h := range r.headers {
				if strings.HasPrefix(h, "Cache-Control:") && matches(r.pattern, page) {
					cache = append(cache, r.pattern+" "+h)
				}
			}
		}
		if len(cache) != 1 || !strings.Contains(cache[0], "must-revalidate") {
			t.Errorf("%s: Cache-Control rules %v, want exactly one that revalidates", page, cache)
		}
	}
	// The policy has no room for inline code, so no page may need it.
	csp := ""
	for _, r := range rules {
		for _, h := range r.headers {
			if strings.HasPrefix(h, "Content-Security-Policy:") {
				csp = h
			}
		}
	}
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe-inline") {
		t.Errorf("CSP changed: %s", csp)
	}
}

func TestNoPageNeedsInlineScriptOrStyle(t *testing.T) {
	err := filepath.WalkDir(filepath.Join("..", "..", "site"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".html" {
			return err
		}
		rel, _ := filepath.Rel(filepath.Join("..", "..", "site"), p)
		walk(parseRepoHTML(t, "site/"+filepath.ToSlash(rel)), func(n *html.Node) {
			if n.Data == "style" {
				t.Errorf("%s: <style> is blocked by the CSP", rel)
			}
			if n.Data == "script" {
				if src, ok := attr(n, "src"); !ok || !strings.HasPrefix(src, "/assets/") {
					t.Errorf("%s: <script> must be a file under /assets/ (src %q)", rel, src)
				}
			}
			for _, a := range n.Attr {
				if a.Key == "style" || strings.HasPrefix(a.Key, "on") {
					t.Errorf("%s: <%s %s> is inline code", rel, n.Data, a.Key)
				}
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A paragraph left in English on a Japanese page would keep the structure, links and code the
// comparison above checks. So every piece of prose of a /ja/ page, leaving its code out, must
// contain Japanese, unless it is only names and code.
func TestJapanesePagesHaveNoEnglishProse(t *testing.T) {
	latinWord := regexp.MustCompile(`[A-Za-z]{4,}[^A-Za-z]+[A-Za-z]{2,}|[A-Za-z]{6,}`)
	japanese := regexp.MustCompile(`[\x{3040}-\x{30ff}\x{4e00}-\x{9fff}]`)
	keepEnglish := regexp.MustCompile(`\b(pass|fail|unknown|SPEC\.md|Facts|Tiers|Authentication)\b`)
	prose := map[string]bool{"p": true, "li": true, "h1": true, "h2": true, "h3": true, "h4": true, "summary": true, "dd": true, "dt": true, "td": true, "th": true, "label": true, "caption": true, "button": true, "option": true}
	for name := range languagePages {
		rel := pagePathOf("ja", name)
		walk(parseRepoHTML(t, rel), func(n *html.Node) {
			if !prose[n.Data] || mustAttr(n, "lang") == "en" {
				return
			}
			// Feed vocabulary (the results) and the names of SPEC.md's sections stay as they are.
			text := keepEnglish.ReplaceAllString(proseText(n), " ")
			if latinWord.MatchString(text) && !japanese.MatchString(text) {
				t.Errorf("%s: <%s> has no Japanese: %q", rel, n.Data, strings.Join(strings.Fields(text), " "))
			}
		})
	}
}

// proseText is an element's text without its code, its feed names (a link that holds only code)
// and the parts marked as another language.
func proseText(n *html.Node) string {
	var sb strings.Builder
	var collect func(*html.Node)
	collect = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode && (n.Data == "code" || n.Data == "pre" || mustAttr(n, "lang") == "en" || mustAttr(n, "aria-hidden") == "true") {
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			collect(c)
		}
	}
	collect(n)
	return sb.String()
}

// ---- for search engines -------------------------------------------------------------------------

// The server pages are one file for every ?name=. A static canonical would tell a search engine that
// every server is /server/ (or, with ?name= written in, that every server is that one), so they
// carry none; each ?name= URL is then its own page to the engine. A script setting it would only be
// seen by an engine that renders it. Per-server pages and URLs are a separate piece of work.
func TestServerPagesHaveNoCanonical(t *testing.T) {
	for _, rel := range []string{"site/server/index.html", "site/ja/server/index.html"} {
		if got := readFacts(t, rel).canonical; len(got) != 0 {
			t.Errorf("%s has canonical %v: the Function writes each server's own", rel, got)
		}
		// Served as it is when the Function cannot answer, so it must not get any server listed.
		var robots []string
		walk(parseRepoHTML(t, rel), func(n *html.Node) {
			if n.Data == "meta" && mustAttr(n, "name") == "robots" {
				robots = append(robots, mustAttr(n, "content"))
			}
		})
		if !slices.Equal(robots, []string{"noindex"}) {
			t.Errorf("%s: robots meta %v, want noindex", rel, robots)
		}
	}
	scripts, _ := filepath.Glob(filepath.Join("..", "..", "site", "assets", "*.js"))
	for _, f := range scripts {
		if raw, err := os.ReadFile(f); err == nil && strings.Contains(string(raw), `"canonical"`) {
			t.Errorf("%s sets a canonical; only the host does", f)
		}
	}
}

// Every static page is in the sitemap (the servers' own pages are added per publication); the
// 404 page is in neither and says noindex.
func TestSitemapListsTheStaticPages(t *testing.T) {
	var want []string
	for _, p := range sitePages(t) {
		if strings.HasSuffix(p, "/server/") {
			continue
		}
		want = append(want, siteURL+p)
	}
	var got []string
	for _, lang := range []string{"", "/ja"} {
		for _, p := range sitemapPages {
			got = append(got, siteURL+lang+p)
		}
	}
	if !slices.Equal(sorted(want), sorted(got)) {
		t.Errorf("sitemap pages %v, site pages %v", got, want)
	}
}

func TestNotFoundPageIsNoindex(t *testing.T) {
	var robots []string
	walk(parseRepoHTML(t, "site/404.html"), func(n *html.Node) {
		if n.Data == "meta" {
			if name, _ := attr(n, "name"); name == "robots" {
				c, _ := attr(n, "content")
				robots = append(robots, c)
			}
		}
	})
	if !slices.Equal(robots, []string{"noindex"}) {
		t.Errorf("404.html robots meta %v, want noindex", robots)
	}
	if got := readFacts(t, "site/404.html").canonical; len(got) != 0 {
		t.Errorf("404.html has canonical %v", got)
	}
}

// robots.txt and the sitemap are static files for crawlers: not routed to a Function, a content
// type and cache rule each, the data kept out of search results by header and not by robots.txt
// (a crawler blocked there would never see the header), and the CSP untouched.
func TestCrawlerFilesAndRobotsHeaders(t *testing.T) {
	var routes struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	}
	readRepoJSON(t, "site/_routes.json", &routes)
	headers, err := os.ReadFile(filepath.Join("..", "..", "site", "_headers"))
	if err != nil {
		t.Fatal(err)
	}
	rules := map[string][]string{}
	cur := ""
	for _, line := range strings.Split(string(headers), "\n") {
		switch {
		case strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "":
		case strings.HasPrefix(line, " "):
			rules[cur] = append(rules[cur], strings.TrimSpace(line))
		default:
			cur = strings.TrimSpace(line)
		}
	}
	for _, p := range []string{"/sitemap.xml", "/robots.txt"} {
		for _, inc := range routes.Include {
			if matches(inc, p) {
				t.Errorf("_routes.json includes %q: %s would reach a Function", inc, p)
			}
		}
		if len(rules[p]) == 0 {
			t.Errorf("_headers has no rule for %s", p)
		}
	}
	if !slices.Contains(rules["/sitemap.xml"], "Content-Type: application/xml; charset=utf-8") {
		t.Errorf("sitemap rules %v", rules["/sitemap.xml"])
	}
	if !slices.Contains(rules["/robots.txt"], "Content-Type: text/plain; charset=utf-8") {
		t.Errorf("robots.txt rules %v", rules["/robots.txt"])
	}
	for _, p := range []string{"/v0/*", "/schema/*", "/server-head/*"} {
		if !slices.Contains(rules[p], "X-Robots-Tag: noindex") {
			t.Errorf("%s rules %v lack X-Robots-Tag: noindex", p, rules[p])
		}
	}
	// HSTS is on every file through "/*" alone: 30 days, no includeSubDomains, no preload. A second
	// rule with it would be joined with a comma by the host and break the value.
	const hsts = "Strict-Transport-Security: max-age=2592000"
	if !slices.Contains(rules["/*"], hsts) {
		t.Errorf("/* rules %v lack %s", rules["/*"], hsts)
	}
	for pattern, hs := range rules {
		for _, h := range hs {
			if strings.HasPrefix(h, "Strict-Transport-Security:") && pattern != "/*" {
				t.Errorf("%s sets %s: only /* does", pattern, h)
			}
			if strings.HasPrefix(h, "X-Robots-Tag:") && pattern != "/v0/*" && pattern != "/schema/*" && pattern != "/server-head/*" {
				t.Errorf("%s sets %s: only the data is noindex", pattern, h)
			}
		}
	}
	robots, err := os.ReadFile(filepath.Join("..", "..", "site", "robots.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(robots), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	if !slices.Contains(lines, "Sitemap: "+siteURL+"/sitemap.xml") {
		t.Errorf("robots.txt does not announce the sitemap: %v", lines)
	}
	for _, l := range lines {
		if strings.HasPrefix(strings.ToLower(l), "disallow:") && strings.TrimSpace(l[len("disallow:"):]) != "" {
			t.Errorf("robots.txt blocks crawling: %s", l)
		}
	}
}
