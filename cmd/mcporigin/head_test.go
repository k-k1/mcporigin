package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/judge"
)

func headServerOf(name, status string, remotes ...feed.RemoteOrigin) feed.Server {
	return feed.Server{
		Server: feed.ServerJSON{Name: name, Description: "  words\n of the publisher  ", Remotes: []feed.RemoteJSON{}},
		Meta:   feed.ServerMeta{Official: feed.Official{Status: status}, Origin: feed.Origin{Name: name, Remotes: remotes}},
	}
}

func TestHeadShardsAndSitemapFollowTheShortlist(t *testing.T) {
	org := feed.RemoteOrigin{Tier: judge.TierFirstParty, RelativeTo: &feed.RelativeTo{Organisation: "acme", Name: "Acme"}}
	domain := feed.RemoteOrigin{Tier: judge.TierFirstParty, RelativeTo: &feed.RelativeTo{Domain: "b.example"}}
	warning := feed.RemoteOrigin{Tier: judge.TierWarning}
	servers := []feed.Server{
		headServerOf("com.acme/mcp", "active", org, org, warning),
		headServerOf("com.acme/old", "deprecated", org),
		headServerOf("example.b/mcp", "active", domain),
	}
	for _, c := range []struct {
		list *feed.Shortlist
		want []string
	}{
		{&feed.Shortlist{Servers: []feed.ShortlistItem{{Name: "example.b/mcp"}}}, []string{"example.b/mcp"}},
		{&feed.Shortlist{Servers: []feed.ShortlistItem{}}, nil},
		// No shortlist published: the active servers first-party relative to an organisation.
		{nil, []string{"com.acme/mcp"}},
	} {
		dir, site, _ := sources(t)
		pub := filepath.Join(dir, "feed")
		info := feed.Info{GeneratedAt: "2026-12-06T00:00:00Z"}
		if err := feed.WriteWith(pub, servers, info, 10, nil, c.list); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "dist")
		if _, err := assemble(out, site, pub); err != nil {
			t.Fatal(err)
		}
		heads := map[string]headServer{}
		files, err := os.ReadDir(filepath.Join(out, headDir))
		if err != nil || len(files) != headShards {
			t.Fatalf("%d head shards (%v), want %d", len(files), err, headShards)
		}
		var indexed []string
		for _, s := range servers {
			var shard struct {
				Servers map[string]headServer `json:"servers"`
			}
			if err := readJSON(filepath.Join(out, headDir, headShardOf(s.Server.Name)+".json"), &shard); err != nil {
				t.Fatal(err)
			}
			h, ok := shard.Servers[s.Server.Name]
			if !ok {
				t.Fatalf("%s is not in its shard", s.Server.Name)
			}
			heads[s.Server.Name] = h
			if h.Index {
				indexed = append(indexed, s.Server.Name)
			}
		}
		slices.Sort(indexed)
		if !slices.Equal(indexed, c.want) {
			t.Errorf("indexed %v, want %v", indexed, c.want)
		}
		mixed := heads["com.acme/mcp"]
		if mixed.Description != "" || len(mixed.Remotes) != 2 || mixed.Remotes[0].Count != 2 || mixed.Remotes[0].RelativeTo != "Acme" {
			t.Errorf("mixed tiers: %+v", mixed)
		}
		if d := heads["example.b/mcp"].Description; d != "words of the publisher" {
			t.Errorf("all first-party: description %q", d)
		}
		sm, err := os.ReadFile(filepath.Join(out, SitemapFile))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := strings.Count(string(sm), "<url>"), 2*(len(sitemapPages)+len(c.want)); got != want {
			t.Errorf("sitemap has %d URLs, want %d", got, want)
		}
		for _, name := range c.want {
			p := serverPath(name)
			for _, want := range []string{
				"<loc>https://mcporigin.dev" + p + "</loc>", "<loc>https://mcporigin.dev/ja" + p + "</loc>",
				`hreflang="x-default" href="https://mcporigin.dev` + p + `"`,
			} {
				if !strings.Contains(string(sm), want) {
					t.Errorf("sitemap lacks %s", want)
				}
			}
		}
	}
}

func TestHeadShardsKeepWithinTheHostsFiles(t *testing.T) {
	dir, site, _ := sources(t)
	pub := filepath.Join(dir, "feed")
	if err := feed.Write(pub, nil, feed.Info{GeneratedAt: "2026-12-06T00:00:00Z"}, 10, nil); err != nil {
		t.Fatal(err)
	}
	limit := feed.MaxFiles
	feed.MaxFiles = headShards
	defer func() { feed.MaxFiles = limit }()
	if _, err := assemble(filepath.Join(dir, "dist"), site, pub); err == nil || !strings.Contains(err.Error(), fmt.Sprint(headShards)) {
		t.Errorf("err = %v, want the file limit", err)
	}
}

func TestEncodeURIComponentIsJavaScripts(t *testing.T) {
	got := encodeURIComponent("com.a/b_-.!~*'() &=#?+é")
	if want := "com.a%2Fb_-.!~*'()%20%26%3D%23%3F%2B%C3%A9"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
