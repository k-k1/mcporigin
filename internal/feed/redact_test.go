package feed

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestRedactURL(t *testing.T) {
	cases := map[string]string{
		"https://h.example/mcp": "https://h.example/mcp",
		// A browser reads "\\" in an authority as the path's start: the userinfo is not dropped to
		// publish another host.
		"https://good.example\\@other.example/mcp":         "…",
		"//good.example\\@other.example/mcp":               "…",
		"https://good.example/a%5C@b":                      "https://good.example/a%5C@b",
		"https://h.example/mcp?token=secret":               "https://h.example/mcp?token=…",
		"https://h.example/mcp?token=secret&x=1":           "https://h.example/mcp?token=…&x=…",
		"https://h.example/mcp?secret":                     "https://h.example/mcp?…",
		"https://h.example/mcp?a=1;b=2":                    "https://h.example/mcp?a=…", // ";" is part of the value
		"https://h.example/mcp?token=head;SECRET_PART=end": "https://h.example/mcp?token=…",
		"https://h.example/mcp?":                           "https://h.example/mcp",
		"https://user:pass@h.example/mcp":                  "https://h.example/mcp",
		"https://user:p@ss@h.example/mcp?k=v":              "https://h.example/mcp?k=…",
		"https://h.example/mcp#frag":                       "https://h.example/mcp",
		"https://h.example/mcp?k=v#frag?x=y":               "https://h.example/mcp?k=…",
		"https://{tenant}.example.com/mcp?api_key={key}":   "https://{tenant}.example.com/mcp?api_key=…",
		"https://h.example/a@b/mcp":                        "https://h.example/a@b/mcp",
		"https://h.example?token=s":                        "https://h.example?token=…",
		"":                                                 "",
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
	fakeBase62 = "Q7wE9rT2yU4iO6pA" + "8sD0fG1hJ3kL5zX7cV9bN2mQ" // 40, mixed case and digits
	fakeHex32  = "f6b6758dba6c4c92" + "b83407a113fdb80b"
	fakeLower  = "kz63hcokp5djyhke" + "djrlt72dvm" // lower case and digits
	fakeB64url = "Ab3_dE6-gH9_jK2-" + "mN5_pQ8-sT1_vW4-yZ7"
	fakeSplit  = "a1b2c3d4.e5f6a7b8" + ".c9d0e1f2.a3b4"
	fakeUUID   = "07229b9b-be76-4823" + "-b6ef-8e05641be899"
	fakeShort  = "x7Kq2Lm9" + "Pw4Rt8Zs" // 16, mixed
)

// pct escapes every character of s.
func pct(s string) string {
	var b strings.Builder
	for i := range len(s) {
		fmt.Fprintf(&b, "%%%02X", s[i])
	}
	return b.String()
}

func TestRedactURLPathSecrets(t *testing.T) {
	for _, secret := range []string{fakeJWT, fakeGitHub, fakeBase62, fakeHex32, fakeLower, fakeB64url,
		fakeSplit, fakeUUID, fakeShort, "key=" + fakeGitHub, "x-" + fakeBase62 + "-y",
		"{" + fakeGitHub + "}", "gh%70_" + fakeGitHub[4:], pct(fakeJWT), pct(fakeBase62), "%25" + pct(fakeHex32),
		strings.Replace(fakeGitHub, "_", "%5F", 1), fakeHex32[:10] + "%2F" + fakeHex32[10:], fakeHex32 + "%zz"} {
		for _, c := range []struct {
			in, want string
			query    bool // the secret as a query key
		}{
			{"https://h.example/mcp/" + secret + "/x", "https://h.example/mcp/…/x", false},
			{"https://h.example/" + secret, "https://h.example/…", false},
			{"//u:p@h.example/" + secret + "?k=v#f", "//h.example/…?k=…", false},
			{"h.example/a/" + secret, "h.example/a/…", false},
			{"https://h.example/mcp?" + secret, "https://h.example/mcp?…", true},
			{"https://h.example/mcp?" + secret + "=", "https://h.example/mcp?…", true},
			{"https://h.example/mcp?k=1&" + secret + "=v", "https://h.example/mcp?k=…&…", true},
		} {
			if c.query && strings.ContainsAny(secret, "={") {
				continue // not a single query key
			}
			if got := RedactURL(c.in); got != c.want {
				t.Errorf("RedactURL(%q) = %q, want %q", c.in, got, c.want)
			}
			if got := RedactURL(c.in); strings.Contains(got, secret) {
				t.Errorf("RedactURL(%q) kept the secret", c.in)
			}
		}
	}
	// An issuer is a URL like any other.
	if got := RedactURL("https://auth.example/" + fakeBase62); got != "https://auth.example/…" {
		t.Errorf("issuer: %q", got)
	}
	// The host is kept: the facts are about it.
	if got := RedactURL("https://" + fakeLower + ".example/mcp"); got != "https://"+fakeLower+".example/mcp" {
		t.Errorf("host: %q", got)
	}
}

// The negative control: ordinary paths and words are kept.
func TestRedactURLPathKeeps(t *testing.T) {
	for _, u := range []string{
		"https://h.example/mcp",
		"https://h.example/v1/mcp/readonly",
		"https://h.example/api/v2/mcp/sse",
		"https://h.example/mcp/fc-sunday-nfl-wk14-card",
		"https://h.example/functions/evercraftCapabilityDiscoveryMcp",
		"https://h.example/PhoneAFriendForAgentsAndHumans/mcp",
		"https://h.example/mcp/data/hfspaces-new-hugging-face-spaces-ai-app-demos-live-web-uis-3fa69f/http",
		"https://h.example/googleresearchwatch-google-research-blog-ai-breakthroughs-science-posts",
		"https://h.example/sk-learn-tutorials-for-everyone/mcp", // a prefix, but no digit in the value
		"https://h.example/risk-assessment-2026-tool-for-banks/mcp",
		"https://h.example/blog/2026-12-06/release-notes",
		"https://h.example/auth/v1/token/mcp",
		"https://h.example/mcp%20server/caf%C3%A9",
		"https://{tenant}.example.com/{organization_id}/mcp",
		"https://h.example/@scope/package-name/mcp",
	} {
		if got := RedactURL(u); got != u {
			t.Errorf("RedactURL(%q) = %q, want it unchanged", u, got)
		}
	}
}

func TestRedactTextCredentials(t *testing.T) {
	for _, secret := range []string{fakeJWT, fakeGitHub, fakeBase62, fakeHex32, fakeLower, fakeB64url,
		fakeSplit, fakeUUID, pct(fakeGitHub), "//" + fakeShort + "@h.example/mcp", "h.example/mcp#" + fakeShort,
		"h.example/x#y", "//name@h.example"} {
		in := "Use (" + secret + ") here"
		if got := RedactText(in); got != "Use … here" {
			t.Errorf("RedactText(%q) = %q", in, got)
		}
	}
	for _, keep := range []string{
		"Solana SPL/Token-2022 mints",
		"pip install sk-learn-tutorials",
		"C# tools, issue #12, 24/7",
		"Mail me at support@h.example",
		"Released 2026-12-06T00:00:00Z, v1.2.3",
		"ibl.ai/agent-chat and X/Twitter",
		"GPT-4o, Claude 3.5 Sonnet, Llama-3.1-70B",
		"ViralVideoSearch PhoneAFriendForAgents URLToMarkdownConverter",
		"SharePointListsTools PharmacyTechMockTest SellAccountancyDataToAI",
		"PresiTracker2027, Bookstore4Agents, Free100EcommerceLeads, dienstleistungen24.de",
		"Territory UA01160330010074014.",
		"claude-opus-4-5-20251101-thinking-high-32k",
		"Unity/UE5/Godot/Babylon.js/three.js",
		"AC04/AM04/BE04/MD01/RC01, Lightning/L402/BOLT12/USDT",
	} {
		if got := RedactText(keep); got != keep {
			t.Errorf("RedactText(%q) = %q, want it unchanged", keep, got)
		}
	}
}

// Random keys of 32 characters (fixed seed) are caught at the rate SPEC.md states, in a path and in
// text, whatever their alphabet.
func TestOpaqueRandomKeys(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, alphabet := range []string{
		"0123456789abcdef",
		"0123456789abcdefghijklmnopqrstuvwxyz",
		"0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ",
		"0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ-_",
	} {
		const n = 2000
		missed := 0
		for range n {
			b := make([]byte, 32)
			for i := range b {
				b[i] = alphabet[r.IntN(len(alphabet))]
			}
			if k := string(b); RedactURL("https://h.example/"+k) != "https://h.example/…" || RedactText("k "+k) != "k …" {
				missed++
			}
		}
		if missed*100 > n*2 {
			t.Errorf("alphabet of %d: %d of %d keys missed", len(alphabet), missed, n)
		}
	}
}

// Userinfo in text is redacted whatever the host, a single label included; e-mail addresses stay.
func TestRedactTextUserinfoAnyHost(t *testing.T) {
	for _, w := range []string{"//pw@localhost", "//pw@internal/mcp", "(//pw@db)", "u:pw@localhost", "u:pw@h.example"} {
		if got := RedactText("x " + w + " y"); got != "x … y" {
			t.Errorf("RedactText(%q) = %q", w, got)
		}
	}
	for _, keep := range []string{"me@localhost", "a@b.example", "team@internal", "@handle", "user@"} {
		if got := RedactText("x " + keep); got != "x "+keep {
			t.Errorf("RedactText(%q) = %q, want it unchanged", keep, got)
		}
	}
}

// The switch conditions are aggregate counts over the whole run, compared as integers: SPEC.md
// (Redaction) states them exactly.
func TestSwitchRules(t *testing.T) {
	for _, c := range []struct {
		run  string
		want bool
	}{
		{"aaaaaaaaaaaa1b2c", true},            // 16 characters, 3 switches all at the end: 18 ≥ 16
		{"aaaaaaaaaaaaaa1b", false},           // 16, 2 switches: 12 < 16
		{"aaaaaaaaaaaaaaa1b2", true},          // 18, 3 switches: 18 = 18, the bound itself
		{"aaaaaaaaaaaaaaaa1b", false},         // 18, 2 switches: 12 < 18
		{"aaaaaaaaaaaaaaaaaaaaaaa1b2", false}, // 26, 3 switches: 18 < 26
	} {
		if got := digitRule(c.run); got != c.want {
			t.Errorf("digitRule(%q) = %v, want %v (digitSwitches %d)", c.run, got, c.want, digitSwitches(c.run))
		}
	}
	// A case switch is an upper-case letter next to a lower-case letter or a digit.
	for run, want := range map[string]int{"A1": 1, "Ab": 1, "a1": 0, "AB": 0, "aB1": 2} {
		if n := caseSwitches(run); n != want {
			t.Errorf("caseSwitches(%q) = %d, want %d", run, n, want)
		}
	}
	for _, c := range []struct {
		run  string
		want bool
	}{
		{"aaaaaaaaaaaaaaaAbAbAbAb9", true},  // 24, 8 case switches clustered at the end: 24 ≥ 24
		{"aaaaaaaaaaaaaaaaaAbAbAb9", false}, // 24, 6 case switches: 18 < 24
		{"AbAbAbAbAbAbAbAbAbAbAbAb", false}, // no digit
		{"AAAAAAAAAAAAAAAAAAA1", false},     // no lower case
		{"Ab1Ab1Ab1Ab1Ab1Ab1A", false},      // 19 characters: under 20
		{"A1A1A1A1A1A1A1A1A1A1b", true},     // digits next to upper case count: 20 switches
	} {
		if got := caseRule(c.run); got != c.want {
			t.Errorf("caseRule(%q) = %v, want %v (caseSwitches %d)", c.run, got, c.want, caseSwitches(c.run))
		}
	}
}
