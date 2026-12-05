package feed

import "testing"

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
