package archive

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrNotFound is returned for an object a store does not have.
var ErrNotFound = errors.New("not found")

// Reader reads an archive.
type Reader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// Store reads and writes one.
type Store interface {
	Reader
	Put(ctx context.Context, key string, body []byte, contentType, cacheControl string) error
}

// Dir is a store in a local directory: for a dry run and for a downloaded copy.
type Dir string

func (d Dir) Get(_ context.Context, key string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(string(d), filepath.FromSlash(key)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}

// Put writes through a temporary file. The files are private to the user: the raw form has the
// Registry's URLs unredacted.
func (d Dir) Put(_ context.Context, key string, body []byte, _, _ string) error {
	path := filepath.Join(string(d), filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// attempts and retryWait are how a request to a store over HTTP is repeated.
const attempts = 3

var retryWait = 5 * time.Second

// maxStored bounds what is read of one stored object.
const maxStored = 256 << 20

// do sends the request that newRequest makes, again after a network error, a 5xx or a 429. Its
// errors name neither the URL nor anything the server said but an S3 error code: the host of a
// private bucket holds the account's id, and S3 repeats the access key id in some answers.
func do(ctx context.Context, client *http.Client, newRequest func() (*http.Request, error)) ([]byte, error) {
	var last error
	for attempt := range attempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(retryWait):
			}
		}
		req, err := newRequest()
		if err != nil {
			return nil, errors.New("the request cannot be made")
		}
		res, err := client.Do(req)
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			last = fmt.Errorf("%s: %s", req.Method, strings.ReplaceAll(err.Error(), req.URL.Hostname(), "<host>"))
			continue
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxStored+1))
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusNotFound && req.Method == http.MethodGet && errorCode(body) != "NoSuchBucket":
			return nil, ErrNotFound
		case res.StatusCode != http.StatusOK:
			last = fmt.Errorf("%s: HTTP %d %s", req.Method, res.StatusCode, errorCode(body))
			if res.StatusCode < 500 && res.StatusCode != http.StatusTooManyRequests {
				return nil, last
			}
		case err != nil:
			last = fmt.Errorf("%s: reading the answer failed", req.Method)
		case len(body) > maxStored:
			return nil, errors.New("the object is larger than a run can be")
		default:
			return body, nil
		}
	}
	return nil, last
}

// errorCode is the <Code> of an S3 error answer, letters only, or "".
func errorCode(body []byte) string {
	_, rest, ok := strings.Cut(string(body), "<Code>")
	code, _, ok2 := strings.Cut(rest, "</Code>")
	if !ok || !ok2 || len(code) > 64 || strings.IndexFunc(code, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) >= 0 {
		return ""
	}
	return code
}

// HTTP reads the public form from its hostname.
type HTTP struct {
	Base      string
	Client    *http.Client
	UserAgent string
}

func (h HTTP) Get(ctx context.Context, key string) ([]byte, error) {
	return do(ctx, h.Client, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.Base, "/")+"/"+key, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", h.UserAgent)
		return req, nil
	})
}
