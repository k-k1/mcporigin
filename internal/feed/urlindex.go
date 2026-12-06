package feed

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"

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
// URL), or false for anything that is not an http(s) URL with a host that is known and spelled in
// the one way both implementations accept. The same rules are implemented in
// site/assets/urlkey.js, which the lookup Function and the website share;
// internal/feed/testdata/urlkeys.json holds the cases both are tested with.
//
// The URL is read as written, not through a URL parser (whose repairs differ from one runtime to
// the next), and the result is its own normal form: normalising a key gives the key.
//   - scheme "http" or "https", case-insensitive; userinfo and fragment are dropped;
//   - the host is lower case, in its ASCII (IDNA) form, without one trailing dot, and only letters,
//     digits, "-" and "." (so no IPv6 literal, no variable, no "_"); a last label that starts with a
//     digit is accepted only in a dotted quad of canonical octets;
//   - the port is decimal, 0 to 65535, leading zeros dropped, and left out when it is the scheme's
//     default (443, 80);
//   - the path is split at "/" and trailing empty segments dropped, so "https://h/" is "https://h"; dot
//     segments are not resolved;
//   - each path segment and query key is written by escapePart; a malformed "%" escape has no key;
//   - every query value is replaced by "…" and an item without "=" is "…", items separated by "&"
//     or ";" and joined with "&": the published form, so a user's real URL with its real token has
//     the key of the redacted one.
func NormalizeURL(raw string) (host, key string, ok bool) {
	s, _, _ := strings.Cut(raw, "#")
	i := strings.Index(s, "://")
	if i < 0 {
		return "", "", false
	}
	scheme := strings.ToLower(s[:i])
	if scheme != "http" && scheme != "https" {
		return "", "", false
	}
	auth, tail := s[i+3:], ""
	if j := strings.IndexAny(auth, "/?"); j >= 0 {
		auth, tail = auth[:j], auth[j:]
	}
	if k := strings.LastIndexByte(auth, '@'); k >= 0 {
		auth = auth[k+1:]
	}
	host, port, hasPort := strings.Cut(auth, ":")
	if strings.Contains(port, ":") {
		return "", "", false
	}
	host, ok = normalizeHost(host)
	if !ok {
		return "", "", false
	}
	authority := host
	if hasPort && port != "" {
		n, ok := parsePort(port)
		if !ok {
			return "", "", false
		}
		if !(scheme == "https" && n == 443) && !(scheme == "http" && n == 80) {
			authority += ":" + strconv.Itoa(n)
		}
	}
	var b strings.Builder
	b.WriteString(scheme + "://" + authority)
	path, query, _ := strings.Cut(tail, "?")
	if path != "" {
		segs := strings.Split(path[1:], "/")
		for len(segs) > 0 && segs[len(segs)-1] == "" {
			segs = segs[:len(segs)-1]
		}
		for _, seg := range segs {
			e, ok := escapePart(seg)
			if !ok {
				return "", "", false
			}
			b.WriteString("/" + e)
		}
	}
	var items []string
	for _, it := range strings.FieldsFunc(query, func(r rune) bool { return r == '&' || r == ';' }) {
		k, _, has := strings.Cut(it, "=")
		if !has {
			items = append(items, Ellipsis)
			continue
		}
		e, ok := escapePart(k)
		if !ok {
			return "", "", false
		}
		items = append(items, e+"=…")
	}
	if len(items) > 0 {
		b.WriteString("?" + strings.Join(items, "&"))
	}
	return host, b.String(), true
}

var ldh = regexp.MustCompile(`^([a-z0-9-]+\.)*[a-z0-9-]+$`)

func normalizeHost(h string) (string, bool) {
	if h == "" || strings.ContainsAny(h, "{}%[]\\ \t\r\n") {
		return "", false
	}
	a, err := idna.Lookup.ToASCII(strings.ToLower(h))
	if err != nil {
		return "", false
	}
	a = strings.TrimSuffix(a, ".")
	if !ldh.MatchString(a) {
		return "", false
	}
	// A last label that starts with a digit is an IP address in some spelling (0x7f.1, 127.1) to
	// a URL parser: accepted only as a dotted quad of canonical octets.
	if last := a[strings.LastIndexByte(a, '.')+1:]; last[0] >= '0' && last[0] <= '9' {
		o := strings.Split(a, ".")
		for _, x := range o {
			if n, err := strconv.Atoi(x); len(o) != 4 || err != nil || n > 255 || strconv.Itoa(n) != x {
				return "", false
			}
		}
	}
	return a, true
}

func parsePort(p string) (int, bool) {
	if strings.Trim(p, "0123456789") != "" || len(p) > 8 {
		return 0, false
	}
	n, err := strconv.Atoi(p)
	return n, err == nil && n <= 65535
}

// escapePart writes a path segment or query key in its normal form: a "%XX" escape of an
// unreserved character (letters, digits, "-", ".", "_", "~") is decoded, any other escape is
// kept with its hex upper-case, and so is every byte that is not printable ASCII or is one of
// "\"<>\\^`|" (a space, UTF-8 bytes, a backslash), so that it reads the same when it is
// normalised again. "…" alone is the redaction marker and stays as it is, apart from "%E2%80%A6",
// which is an ordinary escape. A "%" not followed by two hex digits has no normal form.
func escapePart(s string) (string, bool) {
	if s == Ellipsis {
		return s, true
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '%':
			if i+2 >= len(s) || !isHex(s[i+1]) || !isHex(s[i+2]) {
				return "", false
			}
			v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
			if isUnreserved(byte(v)) {
				b.WriteByte(byte(v))
			} else {
				fmt.Fprintf(&b, "%%%02X", v)
			}
			i += 2
		case c > 0x20 && c < 0x7f && !strings.ContainsRune("\"<>\\^`|", rune(c)):
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String(), true
}

func isUnreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~'
}

// URLShard returns the by-url shard of a normalised host: the first two lower-case hex digits of
// the SHA-256 of its UTF-8 bytes.
func URLShard(host string) string {
	h := sha256.Sum256([]byte(host))
	return hex.EncodeToString(h[:1])
}
