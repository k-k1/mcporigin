package feed

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// URLRef points at one remote of one server: the by-url index maps a normalised URL to these.
type URLRef struct {
	Name  string `json:"name"`
	Index int    `json:"index"`
}

// URLShardFile is one by-url file: normalised URL to the remotes published at it.
type URLShardFile struct {
	Info Info                `json:"info"`
	URLs map[string][]URLRef `json:"urls"`
}

// NormalizeURL returns the host and the key a URL has in the by-url index (SPEC.md, Feed, By
// URL), or false for anything that is not an http(s) URL with a host that is known: a host with
// a variable in it, say, or "…". The same rules are implemented in site/assets/urlkey.js, which
// the lookup Function and the website share; internal/feed/testdata/urlkeys.json holds the cases
// both are tested with.
//
// The key is "scheme://host[:port]", the path and the query, where
//   - the scheme and the host are lower case, the host in its ASCII (IDNA) form, without a
//     trailing dot, and the port is left out when it is the scheme's default;
//   - a URL Go cannot parse (a malformed percent escape, say) has no key;
//   - the userinfo and the fragment are dropped;
//   - every path segment and query key is percent-decoded and then written with "%", "/", "?",
//     "&", "#" and "=" escaped, so that the key can be split again; a segment that is not valid
//     percent-encoding is kept as written;
//   - a trailing "/" is dropped, so "https://h/" and "https://h" are one key;
//   - every query value is replaced by "…", and an item without "=" is "…", as in the published
//     form: a user's real URL with its real token has the key of the redacted one.
func NormalizeURL(raw string) (host, key string, ok bool) {
	s, _, _ := strings.Cut(raw, "#")
	if i := strings.Index(s, "://"); i < 0 || (!strings.EqualFold(s[:i], "http") && !strings.EqualFold(s[:i], "https")) {
		return "", "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	scheme := strings.ToLower(u.Scheme)
	host = strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "" || strings.ContainsAny(host, "{}") {
		return "", "", false
	}
	if !strings.Contains(host, ":") { // not an IPv6 literal
		a, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return "", "", false
		}
		host = a
	}
	authority := host
	if strings.Contains(host, ":") {
		authority = "[" + host + "]"
	}
	if p := u.Port(); p != "" && !(scheme == "https" && p == "443") && !(scheme == "http" && p == "80") {
		authority += ":" + p
	}
	var b strings.Builder
	b.WriteString(scheme + "://" + authority)
	segs := strings.Split(u.EscapedPath(), "/")
	for len(segs) > 0 && segs[len(segs)-1] == "" {
		segs = segs[:len(segs)-1]
	}
	for _, seg := range segs[min(1, len(segs)):] {
		b.WriteString("/" + escapePart(unescapePart(seg)))
	}
	var items []string
	for _, it := range strings.FieldsFunc(u.RawQuery, func(r rune) bool { return r == '&' || r == ';' }) {
		if k, _, has := strings.Cut(it, "="); has {
			items = append(items, escapePart(unescapePart(k))+"=…")
		} else {
			items = append(items, Ellipsis)
		}
	}
	if len(items) > 0 {
		b.WriteString("?" + strings.Join(items, "&"))
	}
	return host, b.String(), true
}

// unescapePart percent-decodes a segment or key, leaving it as written when it is not valid
// percent-encoding of UTF-8.
func unescapePart(s string) string {
	d, err := url.PathUnescape(s)
	if err != nil || !utf8.ValidString(d) {
		return s
	}
	return d
}

var partEscaper = strings.NewReplacer("%", "%25", "/", "%2F", "?", "%3F", "&", "%26", "#", "%23", "=", "%3D")

func escapePart(s string) string { return partEscaper.Replace(s) }

// URLShard returns the by-url shard of a normalised host: the first two lower-case hex digits of
// the SHA-256 of its UTF-8 bytes.
func URLShard(host string) string {
	h := sha256.Sum256([]byte(host))
	return hex.EncodeToString(h[:1])
}
