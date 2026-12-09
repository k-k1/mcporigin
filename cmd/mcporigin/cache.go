package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/k-k1/mcporigin/internal/archive"
	"github.com/k-k1/mcporigin/internal/reading"
)

// The readings are the state of the next run, and they hold the Registry's URLs as they are, tokens
// included. The workflow's cache is readable by pull requests from forks, so it never holds them in
// the clear: `cache seal` makes the file the cache keeps, with the raw key and the archive's own
// encryption (SPEC.md, Archive, Where the raw form may be), and `cache open` reads it back.
//
// Neither command fails the run for what a cache holds. A cache is an optimisation: one that cannot
// be used is reported and the run goes on as one with no cache.
func runCache(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: mcporigin cache seal|open|check [flags]")
	}
	switch args[0] {
	case "seal":
		return cacheSeal(os.Getenv, os.Stdout, args[1:])
	case "open":
		return cacheOpen(os.Getenv, os.Stdout, args[1:])
	case "check":
		return cacheCheck(os.Stdout, args[1:])
	}
	return fmt.Errorf("cache: unknown command %q", args[0])
}

// cacheSeal writes the sealed copy of the readings. With no key it writes nothing, and removes a
// sealed file that is there: a run that cannot seal saves no cache.
func cacheSeal(getenv func(string) string, w io.Writer, args []string) error {
	fs := flag.NewFlagSet("cache seal", flag.ExitOnError)
	in := fs.String("in", "data/readings.json", "readings file")
	out := fs.String("out", "data/readings.sealed", "sealed file the cache keeps")
	_ = fs.Parse(args)

	key, err := rawKey(getenv)
	if err != nil {
		return err
	}
	if key == nil {
		if err := os.Remove(*out); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		fmt.Fprintf(w, "cache: no %s: the readings are not cached\n", envRawKey)
		return nil
	}
	b, err := os.ReadFile(*in)
	if err != nil {
		return err
	}
	if _, err := parseReadings(b); err != nil {
		return fmt.Errorf("cache: %s: %w", *in, err)
	}
	var z bytes.Buffer
	gz := gzip.NewWriter(&z)
	if _, err := gz.Write(b); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	sealed, err := archive.Seal(key, z.Bytes())
	if err != nil {
		return err
	}
	if err := writeAtomic(*out, sealed); err != nil {
		return err
	}
	// Said only now, when the key was checked and the file was written whole: the workflow saves the
	// cache on this alone, not on a file being there (the restore leaves one).
	if err := stepOutput(getenv, "sealed=true"); err != nil {
		return err
	}
	fmt.Fprintf(w, "cache: %d bytes of readings sealed\n", len(b))
	return nil
}

// cacheOpen restores the readings from the sealed file. It writes nothing, and exits 0, when there
// is no file, no key, or the file is not one this key can open (a cache from before the sealing, a
// rotated key, a damaged entry): the run then starts from the readings it can find, as it does with
// no cache. It never replaces a readings file that is there.
func cacheOpen(getenv func(string) string, w io.Writer, args []string) error {
	fs := flag.NewFlagSet("cache open", flag.ExitOnError)
	in := fs.String("in", "data/readings.sealed", "sealed file the cache kept")
	out := fs.String("out", "data/readings.json", "readings file to write")
	_ = fs.Parse(args)

	skip := func(format string, a ...any) error {
		fmt.Fprintf(w, "cache: "+format+"\n", a...)
		return nil
	}
	// A workflow command, which the runner shows as an annotation of the run.
	warn := func(format string, a ...any) error {
		fmt.Fprintf(w, "::warning::cache: "+format+"\n", a...)
		return nil
	}
	// The key first, whatever the file: a run says `key=valid` only when it can seal what it
	// takes, and only such a run may take the readings of the former, unsealed cache (the workflow
	// waits for this output). A gate that is true says the branch and the event fit, not that the
	// secret is set.
	key, err := rawKey(getenv)
	if err != nil {
		return warn("%v: the cached readings are not used", err)
	}
	if key == nil {
		return skip("no %s: the cached readings are not used", envRawKey)
	}
	if err := stepOutput(getenv, "key=valid"); err != nil {
		return err
	}
	stored, err := os.ReadFile(*in)
	if errors.Is(err, os.ErrNotExist) {
		return skip("no sealed readings were restored")
	}
	if err != nil {
		return warn("%s cannot be read: %v", *in, err)
	}
	z, err := archive.Open(key, stored)
	if err != nil {
		return warn("the cached readings are not used: %v", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(z))
	if err != nil {
		return warn("the cached readings are not used: %v", err)
	}
	b, err := io.ReadAll(gz)
	if err != nil {
		return warn("the cached readings are not used: %v", err)
	}
	n, err := parseReadings(b)
	if err != nil {
		return warn("the cached readings are not used: %v", err)
	}
	if _, err := os.Stat(*out); err == nil {
		return skip("%s is there already: the cached readings are not used", *out)
	}
	if err := writeAtomic(*out, b); err != nil {
		return err
	}
	fmt.Fprintf(w, "cache: %d readings restored\n", n)
	return nil
}

// cacheCheck vets a readings file that a cache of the former, unsealed form restored: one that is
// not what `read` expects is removed, so that the run starts without it instead of failing on it.
func cacheCheck(w io.Writer, args []string) error {
	fs := flag.NewFlagSet("cache check", flag.ExitOnError)
	file := fs.String("file", "data/readings.json", "readings file")
	_ = fs.Parse(args)
	b, err := os.ReadFile(*file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		var n int
		if n, err = parseReadings(b); err == nil {
			fmt.Fprintf(w, "cache: %d readings of the former cache adopted; they are saved sealed\n", n)
			return nil
		}
	}
	fmt.Fprintf(w, "::warning::cache: %s of the former cache is not used: %v\n", *file, err)
	return os.Remove(*file)
}

func parseReadings(b []byte) (int, error) {
	var rs []reading.Reading
	if err := json.Unmarshal(b, &rs); err != nil {
		return 0, errors.New("not a list of readings")
	}
	return len(rs), nil
}

// writeAtomic leaves no half-written file for a later step to take for a whole one.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// stepOutput adds a line to the step's outputs, when the runner gives a file for them. Only flags,
// never a value from the readings or the key.
func stepOutput(getenv func(string) string, line string) error {
	f := getenv("GITHUB_OUTPUT")
	if f == "" {
		return nil
	}
	o, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := o.WriteString(line + "\n"); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}
