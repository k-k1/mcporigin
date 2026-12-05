package feed

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Layout of the published directory (SPEC.md, Feed).
const (
	PagesDir = "v0/servers/pages" // <n>.json; page 0 is the first, nextCursor names the next
	APIFile  = "api.json"
	InfoFile = "v0/origin.json"
)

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

// Dump is api.json: the whole set in one file.
type Dump struct {
	Info    Info            `json:"info"`
	Servers []CatalogServer `json:"servers"`
}

// Write builds the published directory in a temporary sibling of dir and renames it into place,
// so that a failed run never leaves a half-written feed. extra maps further paths inside dir
// (such as the schema) to their content.
func Write(dir string, servers []Server, info Info, pageSize int, extra map[string][]byte) error {
	if pageSize < 1 {
		return fmt.Errorf("page size %d", pageSize)
	}
	parent := filepath.Dir(filepath.Clean(dir))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".publish-*")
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
		if err := writeFile(tmp, filepath.Join(PagesDir, strconv.Itoa(n)+".json"), p); err != nil {
			return err
		}
	}

	d := Dump{Info: info, Servers: make([]CatalogServer, len(servers))}
	for i, s := range servers {
		d.Servers[i] = Catalog(s)
	}
	if err := writeFile(tmp, APIFile, d); err != nil {
		return err
	}
	if err := writeFile(tmp, InfoFile, info); err != nil {
		return err
	}
	for rel, b := range extra {
		if err := writeBytes(tmp, rel, b); err != nil {
			return err
		}
	}

	// Swap: move the old directory aside, the new one in, then drop the old one.
	old := ""
	if _, err := os.Stat(dir); err == nil {
		old = tmp + ".old"
		if err := os.Rename(dir, old); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		if old != "" {
			os.Rename(old, dir)
		}
		return err
	}
	ok = true
	if old != "" {
		return os.RemoveAll(old)
	}
	return nil
}

func writeFile(root, rel string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	// "&", "<" and ">" in URLs and descriptions stay readable; the feed is never embedded in HTML.
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	return writeBytes(root, rel, buf.Bytes())
}

func writeBytes(root, rel string, b []byte) error {
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}
