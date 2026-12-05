package feed

import (
	"strings"
	"testing"
)

func TestRedactURL(t *testing.T) {
	cases := map[string]string{
		"https://h.example/mcp":                          "https://h.example/mcp",
		"https://h.example/mcp?token=secret":             "https://h.example/mcp?token=…",
		"https://h.example/mcp?token=secret&x=1":         "https://h.example/mcp?token=…&x=…",
		"https://h.example/mcp?secret":                   "https://h.example/mcp?…",
		"https://h.example/mcp?a=1;b=2":                  "https://h.example/mcp?a=…&b=…",
		"https://h.example/mcp?":                         "https://h.example/mcp",
		"https://user:pass@h.example/mcp":                "https://h.example/mcp",
		"https://user:p@ss@h.example/mcp?k=v":            "https://h.example/mcp?k=…",
		"https://h.example/mcp#frag":                     "https://h.example/mcp",
		"https://h.example/mcp?k=v#frag?x=y":             "https://h.example/mcp?k=…",
		"https://{tenant}.example.com/mcp?api_key={key}": "https://{tenant}.example.com/mcp?api_key=…",
		"https://h.example/a@b/mcp":                      "https://h.example/a@b/mcp",
		"https://h.example?token=s":                      "https://h.example?token=…",
		"":                                               "",
	}
	for in, want := range cases {
		if got := RedactURL(in); got != want {
			t.Errorf("RedactURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactText(t *testing.T) {
	cases := map[string]string{
		"Plain title":                                       "Plain title",
		"Mail me at a@b.example":                            "Mail me at a@b.example",
		"See https://u:s@h.example/mcp?token=s#f":           "See https://h.example/mcp?token=…",
		"Use (//u:s@h.example/mcp?token=s)":                 "Use (//h.example/mcp?token=…",
		"or h.example/mcp?token=s now":                      "or h.example/mcp?token=… now",
		"login u:s@h.example please":                        "login h.example please",
		`{"url":"https://h.example/?k=s"}`:                  `{"url":"https://h.example/?k=…`,
		"Why? Because.":                                     "Why? Because.",
		"https://h.example/mcp?token=abc//secret":           "https://h.example/mcp?token=…",
		"https://h.example/mcp?token=a,https://b.example/s": "https://h.example/mcp?token=…",
		"https://h.example/mcp#x//secret":                   "https://h.example/mcp",
		"see?token=a//secret":                               "see?token=…",
		"x#//secret":                                        "x",
		"https://a.example/path,https://u:s@b.example/mcp":  "https://a.example/path,https://b.example/mcp",
		"x//u:s@b.example,//u:t@c.example/?k=v":             "x//b.example,//c.example/?k=…",
		"https://a.example/p?q=1https://u:s@b.example/":     "https://a.example/p?q=…",
		"a\n\tb https://h.example/?k=s":                     "a b https://h.example/?k=…",
	}
	for in, want := range cases {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every URL RedactURL returns has the schema's shape.
func TestRedactURLShape(t *testing.T) {
	for _, in := range []string{"https://a@b@c/?x", "//@/?&&", "a:b:c@d?e=f#g", "\\\\x@y", "https://h/?a=b=c&&d", " https://u:p@h"} {
		if out := RedactURL(in); !publishable.MatchString(out) || strings.Contains(out, "@h") {
			t.Errorf("RedactURL(%q) = %q", in, out)
		}
	}
}
