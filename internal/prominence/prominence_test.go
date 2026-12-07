package prominence

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	in := "1,google.com\r\n2,Cloudflare.COM\r\n3,vercel.app\r\n4,github.io\r\n5,cloudflare.com\r\n6,www.example.com\r\n\r\n7,example.org.\r\n8,toolate.com\r\n"
	got, err := Parse(strings.NewReader(in), 7)
	if err != nil {
		t.Fatal(err)
	}
	// Public suffixes (vercel.app, github.io) and names that are not registrable domains
	// (www.example.com) are dropped; a domain keeps its best rank; ranks past top are ignored.
	want := map[string]int{"google.com": 1, "cloudflare.com": 2, "example.org": 7}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Parse = %v, want %v", got, want)
	}
	for _, bad := range []string{"x,google.com\n", "google.com\n", "0,google.com\n", ""} {
		if _, err := Parse(strings.NewReader(bad), 10); err == nil {
			t.Errorf("Parse(%q) accepted", bad)
		}
	}
}

func TestFetch(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if ua := r.Header.Get("User-Agent"); ua != "test-agent" {
			t.Errorf("User-Agent %q", ua)
		}
		switch r.URL.Path {
		case "/api/lists/date/latest":
			fmt.Fprint(w, `{"list_id":"AB12C","available":true,"failed":false,"created_on":"2026-12-06T22:00:02.337491"}`)
		case "/download/AB12C/4":
			fmt.Fprint(w, "1,google.com\n2,cloudflare.com\n3,vercel.app\n4,notion.so\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	l, err := Fetch(context.Background(), srv.Client(), srv.URL, "test-agent", 4)
	if err != nil {
		t.Fatal(err)
	}
	if l.ID != "AB12C" || l.Date != "2026-12-06" || l.Top != 4 || l.URL != srv.URL+"/list/AB12C/1000000" || len(l.Ranks) != 3 || l.Rank("Notion.so") != 4 {
		t.Errorf("Fetch = %+v", l)
	}
	if err := l.Validate(); err != nil {
		t.Error(err)
	}
	if len(paths) != 2 {
		t.Errorf("%d requests, want 2: %v", len(paths), paths)
	}
}

func TestFetchRefuses(t *testing.T) {
	for name, latest := range map[string]string{
		"not available": `{"list_id":"AB12C","available":false,"created_on":"2026-12-06T00:00:00"}`,
		"odd list ID":   `{"list_id":"../x","available":true,"created_on":"2026-12-06T00:00:00"}`,
		"odd date":      `{"list_id":"AB12C","available":true,"created_on":"yesterday"}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/lists/date/latest" {
				fmt.Fprint(w, latest)
				return
			}
			fmt.Fprint(w, "1,google.com\n")
		}))
		if _, err := Fetch(context.Background(), srv.Client(), srv.URL, "ua", 1); err == nil {
			t.Errorf("%s: accepted", name)
		}
		srv.Close()
	}
	// A list far shorter than asked for is a truncated download, not a ranking.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/lists/date/latest" {
			fmt.Fprint(w, `{"list_id":"AB12C","available":true,"created_on":"2026-12-06T00:00:00"}`)
			return
		}
		fmt.Fprint(w, "1,google.com\n")
	}))
	defer srv.Close()
	if _, err := Fetch(context.Background(), srv.Client(), srv.URL, "ua", 100); err == nil {
		t.Error("a truncated list was accepted")
	}
}

func TestValidateAndAge(t *testing.T) {
	ok := List{Source: Source, ID: "AB12C", Date: "2026-12-06", Top: 10, Ranks: map[string]int{"google.com": 1}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if age, err := ok.Age(time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)); err != nil || age != 24*time.Hour {
		t.Errorf("Age = %v, %v", age, err)
	}
	for name, mutate := range map[string]func(*List){
		"source":   func(l *List) { l.Source = "other" },
		"id":       func(l *List) { l.ID = "a/b" },
		"date":     func(l *List) { l.Date = "2026-13-01" },
		"empty":    func(l *List) { l.Ranks = nil },
		"past top": func(l *List) { l.Ranks = map[string]int{"google.com": 11} },
	} {
		l := ok
		l.Ranks = map[string]int{"google.com": 1}
		mutate(&l)
		if l.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	var none *List
	if none.Rank("google.com") != 0 {
		t.Error("a nil list ranks a domain")
	}
}

// The run's log shows these errors, and no rank is published: neither a ranked domain with its
// rank nor a line of the downloaded list may be in them.
func TestErrorsHoldNoRanks(t *testing.T) {
	l := &List{Source: Source, ID: "AB12C", Date: "2026-12-06", Top: 100000, Ranks: map[string]int{"secret.com": 100001}}
	errs := []error{l.Validate()}
	for _, csv := range []string{"54321,secret.com,extra\nsecret.com\n", "x54321,secret.com\n", "0,secret.com\n"} {
		_, err := Parse(strings.NewReader(csv), 100000)
		errs = append(errs, err)
	}
	for _, err := range errs {
		if err == nil {
			t.Fatal("a bad list was accepted")
		}
		for _, not := range []string{"secret", "54321", "100001"} {
			if strings.Contains(err.Error(), not) {
				t.Errorf("%q in %q", not, err)
			}
		}
	}
}
