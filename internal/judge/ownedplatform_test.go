package judge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// Two organisations that hand out names under their own domain, one in each form, and a third
// whose brand a customer can imitate.
const ownedPlatformOverlay = `{
 "organisations": [
  {"id":"cloudco","name":"Cloudco","domains":["cloudco.com"],"brands":[{"term":"Cloudco"}],"evidence":[{"date":"2026-12-08","note":"x"}]},
  {"id":"formco","name":"Formco","domains":["formco.com"],"brands":[{"term":"Formco"}],"evidence":[{"date":"2026-12-08","note":"x"}]},
  {"id":"notion","name":"Notion","domains":["notion.com"],"brands":[{"term":"Notion"}],"evidence":[{"date":"2026-12-08","note":"x"}]}
 ],
 "delegatedIdentityProviders": [],
 "sharedPlatforms": [
  {"id":"cloudco-search","name":"Cloudco Search","domains":["search.ai.cloudco.com"],"evidence":[{"date":"2026-12-08","note":"x"}]},
  {"id":"formco-accounts","name":"Formco accounts","domains":["formco.com","fast.formco.com"],"own":["www.formco.com","api.formco.com","api.eu.formco.com"],"evidence":[{"date":"2026-12-08","note":"x"}]}
 ]
}`

func ownedPlatforms(t *testing.T) *overlay.Overlay {
	t.Helper()
	p := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(p, []byte(ownedPlatformOverlay), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := overlay.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

func TestOwnedPlatformRegistrable(t *testing.T) {
	ov := ownedPlatforms(t)
	for host, want := range map[string]string{
		// A zone below the organisation's domain: only what is below it is handed out.
		"cloudco.com":                            "cloudco.com",
		"mcp.cloudco.com":                        "cloudco.com",
		"ai.cloudco.com":                         "cloudco.com",
		"search.ai.cloudco.com":                  "cloudco.com",
		"abc.search.ai.cloudco.com":              "abc.search.ai.cloudco.com",
		"mcp.abc.search.ai.cloudco.com":          "abc.search.ai.cloudco.com",
		"ABC.Search.AI.Cloudco.com.":             "abc.search.ai.cloudco.com",
		"abc.search.ai.cloudco.com..":            "",
		"notsearch.ai.cloudco.com":               "cloudco.com",
		"abc.search.ai.cloudco.com.evil.example": "evil.example",
		// Names handed out directly below the domain: only the apex and the listed hosts are
		// the organisation's. A listed host is that host alone.
		"formco.com":          "formco.com",
		"www.formco.com":      "formco.com",
		"api.formco.com":      "formco.com",
		"api.eu.formco.com":   "formco.com",
		"acme.formco.com":     "acme.formco.com",
		"mcp.acme.formco.com": "acme.formco.com",
		"x.api.formco.com":    "api.formco.com",
		"eu.formco.com":       "eu.formco.com",
		// A zone inside such a domain gives each customer there its own.
		"fast.formco.com":      "formco.com",
		"acme.fast.formco.com": "acme.fast.formco.com",
	} {
		if got := Registrable(ov, host); got != want {
			t.Errorf("Registrable(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestOwnedPlatformFacts(t *testing.T) {
	ov := ownedPlatforms(t)
	noAuth := &reading.Reading{Status: 200}
	for _, c := range []struct {
		what, name, url, website string
		rd                       *reading.Reading
		r, o, cFact, l, tier     string
		relativeTo               string
	}{
		// A zone below the domain.
		{"zone, the organisation's host", "com.cloudco.mcp/mcp", "https://docs.mcp.cloudco.com/mcp", "",
			oauth("https://docs.mcp.cloudco.com"), Pass, Pass, Pass, Pass, TierFirstParty, "Cloudco"},
		{"zone, a customer's host", "com.example/search", "https://abc.search.ai.cloudco.com/mcp", "",
			noAuth, NA, NA, Pass, Pass, TierUnconfirmed, ""},
		{"zone, a customer's host named for the organisation", "com.example/cloudco", "https://abc.search.ai.cloudco.com/mcp", "",
			noAuth, NA, NA, Fail, Pass, TierThirdParty, ""},
		{"zone, a customer's own namespace", "com.cloudco.ai.search.abc/x", "https://abc.search.ai.cloudco.com/mcp", "",
			noAuth, NA, NA, Pass, Pass, TierUnconfirmed, ""},
		{"zone, the organisation's namespace on a customer's host", "com.cloudco/x", "https://abc.search.ai.cloudco.com/mcp", "",
			noAuth, NA, Fail, Pass, Pass, TierUnconfirmed, ""},
		{"zone, another customer's issuer", "com.example/x", "https://abc.search.ai.cloudco.com/mcp", "",
			oauth("https://def.search.ai.cloudco.com"), Fail, NA, Pass, Pass, TierWarning, ""},
		{"zone, a customer imitating a brand", "com.example/x", "https://notion-login.search.ai.cloudco.com/mcp", "",
			noAuth, NA, NA, Pass, Fail, TierWarning, ""},
		{"zone, a websiteUrl on a customer's host", "com.example/x", "https://mcp.example.com/mcp", "https://abc.search.ai.cloudco.com/",
			noAuth, NA, NA, Pass, Pass, TierFirstParty, "example.com"},
		{"zone, a websiteUrl on the organisation's host", "com.example/x", "https://mcp.example.com/mcp", "https://docs.cloudco.com/",
			noAuth, NA, NA, Fail, Pass, TierThirdParty, ""},
		// Names directly below the domain.
		{"hosts, the organisation's host", "com.formco/mcp", "https://api.eu.formco.com/mcp", "",
			oauth("https://api.formco.com"), Pass, Pass, Pass, Pass, TierFirstParty, "Formco"},
		{"hosts, a customer's host", "com.example/forms", "https://acme.formco.com/mcp", "",
			noAuth, NA, NA, Pass, Pass, TierUnconfirmed, ""},
		{"hosts, a customer's host named for the organisation", "com.example/formco", "https://acme.formco.com/mcp", "",
			noAuth, NA, NA, Fail, Pass, TierThirdParty, ""},
		{"hosts, the organisation's namespace on a customer's host", "com.formco/x", "https://acme.formco.com/mcp", "",
			noAuth, NA, Fail, Pass, Pass, TierUnconfirmed, ""},
		{"hosts, a customer's own namespace", "com.formco.acme/x", "https://acme.formco.com/mcp", "",
			noAuth, NA, NA, Pass, Pass, TierUnconfirmed, ""},
		{"hosts, a customer's server with the organisation's issuer", "com.example/x", "https://acme.formco.com/mcp", "",
			oauth("https://api.formco.com"), Fail, Fail, Pass, Pass, TierWarning, ""},
		{"hosts, the organisation's server with a customer's issuer", "com.formco/x", "https://api.formco.com/mcp", "",
			oauth("https://acme.formco.com"), Fail, Fail, Pass, Pass, TierWarning, ""},
		{"hosts, a customer imitating a brand", "com.example/x", "https://notion.formco.com/mcp", "",
			noAuth, NA, NA, Pass, Fail, TierWarning, ""},
		{"hosts, a websiteUrl on a customer's page", "com.example/x", "https://mcp.example.com/mcp", "https://acme.formco.com/to/abc",
			noAuth, NA, NA, Pass, Pass, TierFirstParty, "example.com"},
		{"hosts, a websiteUrl on the organisation's host", "com.example/x", "https://mcp.example.com/mcp", "https://www.formco.com/",
			noAuth, NA, NA, Fail, Pass, TierThirdParty, ""},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: "active", WebsiteURL: c.website},
			registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		f := got.Facts
		if f.R.Result != c.r || f.O.Result != c.o || f.C.Result != c.cFact || f.L.Result != c.l ||
			got.Tier != c.tier || got.RelativeTo != c.relativeTo {
			t.Errorf("%s: R %s, O %s, C %s, L %s, tier %s %q; want %s, %s, %s, %s, %s %q", c.what,
				f.R.Result, f.O.Result, f.C.Result, f.L.Result, got.Tier, got.RelativeTo,
				c.r, c.o, c.cFact, c.l, c.tier, c.relativeTo)
		}
	}
}

// H, and so the namespace binding and the read schedule (HostBinds), does not reach from a domain
// of the organisation's to a name it hands out below it; the customer's own namespace does.
func TestOwnedPlatformHost(t *testing.T) {
	ov := ownedPlatforms(t)
	for _, c := range []struct {
		name, d, host string
		binds         bool
	}{
		{"com.cloudco/x", "cloudco.com", "abc.search.ai.cloudco.com", false},
		{"com.cloudco.ai.search/x", "search.ai.cloudco.com", "abc.search.ai.cloudco.com", false},
		{"com.cloudco.ai.search.abc/x", "abc.search.ai.cloudco.com", "abc.search.ai.cloudco.com", true},
		{"com.cloudco.ai.search.abc/x", "abc.search.ai.cloudco.com", "mcp.abc.search.ai.cloudco.com", true},
		{"com.cloudco/x", "cloudco.com", "search.ai.cloudco.com", true},
		{"com.cloudco/x", "cloudco.com", "docs.mcp.cloudco.com", true},
		{"com.formco/x", "formco.com", "acme.formco.com", false},
		{"com.formco/x", "formco.com", "mcp.acme.formco.com", false},
		{"com.formco/x", "formco.com", "api.eu.formco.com", true},
		{"com.formco/x", "formco.com", "x.api.formco.com", false},
		{"com.formco.api/x", "api.formco.com", "x.api.formco.com", false},
		{"com.formco.api/x", "api.formco.com", "api.formco.com", true},
		{"com.formco.fast/x", "fast.formco.com", "acme.fast.formco.com", false},
		{"com.formco.acme/x", "acme.formco.com", "acme.formco.com", true},
		// The other way round: D is a customer's and a host below it is not.
		{"com.formco.eu/x", "eu.formco.com", "api.eu.formco.com", false},
		{"com.formco.eu/x", "eu.formco.com", "eu.formco.com", true},
		{"com.formco.eu/x", "eu.formco.com", "mcp.eu.formco.com", true},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: "active"},
			registry.Remote{Type: "streamable-http", URL: "https://" + c.host + "/mcp"}, ov, &reading.Reading{Status: 200}, nil)
		want, tier, why := Pass, TierFirstParty, ""
		if !c.binds {
			want, tier, why = Fail, TierUnconfirmed, UnconfirmedHost
		} else if OnPlatformAccount(ov, c.host) {
			// The customer's own namespace passes H, on an account (#67).
			tier, why = TierUnconfirmed, UnconfirmedPlatform
		}
		// The brand claim and the look-alike rules do not enter: these names have neither.
		if got.Facts.H.Result != want || got.Tier != tier || got.UnconfirmedBy != why {
			t.Errorf("%s on %s: H %+v, tier %s %s; want %s, %s %s", c.name, c.host, got.Facts.H, got.Tier, got.UnconfirmedBy, want, tier, why)
		}
		if HostBinds(ov, c.host, c.d) != c.binds {
			t.Errorf("HostBinds(%s, %s) = %v", c.host, c.d, !c.binds)
		}
	}
}

// Customers' pages on a host the organisation runs are userContent, not a claim (#65).
func TestRepositoryOwnedUserContent(t *testing.T) {
	ov := loadOverlay(t)
	for website, claim := range map[string]bool{
		"https://www.jotform.com/form/230483917738163":                false,
		"https://jotform.com/form/230483917738163":                    false,
		"https://www.jotform.com/assign/230483917738163/231156540972": false,
		"https://www.jotform.com/app/222077319356155":                 false,
		"https://www.jotform.com/":                                    true,
		"https://www.jotform.com/form-templates/":                     true,
		"https://www.jotform.com/developers/mcp/":                     true,
		"https://yourcompany.jotform.com/":                            false,
		"https://zoom.us/j/55544443210":                               false,
		"https://zoom.us/rec/share/abc":                               false,
		"https://zoom.us/recording":                                   true,
		"https://www.zoom.us/pair":                                    true,
		"https://zoom.us/":                                            true,
		"https://developers.zoom.us/docs/mcp/":                        true,
		"https://yourcompany.zoom.us/":                                false,
		"https://sentry.io/organizations/example-org/projects/x/":     false,
		"https://sentry.io/share/issue/0123456789abcdef/":             false,
		"https://sentry.io/organizations/new/":                        true,
		"https://sentry.io/welcome/":                                  true,
		"https://example-org.sentry.io/projects/x/":                   false,
		"https://miro.com/app/board/uXjVexample=/":                    false,
		"https://miro.com/app/live-embed/uXjVexample=/":               false,
		"https://miro.com/app/dashboard/":                             true,
		"https://miro.com/app/embed/uXjVexample=/":                    false,
		"https://miro.com/templates/profile/someone/":                 false,
		"https://miro.com/templates/profile/miro/":                    true,
		"https://miro.com/templates/":                                 true,
		"https://disney.miro.com/":                                    false,
		"https://help.miro.com/hc/":                                   true,
		"https://buildkite.com/bazel/bazel-watcher":                   false,
		"https://buildkite.com/docs/apis/mcp-server":                  true,
		"https://api.miro.com/v2/boards":                              true,
		"https://buildkite.com/changelog":                             true,
		"https://buildkite.com/sso":                                   true,
		"https://buildkite.com/oauth/token":                           true,
		"https://packages.buildkite.com/v2/":                          true,
		"https://buildkite.com/buildkite":                             true,
		"https://buildkite.com/":                                      true,
		"https://packages.buildkite.com/example-org/registry/":        false,
		"https://api.mapbox.com/styles/v1/someone/abc.html":           false,
		"https://api.mapbox.com/styles/v1/mapbox/streets-v12.html":    true,
		"https://docs.mapbox.com/":                                    true,
	} {
		C := Judge(registry.Entry{Name: "com.example/x", Status: "active", WebsiteURL: website},
			registry.Remote{Type: "streamable-http", URL: "https://mcp.example.com/mcp"}, ov, nil, nil).Facts.C
		if (C.Result == Fail) != claim {
			t.Errorf("websiteUrl %s: C %+v, want a claim: %v", website, C, claim)
		}
	}
}

// The repository's entries: the organisations' own servers in the Registry pass O, and a
// customer's host is not theirs.
func TestRepositoryOwnedPlatforms(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct{ name, url, issuer, org string }{
		{"com.cloudflare.mcp/mcp", "https://docs.mcp.cloudflare.com/mcp", "", "cloudflare"},
		{"com.cloudflare.mcp/mcp", "https://bindings.mcp.cloudflare.com/mcp", "https://bindings.mcp.cloudflare.com", "cloudflare"},
		{"com.cloudinary/video-mcp", "https://video.mcp.cloudinary.com/mcp", "https://video.mcp.cloudinary.com", "cloudinary"},
		{"com.cloudinary/analysis-mcp", "https://analysis.mcp.cloudinary.com/mcp", "https://analysis.mcp.cloudinary.com", "cloudinary"},
		{"com.cloudinary/asset-management-mcp", "https://asset-management.mcp.cloudinary.com/mcp", "https://asset-management.mcp.cloudinary.com", "cloudinary"},
		{"com.cloudinary/environment-config-mcp", "https://environment-config.mcp.cloudinary.com/mcp", "https://environment-config.mcp.cloudinary.com", "cloudinary"},
		{"com.cloudinary/structured-metadata-mcp", "https://structured-metadata.mcp.cloudinary.com/mcp", "https://structured-metadata.mcp.cloudinary.com", "cloudinary"},
		{"com.jotform/mcp", "https://mcp.jotform.com/", "https://oauth2.jotform.com", "jotform"},
		{"com.typeform/typeform", "https://api.typeform.com/mcp", "https://api.typeform.com", "typeform"},
		{"com.typeform/typeform", "https://api.eu.typeform.com/mcp", "https://api.typeform.com", "typeform"},
		{"com.typeform/typeform", "https://api.typeform.eu/mcp", "https://api.typeform.eu", "typeform"},
		{"io.github.ipinfo/mcp", "https://mcp.ipinfo.io/", "https://ipinfo.io", "ipinfo"},
		{"io.github.getsentry/sentry-mcp", "https://mcp.sentry.dev/mcp", "https://mcp.sentry.dev", "sentry"},
		{"io.github.zoom/zoom-meetings", "https://mcp.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-au.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-ca.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-eu.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-in.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-sa.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-sg.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.zoom/zoom-meetings", "https://mcp-us.zoom.us/mcp/meeting/streamable", "https://zoom.us", "zoom"},
		{"io.github.algolia/algolia-productivity", "https://mcp.algolia.com/mcp", "https://dashboard.algolia.com", "algolia"},
		{"io.github.algolia/algolia-docsearch", "https://docsearch-mcp.algolia.com/mcp", "", "algolia"},
		{"io.github.buildkite/buildkite-mcp-server", "https://mcp.buildkite.com/mcp", "https://mcp.buildkite.com", "buildkite"},
		{"io.github.grafana/mcp-grafana", "https://mcp.grafana.com/mcp", "https://mcp.grafana.com/mcp", "grafana"},
		{"io.github.mapbox/mcp-server", "https://mcp.mapbox.com/mcp", "https://mcp.mapbox.com", "mapbox"},
		{"io.github.mapbox/mcp-devkit-server", "https://mcp-devkit.mapbox.com/mcp", "https://mcp-devkit.mapbox.com", "mapbox"},
		{"io.github.mapbox/mcp-docs-server", "https://mcp-docs.mapbox.com/mcp", "", "mapbox"},
		{"io.github.miroapp/mcp-server", "https://mcp.miro.com/", "https://mcp.miro.com/", "miro"},
	} {
		rd := &reading.Reading{Status: 200}
		if c.issuer != "" {
			rd = oauth(c.issuer)
		}
		got := Judge(registry.Entry{Name: c.name, Status: "active"}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, rd, nil)
		if got.Facts.O.Result != Pass || got.Facts.O.Organisation != c.org || got.Tier != TierFirstParty {
			t.Errorf("%s: O %+v, tier %s; want pass for %s", c.url, got.Facts.O, got.Tier, c.org)
		}
	}
	for _, host := range []string{
		"6057ae70-d210-4f1c-b99a-aee9e70aeb81.search.ai.cloudflare.com",
		"ns-6057ae70.search.ai.cloudflare.com",
		"01234567890123457689012345678901.ingest.cloudflare.com",
		"123f8a8258064ed892a347f173372359.pipelines.cloudflare.com",
		"acme-res.cloudinary.com",
		"acme.api-fast.cloudinary.com",
		"acme.api-fast-eu.cloudinary.com",
		"acme.api-fast-ap.cloudinary.com",
		"res.cloudinary.com",
		"mysite.typeform.com",
		"mysite.typeform.eu",
		"form.typeform.com",
		"yourcompany.jotform.com",
		"form.jotform.com",
		"yourcompany.zoom.us",
		"disney.miro.com",
		"yourcompany.sentry.io",
		"o1.ingest.sentry.io",
		"o1.ingest.de.sentry.io",
		"o1.ingest.us.sentry.io",
		"o1.us.ingest.sentry.io",
		"o1.de.ingest.sentry.io",
	} {
		if got := Registrable(ov, host); got != host {
			t.Errorf("Registrable(%q) = %q, want the host itself", host, got)
		}
	}
}

// One customer's issuer does not vouch for another customer's host, nor the vendor's for either.
func TestRepositoryCustomerIssuers(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct{ name, host, issuer string }{
		{"io.github.zoom/x", "acme.zoom.us", "https://other.zoom.us"},
		{"io.github.zoom/x", "acme.zoom.us", "https://zoom.us"},
		{"io.github.miroapp/x", "acme.miro.com", "https://miro.com"},
		{"io.github.zoom/x", "x.mcp-eu.zoom.us", "https://zoom.us"},
		{"io.github.getsentry/x", "x.docs.sentry.io", "https://sentry.io"},
		{"io.github.getsentry/x", "acme.sentry.io", "https://other.sentry.io"},
		{"io.github.getsentry/x", "o1.ingest.sentry.io", "https://o2.ingest.sentry.io"},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: "active"},
			registry.Remote{Type: "streamable-http", URL: "https://" + c.host + "/mcp"}, ov, oauth(c.issuer), nil)
		if got.Facts.R.Result != Fail || got.Facts.O.Result != Fail || got.Tier == TierFirstParty {
			t.Errorf("%s with %s: R %+v, O %+v, tier %s", c.host, c.issuer, got.Facts.R, got.Facts.O, got.Tier)
		}
	}
}

// Mapbox is a commonWord: a name one letter away is not an imitation, and a server that others
// name after it is still a claim.
func TestRepositoryMapboxBrand(t *testing.T) {
	ov := loadOverlay(t)
	for _, c := range []struct {
		name, title, url string
		l, c             string
	}{
		{"io.github.opslane/macbox-chat", "", "https://api.macbox.ai/mcp", Pass, Pass},
		{"io.github.pipeworx-io/mapbox", "", "https://gateway.pipeworx.io/mapbox/mcp", Pass, Fail},
		{"com.mapbox-login/x", "", "https://mapbox-login.com/mcp", Fail, Pass},
		// What a commonWord gives up: the term in the title alone, and joined to another word.
		{"com.example/maps", "Mapbox Maps", "https://example.com/mcp", Pass, Pass},
		{"com.mapboxlogin/x", "", "https://mapboxlogin.com/mcp", Pass, Pass},
	} {
		f := Judge(registry.Entry{Name: c.name, Title: c.title, Status: "active"},
			registry.Remote{Type: "streamable-http", URL: c.url}, ov, nil, nil).Facts
		if f.L.Result != c.l || f.C.Result != c.c {
			t.Errorf("%s: L %+v, C %+v; want L %s, C %s", c.url, f.L, f.C, c.l, c.c)
		}
	}
}
