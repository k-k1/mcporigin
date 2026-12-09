package registry

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func page(cursor, next string) string {
	return fmt.Sprintf(`{"servers":[{"server":{"name":"com.example/%s","version":"1"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"active","publishedAt":"2026-12-01T00:00:00Z"}}}],"metadata":{"nextCursor":%q}}`, cursor+"x", next)
}

func walk(t *testing.T, h http.HandlerFunc) ([]Version, error) {
	t.Helper()
	srv := httptest.NewServer(h)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	return c.ListVersions(context.Background())
}

func TestListVersionsEndsOnlyOnAnEmptyCursor(t *testing.T) {
	got, err := walk(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("cursor") {
		case "":
			fmt.Fprint(w, page("a", "c1"))
		case "c1":
			fmt.Fprint(w, page("b", "c2"))
		default:
			fmt.Fprint(w, page("c", ""))
		}
	})
	if err != nil || len(got) != 3 {
		t.Fatalf("%d versions, %v", len(got), err)
	}
}

// A Registry that gives a cursor again is looping: the part listed is not the list.
func TestListVersionsRefusesALoopingCursor(t *testing.T) {
	for name, cursors := range map[string][]string{"same": {"c1", "c1"}, "back": {"c1", "c2", "c1"}} {
		n := 0
		_, err := walk(t, func(w http.ResponseWriter, r *http.Request) {
			next := cursors[min(n, len(cursors)-1)]
			n++
			fmt.Fprint(w, page("p", next))
		})
		if err == nil || !strings.Contains(err.Error(), "cursor again") {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "c1") {
			t.Errorf("%s: the cursor is in the error: %v", name, err)
		}
	}
}

// Errors reach the log of a public run: nothing the Registry said or was asked is in them.
func TestListVersionsErrorsSayNothingOfTheAnswer(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"status": func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "SECRETBODY https://x.example/?token=SECRETQUERY", http.StatusBadGateway)
		},
		"json": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"servers": SECRETBODY`) },
	} {
		_, err := walk(t, h)
		if err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, secret := range []string{"SECRETBODY", "SECRETQUERY", "127.0.0.1", "cursor", "limit"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: %q is in %q", name, secret, err)
			}
		}
	}
}
