package feed

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The manifest and the Sigstore bundle that signs it, which the workflow writes next to it
// (SPEC.md, Feed, Manifest).
const (
	ManifestFile       = "v0/manifest.json"
	ManifestBundleFile = ManifestFile + ".sigstore.json"
)

// manifestSegment is a path segment that a request names as it is written: nothing a URL reads as
// something else (#, ?, %), and no leading "." or "_", which the host may not upload or reads itself.
var manifestSegment = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// servedAsNamed reports whether the host serves the file at rel under that very path. wrangler does
// not upload node_modules or .DS_Store, and Pages redirects an .html file to another URL.
func servedAsNamed(rel string) bool {
	for seg := range strings.SplitSeq(rel, "/") {
		if !manifestSegment.MatchString(seg) || seg == "node_modules" {
			return false
		}
	}
	return !strings.EqualFold(path.Ext(rel), ".html")
}

// manifestDirs are the directories of the deploy directory the manifest covers: the feed and its
// schema, not the website.
var manifestDirs = []string{"v0", "schema"}

// Manifest lists the bytes of one publication.
type Manifest struct {
	SchemaVersion int            `json:"schemaVersion"`
	SpecVersion   string         `json:"specVersion"`
	GeneratedAt   string         `json:"generatedAt"`
	Files         []ManifestItem `json:"files"`
}

// ManifestItem is one file: its path as it is requested, and what it must hash to.
type ManifestItem struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// functionRoutes reads which paths of the deploy directory a function answers, from the host's own
// _routes.json: an included path that is not excluded is never served from its file.
func functionRoutes(dir string) (func(path string) bool, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "_routes.json"))
	if err != nil {
		return nil, err
	}
	var routes struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	}
	if err := json.Unmarshal(raw, &routes); err != nil {
		return nil, fmt.Errorf("_routes.json: %w", err)
	}
	// A "*" stands for any text, slashes included, wherever it is in a rule.
	match := func(patterns []string, p string) bool {
		return slices.ContainsFunc(patterns, func(pattern string) bool {
			glob := strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*")
			return regexp.MustCompile("^" + glob + "$").MatchString(p)
		})
	}
	return func(p string) bool { return match(routes.Include, p) && !match(routes.Exclude, p) }, nil
}

// BuildManifest hashes the feed in the deploy directory dir as it is, so it has to be called when
// nothing will write there any more. The manifest and the bundle of an earlier call are left out.
// The publication's own fields are those of its v0/origin.json.
func BuildManifest(dir string) (*Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(InfoFile)))
	if err != nil {
		return nil, err
	}
	var info Info
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, fmt.Errorf("%s: %w", InfoFile, err)
	}
	if _, err := time.Parse(time.RFC3339, info.GeneratedAt); err != nil || info.SpecVersion == "" || info.SchemaVersion == 0 {
		return nil, fmt.Errorf("%s: schemaVersion, specVersion and generatedAt are required", InfoFile)
	}
	routed, err := functionRoutes(dir)
	if err != nil {
		return nil, err
	}
	// The two files the workflow adds are not listed, and a client must get them all the same.
	for _, name := range []string{ManifestFile, ManifestBundleFile} {
		if routed("/" + name) {
			return nil, fmt.Errorf("%s: a function answers this path (_routes.json), not the file", name)
		}
	}
	m := &Manifest{SchemaVersion: info.SchemaVersion, SpecVersion: info.SpecVersion, GeneratedAt: info.GeneratedAt}
	for _, top := range manifestDirs {
		err := filepath.WalkDir(filepath.Join(dir, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			// A link would be hashed as one file and could be deployed as another.
			if !d.Type().IsRegular() {
				return fmt.Errorf("%s: not a regular file", p)
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if rel == ManifestFile || rel == ManifestBundleFile {
				return nil
			}
			// Left out, it would be served and not covered; listed, a client could not fetch it.
			if !servedAsNamed(rel) {
				return fmt.Errorf("%s: the host does not serve a file of this name as it is", rel)
			}
			if routed("/" + rel) {
				return fmt.Errorf("%s: a function answers this path (_routes.json), not the file", rel)
			}
			item, err := manifestItem(p)
			if err != nil {
				return err
			}
			item.Path = "/" + rel
			m.Files = append(m.Files, item)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(m.Files, func(a, b ManifestItem) int { return strings.Compare(a.Path, b.Path) })
	return m, nil
}

func manifestItem(path string) (ManifestItem, error) {
	f, err := os.Open(path)
	if err != nil {
		return ManifestItem{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return ManifestItem{}, err
	}
	return ManifestItem{SHA256: hex.EncodeToString(h.Sum(nil)), Size: n}, nil
}
