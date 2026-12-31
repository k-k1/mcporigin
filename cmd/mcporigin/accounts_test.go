package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
)

func accountPool(names ...string) feed.AccountCandidates {
	p := feed.AccountCandidates{Prominence: feed.ProminenceInfo{Source: "tranco", List: "AB12C", ListDate: "2026-12-06", Top: 100000}}
	for _, n := range names {
		p.Accounts = append(p.Accounts, feed.AccountCandidate{Account: n, Domains: []feed.AccountDomain{{Domain: n + ".com"}},
			Servers: []feed.AccountServer{{Name: "io.github." + n + "/mcp", Remotes: []feed.AccountRemote{{URL: "https://mcp." + n + ".com/", Auth: "oauth", IssuerHost: n + ".com"}}}}})
	}
	return p
}

// githubFake answers GET /orgs/<account> with what answers has for it: a status, or a body.
func githubFake(t *testing.T, answers map[string]any) (*githubOrgs, *[]string) {
	t.Helper()
	asked := &[]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test" {
			t.Errorf("Authorization %q", got)
		}
		a := strings.TrimPrefix(r.URL.Path, "/orgs/")
		*asked = append(*asked, a)
		switch v := answers[a].(type) {
		case *url.URL:
			http.Redirect(w, r, v.String(), http.StatusMovedPermanently)
		case int:
			w.WriteHeader(v)
		case string:
			fmt.Fprint(w, v)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	g := newGitHubOrgs(srv.URL, "test")
	g.delay = 0
	return g, asked
}

func names(c feed.AccountCandidates) []string {
	var out []string
	for _, a := range c.Accounts {
		out = append(out, a.Account)
	}
	return out
}

func TestVerifiedAccounts(t *testing.T) {
	g, _ := githubFake(t, map[string]any{
		"zeta":    `{"login":"Zeta","is_verified":true}`,
		"plain":   `{"login":"plain","is_verified":false}`,
		"renamed": `{"login":"someone-else","is_verified":true}`,
		"nofield": `{"login":"nofield"}`,
		"broken":  `{`,
		"down":    http.StatusBadGateway,
		"alpha":   `{"login":"alpha","is_verified":true}`,
		"last":    `{"login":"last","is_verified":true}`,
	}) // "person" gets a 404
	var warn strings.Builder
	// A success between failures: never githubMaxFailures in a row.
	pool := accountPool("zeta", "person", "plain", "renamed", "nofield", "broken", "alpha", "down", "last")
	got, err := verifiedAccounts(context.Background(), g, pool, &warn)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"zeta", "alpha", "last"}; !slices.Equal(names(got), want) {
		t.Errorf("verified %v, want %v in the pool's order", names(got), want)
	}
	if want := (feed.GitHubAnswers{Accounts: 9, Organisations: 4, NotOrganisations: 2, Unanswered: 3}); *got.GitHub != want {
		t.Errorf("%+v, want %+v", *got.GitHub, want)
	}
	for _, a := range []string{"nofield", "broken", "down"} {
		if !strings.Contains(warn.String(), "warning: "+a+":") {
			t.Errorf("no warning about %s in %q", a, warn.String())
		}
	}
}

// A refusal, which every further request would get, and a run of failures end the questions; what is
// left counts as unanswered.
func TestVerifiedAccountsStops(t *testing.T) {
	ok := `{"login":"a","is_verified":true}`
	for name, c := range map[string]struct {
		answers map[string]any
		asked   int
	}{
		"rate limit": {map[string]any{"a": ok, "b": http.StatusForbidden}, 2},
		"too many":   {map[string]any{"a": ok, "b": http.StatusTooManyRequests}, 2},
		"bad token":  {map[string]any{"a": ok, "b": http.StatusUnauthorized}, 2},
		"down":       {map[string]any{"a": ok, "b": 500, "c": 502, "d": 503}, 4},
		"bad login":  {map[string]any{"a": ok, "b": `{"login":" ","is_verified":true}`, "c": `{"login":"a/b","is_verified":true}`, "d": `{"login":"\u212aite","is_verified":true}`}, 4},
		"no login":   {map[string]any{"a": ok, "b": `{}`, "c": `null`, "d": `{"login":null,"is_verified":true}`}, 4},
	} {
		g, asked := githubFake(t, c.answers)
		got, err := verifiedAccounts(context.Background(), g, accountPool("a", "b", "c", "d", "e", "f"), &strings.Builder{})
		if err != nil {
			t.Fatal(err)
		}
		if len(*asked) != c.asked {
			t.Errorf("%s: asked %v", name, *asked)
		}
		if want := (feed.GitHubAnswers{Accounts: 6, Organisations: 1, Unanswered: 5}); *got.GitHub != want || len(got.Accounts) != 1 {
			t.Errorf("%s: %+v, want %+v", name, *got.GitHub, want)
		}
	}
}

// A renamed account redirects within GitHub; what the new name is says nothing of the old one. A
// redirect to another origin is not followed, so the token never gets there.
func TestVerifiedAccountsRedirects(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("%s was asked, with Authorization %q", r.URL, r.Header.Get("Authorization"))
	}))
	defer elsewhere.Close()
	away, err := url.Parse(elsewhere.URL + "/orgs/away")
	if err != nil {
		t.Fatal(err)
	}
	g, asked := githubFake(t, map[string]any{
		"old": &url.URL{Path: "/orgs/new"}, "new": `{"login":"new","is_verified":true}`, "away": away})
	got, err := verifiedAccounts(context.Background(), g, accountPool("old", "away"), &strings.Builder{})
	if err != nil {
		t.Fatal(err)
	}
	if want := (feed.GitHubAnswers{Accounts: 2, NotOrganisations: 1, Unanswered: 1}); *got.GitHub != want || len(got.Accounts) != 0 {
		t.Errorf("%+v, want %+v", *got.GitHub, want)
	}
	if !slices.Equal(*asked, []string{"old", "new", "away"}) {
		t.Errorf("asked %v", *asked)
	}
}

// Out of time, what GitHub answered is kept and the rest is unanswered; a cancelled run is an error.
func TestVerifiedAccountsBudget(t *testing.T) {
	pool := accountPool("a", "slow", "c", "d")
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/orgs/a" {
				fmt.Fprint(w, `{"login":"a","is_verified":true}`)
				return
			}
			if cancelled {
				cancel()
			}
			<-r.Context().Done()
		}))
		g := newGitHubOrgs(srv.URL, "test")
		g.delay, g.budget = 0, 500*time.Millisecond
		if cancelled {
			g.budget = time.Minute
		}
		var warn strings.Builder
		got, err := verifiedAccounts(ctx, g, pool, &warn)
		cancel()
		srv.Close()
		if cancelled {
			if err == nil {
				t.Error("a cancelled run gave a list")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if want := (feed.GitHubAnswers{Accounts: 4, Organisations: 1, Unanswered: 3}); *got.GitHub != want || !slices.Equal(names(got), []string{"a"}) {
			t.Errorf("%+v, want %+v", *got.GitHub, want)
		}
		if !strings.Contains(warn.String(), "out of time after 500ms; 3 accounts") {
			t.Errorf("warnings %q", warn.String())
		}
	}
}

func TestAccounts(t *testing.T) {
	g, asked := githubFake(t, map[string]any{"zeta": `{"login":"zeta","is_verified":true}`})
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.json")
	run := func(input any) error {
		t.Helper()
		if err := writeJSON(in, input); err != nil {
			t.Fatal(err)
		}
		return accounts(context.Background(), g, in, out)
	}
	read := func() feed.AccountCandidates {
		t.Helper()
		var c feed.AccountCandidates
		if err := readJSON(out, &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	if err := run(accountPool("zeta", "person")); err != nil {
		t.Fatal(err)
	}
	good := read()
	if !slices.Equal(names(good), []string{"zeta"}) || good.GitHub.NotOrganisations != 1 {
		t.Errorf("%+v", good)
	}
	// What is not publish's list is refused before GitHub is asked, and nothing of the run before is
	// left to pass for this one's: a missing file, null, no accounts, no source, this command's output.
	*asked = nil
	for name, input := range map[string]any{
		"null": nil, "no accounts": feed.AccountCandidates{Prominence: good.Prominence},
		"no source": feed.AccountCandidates{Accounts: good.Accounts}, "its own output": good, "missing": "",
		"a null account": accountPool(""), "no account's name": accountPool("a/b"), "one twice": accountPool("zeta", "Zeta"),
		"a letter that folds to ASCII": accountPool("\u212aite"),
	} {
		if err := writeJSON(out, good); err != nil {
			t.Fatal(err)
		}
		var err error
		if name == "missing" {
			err = accounts(context.Background(), g, filepath.Join(dir, "none.json"), out)
		} else {
			err = run(input)
		}
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: the earlier candidates are still there (%v)", name, err)
		}
	}
	if len(*asked) != 0 {
		t.Errorf("asked %v", *asked)
	}
	// None to ask about is a list too.
	if err := run(feed.AccountCandidates{Prominence: good.Prominence, Accounts: []feed.AccountCandidate{}}); err != nil {
		t.Fatal(err)
	}
	if c := read(); c.Accounts == nil || *c.GitHub != (feed.GitHubAnswers{}) {
		t.Errorf("%+v", c)
	}
}

// The script is run as the workflow has it, on a file as the accounts command writes it.
func TestWorkflowAccountCandidatesSummary(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no python3")
	}
	b, err := os.ReadFile("../../.github/workflows/readings.yml")
	if err != nil {
		t.Fatal(err)
	}
	_, step, ok := strings.Cut(string(b), "\n      - name: GitHub account candidates\n")
	_, script, ok1 := strings.Cut(step, "<<'PY' >> \"$GITHUB_STEP_SUMMARY\"\n")
	script, _, ok2 := strings.Cut(script, "\n          PY\n")
	if !ok || !ok1 || !ok2 {
		t.Fatal("cannot find the step's script")
	}
	script = strings.TrimPrefix(strings.ReplaceAll(script, "\n          ", "\n"), "          ")
	dir := t.TempDir()
	run := func() string {
		cmd := exec.Command(python, "-I", "-c", script)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if got := run(); !strings.Contains(got, "No GitHub account candidates") {
		t.Errorf("without a file: %q", got)
	}
	var in []string
	for i := range 22 {
		in = append(in, fmt.Sprintf("org%02d", i))
	}
	c := accountPool(in...)
	c.Accounts[1].Domains = []feed.AccountDomain{{Domain: "stripe.com", Organisation: "stripe"}}
	c.Accounts[2].Servers[0].Remotes[0].IssuerHost = "www.x|`<b>\n.example.com"
	c.GitHub = &feed.GitHubAnswers{Accounts: 245, Organisations: 112, NotOrganisations: 133}
	write := func() {
		if err := writeJSON(filepath.Join(dir, "data", "account-candidates.json"), c); err != nil {
			t.Fatal(err)
		}
	}
	write()
	got := run()
	for _, want := range []string{"22 verified organisations of 245 accounts (tranco list AB12C of 2026-12-06, top 100000)",
		"| [org00](https://github.com/org00) | `org00.com` | 1 | `org00.com` |", "| `stripe.com` (`stripe`) |",
		"| `org02.com` | 1 | `www.x<b>.example.com` |", "[org19]"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	if strings.Contains(got, "org20") || strings.Contains(got, "Incomplete") {
		t.Errorf("%s", got)
	}
	c.GitHub.Unanswered = 7
	write()
	if got := run(); !strings.Contains(got, "**Incomplete**: GitHub gave no answer about 7 accounts.") {
		t.Errorf("%s", got)
	}
}
