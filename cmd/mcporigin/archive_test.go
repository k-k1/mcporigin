package main

import (
	"bytes"
	"context"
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

// bucketServer is the two buckets, kept in memory; status, when set, answers every request.
type bucketServer struct {
	mu      sync.Mutex
	objects map[string][]byte
	status  int
}

func (b *bucketServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.status != 0:
		w.WriteHeader(b.status)
	case !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="+strings.Split(r.URL.Path, "/")[1]+"-id/"):
		w.WriteHeader(http.StatusForbidden)
	case r.Method == http.MethodPut:
		b.objects[r.URL.Path], _ = io.ReadAll(r.Body)
	case b.objects[r.URL.Path] == nil:
		w.WriteHeader(http.StatusNotFound)
	default:
		w.Write(b.objects[r.URL.Path])
	}
}

func fullEnv() map[string]string {
	return map[string]string{
		"ARCHIVE_ENABLED": "true", "ARCHIVE_R2_ACCOUNT_ID": "acct",
		"ARCHIVE_RAW_BUCKET": "raw", "ARCHIVE_RAW_ACCESS_KEY_ID": "raw-id", "ARCHIVE_RAW_SECRET_ACCESS_KEY": "RAWSECRETVALUE",
		"ARCHIVE_PUBLIC_BUCKET": "pub", "ARCHIVE_PUBLIC_ACCESS_KEY_ID": "pub-id", "ARCHIVE_PUBLIC_SECRET_ACCESS_KEY": "PUBSECRETVALUE",
	}
}

func TestArchiveGating(t *testing.T) {
	reg, readings, row := archiveFiles(t)
	buckets := &bucketServer{objects: map[string][]byte{}}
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
		for _, secret := range []string{"RAWSECRETVALUE", "PUBSECRETVALUE", "raw-id", "pub-id"} {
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
	env = fullEnv()
	env["ARCHIVE_PUBLIC_BUCKET"] = "raw"
	if _, err := run(env); err == nil {
		t.Error("one bucket for both forms passed")
	}
	if len(buckets.objects) != 0 {
		t.Fatalf("something was sent: %d objects", len(buckets.objects))
	}
	// A failed upload fails: refused credentials.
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
	for _, key := range []string{"/raw/index.json", "/raw/runs/20261209T031700Z.json.gz", "/pub/index.json", "/pub/runs/20261209T031700Z.json.gz"} {
		if buckets.objects[key] == nil {
			t.Errorf("no %s", key)
		}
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
		if err := rejudge(context.Background(), getenv, &out, filepath.Join(dir, form), overlayFile, "", "", "", file); err != nil {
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
		if err := rejudge(context.Background(), getenv, &out, filepath.Join(dir, form), overlayFile, "", "2026-12-09", file, file); err != nil {
			t.Fatal(err)
		}
		again, _ := os.ReadFile(file)
		if !bytes.Equal(first, again) || !strings.Contains(out.String(), "0 judged, 1 kept") {
			t.Errorf("%s again: %s\n%s", form, out.String(), again)
		}
	}
	// The default source is the private bucket, which needs its credentials.
	err := rejudge(context.Background(), getenv, &out, "r2", overlayFile, "", "", "", filepath.Join(dir, "no.json"))
	if err == nil || !strings.Contains(err.Error(), "ARCHIVE_RAW_SECRET_ACCESS_KEY") {
		t.Errorf("r2 without credentials: %v", err)
	}
}
