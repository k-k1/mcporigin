package feed

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func changesPublication(at string, servers ...CatalogServer) *Publication {
	remotes := 0
	for _, s := range servers {
		remotes += len(s.Remotes)
	}
	return &Publication{
		Info: Info{SchemaVersion: SchemaVersion, SpecVersion: SpecVersion, GeneratedAt: at,
			Overlay: OverlayInfo{SHA256: strings.Repeat("ab", 32)}, License: DataLicense, Source: DataSource,
			Servers: len(servers), Remotes: remotes},
		Servers: servers,
	}
}

func server(name string, remotes ...CatalogRemote) CatalogServer {
	return CatalogServer{Name: name, Version: "1.0.0", Status: "active", Remotes: remotes}
}

func firstParty(index int, url string) CatalogRemote {
	return CatalogRemote{Index: index, URL: url, URLUnchanged: true, Tier: "first-party", RelativeTo: &RelativeTo{Domain: "a.example"}}
}

func unconfirmed(index int, url string) CatalogRemote {
	return CatalogRemote{Index: index, URL: url, URLUnchanged: true, Tier: "unconfirmed", UnconfirmedBy: "not-read"}
}

// rows writes a change as "name url kind before-index>after-index".
func rows(c *Changes) []string {
	out := []string{}
	for _, r := range c.Changes {
		idx := func(s *ChangeSide) string {
			if s == nil {
				return "-"
			}
			return fmt.Sprint(s.Index)
		}
		out = append(out, fmt.Sprintf("%s %s %s %s>%s", r.Name, r.URL, r.Change, idx(r.Before), idx(r.After)))
	}
	return out
}

func validateChanges(t *testing.T, c *Changes) []byte {
	t.Helper()
	b, err := c.Encode()
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := compileSchema(t)("changes").Validate(inst); err != nil {
		t.Errorf("%v\n%s", err, b)
	}
	return b
}

func TestCompare(t *testing.T) {
	const a, b, d = "https://a.example/mcp", "https://b.example/mcp", "https://d.example/mcp"
	moved := firstParty(1, a) // same judgement at another index
	redacted := CatalogRemote{Index: 0, URL: "https://r.example/mcp?k=…", Tier: "unconfirmed", UnconfirmedBy: "not-read"}
	redactedMoved := redacted
	redactedMoved.Index = 1
	reason := unconfirmed(0, a)
	reason.UnconfirmedBy = "issuer-unknown"
	otherParty := firstParty(0, a)
	otherParty.RelativeTo = &RelativeTo{Domain: "other.example"}
	warn := CatalogRemote{Index: 0, URL: a, URLUnchanged: true, Tier: "warning", WarningBy: "deleted"}
	warnWhy := warn
	warnWhy.WarningBy = "issuer"
	newVersion := server("com.same/x", firstParty(0, a))
	newVersion.Version = "2.0.0"

	prev := changesPublication("2026-12-09T03:00:00Z",
		server("com.gone/x", firstParty(0, a)),
		server("com.move/x", firstParty(0, a), unconfirmed(1, b)),
		server("com.party/x", firstParty(0, a)),
		server("com.reason/x", unconfirmed(0, a)),
		server("com.redacted/x", redacted),
		server("com.same/x", firstParty(0, a)),
		server("com.tier/x", firstParty(0, a), unconfirmed(1, b)),
		server("com.warn/x", warn),
	)
	cur := changesPublication("2026-12-10T03:00:00Z",
		server("com.warn/x", warnWhy),
		server("com.tier/x", unconfirmed(0, a), unconfirmed(1, b), unconfirmed(2, d)),
		newVersion,
		server("com.redacted/x", unconfirmed(0, d), redactedMoved),
		server("com.reason/x", reason),
		server("com.party/x", otherParty),
		server("com.new/x", unconfirmed(0, a)),
		server("com.move/x", unconfirmed(0, b), moved),
	)
	c := Compare(prev, cur)
	want := []string{
		"com.gone/x " + a + " removed 0>-",
		"com.new/x " + a + " added ->0",
		"com.party/x " + a + " changed 0>0",
		"com.reason/x " + a + " changed 0>0",
		// A redacted address is not followed to another index: it can be another address.
		"com.redacted/x " + d + " added ->0",
		"com.redacted/x https://r.example/mcp?k=… removed 0>-",
		"com.redacted/x https://r.example/mcp?k=… added ->1",
		"com.tier/x " + a + " changed 0>0",
		"com.tier/x " + d + " added ->2",
		"com.warn/x " + a + " changed 0>0",
	}
	if got := rows(c); !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	wantSummary := &ChangesSummary{Added: 4, Removed: 2, Changed: 4, Tiers: []TierChange{
		{To: "unconfirmed", Remotes: 4},
		{From: "first-party", Remotes: 1},
		{From: "first-party", To: "first-party", Remotes: 1},
		{From: "first-party", To: "unconfirmed", Remotes: 1},
		{From: "unconfirmed", Remotes: 1},
		{From: "unconfirmed", To: "unconfirmed", Remotes: 1},
		{From: "warning", To: "warning", Remotes: 1},
	}}
	if !reflect.DeepEqual(c.Summary, wantSummary) {
		t.Errorf("summary %+v", *c.Summary)
	}
	if c.Info.Previous.GeneratedAt != "2026-12-09T03:00:00Z" || c.Info.GeneratedAt != "2026-12-10T03:00:00Z" ||
		*c.Info.SpecVersionChanged || *c.Info.OverlayChanged {
		t.Errorf("info %+v", c.Info)
	}
	first := validateChanges(t, c)
	again, _ := Compare(prev, cur).Encode()
	if !bytes.Equal(first, again) {
		t.Error("two comparisons of the same publications differ")
	}

	prev.Info.SpecVersion, prev.Info.Overlay.SHA256 = "0.1-draft", strings.Repeat("cd", 32)
	c = Compare(prev, cur)
	if !*c.Info.SpecVersionChanged || !*c.Info.OverlayChanged {
		t.Errorf("a change of the rules is not marked: %+v", c.Info)
	}

	nc := NotCompared(cur.Info, PreviousUnreadable)
	if len(nc.Changes) != 0 || nc.Summary != nil || nc.Info.Compared {
		t.Errorf("not compared: %+v", nc)
	}
	if b := validateChanges(t, nc); !bytes.Contains(b, []byte(`"compared":false`)) || !bytes.Contains(b, []byte(`"changes":[]`)) {
		t.Errorf("not compared: %s", b)
	}
}

// What the publication before held is published again only as today's redaction allows.
func TestCompareRedactsThePublicationBefore(t *testing.T) {
	prev := changesPublication("2026-12-09T03:00:00Z", server("com.leak/x",
		firstParty(0, "https://user:hunter2@leak.example/mcp?token=s3cret")))
	c := Compare(prev, changesPublication("2026-12-10T03:00:00Z"))
	b := validateChanges(t, c)
	if bytes.Contains(b, []byte("hunter2")) || bytes.Contains(b, []byte("s3cret")) {
		t.Errorf("an unredacted URL of the publication before was published: %s", b)
	}
	if want := []string{"com.leak/x https://leak.example/mcp?token=… removed 0>-"}; !reflect.DeepEqual(rows(c), want) {
		t.Errorf("rows %q", rows(c))
	}
}

func TestChangesRowsAreLeftOutRatherThanUndeployable(t *testing.T) {
	var servers []CatalogServer
	for i := range 50 {
		servers = append(servers, server(fmt.Sprintf("com.new%02d/x", i), unconfirmed(0, "https://a.example/mcp")))
	}
	c := Compare(changesPublication("2026-12-09T03:00:00Z"), changesPublication("2026-12-10T03:00:00Z", servers...))
	old := MaxFileBytes
	MaxFileBytes = 2000
	t.Cleanup(func() { MaxFileBytes = old })
	b := validateChanges(t, c)
	if len(b) > 2000 || c.Info.RowsOmitted != RowsTooLarge || len(c.Changes) != 0 || c.Summary.Added != 50 {
		t.Errorf("%d bytes: %s", len(b), b)
	}
}

// What is left after the rows and old entries are gone is held to the cap too: what the publication
// before says of itself is in both files.
func TestChangesFilesOverTheCapAreNotReturned(t *testing.T) {
	prev := changesPublication("2026-12-09T03:00:00Z")
	prev.Info.SpecVersion = strings.Repeat("&", 3000)
	c := Compare(prev, changesPublication("2026-12-10T03:00:00Z"))
	old := MaxFileBytes
	MaxFileBytes = 4000
	t.Cleanup(func() { MaxFileBytes = old })
	if b, err := NextAtom(nil, c, "https://mcporigin.dev"); !errors.Is(err, ErrLimit) || b != nil {
		t.Errorf("the feed: %d bytes, %v", len(b), err)
	}
	MaxFileBytes = 2000
	if b, err := c.Encode(); !errors.Is(err, ErrLimit) || b != nil {
		t.Errorf("changes.json: %d bytes, %v", len(b), err)
	}
}

func TestReadPublication(t *testing.T) {
	withPartSize(t, 5)
	dir := publish(t, 12, 5)
	get := func(path string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, path)) }
	p, err := ReadPublication(get)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Servers) != p.Info.Servers || len(p.Info.Catalog) < 2 {
		t.Fatalf("%d servers of %d in %d parts", len(p.Servers), p.Info.Servers, len(p.Info.Catalog))
	}
	twins := changesPublication("2026-12-09T03:00:00Z", server("com.twin/x", unconfirmed(0, "https://a.example/mcp"), unconfirmed(0, "https://a.example/mcp")))
	twins.Info.Catalog = []CatalogPart{{Path: "/v0/catalog/0.json", Servers: 1}}
	if _, err := ReadPublication(func(path string) ([]byte, error) {
		if path == "/v0/origin.json" {
			return json.Marshal(twins.Info)
		}
		return json.Marshal(Dump{Info: twins.Info, Servers: twins.Servers})
	}); err == nil {
		t.Error("two remotes of one index: read as a publication")
	}
	for name, edit := range map[string]func(path string, b []byte) []byte{
		"a part of another publication": func(path string, b []byte) []byte {
			if path == "/v0/catalog/1.json" {
				return bytes.Replace(b, []byte(`"generatedAt":"2026-12-06`), []byte(`"generatedAt":"2026-12-07`), 1)
			}
			return b
		},
		"a part that lost its servers": func(path string, b []byte) []byte {
			if path == "/v0/catalog/1.json" {
				return []byte(`{"info":{"generatedAt":"2026-12-06T00:00:00Z"},"servers":[]}`)
			}
			return b
		},
		"a path that is not a part": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"/v0/catalog/0.json"`), []byte(`"//elsewhere.example/0.json"`), 1)
		},
		"a remote without its index": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"index":0,`), nil, 1)
		},
		"a negative index": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"index":0,`), []byte(`"index":-1,`), 1)
		},
		"a server without its version": func(path string, b []byte) []byte {
			return regexp.MustCompile(`("name":"[^"]*",)"version":"[^"]*",`).ReplaceAll(b, []byte("$1"))
		},
		"a first-party remote without relativeTo": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"relativeTo":`), []byte(`"was":`), 1)
		},
		"an unconfirmed remote without its reason": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"unconfirmedBy":`), []byte(`"was":`), 1)
		},
		"a part with another count than listed": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"path":"/v0/catalog/0.json","servers":5`), []byte(`"path":"/v0/catalog/0.json","servers":4`), 1)
		},
		"a part of the same second under other rules": func(path string, b []byte) []byte {
			if path == "/v0/catalog/1.json" {
				return bytes.Replace(b, []byte(`"specVersion":"`), []byte(`"specVersion":"x`), 1)
			}
			return b
		},
		"another schema": func(path string, b []byte) []byte {
			return bytes.Replace(b, []byte(`"schemaVersion":3`), []byte(`"schemaVersion":4`), 1)
		},
		"not JSON": func(path string, b []byte) []byte { return []byte("<!DOCTYPE html>") },
	} {
		edited := false
		_, err := ReadPublication(func(path string) ([]byte, error) {
			b, err := get(path)
			after := edit(path, b)
			edited = edited || !bytes.Equal(after, b)
			return after, err
		})
		if !edited {
			t.Errorf("%s: nothing was edited", name)
		}
		if err == nil {
			t.Errorf("%s: read as a publication", name)
		}
	}
}

func TestAtom(t *testing.T) {
	const origin = "https://mcporigin.dev"
	var prev *Atom
	var b []byte
	for i := range AtomEntries + 3 {
		at := fmt.Sprintf("2026-11-%02dT%02d:00:00Z", 1+i/24, i%24)
		pub := changesPublication(at, server("com.new/x", unconfirmed(0, "https://a.example/mcp?a=…&b=…")))
		c := Compare(changesPublication("2026-10-01T00:00:00Z"), pub)
		if i == 1 {
			c = NotCompared(pub.Info, NoPreviousPublication)
		}
		var err error
		if b, err = NextAtom(prev, c, origin); err != nil {
			t.Fatal(err)
		}
		if prev, err = ParseAtom(b, origin); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			if e := prev.Entries[0]; !strings.Contains(e.Title, "no comparison") || !strings.Contains(e.Content.Text, "does not mean nothing changed") {
				t.Errorf("not compared: %+v", e)
			}
		}
		// A publication has one entry, however often it is made.
		again, err := NextAtom(prev, c, origin)
		if err != nil || !bytes.Equal(again, b) {
			t.Fatalf("the same publication again: %v\n%s", err, again)
		}
	}
	if len(prev.Entries) != AtomEntries {
		t.Fatalf("%d entries, want %d", len(prev.Entries), AtomEntries)
	}
	newest, oldest := prev.Entries[0], prev.Entries[AtomEntries-1]
	if newest.Updated != prev.Updated || newest.Updated != "2026-11-02T08:00:00Z" || oldest.Updated != "2026-11-01T03:00:00Z" {
		t.Errorf("updated %s, entries %s … %s", prev.Updated, newest.Updated, oldest.Updated)
	}
	if newest.Link.Href != origin+"/v0/changes.json" || !strings.Contains(newest.Title, "0 changed, 1 added, 0 removed") ||
		!strings.Contains(newest.Content.Text, "added as unconfirmed: 1") {
		t.Errorf("entry %+v", newest)
	}
	for _, want := range []string{`<?xml version="1.0" encoding="UTF-8"?>`, `<feed xmlns="http://www.w3.org/2005/Atom">`, `rel="self"`, `<author>`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the feed lacks %s", want)
		}
	}
	// Only an entry of this feed's own shape is carried on.
	good := string(b)
	for name, bad := range map[string]string{
		"empty": "", "HTML": "<!DOCTYPE html><html></html>", "RSS": `<rss></rss>`,
		"no entries":    `<feed xmlns="http://www.w3.org/2005/Atom"></feed>`,
		"no time":       strings.Replace(good, "<updated>2026-11-01T03:00:00Z</updated>", "<updated>soon</updated>", 1),
		"another id":    strings.Replace(good, "changes/2026-11-01T03:00:00Z", "changes/x", 1),
		"no title":      strings.Replace(good, "<title>2026-11-01T03:00:00Z: 0 changed, 1 added, 0 removed</title>", "", 1),
		"xhtml content": strings.Replace(good, `<content type="text">`, `<content type="xhtml">`, 1),
		"other link":    strings.Replace(good, `<link rel="alternate" type="application/json" href="`+origin+`/v0/changes.json"></link>`+"\n    <content", `<link rel="alternate" type="application/json" href="https://elsewhere.example/"></link>`+"\n    <content", 1),
	} {
		if bad == good {
			t.Errorf("%s: nothing was edited", name)
		}
		if _, err := ParseAtom([]byte(bad), origin); err == nil {
			t.Errorf("%s: parsed", name)
		}
	}

	// Entries that would take the file over the cap are dropped, not published.
	old := MaxFileBytes
	MaxFileBytes = 4000
	t.Cleanup(func() { MaxFileBytes = old })
	b, err := NextAtom(prev, NotCompared(changesPublication("2026-12-01T00:00:00Z").Info, PreviousUnreadable), origin)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := ParseAtom(b, origin); err != nil || len(a.Entries) != 1 || len(b) > 4000 {
		t.Errorf("over the cap: %d bytes, %v", len(b), err)
	}
}
