package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/k-k1/mcporigin/internal/feed"
)

// siteMarker is a file every assembly contains. assemble replaces an existing output directory
// only when it holds one, so a mistyped --out never deletes a directory it did not make.
const siteMarker = "_routes.json"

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
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return err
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
			return copyFile(dst, p)
		})
		if err != nil {
			return 0, err
		}
	}

	if err := os.RemoveAll(out); err != nil {
		return 0, err
	}
	if err := os.Rename(tmp, out); err != nil {
		return 0, err
	}
	ok = true
	return files, nil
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
