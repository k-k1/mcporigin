// Package reading takes one unauthenticated reading of a remote MCP server: whether it challenges
// for OAuth, its protected resource metadata (RFC 9728) and its authorization server's metadata
// (RFC 8414 / OpenID Connect discovery). It never signs in, never calls a tool and never sends a
// credential.
package reading

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// Reading is what one reading found. Fields that were not reached stay empty.
type Reading struct {
	URL    string `json:"url"`
	At     string `json:"at"` // RFC 3339, UTC, second precision
	Status int    `json:"status,omitempty"`
	// Challenge is true when the remote answered 401 with a Bearer challenge.
	Challenge bool   `json:"challenge,omitempty"`
	PRMURL    string `json:"prmUrl,omitempty"`
	Resource  string `json:"resource,omitempty"`
	// AuthorizationServers is the PRM's list, as published.
	AuthorizationServers []string `json:"authorizationServers,omitempty"`
	// Issuer is the first listed authorization server whose metadata states the issuer it was
	// fetched for.
	Issuer string `json:"issuer,omitempty"`
	S256   bool   `json:"s256,omitempty"`
	DCR    bool   `json:"dcr,omitempty"`
	CIMD   bool   `json:"cimd,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Reader holds the HTTP client every reading uses.
type Reader struct {
	HTTP      *http.Client
	UserAgent string
}

// NewReader returns a Reader whose client dials public addresses only and follows no redirect.
// A redirect is recorded as the status it is: following one would read a document the remote did
// not publish at the address the specifications name.
func NewReader(userAgent string, timeout time.Duration) *Reader {
	d := &net.Dialer{Timeout: timeout}
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           publicOnly(d),
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &Reader{
		HTTP: &http.Client{
			Transport:     tr,
			Timeout:       timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		UserAgent: userAgent,
	}
}

// errNotPublic is returned when a name resolves to an address a public reading must not reach:
// a registry entry can name any host, including one that resolves inside the reader's network.
var errNotPublic = errors.New("address is not public")

func publicOnly(d *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		var last error = errNotPublic
		for _, ip := range ips {
			if !IsPublic(ip) {
				continue
			}
			c, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return c, nil
			}
			last = err
		}
		return nil, last
	}
}

// IsPublic reports whether ip is a globally routable unicast address.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2001:db8::/32"),
}

const maxBody = 1 << 20

// Read takes one reading of rawURL. It returns a Reading in every case; Error says where it
// stopped.
func (r *Reader) Read(ctx context.Context, rawURL string, now time.Time) Reading {
	out := Reading{URL: rawURL, At: now.UTC().Truncate(time.Second).Format(time.RFC3339)}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		out.Error = "not an https URL"
		return out
	}
	status, challenge, prmHint, err := r.probe(ctx, rawURL)
	out.Status = status
	if err != nil {
		out.Error = "remote: " + classify(err)
		return out
	}
	out.Challenge = challenge

	prm, prmURL, err := r.prm(ctx, u, prmHint)
	if err != nil {
		if challenge {
			out.Error = "prm: " + err.Error()
		}
		// A remote that does not challenge and publishes no PRM is an open server; that is a
		// finding, not an error.
		return out
	}
	out.PRMURL, out.Resource, out.AuthorizationServers = prmURL, prm.Resource, prm.AuthorizationServers
	for _, issuer := range prm.AuthorizationServers {
		md, err := r.asMetadata(ctx, issuer)
		if err != nil {
			out.Error = "as " + issuer + ": " + err.Error()
			continue
		}
		out.Error = ""
		out.Issuer = issuer
		out.S256 = contains(md.CodeChallengeMethods, "S256")
		out.DCR = md.RegistrationEndpoint != ""
		out.CIMD = md.CIMD
		break
	}
	return out
}

// probe sends an unauthenticated tools/list. The body is a valid JSON-RPC request so that a server
// that answers without authentication answers something meaningful; nothing in its answer is kept.
func (r *Reader) probe(ctx context.Context, rawURL string) (status int, challenge bool, prmHint string, err error) {
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, false, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	r.ua(req)
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return 0, false, "", err
	}
	defer resp.Body.Close()
	// The body is never read: an event stream may stay open, and the status and headers are all a
	// reading needs.
	if resp.StatusCode == http.StatusUnauthorized {
		for _, h := range resp.Header.Values("WWW-Authenticate") {
			scheme, params := parseChallenge(h)
			if strings.EqualFold(scheme, "Bearer") {
				return resp.StatusCode, true, params["resource_metadata"], nil
			}
		}
	}
	return resp.StatusCode, false, "", nil
}

type prmDoc struct {
	Resource             string   `json:"resource"`
	AuthorizationServers []string `json:"authorization_servers"`
}

// prm reads the protected resource metadata: the challenge's URL when there is one, else the
// path-inserted then the root well-known URL (RFC 9728 §3.1). Only an https URL on the remote's
// own origin is read from a challenge; anything else would let the remote send the reader anywhere.
func (r *Reader) prm(ctx context.Context, remote *url.URL, hint string) (prmDoc, string, error) {
	var candidates []string
	if hint != "" {
		h, err := url.Parse(hint)
		if err == nil && h.Scheme == "https" && strings.EqualFold(h.Host, remote.Host) {
			candidates = append(candidates, hint)
		}
	}
	base := "https://" + remote.Host + "/.well-known/oauth-protected-resource"
	if p := strings.TrimRight(remote.EscapedPath(), "/"); p != "" {
		candidates = append(candidates, base+p)
	}
	candidates = append(candidates, base)
	var last error
	for _, c := range candidates {
		var d prmDoc
		if err := r.getJSON(ctx, c, &d); err != nil {
			last = err
			continue
		}
		if d.Resource == "" || len(d.AuthorizationServers) == 0 {
			last = fmt.Errorf("%s: no resource or authorization_servers", c)
			continue
		}
		return d, c, nil
	}
	return prmDoc{}, "", last
}

type asDoc struct {
	Issuer               string   `json:"issuer"`
	CodeChallengeMethods []string `json:"code_challenge_methods_supported"`
	RegistrationEndpoint string   `json:"registration_endpoint"`
	CIMD                 bool     `json:"client_id_metadata_document_supported"`
}

// asMetadata reads an issuer's metadata in the MCP specification's order: RFC 8414 path insertion,
// OIDC path insertion, OIDC appending. A document whose issuer is not the one it was fetched for is
// refused, except for the empty-path/root-slash equivalence (RFC 3986 §6.2.3).
func (r *Reader) asMetadata(ctx context.Context, issuer string) (asDoc, error) {
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
		return asDoc{}, errors.New("issuer is not an https URL without query or fragment")
	}
	p := strings.TrimRight(u.EscapedPath(), "/")
	origin := "https://" + u.Host
	candidates := []string{origin + "/.well-known/oauth-authorization-server" + p}
	if p != "" {
		candidates = append(candidates, origin+"/.well-known/openid-configuration"+p, origin+p+"/.well-known/openid-configuration")
	} else {
		candidates = append(candidates, origin+"/.well-known/openid-configuration")
	}
	var last error
	for _, c := range candidates {
		var d asDoc
		if err := r.getJSON(ctx, c, &d); err != nil {
			last = err
			continue
		}
		if !SameIssuer(d.Issuer, issuer) {
			last = fmt.Errorf("%s states issuer %q", c, d.Issuer)
			continue
		}
		return d, nil
	}
	return asDoc{}, last
}

// SameIssuer compares issuers exactly, except that an empty path equals "/" (RFC 3986 §6.2.3,
// as accounts.google.com needs). No other normalisation: a looser compare would accept a
// document that names another issuer.
func SameIssuer(a, b string) bool {
	if a == b {
		return true
	}
	ua, ea := url.Parse(a)
	ub, eb := url.Parse(b)
	if ea != nil || eb != nil {
		return false
	}
	root := func(u *url.URL) bool { return u.Path == "" || u.Path == "/" }
	return ua.Scheme == ub.Scheme && ua.Host == ub.Host && root(ua) && root(ub) &&
		ua.RawQuery == "" && ub.RawQuery == "" && ua.Fragment == "" && ub.Fragment == ""
}

func (r *Reader) getJSON(ctx context.Context, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	r.ua(req)
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %s", u, classify(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", u, resp.Status)
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt != "" && !strings.HasSuffix(mt, "json") {
		return fmt.Errorf("%s: content type %s", u, mt)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return fmt.Errorf("%s: %w", u, err)
	}
	return nil
}

func (r *Reader) ua(req *http.Request) {
	if r.UserAgent != "" {
		req.Header.Set("User-Agent", r.UserAgent)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// parseChallenge splits one WWW-Authenticate value into its scheme and auth-params. It handles
// quoted strings with escapes and both "," and ", " separators, which is what servers send.
func parseChallenge(h string) (string, map[string]string) {
	h = strings.TrimSpace(h)
	scheme, rest, _ := strings.Cut(h, " ")
	params := map[string]string{}
	for rest != "" {
		rest = strings.TrimLeft(rest, " ,")
		k, after, ok := strings.Cut(rest, "=")
		if !ok {
			break
		}
		k = strings.ToLower(strings.TrimSpace(k))
		var v string
		if strings.HasPrefix(after, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(after); i++ {
				c := after[i]
				if c == '\\' && i+1 < len(after) {
					i++
					b.WriteByte(after[i])
					continue
				}
				if c == '"' {
					break
				}
				b.WriteByte(c)
			}
			v = b.String()
			if i < len(after) {
				rest = after[i+1:]
			} else {
				rest = ""
			}
		} else {
			v, rest, _ = strings.Cut(after, ",")
			v = strings.TrimSpace(v)
		}
		params[k] = v
	}
	return scheme, params
}

// classify turns a transport error into a short kind. Readings are published, and Go's network
// errors carry the reader's own local address ("read tcp 10.0.0.5:41234->…"), which must not be.
func classify(err error) string {
	var ne net.Error
	var dnsErr *net.DNSError
	msg := err.Error()
	switch {
	case errors.Is(err, errNotPublic) || strings.Contains(msg, errNotPublic.Error()):
		return "resolves to a non-public address"
	case errors.As(err, &dnsErr):
		return "name does not resolve"
	case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case strings.Contains(msg, "connection refused"):
		return "connection refused"
	case strings.Contains(msg, "connection reset"):
		return "connection reset"
	case strings.Contains(msg, "x509:") || strings.Contains(msg, "certificate"):
		return "TLS certificate not valid for the host"
	case strings.Contains(msg, "tls:"):
		return "TLS handshake failed"
	case strings.Contains(msg, "EOF"):
		return "connection closed"
	default:
		return "connection failed"
	}
}
