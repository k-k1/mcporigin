package feed

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// relativeTo.registrableDomain is on every remote that is first-party relative to a domain that has
// a registrable domain, in every file that carries relativeTo, and on no other (SPEC.md, A remote).
func TestRegistrableDomain(t *testing.T) {
	cases := []struct {
		name, url, status string
		tier, want        string
	}{
		{"com.vendor.mcp/sub", "https://mcp.vendor.com/mcp", "active", judge.TierFirstParty, "vendor.com"},
		{"jp.co.vendor.api/psl", "https://api.vendor.co.jp/mcp", "active", judge.TierFirstParty, "vendor.co.jp"},
		// A tenant of a public suffix and of an overlay shared platform is its own domain.
		{"app.vercel.alice/tenant", "https://alice.vercel.app/mcp", "active", judge.TierFirstParty, "alice.vercel.app"},
		{"site.chatgpt.alice.app/platform", "https://app.alice.chatgpt.site/mcp", "active", judge.TierFirstParty, "alice.chatgpt.site"},
		// D is a public suffix or a shared platform itself: it has no registrable domain.
		{"app.vercel/suffix", "https://x.vercel.app/mcp", "active", judge.TierFirstParty, ""},
		{"site.chatgpt/bare", "https://app.chatgpt.site/mcp", "active", judge.TierFirstParty, ""},
		// Relative to an organisation: the organisation, not a domain.
		{"com.notion/mcp", "https://mcp.notion.com/mcp", "active", judge.TierFirstParty, ""},
		// Not first-party: the host's domain is never lent.
		{"com.other/thirdparty", "https://mcp.elsewhere.com/mcp", "active", judge.TierUnconfirmed, ""},
		{"com.old/deprecated", "https://mcp.old.com/mcp", "deprecated", judge.TierUnconfirmed, ""},
	}
	var es []registry.Entry
	rs := map[string]*reading.Reading{}
	for _, c := range cases {
		es = append(es, registry.Entry{Name: c.name, Version: "1.0.0", Status: c.status,
			Remotes: []registry.Remote{{Type: "streamable-http", URL: c.url}}})
		rs[c.url] = &reading.Reading{URL: c.url, At: "2026-12-06T00:00:00Z", Status: 200}
	}
	servers := Build(es, loadOverlay(t), rs)
	dir := filepath.Join(t.TempDir(), "public")
	info := Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z",
		Overlay: OverlayInfo{SHA256: strings.Repeat("ab", 32)}}
	if err := Write(dir, servers, info, 100, nil); err != nil {
		t.Fatal(err)
	}
	schema := compileSchema(t)
	validateFile(t, schema("page"), filepath.Join(dir, "v0", "servers", "pages", "0.json"))
	validateFile(t, schema("notable"), filepath.Join(dir, NotableFile))

	_, parts := readCatalog(t, dir)
	catalog := map[string]CatalogRemote{}
	for _, p := range parts {
		for _, s := range p.Servers {
			catalog[s.Name] = s.Remotes[0]
		}
	}
	notable := map[string]*RelativeTo{}
	for _, s := range readNotable(t, dir).Servers {
		notable[s.Name] = s.Remotes[0].RelativeTo
	}
	for _, c := range cases {
		page := pageServer(t, dir, c.name).Meta.Origin.Remotes[0]
		if page.Tier != c.tier {
			t.Errorf("%s is %s, want %s", c.name, page.Tier, c.tier)
		}
		got := map[string]*RelativeTo{"page": page.RelativeTo, "catalog": catalog[c.name].RelativeTo}
		if c.tier == judge.TierFirstParty {
			got["notable"] = notable[c.name]
		}
		for file, rt := range got {
			if c.tier != judge.TierFirstParty {
				if rt != nil {
					t.Errorf("%s in %s: relativeTo %+v on a %s remote", c.name, file, rt, c.tier)
				}
				continue
			}
			if rt == nil {
				t.Errorf("%s in %s: no relativeTo", c.name, file)
				continue
			}
			// Marshalled, so that an empty value is told apart from an absent field.
			b, err := json.Marshal(rt)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]string
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			v, present := m["registrableDomain"]
			if v != c.want || present != (c.want != "") {
				t.Errorf("%s in %s: registrableDomain %q (present %v), want %q", c.name, file, v, present, c.want)
			}
		}
	}
}

// The schema allows registrableDomain beside domain only.
func TestSchemaRegistrableDomain(t *testing.T) {
	s := compileSchema(t)("relativeTo")
	for doc, ok := range map[string]bool{
		`{"domain":"mcp.vendor.com","registrableDomain":"vendor.com"}`:      true,
		`{"domain":"vercel.app"}`:                                           true,
		`{"organisation":"notion","name":"Notion"}`:                         true,
		`{"organisation":"notion","name":"Notion","registrableDomain":"x"}`: false,
		`{"registrableDomain":"vendor.com"}`:                                false,
	} {
		var v any
		if err := json.Unmarshal([]byte(doc), &v); err != nil {
			t.Fatal(err)
		}
		if err := s.Validate(v); (err == nil) != ok {
			t.Errorf("%s: valid %v, want %v (%v)", doc, err == nil, ok, err)
		}
	}
}
