package judge

import (
	"net/url"
	"strings"

	"github.com/k-k1/mcporigin/internal/registry"
)

const urlHasVariable = "the URL has a variable"

// NotReadable says why read never selects the remote rem of entry e (SPEC.md, Readings), and is ""
// when it does. It is the one statement of that rule: read picks by it and Judge decides by it
// whether a later reading could still come.
func NotReadable(e registry.Entry, rem registry.Remote) string {
	switch {
	case e.Status != "active":
		return "the server is not active"
	case rem.Type != "streamable-http":
		return "not streamable-http"
	case strings.Contains(rem.URL, "{"):
		return urlHasVariable
	}
	if u, err := url.Parse(rem.URL); err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return "the URL is not https with a host"
	}
	return ""
}

// ReadSet holds the URLs read selects from a Registry list. A reading is kept by URL, so every
// entry that publishes one of them is judged with it, whatever its own status.
type ReadSet map[string]bool

// ReadURLs returns the ReadSet of entries.
func ReadURLs(entries []registry.Entry) ReadSet {
	s := ReadSet{}
	for _, e := range entries {
		for _, rem := range e.Remotes {
			if NotReadable(e, rem) == "" {
				s[rem.URL] = true
			}
		}
	}
	return s
}
