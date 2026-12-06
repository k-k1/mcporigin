package feed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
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
