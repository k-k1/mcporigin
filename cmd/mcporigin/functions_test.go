package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// The Functions in functions/ and the website's urlkey.js are tested in Node (functions/*.test.mjs)
// against a feed that publish wrote, so that the shard layout they read is the one Go writes.
func TestFunctions(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	// The Functions and urlkey.js are ES modules in .js files, which Node reads as such from 22.7.
	v, _ := exec.Command(node, "--version").Output()
	var major, minor int
	if _, err := fmt.Sscanf(string(v), "v%d.%d", &major, &minor); err != nil || major < 22 || (major == 22 && minor < 7) {
		t.Skipf("node %s is older than 22.7", strings.TrimSpace(string(v)))
	}
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	remote := func(u string) []registry.Remote { return []registry.Remote{{Type: "streamable-http", URL: u}} }
	es := []registry.Entry{
		{Name: "com.notion/mcp", Version: "2.0.0", Title: "Notion", Status: "active", Remotes: []registry.Remote{
			{Type: "sse", URL: "https://mcp.notion.com/sse"},
			{Type: "streamable-http", URL: "https://mcp.notion.com/mcp"},
			{Type: "streamable-http", URL: "https://mcp.notion.com/v2/mcp"},
		}},
		{Name: "com.leaky/mcp", Version: "1.0.0", Status: "active", Remotes: remote("https://mcp.leaky.example/?token=s3cr3t-value")},
		{Name: "com.pathleak/mcp", Version: "1.0.0", Status: "active", Remotes: remote("https://mcp.pathleak.example/s/6ad23d0865b8be2f3839b7cd/mcp")},
		{Name: "com.template/mcp", Version: "1.0.0", Status: "active", Remotes: remote("https://tenant.example/{tenant}/mcp")},
		{Name: "com.example/credentials", Version: "1", Status: "active", Remotes: []registry.Remote{
			{Type: "streamable-http", URL: "https://mcp.example.com/setup"},
			{Type: "streamable-http", URL: "https://setup-fixture:fixture-secret@mcp.example.com/setup"},
		}},
	}
	es = append(es,
		registry.Entry{Name: "com.wild/a", Version: "1", Status: "active", Remotes: remote("https://wild.example/s/6ad23d0865b8be2f3839b7cd/mcp")},
		registry.Entry{Name: "com.wild/b", Version: "1", Status: "active", Remotes: remote("https://wild.example/s/acme/mcp")},
		registry.Entry{Name: "com.lit/x", Version: "1", Status: "active", Remotes: remote("https://lit.example/%7Btenant%7D/mcp")},
		// Unconfirmed, each for its own reason: the Functions return the reason as stored.
		registry.Entry{Name: "com.unread/mcp", Version: "1", Status: "active", Remotes: remote("https://mcp.unread.com/mcp")},
		registry.Entry{Name: "io.github.someone/gh", Version: "1", Status: "active", Remotes: remote("https://gh.example.org/mcp")},
		registry.Entry{Name: "com.q1/x", Version: "1", Status: "active", Remotes: remote("https://q.example/mcp?a=1")},
		registry.Entry{Name: "com.q2/x", Version: "1", Status: "active", Remotes: remote("https://q.example/mcp?a=2")},
	)
	for i := range 8 {
		es = append(es, registry.Entry{Name: fmt.Sprintf("com.shared%d/x", i), Version: "1", Status: "active", Remotes: remote("https://shared.example/mcp?tools=x")})
	}
	// For the server pages: publisher text that tries to leave its attribute or element, to use
	// String.replace's patterns, to reorder the line and to carry a secret; all first-party, so
	// that its description is in the tags. A warning and a deleted server, whose is not.
	hostile := "\"'></title></head><script>alert(1)</script><meta x=\"$& $' $` \u202egnp"
	es = append(es,
		registry.Entry{Name: "com.hostile/mcp", Version: "1", Status: "active", Title: hostile,
			Description: hostile + " see https://user:hunter2@docs.hostile.com/?token=s3cr3t-value", Remotes: remote("https://mcp.hostile.com/mcp")},
		registry.Entry{Name: "com.imposter/notion", Version: "1", Status: "active", Title: "Notion", Description: "imposter words", Remotes: remote("https://notion-mcp.imposter-host.net/mcp")},
		registry.Entry{Name: "com.gone/mcp", Version: "1", Status: "deleted", Description: "deleted words", Remotes: remote("https://mcp.gone.com/mcp")},
	)
	// A name longer than any the Registry is known to take: the feed sets no limit.
	es = append(es, registry.Entry{Name: "com.long/" + strings.Repeat("n", 300), Version: "1", Status: "active", Remotes: remote("https://mcp.long.com/mcp")})
	rs := map[string]*reading.Reading{
		"https://mcp.example.com/setup": {
			At: "2026-12-05T00:00:00Z", Status: 200,
		},
		"https://setup-fixture:fixture-secret@mcp.example.com/setup": {
			At: "2026-12-05T00:00:00Z", Status: 200,
		},
		"https://mcp.hostile.com/mcp": {
			URL: "https://mcp.hostile.com/mcp", At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
			AuthorizationServers: []string{"https://mcp.hostile.com"}, Issuer: "https://mcp.hostile.com",
		},
		"https://mcp.notion.com/mcp": {
			URL: "https://mcp.notion.com/mcp", At: "2026-12-05T00:00:00Z", Status: 401, Challenge: true,
			AuthorizationServers: []string{"https://mcp.notion.com"}, Issuer: "https://mcp.notion.com", S256: true, DCR: true,
		},
	}
	dir := filepath.Join(t.TempDir(), "public")
	info := feed.Info{SchemaVersion: feed.SchemaVersion, SpecVersion: feed.SpecVersion, GeneratedAt: "2026-12-06T00:00:00Z"}
	sl := &feed.Shortlist{Servers: []feed.ShortlistItem{{Name: "com.notion/mcp", Remotes: []feed.ShortlistRemote{}}}}
	if err := feed.WriteWith(dir, feed.Build(es, ov, rs), info, 5, nil, sl); err != nil {
		t.Fatal(err)
	}
	// The server pages' Function is tested on the assembled site: the real pages and head shards.
	dist := filepath.Join(t.TempDir(), "dist")
	if _, err := assemble(dist, filepath.Join("..", "..", "site"), dir); err != nil {
		t.Fatal(err)
	}
	out, noneSkipped, err := runNodeTests(node, filepath.Join("..", ".."), []string{"MCPORIGIN_FEED=" + dir, "MCPORIGIN_DIST=" + dist},
		"functions/lookup.test.mjs", "functions/site.test.mjs", "functions/server-page.test.mjs")
	if err != nil {
		t.Fatalf("node --test functions/: %v\n%s", err, out)
	}
	// A test that skips itself (for want of the feed) would pass without testing anything.
	if !noneSkipped {
		t.Errorf("a test was skipped:\n%s", out)
	}
}

// runNodeTests runs the files with node's test runner in dir and reports whether its summary says
// that no test was skipped. The summary line it looks for is the TAP reporter's, which node does not
// use by default everywhere (24 prints spec to a pipe), so it is asked for; NODE_OPTIONS is emptied
// because node refuses to start when a second reporter named there has no destination.
func runNodeTests(node, dir string, env []string, files ...string) (out []byte, noneSkipped bool, err error) {
	cmd := exec.Command(node, append([]string{"--test", "--test-reporter=tap"}, files...)...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), "NODE_OPTIONS="), env...)
	out, err = cmd.CombinedOutput()
	// The summary ends the report; what the tests print comes before it.
	counts := tapSkipped.FindAllSubmatch(out, -1)
	return out, len(counts) > 0 && string(counts[len(counts)-1][1]) == "0", err
}

var tapSkipped = regexp.MustCompile(`(?m)^# skipped (\d+)\r?$`)

// The skip check of TestFunctions must see a skip, and must not depend on the reporter that node or
// the caller's environment would choose.
func TestRunNodeTestsSkips(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	t.Setenv("NODE_OPTIONS", "--test-reporter=spec")
	for _, c := range []struct {
		name, body  string
		noneSkipped bool
	}{
		{"run.test.mjs", "test('runs', () => {});", true},
		{"skip.test.mjs", "test('skips itself', (t) => t.skip());", false},
		// A test's own output is in the report too, here as "# \# skipped 0".
		{"log.test.mjs", "test('logs', () => console.log('# skipped 0'));\ntest('skips itself', (t) => t.skip());", false},
	} {
		dir := t.TempDir()
		src := "import test from 'node:test';\n" + c.body + "\n"
		if err := os.WriteFile(filepath.Join(dir, c.name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		out, noneSkipped, err := runNodeTests(node, dir, nil, c.name)
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, out)
		}
		if noneSkipped != c.noneSkipped {
			t.Errorf("%s: noneSkipped = %v, want %v:\n%s", c.name, noneSkipped, c.noneSkipped, out)
		}
	}
}

// _routes.json sends the lookup and the Registry-shaped route to the Functions, and leaves the
// pages, which are files, to the host: a catch-all that took them would answer every page with
// the Function's 404.
func TestRoutes(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "site", "_routes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/v0/servers", "/v0/servers/*", "/v0/lookup", "/server/", "/ja/server/"} {
		if !slices.Contains(r.Include, want) {
			t.Errorf("_routes.json does not include %s: %v", want, r.Include)
		}
	}
	if !slices.Contains(r.Exclude, "/v0/servers/pages/*") {
		t.Errorf("_routes.json does not exclude the pages: %v", r.Exclude)
	}
}
