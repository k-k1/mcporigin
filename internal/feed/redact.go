package feed

import (
	"math"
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
// "…", and with every path segment that looks like a credential (secretSegment) replaced by "…":
// "https://u:p@h/mcp?token=s&x=1#f" becomes "https://h/mcp?token=…&x=…", and
// "https://h/mcp/c/eyJ….sig" becomes "https://h/mcp/c/…". A query item without "=" may itself be
// a secret and is replaced whole. Keys are kept so that a client can see that the URL needs a
// value it has to supply. It works on the string, not through url.Parse, so that a URL Go refuses
// (a template variable in the host) is redacted too. Anything that still does not have the shape
// of a redacted URL (a backslash, an "@" left in the authority) is replaced by "…" whole: an
// unusual URL is lost rather than a secret published.
func RedactURL(raw string) string {
	return redactURL(raw, true)
}

// RedactIssuer redacts an OAuth issuer like RedactURL, except for the path segments: an issuer is
// what an authorization server states about itself in public metadata, read without credentials,
// and a client compares it verbatim, so an opaque tenant id in its path
// ("https://auth.example/AbC…") is kept.
func RedactIssuer(raw string) string {
	return redactURL(raw, false)
}

func redactURL(raw string, paths bool) string {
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
	if paths && end < len(s) {
		segs := strings.Split(s[end:], "/")
		for i, seg := range segs {
			if secretSegment(seg) {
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
			if k, _, ok := strings.Cut(it, "="); ok {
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
	alnumRun    = regexp.MustCompile(`[A-Za-z0-9]{32,}`)
	hexRun      = regexp.MustCompile(`^(0x)?[0-9a-fA-F]+$`)
)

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

// secretSegment reports whether a URL path segment looks like a credential: credentialToken, or a
// run of 32 or more ASCII letters and digits that mixes upper case, lower case and digits and has a
// Shannon entropy of at least 4 bits a character (the shape of a random base62 or base64 key).
// Hexadecimal runs (in either case, with or without "0x") and UUIDs are kept: they are ids (object
// ids, gist ids, tenant ids, checksummed addresses) far more often than keys, and a commit hash or
// a digest in a website's path is ordinary.
func secretSegment(seg string) bool {
	if credentialToken(seg) {
		return true
	}
	for _, run := range alnumRun.FindAllString(seg, -1) {
		if !hexRun.MatchString(run) && mixedCase(run) && entropy(run) >= 4 {
			return true
		}
	}
	return false
}

func mixedCase(s string) bool {
	return strings.IndexFunc(s, unicode.IsUpper) >= 0 && strings.IndexFunc(s, unicode.IsLower) >= 0 &&
		strings.IndexFunc(s, unicode.IsDigit) >= 0
}

// entropy is the Shannon entropy of s in bits a character.
func entropy(s string) float64 {
	var n [256]int
	for i := range len(s) {
		n[s[i]]++
	}
	h := 0.0
	for _, c := range n {
		if c > 0 {
			p := float64(c) / float64(len(s))
			h -= p * math.Log2(p)
		}
	}
	return h
}

// RedactText keeps credentials out of publisher-written text (title, description): a publisher
// can paste there the same secret-bearing URL as in a remote. Text is not parsed for URLs; a
// whitespace-separated word is replaced whole by "…" when it holds a scheme separator "://",
// userinfo ("user:pass@host": an "@" with a ":" before it and a "." after it in the word), or a
// query or fragment with a value (a "?" or "#" followed later in the word by "="), or a credential
// by its shape (credentialToken: a known prefix such as "ghp_" with a value, or a JWT). Ordinary words
// stay: "#1", "$0.01/query", "ibl.ai/agent-chat", "X/Twitter" and e-mail addresses.
func RedactText(s string) string {
	if !strings.ContainsAny(s, ":@?#") && !credentialToken(s) {
		return s
	}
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
	if strings.Contains(w, "://") || credentialToken(w) {
		return true
	}
	for i := range len(w) {
		switch w[i] {
		case '@':
			if strings.Contains(w[:i], ":") && strings.Contains(w[i+1:], ".") {
				return true
			}
		case '?', '#':
			if strings.Contains(w[i+1:], "=") {
				return true
			}
		}
	}
	return false
}
