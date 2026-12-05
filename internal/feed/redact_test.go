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
		"":                       "",
		"Plain title: v2":        "Plain title: v2",
		"C# tools, 24/7, and/or": "C# tools, 24/7, and/or",
		"## Features":            "## Features",
		"Mail me at a@b.example": "Mail me at …",
		"See https://u:s@h.example/mcp?token=s#f now":      "See … now",
		"Use (//u:s@h.example/mcp?token=s)":                "Use …",
		"or h.example/mcp?token=s":                         "or …",
		"Visit h.example/mcp#secret":                       "Visit …",
		"foo#secret":                                       "…",
		"login u:s@h.example please":                       "login … please",
		"https://a.example/path,u:secret@b.example/mcp":    "…",
		"https://a.example/path,https://u:s@b.example/mcp": "…",
		"https://h.example/mcp?token=abc//secret":          "…",
		"set token=abc":                                    "set …",
		"docs at example.com/mcp":                          "docs at …",
		"Why? Because.":                                    "Why? Because.",
		"Forwarded for= hop":                               "Forwarded for= hop",
		"see h.example/?k=v?":                              "see …",
		"x?token=secret?":                                  "…",
		"a\n\tb https://h.example/":                        "a b …",
		"C:\\path":                                         "…",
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
