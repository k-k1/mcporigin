package feed

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/k-k1/mcporigin/internal/judge"
)

func historyServer(status string, remotes ...RemoteOrigin) Server {
	return Server{
		Server: ServerJSON{Name: "com.example/mcp"},
		Meta:   ServerMeta{Official: Official{Status: status}, Origin: Origin{Remotes: remotes}},
	}
}

func facts(result string) judge.Facts {
	f := judge.Fact{Result: result}
	return judge.Facts{N: f, H: f, R: f, O: f, C: f, L: f, S: judge.Fact{Result: judge.Pass}}
}

func oauth(valid, s256 bool, registration ...string) judge.Auth {
	return judge.Auth{Kind: judge.AuthOAuth, MetadataValid: valid, S256: s256, Registration: registration}
}

func row(at string) HistoryRow {
	return Summarize(Info{GeneratedAt: at, SpecVersion: SpecVersion}, nil, nil)
}

func series(t *testing.T, times ...string) *History {
	t.Helper()
	h := NewHistory()
	for _, at := range times {
		next, appended, err := h.Append(row(at))
		if err != nil || !appended {
			t.Fatalf("append %s: %v %v", at, appended, err)
		}
		h = next
	}
	return h
}

func TestSummarize(t *testing.T) {
	first := RemoteOrigin{Tier: judge.TierFirstParty, Auth: oauth(true, true, "cimd", "dcr"), Facts: facts(judge.Pass), ReadAt: "2026-12-06T00:00:00Z"}
	servers := []Server{
		historyServer("active",
			first,
			RemoteOrigin{Tier: judge.TierUnconfirmed, UnconfirmedBy: judge.UnconfirmedNotRead, Auth: judge.Auth{Kind: judge.AuthUnknown}, Facts: facts(judge.Unknown)},
			RemoteOrigin{Tier: judge.TierWarning, Auth: oauth(true, false, "dcr"), Facts: facts(judge.Fail), ReadAt: "2026-12-06T00:00:00Z"},
		),
		historyServer("active",
			RemoteOrigin{Tier: judge.TierThirdParty, Auth: oauth(false, false), Facts: facts(judge.NA), ReadAt: "2026-12-06T00:00:00Z"},
			RemoteOrigin{Tier: judge.TierFirstParty, Auth: oauth(true, true, "cimd"), Facts: facts(judge.Pass), ReadAt: "2026-12-06T00:00:00Z"},
		),
		// Not active: counted by status only.
		historyServer("deprecated", first),
		historyServer("deleted", first, first),
		historyServer("", first),
		historyServer("quarantined"),
	}
	sl := &Shortlist{Servers: []ShortlistItem{{Remotes: []ShortlistRemote{{}, {}}}, {Remotes: []ShortlistRemote{{}}}}}
	info := Info{GeneratedAt: "2026-12-06T03:17:00Z", SpecVersion: SpecVersion, Overlay: OverlayInfo{SHA256: "ab", Commit: "c0ffee"}}
	got, err := json.Marshal(Summarize(info, servers, sl))
	if err != nil {
		t.Fatal(err)
	}
	fact := `{"fail":1,"n/a":1,"pass":2,"unknown":1}`
	want := `{"source":"run","generatedAt":"2026-12-06T03:17:00Z","specVersion":"` + SpecVersion + `","overlayCommit":"c0ffee",` +
		`"servers":{"active":2,"deleted":1,"deprecated":1,"other":2},"remotes":{"active":5,"deleted":2,"deprecated":1,"other":1},` +
		`"active":{"tiers":{"first-party":2,"third-party":1,"unconfirmed":1,"warning":1},` +
		`"unconfirmedBy":{"github-namespace":0,"host-not-in-namespace":0,"issuer-unknown":0,"not-read":1,"platform-account":0,"status-not-active":0},` +
		`"auth":{"none":0,"oauth":4,"other":0,"unknown":1},` +
		`"oauth":{"metadataValid":3,"s256":2,"registration":{"both":1,"cimd":1,"dcr":1,"none":1}},` +
		`"facts":{"C":` + fact + `,"H":` + fact + `,"L":` + fact + `,"N":` + fact + `,"O":` + fact + `,"R":` + fact +
		`,"S":{"fail":0,"n/a":0,"pass":5,"unknown":0}},"read":4,"notRead":1},` +
		`"shortlist":{"servers":2,"remotes":3}}`
	if string(got) != want {
		t.Errorf("row\n got %s\nwant %s", got, want)
	}
	if r := Summarize(info, nil, nil); r.Shortlist != nil {
		t.Errorf("a publication without a shortlist has one in its row: %+v", r.Shortlist)
	}
}

// The row of a real judgement fits the published schema, and its counts add up.
func TestHistoryRowFromTheFixture(t *testing.T) {
	es, rs := fixture(30)
	servers := Build(es, loadOverlay(t), rs)
	info := Info{GeneratedAt: "2026-12-06T00:00:00Z", SpecVersion: SpecVersion}
	r := Summarize(info, servers, &Shortlist{})
	sum := func(m map[string]int) (n int) {
		for _, v := range m {
			n += v
		}
		return n
	}
	active := r.Remotes["active"]
	for name, got := range map[string]int{"tiers": sum(r.Active.Tiers), "auth": sum(r.Active.Auth), "read": *r.Active.Read + *r.Active.NotRead, "L": sum(r.Active.Facts["L"])} {
		if got != active {
			t.Errorf("%s add up to %d, want the %d active remotes", name, got, active)
		}
	}
	if sum(r.Active.UnconfirmedBy) != r.Active.Tiers[judge.TierUnconfirmed] || sum(r.Active.OAuth.Registration) != r.Active.Auth[judge.AuthOAuth] {
		t.Errorf("partitions do not add up: %+v", r.Active)
	}
	h, _, err := NewHistory().Append(r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Encode()
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := compileSchema(t)("history").Validate(inst); err != nil {
		t.Errorf("%v\n%s", err, b)
	}
}

func TestHistoryAppend(t *testing.T) {
	h := series(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z")
	for name, at := range map[string]string{
		"duplicate of the last":    "2026-12-07T03:17:00Z",
		"duplicate of an earlier":  "2026-12-06T03:17:00Z",
		"older than the last":      "2026-12-07T03:16:59Z",
		"same instant, offset too": "2026-12-07T12:17:00+09:00",
	} {
		next, appended, err := h.Append(row(at))
		if err != nil || appended || len(next.Rows) != 2 {
			t.Errorf("%s: appended %v, %d rows, %v", name, appended, len(next.Rows), err)
		}
	}
	next, appended, err := h.Append(row("2026-12-07T03:17:01Z"))
	if err != nil || !appended || len(next.Rows) != 3 || len(h.Rows) != 2 {
		t.Fatalf("a later row: appended %v, %d rows, %d before, %v", appended, len(next.Rows), len(h.Rows), err)
	}
	if _, _, err := h.Append(HistoryRow{GeneratedAt: "2026-12-09T00:00:00Z"}); err == nil {
		t.Error("an incomplete row was appended")
	}
}

// Rows are carried as written, fields this version does not know included.
func TestHistoryKeepsEarlierRows(t *testing.T) {
	b, err := series(t, "2026-12-06T03:17:00Z").Encode()
	if err != nil {
		t.Fatal(err)
	}
	later := bytes.Replace(b, []byte(`{"source"`), []byte(`{"addedLater":{"x":1},"source"`), 1)
	h, err := ParseHistory(later)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := h.Append(row("2026-12-07T03:17:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := next.Encode()
	if err != nil {
		t.Fatal(err)
	}
	lines, before := strings.Split(string(out), "\n"), strings.Split(string(later), "\n")
	if len(lines) != 5 || lines[1] != before[1]+"," {
		t.Errorf("the earlier row changed:\n%s\n%s", later, out)
	}
}

func TestParseHistoryRefuses(t *testing.T) {
	good, err := series(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z").Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseHistory(good); err != nil {
		t.Fatal(err)
	}
	edit := func(old, new string) string {
		out := strings.Replace(string(good), old, new, 1)
		if out == string(good) {
			t.Fatalf("no %q in %s", old, good)
		}
		return out
	}
	for name, doc := range map[string]string{
		"not JSON":           "<!DOCTYPE html>",
		"truncated":          string(good[:len(good)-10]),
		"no rows":            `{"historyVersion":1,"license":"CC0-1.0","rows":[]}`,
		"an empty object":    `{}`,
		"another version":    edit(`"historyVersion":1`, `"historyVersion":2`),
		"another licence":    edit(`CC0-1.0`, `MIT`),
		"a null row":         edit("\n{", "\nnull,{"),
		"duplicate time":     edit("2026-12-07T", "2026-12-06T"),
		"times out of order": edit("2026-12-07T", "2026-12-05T"),
		"not a time":         edit("2026-12-07T03:17:00Z", "yesterday"),
		"no specVersion":     edit(`"specVersion":"`+SpecVersion+`"`, `"specVersion":""`),
		"a negative count":   edit(`"read":0`, `"read":-1`),
		"a count as text":    edit(`"read":0`, `"read":"0"`),
		"no tiers":           edit(`"tiers":`, `"other":`),
		"a run without auth": edit(`"auth":{`, `"auth":null,"x":{`),
		"no source":          edit(`"source":"run",`, ``),
	} {
		if _, err := ParseHistory([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A row made without readings can say what it could not compute with null (SPEC.md, History).
func TestHistoryRowWithoutReadings(t *testing.T) {
	r := row("2026-12-06T03:17:00Z")
	r.Source = "backfill"
	a := r.Active
	a.Tiers, a.UnconfirmedBy, a.Auth, a.OAuth, a.Read, a.NotRead = nil, nil, nil, nil, nil, nil
	a.Facts["R"], a.Facts["O"] = nil, nil
	h, appended, err := NewHistory().Append(r)
	if err != nil || !appended {
		t.Fatal(appended, err)
	}
	b, err := h.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseHistory(b); err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := compileSchema(t)("history").Validate(inst); err != nil {
		t.Errorf("%v\n%s", err, b)
	}
	r.Source = HistorySourceRun
	if _, _, err := NewHistory().Append(r); err == nil {
		t.Error("a run's row without readings was appended")
	}
}

// A series is held to the whole schema, and what a later version adds is let through.
func TestParseHistoryIsHeldToTheSchema(t *testing.T) {
	good, err := series(t, "2026-12-06T03:17:00Z").Encode()
	if err != nil {
		t.Fatal(err)
	}
	change := func(f func(doc, row, active map[string]any)) []byte {
		var doc map[string]any
		if err := json.Unmarshal(good, &doc); err != nil {
			t.Fatal(err)
		}
		row := doc["rows"].([]any)[0].(map[string]any)
		f(doc, row, row["active"].(map[string]any))
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	obj := func(v any) map[string]any { return v.(map[string]any) }
	for name, f := range map[string]func(doc, row, active map[string]any){
		"no top-level source": func(d, _, _ map[string]any) { delete(d, "source") },
		"empty servers":       func(_, r, _ map[string]any) { r["servers"] = map[string]any{} },
		"empty remotes":       func(_, r, _ map[string]any) { r["remotes"] = map[string]any{} },
		"empty tiers":         func(_, _, a map[string]any) { a["tiers"] = map[string]any{} },
		"empty auth":          func(_, _, a map[string]any) { a["auth"] = map[string]any{} },
		"only empty R and O": func(_, _, a map[string]any) {
			a["facts"] = map[string]any{"R": map[string]any{}, "O": map[string]any{}}
		},
		"no s256":              func(_, _, a map[string]any) { delete(obj(a["oauth"]), "s256") },
		"no metadataValid":     func(_, _, a map[string]any) { delete(obj(a["oauth"]), "metadataValid") },
		"no registration cimd": func(_, _, a map[string]any) { delete(obj(obj(a["oauth"])["registration"]), "cimd") },
		"a fraction":           func(_, _, a map[string]any) { obj(a["tiers"])["warning"] = 1.5 },
	} {
		if _, err := ParseHistory(change(f)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	later := change(func(d, r, a map[string]any) {
		d["added"], r["added"], a["added"] = 1, 1, 1
		obj(a["tiers"])["new-tier"] = 1
		obj(r["servers"])["new-status"] = 1
	})
	h, err := ParseHistory(later)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(h.Rows[0], []byte(`"new-tier":1`)) {
		t.Errorf("a later field is lost: %s", h.Rows[0])
	}
}

func TestHistoryAppendRefusesASecondAttempt(t *testing.T) {
	first := row("2026-12-06T03:17:00Z")
	first.RunID = "100"
	h, _, err := NewHistory().Append(first)
	if err != nil {
		t.Fatal(err)
	}
	again := row("2026-12-06T05:00:00Z")
	again.RunID = "100"
	if _, _, err := h.Append(again); !errors.Is(err, ErrRunPublished) {
		t.Errorf("a second publication of a published run: %v", err)
	}
	if _, _, err := h.Append(first); !errors.Is(err, ErrRunPublished) {
		t.Errorf("the same row of a published run: %v", err)
	}
	again.RunID = "101"
	if _, appended, err := h.Append(again); err != nil || !appended {
		t.Errorf("another run: %v %v", appended, err)
	}
}

// A series in which a run has two rows is not valid, whatever their times.
func TestParseHistoryRefusesTwoRowsOfOneRun(t *testing.T) {
	one := row("2026-12-06T03:17:00Z")
	one.RunID = "100"
	two := row("2026-12-07T03:17:00Z")
	two.RunID = "101"
	h, _, err := NewHistory().Append(one)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err = h.Append(two)
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseHistory(b); err != nil {
		t.Fatal(err)
	}
	twice := bytes.Replace(b, []byte(`"runId":"101"`), []byte(`"runId":"100"`), 1)
	if _, err := ParseHistory(twice); err == nil || !strings.Contains(err.Error(), "has a row already") {
		t.Errorf("two rows of one run: %v", err)
	}
	huge := bytes.Replace(b, []byte(`"read":0`), []byte(`"read":1.79e308`), 1)
	if _, err := ParseHistory(huge); err == nil {
		t.Error("a count past what a browser holds exactly was accepted")
	}
}

func TestCheckExtends(t *testing.T) {
	two := series(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z")
	three := series(t, "2026-12-06T03:17:00Z", "2026-12-07T03:17:00Z", "2026-12-08T03:17:00Z")
	other := series(t, "2026-12-06T04:00:00Z", "2026-12-07T03:17:00Z", "2026-12-08T03:17:00Z")
	if err := CheckExtends(two, three); err != nil {
		t.Error(err)
	}
	if err := CheckExtends(two, two); err != nil {
		t.Error(err)
	}
	if err := CheckExtends(NewHistory(), two); err != nil {
		t.Error(err)
	}
	if err := CheckExtends(three, two); err == nil || !strings.Contains(err.Error(), "fewer") {
		t.Errorf("a shorter series: %v", err)
	}
	if err := CheckExtends(two, other); err == nil {
		t.Error("a series with another first row was accepted")
	}
}
