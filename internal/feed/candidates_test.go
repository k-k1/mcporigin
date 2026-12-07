package feed

import (
	"slices"
	"testing"

	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/prominence"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

func TestOverlayCandidates(t *testing.T) {
	es, rs, l := shortlistFixture()
	ov := loadOverlay(t)
	add := func(name, url string, rd *reading.Reading) {
		es = append(es, registry.Entry{Name: name, Version: "1.0.0", Status: "active",
			Remotes: []registry.Remote{{Type: "streamable-http", URL: url}}})
		rd.At, rd.URL = "2026-12-05T00:00:00Z", url
		rs[url] = rd
	}
	// An organisation's domain stays out, also when the remote is first-party relative to the
	// domain rather than to the organisation: the token comes from a delegated identity provider,
	// so O fails.
	add("com.stripe.mcp/org-domain", "https://mcp.stripe.com/mcp", &reading.Reading{Status: 401, Challenge: true,
		PRMURL: "x", AuthorizationServers: []string{"https://abc.supabase.co/auth/v1"}, Issuer: "https://abc.supabase.co/auth/v1", S256: true})
	// Public suffixes, whatever a list says about them, are no remote's registrable domain.
	add("app.vercel.bob/tenant", "https://bob.vercel.app/mcp", &reading.Reading{Status: 200})
	l.Ranks["stripe.com"], l.Ranks["vercel.app"], l.Ranks["unranked.example"] = 1, 1, 1

	for _, s := range Build(es, ov, rs) {
		if s.Server.Name == "com.stripe.mcp/org-domain" && s.Meta.Origin.Remotes[0].RelativeTo.RegistrableDomain != "stripe.com" {
			t.Fatalf("fixture no longer reaches the organisation check: %+v", s.Meta.Origin.Remotes[0])
		}
	}
	got := OverlayCandidates(Build(es, ov, rs), ov, nil, l, shortlistNow)
	var domains []string
	for _, c := range got.Candidates {
		domains = append(domains, c.Domain)
	}
	if want := []string{"second.com", "fifth.com"}; !slices.Equal(domains, want) {
		t.Fatalf("candidates %v, want %v in rank order", domains, want)
	}
	if got.Prominence != (ProminenceInfo{Source: "tranco", List: "TEST1", ListDate: "2026-12-06", URL: l.URL, Top: 100}) {
		t.Errorf("prominence %+v", got.Prominence)
	}
	fifth := got.Candidates[1].Servers
	if len(fifth) != 2 || fifth[0].Name != "com.fifth.mcp/more-in" || fifth[1].Name != "com.fifth/fifth-in" {
		t.Fatalf("fifth.com's servers %+v", fifth)
	}
	for i, want := range []struct{ url, d, auth, issuer string }{
		{"https://mcp.fifth.com/mcp", "mcp.fifth.com", "unknown", ""},
		{"https://api.fifth.com/mcp", "fifth.com", "oauth", "auth.fifth.com"},
	} {
		if len(fifth[i].Remotes) != 1 {
			t.Fatalf("remotes of %s: %+v", fifth[i].Name, fifth[i].Remotes)
		}
		r := fifth[i].Remotes[0]
		if i == 0 {
			want.auth = r.Auth // a 204 without a PRM: whatever the judge calls it
		}
		if r.URL != want.url || r.RelativeTo.Domain != want.d || r.RelativeTo.RegistrableDomain != "fifth.com" ||
			r.Auth != want.auth || r.IssuerHost != want.issuer {
			t.Errorf("remote %+v %+v, want %+v", r, r.RelativeTo, want)
		}
	}

	declined := []overlay.Declined{{Domain: "second.com", Date: "2026-12-08", Reason: "x"}}
	got = OverlayCandidates(Build(es, ov, rs), ov, declined, l, shortlistNow)
	if len(got.Candidates) != 1 || got.Candidates[0].Domain != "fifth.com" {
		t.Errorf("with second.com declined: %+v", got.Candidates)
	}
	// No candidates is an empty list in the file, not null.
	empty := OverlayCandidates(nil, ov, nil, &prominence.List{}, shortlistNow)
	if empty.Candidates == nil {
		t.Error("candidates is nil")
	}
}
