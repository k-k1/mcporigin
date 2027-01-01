package judge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

const matchOverlay = `{
 "organisations": [
  {"id":"cloudco","name":"Cloudco","domains":["cloudco.com","cloudco.dev"],"brands":[{"term":"Cloudco"}],"evidence":[{"date":"2027-01-01","note":"x"}]},
  {"id":"mailco","name":"Mailco","domains":["mailco.com"],"brands":[{"term":"Mailco"}],"evidence":[{"date":"2027-01-01","note":"x"}]}
 ],
 "delegatedIdentityProviders": [
  {"id":"loginco","name":"Loginco","domains":["loginco.com","login.cloudco.com","mcp.cloudco.dev"],"evidence":[{"date":"2027-01-01","note":"x"}]}
 ],
 "sharedPlatforms": [
  {"id":"apps","name":"Apps","domains":["apps.example"],"evidence":[{"date":"2027-01-01","note":"x"}]},
  {"id":"cloudco-accounts","name":"Cloudco accounts","domains":["cloudco.dev"],"own":["mcp.cloudco.dev"],"evidence":[{"date":"2027-01-01","note":"x"}]},
  {"id":"paths","name":"Paths","kind":"pathAccount","namespace":"ai.paths","host":"server.paths.ai","own":["@paths"],"evidence":[{"date":"2027-01-01","note":"x"}]},
  {"id":"ips","name":"IPs","kind":"ipWildcard","domains":["ips.example"],"evidence":[{"date":"2027-01-01","note":"x"}]}
 ],
 "integrators": [
  {"id":"wrapco","name":"Wrapco","namespace":"com.wrapco","own":["wrapco"],"evidence":[{"date":"2027-01-01","note":"x"}]}
 ]
}`

func TestOverlayMatch(t *testing.T) {
	p := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(p, []byte(matchOverlay), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := overlay.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	open := &reading.Reading{Status: 200}
	issuer := func(u string) *reading.Reading { return &reading.Reading{Status: 401, Challenge: true, Issuer: u} }
	for name, c := range map[string]struct {
		server, url string
		rd          *reading.Reading
		want        OverlayMatch
	}{
		"nothing listed":                                  {"com.example/mcp", "https://mcp.example.com/mcp", open, OverlayMatch{}},
		"an organisation's own server":                    {"com.cloudco/mcp", "https://mcp.cloudco.com/mcp", open, OverlayMatch{Organisation: true}},
		"an organisation's, not read: O is unknown":       {"com.cloudco/mcp", "https://mcp.cloudco.com/mcp", nil, OverlayMatch{}},
		"named for an organisation: C fails, O is n/a":    {"com.example/cloudco", "https://mcp.example.com/mcp", open, OverlayMatch{}},
		"a platform's customer":                           {"com.example/mcp", "https://x.apps.example/mcp", open, OverlayMatch{SharedPlatform: true}},
		"a platform's domain itself":                      {"com.example/mcp", "https://apps.example/mcp", open, OverlayMatch{SharedPlatform: true}},
		"a platform of the PSL only":                      {"com.example/mcp", "https://x.vercel.app/mcp", open, OverlayMatch{}},
		"an IP wildcard name":                             {"com.example/mcp", "https://1-2-3-4.ips.example/mcp", open, OverlayMatch{SharedPlatform: true}},
		"a customer's name on an organisation's domain":   {"com.example/mcp", "https://x.cloudco.dev/mcp", open, OverlayMatch{SharedPlatform: true}},
		"a host the organisation keeps there":             {"com.cloudco/mcp", "https://mcp.cloudco.dev/mcp", open, OverlayMatch{Organisation: true}},
		"an account in the path":                          {"ai.paths/x", "https://server.paths.ai/@x/mcp", open, OverlayMatch{SharedPlatform: true}},
		"the path platform's own account":                 {"ai.paths/x", "https://server.paths.ai/@paths/mcp", open, OverlayMatch{}},
		"another publisher's remote on the path platform": {"com.example/x", "https://server.paths.ai/@x/mcp", open, OverlayMatch{}},
		"no host name: an empty label":                    {"com.example/mcp", "https://x..apps.example/mcp", open, OverlayMatch{}},
		"an integrator's":                                 {"com.wrapco/notes", "https://mcp.wrapco.com/notes", open, OverlayMatch{Integrator: true}},
		"below an integrator's namespace":                 {"com.wrapco.eu/notes", "https://mcp.wrapco.com/notes", open, OverlayMatch{Integrator: true}},
		"an integrator's whose C fails by a brand first":  {"com.wrapco/cloudco", "https://mcp.wrapco.com/c", open, OverlayMatch{Integrator: true}},
		"an integrator's own server":                      {"com.wrapco/wrapco", "https://mcp.wrapco.com/mcp", open, OverlayMatch{}},
		"a listed provider":                               {"com.example/mcp", "https://mcp.example.com/mcp", issuer("https://t.loginco.com"), OverlayMatch{IdentityProvider: true}},
		"a provider not listed: R fails":                  {"com.example/mcp", "https://mcp.example.com/mcp", issuer("https://other.example.net"), OverlayMatch{}},
		"the provider's own server: R passes without it":  {"com.loginco/mcp", "https://mcp.loginco.com/mcp", issuer("https://loginco.com"), OverlayMatch{}},
		"an organisation's, named for another: C fails":   {"com.cloudco/mailco", "https://mcp.cloudco.com/mcp", open, OverlayMatch{Organisation: true}},
		"the organisation ties it before the provider":    {"com.cloudco/mcp", "https://mcp.cloudco.com/mcp", issuer("https://mcp.cloudco.dev"), OverlayMatch{Organisation: true}},
		"the domain ties it before the provider":          {"com.cloudco/mcp", "https://mcp.cloudco.com/mcp", issuer("https://login.cloudco.com"), OverlayMatch{Organisation: true}},
		"own name, below the integrator's namespace":      {"com.wrapco.eu/wrapco", "https://mcp.wrapco.com/mcp", open, OverlayMatch{Integrator: true}},
		"own name, the namespace in another case":         {"com.Wrapco/wrapco", "https://mcp.wrapco.com/mcp", open, OverlayMatch{Integrator: true}},
		"a variable in the host":                          {"com.example/mcp", "https://{x}.apps.example/mcp", nil, OverlayMatch{}},
		"no host":                                         {"com.example/mcp", "https:///mcp", nil, OverlayMatch{}},
		"two lists": {"com.wrapco/notes", "https://x.apps.example/mcp", issuer("https://t.loginco.com"),
			OverlayMatch{SharedPlatform: true, Integrator: true, IdentityProvider: true}},
	} {
		got := Judge(registry.Entry{Name: c.server, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil).Overlay
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
		if got.Any() != (c.want != OverlayMatch{}) {
			t.Errorf("%s: Any is %v", name, got.Any())
		}
	}
	// The cases above are the ones their names say: the same flags could come from other results.
	for name, c := range map[string]struct {
		server, url, issuer, o, c, match string
	}{
		"C fails, O is n/a":              {"com.example/cloudco", "https://mcp.example.com/mcp", "", NA, Fail, ""},
		"C fails, O passes":              {"com.cloudco/mailco", "https://mcp.cloudco.com/mcp", "", Pass, Fail, ""},
		"organisation before provider":   {"com.cloudco/mcp", "https://mcp.cloudco.com/mcp", "https://mcp.cloudco.dev", Pass, Pass, "organisation"},
		"same domain before provider":    {"com.cloudco/mcp", "https://mcp.cloudco.com/mcp", "https://login.cloudco.com", Pass, Pass, "sameDomain"},
		"the provider's own, one domain": {"com.loginco/mcp", "https://mcp.loginco.com/mcp", "https://loginco.com", NA, Pass, "sameDomain"},
	} {
		rd := open
		if c.issuer != "" {
			rd = issuer(c.issuer)
		}
		f := Judge(registry.Entry{Name: c.server, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, rd, nil).Facts
		if f.O.Result != c.o || f.C.Result != c.c || f.R.Match != c.match {
			t.Errorf("%s: O %s, C %s, R by %q; want %s, %s, %q", name, f.O.Result, f.C.Result, f.R.Match, c.o, c.c, c.match)
		}
	}
}
