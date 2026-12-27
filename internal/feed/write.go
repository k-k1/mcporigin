package feed

import (
	"bytes"
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Layout of the published directory (SPEC.md, Feed).
const (
	PagesDir    = "v0/servers/pages" // <n>.json; page 0 is the first, nextCursor names the next
	ByNameDir   = "v0/by-name"       // <shard>.json, see Shard
	ByURLDir    = "v0/by-url"        // <shard>.json, see NormalizeURL and URLShard
	CatalogDir  = "v0/catalog"       // <n>.json, the catalog's parts, listed in origin.json
	NotableDir  = "v0/notable"       // <n>.json, the notable list's parts, listed in origin.json
	InfoFile    = "v0/origin.json"
	URLKeysFile = "v0/urlkeys.json" // the conformance cases of URL normalisation (SPEC.md, By URL)
)

// PagePath is where page n of the servers is published.
func PagePath(n int) string { return filepath.Join(PagesDir, strconv.Itoa(n)+".json") }

// CatalogPartServers is how many servers a catalog part holds. A part is about 360 bytes a server
// (3.5 MiB for 10,000), so the catalog grows by files, never past the host's cap in one.
var CatalogPartServers = 10000

// NotablePartServers is how many servers a part of the notable list holds. A notable server is about
// 600 bytes, so a part is about 6 MiB and the list, too, grows by files.
var NotablePartServers = 10000

// Limits of the host (Cloudflare Pages): a file larger than MaxFileBytes or a site with more than
// MaxFiles files cannot be deployed. Write fails before it replaces the previous publication.
var (
	MaxFileBytes = 25 << 20
	MaxFiles     = 20000
)

// ErrLimit is returned when the feed would not fit the host's limits.
var ErrLimit = errors.New("feed exceeds the host's limits")

// Page is one page of the Registry's generic API.
type Page struct {
	Servers  []Server     `json:"servers"`
	Metadata PageMetadata `json:"metadata"`
	Meta     PageMeta     `json:"_meta"`
}

// PageMeta carries the publication's Info on every page, under mcporigin's key.
type PageMeta struct {
	Origin Info `json:"dev.mcporigin/origin"`
}

type PageMetadata struct {
	NextCursor string `json:"nextCursor,omitempty"`
	Count      int    `json:"count"`
}

// Dump is one part of the catalog: a run of CatalogPartServers servers, in the order of the pages.
type Dump struct {
	Info    Info            `json:"info"`
	Servers []CatalogServer `json:"servers"`
}

// NotableDump is one part of the notable list: a run of NotablePartServers servers, in the order of
// the pages.
type NotableDump struct {
	Info    Info            `json:"info"`
	Servers []NotableServer `json:"servers"`
}

// ShardFile is one by-name file: server name to its page entry.
type ShardFile struct {
	Info    Info              `json:"info"`
	Servers map[string]Server `json:"servers"`
}

// swapHook runs between moving the previous publication aside and moving the new one in. Tests
// use it to fail there.
var swapHook = func() error { return nil }

// urlKeyCases are the cases both normalisers are tested with, published as they are so that a client
// that normalises URLs itself can test against them.
//
//go:embed testdata/urlkeys.json
var urlKeyCases []byte

// Write builds the published directory in a temporary sibling of dir and swaps it into place.
// A failed run leaves the previous publication as it was. The swap is two renames: dir to
// ".<name>.old", then the new directory to dir. Should the process die between them, dir is
// missing and ".<name>.old" holds the previous publication; the next Write (or Recover) moves it
// back before doing anything else. extra maps further paths inside dir (such as the schema) to
// their content.
func Write(dir string, servers []Server, info Info, pageSize int, extra map[string][]byte) error {
	return WriteWith(dir, servers, info, pageSize, extra, nil)
}

// WriteWith is Write that also publishes a shortlist, when sl is not nil. Its info is set here,
// as every other file's.
func WriteWith(dir string, servers []Server, info Info, pageSize int, extra map[string][]byte, sl *Shortlist) error {
	if pageSize < 1 {
		return fmt.Errorf("page size %d", pageSize)
	}
	dir = filepath.Clean(dir)
	if err := Recover(dir); err != nil {
		return err
	}
	parent, base := filepath.Dir(dir), filepath.Base(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	// Temporary directories of runs that died are named after dir and removed here.
	stale, _ := filepath.Glob(filepath.Join(parent, "."+base+".publish-*"))
	for _, s := range stale {
		os.RemoveAll(s)
	}
	tmp, err := os.MkdirTemp(parent, "."+base+".publish-*")
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	w := &writer{root: tmp}
	if err := w.feed(servers, info, pageSize, extra, sl); err != nil {
		return err
	}

	old := oldPath(dir)
	moved := false
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, old); err != nil {
			return err
		}
		moved = true
	}
	if err := swapHook(); err != nil {
		if moved {
			os.Rename(old, dir)
		}
		return err
	}
	if err := os.Rename(tmp, dir); err != nil {
		if moved {
			os.Rename(old, dir)
		}
		return err
	}
	ok = true
	if moved {
		return os.RemoveAll(old)
	}
	return nil
}

func oldPath(dir string) string {
	return filepath.Join(filepath.Dir(dir), "."+filepath.Base(dir)+".old")
}

// Recover finishes a swap that was interrupted: with dir missing, the previous publication is
// moved back from ".<name>.old"; with both present, the swap had completed and the old one goes.
func Recover(dir string) error {
	dir = filepath.Clean(dir)
	old := oldPath(dir)
	if _, err := os.Stat(old); err != nil {
		return nil
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return os.Rename(old, dir)
	} else if err != nil {
		return err
	}
	return os.RemoveAll(old)
}

type writer struct {
	root  string
	files int
}

func (w *writer) feed(servers []Server, info Info, pageSize int, extra map[string][]byte, sl *Shortlist) error {
	info.Servers, info.Remotes = len(servers), 0
	for _, s := range servers {
		info.Remotes += len(s.Meta.Origin.Remotes)
	}
	info.PageSize = pageSize
	info.Pages = (len(servers) + pageSize - 1) / pageSize
	if info.Pages == 0 {
		info.Pages = 1 // an empty feed still has a first page
	}

	for n := 0; n < info.Pages; n++ {
		lo, hi := n*pageSize, min((n+1)*pageSize, len(servers))
		p := Page{Servers: servers[lo:hi], Metadata: PageMetadata{Count: hi - lo}, Meta: PageMeta{Origin: info}}
		if p.Servers == nil {
			p.Servers = []Server{}
		}
		if n+1 < info.Pages {
			p.Metadata.NextCursor = strconv.Itoa(n + 1)
		}
		if _, err := w.json(PagePath(n), p); err != nil {
			return err
		}
	}

	shards := map[string]map[string]Server{}
	for _, s := range servers {
		k := Shard(s.Server.Name)
		if shards[k] == nil {
			shards[k] = map[string]Server{}
		}
		shards[k][s.Server.Name] = s
	}
	for i := range 256 {
		k := fmt.Sprintf("%02x", i)
		m := shards[k]
		if m == nil {
			m = map[string]Server{}
		}
		if _, err := w.json(filepath.Join(ByNameDir, k+".json"), ShardFile{Info: info, Servers: m}); err != nil {
			return err
		}
	}

	if err := w.urlIndex(servers, info); err != nil {
		return err
	}

	parts := []CatalogPart{}
	for lo := 0; lo == 0 || lo < len(servers); lo += CatalogPartServers {
		hi := min(lo+CatalogPartServers, len(servers))
		d := Dump{Info: info, Servers: make([]CatalogServer, hi-lo)}
		for i, s := range servers[lo:hi] {
			d.Servers[i] = Catalog(s)
		}
		rel := path.Join(CatalogDir, strconv.Itoa(len(parts))+".json")
		n, err := w.json(rel, d)
		if err != nil {
			return err
		}
		parts = append(parts, CatalogPart{Path: "/" + rel, Servers: hi - lo, Bytes: n})
	}

	notable := []NotableServer{}
	omitted := 0
	for _, s := range servers {
		n, ok, o := Notable(s)
		if ok {
			notable = append(notable, n)
		}
		omitted += o
	}
	notableParts := []NotablePart{}
	for lo := 0; lo == 0 || lo < len(notable); lo += NotablePartServers {
		hi := min(lo+NotablePartServers, len(notable))
		nd := NotableDump{Info: info, Servers: notable[lo:hi]}
		nd.Info.DeletedOmitted = &omitted
		remotes := 0
		for _, s := range nd.Servers {
			remotes += len(s.Remotes)
		}
		rel := path.Join(NotableDir, strconv.Itoa(len(notableParts))+".json")
		n, err := w.json(rel, nd)
		if err != nil {
			return err
		}
		notableParts = append(notableParts, NotablePart{Path: "/" + rel, Servers: hi - lo, Remotes: remotes, Bytes: n})
	}
	if sl != nil {
		out := *sl
		out.Info = info
		if out.Servers == nil {
			out.Servers = []ShortlistItem{}
		}
		n, err := w.json(ShortlistFile, out)
		if err != nil {
			return err
		}
		remotes := 0
		for _, s := range out.Servers {
			remotes += len(s.Remotes)
		}
		info.Shortlist = &ShortlistInfo{Path: "/" + ShortlistFile, Servers: len(out.Servers), Remotes: remotes, Bytes: n}
	}
	// Only origin.json lists the parts: a part or a page carries the publication's generatedAt, which
	// is what ties it to them.
	info.Catalog, info.NotableParts = parts, notableParts
	if _, err := w.json(InfoFile, info); err != nil {
		return err
	}
	if err := w.bytes(URLKeysFile, urlKeyCases); err != nil {
		return err
	}
	for rel, b := range extra {
		if err := w.bytes(rel, b); err != nil {
			return err
		}
	}
	return nil
}

// urlIndex writes the by-url shards: every judged remote of every server, by the shard of its
// host, so a lookup by URL reads one small file and then the by-name shards of what it found.
func (w *writer) urlIndex(servers []Server, info Info) error {
	shards := map[string]map[string][]URLRef{}
	for _, s := range servers {
		for _, r := range s.Meta.Origin.Remotes {
			host, key, ok := NormalizeURL(r.URL)
			if !ok {
				continue
			}
			k := URLShard(host)
			if shards[k] == nil {
				shards[k] = map[string][]URLRef{}
			}
			shards[k][key] = append(shards[k][key], URLRef{Name: s.Server.Name, Index: r.Index})
		}
	}
	for i := range 256 {
		k := fmt.Sprintf("%02x", i)
		m := shards[k]
		if m == nil {
			m = map[string][]URLRef{}
		}
		for _, refs := range m {
			slices.SortFunc(refs, func(a, b URLRef) int {
				return cmp.Or(strings.Compare(a.Name, b.Name), a.Index-b.Index)
			})
		}
		if _, err := w.json(filepath.Join(ByURLDir, k+".json"), URLShardFile{Info: info, URLs: m}); err != nil {
			return err
		}
	}
	return nil
}

// json writes v and returns its size.
func (w *writer) json(rel string, v any) (int, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// "&", "<" and ">" in URLs and descriptions stay readable; the feed is never embedded in HTML.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return 0, err
	}
	return buf.Len(), w.bytes(rel, buf.Bytes())
}

func (w *writer) bytes(rel string, b []byte) error {
	if len(b) > MaxFileBytes {
		return fmt.Errorf("%w: %s is %d bytes, over %d", ErrLimit, rel, len(b), MaxFileBytes)
	}
	if w.files++; w.files > MaxFiles {
		return fmt.Errorf("%w: more than %d files", ErrLimit, MaxFiles)
	}
	p := filepath.Join(w.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
