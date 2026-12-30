package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/approvals"
	"github.com/k-k1/mcporigin/internal/feed"
)

func TestApprovalsCommand(t *testing.T) {
	oldWait, oldDelay := historyRetryWait, registryDelay
	historyRetryWait, registryDelay = 0, 0
	t.Cleanup(func() { historyRetryWait, registryDelay = oldWait, oldDelay })
	now := time.Now().UTC()
	today := now.Format(time.DateOnly)

	// name is server i's; its tier in the publication is tiers[i].
	name := func(i int) string { return fmt.Sprintf("example.s%d/mcp", i) }
	file := func(i int) string { return fmt.Sprintf("example.s%d--mcp.json", i) }
	// setup publishes the servers, all shortlisted, and approves the first n of them.
	setup := func(t *testing.T, at time.Time, n int, tiers ...string) (public, repo string) {
		t.Helper()
		var servers []feed.Server
		sl := &feed.Shortlist{}
		for i, tier := range tiers {
			url := fmt.Sprintf("https://s%d.example/mcp", i)
			r := feed.RemoteOrigin{URL: url, Tier: tier, ReadAt: at.Format(time.RFC3339)}
			switch tier {
			case "first-party":
				r.RelativeTo = &feed.RelativeTo{Domain: fmt.Sprintf("s%d.example", i)}
			case "warning":
				r.WarningBy = "issuer"
			case "unconfirmed":
				r.UnconfirmedBy = "issuer-unknown"
			}
			servers = append(servers, feed.Server{
				Server: feed.ServerJSON{Name: name(i), Version: "1", Remotes: []feed.RemoteJSON{{Type: "streamable-http", URL: url}}},
				Meta: feed.ServerMeta{Official: feed.Official{Status: "active"},
					Origin: feed.Origin{Name: name(i), Version: "1", Remotes: []feed.RemoteOrigin{r}}},
			})
			sl.Servers = append(sl.Servers, feed.ShortlistItem{Name: name(i), Version: "1", Remotes: []feed.ShortlistRemote{}})
		}
		public = filepath.Join(t.TempDir(), "public")
		info := feed.Info{SchemaVersion: feed.SchemaVersion, SpecVersion: feed.SpecVersion, GeneratedAt: at.Format(time.RFC3339),
			Overlay: feed.OverlayInfo{SHA256: strings.Repeat("ab", 32)}, License: feed.DataLicense, Source: feed.DataSource}
		if err := feed.WriteWith(public, servers, info, 100, nil, sl); err != nil {
			t.Fatal(err)
		}
		repo = t.TempDir()
		files := map[string]string{"organization.json": `{"id":"mcporigin"}`}
		for i := range n {
			files["mcp/"+file(i)] = fmt.Sprintf(`{"serverId":%q,"date":"2026-12-01","version":"1"}`, name(i))
		}
		writeFiles(t, repo, files)
		return public, repo
	}
	reg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var i int
		if _, err := fmt.Sscanf(r.URL.Path, "/v0/servers/example.s%d/mcp/versions/latest", &i); err != nil || r.URL.Query().Get("include_deleted") != "true" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `{"server":{"name":%q,"version":"1","remotes":[{"type":"streamable-http","url":"https://s%d.example/mcp"},{"type":"sse","url":"https://s%d.example/sse"}]},
			"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}}`, name(i), i, i)
	}))
	defer reg.Close()
	run := func(public, repo string, args ...string) (string, error) {
		var out bytes.Buffer
		err := runApprovals(context.Background(), append([]string{"-overlay", filepath.Join("..", "..", "overlay", "organisations.json"), "-repo", repo, "-feed", public, "-registry", reg.URL}, args...), &out)
		return out.String(), err
	}
	approved := func(t *testing.T, repo string) []string {
		t.Helper()
		files, err := os.ReadDir(filepath.Join(repo, "mcp"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		var out []string
		for _, f := range files {
			out = append(out, f.Name())
		}
		return out
	}

	t.Run("write", func(t *testing.T) {
		public, repo := setup(t, now, 2, "first-party", "warning", "first-party")
		out, err := run(public, repo)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Withdraw: 1\n  example.s1/mcp: https://s1.example/mcp is warning (issuer)", "example.s2/mcp 1 (relative to s2.example)\n    not read, covered by its origin: https://s2.example/sse\n"} {
			if !strings.Contains(out, want) {
				t.Errorf("the plan lacks %q:\n%s", want, out)
			}
		}
		if got := approved(t, repo); !slices.Equal(got, []string{file(0), file(1)}) {
			t.Fatalf("changed without --write: %v", got)
		}
		if _, err := run(public, repo, "-write"); err != nil {
			t.Fatal(err)
		}
		if got := approved(t, repo); !slices.Equal(got, []string{file(0)}) {
			t.Fatalf("after --write: %v", got)
		}
		if _, err := run(public, repo, "-write", "-add"); err != nil {
			t.Fatal(err)
		}
		if got := approved(t, repo); !slices.Equal(got, []string{file(0), file(2)}) {
			t.Fatalf("after --write --add: %v", got)
		}
		b, err := os.ReadFile(filepath.Join(repo, "mcp", file(2)))
		want := fmt.Sprintf("{\n  \"serverId\": \"example.s2/mcp\",\n  \"date\": %q,\n  \"version\": \"1\"\n}\n", today)
		if err != nil || string(b) != want {
			t.Errorf("got %s, %v, want %s", b, err, want)
		}
		if _, err := run(public, repo, "-write", "-withdraw", name(0)); err != nil {
			t.Fatal(err)
		}
		if got := approved(t, repo); !slices.Equal(got, []string{file(2)}) {
			t.Errorf("after --withdraw: %v", got)
		}
	})

	t.Run("report", func(t *testing.T) {
		report := filepath.Join(t.TempDir(), "report.txt")
		for tier, want := range map[string]string{
			"warning":     "withdraw example.s0/mcp: https://s0.example/mcp is warning (issuer)\n",
			"first-party": "",
		} {
			public, repo := setup(t, now, 1, tier, "first-party")
			if _, err := run(public, repo, "-report", report); err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(report); err != nil || string(b) != want {
				t.Errorf("%s: the report is %q, %v", tier, b, err)
			}
		}
		got := approvalsReport(&approvals.Plan{Decide: []approvals.Item{{Name: "a.b/mcp", Reason: "it is `odd`\nwithdraw c.d/mcp: x"}}})
		if want := "decide a.b/mcp: it is 'odd' withdraw c.d/mcp: x\n"; got != want {
			t.Errorf("a reason leaves its line: %q", got)
		}
	})

	t.Run("served", func(t *testing.T) {
		public, repo := setup(t, now, 1, "warning")
		s := httptest.NewServer(http.FileServer(http.Dir(public)))
		defer s.Close()
		if out, err := run(s.URL, repo); err != nil || !strings.Contains(out, "Withdraw: 1\n") {
			t.Errorf("%v\n%s", err, out)
		}
	})

	t.Run("state", func(t *testing.T) {
		state := filepath.Join(t.TempDir(), "state.json")
		var repo string
		for i := range 3 {
			var public string
			if public, repo = setup(t, now.Add(time.Duration(i-3)*time.Hour), 1, "unconfirmed"); i > 0 {
				b, err := os.ReadFile(state)
				if err != nil || !strings.Contains(string(b), fmt.Sprintf(`"readings": %d`, i)) {
					t.Fatalf("run %d: %s, %v", i, b, err)
				}
			}
			// Without --write the approval stays, and so does the count, for the next run.
			if i == 2 {
				for range 2 {
					if out, err := run(public, repo, "-state", state); err != nil || !strings.Contains(out, "Withdraw: 1\n") {
						t.Fatalf("the withdrawal is not proposed again: %v\n%s", err, out)
					}
				}
			}
			if _, err := run(public, repo, "-state", state, "-write"); err != nil {
				t.Fatal(err)
			}
			if i < 2 && len(approved(t, repo)) != 1 {
				t.Fatalf("withdrawn after %d readings", i+1)
			}
		}
		if got := approved(t, repo); len(got) != 0 {
			t.Errorf("not withdrawn after 3 readings: %v", got)
		}
		if b, err := os.ReadFile(state); err != nil || strings.TrimSpace(string(b)) != "{}" {
			t.Errorf("the count of a withdrawn approval was kept: %s, %v", b, err)
		}
	})

	t.Run("too many", func(t *testing.T) {
		public, repo := setup(t, now, 11, slices.Repeat([]string{"warning"}, 11)...)
		state := filepath.Join(t.TempDir(), "state.json")
		if _, err := run(public, repo, "-write", "-state", state); err == nil || len(approved(t, repo)) != 11 {
			t.Errorf("11 of 11 approvals were withdrawn: %v", err)
		}
		if _, err := os.Stat(state); err == nil {
			t.Error("a refused run kept its counts")
		}
		// One a person decided is not one of ours.
		if _, err := run(public, repo, "-withdraw", name(0)); err != nil {
			t.Error(err)
		}
		if _, err := run(public, repo, "-write", "-max-withdraw", "11"); err != nil || len(approved(t, repo)) != 0 {
			t.Errorf("--max-withdraw does not allow them: %v", err)
		}
	})

	t.Run("refused", func(t *testing.T) {
		for name, c := range map[string]struct {
			at    time.Time
			files map[string]string
			args  []string
		}{
			"old publication":      {now.Add(-73 * time.Hour), nil, nil},
			"another organization": {now, map[string]string{"organization.json": `{"id":"theia"}`}, nil},
			"other fields":         {now, map[string]string{"mcp/" + file(0): `{"serverId":"example.s0/mcp","date":"2026-12-01","version":"1","config":{}}`}, nil},
			"misnamed file":        {now, map[string]string{"mcp/x.json": `{"serverId":"example.s0/mcp","date":"2026-12-01","version":"1"}`}, nil},
			"not approved":         {now, nil, []string{"-withdraw", "example.none/mcp"}},
			"Registry unreadable":  {now, map[string]string{"mcp/example.none--mcp.json": `{"serverId":"example.none/mcp","date":"2026-12-01","version":"1"}`}, nil},
			"no publication":       {now, nil, []string{"-feed", t.TempDir()}},
		} {
			t.Run(name, func(t *testing.T) {
				public, repo := setup(t, c.at, 1, "warning")
				writeFiles(t, repo, c.files)
				if _, err := run(public, repo, append([]string{"-write"}, c.args...)...); err == nil {
					t.Error("it was not refused")
				}
				if !slices.Contains(approved(t, repo), file(0)) {
					t.Error("an approval was withdrawn")
				}
			})
		}
	})

	t.Run("mixed shortlist", func(t *testing.T) {
		public, repo := setup(t, now, 0, "first-party")
		p := filepath.Join(public, filepath.FromSlash(feed.ShortlistFile))
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var sl feed.Shortlist
		if err := json.Unmarshal(b, &sl); err != nil {
			t.Fatal(err)
		}
		sl.Info.GeneratedAt = now.Add(-24 * time.Hour).Format(time.RFC3339)
		if b, err = json.Marshal(sl); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, public, map[string]string{feed.ShortlistFile: string(b)})
		if _, err := run(public, repo); err == nil {
			t.Error("a shortlist of another publication is used")
		}
	})
}
