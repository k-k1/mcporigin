package archive

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

// S3 is one bucket of an S3-compatible service (R2), addressed by path and signed with AWS
// Signature Version 4. It is the one way to use an R2 token that is scoped to a single bucket, and
// reading and writing an object needs nothing a library would add.
type S3 struct {
	// Endpoint is the service's origin, without the bucket.
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
	Region          string // "auto" for R2
	Client          *http.Client
	now             func() time.Time
}

func (s *S3) Get(ctx context.Context, key string) ([]byte, error) {
	b, _, err := s.send(ctx, http.MethodGet, key, nil, nil)
	return b, err
}

func (s *S3) GetVersion(ctx context.Context, key string) ([]byte, string, error) {
	b, h, err := s.send(ctx, http.MethodGet, key, nil, nil)
	if err != nil {
		return nil, "", err
	}
	etag := h.Get("ETag")
	if etag == "" {
		return nil, "", errors.New("GET: no ETag")
	}
	// If-Match compares strongly, so a weak ETag never matches: R2 names a compressed answer so.
	if strings.HasPrefix(etag, "W/") {
		return nil, "", errors.New("GET: the ETag is weak, so If-Match could never match it")
	}
	return b, etag, nil
}

func (s *S3) Put(ctx context.Context, key string, body []byte, o PutOptions) error {
	header := map[string]string{"Content-Type": o.ContentType, "Cache-Control": o.CacheControl}
	if o.IfNoneMatch {
		header["If-None-Match"] = "*"
	}
	if o.IfMatch != "" {
		header["If-Match"] = o.IfMatch
	}
	_, _, err := s.send(ctx, http.MethodPut, key, body, header)
	return err
}

// send takes keys of this package only, which need no escaping.
func (s *S3) send(ctx context.Context, method, key string, body []byte, header map[string]string) ([]byte, http.Header, error) {
	return do(ctx, s.Client, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(s.Endpoint, "/")+"/"+s.Bucket+"/"+key, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		// Without this Go asks for gzip, and R2 then answers with a weak ETag, which If-Match refuses
		// (R2 docs, Conditional operations: "If-Match uses strong comparison"). Signed with the rest.
		req.Header.Set("Accept-Encoding", "identity")
		for k, v := range header {
			req.Header.Set(k, v)
		}
		now := time.Now
		if s.now != nil {
			now = s.now
		}
		s.sign(req, body, now())
		return req, nil
	})
}

// sign signs the host and every header the request has, and the body's hash.
func (s *S3) sign(req *http.Request, body []byte, at time.Time) {
	stamp := at.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	payload := sha256.Sum256(body)
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", hex.EncodeToString(payload[:]))

	values := map[string]string{"host": req.URL.Host}
	for k, v := range req.Header {
		values[strings.ToLower(k)] = strings.TrimSpace(strings.Join(v, ","))
	}
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	slices.Sort(names)
	var canonical strings.Builder
	for _, k := range names {
		canonical.WriteString(k + ":" + values[k] + "\n")
	}
	signed := strings.Join(names, ";")
	request := strings.Join([]string{req.Method, req.URL.EscapedPath(), req.URL.RawQuery, canonical.String(), signed, hex.EncodeToString(payload[:])}, "\n")
	requestSum := sha256.Sum256([]byte(request))
	scope := day + "/" + s.Region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(requestSum[:])

	mac := func(key []byte, data string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(data))
		return h.Sum(nil)
	}
	key := mac(mac(mac(mac([]byte("AWS4"+s.SecretAccessKey), day), s.Region), "s3"), "aws4_request")
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.AccessKeyID+"/"+scope+
		", SignedHeaders="+signed+", Signature="+hex.EncodeToString(mac(key, toSign)))
}
