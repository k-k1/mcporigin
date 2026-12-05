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
		"":                                              "",
		"Plain title: v2":                               "Plain title: v2",
		"C# tools, 24/7, and/or, X/Twitter":             "C# tools, 24/7, and/or, X/Twitter",
		"How Long Does It Stay on Top? (was #1)":        "How Long Does It Stay on Top? (was #1)",
		"($0.01/query) ibl.ai/agent-chat":               "($0.01/query) ibl.ai/agent-chat",
		"Mail me at a@b.example":                        "Mail me at a@b.example",
		"See https://u:s@h.example/mcp?token=s#f now":   "See … now",
		"See https://h.example/ now":                    "See … now",
		"Use (//u:s@h.example/mcp)":                     "Use …",
		"or h.example/mcp?token=s":                      "or …",
		"or h.example/mcp#a=s":                          "or …",
		"login u:s@h.example please":                    "login … please",
		"https://a.example/path,u:secret@b.example/mcp": "…",
		"https://h.example/mcp?token=abc//secret":       "…",
		"x?k=":                      "…",
		"Why? Because.":             "Why? Because.",
		"a\n\tb https://h.example/": "a b …",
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

// Values shaped like credentials, built at run time so that no scanner reads them as real ones.
var (
	fakeJWT    = "eyJ" + "hbGciOiJIUzI1NiJ9" + "." + "eyJzdWIiOiJ4In0" + "." + "c2lnbmF0dXJlc2lnbmF0dXJl"
	fakeGitHub = "gh" + "p_" + "0aB1cD2eF3gH4iJ5kL6mN7oP8qR9sT0uV1wX"
	fakeBase62 = "Q7wE9rT2yU4iO6pA" + "8sD0fG1hJ3kL5zX7cV9bN2mQ" // 40 characters, mixed case and digits
)

func TestRedactURLPathSecrets(t *testing.T) {
	cases := map[string]string{
		"https://h.example/mcp/c/" + fakeJWT:                   "https://h.example/mcp/c/…",
		"https://h.example/" + fakeGitHub + "/mcp":             "https://h.example/…/mcp",
		"https://h.example/u/key=" + fakeGitHub:                "https://h.example/u/…",
		"https://h.example/s/" + fakeBase62 + "/mcp":           "https://h.example/s/…/mcp",
		"https://h.example/s/x-" + fakeBase62 + "-y/mcp?k=v":   "https://h.example/s/…/mcp?k=…",
		"//u:p@h.example/" + fakeBase62:                        "//h.example/…",
		"h.example/a/" + fakeJWT:                               "h.example/a/…",
		"https://" + fakeBase62 + ".example/mcp":               "https://" + fakeBase62 + ".example/mcp", // a host is never a path segment
		"https://h.example/mcp#" + fakeBase62:                  "https://h.example/mcp",
		"https://h.example/{" + fakeGitHub + "}/x":             "https://h.example/…/x",
		"https://h.example/a/b/" + fakeBase62 + "/" + fakeJWT:  "https://h.example/a/b/…/…",
		"https://h.example/" + strings.ToLower(fakeBase62):     "https://h.example/" + strings.ToLower(fakeBase62),     // one case only
		"https://h.example/" + strings.Repeat("aB1", 11) + "c": "https://h.example/" + strings.Repeat("aB1", 11) + "c", // low entropy
	}
	for in, want := range cases {
		if got := RedactURL(in); got != want {
			t.Errorf("RedactURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// The negative control: ids and ordinary paths, shaped like those in the Registry, are kept.
func TestRedactURLPathKeeps(t *testing.T) {
	for _, u := range []string{
		"https://doc2mcp.example/api/mcp/07229b9b-be76-4823-b6ef-8e05641be899/mcp",         // UUID
		"https://base.example/api/apps/6a5fdd57651262e86b24133e/functions/mcpHandshake",    // object id
		"https://mcp.example/servers/f6b6758dba6c4c92b83407a113fdb80b/mcp",                 // 32 hex
		"https://gist.example/u/686cb5288678c521510c4d51d8ec60a7",                          // gist id
		"https://code.example/o/r/blob/0123456789abcdef0123456789abcdef01234567/README.md", // commit
		"https://h.example/widget/mcp/e33ca24e3f53a6c6efe0925dcbb387600020c5a284bf2d9fcc49b86071f3bbc3",
		"https://pay.example/0xAbF922aBB2a9E782f0B187d5D1aB24dEB4870C3d/discovery", // an address
		"https://h.example/IgJH0BzIn4LlfnCbcDc7/projects/GLbHk5i3GLlIYcF63XFl",     // 20-character ids
		"https://h.example/mcp/fc-sunday-nfl-wk14-26ecf966-card",
		"https://h.example/functions/evercraftCapabilityDiscoveryMcp",
		"https://h.example/googleresearchwatch-google-research-blog-ai-breakthroughs-science-posts-3162a0",
		"https://h.example/sk-learn-tutorials-for-everyone/mcp", // a prefix, but no digit in the value
		"https://h.example/risk-assessment-2026-tool-for-banks/mcp",
		"https://h.example/task-runner-2026-with-many-words/mcp",
		"https://h.example/Fryd-MCP-Server-362a7763fcc580a592eacd41df3db717",
		"https://h.example/48004395674011-zeroheight-MCP-overview",
		"https://h.example/auth/v1/token/mcp",
		"https://{tenant}.example.com/{organization_id}/mcp",
	} {
		if got := RedactURL(u); got != u {
			t.Errorf("RedactURL(%q) = %q, want it unchanged", u, got)
		}
	}
}

func TestRedactIssuerKeepsPath(t *testing.T) {
	iss := "https://auth.example/" + fakeBase62
	if got := RedactIssuer(iss); got != iss {
		t.Errorf("RedactIssuer(%q) = %q", iss, got)
	}
	if got := RedactIssuer("https://u:p@auth.example/t?x=1#f"); got != "https://auth.example/t?x=…" {
		t.Errorf("RedactIssuer redacted %q", got)
	}
}

func TestRedactTextCredentials(t *testing.T) {
	cases := map[string]string{
		"Use key " + fakeGitHub + " here":    "Use key … here",
		"token (" + fakeJWT + ")":            "token …",
		"Solana SPL/Token-2022 mints":        "Solana SPL/Token-2022 mints",
		"pip install sk-learn-tutorials":     "pip install sk-learn-tutorials",
		"Sealed " + strings.Repeat("ab", 32): "Sealed " + strings.Repeat("ab", 32),
		"A " + fakeBase62 + " address":       "A " + fakeBase62 + " address", // not judged by entropy in text
	}
	for in, want := range cases {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}
