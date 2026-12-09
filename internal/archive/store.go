package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

// ErrPrecondition is returned for a conditional write whose condition did not hold.
var ErrPrecondition = errors.New("the object is not as expected")

// Reader reads an archive.
type Reader interface {
	Get(ctx context.Context, key string) ([]byte, error)
}

// Store reads and writes one.
type Store interface {
	Reader
	// GetVersion also returns what names this content of the object, for PutOptions.IfMatch.
	GetVersion(ctx context.Context, key string) ([]byte, string, error)
	// Put writes the object, or returns ErrPrecondition when o's condition does not hold.
	Put(ctx context.Context, key string, body []byte, o PutOptions) error
}

// PutOptions are a write's headers and its condition.
type PutOptions struct {
	ContentType, CacheControl string
	// IfNoneMatch writes only an object that is not there yet.
	IfNoneMatch bool
	// IfMatch writes only over the content it names.
	IfMatch string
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

func (d Dir) GetVersion(ctx context.Context, key string) ([]byte, string, error) {
	b, err := d.Get(ctx, key)
	if err != nil {
		return nil, "", err
	}
	return b, version(b), nil
}

func version(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Put writes through a temporary file. The files are private to the user: the raw form has the
// Registry's URLs unredacted. IfMatch is not atomic here: a directory has one writer.
func (d Dir) Put(ctx context.Context, key string, body []byte, o PutOptions) error {
	path := filepath.Join(string(d), filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if o.IfMatch != "" {
		_, v, err := d.GetVersion(ctx, key)
		if errors.Is(err, ErrNotFound) || err == nil && v != o.IfMatch {
			return ErrPrecondition
		}
		if err != nil {
			return err
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if o.IfNoneMatch {
		// A link, unlike a rename, does not replace what is there.
		if err := os.Link(tmp.Name(), path); errors.Is(err, os.ErrExist) {
			return ErrPrecondition
		} else {
			return err
		}
	}
	return os.Rename(tmp.Name(), path)
}

// attempts and retryWait are how a request to a store over HTTP is repeated.
const attempts = 3

var retryWait = 5 * time.Second

// maxStored bounds what is read of one stored object.
const maxStored = 256 << 20

// do sends the request that newRequest makes, again after a network error, a 5xx or a 429. Its
// errors name neither the URL nor anything the server said but an S3 error code: the host of a
// private bucket holds the account's id, and S3 repeats the access key id in some answers.
func do(ctx context.Context, client *http.Client, newRequest func() (*http.Request, error)) ([]byte, http.Header, error) {
	var last error
	for attempt := range attempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(retryWait):
			}
		}
		req, err := newRequest()
		if err != nil {
			return nil, nil, errors.New("the request cannot be made")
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
			return nil, nil, ErrNotFound
		case res.StatusCode == http.StatusPreconditionFailed || res.StatusCode == http.StatusConflict:
			return nil, nil, ErrPrecondition
		case res.StatusCode != http.StatusOK:
			last = fmt.Errorf("%s: HTTP %d %s", req.Method, res.StatusCode, errorCode(body))
			if res.StatusCode < 500 && res.StatusCode != http.StatusTooManyRequests {
				return nil, nil, last
			}
		case err != nil:
			last = fmt.Errorf("%s: reading the answer failed", req.Method)
		case len(body) > maxStored:
			return nil, nil, errors.New("the object is larger than a run can be")
		default:
			return body, res.Header, nil
		}
	}
	return nil, nil, last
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
	b, _, err := do(ctx, h.Client, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(h.Base, "/")+"/"+key, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", h.UserAgent)
		return req, nil
	})
	return b, err
}
