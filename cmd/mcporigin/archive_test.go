package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/k-k1/mcporigin/internal/archive"
)

// archiveFiles writes the inputs of a run and returns their paths.
func archiveFiles(t *testing.T) (reg, readings, row string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	return write("registry.json", `[{"name":"com.example/a","version":"1","status":"active","remotes":[{"type":"streamable-http","url":"https://a.example.com/mcp?token=QUERYSECRET"}]}]`),
		filepath.Join(dir, "no-readings.json"),
		write("row.json", `{"source":"run","runId":"1","generatedAt":"2026-12-09T03:17:00Z","specVersion":"0.17-draft"}`)
}

const overlayFile = "../../overlay/organisations.json"

// bucketServer is the two buckets, kept in memory, with conditional writes; status, when set,
// answers every request. requests counts every request, refused ones too.
type bucketServer struct {
	mu       sync.Mutex
	objects  map[string][]byte
	caching  map[string]string
	status   int
	requests int
	// unconditional counts the PUTs that came without a condition, which were refused.
	unconditional int
}

func newBuckets() *bucketServer {
	return &bucketServer{objects: map[string][]byte{}, caching: map[string]string{}}
}

func etag(b []byte) string { return fmt.Sprintf(`"%x"`, sha256.Sum256(b)) }

func (b *bucketServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests++
	have := b.objects[r.URL.Path]
	switch {
	case b.status != 0:
		w.WriteHeader(b.status)
	case !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+strings.Split(r.URL.Path, "/")[1]+"-id/"):
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPut:
		// R2 would take an unconditional PUT, which would overwrite. Nothing of the program makes one:
		// an object is created (If-None-Match) and an index or manifest is replaced over what was
		// read (If-Match), so a regression that drops a condition fails here.
		if r.Header.Get("If-None-Match") == "" && r.Header.Get("If-Match") == "" {
			b.unconditional++
			w.WriteHeader(http.StatusPreconditionRequired)
			return
		}
		if r.Header.Get("If-None-Match") == "*" && have != nil || r.Header.Get("If-Match") != "" && (have == nil || r.Header.Get("If-Match") != etag(have)) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		b.objects[r.URL.Path], _ = io.ReadAll(r.Body)
		b.caching[r.URL.Path] = r.Header.Get("Cache-Control")
	case have == nil:
		w.WriteHeader(http.StatusNotFound)
	default:
		// As R2 does: a compressed answer has a weak ETag, which If-Match never matches.
		tag := etag(have)
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			tag = "W/" + tag
		}
		w.Header().Set("ETag", tag)
		w.Write(have)
	}
}

const (
	rawPath = "/mcporigin-archive-raw/"
	pubPath = "/mcporigin-archive-public/"
)

var testRawKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))

func fullEnv() map[string]string {
	return map[string]string{
		"ARCHIVE_ENABLED": "true", "ARCHIVE_R2_ACCOUNT_ID": strings.Repeat("0a", 16), "ARCHIVE_RAW_KEY": testRawKey,
		"ARCHIVE_RAW_ACCESS_KEY_ID": "mcporigin-archive-raw-id", "ARCHIVE_RAW_SECRET_ACCESS_KEY": "RAWSECRETVALUE",
		"ARCHIVE_PUBLIC_ACCESS_KEY_ID": "mcporigin-archive-public-id", "ARCHIVE_PUBLIC_SECRET_ACCESS_KEY": "PUBSECRETVALUE",
	}
}

func TestArchiveGating(t *testing.T) {
	reg, readings, row := archiveFiles(t)
	buckets := newBuckets()
	server := httptest.NewServer(buckets)
	defer server.Close()
	defer func(f func(string) string) { archiveEndpoint = f }(archiveEndpoint)
	archiveEndpoint = func(string) string { return server.URL }

	run := func(env map[string]string) (string, error) {
		var out bytes.Buffer
		err := archiveRun(context.Background(), func(k string) string { return env[k] }, &out, reg, readings, overlayFile, row, "")
		said := out.String()
		if err != nil {
			said += err.Error()
		}
		for _, secret := range []string{"RAWSECRETVALUE", "PUBSECRETVALUE", "-archive-raw-id", "-archive-public-id", testRawKey} {
			if strings.Contains(said, secret) {
				t.Errorf("printed %q: %s", secret, said)
			}
		}
		return out.String(), err
	}

	// Not switched on: a notice, no error, nothing sent, whatever else is set.
	for _, v := range []string{"", "false"} {
		env := fullEnv()
		env["ARCHIVE_ENABLED"] = v
		if out, err := run(env); err != nil || !strings.Contains(out, "::notice::") {
			t.Errorf("ARCHIVE_ENABLED=%q: %q, %v", v, out, err)
		}
	}
	if out, err := run(map[string]string{}); err != nil || !strings.Contains(out, "::notice::") {
		t.Errorf("nothing set: %q, %v", out, err)
	}
	// Switched on, anything missing fails and is named.
	for name := range fullEnv() {
		if name == "ARCHIVE_ENABLED" {
			continue
		}
		env := fullEnv()
		delete(env, name)
		if _, err := run(env); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	env := fullEnv()
	env["ARCHIVE_ENABLED"] = "yes"
	if _, err := run(env); err == nil {
		t.Error("ARCHIVE_ENABLED=yes passed")
	}
	// An account id that would change where the requests go, and a key that is none.
	for name, bad := range map[string][]string{
		"ARCHIVE_R2_ACCOUNT_ID": {"https://evil.example", "evil.example/", "0123456789abcdef0123456789abcdef.evil.example", "evil.example#", strings.Repeat("0A", 16)},
		"ARCHIVE_RAW_KEY":       {"not base64!", base64.StdEncoding.EncodeToString([]byte("too short"))},
	} {
		for _, v := range bad {
			env = fullEnv()
			env[name] = v
			if _, err := run(env); err == nil || strings.Contains(err.Error(), v) {
				t.Errorf("%s=%q: %v", name, v, err)
			}
			if name == "ARCHIVE_R2_ACCOUNT_ID" {
				if _, err := rejudgeSource(func(k string) string { return env[k] }, "r2"); err == nil {
					t.Errorf("rejudge took %s=%q", name, v)
				}
			}
		}
	}
	if buckets.requests != 0 {
		t.Fatalf("something was sent: %d requests", buckets.requests)
	}
	// The tokens the wrong way round: refused, and nothing is stored anywhere.
	env = fullEnv()
	env["ARCHIVE_RAW_ACCESS_KEY_ID"], env["ARCHIVE_PUBLIC_ACCESS_KEY_ID"] = env["ARCHIVE_PUBLIC_ACCESS_KEY_ID"], env["ARCHIVE_RAW_ACCESS_KEY_ID"]
	if _, err := run(env); err == nil || len(buckets.objects) != 0 {
		t.Errorf("swapped tokens: %v, %d objects", err, len(buckets.objects))
	}
	// A failed upload fails.
	env = fullEnv()
	env["ARCHIVE_PUBLIC_ACCESS_KEY_ID"] = "wrong"
	if _, err := run(env); err == nil {
		t.Error("a refused upload passed")
	}
	buckets.objects = map[string][]byte{}
	buckets.status = http.StatusBadRequest
	if _, err := run(fullEnv()); err == nil {
		t.Error("a failing store passed")
	}
	buckets.status = 0

	if _, err := run(fullEnv()); err != nil {
		t.Fatal(err)
	}
	object := "runs/20261209T031700Z.json.gz"
	for _, key := range []string{rawPath + "index.json", rawPath + object, pubPath + "index.json", pubPath + object} {
		if buckets.objects[key] == nil {
			t.Fatalf("no %s", key)
		}
	}
	// What the raw bucket holds is encrypted and must not be cached.
	if !bytes.HasPrefix(buckets.objects[rawPath+object], []byte("MCPORAW1")) {
		t.Error("the raw object is not sealed")
	}
	for _, key := range []string{rawPath + "index.json", rawPath + object} {
		if buckets.caching[key] != "private, no-store" {
			t.Errorf("%s: Cache-Control %q", key, buckets.caching[key])
		}
	}
	// And rejudge reads it back from there.
	env = fullEnv()
	out := filepath.Join(t.TempDir(), "current.json")
	if err := rejudge(context.Background(), func(k string) string { return env[k] }, io.Discard, rejudgeArgs{from: "r2", overlay: overlayFile, requireRow: row, out: out}); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveDryRunAndRejudge(t *testing.T) {
	reg, readings, row := archiveFiles(t)
	dir := t.TempDir()
	var out bytes.Buffer
	getenv := func(string) string { return "" }
	if err := archiveRun(context.Background(), getenv, &out, reg, readings, overlayFile, row, dir); err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"raw", "public"} {
		out.Reset()
		file := filepath.Join(dir, form+".json")
		a := rejudgeArgs{from: filepath.Join(dir, form), overlay: overlayFile, out: file}
		if err := rejudge(context.Background(), getenv, &out, a); err != nil {
			t.Fatal(err)
		}
		first, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if said := strings.Contains(out.String(), redactedLimit); said != (form == "public") {
			t.Errorf("%s: %s", form, out.String())
		}
		out.Reset()
		a.until, a.reuse = "2026-12-09", file
		if err := rejudge(context.Background(), getenv, &out, a); err != nil {
			t.Fatal(err)
		}
		again, _ := os.ReadFile(file)
		if !bytes.Equal(first, again) || !strings.Contains(out.String(), "0 judged, 1 kept") {
			t.Errorf("%s again: %s\n%s", form, out.String(), again)
		}
	}
	// The default source is the private bucket, which needs its credentials.
	err := rejudge(context.Background(), getenv, &out, rejudgeArgs{from: "r2", overlay: overlayFile, out: filepath.Join(dir, "no.json")})
	if err == nil || !strings.Contains(err.Error(), "ARCHIVE_RAW_SECRET_ACCESS_KEY") {
		t.Errorf("r2 without credentials: %v", err)
	}
}

// Only an absent earlier series is none: anything else that is not a recomputed series would switch
// off the check for lost runs, or be deployed in its place.
func TestPreviousAndKeptSeries(t *testing.T) {
	const row = `{"source":"rejudge","generatedAt":"2026-12-09T03:17:00Z","specVersion":"s","servers":{"active":1,"deleted":0,"deprecated":0,"other":0},"remotes":{"active":1,"deleted":0,"deprecated":0,"other":0},"active":{"facts":{"N":{"pass":1,"fail":0,"unknown":0,"n/a":0},"H":{"pass":1,"fail":0,"unknown":0,"n/a":0},"C":{"pass":1,"fail":0,"unknown":0,"n/a":0},"L":{"pass":1,"fail":0,"unknown":0,"n/a":0},"S":{"pass":1,"fail":0,"unknown":0,"n/a":0}}}}`
	good := `{"historyVersion":1,"license":"CC0-1.0","source":"https://registry.modelcontextprotocol.io","inputs":"raw","rules":{"specVersion":"s","overlaySha256":"o","code":"c"},"rows":[` + row + `]}`
	status, body := 200, good
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/gone":
			w.WriteHeader(http.StatusNotFound)
		case status == http.StatusFound:
			http.Redirect(w, r, "/gone", status)
		default:
			w.WriteHeader(status)
			io.WriteString(w, body)
		}
	}))
	defer server.Close()
	defer func(tr http.RoundTripper) { historyTransport = tr }(historyTransport)
	historyTransport = server.Client().Transport
	url := server.URL + "/v0/history-current.json"
	out := filepath.Join(t.TempDir(), "kept.json")
	keep := func() error {
		os.Remove(out)
		return keepSeries(context.Background(), io.Discard, url, out)
	}

	if err := keep(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != good {
		t.Errorf("kept %s", b)
	}
	status = http.StatusNotFound
	if err := keep(); err != nil {
		t.Errorf("absent: %v", err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("something was written for an absent series")
	}
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"empty object":  {200, `{}`},
		"not JSON":      {200, `<html>`},
		"no rows":       {200, strings.Replace(good, row, "", 1)},
		"no rules":      {200, strings.Replace(good, `"code":"c"`, `"code":""`, 1)},
		"no inputs":     {200, strings.Replace(good, `"inputs":"raw",`, "", 1)},
		"run rows":      {200, strings.Replace(good, `"source":"rejudge"`, `"source":"run"`, 1)},
		"redirect":      {http.StatusFound, ""},
		"forbidden":     {403, ""},
		"another error": {400, good},
	} {
		status, body = answer.status, answer.body
		if err := keep(); err == nil {
			t.Errorf("%s: kept", name)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: written", name)
		}
		if s, _, err := previousSeries(context.Background(), url); err == nil {
			t.Errorf("%s: reuse took it (%v)", name, s)
		}
	}
}

// A second run updates an index that exists, with If-Match. R2 answers a GET that accepts gzip, as
// Go's client does unless told otherwise, with a weak ETag, which If-Match never matches: the first
// real run worked (If-None-Match: *) and every later one failed with "it changed under every
// attempt". The fake does the same, so this fails when the request asks for compression.
func TestSecondRunUpdatesIndex(t *testing.T) {
	reg, readings, row := archiveFiles(t)
	buckets := newBuckets()
	server := httptest.NewServer(buckets)
	defer server.Close()
	defer func(f func(string) string) { archiveEndpoint = f }(archiveEndpoint)
	archiveEndpoint = func(string) string { return server.URL }
	env := fullEnv()
	getenv := func(k string) string { return env[k] }
	dir := filepath.Dir(row)
	for _, n := range []string{"1", "2", "3"} {
		next := filepath.Join(dir, "row"+n+".json")
		body := `{"source":"run","runId":"` + n + `","generatedAt":"2026-12-09T0` + n + `:17:00Z","specVersion":"0.17-draft"}`
		if err := os.WriteFile(next, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := archiveRun(context.Background(), getenv, io.Discard, reg, readings, overlayFile, next, ""); err != nil {
			t.Fatalf("run %s: %v", n, err)
		}
	}
	for _, path := range []string{rawPath, pubPath} {
		var idx archive.Index
		if err := json.Unmarshal(buckets.objects[path+"index.json"], &idx); err != nil || len(idx.Runs) != 3 {
			t.Errorf("%s: %d runs, %v", path, len(idx.Runs), err)
		}
	}
}
