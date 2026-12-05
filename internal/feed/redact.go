package feed

import "strings"

// Ellipsis replaces every query value in a published URL.
const Ellipsis = "…"

// RedactURL returns raw without its userinfo and fragment, and with every query value replaced by
// "…": "https://u:p@h/mcp?token=s&x=1#f" becomes "https://h/mcp?token=…&x=…". A query item
// without "=" may itself be a secret and is replaced whole. Keys are kept so that a client can see
// that the URL needs a value it has to supply. It works on the string, not through url.Parse, so
// that a URL Go refuses (a template variable in the host) is redacted too.
func RedactURL(raw string) string {
	s, _, _ := strings.Cut(raw, "#")
	s, query, hasQuery := strings.Cut(s, "?")
	if scheme, rest, ok := strings.Cut(s, "://"); ok {
		authority, path := rest, ""
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			authority, path = rest[:i], rest[i:]
		}
		if i := strings.LastIndexByte(authority, '@'); i >= 0 {
			authority = authority[i+1:]
		}
		s = scheme + "://" + authority + path
	}
	if !hasQuery {
		return s
	}
	items := strings.FieldsFunc(query, func(r rune) bool { return r == '&' || r == ';' })
	for i, it := range items {
		if k, _, ok := strings.Cut(it, "="); ok {
			items[i] = k + "=" + Ellipsis
		} else {
			items[i] = Ellipsis
		}
	}
	if len(items) == 0 {
		return s
	}
	return s + "?" + strings.Join(items, "&")
}
