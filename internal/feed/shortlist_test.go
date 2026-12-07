package feed

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/k-k1/mcporigin/internal/prominence"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

var shortlistNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// shortlistFixture has one server for each rule of SPEC.md, Shortlist. Those whose name ends in
// "-in" are listed; every other one is left out for the reason its name gives.
func shortlistFixture() ([]registry.Entry, map[string]*reading.Reading, *prominence.List) {
	rs := map[string]*reading.Reading{}
	var es []registry.Entry
	recent := "2026-12-05T00:00:00Z"
	add := func(name, status, url string, rd *reading.Reading) {
		es = append(es, registry.Entry{Name: name, Version: "1.0.0", Title: name, Status: status,
			Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}})
		if rd != nil {
			rd.URL = url
			rs[url] = rd
		}
	}
	oauth := func(issuer string, s256 bool) *reading.Reading {
		return &reading.Reading{At: recent, Status: 401, Challenge: true, PRMURL: "x",
			AuthorizationServers: []string{issuer}, Issuer: issuer, S256: s256}
	}
	// An overlay organisation's server, wherever its domain ranks.
	add("com.notion/mcp", "active", "https://mcp.notion.com/mcp", oauth("https://mcp.notion.com", true))
	// Ranked domains: 2xx without OAuth, and 401 with OAuth and S256.
	add("com.second/second-in", "active", "https://mcp.second.com/mcp", &reading.Reading{At: recent, Status: 200})
	add("com.fifth/fifth-in", "active", "https://api.fifth.com/mcp", oauth("https://auth.fifth.com", true))
	add("com.fifth.mcp/more-in", "active", "https://mcp.fifth.com/mcp", &reading.Reading{At: recent, Status: 204})
	// Left out.
	add("com.unranked/unranked", "active", "https://mcp.unranked.com/mcp", &reading.Reading{At: recent, Status: 200})
	// A tenant of a ranked shared platform is first-party relative to its own registrable domain,
	// alice.chatgpt.site, which is not ranked; a name on an IP wildcard platform is a warning.
	add("site.chatgpt.alice.app/platform", "active", "https://app.alice.chatgpt.site/mcp", &reading.Reading{At: recent, Status: 200})
	add("io.sslip.1-2-3-4/ipname", "active", "https://1-2-3-4.sslip.io/mcp", &reading.Reading{At: recent, Status: 200})
	add("com.stale/stale", "active", "https://mcp.stale.com/mcp", &reading.Reading{At: "2026-11-01T00:00:00Z", Status: 200})
	add("com.nos256/nos256", "active", "https://mcp.nos256.com/mcp", oauth("https://auth.nos256.com", false))
	add("com.deprecated/deprecated", "deprecated", "https://mcp.deprecated.com/mcp", &reading.Reading{At: recent, Status: 200})
	add("com.unread/unread", "active", "https://mcp.unread.com/mcp", nil)
	add("com.refused/refused", "active", "https://mcp.refused.com/mcp", &reading.Reading{At: recent, Status: 404})
	add("com.other/thirdparty", "active", "https://mcp.elsewhere.com/mcp", &reading.Reading{At: recent, Status: 200})
	l := &prominence.List{Source: prominence.Source, ID: "TEST1", Date: "2026-12-06", URL: "https://tranco-list.eu/list/TEST1/1000000", Top: 100,
		Ranks: map[string]int{"second.com": 2, "fifth.com": 5, "chatgpt.site": 1, "sslip.io": 1, "stale.com": 3, "nos256.com": 4,
			"deprecated.com": 6, "unread.com": 7, "refused.com": 8, "elsewhere.com": 9, "other.com": 10, "notion.com": 50}}
	return es, rs, l
}

func TestShortlist(t *testing.T) {
	es, rs, l := shortlistFixture()
	ov := loadOverlay(t)
	sl, cands := BuildShortlist(Build(es, ov, rs), ov, l, shortlistNow)
	var names []string
	for _, s := range sl.Servers {
		names = append(names, s.Name)
	}
	// Organisations first, then by the domain's rank; equal ranks by name.
	want := []string{"com.notion/mcp", "com.second/second-in", "com.fifth.mcp/more-in", "com.fifth/fifth-in"}
	if !slices.Equal(names, want) {
		t.Fatalf("shortlist %v, want %v", names, want)
	}
	if by := sl.Servers[0].Remotes[0].ListedBy; by.Organisation != "notion" || by.Prominence != nil {
		t.Errorf("notion listed by %+v, want the organisation alone", by)
	}
	if p := sl.Servers[1].Remotes[0].ListedBy.Prominence; p == nil || *p != (ListedProminence{Source: "tranco", Domain: "second.com", Top: 100}) {
		t.Errorf("second listed by %+v", p)
	}
	if sl.Prominence != (ProminenceInfo{Source: "tranco", List: "TEST1", ListDate: "2026-12-06", URL: l.URL, Top: 100}) {
		t.Errorf("prominence %+v", sl.Prominence)
	}
	wantCands := []Candidate{{Domain: "second.com", Servers: []string{"com.second/second-in"}},
		{Domain: "fifth.com", Servers: []string{"com.fifth.mcp/more-in", "com.fifth/fifth-in"}}}
	if !slices.EqualFunc(cands, wantCands, func(a, b Candidate) bool { return a.Domain == b.Domain && slices.Equal(a.Servers, b.Servers) }) {
		t.Errorf("candidates %+v, want %+v", cands, wantCands)
	}
	// Prominence never changes a tier: the left-out servers keep theirs on the pages.
	for _, s := range Build(es, ov, rs) {
		switch s.Server.Name {
		case "com.stale/stale", "site.chatgpt.alice.app/platform":
			if tier := s.Meta.Origin.Remotes[0].Tier; tier != "first-party" {
				t.Errorf("%s is %s on its page", s.Server.Name, tier)
			}
		case "io.sslip.1-2-3-4/ipname":
			if tier := s.Meta.Origin.Remotes[0].Tier; tier != "warning" {
				t.Errorf("%s is %s on its page, want warning", s.Server.Name, tier)
			}
		}
	}
}

func TestShortlistPublished(t *testing.T) {
	es, rs, l := shortlistFixture()
	ov := loadOverlay(t)
	servers := Build(es, ov, rs)
	sl, _ := BuildShortlist(servers, ov, l, shortlistNow)
	dir := filepath.Join(t.TempDir(), "public")
	info := Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: shortlistNow.Format(time.RFC3339),
		Overlay: OverlayInfo{SHA256: strings.Repeat("ab", 32)}}
	if err := WriteWith(dir, servers, info, 5, nil, &sl); err != nil {
		t.Fatal(err)
	}
	schema := compileSchema(t)
	validateFile(t, schema("shortlist"), filepath.Join(dir, ShortlistFile))
	validateFile(t, schema("publication"), filepath.Join(dir, InfoFile))

	var pub Info
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, InfoFile))), &pub); err != nil {
		t.Fatal(err)
	}
	if pub.Shortlist == nil || pub.Shortlist.Path != "/"+ShortlistFile || pub.Shortlist.Servers != 4 || pub.Shortlist.Remotes != 4 || pub.Shortlist.Bytes < 1 {
		t.Errorf("origin.json shortlist %+v", pub.Shortlist)
	}
	var got Shortlist
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, ShortlistFile))), &got); err != nil {
		t.Fatal(err)
	}
	if got.Info.GeneratedAt != info.GeneratedAt || got.Info.Shortlist != nil || got.Info.Notable != nil || got.Info.DeletedOmitted != nil {
		t.Errorf("shortlist info %+v", got.Info)
	}

	// Only origin.json sizes the shortlist.
	const sized = `"shortlist":{"path":"/v0/shortlist.json","servers":0,"remotes":0,"bytes":1},`
	for _, c := range []struct{ rel, def string }{
		{ShortlistFile, "shortlist"},
		{NotableFile, "notable"},
		{ByNameDir + "/00.json", "shard"},
	} {
		b := readFileString(t, filepath.Join(dir, filepath.FromSlash(c.rel)))
		i := strings.Index(b, `"info":{`) + len(`"info":{`)
		b = b[:i] + sized + b[i:]
		if inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(b)); schema(c.def).Validate(inst) == nil {
			t.Errorf("%s accepts a shortlist size in its info", c.rel)
		}
	}
	// A remote listed for two reasons at once, or for none, is refused.
	b := readFileString(t, filepath.Join(dir, ShortlistFile))
	for _, bad := range []string{
		strings.Replace(b, `"listedBy":{"organisation":"notion"}`, `"listedBy":{"organisation":"notion","prominence":{"source":"tranco","domain":"notion.com","top":100}}`, 1),
		strings.Replace(b, `"listedBy":{"organisation":"notion"}`, `"listedBy":{}`, 1),
	} {
		if bad == b {
			t.Fatal("fixture no longer lists notion by its organisation")
		}
		if inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(bad)); schema("shortlist").Validate(inst) == nil {
			t.Error("shortlist accepts a listedBy with other than one reason")
		}
	}

	// Without a shortlist, nothing is written and origin.json does not mention one.
	if err := Write(dir, servers, info, 5, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readFileString(t, filepath.Join(dir, InfoFile)), `"shortlist"`) {
		t.Error("origin.json mentions a shortlist that was not published")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, ShortlistFile)); len(m) != 0 {
		t.Error("shortlist.json is still there")
	}
}
