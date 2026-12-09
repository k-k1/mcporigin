package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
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
		if r.Header.Get("If-None-Match") == "*" && have != nil || r.Header.Get("If-Match") != "" && (have == nil || r.Header.Get("If-Match") != etag(have)) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		b.objects[r.URL.Path], _ = io.ReadAll(r.Body)
		b.caching[r.URL.Path] = r.Header.Get("Cache-Control")
	case have == nil:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.Header().Set("ETag", etag(have))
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

// Only an absent earlier series is none: one that cannot be read would switch off the check for lost
// runs.
func TestPreviousSeries(t *testing.T) {
	dir := t.TempDir()
	if s, err := previousSeries(context.Background(), filepath.Join(dir, "none.json")); s != nil || err != nil {
		t.Errorf("absent: %v %v", s, err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := previousSeries(context.Background(), bad); err == nil {
		t.Error("an unreadable series passed")
	}
}
