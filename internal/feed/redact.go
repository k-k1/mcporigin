package feed

import (
	"regexp"
	"strings"
	"unicode"
)

// Ellipsis replaces every query value in a published URL, and a whole URL that cannot be
// published safely.
const Ellipsis = "…"

// publishable is the shape every published URL must have after redaction; it is the schema's
// $defs/redactedUrl pattern: "scheme://authority", "//authority" or neither (then no ":" before
// the path, and the path does not start with "//", which would be an authority), the authority
// without "@", no backslash anywhere (browsers read "\" as "/"), and a query of "key=…" or "…"
// items.
var publishable = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]*://[^/?#@\\]*(/[^?#\\]*)?|//[^/?#@\\]*(/[^?#\\]*)?|[^:/?#@\\]*(/([^/?#\\][^?#\\]*)?)?)(\?([^=&#\\]*=)?…(&([^=&#\\]*=)?…)*)?$`)

// RedactURL returns raw without its userinfo and fragment, with every query value replaced by
// "…", and with every path segment and query key that may be a credential (opaque) replaced by
// "…": "https://u:p@h/mcp?token=s&x=1#f" becomes "https://h/mcp?token=…&x=…", and
// "https://h/s/6ad23d0865b8be2f3839b7cd/mcp" becomes "https://h/s/…/mcp". A query item without "="
// may itself be a secret and is replaced whole. Keys are kept so that a client can see that the
// URL needs a value it has to supply. It works on the string, not through url.Parse, so that a URL
// Go refuses (a template variable in the host) is redacted too. Anything that still does not have
// the shape of a redacted URL (a backslash, an "@" left in the authority) is replaced by "…" whole:
// an unusual URL is lost rather than a secret published. The host is kept: the facts are about it.
func RedactURL(raw string) string {
	if raw == "" {
		return ""
	}
	s, _, _ := strings.Cut(raw, "#")
	s, query, hasQuery := strings.Cut(s, "?")
	// The authority starts after "scheme://", after a leading "//" (scheme-relative), or, in a
	// string with neither, at the start. It ends at the first "/".
	start := 0
	if i := strings.Index(s, "://"); i >= 0 {
		start = i + 3
	} else if strings.HasPrefix(s, "//") {
		start = 2
	}
	end := len(s)
	if i := strings.IndexByte(s[start:], '/'); i >= 0 {
		end = start + i
	}
	// A browser reads a backslash in an authority as the start of the path: "https://good.example\\@other.example/x"
	// is good.example's, but dropping the userinfo would publish other.example's. Lost, not
	// republished as another host.
	if strings.Contains(s[start:end], "\\") {
		return Ellipsis
	}
	if end < len(s) {
		segs := strings.Split(s[end:], "/")
		for i, seg := range segs {
			if opaque(seg) {
				segs[i] = Ellipsis
			}
		}
		s = s[:end] + strings.Join(segs, "/")
	}
	if i := strings.LastIndexByte(s[start:end], '@'); i >= 0 {
		s = s[:start] + s[start+i+1:]
	}
	if hasQuery {
		items := strings.FieldsFunc(query, func(r rune) bool { return r == '&' || r == ';' })
		for i, it := range items {
			if k, _, ok := strings.Cut(it, "="); ok && !opaque(k) {
				items[i] = k + "=" + Ellipsis
			} else {
				items[i] = Ellipsis
			}
		}
		if len(items) > 0 {
			s += "?" + strings.Join(items, "&")
		}
	}
	if !publishable.MatchString(s) {
		return Ellipsis
	}
	return s
}

// tokenPrefix matches a credential with a known prefix, the prefix at the start of the text or
// after a character that is not a letter or digit (so "risk-…" is not "sk-…"), followed by at least
// 16 token characters. jwt matches a JSON Web Token's header ("eyJ", base64url of `{"`) and payload.
var (
	tokenPrefix = regexp.MustCompile(`(^|[^A-Za-z0-9])(sk-|sk_live_|sk_test_|rk_live_|rk_test_|ghp_|gho_|ghu_|ghs_|ghr_|github_pat_|glpat-|xox[abprs]-|xapp-|AKIA|ASIA|AIza|ya29\.|hf_|npm_|pplx-|gsk_|shpat_|shpss_|sq0atp-|sq0csp-|SG\.|r8_|tvly-|lin_api_|ntn_|dop_v1_)([A-Za-z0-9_.-]{16,})`)
	jwt         = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`)
)

// opaque reports whether s (a path segment, a query key or a word of text) may be a credential.
// It judges s percent-decoded (decode), so that an escape cannot hide a shape, and is deliberately
// broad: an id that looks like a key is lost rather than a key published. s is opaque when, once
// decoded, it holds
//
//   - a credential with a known prefix, or a JWT (credentialToken);
//   - a run of 16 or more ASCII letters and digits with 6 × digitSwitches ≥ its length: on average
//     a switch between letter and digit every six characters or more often, wherever they fall
//     (hex and base36 keys and ids; "Bookstore4Agents", "PresiTracker2027" and
//     "dienstleistungen24" switch less);
//   - a run of 20 or more with an upper-case letter, a lower-case letter and a digit, and
//     3 × caseSwitches ≥ its length (base62 keys; "SharePointListsTools" has no digit, and words
//     in CamelCase switch less);
//   - or, between two "/", its runs concatenated, words (isWord) left out, 20 or more characters
//     that meet either of the two conditions (a key split by "-", "_" or ".", such as a UUID or a
//     base64url key).
//
// The counts are integers and compared as written: there is no rounding and no window, so a run
// whose switches all cluster in one part still counts them all.
//
// Calibrated on random keys and on every title, description and URL path in the Registry of
// 2026-12-06 (SPEC.md, Redaction). A key of letters only or of digits only is not recognised, nor
// about one random key of 32 characters in a hundred.
func opaque(s string) bool {
	d := decode(s)
	if credentialToken(d) {
		return true
	}
	// A "/" ends a key (an encoded one in a path segment, or one in a word of text): "AC04/AM04/BE04"
	// is a list, not a key split in five.
	for _, part := range strings.Split(d, "/") {
		var all strings.Builder
		for _, run := range strings.FieldsFunc(part, func(r rune) bool { return !isAlnum(r) }) {
			if len(run) >= 16 && randomRun(run) {
				return true
			}
			// A word is not a piece of a key: a slug such as "invoice-audit-2026-09-10-749db5bd" is
			// words, a date and a short id.
			if !isWord(run) {
				all.WriteString(run)
			}
		}
		if joined := all.String(); len(joined) >= 20 && randomRun(joined) {
			return true
		}
	}
	return false
}

// isWord reports whether run is written like a word: three letters or more, in lower case or with
// only the first one upper case ("app", "audit", "Opus"). A random piece of a key rarely is.
func isWord(run string) bool {
	if len(run) < 3 {
		return false
	}
	for i := range len(run) {
		if c := run[i]; !(c >= 'a' && c <= 'z' || i == 0 && isUpper(c)) {
			return false
		}
	}
	return true
}

// randomRun reports whether a run of letters and digits switches between them, or between cases,
// as often as a random key does.
func randomRun(s string) bool {
	return digitRule(s) || caseRule(s)
}

// digitRule: six times the digit switches are at least the length.
func digitRule(s string) bool {
	return digitSwitches(s)*6 >= len(s)
}

// caseRule: 20 characters or more, with an upper-case letter, a lower-case letter and a digit, and
// three times the case switches at least the length.
func caseRule(s string) bool {
	return len(s) >= 20 && strings.ContainsAny(s, "0123456789") && caseSwitches(s)*3 >= len(s) &&
		strings.IndexFunc(s, unicode.IsUpper) >= 0 && strings.IndexFunc(s, unicode.IsLower) >= 0
}

func isAlnum(r rune) bool {
	return r < 128 && (r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
}

// digitSwitches counts the adjacent pairs of which exactly one is a digit, and caseSwitches those of
// which exactly one is an upper-case letter (the other a lower-case letter or a digit: "A1" and
// "Ab" both count, "a1" does not).
func digitSwitches(s string) int {
	n := 0
	for i := 1; i < len(s); i++ {
		if isDigit(s[i]) != isDigit(s[i-1]) {
			n++
		}
	}
	return n
}

func caseSwitches(s string) int {
	n := 0
	for i := 1; i < len(s); i++ {
		if isUpper(s[i]) != isUpper(s[i-1]) {
			n++
		}
	}
	return n
}

func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// decode percent-decodes s leniently, up to three times (an escape can itself be escaped): a valid
// "%XX" becomes its byte and anything else, a malformed escape included, stays as it is. The result
// is only ever classified, never published.
func decode(s string) string {
	for range 3 {
		if !strings.Contains(s, "%") {
			return s
		}
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
				b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
				i += 2
				continue
			}
			b.WriteByte(s[i])
		}
		if b.String() == s {
			return s
		}
		s = b.String()
	}
	return s
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// credentialToken reports whether s holds a credential by its shape alone: a known prefix followed
// by a value with a digit in it (an ordinary slug such as "sk-learn-tutorials" has none), or a JWT.
func credentialToken(s string) bool {
	if jwt.MatchString(s) {
		return true
	}
	for _, m := range tokenPrefix.FindAllStringSubmatch(s, -1) {
		if strings.ContainsAny(m[3], "0123456789") {
			return true
		}
	}
	return false
}

// RedactText keeps credentials out of publisher-written text (title, description): a publisher
// can paste there the same secret-bearing URL as in a remote. Text is not parsed for URLs; a
// whitespace-separated word is replaced whole by "…" when, percent-decoded, it holds a scheme
// separator "://", userinfo ("user:pass@host" or "//name@host", any host), a query or fragment with a value
// (a "?" or "#" followed later by "="), a fragment of a URL-like word (a "#" after a "." or "/"),
// or anything opaque (a credential's shape, a long run mixing letters and digits). Ordinary words
// stay: "#1", "C#", "$0.01/query", "ibl.ai/agent-chat", "X/Twitter" and e-mail addresses.
func RedactText(s string) string {
	words := strings.FieldsFunc(s, unicode.IsSpace)
	changed := false
	for i, w := range words {
		if risky(w) {
			words[i], changed = Ellipsis, true
		}
	}
	if !changed {
		return s
	}
	// White space is collapsed to single spaces only when something was redacted.
	return strings.Join(words, " ")
}

func risky(w string) bool {
	d := decode(w)
	if strings.Contains(d, "://") || opaque(w) {
		return true
	}
	for i := range len(d) {
		switch d[i] {
		case '@':
			// A scheme-relative "//token@host" or "user:pass@host", whatever the host ("localhost",
			// "internal"); an e-mail address has neither "//" nor ":" before its "@".
			if (strings.Contains(d[:i], ":") || strings.Contains(d[:i], "//")) && i+1 < len(d) {
				return true
			}
		case '?':
			if strings.Contains(d[i+1:], "=") {
				return true
			}
		case '#':
			// A fragment with a value, or any fragment of a URL-like word ("h.example/x#y"): "#1"
			// and "C#" stay.
			if strings.Contains(d[i+1:], "=") || strings.ContainsAny(d[:i], "./") && i+1 < len(d) {
				return true
			}
		}
	}
	return false
}
