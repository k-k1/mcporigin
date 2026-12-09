package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/k-k1/mcporigin/internal/archive"
	"github.com/k-k1/mcporigin/internal/feed"
	"github.com/k-k1/mcporigin/internal/overlay"
)

// The environment of the archive. The names are the contract with the workflow; no value of the
// credentials or of the key is ever printed.
const (
	envArchiveEnabled  = "ARCHIVE_ENABLED"
	envArchiveAccount  = "ARCHIVE_R2_ACCOUNT_ID"
	envRawKey          = "ARCHIVE_RAW_KEY"
	envRawKeyID        = "ARCHIVE_RAW_ACCESS_KEY_ID"
	envRawSecret       = "ARCHIVE_RAW_SECRET_ACCESS_KEY"
	envPublicKeyID     = "ARCHIVE_PUBLIC_ACCESS_KEY_ID"
	envPublicSecretKey = "ARCHIVE_PUBLIC_SECRET_ACCESS_KEY"
)

// The buckets are named here and nowhere else, so that no setting can send one form to the other's.
const (
	rawBucket    = "mcporigin-archive-raw"
	publicBucket = "mcporigin-archive-public"
)

// archiveEndpoint is R2's S3 API for an account; tests replace it.
var archiveEndpoint = func(account string) string { return "https://" + account + ".r2.cloudflarestorage.com" }

// accountID is Cloudflare's form of one. It becomes part of a host name, so nothing else is let in.
var accountID = regexp.MustCompile(`^[0-9a-f]{32}$`)

func r2Store(getenv func(string) string, bucket, keyID, secret string) (*archive.S3, error) {
	account := getenv(envArchiveAccount)
	if !accountID.MatchString(account) {
		return nil, fmt.Errorf("%s is not a Cloudflare account id (32 hex digits)", envArchiveAccount)
	}
	return &archive.S3{
		Endpoint: archiveEndpoint(account), Bucket: bucket,
		AccessKeyID: getenv(keyID), SecretAccessKey: getenv(secret), Region: "auto",
		Client: &http.Client{
			Timeout: 5 * time.Minute,
			// A redirect would send a signed request somewhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// rawKey is the key of the raw form, or nil when none is set.
func rawKey(getenv func(string) string) ([]byte, error) {
	if getenv(envRawKey) == "" {
		return nil, nil
	}
	key, err := archive.ParseKey(getenv(envRawKey))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", envRawKey, err)
	}
	return key, nil
}

func missingEnv(getenv func(string) string, names ...string) error {
	var missing []string
	for _, n := range names {
		if getenv(n) == "" {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("not set: %s (README, Archive)", strings.Join(missing, ", "))
	}
	return nil
}

// archiveStores says where this run's inputs go: nil stores and no error while the archive is not
// switched on. Once it is, everything it needs has to be there.
func archiveStores(getenv func(string) string) (raw, public archive.Store, err error) {
	switch v := getenv(envArchiveEnabled); v {
	case "", "false":
		return nil, nil, nil
	case "true":
	default:
		return nil, nil, fmt.Errorf("%s is neither true nor false", envArchiveEnabled)
	}
	if err := missingEnv(getenv, envArchiveAccount, envRawKey, envRawKeyID, envRawSecret, envPublicKeyID, envPublicSecretKey); err != nil {
		return nil, nil, fmt.Errorf("%s is true, but %w", envArchiveEnabled, err)
	}
	r, err := r2Store(getenv, rawBucket, envRawKeyID, envRawSecret)
	if err != nil {
		return nil, nil, err
	}
	p, err := r2Store(getenv, publicBucket, envPublicKeyID, envPublicSecretKey)
	if err != nil {
		return nil, nil, err
	}
	return r, p, nil
}

// runArchive stores the inputs of the publication that publish just made, in both forms
// (SPEC.md, Archive).
func runArchive(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("archive", flag.ExitOnError)
	regPath := fs.String("registry", "data/registry.json", "registry file from sync, as published from")
	statePath := fs.String("readings", "data/readings.json", "readings file, as published from")
	ovPath := fs.String("overlay", "overlay/organisations.json", "overlay file")
	rowPath := fs.String("row", "data/history-row.json", "the publication's row, from publish: which run this is")
	dir := fs.String("dir", "", "dry run: write both forms under this directory (raw/ and public/) instead of R2")
	_ = fs.Parse(args)
	if err := archiveRun(ctx, os.Getenv, os.Stdout, *regPath, *statePath, *ovPath, *rowPath, *dir); err != nil {
		return fmt.Errorf("archive: %w", err)
	}
	return nil
}

func archiveRun(ctx context.Context, getenv func(string) string, w io.Writer, regPath, statePath, ovPath, rowPath, dir string) error {
	var rawStore, publicStore archive.Store
	if dir != "" {
		rawStore, publicStore = archive.Dir(dir+"/raw"), archive.Dir(dir+"/public")
	} else {
		var err error
		if rawStore, publicStore, err = archiveStores(getenv); err != nil {
			return err
		}
		if rawStore == nil {
			fmt.Fprintf(w, "::notice::archive: %s is not true; this run's inputs are not archived (README, Archive)\n", envArchiveEnabled)
			return nil
		}
	}

	// Required for R2 (above); a dry run encrypts when it is given one.
	key, err := rawKey(getenv)
	if err != nil {
		return err
	}
	var row feed.HistoryRow
	if err := readJSON(rowPath, &row); err != nil {
		return err
	}
	run := archive.Run{GeneratedAt: row.GeneratedAt, RunID: row.RunID, SpecVersion: row.SpecVersion, OverlayCommit: row.OverlayCommit}
	registryJSON, err := os.ReadFile(regPath)
	if err != nil {
		return err
	}
	// As publish: no readings file is no readings.
	readingsJSON, err := os.ReadFile(statePath)
	if errors.Is(err, os.ErrNotExist) {
		readingsJSON, err = []byte("[]"), nil
	}
	if err != nil {
		return err
	}
	entries, readings, err := archive.ParseInputs(registryJSON, readingsJSON)
	if err != nil {
		return err
	}
	ov, err := overlay.Load(ovPath)
	if err != nil {
		return err
	}

	raw, err := archive.Encode(archive.Raw{ArchiveVersion: archive.Version, Form: archive.FormRaw, Run: run, Registry: json.RawMessage(registryJSON), Readings: json.RawMessage(readingsJSON)})
	if err != nil {
		return err
	}
	if key != nil {
		if raw, err = archive.Seal(key, raw); err != nil {
			return err
		}
	}
	redacted, err := archive.Encode(archive.Redact(run, feed.Build(entries, ov, readings)))
	if err != nil {
		return err
	}
	if err := archive.Add(ctx, rawStore, archive.FormRaw, run, raw, archive.KeyID(key)); err != nil {
		return fmt.Errorf("raw form: %w", err)
	}
	if err := archive.Add(ctx, publicStore, archive.FormRedacted, run, redacted, ""); err != nil {
		return fmt.Errorf("public form: %w", err)
	}
	fmt.Fprintf(w, "archive: inputs of %s stored; raw %d bytes, redacted %d bytes\n", run.GeneratedAt, len(raw), len(redacted))
	return nil
}

// overlayAndRules loads the overlay and names what judges with it.
func overlayAndRules(path string) (*overlay.Overlay, archive.Rules, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, archive.Rules{}, err
	}
	ov, err := overlay.Load(path)
	if err != nil {
		return nil, archive.Rules{}, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, archive.Rules{}, err
	}
	f, err := os.Open(self)
	if err != nil {
		return nil, archive.Rules{}, err
	}
	defer f.Close()
	code := sha256.New()
	if _, err := io.Copy(code, f); err != nil {
		return nil, archive.Rules{}, err
	}
	sum := sha256.Sum256(b)
	return ov, archive.Rules{SpecVersion: feed.SpecVersion, OverlaySHA256: hex.EncodeToString(sum[:]), Code: hex.EncodeToString(code.Sum(nil))}, nil
}
