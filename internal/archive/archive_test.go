package archive

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
	"github.com/k-k1/mcporigin/internal/reading"
	"github.com/k-k1/mcporigin/internal/registry"
)

// The secrets of the synthetic inputs: none may reach the public form.
var secrets = []string{
	"QUERYSECRET", "USERSECRET", "FRAGSECRET", "ghp_0123456789abcdefABCDEF0123456789",
	"6ad23d0865b8be2f3839b7cd", "sk-0123456789abcdef0123", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0",
	"10.0.0.5", "PRMSECRET", "RESOURCESECRET", "UNPUBLISHED",
}

const token = "ghp_0123456789abcdefABCDEF0123456789"

// inputs is a Registry list and its readings with something secret everywhere one can be.
func inputs() ([]registry.Entry, []reading.Reading) {
	https := func(url string) registry.Remote { return registry.Remote{Type: "streamable-http", URL: url} }
	secretURL := "https://u:USERSECRET@mcp.example.com/s/6ad23d0865b8be2f3839b7cd/mcp?token=QUERYSECRET&" + token + "#FRAGSECRET"
	entries := []registry.Entry{
		{Name: "com.example/oauth", Version: "1", Status: "active", UpdatedAt: "2026-12-01T00:00:00Z",
			Title:       "Notes sk-0123456789abcdef0123",
			Description: "Use https://h.example/?key=QUERYSECRET or eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0",
			WebsiteURL:  "https://example.com/" + token + "?x=QUERYSECRET",
			Remotes: []registry.Remote{
				{Type: "sse", URL: "https://sse.example.com/sse?token=QUERYSECRET"},
				https(secretURL),
			}},
		// Two remotes that are one URL once redacted, with different readings.
		{Name: "com.example/twins", Version: "1", Status: "active", Remotes: []registry.Remote{
			https("https://twins.example.com/mcp?token=QUERYSECRET1"), https("https://twins.example.com/mcp?token=QUERYSECRET2"),
		}},
		{Name: "com.example/templated", Version: "1", Status: "active", Remotes: []registry.Remote{
			https("https://tpl.example.com/mcp?key={api_key}"), https("https://bare.example.com?key={api_key}"),
		}},
		{Name: "com.example/closed", Version: "1", Status: "deprecated", Remotes: []registry.Remote{https("https://closed.example.com/mcp")}},
		// Only an sse remote: not in the feed, so not in the public form.
		{Name: "com.example/UNPUBLISHED", Version: "1", Status: "active", Remotes: []registry.Remote{{Type: "sse", URL: "https://x.example.com/sse"}}},
	}
	at := "2026-12-02T00:00:00Z"
	readings := []reading.Reading{
		{URL: secretURL, At: at, Status: 401, Challenge: true, PRMURL: "https://mcp.example.com/PRMSECRET", Resource: "https://mcp.example.com/RESOURCESECRET",
			AuthorizationServers: []string{"https://auth.example.com/" + token}, Issuer: "https://auth.example.com/" + token + "?t=QUERYSECRET", S256: true, DCR: true},
		{URL: "https://twins.example.com/mcp?token=QUERYSECRET1", At: at, Status: 200},
		{URL: "https://twins.example.com/mcp?token=QUERYSECRET2", At: at, Status: 401, Challenge: true,
			Error: "as https://auth.example.com/" + token + ": read tcp 10.0.0.5:41234->1.2.3.4:443: connection reset"},
	}
	return entries, readings
}

func testOverlay(t *testing.T) *overlay.Overlay {
	t.Helper()
	ov, err := overlay.Load("../../overlay/organisations.json")
	if err != nil {
		t.Fatal(err)
	}
	return ov
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// add archives the inputs as a run of day in both stores, as the archive command does.
func add(t *testing.T, ov *overlay.Overlay, raw, public Store, day string, entries []registry.Entry, readings []reading.Reading) {
	t.Helper()
	run := Run{GeneratedAt: "2026-12-" + day + "T03:17:00Z", RunID: day, SpecVersion: "0.1-draft", OverlayCommit: "abc"}
	regJSON, _ := json.Marshal(entries)
	rdJSON, _ := json.Marshal(readings)
	e, r, err := ParseInputs(regJSON, rdJSON)
	if err != nil {
		t.Fatal(err)
	}
	rawObj, err := Encode(Raw{ArchiveVersion: Version, Form: FormRaw, Run: run, Registry: regJSON, Readings: rdJSON})
	if err != nil {
		t.Fatal(err)
	}
	pubObj, err := Encode(Redact(run, feed.Build(e, ov, r)))
	if err != nil {
		t.Fatal(err)
	}
	if err := Add(context.Background(), raw, FormRaw, run, rawObj, ""); err != nil {
		t.Fatal(err)
	}
	if err := Add(context.Background(), public, FormRedacted, run, pubObj, ""); err != nil {
		t.Fatal(err)
	}
}

// stringsOf collects every string of a JSON document, keys left out.
func stringsOf(v any, into map[string]bool) {
	switch x := v.(type) {
	case string:
		into[x] = true
	case []any:
		for _, e := range x {
			stringsOf(e, into)
		}
	case map[string]any:
		for _, e := range x {
			stringsOf(e, into)
		}
	}
}

func TestPublicFormHoldsOnlyWhatTheFeedDoes(t *testing.T) {
	ov := testOverlay(t)
	dir := t.TempDir()
	raw, public := Dir(dir+"/raw"), Dir(dir+"/public")
	entries, readings := inputs()
	add(t, ov, raw, public, "05", entries, readings)

	var all []byte
	for _, key := range []string{IndexKey, "runs/20261205T031700Z.json.gz"} {
		b, err := public.Get(context.Background(), key)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(key, ".gz") {
			b = gunzip(t, b)
		}
		all = append(all, b...)
	}
	for _, s := range secrets {
		if bytes.Contains(all, []byte(s)) {
			t.Errorf("the public form holds %q", s)
		}
	}
	// And every string in it is one of the feed's.
	byURL := map[string]*reading.Reading{}
	for i := range readings {
		byURL[readings[i].URL] = &readings[i]
	}
	feedJSON, err := json.Marshal(feed.Build(entries, ov, byURL))
	if err != nil {
		t.Fatal(err)
	}
	inFeed, inPublic := map[string]bool{}, map[string]bool{}
	var f, p any
	if err := json.Unmarshal(feedJSON, &f); err != nil {
		t.Fatal(err)
	}
	obj, _ := public.Get(context.Background(), "runs/20261205T031700Z.json.gz")
	if err := json.Unmarshal(gunzip(t, obj), &p); err != nil {
		t.Fatal(err)
	}
	// Every query item of every URL, decoded, is "…" or "key=…", with nothing after it.
	var red Redacted
	obj, _ = public.Get(context.Background(), "runs/20261205T031700Z.json.gz")
	if err := decode(obj, &red); err != nil {
		t.Fatal(err)
	}
	queries := 0
	for _, s := range red.Servers {
		urls := []string{s.WebsiteURL}
		for _, r := range s.Remotes {
			urls = append(urls, r.URL)
			if r.Auth != nil {
				urls = append(urls, r.Auth.Issuer)
			}
		}
		for _, u := range urls {
			if strings.Contains(u, "#") {
				t.Errorf("%q has a fragment", u)
			}
			_, query, ok := strings.Cut(u, "?")
			if !ok {
				continue
			}
			for _, item := range strings.Split(query, "&") {
				queries++
				if _, v, kv := strings.Cut(item, "="); item != feed.Ellipsis && !(kv && v == feed.Ellipsis) {
					t.Errorf("%q: query item %q", u, item)
				}
			}
		}
	}
	if queries == 0 {
		t.Error("no query was checked")
	}
	stringsOf(f, inFeed)
	stringsOf(p.(map[string]any)["servers"], inPublic)
	for s := range inPublic {
		if !inFeed[s] {
			t.Errorf("the public form has %q, which the feed does not", s)
		}
	}
}

func options(t *testing.T) Options {
	return Options{Overlay: testOverlay(t), Rules: Rules{SpecVersion: "0.99-draft", OverlaySHA256: "o", Code: "c"}}
}

func rejudged(t *testing.T, s Reader, o Options) (*Series, int, []byte) {
	t.Helper()
	series, judged, err := Rejudge(context.Background(), s, o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := series.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return series, judged, b
}

// twoRuns is an archive of two runs: in the second a reading appeared and a server was deprecated.
func twoRuns(t *testing.T) (raw, public Dir) {
	t.Helper()
	ov := testOverlay(t)
	dir := t.TempDir()
	raw, public = Dir(dir+"/raw"), Dir(dir+"/public")
	entries, readings := inputs()
	add(t, ov, raw, public, "05", entries, readings)
	entries[1].Status = "deprecated"
	readings = append(readings, reading.Reading{URL: "https://closed.example.com/mcp", At: "2026-12-05T00:00:00Z", Status: 403})
	add(t, ov, raw, public, "06", entries, readings)
	return raw, public
}

func TestRejudgeTwoRuns(t *testing.T) {
	raw, public := twoRuns(t)
	o := options(t)
	series, judged, first := rejudged(t, raw, o)
	if judged != 2 || len(series.Rows) != 2 || series.Inputs != FormRaw {
		t.Fatalf("%d judged, %d rows of %s", judged, len(series.Rows), series.Inputs)
	}
	var rows []feed.HistoryRow
	for _, r := range series.Rows {
		var row feed.HistoryRow
		if err := json.Unmarshal(r, &row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	for i, want := range []struct {
		at, run                         string
		active, deprecated, read, other int
	}{
		{"2026-12-05T03:17:00Z", "05", 3, 1, 3, 0},
		{"2026-12-06T03:17:00Z", "06", 2, 2, 1, 0},
	} {
		r := rows[i]
		if r.Source != "rejudge" || r.GeneratedAt != want.at || r.RunID != want.run || r.SpecVersion != "0.99-draft" || r.OverlayCommit != "" || r.Shortlist != nil {
			t.Errorf("row %d: %+v", i, r)
		}
		if r.Servers["active"] != want.active || r.Servers["deprecated"] != want.deprecated || *r.Active.Read != want.read {
			t.Errorf("row %d: servers %v, read %d", i, r.Servers, *r.Active.Read)
		}
	}

	// The same inputs, code and overlay give the same bytes, with the memo or without it.
	if _, _, again := rejudged(t, raw, o); !bytes.Equal(first, again) {
		t.Errorf("not deterministic:\n%s\n%s", first, again)
	}
	for i, day := range []string{"2026-12-05", "2026-12-06"} {
		alone := o
		alone.Since, _ = time.Parse(time.DateOnly, day)
		alone.Until = alone.Since.Add(24*time.Hour - time.Second)
		one, _, _ := rejudged(t, raw, alone)
		if len(one.Rows) != 1 || !bytes.Equal(one.Rows[0], series.Rows[i]) {
			t.Errorf("%s alone: %s, in the series %s", day, one.Rows, series.Rows[i])
		}
	}

	// The redacted form counts the same here, twins and templates included.
	red, _, _ := rejudged(t, public, o)
	if red.Inputs != FormRedacted || !slices.EqualFunc(red.Rows, series.Rows, func(a, b json.RawMessage) bool { return bytes.Equal(a, b) }) {
		t.Errorf("redacted:\n%s\nraw:\n%s", red.Rows, series.Rows)
	}
}

// Every rejudged row counts the overlay it was judged with, the servers kept in memory from the run
// before included.
func TestRejudgeCountsTheOverlay(t *testing.T) {
	raw, public := twoRuns(t)
	// The fixture's publisher as an organisation, so that O passes for some of its remotes.
	path := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(path, []byte(`{"organisations": [{"id": "example", "name": "Example", "domains": ["example.com"],
		"brands": [{"term": "Example"}], "evidence": [{"date": "2027-01-01", "note": "x"}]}], "delegatedIdentityProviders": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	o := options(t)
	var err error
	if o.Overlay, err = overlay.Load(path); err != nil {
		t.Fatal(err)
	}
	for form, s := range map[string]Reader{"raw": raw, "public": public} {
		series, _, _ := rejudged(t, s, o)
		for i, b := range series.Rows {
			var r feed.HistoryRow
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
			if r.Overlay == nil {
				t.Fatalf("%s row %d has no overlay counts", form, i)
			}
			if got, want := r.Overlay.Organisations.Remotes, r.Active.Facts["O"]["pass"]; got != want || got == 0 {
				t.Errorf("%s row %d: organisations apply to %d remotes, O passes for %d", form, i, got, want)
			}
			if got, want := r.Overlay.Organisations.Entries, len(o.Overlay.Organisations); got != want {
				t.Errorf("%s row %d: %d entries, want %d", form, i, got, want)
			}
		}
	}
}

func TestRejudgeKeepsRowsOnlyUnderTheSameRules(t *testing.T) {
	raw, public := twoRuns(t)
	o := options(t)
	series, _, first := rejudged(t, raw, o)

	o.Previous = series
	if _, judged, again := rejudged(t, raw, o); judged != 0 || !bytes.Equal(first, again) {
		t.Errorf("same rules: %d judged\n%s", judged, again)
	}
	// A previous series with one run: the other is judged.
	partial := *series
	partial.Rows = series.Rows[:1]
	o.Previous = &partial
	if _, judged, again := rejudged(t, raw, o); judged != 1 || !bytes.Equal(first, again) {
		t.Errorf("partial: %d judged\n%s", judged, again)
	}
	o.Previous = series
	for name, change := range map[string]func(*Rules){
		"spec":    func(r *Rules) { r.SpecVersion = "1.0" },
		"overlay": func(r *Rules) { r.OverlaySHA256 = "other" },
		"code":    func(r *Rules) { r.Code = "other" },
	} {
		changed := o
		change(&changed.Rules)
		if _, judged, _ := rejudged(t, raw, changed); judged != 2 {
			t.Errorf("%s changed: %d judged", name, judged)
		}
	}
	// Rows of the other form are not taken either.
	if _, judged, _ := rejudged(t, public, o); judged != 2 {
		t.Errorf("other form: %d judged", judged)
	}
}

func TestArchiveRefuses(t *testing.T) {
	ctx := context.Background()
	raw, public := twoRuns(t)
	run := Run{GeneratedAt: "2026-12-05T03:17:00Z", RunID: "05", SpecVersion: "0.1-draft"}
	if err := Add(ctx, raw, FormRaw, run, []byte("other"), ""); err == nil {
		t.Error("a run was overwritten")
	}
	later := Run{GeneratedAt: "2026-12-07T03:17:00Z", SpecVersion: "0.1-draft"}
	if err := Add(ctx, public, FormRaw, later, []byte("raw"), ""); err == nil {
		t.Error("the raw form went into a public store")
	}
	if _, err := public.Get(ctx, "runs/20261207T031700Z.json.gz"); !errors.Is(err, ErrNotFound) {
		t.Error("the object was written before the refusal")
	}
	// An object that is not the one the index lists.
	if err := raw.Put(ctx, "runs/20261205T031700Z.json.gz", []byte("tampered"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Rejudge(ctx, raw, options(t)); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("tampered object: %v", err)
	}
	if _, _, err := Rejudge(ctx, Dir(t.TempDir()), options(t)); !errors.Is(err, ErrNoRuns) {
		t.Errorf("empty archive: %v", err)
	}
}

// The example of AWS's documentation of Signature Version 4 for S3 ("GET Object").
func TestSignature(t *testing.T) {
	s := &S3{AccessKeyID: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", Region: "us-east-1"}
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	s.sign(req, nil, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, " +
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got := req.Header.Get("Authorization"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestS3Errors(t *testing.T) {
	defer func(d time.Duration) { retryWait = d }(retryWait)
	retryWait = 0
	status, body, calls := 0, "", 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer server.Close()
	s := &S3{Endpoint: server.URL, Bucket: "b", AccessKeyID: "KEYID", SecretAccessKey: "SECRET", Region: "auto", Client: server.Client()}
	ctx := context.Background()

	status, body = 404, "<Error><Code>NoSuchKey</Code></Error>"
	if _, err := s.Get(ctx, "k"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such key: %v", err)
	}
	// A bucket that is not there is not an empty archive.
	body = "<Error><Code>NoSuchBucket</Code></Error>"
	if _, err := s.Get(ctx, "k"); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("no such bucket: %v", err)
	}
	status, body, calls = 403, "<Error><Code>InvalidAccessKeyId</Code><AWSAccessKeyId>KEYID</AWSAccessKeyId></Error>", 0
	err := s.Put(ctx, "k", []byte("x"), PutOptions{ContentType: "text/plain", CacheControl: "no-cache"})
	if err == nil || calls != 1 || strings.Contains(err.Error(), "KEYID") || !strings.Contains(err.Error(), "InvalidAccessKeyId") {
		t.Errorf("refused: %v after %d", err, calls)
	}
	for _, code := range []int{412, 409} {
		status, body = code, ""
		if err := s.Put(ctx, "k", nil, PutOptions{IfNoneMatch: true}); !errors.Is(err, ErrPrecondition) {
			t.Errorf("%d: %v", code, err)
		}
	}
	status, body, calls = 503, "", 0
	if err := s.Put(ctx, "k", nil, PutOptions{}); err == nil || calls != attempts {
		t.Errorf("unavailable: %v after %d", err, calls)
	}
	server.Close()
	if _, err := s.Get(ctx, "k"); err == nil || strings.Contains(err.Error(), "127.0.0.1:") && strings.Contains(err.Error(), "http://") {
		t.Errorf("down: %v", err)
	}
}

var testKey = bytes.Repeat([]byte{7}, KeySize)

func TestSealedRawForm(t *testing.T) {
	ctx := context.Background()
	entries, _ := inputs()
	regJSON, _ := json.Marshal(entries)
	run := Run{GeneratedAt: "2026-12-05T03:17:00Z", RunID: "05", SpecVersion: "0.1-draft"}
	object, err := Encode(Raw{ArchiveVersion: Version, Form: FormRaw, Run: run, Registry: regJSON, Readings: json.RawMessage("[]")})
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := Seal(testKey, object)
	if err != nil {
		t.Fatal(err)
	}
	// Not a gzip stream any more, and one object has one stored form.
	if _, err := gzip.NewReader(bytes.NewReader(sealed)); err == nil || bytes.Contains(sealed, object[10:40]) {
		t.Error("the sealed object is readable")
	}
	if again, _ := Seal(testKey, object); !bytes.Equal(again, sealed) {
		t.Error("sealing is not deterministic")
	}
	raw := Dir(t.TempDir())
	if err := Add(ctx, raw, FormRaw, run, sealed, KeyID(testKey)); err != nil {
		t.Fatal(err)
	}
	o := options(t)
	if _, _, err := Rejudge(ctx, raw, o); err == nil || !strings.Contains(err.Error(), "key") {
		t.Errorf("without the key: %v", err)
	}
	o.RawKey = bytes.Repeat([]byte{8}, KeySize)
	if _, _, err := Rejudge(ctx, raw, o); err == nil {
		t.Error("another key opened it")
	}
	o.RawKey = testKey
	if series, _, _ := rejudged(t, raw, o); len(series.Rows) != 1 {
		t.Errorf("%d rows", len(series.Rows))
	}
	for _, bad := range []string{"", "short", "AAAA", strings.Repeat("A", 100)} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("key %q passed", bad)
		}
	}
}

// racing is a store whose index another writer changes just before the first write of it.
type racing struct {
	Dir
	other func()
}

func (r *racing) Put(ctx context.Context, key string, body []byte, o PutOptions) error {
	if key == IndexKey && r.other != nil {
		other := r.other
		r.other = nil
		other()
	}
	return r.Dir.Put(ctx, key, body, o)
}

func TestAddIsOneRunOneSetOfInputs(t *testing.T) {
	ctx := context.Background()
	store := Dir(t.TempDir())
	run := func(day, id string) Run {
		return Run{GeneratedAt: "2026-12-" + day + "T03:17:00Z", RunID: id, SpecVersion: "s"}
	}
	list := func() []string {
		idx, err := ReadIndex(ctx, store)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, e := range idx.Runs {
			ids = append(ids, e.RunID)
		}
		return ids
	}
	if err := Add(ctx, store, FormRaw, run("05", "1"), []byte("first"), ""); err != nil {
		t.Fatal(err)
	}
	// Another attempt of the run, with the Registry read again: nothing is written.
	if err := Add(ctx, store, FormRaw, run("06", "1"), []byte("second"), ""); err == nil || !strings.Contains(err.Error(), "start a new run") {
		t.Errorf("another attempt: %v", err)
	}
	if _, err := store.Get(ctx, "runs/20261206T031700Z.json.gz"); !errors.Is(err, ErrNotFound) {
		t.Error("the refused attempt left an object")
	}
	// The same object again completes what is missing, here the object itself.
	if err := os.Remove(filepath.Join(string(store), "runs", "20261205T031700Z.json.gz")); err != nil {
		t.Fatal(err)
	}
	if err := Add(ctx, store, FormRaw, run("05", "1"), []byte("first"), ""); err != nil {
		t.Fatal(err)
	}
	if b, err := store.Get(ctx, "runs/20261205T031700Z.json.gz"); err != nil || string(b) != "first" {
		t.Errorf("not restored: %q %v", b, err)
	}
	// An object that no index lists (the index write failed) is never replaced.
	if err := store.Put(ctx, "runs/20261207T031700Z.json.gz", []byte("orphan"), PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := Add(ctx, store, FormRaw, run("07", "3"), []byte("other"), ""); err == nil {
		t.Error("an unlisted object was taken over")
	}
	if b, _ := store.Get(ctx, "runs/20261207T031700Z.json.gz"); string(b) != "orphan" {
		t.Errorf("replaced by %q", b)
	}
	// Another writer's run is kept.
	r := &racing{Dir: store, other: func() {
		if err := Add(ctx, store, FormRaw, run("08", "4"), []byte("theirs"), ""); err != nil {
			t.Fatal(err)
		}
	}}
	if err := Add(ctx, r, FormRaw, run("09", "5"), []byte("ours"), ""); err != nil {
		t.Fatal(err)
	}
	if got := list(); !slices.Equal(got, []string{"1", "4", "5"}) {
		t.Errorf("listed %v", got)
	}
}

func TestRejudgeNoticesLostRuns(t *testing.T) {
	ctx := context.Background()
	raw, _ := twoRuns(t)
	o := options(t)
	series, _, _ := rejudged(t, raw, o)

	// The index loses the first run.
	idx, err := ReadIndex(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	idx.Runs = idx.Runs[1:]
	b, _ := json.Marshal(idx)
	if err := raw.Put(ctx, IndexKey, b, PutOptions{}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Rules){"same rules": func(*Rules) {}, "new rules": func(r *Rules) { r.Code = "new" }} {
		lost := o
		lost.Previous = series
		change(&lost.Rules)
		if _, _, err := Rejudge(ctx, raw, lost); err == nil || !strings.Contains(err.Error(), "no longer lists") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A range that leaves the lost run out, or saying that it is gone on purpose.
	ranged := o
	ranged.Previous = series
	ranged.Since = time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	rejudged(t, raw, ranged)
	allowed := o
	allowed.Previous, allowed.AllowMissing = series, true
	rejudged(t, raw, allowed)
	// The run just archived has to be there.
	required := o
	required.Required = &Run{GeneratedAt: "2026-12-07T03:17:00Z", RunID: "07"}
	if _, _, err := Rejudge(ctx, raw, required); err == nil {
		t.Error("a missing required run passed")
	}
	required.Required = &Run{GeneratedAt: "2026-12-06T03:17:00Z", RunID: "06"}
	rejudged(t, raw, required)
}

func TestArchiveHasOneKey(t *testing.T) {
	ctx := context.Background()
	entries, _ := inputs()
	regJSON, _ := json.Marshal(entries)
	raw := Dir(t.TempDir())
	add := func(day string, key []byte) error {
		run := Run{GeneratedAt: "2026-12-" + day + "T03:17:00Z", RunID: day, SpecVersion: "s"}
		object, err := Encode(Raw{ArchiveVersion: Version, Form: FormRaw, Run: run, Registry: regJSON, Readings: json.RawMessage("[]")})
		if err != nil {
			t.Fatal(err)
		}
		if key != nil {
			if object, err = Seal(key, object); err != nil {
				t.Fatal(err)
			}
		}
		return Add(ctx, raw, FormRaw, run, object, KeyID(key))
	}
	other := bytes.Repeat([]byte{9}, KeySize)
	if err := add("05", testKey); err != nil {
		t.Fatal(err)
	}
	o := options(t)
	o.RawKey = testKey
	series, _, first := rejudged(t, raw, o)
	for name, key := range map[string][]byte{"another key": other, "no key": nil} {
		if err := add("06", key); err == nil || !strings.Contains(err.Error(), "raw key") {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := raw.Get(ctx, "runs/20261206T031700Z.json.gz"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: the object was written", name)
		}
		// Even when every row could be kept.
		wrong := o
		wrong.RawKey, wrong.Previous = key, series
		if _, _, err := Rejudge(ctx, raw, wrong); err == nil {
			t.Errorf("%s: rejudge passed", name)
		}
	}
	// What was there is read as before, and the right key goes on.
	if _, _, again := rejudged(t, raw, o); !bytes.Equal(first, again) {
		t.Error("the old run changed")
	}
	if err := add("07", testKey); err != nil {
		t.Fatal(err)
	}
	if series, _, _ := rejudged(t, raw, o); len(series.Rows) != 2 {
		t.Errorf("%d rows", len(series.Rows))
	}
}
