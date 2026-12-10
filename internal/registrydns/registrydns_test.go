package registrydns

import (
	"bytes"
	"context"
	"crypto/elliptic"
	"encoding/base64"
	"net"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/registry"
)

func keyRecord(algorithm string, key []byte) string {
	return "v=MCPv1; k=" + algorithm + "; p=" + base64.StdEncoding.EncodeToString(key)
}

func TestPublishingKeyFormats(t *testing.T) {
	ed := keyRecord("ed25519", bytes.Repeat([]byte{17}, 32))
	curve := elliptic.P384()
	x, y := curve.Params().Gx, curve.Params().Gy
	for _, tt := range []struct {
		record string
		want   bool
	}{
		{ed, true},
		{keyRecord("ecdsap384", elliptic.MarshalCompressed(curve, x, y)), true},
		{"v=mcp1; url=https://example.com/mcp", false},
		{keyRecord("ed25519", []byte{1}), false},
		{keyRecord("ecdsap384", elliptic.Marshal(curve, x, y)), false},
		{keyRecord("unknown", bytes.Repeat([]byte{17}, 32)), false},
		{"v=MCPv1; k=ed25519; p=abc", false},
	} {
		if got := hasKey([]string{"v=spf1 -all", tt.record}); got != tt.want {
			t.Errorf("hasKey(%q) = %t, want %t", tt.record, got, tt.want)
		}
	}
}

func TestDomains(t *testing.T) {
	entry := func(name, status, transport string) registry.Entry {
		return registry.Entry{Name: name, Status: status, Remotes: []registry.Remote{{Type: transport}}}
	}
	entries := []registry.Entry{
		entry("com.example/a", "active", "streamable-http"),
		entry("com.EXAMPLE/b", "active", "streamable-http"),
		entry("com.example.mcp/c", "active", "streamable-http"),
		entry("app.vercel.tenant/c", "active", "streamable-http"),
		entry("io.github.account/a", "active", "streamable-http"),
		entry("com.example..broken/a", "active", "streamable-http"),
		entry("local.private/a", "active", "streamable-http"),
		entry("arpa.home.private/a", "active", "streamable-http"),
		entry("com.other/a", "active", "sse"),
		entry("com.third/a", "deprecated", "streamable-http"),
	}
	got := Domains(entries)
	for _, domain := range []string{"example.com", "mcp.example.com", "tenant.vercel.app"} {
		if _, ok := got[domain]; !ok {
			t.Errorf("missing %s in %v", domain, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("got %v, want three distinct public domains", got)
	}
}

func TestObserveBoundedRefresh(t *testing.T) {
	domains := map[string]struct{}{"a.com": {}, "b.com": {}, "c.com": {}, "d.com": {}}
	now := time.Now().UTC()
	previous := Observations{
		"b.com":       {Result: Absent, CheckedAt: now.Add(-MaxAge)},
		"c.com":       {Result: Published, CheckedAt: now.Add(-time.Hour)},
		"dropped.com": {Result: Published, CheckedAt: now.Add(-time.Hour)},
	}
	lookup := func(_ context.Context, name string) ([]string, error) {
		switch name {
		case "a.com.":
			return []string{keyRecord("ed25519", bytes.Repeat([]byte{17}, 32))}, nil
		case "d.com.":
			return nil, &net.DNSError{Err: "failure", IsTemporary: true}
		default:
			t.Errorf("unexpected lookup %s", name)
			return nil, &net.DNSError{IsNotFound: true}
		}
	}
	got := Observe(context.Background(), domains, previous, 2, lookup)
	if len(got) != 4 || got["a.com"].Result != Published || got["d.com"].Result != Failed ||
		got["c.com"] != previous["c.com"] || got["b.com"] != previous["b.com"] {
		t.Fatalf("observation state = %+v", got)
	}
	want := Counts{Published: 2, Errors: 1, NotChecked: 1}
	if count := got.Count(domains, time.Now().UTC()); count != want {
		t.Errorf("counts = %+v, want %+v", count, want)
	}
	missing := check(context.Background(), func(context.Context, string) ([]string, error) {
		return nil, &net.DNSError{IsNotFound: true}
	}, "b.com")
	if missing.Result != Absent {
		t.Errorf("NXDOMAIN or NODATA counted as %s", missing.Result)
	}
}
