package reading

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// server answers like the vendors measured on 2026-12-05: 401 with a resource_metadata hint, a
// path-inserted PRM, and RFC 8414 metadata at the issuer.
func server(t *testing.T, issuerPath string, s256 bool) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("a reading sent an Authorization header")
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="OAuth", resource_metadata="`+srv.URL+`/.well-known/oauth-protected-resource/mcp", scope="read write"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"resource": srv.URL + "/mcp", "authorization_servers": []string{srv.URL + issuerPath}})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server"+issuerPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		m := []string{"plain"}
		if s256 {
			m = append(m, "S256")
		}
		json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL + issuerPath, "code_challenge_methods_supported": m, "registration_endpoint": srv.URL + "/register", "client_id_metadata_document_supported": true})
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func reader(srv *httptest.Server) *Reader {
	c := srv.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Reader{HTTP: c, UserAgent: "test"}
}

func TestReadOAuthServer(t *testing.T) {
	srv := server(t, "/tenant", true)
	got := reader(srv).Read(context.Background(), srv.URL+"/mcp", time.Unix(0, 0))
	if got.Error != "" || got.Status != 401 || !got.Challenge || got.Issuer != srv.URL+"/tenant" || !got.S256 || !got.DCR || !got.CIMD {
		t.Fatalf("got %+v", got)
	}
}

func TestReadRefusesForeignIssuer(t *testing.T) {
	srv := server(t, "", true)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"issuer": "https://elsewhere.example"})
	})
	r := reader(srv)
	if _, err := r.asMetadata(context.Background(), srv.URL); err != nil {
		t.Fatalf("own issuer refused: %v", err)
	}
	other := httptest.NewTLSServer(mux)
	defer other.Close()
	r.HTTP = other.Client()
	if _, err := r.asMetadata(context.Background(), other.URL); err == nil {
		t.Fatal("a document naming another issuer was accepted")
	}
}

func TestReadOpenServer(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	got := reader(srv).Read(context.Background(), srv.URL+"/mcp", time.Unix(0, 0))
	if got.Error != "" || got.Status != 200 || got.Challenge || got.Issuer != "" {
		t.Fatalf("got %+v", got)
	}
}

func TestReadRefusesPlainHTTP(t *testing.T) {
	got := (&Reader{HTTP: http.DefaultClient}).Read(context.Background(), "http://example.com/mcp", time.Unix(0, 0))
	if got.Error == "" || got.Status != 0 {
		t.Fatalf("http URL was read: %+v", got)
	}
}

func TestSameIssuer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://accounts.google.com", "https://accounts.google.com/", true},
		{"https://a.example/x", "https://a.example/x", true},
		{"https://a.example/x", "https://a.example/x/", false},
		{"https://a.example", "https://b.example", false},
		{"https://a.example", "http://a.example", false},
	} {
		if got := SameIssuer(c.a, c.b); got != c.want {
			t.Errorf("SameIssuer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestParseChallenge(t *testing.T) {
	s, p := parseChallenge(`Bearer error="invalid_request", error_description="No token, sorry",resource_metadata="https://x/.well-known/oauth-protected-resource/mcp/"`)
	if s != "Bearer" || p["resource_metadata"] != "https://x/.well-known/oauth-protected-resource/mcp/" || p["error_description"] != "No token, sorry" {
		t.Fatalf("got %q %v", s, p)
	}
}

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "127.0.0.1": false, "10.1.2.3": false, "169.254.169.254": false,
		"100.64.0.1": false, "::1": false, "fd00::1": false, "2606:4700::1111": true, "::ffff:10.0.0.1": false,
	} {
		if got := IsPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("IsPublic(%s) = %v", addr, got)
		}
	}
}

func TestClassifyDropsLocalAddress(t *testing.T) {
	err := &net.OpError{Op: "read", Net: "tcp", Source: &net.TCPAddr{IP: net.ParseIP("172.19.0.2"), Port: 35382}, Addr: &net.TCPAddr{IP: net.ParseIP("104.21.15.186"), Port: 443}, Err: errors.New("connection reset by peer")}
	got := classify(err)
	if got != "connection reset" || strings.Contains(got, "172.19") {
		t.Fatalf("classify = %q", got)
	}
}
