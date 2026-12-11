package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// No rule of the header may show its parts in another order than the document's.
func TestHeaderStylesDoNotReorder(t *testing.T) {
	css, err := os.ReadFile(filepath.Join("..", "..", "site", "assets", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	header := regexp.MustCompile(`header\.site|\.header-tools|\.theme-control|\.repo-link|\.brand`)
	reorder := regexp.MustCompile(`[{;]\s*order\s*:|-reverse`)
	for _, rule := range regexp.MustCompile(`[^{}]+\{[^{}]*\}`).FindAllString(string(css), -1) {
		if header.MatchString(rule) && reorder.MatchString(rule) {
			t.Errorf("the header is reordered by %q", strings.TrimSpace(rule))
		}
	}
}

// Every page with the site header links to the repository from it. The link is an icon, so it is
// named by aria-label in the page's language, and it sits outside the theme control, which stays
// hidden where theme.js does not reveal it.
func TestEveryHeaderLinksToTheRepository(t *testing.T) {
	const repo = "https://github.com/k-k1/mcporigin"
	names := map[string]string{"en": "GitHub repository", "ja": "GitHub のリポジトリ"}
	root := filepath.Join("..", "..", "site")
	headers := 0
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".html" {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		doc := parseRepoHTML(t, "site/"+rel)
		lang := mustAttr(firstElement(doc, "html"), "lang")
		walk(doc, func(header *html.Node) {
			if header.Data != "header" || !hasClass(header, "site") {
				return
			}
			headers++
			// The narrow header shows the tools beside the brand and the nav below them. The
			// document has the same order, so that the keyboard's order is the visible one.
			var order []string
			for _, c := range children(header, "a", "div", "nav", "label") {
				order = append(order, c.Data+"."+mustAttr(c, "class"))
			}
			if want := []string{"a.brand", "div.header-tools", "nav."}; !slices.Equal(order, want) {
				t.Errorf("%s: the header holds %v, want %v", rel, order, want)
			}
			var links []*html.Node
			walk(header, func(n *html.Node) {
				// The narrowest screens hide the control's text, which they find by this class.
				if hasClass(n, "theme-control") {
					if text := firstElement(n, "span"); text == nil || !hasClass(text, "theme-label") {
						t.Errorf("%s: the theme control's text needs the class theme-label", rel)
					}
				}
				if n.Data == "a" && mustAttr(n, "href") == repo {
					links = append(links, n)
				}
			})
			if len(links) != 1 {
				t.Errorf("%s: %d links to %s in the header, want 1", rel, len(links), repo)
				return
			}
			link := links[0]
			if got, want := mustAttr(link, "aria-label"), names[lang]; got != want {
				t.Errorf("%s: the repository link is named %q, want %q", rel, got, want)
			}
			if hasAncestorClass(link, "theme-control") {
				t.Errorf("%s: the repository link is hidden with the theme control", rel)
			}
			if icon := firstElement(link, "svg"); icon == nil || mustAttr(icon, "aria-hidden") != "true" {
				t.Errorf("%s: the repository link needs an inline icon hidden from assistive technology", rel)
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if headers != 11 {
		t.Errorf("found %d site headers, want 11", headers)
	}
}
