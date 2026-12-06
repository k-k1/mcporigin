package feed

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/registry"
)

type urlCase struct {
	Input string `json:"input"`
	Host  string `json:"host"`
	Key   string `json:"key"`
	OK    *bool  `json:"ok"`
}

func readURLCases(t *testing.T) []urlCase {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "urlkeys.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Cases []urlCase `json:"cases"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Cases
}

// NormalizeURL gives the key site/assets/urlkey.js gives, for the cases both are tested with.
func TestNormalizeURL(t *testing.T) {
	for _, c := range readURLCases(t) {
		host, key, ok := NormalizeURL(c.Input)
		if want := c.OK == nil || *c.OK; ok != want {
			t.Errorf("NormalizeURL(%q) ok = %v, want %v", c.Input, ok, want)
			continue
		}
		if ok && (host != c.Host || key != c.Key) {
			t.Errorf("NormalizeURL(%q) = %q, %q; want %q, %q", c.Input, host, key, c.Host, c.Key)
		}
		// A key is its own normal form: the website sends one, the Function normalises it again.
		if ok {
			if h2, k2, ok2 := NormalizeURL(key); !ok2 || h2 != host || k2 != key {
				t.Errorf("NormalizeURL(%q) = %q, %q, %v: not a fixed point", key, h2, k2, ok2)
			}
		}
	}
}

// A key over MaxKeyLength is not indexed, and one at the limit is.
func TestKeyLength(t *testing.T) {
	prefix := "https://example.test/"
	if _, key, ok := NormalizeURL(prefix + strings.Repeat("a", MaxKeyLength-len(prefix))); !ok || len([]rune(key)) != MaxKeyLength {
		t.Errorf("a key of exactly %d characters: ok = %v", MaxKeyLength, ok)
	}
	if _, _, ok := NormalizeURL(prefix + strings.Repeat("a", MaxKeyLength-len(prefix)+1)); ok {
		t.Error("a key over the limit is indexed")
	}
	if _, _, ok := NormalizeURL(prefix + strings.Repeat("書", 500)); ok {
		t.Error("a key of 4,500 characters (escaped) is indexed")
	}
}

// The by-url index holds every judged remote under its normalised, redacted URL, and nothing
// that redaction removed.
func TestURLIndex(t *testing.T) {
	dir := publish(t, 12, 5)
	files, _ := filepath.Glob(filepath.Join(dir, ByURLDir, "*.json"))
	if len(files) != 256 {
		t.Fatalf("%d by-url shards, want 256", len(files))
	}
	refs := map[string][]URLRef{}
	for _, f := range files {
		var sf URLShardFile
		if err := json.Unmarshal([]byte(readFileString(t, f)), &sf); err != nil {
			t.Fatal(err)
		}
		shard := filepath.Base(f)
		shard = shard[:len(shard)-len(".json")]
		for key, rs := range sf.URLs {
			host, k, ok := NormalizeURL(key)
			if !ok || k != key || URLShard(host) != shard {
				t.Errorf("%q is in shard %s but normalises to %q (host %q)", key, shard, k, host)
			}
			if _, dup := refs[key]; dup {
				t.Errorf("%q is in two shards", key)
			}
			refs[key] = rs
		}
	}
	// The sse remote of com.notion/mcp is not judged and not indexed; the other two keep the
	// index they have in the Registry's remotes[].
	if got, want := refs["https://mcp.notion.com/mcp"], []URLRef{{"com.notion/mcp", 1}}; !slices.Equal(got, want) {
		t.Errorf("https://mcp.notion.com/mcp -> %v, want %v", got, want)
	}
	if got, want := refs["https://mcp.notion.com/v2/mcp"], []URLRef{{"com.notion/mcp", 2}}; !slices.Equal(got, want) {
		t.Errorf("https://mcp.notion.com/v2/mcp -> %v, want %v", got, want)
	}
	if _, ok := refs["https://mcp.notion.com/sse"]; ok {
		t.Error("an sse remote is indexed")
	}
	// A URL that carried a token is indexed in its redacted form.
	if _, ok := refs["https://mcp.leaky.com/mcp?token=…&…"]; !ok {
		t.Errorf("no redacted key for the leaky remote; keys: %v", keys(refs))
	}
	// Every judged remote with a URL that has a key is in the index once; one without ("…", a
	// scheme-relative URL) is not.
	want := 0
	for c := "0"; c != ""; {
		p := readPage(t, dir, c)
		for _, s := range p.Servers {
			for _, r := range s.Meta.Origin.Remotes {
				if _, _, ok := NormalizeURL(r.URL); ok {
					want++
				}
			}
		}
		c = p.Metadata.NextCursor
	}
	got := 0
	for _, rs := range refs {
		got += len(rs)
	}
	if got != want || want == 0 {
		t.Errorf("the index holds %d remotes, the pages %d with a URL", got, want)
	}
}

func keys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Duplicates of one URL are listed by name, so the Function's answer is the same on every run.
func TestURLIndexOrder(t *testing.T) {
	host, key, _ := NormalizeURL("https://shared.example/mcp")
	w := &writer{root: t.TempDir()}
	mk := func(name string, index int) Server {
		return Server{Server: ServerJSON{Name: name}, Meta: ServerMeta{Origin: Origin{Remotes: []RemoteOrigin{{Index: index, URL: "https://shared.example/mcp"}}}}}
	}
	if err := w.urlIndex([]Server{mk("com.b/x", 0), mk("com.a/x", 3), mk("com.a/x", 1)}, Info{}); err != nil {
		t.Fatal(err)
	}
	var sf URLShardFile
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(w.root, ByURLDir, URLShard(host)+".json"))), &sf); err != nil {
		t.Fatal(err)
	}
	if want := []URLRef{{"com.a/x", 1}, {"com.a/x", 3}, {"com.b/x", 0}}; !slices.Equal(sf.URLs[key], want) {
		t.Errorf("%v, want %v", sf.URLs[key], want)
	}
}

// Keys of URLs with characters a schema pattern or a re-normalisation could trip on (a space, a
// backslash, a semicolon, a control character, non-ASCII) are published, are valid by the
// schema, and read back as the same key.
func TestURLIndexUnusualKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	urls := []string{
		"https://h.example/a b/c", "https://h.example/a\\b", "https://h.example/a%20", "https://h.example/a%09b",
		"https://h.example/m?a%3Bb=v", "https://h.example/ü?ü=1", "https://h.example/s/…/mcp",
	}
	var servers []Server
	for i, u := range urls {
		servers = append(servers, Server{
			Server: ServerJSON{Name: fmt.Sprintf("com.u%d/x", i), Version: "1", Remotes: []RemoteJSON{{Type: "streamable-http", URL: u}}},
			Meta:   ServerMeta{Origin: Origin{Remotes: []RemoteOrigin{{Index: 0, URL: u}}}},
		})
	}
	if err := Write(dir, servers, Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z", Overlay: OverlayInfo{SHA256: strings.Repeat("ab", 32)}}, 10, nil); err != nil {
		t.Fatal(err)
	}
	schema := compileSchema(t)
	files, _ := filepath.Glob(filepath.Join(dir, ByURLDir, "*.json"))
	n := 0
	for _, f := range files {
		validateFile(t, schema("byUrlShard"), f)
		var sf URLShardFile
		if err := json.Unmarshal([]byte(readFileString(t, f)), &sf); err != nil {
			t.Fatal(err)
		}
		for key := range sf.URLs {
			n++
			if _, k, ok := NormalizeURL(key); !ok || k != key {
				t.Errorf("key %q reads back as %q (%v)", key, k, ok)
			}
		}
	}
	if n != len(urls) {
		t.Errorf("%d keys, want %d", n, len(urls))
	}
}

// A ";" belongs to the value it is in (as URLSearchParams reads a query), so no part of a value
// is published as a key: not in the redacted URL, not in the by-url index, not anywhere else.
func TestSemicolonValueNotPublished(t *testing.T) {
	const raw = "https://remote.test/mcp?token=head;DEMO_SECRET_PART=end"
	if got := RedactURL(raw); strings.Contains(got, "DEMO_SECRET_PART") {
		t.Errorf("RedactURL = %q", got)
	}
	dir := filepath.Join(t.TempDir(), "public")
	es := []registry.Entry{{Name: "com.semi/x", Version: "1", Status: "active", Remotes: []registry.Remote{{Type: "streamable-http", URL: raw}}}}
	info := Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z", Overlay: OverlayInfo{SHA256: strings.Repeat("ab", 32)}}
	if err := Write(dir, Build(es, loadOverlay(t), nil), info, 10, nil); err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(readFileString(t, p), "DEMO_SECRET_PART") {
			t.Errorf("%s holds a fragment of the value", p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	host, key, _ := NormalizeURL(raw)
	if !strings.Contains(readFileString(t, filepath.Join(dir, ByURLDir, URLShard(host)+".json")), `"`+key+`"`) || key != "https://remote.test/mcp?token=…" {
		t.Errorf("key = %q", key)
	}
}
