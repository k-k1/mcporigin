package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cacheReadings = `[{"url":"https://a.example.com/mcp?token=QUERYSECRET","at":"2026-12-09T03:17:00Z"}]`

func cacheEnv(key string) func(string) string {
	return func(k string) string {
		if k == envRawKey {
			return key
		}
		return ""
	}
}

func testKey(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

func cachePaths(t *testing.T) (dir, readings, sealed string) {
	dir = t.TempDir()
	return dir, filepath.Join(dir, "readings.json"), filepath.Join(dir, "readings.sealed")
}

func TestCacheRoundTripKeepsNoURLInTheClear(t *testing.T) {
	dir, readings, sealed := cachePaths(t)
	if err := os.WriteFile(readings, []byte(cacheReadings), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cacheSeal(cacheEnv(testKey(1)), &out, []string{"-in", readings, "-out", sealed}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("QUERYSECRET")) || bytes.Contains(b, []byte("example.com")) {
		t.Fatal("the sealed file holds a URL in the clear")
	}
	// A temporary file is not left beside it.
	if es, _ := os.ReadDir(dir); len(es) != 2 {
		t.Fatalf("files left: %v", es)
	}
	os.Remove(readings)
	if err := cacheOpen(cacheEnv(testKey(1)), &out, []string{"-in", sealed, "-out", readings}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(readings)
	if err != nil || string(got) != cacheReadings {
		t.Fatalf("restored %q, %v", got, err)
	}
}

// The workflow saves on the step's output alone: it is written when the file was, and not by open,
// by a seal that failed, or by a run with no key.
func TestCacheSealSaysSealedOnlyWhenItWas(t *testing.T) {
	dir, readings, sealed := cachePaths(t)
	output := filepath.Join(dir, "output")
	env := func(key string) func(string) string {
		return func(k string) string {
			if k == "GITHUB_OUTPUT" {
				return output
			}
			return cacheEnv(key)(k)
		}
	}
	args := []string{"-in", readings, "-out", sealed}
	os.WriteFile(readings, []byte(cacheReadings), 0o644)
	if err := cacheSeal(env(""), &bytes.Buffer{}, args); err != nil {
		t.Fatal(err)
	}
	if err := cacheSeal(env("bad"), &bytes.Buffer{}, args); err == nil {
		t.Fatal("a bad key was accepted")
	}
	os.WriteFile(readings, []byte("nope"), 0o644)
	if err := cacheSeal(env(testKey(1)), &bytes.Buffer{}, args); err == nil {
		t.Fatal("bad readings were sealed")
	}
	os.WriteFile(readings, []byte(cacheReadings), 0o644)
	if err := cacheSeal(env(testKey(1)), &bytes.Buffer{}, args); err != nil {
		t.Fatal(err)
	}
	if err := cacheOpen(env(testKey(1)), &bytes.Buffer{}, []string{"-in", sealed, "-out", filepath.Join(dir, "other")}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(output); string(b) != "sealed=true\nkey=valid\n" {
		t.Fatalf("output %q: want one sealed line, from the last seal, then open's own flag", b)
	}
}

func TestCacheSealWithoutKeySavesNothing(t *testing.T) {
	_, readings, sealed := cachePaths(t)
	os.WriteFile(readings, []byte(cacheReadings), 0o644)
	os.WriteFile(sealed, []byte("left from before"), 0o644)
	var out bytes.Buffer
	if err := cacheSeal(cacheEnv(""), &out, []string{"-in", readings, "-out", sealed}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sealed); err == nil {
		t.Fatal("a sealed file exists without a key")
	}
}

func TestCacheSealRefusesABadKeyAndBadReadings(t *testing.T) {
	_, readings, sealed := cachePaths(t)
	os.WriteFile(readings, []byte(cacheReadings), 0o644)
	err := cacheSeal(cacheEnv("not a key"), &bytes.Buffer{}, []string{"-in", readings, "-out", sealed})
	if err == nil || strings.Contains(err.Error(), "not a key") {
		t.Fatalf("a bad key: %v", err)
	}
	os.WriteFile(readings, []byte(`{"not":"a list"}`), 0o644)
	if err := cacheSeal(cacheEnv(testKey(1)), &bytes.Buffer{}, []string{"-in", readings, "-out", sealed}); err == nil {
		t.Fatal("readings that are not a list were sealed")
	}
	if _, err := os.Stat(sealed); err == nil {
		t.Fatal("a sealed file was written")
	}
}

// Whatever the restored entry is, open does not fail and does not write readings.
func TestCacheOpenRejectsWhatItCannotUse(t *testing.T) {
	for name, tc := range map[string]struct {
		stored string // "" for no file
		key    string
	}{
		"no entry":           {"", testKey(1)},
		"old plain readings": {cacheReadings, testKey(1)},
		"empty":              {" ", testKey(1)},
		"truncated":          {"MCPORAW1abc", testKey(1)},
		"garbage":            {"MCPORAW1" + strings.Repeat("x", 80), testKey(1)},
	} {
		t.Run(name, func(t *testing.T) {
			_, readings, sealed := cachePaths(t)
			if tc.stored != "" {
				os.WriteFile(sealed, []byte(tc.stored), 0o644)
			}
			var out bytes.Buffer
			if err := cacheOpen(cacheEnv(tc.key), &out, []string{"-in", sealed, "-out", readings}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(readings); err == nil {
				t.Fatal("readings were written")
			}
			if strings.Contains(out.String(), "QUERYSECRET") {
				t.Fatal("the output holds a URL")
			}
		})
	}
}

func TestCacheOpenWithTheWrongOrNoKey(t *testing.T) {
	for name, key := range map[string]string{"another key": testKey(2), "no key": "", "bad key": "x"} {
		t.Run(name, func(t *testing.T) {
			_, readings, sealed := cachePaths(t)
			os.WriteFile(readings, []byte(cacheReadings), 0o644)
			if err := cacheSeal(cacheEnv(testKey(1)), &bytes.Buffer{}, []string{"-in", readings, "-out", sealed}); err != nil {
				t.Fatal(err)
			}
			os.Remove(readings)
			if err := cacheOpen(cacheEnv(key), &bytes.Buffer{}, []string{"-in", sealed, "-out", readings}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(readings); err == nil {
				t.Fatal("readings were written")
			}
		})
	}
}

func TestCacheOpenKeepsReadingsThatAreThere(t *testing.T) {
	_, readings, sealed := cachePaths(t)
	os.WriteFile(readings, []byte(cacheReadings), 0o644)
	if err := cacheSeal(cacheEnv(testKey(1)), &bytes.Buffer{}, []string{"-in", readings, "-out", sealed}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(readings, []byte("[]"), 0o644)
	var out bytes.Buffer
	if err := cacheOpen(cacheEnv(testKey(1)), &out, []string{"-in", sealed, "-out", readings}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "already") {
		t.Fatalf("open did not say it kept the file: %q", out.String())
	}
	if b, _ := os.ReadFile(readings); string(b) != "[]" {
		t.Fatalf("replaced: %s", b)
	}
}

func TestCacheCheckAdoptsOrDropsTheFormerCache(t *testing.T) {
	_, readings, _ := cachePaths(t)
	var out bytes.Buffer
	if err := cacheCheck(&out, []string{"-file", readings}); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(readings, []byte(cacheReadings), 0o644)
	if err := cacheCheck(&out, []string{"-file", readings}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(readings); err != nil {
		t.Fatal("a good former cache was dropped")
	}
	os.WriteFile(readings, []byte(`<html>`), 0o644)
	if err := cacheCheck(&out, []string{"-file", readings}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(readings); err == nil {
		t.Fatal("a damaged former cache was kept")
	}
}

// `key=valid` is said before any file is looked at, and only for a key that parses.
func TestCacheOpenSaysWhetherTheKeyIsValid(t *testing.T) {
	for name, tc := range map[string]struct {
		key  string
		want string
	}{"unset": {"", ""}, "invalid": {"not base64!", ""}, "short": {base64.StdEncoding.EncodeToString([]byte("short")), ""}, "valid": {testKey(1), "key=valid\n"}} {
		t.Run(name, func(t *testing.T) {
			dir, readings, sealed := cachePaths(t) // no sealed file: nothing was restored
			output := filepath.Join(dir, "output")
			env := func(k string) string {
				if k == "GITHUB_OUTPUT" {
					return output
				}
				return cacheEnv(tc.key)(k)
			}
			if err := cacheOpen(env, &bytes.Buffer{}, []string{"-in", sealed, "-out", readings}); err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(output)
			if string(b) != tc.want {
				t.Fatalf("output %q, want %q", b, tc.want)
			}
		})
	}
}
