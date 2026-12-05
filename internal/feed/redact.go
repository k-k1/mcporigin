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

// RedactURL returns raw without its userinfo and fragment, and with every query value replaced by
// "…": "https://u:p@h/mcp?token=s&x=1#f" becomes "https://h/mcp?token=…&x=…". A query item
// without "=" may itself be a secret and is replaced whole. Keys are kept so that a client can see
// that the URL needs a value it has to supply. It works on the string, not through url.Parse, so
// that a URL Go refuses (a template variable in the host) is redacted too. Anything that still
// does not have the shape of a redacted URL (a backslash, an "@" left in the authority) is
// replaced by "…" whole: an unusual URL is lost rather than a secret published.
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

// urlStart finds where a URL begins inside free text: "scheme://" or a scheme-relative "//".
var urlStart = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://|//`)

// userinfoLike is "name:secret@host" without a scheme.
var userinfoLike = regexp.MustCompile(`[^\s:@/]+:[^\s@/]+@`)

// RedactText redacts URLs inside publisher-written text (title, description): a publisher can
// paste the same secret-bearing URL there as in a remote. Each whitespace-separated word is cut
// at every place a URL begins ("scheme://" or "//"), so that adjacent URLs
// ("https://a/x,https://u:s@b/") are each redacted; every piece from such a place to the next is
// redacted as a URL, except that once a piece has a "?" or "#", the rest of the word belongs to
// its query or fragment and is redacted with it. What comes before the first loses a "name:secret@" and the values of a
// "?key=value" query.
func RedactText(s string) string {
	if s == "" || !strings.ContainsAny(s, "/@?") {
		return s
	}
	words := strings.FieldsFunc(s, unicode.IsSpace)
	changed := false
	for i, w := range words {
		if r := redactWord(w); r != w {
			words[i], changed = r, true
		}
	}
	if !changed {
		return s
	}
	// White space is collapsed to single spaces only when something was redacted.
	return strings.Join(words, " ")
}

func redactWord(w string) string {
	starts := urlStart.FindAllStringIndex(w, -1)
	if len(starts) == 0 {
		return redactPlain(w)
	}
	// A query or a fragment runs to the end of the word: a "//" or "https://" inside a query
	// value is part of that value, never the start of another URL.
	if strings.ContainsAny(w[:starts[0][0]], "?#") {
		return RedactURL(w)
	}
	var b strings.Builder
	b.WriteString(redactPlain(w[:starts[0][0]]))
	for i := 0; i < len(starts); i++ {
		from, next := starts[i][0], len(w)
		if i+1 < len(starts) {
			next = starts[i+1][0]
		}
		if strings.ContainsAny(w[from:next], "?#") {
			next = len(w)
			i = len(starts)
		}
		b.WriteString(RedactURL(w[from:next]))
	}
	return b.String()
}

// redactPlain treats text without a URL start: "name:secret@" goes, and a "?key=value" query is
// redacted as a URL's.
func redactPlain(p string) string {
	r := userinfoLike.ReplaceAllString(p, "")
	if q := strings.IndexByte(r, '?'); q >= 0 && strings.Contains(r[q:], "=") {
		r = RedactURL(r) // the text up to "?" is treated as host and path
	}
	return r
}
