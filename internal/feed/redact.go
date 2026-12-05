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

// RedactText makes publisher-written text (title, description) safe to publish: a publisher can
// paste there the same secret-bearing URL as in a remote, in any of the shapes a URL reference can
// take (absolute, scheme-relative, relative with a query or a fragment, "user:secret@host", several
// run together). Rather than parse them, every whitespace-separated word that could be part of one
// is replaced whole by "…": a word containing "@", "?", "=", "\\" or "//"; a "#" followed by
// anything; or a "/" together with a "." or ":". Trailing punctuation ("Why?") is ignored. Links
// and e-mail addresses in descriptions are lost; the Registry keeps them. "C#", "24/7", "and/or"
// and "## Features" stay.
func RedactText(s string) string {
	if !strings.ContainsAny(s, "/@?=\\#") {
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
	// Trailing punctuation carries no value: "Why?" and "x=" are words, not a query.
	w = strings.TrimRight(w, "?!.,;:)]}\"'=")
	if strings.ContainsAny(w, "@?=\\") || strings.Contains(w, "//") {
		return true
	}
	if i := strings.IndexByte(w, '#'); i >= 0 && strings.TrimLeft(w[i:], "#") != "" {
		return true
	}
	return strings.Contains(w, "/") && strings.ContainsAny(w, ".:")
}
