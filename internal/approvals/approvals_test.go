package approvals

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/registry"
)

const (
	at   = "2026-12-29T03:28:50Z"
	read = "2026-12-27T03:25:48Z"
	mcp  = "https://a.example/mcp"
)

func detail(version string, remotes ...registry.Remote) *registry.Detail {
	return &registry.Detail{Entry: registry.Entry{Name: "example.a/mcp", Version: version, Status: "active", Remotes: remotes}}
}

func http(url string) registry.Remote { return registry.Remote{Type: "streamable-http", URL: url} }
func sse(url string) registry.Remote  { return registry.Remote{Type: "sse", URL: url} }

func judged(version string, remotes ...feed.CatalogRemote) *feed.CatalogServer {
	return &feed.CatalogServer{Name: "example.a/mcp", Version: version, Status: "active", Remotes: remotes}
}

func first(index int, url string) feed.CatalogRemote {
	return feed.CatalogRemote{Index: index, URL: url, Tier: "first-party", ReadAt: read, RelativeTo: &feed.RelativeTo{Domain: "a.example"}}
}

func tier(tier, why, readAt string) feed.CatalogRemote {
	r := feed.CatalogRemote{URL: mcp, Tier: tier, ReadAt: readAt}
	if tier == "warning" {
		r.WarningBy = why
	} else {
		r.UnconfirmedBy = why
	}
	return r
}

func with[T any](v *T, change func(*T)) *T {
	change(v)
	return v
}

func TestAssess(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, at)
	ov, err := overlay.Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	old := first(0, mcp)
	old.ReadAt = "2026-11-28T00:00:00Z"
	one := func() *registry.Detail { return detail("1", http(mcp)) }
	status := func(s string) (*registry.Detail, *feed.CatalogServer) {
		return with(one(), func(d *registry.Detail) { d.Status = s }),
			with(judged("1", first(0, mcp)), func(c *feed.CatalogServer) { c.Status = s })
	}
	deleted, deletedJudged := status("deleted")
	deprecated, deprecatedJudged := status("deprecated")
	bad, badJudged := status("deprecated")
	badJudged.Remotes[0] = tier("warning", "issuer", read)

	for name, c := range map[string]struct {
		latest *registry.Detail
		judged *feed.CatalogServer
		want   Verdict
		reason string
	}{
		"holds":                    {one(), judged("1", first(0, mcp)), Holds, ""},
		"gone":                     {nil, judged("1", first(0, mcp)), Fails, "not in the Registry"},
		"deleted":                  {deleted, deletedJudged, Fails, "deleted"},
		"deprecated":               {deprecated, deprecatedJudged, Review, "deprecated"},
		"deprecated and a warning": {bad, badJudged, Fails, "warning (issuer)"},
		"package":                  {with(one(), func(d *registry.Detail) { d.Packages = 1 }), judged("1", first(0, mcp)), Fails, "local package"},
		"package in a newer one":   {with(detail("2", http(mcp)), func(d *registry.Detail) { d.Packages = 1 }), judged("1", first(0, mcp)), Fails, "local package"},
		"no remote":                {detail("1"), nil, Fails, "no remote"},
		"sse on the same origin":   {detail("1", sse("https://A.example:443/sse"), http(mcp)), judged("1", first(1, mcp)), Holds, ""},
		"sse on another host":      {detail("1", http(mcp), sse("https://b.a.example/sse?key=secret")), judged("1", first(0, mcp)), Fails, "https://b.a.example/sse?key=…"},
		"sse on another port":      {detail("1", http(mcp), sse("https://a.example:8443/sse")), judged("1", first(0, mcp)), Fails, "no judged one covers it"},
		"sse over http":            {detail("1", http(mcp), sse("http://a.example/sse")), judged("1", first(0, mcp)), Fails, "no judged one covers it"},
		"sse with a variable":      {detail("1", http(mcp), sse("https://a.example/{team}/sse")), judged("1", first(0, mcp)), Fails, "no judged one covers it"},
		"sse with a user name":     {detail("1", http(mcp), sse("https://b.example@a.example/sse")), judged("1", first(0, mcp)), Fails, "no judged one covers it"},
		"sse in another spelling":  {detail("1", http(mcp), sse("https://a.example./sse")), judged("1", first(0, mcp)), Fails, "no judged one covers it"},
		"two hosts without origin": {detail("1", http("https://a.example/{x}"), sse("https://b.example/{x}")), judged("1", first(0, mcp)), Fails, "no judged one covers it"},
		"sse beside an account": {detail("1", http("https://server.smithery.ai/@smithery/a"), sse("https://server.smithery.ai/@other/a")),
			judged("1", first(0, "https://server.smithery.ai/@smithery/a")), Fails, "no judged one covers it"},
		"sse beside a warning":      {detail("1", http(mcp), sse("https://a.example/sse")), judged("1", tier("warning", "issuer", read)), Fails, "warning (issuer)"},
		"sse beside one unread":     {detail("1", http(mcp), sse("https://a.example/sse")), judged("1", tier("unconfirmed", "issuer-unknown", read)), Unsettled, mcp},
		"sse at a judged URL":       {detail("1", sse(mcp), http(mcp)), judged("1", first(1, mcp)), Holds, ""},
		"not published yet":         {one(), nil, Wait, "does not have it yet"},
		"newer version":             {detail("2", http(mcp)), judged("1", first(0, mcp)), Wait, "version 1"},
		"status changed since":      {deprecated, judged("1", first(0, mcp)), Wait, "(deprecated)"},
		"other URL, same version":   {one(), judged("1", first(0, "https://b.example/mcp")), Wait, "other remotes"},
		"more remotes judged":       {one(), judged("1", first(0, mcp), first(1, mcp)), Wait, "other remotes"},
		"warning":                   {one(), judged("1", tier("warning", "lookalike", read)), Fails, "warning (lookalike)"},
		"third-party":               {one(), judged("1", tier("third-party", "", read)), Fails, "third-party"},
		"host left the namespace":   {one(), judged("1", tier("unconfirmed", "host-not-in-namespace", read)), Fails, "host-not-in-namespace"},
		"became a platform account": {one(), judged("1", tier("unconfirmed", "platform-account", read)), Fails, "platform-account"},
		"issuer unknown":            {one(), judged("1", tier("unconfirmed", "issuer-unknown", read)), Unsettled, mcp},
		"not read":                  {one(), judged("1", tier("unconfirmed", "not-read", "")), Unsettled, mcp},
		"old reading":               {one(), judged("1", old), Fails, "30 days"},
		"one of two is unsettled": {detail("1", http(mcp), http("https://a.example/two")),
			judged("1", tier("unconfirmed", "issuer-unknown", read), first(1, "https://a.example/two")), Unsettled, mcp},
	} {
		t.Run(name, func(t *testing.T) {
			got := Assess(ov, c.latest, c.judged, now)
			if got.Verdict != c.want || !strings.Contains(got.Reason, c.reason) || (c.reason == "") != (got.Reason == "") {
				t.Errorf("got %v %q, want %v with %q", got.Verdict, got.Reason, c.want, c.reason)
			}
		})
	}
}

// plan makes a plan for one server, approved at version 1 unless shortlisted only.
func plan(t *testing.T, publishedAt string, c *feed.CatalogServer, versions map[string]*registry.Detail, change func(*Input)) *Plan {
	t.Helper()
	in := Input{
		Publication: &feed.Publication{Info: feed.Info{GeneratedAt: publishedAt}, Servers: []feed.CatalogServer{*c}},
		Approved:    []Approval{{ServerID: "example.a/mcp", Date: "2026-12-01", Version: "1"}},
		Date:        "2026-12-29",
		Detail:      func(_, version string) (*registry.Detail, error) { return versions[version], nil },
	}
	if change != nil {
		change(&in)
	}
	p, err := Make(in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A reading that did not confirm a remote counts once, however many publications repeat it, and a
// reading that did starts the count again.
func TestUnsettledReadings(t *testing.T) {
	latest := map[string]*registry.Detail{"latest": detail("1", http(mcp))}
	unread := func(readAt string) *feed.CatalogServer {
		return judged("1", tier("unconfirmed", "issuer-unknown", readAt))
	}
	var state State
	step := func(publishedAt string, c *feed.CatalogServer) *Plan {
		p := plan(t, publishedAt, c, latest, func(in *Input) { in.State = state })
		state = p.State
		return p
	}
	day := func(d int) string { return fmt.Sprintf("2026-12-%02dT03:00:00Z", d) }

	for d := 10; d < 17; d++ {
		if p := step(day(d), unread(day(9))); len(p.Withdraw) != 0 || state["example.a/mcp"][mcp].Readings != 1 {
			t.Fatalf("day %d: %+v", d, p)
		}
	}
	step(day(17), unread(day(17)))
	step(day(18), judged("1", first(0, mcp)))
	if len(state) != 0 {
		t.Fatalf("a confirming reading kept the count: %v", state)
	}
	step(day(19), unread(day(19)))
	step(day(20), unread(day(20)))
	// A publication that waits for the Registry's version neither counts nor forgets.
	step(day(21), judged("0", first(0, mcp)))
	if n := state["example.a/mcp"][mcp].Readings; n != 2 {
		t.Fatalf("%d readings counted, want 2", n)
	}
	if p := step(day(22), unread(day(22))); len(p.Withdraw) != 1 {
		t.Fatalf("the third reading does not withdraw: %+v", p)
	}
	// Still approved, so still to withdraw, whether the next publication repeats the reading or not.
	for d, readAt := range map[int]string{23: day(22), 24: day(24)} {
		if p := plan(t, day(d), unread(readAt), latest, func(in *Input) { in.State = state }); len(p.Withdraw) != 1 || len(p.Watch) != 0 {
			t.Fatalf("day %d: the withdrawal is no longer proposed: %+v", d, p)
		}
	}

	// A remote with no reading has the publications to count.
	state = nil
	for d := 23; d < 25; d++ {
		step(day(d), judged("1", tier("unconfirmed", "not-read", "")))
	}
	if p := step(day(25), judged("1", tier("unconfirmed", "not-read", ""))); len(p.Withdraw) != 1 {
		t.Fatalf("three publications without a reading do not withdraw: %+v", p)
	}
}

func TestMake(t *testing.T) {
	c := judged("2", first(0, mcp))
	same := map[string]*registry.Detail{"1": detail("1", http(mcp)), "latest": detail("2", http(mcp))}
	want := []Approval{{ServerID: "example.a/mcp", Date: "2026-12-29", Version: "2"}}

	// Leaving the shortlist is no reason to withdraw, nor is a version with the same remotes one to
	// date the approval again.
	if p := plan(t, at, c, same, nil); len(p.Withdraw)+len(p.Rewrite)+len(p.Watch)+len(p.Decide)+len(p.Add) != 0 {
		t.Errorf("something to do: %+v", p)
	}
	moved := map[string]*registry.Detail{"1": detail("1", http("https://old.a.example/mcp")), "latest": detail("2", http(mcp))}
	if p := plan(t, at, c, moved, nil); !slices.Equal(p.Rewrite, want) {
		t.Errorf("rewrite %+v, want %+v", p.Rewrite, want)
	}
	if p := plan(t, at, c, map[string]*registry.Detail{"latest": detail("2", http(mcp))}, nil); !slices.Equal(p.Rewrite, want) {
		t.Errorf("rewrite %+v when the approved version is gone, want %+v", p.Rewrite, want)
	}

	shortlisted := func(in *Input) { in.Approved, in.Shortlist = nil, []string{"example.a/mcp"} }
	want[0].RelativeTo = "a.example"
	if p := plan(t, at, c, same, shortlisted); !slices.Equal(p.Add, want) || len(p.Held) != 0 {
		t.Errorf("add %+v, want %+v", p.Add, want)
	}
	if p := plan(t, at, judged("2", tier("warning", "issuer", read)), same, shortlisted); len(p.Add) != 0 || len(p.Held) != 1 {
		t.Errorf("a warning is added: %+v", p)
	}

	decided := func(in *Input) { in.Withdraw = []string{"example.a/mcp"} }
	if p := plan(t, at, c, same, decided); len(p.Withdraw) != 1 {
		t.Errorf("a person's decision is not followed: %+v", p)
	}

	in := Input{Publication: &feed.Publication{Info: feed.Info{GeneratedAt: at}}, Withdraw: []string{"example.b/mcp"}}
	if _, err := Make(in); err == nil {
		t.Error("a server that is not approved can be withdrawn")
	}
	in.Withdraw, in.Approved = nil, []Approval{{ServerID: "example.a/mcp", Version: "1"}}
	in.Detail = func(string, string) (*registry.Detail, error) { return nil, errors.New("HTTP 500") }
	if _, err := Make(in); err == nil {
		t.Error("a Registry that cannot be read gives a plan")
	}
}

func TestWithdrawLimit(t *testing.T) {
	for n, want := range map[int]int{0: 10, 98: 10, 109: 10, 110: 11, 500: 50} {
		if got := WithdrawLimit(n); got != want {
			t.Errorf("WithdrawLimit(%d) = %d, want %d", n, got, want)
		}
	}
}
