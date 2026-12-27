package feed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

const secret = "secretvalue"

// pathValue is a credential-shaped value (built at run time) that is not a query value, so only
// the path rule keeps it out of the feed (SPEC.md, Redaction).
var pathValue = "Q7wE9rT2yU4iO6pA" + "8sD0fG1hJ3kL5zX7cV9bN2mQ"

func loadOverlay(t *testing.T) *overlay.Overlay {
	t.Helper()
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

// fixture returns n ordinary entries plus the special ones the tests look for.
func fixture(n int) ([]registry.Entry, map[string]*reading.Reading) {
	rs := map[string]*reading.Reading{}
	var es []registry.Entry
	for i := range n {
		status := []string{"active", "active", "deprecated", "deleted"}[i%4]
		u := fmt.Sprintf("https://mcp.example%03d.com/mcp", i)
		es = append(es, registry.Entry{
			Name: fmt.Sprintf("com.example%03d/x", i), Version: "1.0.0", Status: status,
			Description: "A server & <its> description", UpdatedAt: "2026-12-01T00:00:00Z",
			Remotes: []registry.Remote{{Type: "streamable-http", URL: u}},
		})
		if i%3 == 0 {
			rs[u] = &reading.Reading{URL: u, At: "2026-12-05T00:00:00Z", Status: 200}
		}
	}
	// Remote index identity: an sse remote first, then two streamable ones.
	es = append(es, registry.Entry{
		Name: "com.notion/mcp", Version: "2.0.0", Title: "Notion", Status: "active",
		Remotes: []registry.Remote{
			{Type: "sse", URL: "https://mcp.notion.com/sse"},
			{Type: "streamable-http", URL: "https://mcp.notion.com/mcp"},
			{Type: "streamable-http", URL: "https://mcp.notion.com/v2/mcp"},
		},
	})
	rs["https://mcp.notion.com/mcp"] = &reading.Reading{
		URL: "https://mcp.notion.com/mcp", At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
		AuthorizationServers: []string{"https://mcp.notion.com"}, Issuer: "https://mcp.notion.com", S256: true, DCR: true,
	}
	// Secrets wherever a URL or an error can carry one.
	tok := "https://u:" + secret + "@mcp.leaky.com/mcp?token=" + secret + "&" + secret + "#" + secret
	es = append(es, registry.Entry{
		Name: "com.leaky/mcp", Version: "1.0.0", Status: "active",
		Title: "Leaky https://u:" + secret + "@h/x?token=" + secret + "#a=" + secret + " https://a.example/path,https://u:" + secret + "@b.example/mcp See https://u:" + secret + "@mcp.leaky.com/mcp?token=" + secret + "#" + secret,
		// Text is redacted for URLs that carry a credential (scheme, userinfo, key=value query or
		// fragment); a bare fragment like "foo#x" is ordinary text (SPEC.md, Redaction).
		Description: "G https://u:" + secret + "@h/x?token=" + secret + "#a=" + secret + " https://a.example/path,u:" + secret + "@b.example/mcp Q https://h.example/mcp?token=abc//" + secret + " R https://h.example/mcp?t=x,https://" + secret + ".example/ S https://h.example/m#a//" + secret + " Use (//u:" + secret + "@mcp.leaky.com/mcp?token=" + secret + ") or mcp.leaky.com/mcp?token=" + secret + " or u:" + secret + "@mcp.leaky.com, \"url\":\"https://mcp.leaky.com/?k=" + secret + "\"",
		WebsiteURL:  "https://leaky.com/?key=" + secret,
		Remotes:     []registry.Remote{{Type: "streamable-http", URL: tok}, {Type: "streamable-http", URL: tok + "2"}},
	})
	es = append(es, registry.Entry{
		Name: "com.leaky2/mcp", Version: "1.0.0", Status: "active", Title: "Leaky two",
		WebsiteURL: "//user:" + secret + "@leaky2.com/x?token=" + secret,
		Remotes: []registry.Remote{
			{Type: "streamable-http", URL: "//user:" + secret + "@mcp.leaky2.com/mcp?token=" + secret},
			{Type: "streamable-http", URL: "https:\\\\user:" + secret + "@mcp.leaky2.com/mcp"},
		},
	})
	rs[tok] = &reading.Reading{
		URL: tok, At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
		PRMURL: "https://mcp.leaky.com/.well-known/oauth-protected-resource?x=" + secret, Resource: tok,
		AuthorizationServers: []string{"https://auth.other.com/?token=" + secret},
		Issuer:               "https://auth.other.com/?token=" + secret,
		Error:                "as https://auth.other.com/?token=" + secret + ": issuer is not an https URL without query or fragment",
	}
	rs[tok+"2"] = &reading.Reading{
		URL: tok + "2", At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
		AuthorizationServers: []string{"https://auth.other.com/" + secret},
		Error:                "prm: https://mcp.leaky.com/.well-known/oauth-protected-resource?t=" + secret + ": invalid character '" + secret + "'",
	}
	// A credential in a path: the remote's, the website's, the issuer's (which reaches auth, the R
	// fact and its detail), and in text, percent-encoded.
	pathURL := "https://mcp.pathleak.com/s/" + pathValue + "/mcp"
	es = append(es, registry.Entry{
		Name: "com.pathleak/mcp", Version: "1.0.0", Status: "active",
		Title:       "Path leak mcp.pathleak.com/s/" + pathValue,
		Description: "Key " + pathValue[:4] + "%" + fmt.Sprintf("%02X", pathValue[4]) + pathValue[5:] + " and //" + pathValue + "@mcp.pathleak.com",
		WebsiteURL:  "https://pathleak.com/" + pathValue,
		Remotes:     []registry.Remote{{Type: "streamable-http", URL: pathURL}},
	})
	rs[pathURL] = &reading.Reading{
		URL: pathURL, At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
		AuthorizationServers: []string{"https://auth.pathleak.com/" + pathValue},
		Issuer:               "https://auth.pathleak.com/" + pathValue, S256: true,
	}
	// An entry with no streamable-http remote is not in the feed.
	es = append(es, registry.Entry{Name: "com.sseonly/x", Version: "1", Status: "active",
		Remotes: []registry.Remote{{Type: "sse", URL: "https://sseonly.com/sse"}}})
	slices.SortFunc(es, func(a, b registry.Entry) int { return strings.Compare(a.Name, b.Name) })
	return es, rs
}

func publish(t *testing.T, n, pageSize int) string {
	t.Helper()
	es, rs := fixture(n)
	schema, err := os.ReadFile(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "public")
	info := Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z",
		Overlay: OverlayInfo{SHA256: strings.Repeat("ab", 32), Commit: strings.Repeat("c", 40)},
		License: DataLicense, Source: DataSource}
	if err := Write(dir, Build(es, loadOverlay(t), rs), info, pageSize, map[string][]byte{"schema/feed.schema.json": schema}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readPage(t *testing.T, dir, cursor string) Page {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, PagesDir, cursor+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var p Page
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestNoSecretPublished greps every published byte for a secret put in query values, userinfo,
// fragments, issuers, PRM URLs and reading errors.
func TestNoSecretPublished(t *testing.T) {
	dir := publish(t, 10, 4)
	files := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, sec := range []string{secret, pathValue, pathValue[5:]} {
			if i := bytes.Index(b, []byte(sec)); i >= 0 {
				t.Errorf("%s contains a secret: …%s…", p, b[max(0, i-80):min(len(b), i+40)])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 4 {
		t.Fatalf("only %d files published", files)
	}
	leaky := pageServer(t, dir, "com.leaky/mcp")
	if leaky == nil {
		t.Fatal("com.leaky/mcp is not published")
	}
	if got, want := leaky.Server.Remotes[0].URL, "https://mcp.leaky.com/mcp?token=…&…"; got != want {
		t.Errorf("url %q, want %q", got, want)
	}
	if e := leaky.Meta.Origin.Remotes[0].Reading.Error; e == nil || e.Kind != reading.KindIssuerNotValid {
		t.Errorf("reading error %+v", e)
	}
	// The issuer with a redacted path still decides R by its host, and is published redacted in
	// auth and in the fact (a page has the fact's values; the notable list has its result and auth).
	if r := pageServer(t, dir, "com.pathleak/mcp").Meta.Origin.Remotes[0]; r.Facts.R.Issuer != "https://auth.pathleak.com/…" || r.Facts.R.Result != "pass" {
		t.Errorf("pathleak R %+v", r.Facts.R)
	}
	nd := readNotable(t, dir)
	found := false
	for _, s := range nd.Servers {
		if s.Name != "com.pathleak/mcp" {
			continue
		}
		found = true
		r := s.Remotes[0]
		if r.URL != "https://mcp.pathleak.com/s/…/mcp" || r.Tier != "first-party" {
			t.Errorf("pathleak remote %q tier %q", r.URL, r.Tier)
		}
		if r.Auth == nil || r.Auth.Issuer != "https://auth.pathleak.com/…" || r.Facts.R != "pass" {
			t.Errorf("pathleak auth %+v, R %q", r.Auth, r.Facts.R)
		}
	}
	if !found {
		t.Error("com.pathleak/mcp is not in the notable list")
	}
}

// pageServer finds a server by name by following the pages.
func pageServer(t *testing.T, dir, name string) *Server {
	t.Helper()
	for c := "0"; c != ""; {
		p := readPage(t, dir, c)
		for i := range p.Servers {
			if p.Servers[i].Server.Name == name {
				return &p.Servers[i]
			}
		}
		c = p.Metadata.NextCursor
	}
	t.Fatalf("%s is not on any page", name)
	return nil
}

func TestPaging(t *testing.T) {
	const n, size = 23, 5
	dir := publish(t, n, size)
	seen := map[string]int{}
	cursor, pages := "0", 0
	for {
		p := readPage(t, dir, cursor)
		pages++
		if p.Metadata.Count != len(p.Servers) {
			t.Errorf("page %s: count %d, %d servers", cursor, p.Metadata.Count, len(p.Servers))
		}
		if p.Meta.Origin.License != DataLicense || p.Meta.Origin.Source != DataSource {
			t.Errorf("page %s: license %q, source %q", cursor, p.Meta.Origin.License, p.Meta.Origin.Source)
		}
		if p.Meta.Origin.Pages == 0 || p.Meta.Origin.SpecVersion != SpecVersion {
			t.Errorf("page %s: info %+v", cursor, p.Meta.Origin)
		}
		for _, s := range p.Servers {
			seen[s.Server.Name+"@"+s.Server.Version]++
		}
		if p.Metadata.NextCursor == "" {
			break
		}
		if pages > 100 {
			t.Fatal("nextCursor chain does not end")
		}
		cursor = p.Metadata.NextCursor
	}
	es, _ := fixture(n)
	want := 0
	for _, e := range es {
		if e.Name == "com.sseonly/x" {
			if seen[e.Name+"@"+e.Version] != 0 {
				t.Errorf("%s has no streamable-http remote and is published", e.Name)
			}
			continue
		}
		want++
		if c := seen[e.Name+"@"+e.Version]; c != 1 {
			t.Errorf("%s seen %d times", e.Name, c)
		}
	}
	if len(seen) != want {
		t.Errorf("%d servers published, want %d", len(seen), want)
	}
	if wantPages := (want + size - 1) / size; pages != wantPages {
		t.Errorf("%d pages, want %d", pages, wantPages)
	}
	// No page beyond the last, and no unpaged /v0/servers that would ignore ?cursor.
	if _, err := os.Stat(filepath.Join(dir, PagesDir, fmt.Sprint(pages)+".json")); err == nil {
		t.Error("a page after the last one exists")
	}
	if fi, err := os.Stat(filepath.Join(dir, "v0", "servers")); err != nil || !fi.IsDir() {
		t.Errorf("v0/servers is not a directory: %v", err)
	}
	for _, p := range []string{"v0/servers.json", "v0/servers/index.json", "v0/servers/index.html"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err == nil {
			t.Errorf("%s exists: a static first page would ignore ?cursor", p)
		}
	}
}

func TestEmptyFeed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	if err := Write(dir, nil, Info{SchemaVersion: SchemaVersion}, 10, nil); err != nil {
		t.Fatal(err)
	}
	p := readPage(t, dir, "0")
	if p.Servers == nil || len(p.Servers) != 0 || p.Metadata.NextCursor != "" {
		t.Errorf("empty first page %+v", p)
	}
}

func TestWriteReplaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(dir, "stale.json")
	if err := os.WriteFile(stale, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, nil, Info{SchemaVersion: SchemaVersion}, 10, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("a file from the previous publication survived")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".public.*"))
	if len(left) > 0 {
		t.Errorf("temporary directories left: %v", left)
	}
}

func compileSchema(t *testing.T) func(def string) *jsonschema.Schema {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	const id = "https://mcporigin.dev/schema/feed.schema.json"
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource(id, doc); err != nil {
		t.Fatal(err)
	}
	return func(def string) *jsonschema.Schema {
		loc := id
		if def != "" {
			loc += "#/$defs/" + def
		}
		s, err := c.Compile(loc)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
}

func validateFile(t *testing.T, s *jsonschema.Schema, path string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	inst, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(inst); err != nil {
		t.Errorf("%s: %v", path, err)
	}
}

// withPartSize makes catalog parts hold n servers for the rest of the test.
func withPartSize(t *testing.T, n int) {
	t.Helper()
	old := CatalogPartServers
	CatalogPartServers = n
	t.Cleanup(func() { CatalogPartServers = old })
}

func TestSchema(t *testing.T) {
	withPartSize(t, 5)
	dir := publish(t, 12, 5)
	schema := compileSchema(t)
	pages, _ := filepath.Glob(filepath.Join(dir, PagesDir, "*.json"))
	if len(pages) < 2 {
		t.Fatalf("%d pages", len(pages))
	}
	for _, p := range pages {
		validateFile(t, schema("page"), p)
	}
	parts, _ := filepath.Glob(filepath.Join(dir, CatalogDir, "*.json"))
	if len(parts) < 2 {
		t.Fatalf("%d catalog parts", len(parts))
	}
	for _, p := range parts {
		validateFile(t, schema("dump"), p)
	}
	validateFile(t, schema("publication"), filepath.Join(dir, InfoFile))
	// origin.json must list the parts, and no other file may.
	for doc, want := range map[string]bool{
		`{"schemaVersion":3,"specVersion":"x","generatedAt":"2026-12-06T00:00:00Z","overlay":{"sha256":"` + strings.Repeat("ab", 32) + `"},"servers":0,"remotes":0}`: false,
	} {
		inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(doc))
		if (schema("publication").Validate(inst) == nil) != want {
			t.Errorf("publication accepts an info without catalog: %s", doc)
		}
	}
	withCatalog := strings.Replace(readFileString(t, filepath.Join(dir, InfoFile)), `"catalog"`, `"catalogs"`, 1)
	if inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(withCatalog)); schema("publication").Validate(inst) == nil {
		t.Error("publication accepts origin.json without catalog")
	}
	// A part with a catalog list in its info is refused.
	const list = `"catalog":[{"path":"/v0/catalog/0.json","servers":0,"bytes":1}],`
	for _, c := range []struct{ rel, def, key string }{
		{"v0/catalog/0.json", "dump", `"info":{`},
		{notablePart0, "notable", `"info":{`},
		{PagesDir + "/0.json", "page", `"dev.mcporigin/origin":{`},
		{ByNameDir + "/00.json", "shard", `"info":{`},
	} {
		rel, def := c.rel, c.def
		b := readFileString(t, filepath.Join(dir, filepath.FromSlash(rel)))
		// A page's _meta is its last member; its servers carry the same key before it.
		i := strings.LastIndex(b, c.key)
		if i < 0 {
			t.Fatalf("%s has no %s", rel, c.key)
		}
		b = b[:i+len(c.key)] + list + b[i+len(c.key):]
		if inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(b)); schema(def).Validate(inst) == nil {
			t.Errorf("%s accepts a catalog list in its info", rel)
		}
	}
	validateFile(t, schema("notable"), filepath.Join(dir, notablePart0))
	shards, _ := filepath.Glob(filepath.Join(dir, ByNameDir, "*.json"))
	if len(shards) != 256 {
		t.Errorf("%d shards", len(shards))
	}
	for _, p := range shards {
		validateFile(t, schema("shard"), p)
	}
	byURL, _ := filepath.Glob(filepath.Join(dir, ByURLDir, "*.json"))
	if len(byURL) != 256 {
		t.Errorf("%d by-url shards", len(byURL))
	}
	for _, p := range byURL {
		validateFile(t, schema("byUrlShard"), p)
	}
	// Only origin.json lists the notable list's parts (or, before spec 0.25-draft, sized its one file):
	// a figure elsewhere would outlive the file it describes.
	const sized = `"notable":{"path":"/v0/notable.json","servers":0,"remotes":0,"bytes":1},`
	const listed = `"notableParts":[{"path":"/v0/notable/0.json","servers":0,"remotes":0,"bytes":1}],`
	for _, c := range []struct{ rel, def, key string }{
		{"v0/catalog/0.json", "dump", `"info":{`},
		{notablePart0, "notable", `"info":{`},
		{PagesDir + "/0.json", "page", `"dev.mcporigin/origin":{`},
		{ByNameDir + "/00.json", "shard", `"info":{`},
		{ByURLDir + "/00.json", "byUrlShard", `"info":{`},
	} {
		b := readFileString(t, filepath.Join(dir, filepath.FromSlash(c.rel)))
		i := strings.LastIndex(b, c.key)
		for _, field := range []string{sized, listed} {
			b := b[:i+len(c.key)] + field + b[i+len(c.key):]
			if inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(b)); schema(c.def).Validate(inst) == nil {
				t.Errorf("%s accepts %s in its info", c.rel, field)
			}
		}
	}
	// An origin.json of the same schemaVersion from before the parts, or before any size, is still valid.
	var old map[string]any
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, InfoFile))), &old); err != nil {
		t.Fatal(err)
	}
	delete(old, "notableParts")
	for _, notable := range []any{nil, map[string]any{"path": "/v0/notable.json", "servers": 0, "remotes": 0, "bytes": 1}} {
		if notable != nil {
			old["notable"] = notable
		}
		ob, _ := json.Marshal(old)
		if inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader(ob)); schema("publication").Validate(inst) != nil {
			t.Errorf("publication refuses an earlier origin.json with notable %v", notable)
		}
	}

	// The root is the origin object of one server.
	p := readPage(t, dir, "0")
	b, _ := json.Marshal(p.Servers[0].Meta.Origin)
	inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err := schema("").Validate(inst); err != nil {
		t.Error(err)
	}

	// The schema refuses what the feed must never contain.
	bad := []string{
		`"https://h.example/mcp?token=secret"`,
		`"https://u:p@h.example/mcp"`,
		`"https://h.example/mcp#f"`,
		`"https://h.example/mcp?a=…&b=x"`,
		`"//user:secret@example.com/mcp"`,
		`"https:\\\\user:secret@example.com/mcp"`,
		`"https:/user:secret@example.com/mcp"`,
	}
	for _, u := range bad {
		inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(u))
		if schema("redactedUrl").Validate(inst) == nil {
			t.Errorf("redactedUrl accepts %s", u)
		}
	}
	// Each fact accepts only its own values, and a URL value only redacted.
	for _, c := range []struct{ def, doc string }{
		{"facts", `{"namespace":{"result":"pass","issuer":"https://example.org/?token=secret"},"host":{"result":"pass"},"issuer":{"result":"pass"},"organisation":{"result":"n/a"},"brandClaim":{"result":"pass"},"lookalike":{"result":"pass"},"status":{"result":"pass"}}`},
		{"facts", `{"namespace":{"result":"pass"},"host":{"result":"pass","term":"x"},"issuer":{"result":"pass"},"organisation":{"result":"n/a"},"brandClaim":{"result":"pass"},"lookalike":{"result":"pass"},"status":{"result":"pass"}}`},
		{"facts", `{"namespace":{"result":"pass"},"host":{"result":"pass"},"issuer":{"result":"pass","issuer":"https://example.org/?token=secret"},"organisation":{"result":"n/a"},"brandClaim":{"result":"pass"},"lookalike":{"result":"pass"},"status":{"result":"pass"}}`},
		{"auth", `{"kind":"oauth","issuer":"https://u:secret@example.org/"}`},
		{"catalogRemote", `{"index":0,"url":"https://h.example/mcp","tier":"unconfirmed","facts":{"N":"pass","H":"pass","R":"unknown","O":"n/a","C":"pass","L":"pass","S":"bad"}}`},
	} {
		inst, err := jsonschema.UnmarshalJSON(strings.NewReader(c.doc))
		if err != nil {
			t.Fatal(err)
		}
		if schema(c.def).Validate(inst) == nil {
			t.Errorf("%s accepts %s", c.def, c.doc)
		}
	}
	for _, u := range []string{`"https://h.example/mcp?a=…&…"`, `"https://h.example/a@b/mcp"`, `"https://{t}.example.com/mcp"`} {
		inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(u))
		if err := schema("redactedUrl").Validate(inst); err != nil {
			t.Errorf("redactedUrl refuses %s: %v", u, err)
		}
	}
}

// The schema's error kinds are exactly the ones a reading can be reduced to.
func TestSchemaErrorKinds(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs struct {
			Outcome struct {
				Properties struct {
					Error struct {
						Properties struct {
							Kind struct {
								Enum []string `json:"enum"`
							} `json:"kind"`
						} `json:"properties"`
					} `json:"error"`
				} `json:"properties"`
			} `json:"outcome"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	got := s.Defs.Outcome.Properties.Error.Properties.Kind.Enum
	want := reading.ErrorKinds()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("schema kinds %v, reading kinds %v", got, want)
	}
}

func TestSpecVersion(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "SPEC.md"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("Version: `([^`]+)`").FindSubmatch(b)
	if m == nil || string(m[1]) != SpecVersion {
		t.Errorf("SPEC.md states version %q, feed.SpecVersion is %q", m, SpecVersion)
	}
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "specification `" + SpecVersion + "`"; !strings.Contains(string(readme), want) {
		t.Errorf("README.md does not state %s", want)
	}
}

func TestRemoteIdentityAndStatus(t *testing.T) {
	es, rs := fixture(8)
	servers := Build(es, loadOverlay(t), rs)
	by := map[string]Server{}
	for _, s := range servers {
		by[s.Server.Name] = s
	}
	n := by["com.notion/mcp"]
	if len(n.Server.Remotes) != 3 || len(n.Meta.Origin.Remotes) != 2 {
		t.Fatalf("remotes %+v / %+v", n.Server.Remotes, n.Meta.Origin.Remotes)
	}
	for i, r := range n.Meta.Origin.Remotes {
		if r.Index != i+1 {
			t.Errorf("origin remote %d has index %d", i, r.Index)
		}
		if n.Server.Remotes[r.Index].URL != r.URL || n.Server.Remotes[r.Index].Type != "streamable-http" {
			t.Errorf("index %d names %+v, not %s", r.Index, n.Server.Remotes[r.Index], r.URL)
		}
	}
	if n.Meta.Origin.Name != "com.notion/mcp" || n.Meta.Origin.Version != "2.0.0" {
		t.Errorf("origin identity %s %s", n.Meta.Origin.Name, n.Meta.Origin.Version)
	}
	first := n.Meta.Origin.Remotes[0]
	if first.Tier != judge.TierFirstParty || first.RelativeTo == nil || first.RelativeTo.Organisation != "notion" || first.RelativeTo.Name != "Notion" {
		t.Errorf("notion: %s %+v", first.Tier, first.RelativeTo)
	}
	if first.Facts.R.Match != "sameDomain" || first.Facts.R.IssuerDomain != "notion.com" || first.Auth.Kind != judge.AuthOAuth {
		t.Errorf("notion R %+v auth %+v", first.Facts.R, first.Auth)
	}
	if first.Reading == nil || first.Reading.Status != 401 || first.Reading.Error != nil {
		t.Errorf("notion reading %+v", first.Reading)
	}
	if second := n.Meta.Origin.Remotes[1]; second.Reading != nil || second.ReadAt != "" || second.Tier != judge.TierUnconfirmed {
		t.Errorf("unread remote %+v", second)
	}

	for _, c := range []struct{ name, status, tier string }{
		{"com.example002/x", "deprecated", judge.TierUnconfirmed},
		{"com.example003/x", "deleted", judge.TierWarning},
	} {
		s, ok := by[c.name]
		if !ok {
			t.Errorf("%s (%s) is not in the feed", c.name, c.status)
			continue
		}
		if s.Meta.Official.Status != c.status || s.Meta.Origin.Remotes[0].Facts.S.Status != c.status || s.Meta.Origin.Remotes[0].Tier != c.tier {
			t.Errorf("%s: official %s, S %+v, tier %s", c.name, s.Meta.Official.Status, s.Meta.Origin.Remotes[0].Facts.S, s.Meta.Origin.Remotes[0].Tier)
		}
	}
	c := Catalog(by["com.example000/x"])
	want := CatalogResults{N: "pass", H: "pass", R: "n/a", O: "n/a", C: "pass", L: "pass", S: "pass"}
	if c.Status != "active" || len(c.Remotes) != 1 || c.Remotes[0].Facts != want || c.Remotes[0].RelativeTo.Domain != "example000.com" || c.Remotes[0].Auth == nil {
		t.Errorf("catalog %+v", c)
	}
	if c := Catalog(by["com.example001/x"]); c.Remotes[0].Auth != nil {
		t.Errorf("unknown auth is published in the catalog: %+v", c.Remotes[0].Auth)
	}
}

// The schema's URL pattern is the one RedactURL enforces.
func TestSchemaURLPattern(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs struct {
			RedactedURL struct {
				Pattern string `json:"pattern"`
			} `json:"redactedUrl"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if s.Defs.RedactedURL.Pattern != publishable.String() {
		t.Errorf("schema pattern %s, RedactURL enforces %s", s.Defs.RedactedURL.Pattern, publishable.String())
	}
}

func TestShards(t *testing.T) {
	if got := Shard("com.notion/mcp"); got != "56" {
		t.Errorf("Shard(com.notion/mcp) = %s, SPEC.md says 56", got)
	}
	dir := publish(t, 40, 7)
	files, _ := filepath.Glob(filepath.Join(dir, ByNameDir, "*.json"))
	where := map[string][]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var sf ShardFile
		if err := json.Unmarshal(b, &sf); err != nil {
			t.Fatal(err)
		}
		k := strings.TrimSuffix(filepath.Base(f), ".json")
		for name, s := range sf.Servers {
			where[name] = append(where[name], k)
			if s.Server.Name != name || Shard(name) != k {
				t.Errorf("%s in shard %s holds %s", name, k, s.Server.Name)
			}
		}
	}
	es, rs := fixture(40)
	servers := Build(es, loadOverlay(t), rs)
	for _, s := range servers {
		if len(where[s.Server.Name]) != 1 {
			t.Errorf("%s is in shards %v", s.Server.Name, where[s.Server.Name])
		}
	}
	if len(where) != len(servers) {
		t.Errorf("%d names in shards, %d servers", len(where), len(servers))
	}
}

func TestNotable(t *testing.T) {
	dir := publish(t, 12, 5)
	b, err := os.ReadFile(filepath.Join(dir, notablePart0))
	if err != nil {
		t.Fatal(err)
	}
	var nd NotableDump
	if err := json.Unmarshal(b, &nd); err != nil {
		t.Fatal(err)
	}
	es, rs := fixture(12)
	want := map[string]int{}
	for _, s := range Build(es, loadOverlay(t), rs) {
		for _, r := range s.Meta.Origin.Remotes {
			if r.Tier != judge.TierUnconfirmed && s.Meta.Official.Status != "deleted" {
				want[s.Server.Name]++
			}
		}
	}
	got := map[string]int{}
	for _, s := range nd.Servers {
		for _, r := range s.Remotes {
			if r.Tier == judge.TierUnconfirmed {
				t.Errorf("%s: unconfirmed remote %d in the notable list", s.Name, r.Index)
			}
			got[s.Name]++
		}
	}
	if len(want) == 0 || !maps.Equal(got, want) {
		t.Errorf("notable %v, want %v", got, want)
	}
	if got["com.notion/mcp"] != 1 {
		t.Errorf("notion's first-party remote missing from the notable list")
	}
	// A deleted entry is a warning everywhere, but left out of the notable list and counted.
	const deleted = "com.example003/x"
	if got[deleted] != 0 {
		t.Errorf("deleted %s is in the notable list", deleted)
	}
	if nd.Info.DeletedOmitted == nil || *nd.Info.DeletedOmitted != 3 {
		t.Errorf("deletedOmitted %v, want 3 (example003, 007, 011)", nd.Info.DeletedOmitted)
	}
	sb, err := os.ReadFile(filepath.Join(dir, ByNameDir, Shard(deleted)+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var sf ShardFile
	if err := json.Unmarshal(sb, &sf); err != nil {
		t.Fatal(err)
	}
	if e, ok := sf.Servers[deleted]; !ok || e.Meta.Official.Status != "deleted" || e.Meta.Origin.Remotes[0].Tier != judge.TierWarning {
		t.Errorf("deleted %s in its shard: %v %+v", deleted, ok, e.Meta)
	}
}

func readFileString(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A feed over the host's limits fails, and the previous publication stays.
func TestLimitsKeepPrevious(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	es, rs := fixture(10)
	servers := Build(es, loadOverlay(t), rs)
	info := Info{SchemaVersion: SchemaVersion, GeneratedAt: "first"}
	if err := Write(dir, servers[:2], info, 10, nil); err != nil {
		t.Fatal(err)
	}
	before := readFileString(t, filepath.Join(dir, InfoFile))
	for _, c := range []struct {
		name  string
		bytes int
		files int
	}{
		{"file size", len(before) + 10, MaxFiles},
		{"file count", MaxFileBytes, 50},
	} {
		oldB, oldF := MaxFileBytes, MaxFiles
		MaxFileBytes, MaxFiles = c.bytes, c.files
		info.GeneratedAt = "second"
		err := Write(dir, append(servers, servers...), info, 1, nil)
		MaxFileBytes, MaxFiles = oldB, oldF
		if !errors.Is(err, ErrLimit) {
			t.Errorf("%s: err %v, want ErrLimit", c.name, err)
		}
		if got := readFileString(t, filepath.Join(dir, InfoFile)); got != before {
			t.Errorf("%s: the previous publication changed", c.name)
		}
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".public.*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A swap that fails between its two renames puts the previous publication back; one that died
// there is recovered by the next Write.
func TestSwapInterrupted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	if err := Write(dir, nil, Info{SchemaVersion: SchemaVersion, GeneratedAt: "first"}, 10, nil); err != nil {
		t.Fatal(err)
	}
	first := readFileString(t, filepath.Join(dir, InfoFile))

	swapHook = func() error { return errors.New("interrupted") }
	err := Write(dir, nil, Info{SchemaVersion: SchemaVersion, GeneratedAt: "second"}, 10, nil)
	swapHook = func() error { return nil }
	if err == nil {
		t.Fatal("no error from an interrupted swap")
	}
	if got := readFileString(t, filepath.Join(dir, InfoFile)); got != first {
		t.Errorf("after a failed swap: %s", got)
	}

	// The process died after moving the previous publication aside.
	if err := os.Rename(dir, oldPath(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(filepath.Dir(dir), ".public.publish-123"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Recover(dir); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, filepath.Join(dir, InfoFile)); got != first {
		t.Errorf("after Recover: %s", got)
	}
	if err := os.Rename(dir, oldPath(dir)); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, nil, Info{SchemaVersion: SchemaVersion, GeneratedAt: "third"}, 10, nil); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, filepath.Join(dir, InfoFile)); !strings.Contains(got, "third") {
		t.Errorf("after Write: %s", got)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(dir), ".public.*"))
	if len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// Every way L can fail is published in the schema's shape, and the shape of schemaVersion 1 (an
// L fail with similarTo) is refused.
func TestSchemaLookalike(t *testing.T) {
	schema := compileSchema(t)
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	for url, match := range map[string]string{
		"https://mcp.g00gle.com/mcp":     "confusable",
		"https://mcp.gogle.com/mcp":      "editDistance",
		"https://notion-mcp.com/mcp":     "brandTerm",
		"https://xn--ggle-55da.com/mcp":  "idn",
		"https://git--hub.example/mcp":   "confusable",
		"https://stripe-payments.io/mcp": "brandTerm",
	} {
		r := judge.Judge(registry.Entry{Name: "com.example/x", Status: "active"}, registry.Remote{Type: "streamable-http", URL: url}, ov, nil, nil)
		if r.Facts.L.Match != match || r.Facts.L.Term == "" {
			t.Errorf("%s: L %+v, want %s with a term", url, r.Facts.L, match)
		}
		b, _ := json.Marshal(r.Facts)
		inst, _ := jsonschema.UnmarshalJSON(bytes.NewReader(b))
		if err := schema("facts").Validate(inst); err != nil {
			t.Errorf("%s: %s: %v", url, b, err)
		}
	}
	rest := `"namespace":{"result":"pass"},"host":{"result":"pass"},"issuer":{"result":"pass"},"organisation":{"result":"n/a"},"brandClaim":{"result":"pass"},"status":{"result":"pass"}`
	for _, l := range []string{
		`{"result":"fail","match":"editDistance","domain":"gogle.com","organisation":"google","similarTo":"google.com"}`,
		`{"result":"fail","match":"typo","domain":"gogle.com","organisation":"google","term":"Google"}`,
	} {
		inst, _ := jsonschema.UnmarshalJSON(strings.NewReader(`{` + rest + `,"lookalike":` + l + `}`))
		if schema("facts").Validate(inst) == nil {
			t.Errorf("facts accepts lookalike %s", l)
		}
	}

	// The schema states the version the code writes.
	b, err := os.ReadFile(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	ms := regexp.MustCompile(`"schemaVersion":\s*\{\s*"const":\s*(\d+)`).FindAllSubmatch(b, -1)
	if len(ms) != 3 {
		t.Errorf("schema states schemaVersion in %d places, want 3", len(ms))
	}
	for _, m := range ms {
		if string(m[1]) != fmt.Sprint(SchemaVersion) {
			t.Errorf("schema states schemaVersion %s, code writes %d", m[1], SchemaVersion)
		}
	}
}

// notablePart0 is the notable list's first part, the only one of a small fixture.
const notablePart0 = NotableDir + "/0.json"

// readNotable reads every part origin.json lists as one list, each checked against what it says.
func readNotable(t *testing.T, dir string) NotableDump {
	t.Helper()
	var info Info
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, InfoFile))), &info); err != nil {
		t.Fatal(err)
	}
	var all NotableDump
	for i, p := range info.NotableParts {
		if want := fmt.Sprintf("/%s/%d.json", NotableDir, i); p.Path != want {
			t.Errorf("part %d is %s, want %s", i, p.Path, want)
		}
		b := readFileString(t, filepath.Join(dir, filepath.FromSlash(p.Path)))
		var nd NotableDump
		if err := json.Unmarshal([]byte(b), &nd); err != nil {
			t.Fatal(err)
		}
		remotes := 0
		for _, s := range nd.Servers {
			remotes += len(s.Remotes)
		}
		if p.Bytes != len(b) || p.Servers != len(nd.Servers) || p.Remotes != remotes {
			t.Errorf("origin.json says %+v, the part has %d bytes, %d servers and %d remotes", p, len(b), len(nd.Servers), remotes)
		}
		if nd.Info.GeneratedAt != info.GeneratedAt || nd.Info.NotableParts != nil || nd.Info.DeletedOmitted == nil {
			t.Errorf("%s: info %+v", p.Path, nd.Info)
		}
		all.Info = nd.Info
		all.Servers = append(all.Servers, nd.Servers...)
	}
	return all
}

// readCatalog reads origin.json and every part it lists, as a client does.
func readCatalog(t *testing.T, dir string) (Info, []Dump) {
	t.Helper()
	var info Info
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, InfoFile))), &info); err != nil {
		t.Fatal(err)
	}
	var parts []Dump
	for _, p := range info.Catalog {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if len(b) != p.Bytes {
			t.Errorf("%s is %d bytes, origin.json says %d", p.Path, len(b), p.Bytes)
		}
		var d Dump
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		if len(d.Servers) != p.Servers {
			t.Errorf("%s holds %d servers, origin.json says %d", p.Path, len(d.Servers), p.Servers)
		}
		parts = append(parts, d)
	}
	return info, parts
}

// The parts of the catalog together hold every server exactly once, in the order of the pages,
// whatever the part size is relative to the number of servers; each says which publication it
// is from, and origin.json lists them. There is no api.json.
func TestCatalogParts(t *testing.T) {
	es, _ := fixture(12)
	total := len(Build(es, loadOverlay(t), nil))
	for _, size := range []int{1, 4, total - 1, total, total + 1, 10000} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			withPartSize(t, size)
			dir := publish(t, 12, 5)
			var want []string
			for c := "0"; c != ""; {
				p := readPage(t, dir, c)
				for _, s := range p.Servers {
					want = append(want, s.Server.Name)
				}
				c = p.Metadata.NextCursor
			}
			if len(want) != total {
				t.Fatalf("%d servers on the pages, want %d", len(want), total)
			}
			info, parts := readCatalog(t, dir)
			if wantParts := (total + size - 1) / size; len(parts) != wantParts {
				t.Errorf("%d parts, want %d", len(parts), wantParts)
			}
			var got []string
			sum := 0
			for n, d := range parts {
				if d.Info.GeneratedAt != info.GeneratedAt || d.Info.Catalog != nil {
					t.Errorf("part %d info: generatedAt %q, catalog %v", n, d.Info.GeneratedAt, d.Info.Catalog)
				}
				if len(d.Servers) == 0 || len(d.Servers) > size {
					t.Errorf("part %d holds %d servers, size %d", n, len(d.Servers), size)
				}
				if info.Catalog[n].Path != fmt.Sprintf("/v0/catalog/%d.json", n) {
					t.Errorf("part %d path %q", n, info.Catalog[n].Path)
				}
				for _, s := range d.Servers {
					got = append(got, s.Name)
				}
				sum += info.Catalog[n].Servers
			}
			if !slices.Equal(got, want) {
				t.Errorf("the parts hold %v, the pages %v", got, want)
			}
			if sum != info.Servers {
				t.Errorf("parts add up to %d servers, info says %d", sum, info.Servers)
			}
			if _, err := os.Stat(filepath.Join(dir, "api.json")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("api.json is published: %v", err)
			}
			// Only origin.json lists the parts.
			for _, rel := range []string{filepath.Join(PagesDir, "0.json"), filepath.Join(ByNameDir, "00.json"), notablePart0} {
				if strings.Contains(readFileString(t, filepath.Join(dir, rel)), `"catalog"`) {
					t.Errorf("%s lists the catalog", rel)
				}
			}
		})
	}
}

// An empty feed has one empty part, so a client always finds a first one.
func TestEmptyCatalog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	if err := Write(dir, nil, Info{SchemaVersion: SchemaVersion, GeneratedAt: "g"}, 10, nil); err != nil {
		t.Fatal(err)
	}
	info, parts := readCatalog(t, dir)
	if len(parts) != 1 || len(parts[0].Servers) != 0 || info.Catalog[0].Servers != 0 {
		t.Errorf("empty feed: %+v", info.Catalog)
	}
}

// The notable list holds what the list shows and nothing a page or shard already has in full.
func TestNotableIsSlim(t *testing.T) {
	dir := publish(t, 12, 5)
	var raw struct {
		Servers []map[string]json.RawMessage `json:"servers"`
	}
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, notablePart0))), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Servers) == 0 {
		t.Fatal("no notable servers")
	}
	allowedServer := []string{"name", "title", "descriptionExcerpt", "status", "remotes"}
	allowedRemote := []string{"index", "url", "urlUnchanged", "tier", "relativeTo", "auth", "facts", "readAt", "reading", "reasons", "warningBy"}
	sawReasons, sawReading := false, false
	for _, s := range raw.Servers {
		for k := range s {
			if !slices.Contains(allowedServer, k) {
				t.Errorf("server field %q in the notable list", k)
			}
		}
		var remotes []map[string]json.RawMessage
		if err := json.Unmarshal(s["remotes"], &remotes); err != nil {
			t.Fatal(err)
		}
		for _, r := range remotes {
			for k := range r {
				if !slices.Contains(allowedRemote, k) {
					t.Errorf("remote field %q in the notable list", k)
				}
			}
			var facts map[string]string
			if err := json.Unmarshal(r["facts"], &facts); err != nil || len(facts) != 7 {
				t.Errorf("facts %s are not seven results by letter: %v", r["facts"], err)
			}
			_, hasReasons := r["reasons"]
			_, hasReading := r["reading"]
			sawReasons, sawReading = sawReasons || hasReasons, sawReading || hasReading
		}
	}
	if !sawReasons || !sawReading {
		t.Errorf("no notable remote with reasons (%v) or a reading (%v) in the fixture", sawReasons, sawReading)
	}
	// What was left out is still in the shard.
	e := pageServer(t, dir, "com.notion/mcp")
	if e.Server.Version == "" || e.Meta.Origin.Remotes[0].Facts.H.Detail == "" {
		t.Errorf("the page lost what the notable list left out: %+v", e.Server)
	}
}

func TestDescriptionExcerpts(t *testing.T) {
	entries, readings := fixture(0)
	const urlDescription = "Use https://example.com/mcp?token="
	tests := []struct{ name, input, want string }{
		{"whitespace", " Read\n\tthe workspace.  ", "Read the workspace."},
		{"empty", " \t\n", ""},
		{"at limit", strings.Repeat("文", 120), strings.Repeat("文", 120)},
		{"multibyte", strings.Repeat("文", 121), strings.Repeat("文", 119) + "…"},
		{"redacted", urlDescription + secret, "Use …"},
	}
	ov := loadOverlay(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := entries[0] // Notion has a notable remote in this fixture.
			entry.Description = tt.input
			s := Build([]registry.Entry{entry}, ov, readings)[0]
			notable, ok, _ := Notable(s)
			if !ok {
				t.Fatal("fixture has no notable remote")
			}
			if got := notable.DescriptionExcerpt; got != tt.want {
				t.Errorf("notable excerpt = %q, want %q", got, tt.want)
			}
			if got := Catalog(s).DescriptionExcerpt; got != tt.want {
				t.Errorf("catalog excerpt = %q, want %q", got, tt.want)
			}
		})
	}
}

// Any file over the cap fails the publication, not only one of a particular name, and the
// previous publication stays. With a page a server and one part for all, a catalog part of enough
// servers is the largest file (larger than urlkeys.json, whose size is fixed), so a cap just under
// it can only be hit by the part.
func TestAnyFileOverCapFails(t *testing.T) {
	withPartSize(t, 100)
	dir := filepath.Join(t.TempDir(), "public")
	es, rs := fixture(40)
	servers := Build(es, loadOverlay(t), rs)
	info := Info{SchemaVersion: SchemaVersion, GeneratedAt: "first"}
	if err := Write(dir, servers[:2], info, 1, nil); err != nil {
		t.Fatal(err)
	}
	before := readFileString(t, filepath.Join(dir, InfoFile))

	info.GeneratedAt = "second"
	probe := filepath.Join(t.TempDir(), "probe")
	if err := Write(probe, servers, info, 1, nil); err != nil {
		t.Fatal(err)
	}
	part := len(readFileString(t, filepath.Join(probe, CatalogDir, "0.json")))
	err := filepath.WalkDir(probe, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(filepath.ToSlash(p), CatalogDir+"/0.json") {
			return err
		}
		if fi, err := d.Info(); err != nil || int(fi.Size()) >= part {
			t.Errorf("fixture: %s is not smaller than the part (%d bytes): %v", p, part, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	oldB := MaxFileBytes
	MaxFileBytes = part - 1
	err = Write(dir, servers, info, 1, nil)
	MaxFileBytes = oldB
	if !errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "v0/catalog/0.json") {
		t.Errorf("err %v, want ErrLimit for the catalog part", err)
	}
	if got := readFileString(t, filepath.Join(dir, InfoFile)); got != before {
		t.Error("the previous publication changed")
	}
}

// The notable list is split by servers, whatever the size: no server is lost, repeated or moved at a
// boundary, and the one file it was is gone.
func TestNotableParts(t *testing.T) {
	whole := readNotable(t, publish(t, 40, 5)).Servers
	if len(whole) < 4 {
		t.Fatalf("fixture: %d notable servers", len(whole))
	}
	old := NotablePartServers
	t.Cleanup(func() { NotablePartServers = old })
	for _, size := range []int{1, 3, len(whole) - 1, len(whole), len(whole) + 1} {
		NotablePartServers = size
		dir := publish(t, 40, 5)
		if got := readNotable(t, dir).Servers; !reflect.DeepEqual(got, whole) {
			t.Errorf("parts of %d do not add up to the list", size)
		}
		files, _ := filepath.Glob(filepath.Join(dir, NotableDir, "*.json"))
		if want := (len(whole) + size - 1) / size; len(files) != want {
			t.Errorf("parts of %d: %d files, want %d", size, len(files), want)
		}
		for _, p := range files {
			validateFile(t, compileSchema(t)("notable"), p)
		}
		validateFile(t, compileSchema(t)("publication"), filepath.Join(dir, InfoFile))
		if _, err := os.Stat(filepath.Join(dir, "v0", "notable.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("v0/notable.json is published: %v", err)
		}
	}
}

// An empty list has one empty part, so a client always finds a first one.
func TestEmptyNotable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "public")
	if err := Write(dir, nil, Info{SchemaVersion: SchemaVersion, GeneratedAt: "g"}, 10, nil); err != nil {
		t.Fatal(err)
	}
	if b := readFileString(t, filepath.Join(dir, notablePart0)); !strings.Contains(b, `"servers":[]`) {
		t.Errorf("empty part: %s", b)
	}
	readNotable(t, dir)
}

// unconfirmedByEnum reads the schema's list of reasons.
func unconfirmedByEnum(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "schema", "feed.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Defs struct {
			UnconfirmedBy struct {
				Enum []string `json:"enum"`
			} `json:"unconfirmedBy"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.Defs.UnconfirmedBy.Enum
}

// The schema's reasons are exactly the ones judge can give, and unconfirmedBy is on a remote
// exactly when its tier is unconfirmed: on pages, in shards and in the catalog, not in
// the notable list (which holds no unconfirmed remote).
func TestUnconfirmedBy(t *testing.T) {
	got := unconfirmedByEnum(t)
	want := []string{judge.UnconfirmedStatus, judge.UnconfirmedGitHub, judge.UnconfirmedPlatform, judge.UnconfirmedNotRead, judge.UnconfirmedIssuerUnknown, judge.UnconfirmedHost}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("schema reasons %v, judge reasons %v", got, want)
	}

	withPartSize(t, 5)
	dir := publish(t, 12, 5)
	es, rs := fixture(12)
	built := Build(es, loadOverlay(t), rs)
	type key struct {
		name  string
		index int
	}
	by := map[key]string{}
	n := 0
	for _, s := range built {
		for _, r := range s.Meta.Origin.Remotes {
			if (r.Tier == judge.TierUnconfirmed) != (r.UnconfirmedBy != "") {
				t.Errorf("%s %d: tier %s, unconfirmedBy %q", s.Server.Name, r.Index, r.Tier, r.UnconfirmedBy)
			}
			if r.UnconfirmedBy != "" {
				by[key{s.Server.Name, r.Index}] = r.UnconfirmedBy
				n++
			}
		}
	}
	if n == 0 {
		t.Fatal("the fixture has no unconfirmed remote")
	}

	// Catalog parts carry it.
	_, parts := readCatalog(t, dir)
	seen := 0
	for _, d := range parts {
		for _, s := range d.Servers {
			for _, r := range s.Remotes {
				if r.UnconfirmedBy != by[key{s.Name, r.Index}] {
					t.Errorf("catalog %s %d: %q, want %q", s.Name, r.Index, r.UnconfirmedBy, by[key{s.Name, r.Index}])
				}
				if r.UnconfirmedBy != "" {
					seen++
				}
			}
		}
	}
	if seen != n {
		t.Errorf("catalog has %d reasons, want %d", seen, n)
	}

	// By-name shards and pages carry it, and every unconfirmed remote was actually checked in
	// each (an empty comparison would pass).
	inShards := 0
	for k, want := range by {
		b, err := os.ReadFile(filepath.Join(dir, ByNameDir, Shard(k.name)+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var sf ShardFile
		if err := json.Unmarshal(b, &sf); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, r := range sf.Servers[k.name].Meta.Origin.Remotes {
			if r.Index == k.index {
				found = true
				inShards++
				if r.UnconfirmedBy != want {
					t.Errorf("shard %s %d: %q, want %q", k.name, k.index, r.UnconfirmedBy, want)
				}
			}
		}
		if !found {
			t.Errorf("shard %s has no remote %d", k.name, k.index)
		}
	}
	if inShards != n {
		t.Errorf("checked %d remotes in shards, want %d", inShards, n)
	}
	inPages := 0
	for c := "0"; ; {
		p := readPage(t, dir, c)
		for _, s := range p.Servers {
			for _, r := range s.Meta.Origin.Remotes {
				if r.UnconfirmedBy != by[key{s.Server.Name, r.Index}] {
					t.Errorf("page %s %s %d: %q", c, s.Server.Name, r.Index, r.UnconfirmedBy)
				}
				if r.UnconfirmedBy != "" {
					inPages++
				}
			}
		}
		if p.Metadata.NextCursor == "" {
			break
		}
		c = p.Metadata.NextCursor
	}
	if inPages != n {
		t.Errorf("checked %d remotes on pages, want %d", inPages, n)
	}
	nb, err := os.ReadFile(filepath.Join(dir, notablePart0))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(nb), "unconfirmedBy") {
		t.Error("the notable list has an unconfirmedBy")
	}

	// The schema holds a remote to it, in a page (`remote`) and in the catalog (`catalogRemote`):
	// required when unconfirmed, refused otherwise, and only the listed values. The instances are
	// real remotes of the published files, changed one way each.
	schema := compileSchema(t)
	var page map[string]any
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, PagesDir, "0.json"))), &page); err != nil {
		t.Fatal(err)
	}
	var part map[string]any
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, CatalogDir, "0.json"))), &part); err != nil {
		t.Fatal(err)
	}
	remotesOf := func(servers []any, path ...string) []map[string]any {
		var out []map[string]any
		for _, s := range servers {
			var v any = s
			for _, k := range path {
				v = v.(map[string]any)[k]
			}
			for _, r := range v.(map[string]any)["remotes"].([]any) {
				out = append(out, r.(map[string]any))
			}
		}
		return out
	}
	for def, remotes := range map[string][]map[string]any{
		"remote":        remotesOf(page["servers"].([]any), "_meta", OriginKey),
		"catalogRemote": remotesOf(part["servers"].([]any)),
	} {
		var unconf, other map[string]any
		for _, r := range remotes {
			if r["tier"] == judge.TierUnconfirmed && unconf == nil {
				unconf = r
			}
			if r["tier"] != judge.TierUnconfirmed && r["tier"] != judge.TierFirstParty && other == nil {
				other = r
			}
		}
		if unconf == nil || other == nil {
			t.Fatalf("%s: the fixture lacks an unconfirmed or another remote", def)
		}
		with := func(r map[string]any, by any) map[string]any {
			c := maps.Clone(r)
			if by == nil {
				delete(c, "unconfirmedBy")
			} else {
				c["unconfirmedBy"] = by
			}
			return c
		}
		for _, c := range []struct {
			what string
			r    map[string]any
			ok   bool
		}{
			{"unconfirmed with its reason", unconf, true},
			{"unconfirmed without", with(unconf, nil), false},
			{"unconfirmed with an unknown value", with(unconf, "mystery"), false},
			{"another tier without", other, true},
			{"another tier with one", with(other, "not-read"), false},
		} {
			b, err := json.Marshal(c.r)
			if err != nil {
				t.Fatal(err)
			}
			inst, err := jsonschema.UnmarshalJSON(strings.NewReader(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			if ok := schema(def).Validate(inst) == nil; ok != c.ok {
				t.Errorf("%s, %s: valid %v, want %v", def, c.what, ok, c.ok)
			}
		}
	}
}

// warningBy is on a remote exactly when its tier is warning: on pages, in shards, in the catalog
// and in the notable list, which leaves out a deleted server. The values add up to the warnings, the
// schema lists exactly judge's, and in all three kinds of remote it refuses any other value and the
// field on another tier, but accepts a warning without it.
func TestWarningBy(t *testing.T) {
	var defs struct {
		Defs struct {
			WarningBy struct {
				Enum []string `json:"enum"`
			} `json:"warningBy"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join("..", "..", "schema", "feed.schema.json"))), &defs); err != nil {
		t.Fatal(err)
	}
	all := []string{judge.WarningLookalike, judge.WarningDeleted, judge.WarningIssuer, judge.WarningInsecureURL}
	if !slices.Equal(defs.Defs.WarningBy.Enum, all) {
		t.Errorf("schema values %v, judge values %v", defs.Defs.WarningBy.Enum, all)
	}

	entry := func(name, status, url string) registry.Entry {
		return registry.Entry{Name: name, Version: "1", Status: status, Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}}
	}
	es := []registry.Entry{
		entry("com.example/first", "active", "https://mcp.example.com/open"),
		entry("com.example/issuer", "active", "https://mcp.example.com/issuer"),
		entry("com.example/gone", "deleted", "https://mcp.example.com/gone"),
		entry("com.example/plain", "deprecated", "http://mcp.example.com/mcp"),
		entry("com.notlon/mcp", "active", "https://mcp.notlon.com/mcp"),
	}
	rs := map[string]*reading.Reading{
		"https://mcp.example.com/open": {At: "2026-12-05T00:00:00Z", Status: 200},
		"https://mcp.example.com/issuer": {
			At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
			AuthorizationServers: []string{"https://auth.other.net"}, Issuer: "https://auth.other.net",
		},
	}
	want := map[string]string{
		"com.example/first":  "",
		"com.example/issuer": judge.WarningIssuer,
		"com.example/gone":   judge.WarningDeleted,
		"com.example/plain":  judge.WarningInsecureURL,
		"com.notlon/mcp":     judge.WarningLookalike,
	}
	dir := t.TempDir()
	info := Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z"}
	if err := WriteWith(dir, Build(es, loadOverlay(t), rs), info, 2, nil, nil); err != nil {
		t.Fatal(err)
	}

	check := func(where, name, tier, by string) {
		t.Helper()
		if by != want[name] || (tier == judge.TierWarning) != (by != "") {
			t.Errorf("%s %s: tier %s, warningBy %q, want %q", where, name, tier, by, want[name])
		}
	}
	pages, shards, catalog, notable := 0, 0, 0, 0
	for c := "0"; c != ""; {
		p := readPage(t, dir, c)
		for _, s := range p.Servers {
			for _, r := range s.Meta.Origin.Remotes {
				check("page", s.Server.Name, r.Tier, r.WarningBy)
				pages++
			}
		}
		c = p.Metadata.NextCursor
	}
	for name := range want {
		var sf ShardFile
		if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, ByNameDir, Shard(name)+".json"))), &sf); err != nil {
			t.Fatal(err)
		}
		for _, r := range sf.Servers[name].Meta.Origin.Remotes {
			check("shard", name, r.Tier, r.WarningBy)
			shards++
		}
	}
	_, parts := readCatalog(t, dir)
	for _, d := range parts {
		for _, s := range d.Servers {
			for _, r := range s.Remotes {
				check("catalog", s.Name, r.Tier, r.WarningBy)
				catalog++
			}
		}
	}
	var nf struct {
		Servers []NotableServer `json:"servers"`
	}
	if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, notablePart0))), &nf); err != nil {
		t.Fatal(err)
	}
	for _, s := range nf.Servers {
		if s.Name == "com.example/gone" {
			t.Error("the notable list lists a deleted server")
		}
		for _, r := range s.Remotes {
			check("notable", s.Name, r.Tier, r.WarningBy)
			notable++
		}
	}
	if pages != len(es) || shards != len(es) || catalog != len(es) || notable != len(es)-1 {
		t.Errorf("checked %d on pages, %d in shards, %d in the catalog, %d in the notable list", pages, shards, catalog, notable)
	}

	// The schema, on real remotes of the published files, changed one way each.
	remotes := func(file string, path ...string) (warn, other map[string]any) {
		var doc struct {
			Servers []any `json:"servers"`
		}
		if err := json.Unmarshal([]byte(readFileString(t, filepath.Join(dir, file))), &doc); err != nil {
			t.Fatal(err)
		}
		for _, s := range doc.Servers {
			v := s
			for _, k := range path {
				v = v.(map[string]any)[k]
			}
			for _, r := range v.(map[string]any)["remotes"].([]any) {
				m := r.(map[string]any)
				if m["tier"] == judge.TierWarning {
					warn = m
				} else {
					other = m
				}
			}
		}
		if warn == nil || other == nil {
			t.Fatalf("%s lacks a warning or another remote", file)
		}
		return warn, other
	}
	schema := compileSchema(t)
	with := func(r map[string]any, by string) map[string]any {
		c := maps.Clone(r)
		delete(c, "warningBy")
		if by != "" {
			c["warningBy"] = by
		}
		return c
	}
	for _, d := range []struct {
		def, file string
		path      []string
	}{
		{"remote", filepath.Join(PagesDir, "0.json"), []string{"_meta", OriginKey}},
		{"catalogRemote", filepath.Join(CatalogDir, "0.json"), nil},
		{"notableRemote", notablePart0, nil},
	} {
		warn, other := remotes(d.file, d.path...)
		for _, c := range []struct {
			what string
			r    map[string]any
			ok   bool
		}{
			{"warning with its value", warn, true},
			// A publication from before spec 0.23-draft, which the same schema URL and
			// schemaVersion describe: the field is optional.
			{"warning without", with(warn, ""), true},
			{"warning with an unknown value", with(warn, "mystery"), false},
			{"another tier without", other, true},
			{"another tier with one", with(other, judge.WarningIssuer), false},
		} {
			if ok := schema(d.def).Validate(map[string]any(c.r)) == nil; ok != c.ok {
				t.Errorf("%s, %s: valid %v, want %v", d.def, c.what, ok, c.ok)
			}
		}
	}
}
