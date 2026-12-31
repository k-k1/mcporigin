package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
	"github.com/k-k1/mcporigin/internal/registrydns"
)

func TestPublishRegistryDNSKeys(t *testing.T) {
	dir := t.TempDir()
	reg, state, out, history := filepath.Join(dir, "registry.json"), filepath.Join(dir, "dns.json"),
		filepath.Join(dir, "public"), filepath.Join(dir, "history.json")
	names := []string{"com.example/a", "com.example/b", "org.example/a", "net.example/a", "io.github.account/a", "com.retired/a"}
	var entries []registry.Entry
	for _, name := range names {
		status := "active"
		if name == "com.retired/a" {
			status = "deprecated"
		}
		entries = append(entries, registry.Entry{Name: name, Version: "1", Status: status,
			Remotes: []registry.Remote{{Type: "streamable-http", URL: "https://example.com/mcp"}}})
	}
	if err := writeJSON(reg, entries); err != nil {
		t.Fatal(err)
	}
	checked := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if err := writeJSON(state, registrydns.Observations{
		"example.com": {Result: registrydns.Published, CheckedAt: checked},
		"example.org": {Result: registrydns.Failed, CheckedAt: checked},
		"example.net": {Result: registrydns.Published, CheckedAt: checked.Add(-registrydns.MaxAge)},
		"retired.com": {Result: registrydns.Published, CheckedAt: checked},
	}); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "none.json")
	if err := runPublish([]string{
		"-registry", reg, "-registry-dns", state, "-overlay", "../../overlay/organisations.json",
		"-schema", "../../schema/feed.schema.json", "-readings", missing, "-prominence", missing,
		"-out", out, "-history-row", history, "-candidates", filepath.Join(dir, "candidates.json"),
		"-platform-candidates", filepath.Join(dir, "platforms.json"), "-namespace-review", filepath.Join(dir, "namespace.json"), "-github-accounts", filepath.Join(dir, "github-accounts.json"),
	}); err != nil {
		t.Fatal(err)
	}
	var page feed.Page
	if err := readJSON(filepath.Join(out, feed.PagePath(0)), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Servers) != len(entries) {
		t.Fatalf("got %d servers, want %d", len(page.Servers), len(entries))
	}
	for _, s := range page.Servers {
		got := s.Meta.Origin.RegistryDNSKey
		if strings.HasPrefix(s.Server.Name, "com.example/") {
			want := feed.RegistryDNSKey{Domain: "example.com", CheckedAt: checked.Format(time.RFC3339)}
			if got == nil || *got != want {
				t.Errorf("%s has %+v, want %+v", s.Server.Name, got, want)
			}
		} else if got != nil {
			t.Errorf("%s should have no key observation, got %+v", s.Server.Name, got)
		}
	}
	var row feed.HistoryRow
	if err := readJSON(history, &row); err != nil {
		t.Fatal(err)
	}
	want := registrydns.Counts{Published: 1, Errors: 1, NotChecked: 1}
	if row.RegistryDNS == nil || *row.RegistryDNS != want {
		t.Errorf("DNS counts = %+v, want %+v", row.RegistryDNS, want)
	}
	if _, _, err := feed.NewHistory().Append(row); err != nil {
		t.Fatalf("append with DNS counts: %v", err)
	}
}

// publish warns about any file over warnBytes, whatever its name, and about nothing else.
func TestWarnLarge(t *testing.T) {
	dir := t.TempDir()
	for rel, size := range map[string]int64{
		"v0/catalog/3.json": warnBytes + 1,
		"v0/notable/0.json": warnBytes + 1,
		"v0/catalog/0.json": warnBytes,
		"v0/origin.json":    10,
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil { // sparse: no disk used
			t.Fatal(err)
		}
		f.Close()
	}
	var out bytes.Buffer
	if err := warnLarge(dir, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"v0/catalog/3.json is 20.0 MiB", "v0/notable/0.json is 20.0 MiB"} {
		if !strings.Contains(got, want) {
			t.Errorf("no warning %q in %q", want, got)
		}
	}
	if n := strings.Count(got, "warning"); n != 2 {
		t.Errorf("%d warnings, want 2: %q", n, got)
	}
}

// The shared platform candidates are written on every run, with no prominence list too.
func TestPublishWritesPlatformCandidates(t *testing.T) {
	dir := t.TempDir()
	var entries []registry.Entry
	for i := range feed.PlatformMinPublishers {
		entries = append(entries, registry.Entry{Name: fmt.Sprintf("io.github.u%d/a", i), Version: "1", Status: "active",
			Remotes: []registry.Remote{{Type: "streamable-http", URL: fmt.Sprintf("https://a%d.new.example/mcp", i)}}})
	}
	reg := filepath.Join(dir, "registry.json")
	if err := writeJSON(reg, entries); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "platform-candidates.json")
	if err := runPublish([]string{
		"-registry", reg, "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
		"-readings", filepath.Join(dir, "none.json"), "-prominence", filepath.Join(dir, "none.json"),
		"-out", filepath.Join(dir, "public"), "-candidates", filepath.Join(dir, "overlay-candidates.json"),
		"-platform-candidates", out, "-history-row", filepath.Join(dir, "history-row.json"),
		"-namespace-review", filepath.Join(dir, "namespace-review.json"), "-github-accounts", filepath.Join(dir, "github-accounts.json"),
	}); err != nil {
		t.Fatal(err)
	}
	var got []feed.PlatformCandidate
	if err := readJSON(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Domain != "new.example" || got[0].Publishers != feed.PlatformMinPublishers {
		t.Fatalf("got %+v", got)
	}
}

// The namespace review is written as the feed publishes URLs, without userinfo, query values or
// fragments, and namespaces with as many servers are in the order of their names.
func TestPublishNamespaceReview(t *testing.T) {
	dir := t.TempDir()
	var entries []registry.Entry
	for _, ns := range []string{"com.zeta", "com.alpha"} {
		for i := range feed.NamespaceMinServers {
			entries = append(entries, registry.Entry{Name: fmt.Sprintf("%s/s%d", ns, i), Version: "1", Status: "active",
				Remotes: []registry.Remote{{Type: "streamable-http", URL: "https://user:secret@h.example/u/a/mcp?key=secret#secret"}}})
		}
	}
	reg := filepath.Join(dir, "registry.json")
	if err := writeJSON(reg, entries); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "namespace-review.json")
	if err := runPublish([]string{
		"-registry", reg, "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
		"-readings", filepath.Join(dir, "none.json"), "-prominence", filepath.Join(dir, "none.json"),
		"-out", filepath.Join(dir, "public"), "-candidates", filepath.Join(dir, "overlay-candidates.json"),
		"-platform-candidates", filepath.Join(dir, "platforms.json"), "-history-row", filepath.Join(dir, "history-row.json"),
		"-namespace-review", out, "-github-accounts", filepath.Join(dir, "github-accounts.json"),
	}); err != nil {
		t.Fatal(err)
	}
	var got []feed.NamespaceReview
	if err := readJSON(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Namespace != "com.alpha" || got[1].Namespace != "com.zeta" {
		t.Fatalf("got %+v", got)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret") || len(got[0].AccountPaths) != 1 || got[0].AccountPaths[0].Sample != "https://h.example/u/a/mcp?key=…" {
		t.Errorf("not redacted: %s", b)
	}
}

// The candidates are for a reviewer: failing to write them must not fail the publication.
func TestPublishPlatformCandidatesUnwritable(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "registry.json")
	if err := writeJSON(reg, []registry.Entry{}); err != nil {
		t.Fatal(err)
	}
	if err := runPublish([]string{
		"-registry", reg, "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
		"-readings", filepath.Join(dir, "none.json"), "-prominence", filepath.Join(dir, "none.json"),
		"-out", filepath.Join(dir, "public"),
		"-platform-candidates", dir, // a directory
		"-namespace-review", dir, "-github-accounts", filepath.Join(dir, "github-accounts.json"),
		"-history-row", filepath.Join(dir, "history-row.json"),
	}); err != nil {
		t.Fatal(err)
	}
}

// Whatever a candidate list holds, showing it must not stop the upload and the deploy: the
// workflow reads it only in steps that may fail.
func TestWorkflowCandidatesCannotStopDeploy(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"data/platform-candidates.json", "data/overlay-candidates.json", "data/account-candidates.json", "data/namespace-review.json"} {
		readers := 0
		for _, step := range strings.Split(string(b), "\n      - ") {
			if !strings.Contains(step, `open("`+file+`")`) {
				continue
			}
			readers++
			if !strings.Contains(step, "\n        continue-on-error: true\n") {
				t.Errorf("step reads %s without continue-on-error:\n%s", file, step)
			}
		}
		if readers == 0 {
			t.Fatalf("no step shows %s", file)
		}
		if !strings.Contains(string(b), "\n            "+file+"\n") {
			t.Errorf("%s is not uploaded", file)
		}
	}
}

// The step summary holds the counts, the list's ID and depth and the first 20 candidates; the
// script is run as the workflow has it, on a file as publish writes it.
func TestWorkflowOverlayCandidatesSummary(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, step, ok := strings.Cut(string(b), "\n      - name: Overlay candidates\n")
	if !ok {
		t.Fatal("no Overlay candidates step")
	}
	_, script, ok := strings.Cut(step, "<<'PY' >> \"$GITHUB_STEP_SUMMARY\"\n")
	script, _, ok2 := strings.Cut(script, "\n          PY\n")
	if !ok || !ok2 {
		t.Fatal("cannot find the step's script")
	}
	script = strings.TrimPrefix(strings.ReplaceAll(script, "\n          ", "\n"), "          ")
	run := func(dir string) string {
		cmd := exec.Command(python, "-I", "-c", script)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	dir := t.TempDir()
	if got := run(dir); !strings.Contains(got, "No overlay candidates") {
		t.Errorf("without a file: %q", got)
	}
	cands := feed.Candidates{Prominence: feed.ProminenceInfo{Source: "tranco", List: "AB12C", ListDate: "2026-12-06", Top: 100000}}
	for i := range 25 {
		r := feed.CandidateRemote{URL: "https://mcp.example.com/mcp", Auth: "none"}
		if i < 3 {
			r.Auth, r.IssuerHost = "oauth", fmt.Sprintf("auth%02d.example.com", i)
		}
		cands.Candidates = append(cands.Candidates, feed.Candidate{Domain: fmt.Sprintf("d%02d.com", i),
			Servers: []feed.CandidateServer{{Name: "com.example/x", Remotes: []feed.CandidateRemote{r}}}})
	}
	if err := writeJSON(filepath.Join(dir, "data", "overlay-candidates.json"), cands); err != nil {
		t.Fatal(err)
	}
	got := run(dir)
	for _, want := range []string{"25 domains, 3 with OAuth (tranco list AB12C of 2026-12-06, top 100000)",
		"| d00.com | 1 | auth00.example.com |", "| d19.com | 1 |  |"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if strings.Contains(got, "d20.com") {
		t.Errorf("more than 20 candidates: %s", got)
	}
}

// A re-run keeps run_id: without the attempt the save is refused, and a restore key naming only the
// run would prefix-match that run's older attempts ahead of newer runs' entries.
func TestWorkflowCacheKeysNameTheAttempt(t *testing.T) {
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	// The readings are cached sealed; the former cache, which held them in the clear, is only
	// restored (workflow_test.go): its prefix is not a prefix of the sealed one's.
	for _, c := range []struct {
		file, name string
		saves      int
	}{{"readings.sealed", "sealed-readings", 1}, {"readings.json", "readings", 0}, {"prominence.json", "prominence", 1}} {
		name := c.name
		found := map[string]int{}
		for _, step := range strings.Split(string(b), "\n      - ") {
			if !strings.Contains(step, "path: data/"+c.file+"\n") || !strings.Contains(step, "uses: actions/cache/") {
				continue
			}
			// A fragment holding several steps would let one step's lines answer for another's.
			if strings.Count(step, "uses:") != 1 {
				t.Fatalf("cannot tell the workflow's steps apart:\n%s", step)
			}
			for _, action := range []string{"restore", "save"} {
				if strings.Contains(step, "uses: actions/cache/"+action+"@") {
					found[action]++
				}
			}
			if !strings.Contains(step, "\n          key: "+name+"-${{ github.run_id }}-${{ github.run_attempt }}\n") {
				t.Errorf("%s cache key does not name the attempt:\n%s", name, step)
			}
		}
		if found["restore"] != 1 || found["save"] != c.saves {
			t.Fatalf("want one restore and one save step for %s, found %v", name, found)
		}
	}
}

// publish leaves the declined domains out of the candidates, which name the list and hold no ranks;
// a declined file it cannot use declines nothing and does not stop the publication.
func TestPublishOverlayCandidates(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	now := time.Now().UTC()
	var entries []registry.Entry
	var rs []reading.Reading
	for _, d := range []string{"declined-co", "kept-co"} {
		u := "https://mcp." + d + ".com/mcp"
		entries = append(entries, registry.Entry{Name: "com." + d + "/mcp", Version: "1.0.0", Status: "active",
			Remotes: []registry.Remote{{Type: "streamable-http", URL: u}}})
		rs = append(rs, reading.Reading{URL: u, At: now.Format(time.RFC3339), Status: 200})
	}
	for name, v := range map[string]any{
		"registry.json": entries,
		"readings.json": rs,
		"prominence.json": prominence.List{Source: prominence.Source, ID: "AB12C", Date: now.Format(time.DateOnly), Top: 100000,
			Ranks: map[string]int{"declined-co.com": 54321, "kept-co.com": 65432}},
		"declined.json": map[string]any{"declined": []overlay.Declined{{Domain: "declined-co.com", Date: "2026-12-08", Reason: "A reseller."}}},
	} {
		if err := writeJSON(path(name), v); err != nil {
			t.Fatal(err)
		}
	}
	args := func(list, declined string) []string {
		return []string{
			"-registry", path("registry.json"), "-overlay", "../../overlay/organisations.json", "-schema", "../../schema/feed.schema.json",
			"-readings", path("readings.json"), "-prominence", list, "-declined", declined,
			"-out", path("public"), "-candidates", path("overlay-candidates.json"), "-platform-candidates", path("platforms.json"), "-namespace-review", path("namespaces.json"), "-github-accounts", path("github-accounts.json"),
			"-history-row", path("history-row.json"),
		}
	}
	read := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	publish := func(declined string) string {
		if err := runPublish(args(path("prominence.json"), declined)); err != nil {
			t.Fatal(err)
		}
		return read(path("overlay-candidates.json"))
	}
	got := publish(path("declined.json"))
	for _, want := range []string{`"list": "AB12C"`, `"top": 100000`, `"domain": "kept-co.com"`, `"name": "com.kept-co/mcp"`,
		`"url": "https://mcp.kept-co.com/mcp"`, `"registrableDomain": "kept-co.com"`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	for _, not := range []string{"declined-co", "54321", "65432", "rank"} {
		if strings.Contains(got, not) {
			t.Errorf("%q in %s", not, got)
		}
	}
	if got := publish(path("no-such-file.json")); !strings.Contains(got, "declined-co.com") {
		t.Errorf("with no declined file: %s", got)
	}
	// A file the schema rejects is not applied in part, and the feed is still published.
	if err := os.WriteFile(path("bad.json"), []byte(`{"declined":[{"domain":"declined-co.com","date":"2026-12-08","reason":"x","extra":1}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := publish(path("bad.json")); !strings.Contains(got, "declined-co.com") {
		t.Errorf("with a bad declined file: %s", got)
	}

	// A run into the same output that has no candidates leaves no earlier run's file behind.
	for name, list := range map[string]*prominence.List{
		"no list":  nil,
		"old list": {Source: prominence.Source, ID: "AB12C", Date: "2026-01-01", Top: 10, Ranks: map[string]int{"kept-co.com": 1}},
	} {
		publish(path("declined.json"))
		p := path(name + ".json")
		if list != nil {
			if err := writeJSON(p, list); err != nil {
				t.Fatal(err)
			}
		}
		if err := runPublish(args(p, path("declined.json"))); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path("overlay-candidates.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the earlier candidates file is still there (%v)", name, err)
		}
	}

	// Only an earlier candidates file is removed, and only by a publish that succeeds.
	publish(path("declined.json"))
	earlier := read(path("overlay-candidates.json"))
	bad := args(path("none.json"), path("declined.json"))
	bad[1] = path("none.json") // -registry
	if err := runPublish(bad); err == nil {
		t.Fatal("published without a registry")
	}
	if got := read(path("overlay-candidates.json")); got != earlier {
		t.Errorf("a failed publish touched the earlier candidates: %q", got)
	}
	if err := os.Mkdir(path("a-directory"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"registry.json", "readings.json", "prominence.json", "declined.json", "a-directory"} {
		a := args(path("none.json"), path("declined.json"))
		a = append(a, "-candidates", path(other))
		if err := runPublish(a); err != nil {
			t.Errorf("-candidates %s: %v", other, err)
		}
		if _, err := os.Stat(path(other)); err != nil {
			t.Errorf("-candidates %s was removed: %v", other, err)
		}
	}
}
