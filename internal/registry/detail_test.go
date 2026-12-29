package registry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDetail(t *testing.T) {
	const whole = `{"server":{"name":"a.b/c","version":"1","packages":[{"registryType":"npm"}],"remotes":[{"type":"sse","url":"https://b.a/sse"}]},
		"_meta":{"io.modelcontextprotocol.registry/official":{"status":"deleted"}}}`
	for name, c := range map[string]struct {
		status  int
		body    string
		version string
		found   bool
		fails   bool
	}{
		"latest":             {200, whole, Latest, true, false},
		"that version":       {200, whole, "1", true, false},
		"another version":    {200, whole, "2", false, true},
		"no such server":     {404, `{"title":"Not Found","status":404,"detail":"Server not found"}`, Latest, false, false},
		"a 404 of something": {404, `<html>Not Found</html>`, Latest, false, true},
		"another 404":        {404, `{"status":404,"detail":"no route"}`, Latest, false, true},
		"server error":       {500, `{}`, Latest, false, true},
		"another server":     {200, `{"server":{"name":"x.y/z","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active"}}}`, Latest, false, true},
		"no status":          {200, `{"server":{"name":"a.b/c","version":"1"}}`, Latest, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			var asked string
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked = r.URL.EscapedPath() + "?" + r.URL.RawQuery
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			}))
			defer s.Close()
			d, err := (&Client{BaseURL: s.URL, HTTP: s.Client()}).Detail(context.Background(), "a.b/c", c.version)
			if (err != nil) != c.fails || (d != nil) != c.found {
				t.Fatalf("got %+v, %v", d, err)
			}
			if want := "/v0/servers/a.b%2Fc/versions/" + c.version + "?include_deleted=true"; asked != want {
				t.Errorf("asked %s, want %s", asked, want)
			}
			if d != nil && (d.Packages != 1 || d.Status != "deleted" || len(d.Remotes) != 1) {
				t.Errorf("got %+v", d)
			}
		})
	}
}
