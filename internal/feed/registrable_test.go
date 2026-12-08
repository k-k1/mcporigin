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

// rawRemotes returns the first remote of every server of the published files matching glob, by
// server name, as the JSON has it: decoding into the feed's types would not tell a null or an empty
// value from an absent key.
func rawRemotes(t *testing.T, dir, glob string) map[string]map[string]any {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, filepath.FromSlash(glob)))
	if err != nil || len(files) == 0 {
		t.Fatalf("no file matches %s: %v", glob, err)
	}
	out := map[string]map[string]any{}
	for _, f := range files {
		var doc struct {
			Servers []struct {
				Name    string           `json:"name"`
				Remotes []map[string]any `json:"remotes"`
				Server  struct {
					Name string `json:"name"`
				} `json:"server"`
				Meta struct {
					Origin struct {
						Remotes []map[string]any `json:"remotes"`
					} `json:"dev.mcporigin/origin"`
				} `json:"_meta"`
			} `json:"servers"`
		}
		if err := json.Unmarshal([]byte(readFileString(t, f)), &doc); err != nil {
			t.Fatal(err)
		}
		for _, s := range doc.Servers {
			// A page nests what the catalog and notable.json have flat.
			if s.Server.Name != "" {
				out[s.Server.Name] = s.Meta.Origin.Remotes[0]
			} else {
				out[s.Name] = s.Remotes[0]
			}
		}
	}
	return out
}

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
		// A customer's name on an organisation's domain is its own domain, never the
		// organisation's, so no list lends it the organisation's rank (#63).
		{"com.typeform.mysite/customer", "https://mysite.typeform.com/mcp", "active", judge.TierFirstParty, "mysite.typeform.com"},
		{"com.cloudflare.ai.search.abc/customer", "https://abc.search.ai.cloudflare.com/mcp", "active", judge.TierFirstParty, "abc.search.ai.cloudflare.com"},
		// D is a public suffix or a shared platform itself: it has no registrable domain.
		{"app.vercel/suffix", "https://x.vercel.app/mcp", "active", judge.TierFirstParty, ""},
		{"site.chatgpt/bare", "https://app.chatgpt.site/mcp", "active", judge.TierFirstParty, ""},
		// D is an IP address, which a host name can still be within.
		{"4.3.2.1/ip", "https://mcp.1.2.3.4/mcp", "active", judge.TierFirstParty, ""},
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

	files := map[string]map[string]map[string]any{
		"page":    rawRemotes(t, dir, "v0/servers/pages/*.json"),
		"catalog": rawRemotes(t, dir, "v0/catalog/*.json"),
		"notable": rawRemotes(t, dir, NotableFile),
	}
	for _, c := range cases {
		for file, remotes := range files {
			rem, listed := remotes[c.name]
			// notable.json has no unconfirmed remote; every other file has every server.
			if wantListed := file != "notable" || c.tier == judge.TierFirstParty; listed != wantListed {
				t.Errorf("%s in %s: listed %v, want %v", c.name, file, listed, wantListed)
			}
			if !listed {
				continue
			}
			if rem["tier"] != c.tier {
				t.Errorf("%s in %s is %v, want %s", c.name, file, rem["tier"], c.tier)
			}
			rt, hasRT := rem["relativeTo"].(map[string]any)
			if _, key := rem["relativeTo"]; key != (c.tier == judge.TierFirstParty) || key != hasRT {
				t.Errorf("%s in %s: relativeTo %v on a %s remote", c.name, file, rem["relativeTo"], c.tier)
			}
			v, present := rt["registrableDomain"]
			if present != (c.want != "") || (present && v != c.want) {
				t.Errorf("%s in %s: registrableDomain %#v (present %v), want %q", c.name, file, v, present, c.want)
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
