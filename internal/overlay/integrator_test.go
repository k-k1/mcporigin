package overlay

import (
	"strings"
	"testing"
)

func integratorOverlay() *Overlay {
	return &Overlay{
		Organisations: []Organisation{{ID: "acme", Domains: []string{"acme.com"}}},
		Integrators: []Integrator{
			{ID: "cotlet", Name: "Cotlet", Namespace: "dev.cotlet", Own: []string{"cotlet"}},
			{ID: "wrap", Name: "Wrap", Namespace: "io.wrap"},
		},
	}
}

// A server is an integrator's when its namespace is the listed one or below it, in any case; a
// server named after the integrator is excepted only exactly as listed (SPEC.md, Integrators).
func TestIntegrator(t *testing.T) {
	o := integratorOverlay()
	if err := o.index(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, want string // want is the integrator's id, "" for none
	}{
		{"dev.cotlet/123formbuilder", "cotlet"},
		{"dev.cotlet/123formbuilder-cotlet", "cotlet"},
		{"DEV.Cotlet/123formbuilder", "cotlet"},
		{"eu.cotlet/x", ""}, // another top-level domain is another domain
		{"dev.cotlet.sub/x", "cotlet"},
		{"dev.cotletx/x", ""},
		{"dev.cotle/x", ""},
		{"io.wrap/anything", "wrap"},
		{"io.wrap/cotlet", "wrap"}, // own is each integrator's
		{"com.example/x", ""},
		{"dev.cotlet", "cotlet"}, // no "/": no server part to be excepted
		{"", ""},

		// The exception: the listed namespace, the listed name.
		{"dev.cotlet/cotlet", ""},
		// Everything else that reads like it keeps the integrator, toward third-party.
		{"dev.cotlet/Cotlet", "cotlet"},     // case
		{"dev.cotlet/COTLET", "cotlet"},     //
		{"dev.cotlet/cot-let", "cotlet"},    // separators
		{"dev.cotlet/cot_let", "cotlet"},    //
		{"dev.cotlet/cot.let", "cotlet"},    //
		{"dev.cotlet/cotlet-mcp", "cotlet"}, // an extra word
		{"dev.cotlet/cotlet2", "cotlet"},    //
		{"dev.cotlet/cotIet", "cotlet"},     // a capital i for the l
		{"dev.cotlet/c0tlet", "cotlet"},     // a zero for the o
		{"dev.cotlet/cоtlet", "cotlet"},     // Cyrillic o
		{"dev.cotlet/cсtlet", "cotlet"},     // Cyrillic es for the c, not a letter of the name
		{"dev.cotlet/ｃotlet", "cotlet"},     // a fullwidth c
		{"dev.cotlet/cotlet​", "cotlet"},    // a zero-width space
		{"dev.cotlet/ cotlet", "cotlet"},    // white space
		{"dev.cotlet/cotlet ", "cotlet"},    //
		{"dev.cotlet/cotlet/", "cotlet"},    // a second slash
		{"dev.cotlet/x/cotlet", "cotlet"},   //
		{"dev.cotlet/", "cotlet"},           // empty
		{"DEV.COTLET/cotlet", "cotlet"},     // the exception needs the namespace as listed
		{"dev.cotlet.sub/cotlet", "cotlet"}, // and not one below it
		{"dev.cotlet/cotlet@1", "cotlet"},   //
		{"dev.cotlet/Kotlet", "cotlet"},     // Kelvin sign, which lower-cases to "k"
		{"dev.cotlet/cotletı", "cotlet"},    // dotless i
		{"dev.cotlet/cotlet́", "cotlet"},    // a combining accent
		{"dev.cotlet/cot­let", "cotlet"},    // a soft hyphen
		{"dev.cotlet/cotlet\x00", "cotlet"}, // a NUL
		{"dev.cotlet/%63otlet", "cotlet"},   // an escape is not read
		{"dev.cotlet/Cot Let by Cotlet", "cotlet"},
	} {
		got := ""
		if g := o.Integrator(c.name); g != nil {
			got = g.ID
		}
		if got != c.want {
			t.Errorf("Integrator(%q) = %q, want %q", c.name, got, c.want)
		}
	}
	var none *Overlay
	if none.Integrator("dev.cotlet/x") != nil {
		t.Error("a nil overlay lists an integrator")
	}
}

func TestIntegratorRefused(t *testing.T) {
	for _, c := range []struct {
		what string
		g    []Integrator
		want string
	}{
		{"a public suffix", []Integrator{{ID: "a", Namespace: "app.vercel"}}, "registrable"},
		{"the suffix github.io", []Integrator{{ID: "a", Namespace: "io.github"}}, "registrable"},
		{"a GitHub account", []Integrator{{ID: "a", Namespace: "io.github.alice"}}, "lower-case reverse-DNS"},
		{"a bare TLD", []Integrator{{ID: "a", Namespace: "com"}}, "lower-case reverse-DNS"},
		{"a subdomain", []Integrator{{ID: "a", Namespace: "com.example.mcp"}}, "registrable"},
		{"upper case", []Integrator{{ID: "a", Namespace: "Dev.Cotlet"}}, "lower-case reverse-DNS"},
		{"an organisation's domain", []Integrator{{ID: "a", Namespace: "com.acme"}}, "organisation acme"},
		{"a shared platform", []Integrator{{ID: "a", Namespace: "site.chatgpt"}}, "shared platform"},
		{"the same id", []Integrator{{ID: "a", Namespace: "dev.x"}, {ID: "a", Namespace: "dev.y"}}, "listed twice"},
		{"the same namespace", []Integrator{{ID: "a", Namespace: "dev.x"}, {ID: "b", Namespace: "dev.x"}}, "within the other"},
		{"a namespace within another", []Integrator{{ID: "a", Namespace: "dev.x"}, {ID: "b", Namespace: "dev.x.y"}}, "within the other"},
		{"an own with a slash", []Integrator{{ID: "a", Namespace: "dev.x", Own: []string{"a/b"}}}, "own"},
		{"an empty own", []Integrator{{ID: "a", Namespace: "dev.x", Own: []string{""}}}, "own"},
		{"a Unicode own", []Integrator{{ID: "a", Namespace: "dev.x", Own: []string{"cоtlet"}}}, "own"},
	} {
		o := &Overlay{
			Organisations:   []Organisation{{ID: "acme", Domains: []string{"acme.com"}}},
			SharedPlatforms: []SharedPlatform{{ID: "gpt", Domains: []string{"chatgpt.site"}}},
			Integrators:     c.g,
		}
		err := o.index()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.what, err, c.want)
		}
	}
}

// A path platform's namespace is the platform's: an integrator cannot take it or the namespaces
// below it (Smithery's users' servers are not Smithery's wrappers).
func TestIntegratorPathPlatform(t *testing.T) {
	o := &Overlay{
		SharedPlatforms: []SharedPlatform{{ID: "sm", Kind: KindPathAccount, Namespace: "ai.smithery", Host: "server.smithery.ai", Own: []string{"@smithery"}}},
		Integrators:     []Integrator{{ID: "a", Namespace: "ai.smithery"}},
	}
	if err := o.index(); err == nil || !strings.Contains(err.Error(), "shared platform sm") {
		t.Errorf("got %v", err)
	}
}
