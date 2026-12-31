package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
		case int:
			w.WriteHeader(v)
		case string:
			fmt.Fprint(w, v)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &githubOrgs{base: srv.URL, http: srv.Client(), token: "test"}, asked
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

func TestRunAccounts(t *testing.T) {
	g, _ := githubFake(t, map[string]any{"zeta": `{"login":"zeta","is_verified":true}`})
	t.Setenv("GITHUB_TOKEN", "test")
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.json")
	if err := runAccounts(context.Background(), []string{"-in", in, "-out", out, "-api", g.base}); err == nil {
		t.Error("no error without the accounts file")
	}
	if err := writeJSON(in, accountPool("zeta", "person")); err != nil {
		t.Fatal(err)
	}
	if err := runAccounts(context.Background(), []string{"-in", in, "-out", out, "-api", g.base + "/"}); err != nil {
		t.Fatal(err)
	}
	var got feed.AccountCandidates
	if err := readJSON(out, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names(got), []string{"zeta"}) || got.GitHub.NotOrganisations != 1 {
		t.Errorf("%+v", got)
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
	if got := run(); !strings.Contains(got, "No GitHub account candidates file") {
		t.Errorf("without a file: %q", got)
	}
	var in []string
	for i := range 22 {
		in = append(in, fmt.Sprintf("org%02d", i))
	}
	c := accountPool(in...)
	c.Accounts[1].Domains = []feed.AccountDomain{{Domain: "stripe.com", Organisation: "stripe"}}
	c.GitHub = &feed.GitHubAnswers{Accounts: 245, Organisations: 112, NotOrganisations: 133}
	write := func() {
		if err := writeJSON(filepath.Join(dir, "data", "account-candidates.json"), c); err != nil {
			t.Fatal(err)
		}
	}
	write()
	got := run()
	for _, want := range []string{"22 verified organisations of 245 accounts (tranco list AB12C of 2026-12-06, top 100000)",
		"| [org00](https://github.com/org00) | org00.com | 1 | org00.com |", "| stripe.com (stripe) |", "[org19]"} {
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
