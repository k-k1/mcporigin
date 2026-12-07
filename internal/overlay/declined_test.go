package overlay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var (
	repoDeclined = filepath.Join("..", "..", "overlay", "declined.json")
	good         = `{"domain":"example.com","date":"2026-12-08","reason":"A reseller."}`
)

func declinedFile(t *testing.T, entries ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "declined.json")
	if err := os.WriteFile(p, []byte(`{"declined":[`+strings.Join(entries, ",")+`]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// The repository's file loads against the repository's overlay: publish only warns about a file it
// cannot use, so this is what keeps a bad entry from being merged.
func TestRepositoryDeclined(t *testing.T) {
	ov, err := Load(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDeclined(repoDeclined, ov); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDeclined(t *testing.T) {
	ov := &Overlay{Organisations: []Organisation{{ID: "acme", Domains: []string{"acme.com"}}}}
	if err := ov.index(); err != nil {
		t.Fatal(err)
	}
	got, err := LoadDeclined(declinedFile(t, good), ov)
	if err != nil || len(got) != 1 || got[0].Domain != "example.com" {
		t.Fatalf("%+v, %v", got, err)
	}
	for name, bad := range map[string]string{
		"a subdomain":       strings.Replace(good, "example.com", "mcp.example.com", 1),
		"a public suffix":   strings.Replace(good, "example.com", "vercel.app", 1),
		"upper case":        strings.Replace(good, "example.com", "Example.com", 1),
		"no reason":         strings.Replace(good, "A reseller.", " ", 1),
		"two lines":         strings.Replace(good, "A reseller.", `a\nb`, 1),
		"no date":           strings.Replace(good, "2026-12-08", "", 1),
		"an organisation's": strings.Replace(good, "example.com", "acme.com", 1),
		"listed twice":      good + "," + good,
	} {
		if _, err := LoadDeclined(declinedFile(t, bad), ov); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestDeclinedSchema(t *testing.T) {
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	schema, err := c.Compile(filepath.Join("..", "..", "schema", "declined.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	valid := func(doc string) error {
		var v any
		if err := json.Unmarshal([]byte(doc), &v); err != nil {
			t.Fatal(err)
		}
		return schema.Validate(v)
	}
	repo, err := os.ReadFile(repoDeclined)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{string(repo), `{"declined":[` + good + `]}`} {
		if err := valid(doc); err != nil {
			t.Errorf("%s: %v", doc, err)
		}
	}
	for _, bad := range []string{
		`{}`,
		`{"declined":[{"domain":"example.com","date":"2026-12-08"}]}`,
		`{"declined":[` + strings.Replace(good, "2026-12-08", "8 December", 1) + `]}`,
		`{"declined":[` + strings.Replace(good, "A reseller.", " ", 1) + `]}`,
		`{"declined":[` + strings.Replace(good, "A reseller.", `a\nb`, 1) + `]}`,
		`{"declined":[` + strings.Replace(good, "example.com", "https://example.com", 1) + `]}`,
		`{"declined":[` + strings.Replace(good, `"reason"`, `"rank":1,"reason"`, 1) + `]}`,
	} {
		if valid(bad) == nil {
			t.Errorf("the schema accepts %s", bad)
		}
	}
}
