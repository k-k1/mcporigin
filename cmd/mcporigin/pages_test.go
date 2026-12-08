package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Before a deploy the series is held to the production deployment's own files too, so that a
// custom domain still serving the series before cannot let a published row be replaced.
func TestHistoryVerifyDeployment(t *testing.T) {
	oldWait, oldTransport := historyRetryWait, historyTransport
	historyRetryWait = 0
	t.Cleanup(func() { historyRetryWait, historyTransport = oldWait, oldTransport })
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "acct")
	t.Setenv("CLOUDFLARE_API_TOKEN", "s3cret")

	one := encodedHistory(t, "2026-12-06T03:17:00Z")
	two := encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z")
	// What a run whose custom domain still serves one row would build.
	built := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(built, encodedHistory(t, "2026-12-06T03:17:00Z", "2026-12-08T03:17:00Z"), 0o644); err != nil {
		t.Fatal(err)
	}

	deployment := func(id, status string) string {
		return fmt.Sprintf(`{"id":%q,"url":"https://%s.mcporigin.pages.dev","environment":"production","latest_stage":{"name":"deploy","status":%q}}`, id, id, status)
	}
	project := func(canonical, latest string) string {
		return fmt.Sprintf(`{"success":true,"result":{"subdomain":"mcporigin.pages.dev","canonical_deployment":%s,"latest_deployment":%s}}`, canonical, latest)
	}
	good := project(deployment("aaa", "success"), deployment("aaa", "success"))

	type answer struct {
		status int
		body   string
	}
	for name, tc := range map[string]struct {
		api, series, info answer
		want              string
	}{
		"the same series":     {api: answer{200, good}, series: answer{200, string(one)}},
		"none yet":            {api: answer{200, good}, series: answer{404, ""}, info: answer{200, "{}"}},
		"a row it would drop": {api: answer{200, good}, series: answer{200, string(two)}, want: "would change"},
		"nothing served":      {api: answer{200, good}, series: answer{404, ""}, info: answer{404, ""}, want: "HTTP 404"},
		"unreadable series":   {api: answer{200, good}, series: answer{302, ""}, want: "HTTP 302"},
		"the API refuses":     {api: answer{403, "s3cret"}, want: "HTTP 403"},
		"the API is down":     {api: answer{500, ""}, want: "HTTP 500"},
		"no deployment":       {api: answer{200, project("null", "null")}, want: "no production deployment"},
		"a failed one":        {api: answer{200, project(deployment("aaa", "failure"), "null")}, want: "not a successful one"},
		"one under way":       {api: answer{200, project(deployment("aaa", "success"), deployment("bbb", "active"))}, want: "under way"},
		"another host":        {api: answer{200, strings.Replace(good, "aaa.mcporigin.pages.dev", "elsewhere.example", 1)}, want: "unexpected URL"},
	} {
		historyTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
			var a answer
			auth := r.Header.Get("Authorization")
			switch {
			case r.URL.Host == "api.cloudflare.com":
				if r.URL.Path != "/client/v4/accounts/acct/pages/projects/mcporigin" || auth != "Bearer s3cret" {
					t.Errorf("%s: the API was asked %s", name, r.URL.Path)
				}
				a = tc.api
			case auth != "":
				t.Errorf("%s: the token was sent to %s", name, r.URL.Host)
			case r.URL.Host == "mcporigin.dev":
				a = answer{200, string(one)}
			case r.URL.Host == "aaa.mcporigin.pages.dev" && r.URL.Path == "/v0/history.json":
				a = tc.series
			case r.URL.Host == "aaa.mcporigin.pages.dev" && r.URL.Path == "/v0/origin.json":
				a = tc.info
			default:
				t.Errorf("%s: asked %s", name, r.URL)
			}
			rec := httptest.NewRecorder()
			rec.WriteHeader(a.status)
			_, _ = io.WriteString(rec, a.body)
			return rec.Result(), nil
		})
		err := runHistory(context.Background(), []string{"-verify", built, "-pages-project", "mcporigin"})
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		case err != nil && (strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "acct")):
			t.Errorf("%s: the error names a secret: %v", name, err)
		}
	}
}
