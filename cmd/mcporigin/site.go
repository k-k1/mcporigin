package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"golang.org/x/net/html"
)

// siteMarker is a file every assembly contains. assemble replaces an existing output directory
// only when it holds one, so a mistyped --out never deletes a directory it did not make.
const siteMarker = "_routes.json"

const siteAssetDir = "site-assets"

// SitemapFile is written by assemble, from the publication's date, so it is in neither source.
const SitemapFile = "sitemap.xml"

// siteOrigin is where the site is served; the sitemap's URLs are absolute, as the protocol requires.
const siteOrigin = "https://mcporigin.dev"

// sitemapPages are the static pages in the sitemap, as English paths; each is listed in both
// languages (Japanese under /ja/), as are the pages of the indexable servers (head.go). 404.html
// is not a page.
var sitemapPages = []string{"/", "/facts/", "/docs/", "/stats/"}

// maxSitemapURLs is the protocol's limit for one sitemap.
const maxSitemapURLs = 50000

// serverPath is a server page's English path, as the Function writes it in its canonical URL.
func serverPath(name string) string {
	return "/server/?name=" + encodeURIComponent(name)
}

// encodeURIComponent is JavaScript's, so that the sitemap and the pages spell a URL alike.
func encodeURIComponent(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("-_.!~*'()", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// sitemap renders the sitemaps.org urlset for the pages, each with its alternates in both
// languages (hreflang en, ja and x-default, the English page) and lastmod, the publication's time.
func sitemap(lastmod time.Time, servers []string) []byte {
	pages := slices.Clone(sitemapPages)
	for _, name := range servers {
		pages = append(pages, serverPath(name))
	}
	var b bytes.Buffer
	esc := func(s string) string {
		var e bytes.Buffer
		_ = xml.EscapeText(&e, []byte(s))
		return e.String()
	}
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">` + "\n")
	mod := lastmod.UTC().Format("2006-01-02T15:04:05Z")
	for _, lang := range []string{"", "/ja"} {
		for _, p := range pages {
			fmt.Fprintf(&b, "  <url>\n    <loc>%s</loc>\n    <lastmod>%s</lastmod>\n", esc(siteOrigin+lang+p), mod)
			for _, alt := range [][2]string{{"en", p}, {"ja", "/ja" + p}, {"x-default", p}} {
				fmt.Fprintf(&b, "    <xhtml:link rel=\"alternate\" hreflang=\"%s\" href=\"%s\"/>\n", alt[0], esc(siteOrigin+alt[1]))
			}
			b.WriteString("  </url>\n")
		}
	}
	b.WriteString("</urlset>\n")
	return b.Bytes()
}

// publicationTime reads when the feed in pub was generated, from its publication info.
func publicationTime(pub string) (time.Time, error) {
	raw, err := os.ReadFile(filepath.Join(pub, feed.InfoFile))
	if err != nil {
		return time.Time{}, err
	}
	var info struct {
		GeneratedAt string `json:"generatedAt"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return time.Time{}, fmt.Errorf("%s: %w", feed.InfoFile, err)
	}
	t, err := time.Parse(time.RFC3339, info.GeneratedAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("%s: generatedAt %q is not a date and time: %w", feed.InfoFile, info.GeneratedAt, err)
	}
	return t, nil
}

func runSite(args []string) error {
	fs := flag.NewFlagSet("site", flag.ExitOnError)
	site := fs.String("site", "site", "the website's static files")
	pub := fs.String("public", "public", "the feed, as publish wrote it")
	out := fs.String("out", "dist", "deploy directory, replaced whole")
	_ = fs.Parse(args)

	n, err := assemble(*out, *site, *pub)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "site: %d files in %s\n", n, *out)
	return nil
}

// assemble copies the website and the feed into one directory for the host, which serves a
// single directory per deployment. A path present in both is an error rather than a silent
// overwrite: the site must never shadow a feed file, nor the feed a page. The result is built
// beside out and moved into place, so a failure leaves the previous assembly as it was.
func assemble(out, site, pub string) (int, error) {
	out = filepath.Clean(out)
	if _, err := os.Stat(filepath.Join(site, siteMarker)); err != nil {
		return 0, fmt.Errorf("%s has no %s: not the website's directory", site, siteMarker)
	}
	if fi, err := os.Stat(filepath.Join(pub, feed.InfoFile)); err != nil || fi.IsDir() {
		return 0, fmt.Errorf("%s has no %s: run publish first", pub, feed.InfoFile)
	}
	lastmod, err := publicationTime(pub)
	if err != nil {
		return 0, err
	}
	// The marker check below would accept the website's own directory, so out must be apart
	// from both sources before anything is replaced.
	for _, src := range []string{site, pub} {
		if overlaps(out, src) {
			return 0, fmt.Errorf("--out %s overlaps %s", out, src)
		}
	}
	if _, err := os.Stat(out); err == nil {
		if _, err := os.Stat(filepath.Join(out, siteMarker)); err != nil {
			return 0, fmt.Errorf("%s exists and is not an earlier assembly; refusing to replace it", out)
		}
	}
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.MkdirTemp(parent, "."+filepath.Base(out)+".site-*")
	if err != nil {
		return 0, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()
	if err := os.Chmod(tmp, 0o755); err != nil {
		return 0, err
	}

	files := 0
	for _, src := range []string{site, pub} {
		var pages []string
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
			}
			if rel == siteAssetDir {
				return fmt.Errorf("%s is reserved for the assembled assets", siteAssetDir)
			}
			dst := filepath.Join(tmp, rel)
			switch {
			case d.IsDir():
				return os.MkdirAll(dst, 0o755)
			case !d.Type().IsRegular():
				return fmt.Errorf("%s: not a regular file", p)
			}
			if _, err := os.Lstat(dst); err == nil {
				return fmt.Errorf("%s is in more than one source", filepath.ToSlash(rel))
			}
			if files++; files > feed.MaxFiles {
				return fmt.Errorf("%w: more than %d files", feed.ErrLimit, feed.MaxFiles)
			}
			if src == site && filepath.Ext(rel) == ".html" {
				pages = append(pages, dst)
			}
			return copyFile(dst, p)
		})
		if err != nil {
			return 0, err
		}
		if src == site {
			added, err := versionSiteAssets(tmp, pages, feed.MaxFiles-files-1)
			if err != nil {
				return 0, err
			}
			files += added
		}
	}

	heads, indexed, err := writeHeads(tmp, pub, feed.MaxFiles-files-1)
	if err != nil {
		return 0, err
	}
	files += heads
	if n := 2 * (len(sitemapPages) + len(indexed)); n > maxSitemapURLs {
		return 0, fmt.Errorf("%w: %d URLs for one sitemap, over %d", feed.ErrLimit, n, maxSitemapURLs)
	}

	// The sitemap is made here, so a copy of it in either source would be shadowed: refuse it as
	// any other path in more than one place.
	if files >= feed.MaxFiles {
		return 0, fmt.Errorf("%w: more than %d files", feed.ErrLimit, feed.MaxFiles)
	}
	sm := filepath.Join(tmp, SitemapFile)
	if _, err := os.Lstat(sm); err == nil {
		return 0, fmt.Errorf("%s is in more than one source", SitemapFile)
	}
	if err := os.WriteFile(sm, sitemap(lastmod, indexed), 0o644); err != nil {
		return 0, err
	}
	files++

	if err := os.RemoveAll(out); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, out); err != nil {
		return 0, err
	}
	ok = true
	return files, nil
}

// The HTML points into a versioned copy of the whole asset tree. Relative imports resolve within
// that copy, so a cached entry point and its dependencies cannot come from different releases.
// Stable /assets/ URLs remain available for links to the source, such as urlkey.js in the docs.
func versionSiteAssets(site string, pages []string, room int) (int, error) {
	root := filepath.Join(site, "assets")
	hash := sha256.New()
	var assets []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root && os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s: not a regular file", p)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		hash.Write([]byte(filepath.ToSlash(rel) + "\x00"))
		hash.Write(sum[:])
		assets = append(assets, rel)
		return nil
	})
	if err != nil || len(assets) == 0 {
		return 0, err
	}
	if len(assets) > room {
		return 0, fmt.Errorf("%w: more than %d files", feed.ErrLimit, feed.MaxFiles)
	}
	release := hex.EncodeToString(hash.Sum(nil))
	for _, asset := range assets {
		dst := filepath.Join(site, siteAssetDir, release, asset)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return 0, err
		}
		if err := copyFile(dst, filepath.Join(root, asset)); err != nil {
			return 0, err
		}
	}
	for _, page := range pages {
		if err := versionSiteHTML(page, release); err != nil {
			return 0, err
		}
	}
	return len(assets), nil
}

func versionSiteHTML(path, release string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	doc, err := html.Parse(f)
	f.Close()
	if err != nil {
		return err
	}
	prefix := "/" + siteAssetDir + "/" + release + "/"
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		for i, attr := range node.Attr {
			if (node.Data == "script" && attr.Key == "src") || (node.Data == "link" && attr.Key == "href") {
				if asset, ok := strings.CutPrefix(attr.Val, "/assets/"); ok && asset != "theme.js" {
					// The independent theme bootstrap also handles failed versioned asset loads.
					node.Attr[i].Val = prefix + asset
				}
			}
		}
	}
	var rendered bytes.Buffer
	if err := html.Render(&rendered, doc); err != nil {
		return err
	}
	if rendered.Len() > feed.MaxFileBytes {
		return fmt.Errorf("%w: %s is %d bytes after adding asset versions, over %d", feed.ErrLimit, path, rendered.Len(), feed.MaxFileBytes)
	}
	return os.WriteFile(path, rendered.Bytes(), 0o644)
}

// overlaps reports whether one of a and b is the other or inside it.
func overlaps(a, b string) bool {
	a, errA := filepath.Abs(a)
	b, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return true
	}
	inside := func(x, y string) bool {
		rel, err := filepath.Rel(y, x)
		return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
	}
	return inside(a, b) || inside(b, a)
}

func copyFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	if fi.Size() > int64(feed.MaxFileBytes) {
		return fmt.Errorf("%w: %s is %d bytes, over %d", feed.ErrLimit, src, fi.Size(), feed.MaxFileBytes)
	}
	w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, in); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
