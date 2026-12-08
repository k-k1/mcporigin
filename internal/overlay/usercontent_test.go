package overlay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The schema accepts the overlay and refuses the forms of a user-content rule that it can tell
// from one rule alone.
func TestUserContentSchema(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile(filepath.Join("..", "..", "schema", "overlay.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "overlay", "organisations.json"))
	if err != nil {
		t.Fatal(err)
	}
	validate := func(rule string) error {
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(string(b)))
		if err != nil {
			t.Fatal(err)
		}
		if rule != "" {
			var r any
			if err := json.Unmarshal([]byte(rule), &r); err != nil {
				t.Fatal(rule, err)
			}
			doc.(map[string]any)["organisations"].([]any)[0].(map[string]any)["userContent"] = []any{r}
		}
		return schema.Validate(doc)
	}
	for _, good := range []string{"", `{"host":"acme.com"}`, `{"host":"git.acme.com","path":"/a/.b/","own":["-",".well-known"]}`} {
		if err := validate(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	for _, bad := range []string{
		`{}`,
		`{"host":"ACME.com"}`,
		`{"host":"www.acme.com"}`,
		`{"host":"acme.com","path":"/u"}`,
		`{"host":"acme.com","path":"/./"}`,
		`{"host":"acme.com","path":"/a/../"}`,
		`{"host":"acme.com","path":"/a\\b/"}`,
		`{"host":"acme.com","path":"/a%2Fb/"}`,
		`{"host":"acme.com","own":["a/b"]}`,
		`{"host":"acme.com","own":[".."]}`,
		`{"host":"acme.com","own":["a%20b"]}`,
	} {
		if validate(bad) == nil {
			t.Errorf("schema accepted %s", bad)
		}
	}
}
