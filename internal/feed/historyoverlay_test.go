package feed

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/k-k1/mcporigin/internal/judge"
	"github.com/k-k1/mcporigin/internal/overlay"
)

func TestCountOverlay(t *testing.T) {
	ov := &overlay.Overlay{
		Organisations:              make([]overlay.Organisation, 3),
		SharedPlatforms:            make([]overlay.SharedPlatform, 2),
		DelegatedIdentityProviders: make([]overlay.IdentityProvider, 1),
	}
	with := func(m judge.OverlayMatch) RemoteOrigin { return RemoteOrigin{Overlay: m} }
	org := with(judge.OverlayMatch{Organisation: true})
	servers := []Server{
		historyServer("active", org, with(judge.OverlayMatch{}), with(judge.OverlayMatch{SharedPlatform: true, IdentityProvider: true})),
		historyServer("active", with(judge.OverlayMatch{Integrator: true}), org),
		historyServer("deprecated", org),
		historyServer("deleted", org),
		historyServer("", org),
	}
	// Four remotes match, one of them entries of two lists. The integrators' count is what the
	// judgement said, whatever the list holds.
	want := HistoryOverlay{
		Organisations: OverlayCount{3, 2}, SharedPlatforms: OverlayCount{2, 1},
		Integrators: OverlayCount{0, 1}, DelegatedIdentityProviders: OverlayCount{1, 1}, Remotes: 4,
	}
	if got := CountOverlay(ov, servers); *got != want {
		t.Errorf("got %+v, want %+v", *got, want)
	}
	if got := CountOverlay(ov, nil); got.Remotes != 0 || got.Organisations != (OverlayCount{3, 0}) {
		t.Errorf("entries that match nothing: %+v", *got)
	}
}

// Build carries the judge's matches to the row, and no published form of a server shows them.
func TestOverlayCountsOfABuild(t *testing.T) {
	es, rs := fixture(30)
	ov := loadOverlay(t)
	servers := Build(es, ov, rs)
	r := Summarize(Info{GeneratedAt: "2027-01-01T00:00:00Z", SpecVersion: SpecVersion}, servers, nil)
	if r.Overlay != nil {
		t.Error("Summarize alone has no overlay to count")
	}
	r.Overlay = CountOverlay(ov, servers)
	if got, want := r.Overlay.Organisations.Remotes, r.Active.Facts["O"][judge.Pass]; got != want || got == 0 {
		t.Errorf("organisations apply to %d remotes, O passes for %d", got, want)
	}
	// Rows from before the field stay as they are, beside one that has it.
	old := series(t, "2026-12-30T00:00:00Z", "2026-12-31T00:00:00Z")
	next, appended, err := old.Append(r)
	if err != nil || !appended {
		t.Fatalf("append: %v %v", appended, err)
	}
	enc, err := next.Encode()
	if err != nil {
		t.Fatal(err)
	}
	read, err := ParseHistory(enc)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckExtends(old, read); err != nil {
		t.Error(err)
	}
	var last HistoryRow
	if err := json.Unmarshal(read.Rows[2], &last); err != nil || last.Overlay == nil || *last.Overlay != *r.Overlay {
		t.Errorf("the row read back has %+v, want %+v (%v)", last.Overlay, r.Overlay, err)
	}
	if strings.Contains(string(read.Rows[1]), "overlay\"") {
		t.Errorf("an old row got the field: %s", read.Rows[1])
	}
	b, err := json.Marshal(servers)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"Overlay"`) || strings.Contains(string(b), `"overlay"`) {
		t.Error("the matches are in the published form")
	}

	raw, _ := json.Marshal(r)
	for name, edit := range map[string][2]string{
		"a list missing":   {`"integrators"`, `"integrator"`},
		"a negative count": {`"entries":`, `"entries":-`},
	} {
		bad := strings.Replace(string(raw), edit[0], edit[1], 1)
		if bad == string(raw) {
			t.Fatalf("%s: nothing replaced", name)
		}
		if checkSchema("historyRow", []byte(bad)) == nil {
			t.Errorf("%s: the schema accepts it", name)
		}
	}
}
