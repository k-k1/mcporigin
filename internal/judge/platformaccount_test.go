package judge

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// An organisation that runs servers on two platform accounts, a brand to claim and imitate, a
// shared platform and a delegated identity provider.
const platformAccountOverlay = `{
 "organisations": [
  {"id":"acme","name":"Acme","domains":["acme.workers.dev","acme.chatgpt.site"],"brands":[{"term":"Acme"}],"evidence":[{"date":"2026-12-08","note":"x"}]},
  {"id":"notion","name":"Notion","domains":["notion.com"],"brands":[{"term":"Notion"}],"evidence":[{"date":"2026-12-08","note":"x"}]}
 ],
 "delegatedIdentityProviders": [{"id":"idp","name":"IdP","domains":["idp.example"],"evidence":[{"date":"2026-12-08","note":"x"}]}],
 "sharedPlatforms": [{"id":"chatgpt-site","name":"ChatGPT Sites","domains":["chatgpt.site"],"evidence":[{"date":"2026-12-08","note":"x"}]}]
}`

func platformAccounts(t *testing.T) *overlay.Overlay {
	t.Helper()
	p := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(p, []byte(platformAccountOverlay), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := overlay.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

// A remote on an account of a hosting platform is unconfirmed where it would otherwise be
// first-party (SPEC.md, Tiers; issue #67), unless an organisation binds it through O.
func TestPlatformAccount(t *testing.T) {
	ov := platformAccounts(t)
	bad := &reading.Reading{At: "2026-12-06T00:00:00Z", Status: 502}
	for _, c := range []struct {
		what, name, status, url string
		rd                      *reading.Reading
		tier, why, relativeTo   string
	}{
		{"PSL private suffix, no auth", "app.vercel.x/x", "active", "https://x.vercel.app/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"issuer on the same account", "dev.workers.alice.app/x", "active", "https://app.alice.workers.dev/mcp", oauth("https://auth.alice.workers.dev"), TierUnconfirmed, UnconfirmedPlatform, ""},
		{"delegated issuer", "app.vercel.x/x", "active", "https://x.vercel.app/mcp", oauth("https://login.idp.example"), TierUnconfirmed, UnconfirmedPlatform, ""},
		{"overlay shared platform", "site.chatgpt.alice.app/x", "active", "https://app.alice.chatgpt.site/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"wildcard private suffix", "com.amazonaws.compute.eu-west-1.ec2-1/x", "active", "https://ec2-1.eu-west-1.compute.amazonaws.com/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"the platform's namespace on an account", "app.vercel/x", "active", "https://x.vercel.app/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		// No reading would lift it, so these do not wait for one.
		{"unread", "app.vercel.x/x", "active", "https://x.vercel.app/mcp", nil, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"read without an issuer", "app.vercel.x/x", "active", "https://x.vercel.app/mcp", bad, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"variable in the path", "app.vercel.x/x", "active", "https://x.vercel.app/{t}", nil, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"deprecated", "app.vercel.x/x", "deprecated", "https://x.vercel.app/mcp", open, TierUnconfirmed, UnconfirmedPlatform, ""},
		{"deprecated, never read", "app.vercel.x/x", "deprecated", "https://x.vercel.app/mcp", nil, TierUnconfirmed, UnconfirmedPlatform, ""},

		// Other reasons that come first, or are the real cause.
		{"GitHub namespace", "io.github.alice/x", "active", "https://x.vercel.app/mcp", open, TierUnconfirmed, UnconfirmedGitHub, ""},
		{"host outside the namespace", "com.example/x", "active", "https://x.vercel.app/mcp", open, TierUnconfirmed, UnconfirmedHost, ""},
		{"another account", "app.vercel.x/x", "active", "https://y.vercel.app/mcp", open, TierUnconfirmed, UnconfirmedHost, ""},

		// C, L, R and S apply as anywhere else.
		{"brand claim", "app.vercel.x/notion", "active", "https://x.vercel.app/mcp", open, TierThirdParty, "", ""},
		{"look-alike", "app.vercel.notion-login/x", "active", "https://notion-login.vercel.app/mcp", open, TierWarning, "", ""},
		{"another account's issuer", "app.vercel.x/x", "active", "https://x.vercel.app/mcp", oauth("https://y.vercel.app"), TierWarning, "", ""},
		{"deleted", "app.vercel.x/x", "deleted", "https://x.vercel.app/mcp", open, TierWarning, "", ""},

		// An organisation binds its accounts through O, and nothing else does.
		{"organisation's account", "dev.workers.acme/x", "active", "https://mcp.acme.workers.dev/mcp", oauth("https://mcp.acme.workers.dev"), TierFirstParty, "", "Acme"},
		{"organisation's account on a shared platform", "site.chatgpt.acme/x", "active", "https://acme.chatgpt.site/mcp", open, TierFirstParty, "", "Acme"},
		{"organisation's account, unread", "dev.workers.acme/x", "active", "https://mcp.acme.workers.dev/mcp", nil, TierUnconfirmed, UnconfirmedNotRead, ""},
		{"organisation's account, no issuer", "dev.workers.acme/x", "active", "https://mcp.acme.workers.dev/mcp", bad, TierUnconfirmed, UnconfirmedIssuerUnknown, ""},
		{"organisation's account, deprecated and never read", "dev.workers.acme/x", "deprecated", "https://mcp.acme.workers.dev/mcp", nil, TierUnconfirmed, UnconfirmedStatus, ""},
		{"organisation's account, deprecated", "dev.workers.acme/x", "deprecated", "https://mcp.acme.workers.dev/mcp", open, TierUnconfirmed, UnconfirmedStatus, ""},
		{"organisation's account, issuer outside it", "dev.workers.acme/x", "active", "https://mcp.acme.workers.dev/mcp", oauth("https://login.idp.example"), TierUnconfirmed, UnconfirmedPlatform, ""},

		// Not accounts: an ICANN suffix, an unlisted one, and a private suffix itself.
		{"ICANN suffix", "uk.co.example/x", "active", "https://mcp.example.co.uk/mcp", open, TierFirstParty, "", "example.co.uk"},
		{"unlisted suffix", "internal.corp.mcp/x", "active", "https://mcp.corp.internal/mcp", open, TierFirstParty, "", "mcp.corp.internal"},
		{"the suffix itself", "app.vercel/x", "active", "https://vercel.app/mcp", open, TierFirstParty, "", "vercel.app"},
	} {
		got := Judge(registry.Entry{Name: c.name, Status: c.status}, registry.Remote{Type: "streamable-http", URL: c.url}, ov, c.rd, nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why || got.RelativeTo != c.relativeTo {
			t.Errorf("%s: %s by %q relative to %q, want %s %q %q; facts %+v", c.what, got.Tier, got.UnconfirmedBy, got.RelativeTo, c.tier, c.why, c.relativeTo, got.Facts)
		}
	}
}

func TestOnPlatformAccount(t *testing.T) {
	ov := ownedPlatforms(t)
	for host, want := range map[string]bool{
		"x.vercel.app": true, "mcp.x.vercel.app": true, "X.Vercel.App.": true, "vercel.app": false, "x.vercel.app..": false,
		"mcp.example.com": false, "13.62.217.51": false,
		// Customers' names on an organisation's domain are accounts; the organisation's hosts are not.
		"abc.search.ai.cloudco.com": true, "search.ai.cloudco.com": false, "docs.cloudco.com": false,
		"acme.formco.com": true, "x.api.formco.com": true, "api.formco.com": false, "formco.com": false,
	} {
		if got := OnPlatformAccount(ov, host); got != want {
			t.Errorf("OnPlatformAccount(%q) = %v", host, got)
		}
	}
}

// An organisation's own host on its own shared platform is not an account by the platform, but still
// is one by the PSL when its domain is under a private suffix: only O binds it there.
func TestPlatformAccountOwnHost(t *testing.T) {
	p := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(p, []byte(`{
 "organisations": [{"id":"acme","name":"Acme","domains":["acme.vercel.app"],"brands":[{"term":"Acme"}],"evidence":[{"date":"2026-12-08","note":"x"}]}],
 "delegatedIdentityProviders": [{"id":"idp","name":"IdP","domains":["idp.example"],"evidence":[{"date":"2026-12-08","note":"x"}]}],
 "sharedPlatforms": [{"id":"acme-accounts","name":"Acme accounts","domains":["acme.vercel.app"],"own":["mcp.acme.vercel.app"],"evidence":[{"date":"2026-12-08","note":"x"}]}]
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := overlay.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ issuer, tier, why string }{
		{"https://login.idp.example", TierUnconfirmed, UnconfirmedPlatform},
		{"https://mcp.acme.vercel.app", TierFirstParty, ""},
	} {
		got := Judge(registry.Entry{Name: "app.vercel.acme/x", Status: "active"},
			registry.Remote{Type: "streamable-http", URL: "https://mcp.acme.vercel.app/mcp"}, ov, oauth(c.issuer), nil)
		if got.Tier != c.tier || got.UnconfirmedBy != c.why {
			t.Errorf("issuer %s: %s by %q, want %s %q; facts %+v", c.issuer, got.Tier, got.UnconfirmedBy, c.tier, c.why, got.Facts)
		}
	}
}

// A public suffix below a shared platform's domain divides the names there, whatever the platform
// says: *.compute.amazonaws.com under amazonaws.com. Neither an organisation listing the wildcard's
// root nor the platform puts two tenants of it in one registrable domain.
func TestSuffixBelowSharedPlatform(t *testing.T) {
	p := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(p, []byte(`{
 "organisations": [
  {"id":"acme","name":"Acme","domains":["compute.amazonaws.com"],"brands":[{"term":"Acme"}],"evidence":[{"date":"2026-12-08","note":"x"}]},
  {"id":"notion","name":"Notion","domains":["notion.com"],"brands":[{"term":"Notion"}],"evidence":[{"date":"2026-12-08","note":"x"}]}
 ],
 "delegatedIdentityProviders": [],
 "sharedPlatforms": [{"id":"aws","name":"AWS","domains":["amazonaws.com"],"evidence":[{"date":"2026-12-08","note":"x"}]}]
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := overlay.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"ec2-1.eu-west-1.compute.amazonaws.com":     "ec2-1.eu-west-1.compute.amazonaws.com",
		"mcp.ec2-1.eu-west-1.compute.amazonaws.com": "ec2-1.eu-west-1.compute.amazonaws.com",
		"eu-west-1.compute.amazonaws.com":           "",
		"compute.amazonaws.com":                     "compute.amazonaws.com",
		"x.s3.amazonaws.com":                        "x.s3.amazonaws.com",
		"x.other.amazonaws.com":                     "other.amazonaws.com",
	} {
		if got := Registrable(ov, host); got != want {
			t.Errorf("Registrable(%q) = %q, want %q", host, got, want)
		}
	}
	e := registry.Entry{Name: "com.amazonaws.compute.eu-west-1.ec2-1/x", Status: "active"}
	rem := registry.Remote{Type: "streamable-http", URL: "https://ec2-1.eu-west-1.compute.amazonaws.com/mcp"}
	got := Judge(e, rem, ov, oauth("https://ec2-2.eu-west-1.compute.amazonaws.com"), nil)
	if got.Facts.R.Result != Fail || got.Facts.O.Result == Pass || got.Tier != TierWarning {
		t.Errorf("another tenant's issuer: R %s, O %s, tier %s; want R fail, warning", got.Facts.R.Result, got.Facts.O.Result, got.Tier)
	}
	// L reads the tenant's own label: "notiom" is one edit from Notion, "notiom.eu-west-1.compute" is not.
	rem.URL = "https://notiom.eu-west-1.compute.amazonaws.com/mcp"
	if l := Judge(e, rem, ov, nil, nil).Facts.L; l.Result != Fail {
		t.Errorf("look-alike under the suffix: L %+v", l)
	}
}
