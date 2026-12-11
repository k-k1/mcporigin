package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/net/html"
)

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
