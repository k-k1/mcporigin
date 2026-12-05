package reading

import (
	"regexp"
	"strconv"
	"strings"
)

// Stages at which a reading can stop.
const (
	StageRemote                      = "remote"
	StageProtectedResourceMetadata   = "protectedResourceMetadata"
	StageAuthorizationServerMetadata = "authorizationServerMetadata"
)

// Kinds of error, a closed set. A reading's Error string carries URLs (a PRM or issuer URL, which
// may come from the remote) and decoder messages; only a kind from this set is ever published.
var transportKinds = []string{
	"resolves to a non-public address", "name does not resolve", "timeout", "connection refused",
	"connection reset", "TLS certificate not valid for the host", "TLS handshake failed",
	"connection closed", "connection failed",
}

const (
	KindNotHTTPS         = "not an https URL"
	KindUnexpectedStatus = "unexpected status"
	KindNotJSON          = "not JSON"
	KindIncomplete       = "incomplete document"
	KindIssuerMismatch   = "issuer mismatch"
	KindIssuerNotValid   = "issuer not valid"
	KindOther            = "other"
)

// ErrorKinds lists every kind ErrorKind can return, for the feed's schema test.
func ErrorKinds() []string {
	return append(append([]string{}, transportKinds...),
		KindNotHTTPS, KindUnexpectedStatus, KindNotJSON, KindIncomplete, KindIssuerMismatch, KindIssuerNotValid, KindOther)
}

var statusSuffix = regexp.MustCompile(`: ([1-5][0-9][0-9])( [^:]*)?$`)

// ErrorKind reduces a reading's Error to its stage, a kind from a closed set, and for an
// unexpected HTTP status that status. It returns empty strings for an empty Error.
func ErrorKind(e string) (stage, kind string, status int) {
	switch {
	case e == "":
		return "", "", 0
	case e == KindNotHTTPS:
		return StageRemote, KindNotHTTPS, 0
	case strings.HasPrefix(e, "remote: "):
		stage = StageRemote
	case strings.HasPrefix(e, "prm: "):
		stage = StageProtectedResourceMetadata
	case strings.HasPrefix(e, "as "):
		stage = StageAuthorizationServerMetadata
	default:
		return StageRemote, KindOther, 0
	}
	switch {
	case strings.HasSuffix(e, "no resource or authorization_servers"):
		return stage, KindIncomplete, 0
	case strings.Contains(e, " states issuer "):
		return stage, KindIssuerMismatch, 0
	case strings.HasSuffix(e, "issuer is not an https URL without query or fragment"):
		return stage, KindIssuerNotValid, 0
	case strings.Contains(e, ": content type "):
		return stage, KindNotJSON, 0
	}
	if m := statusSuffix.FindStringSubmatch(e); m != nil {
		n, _ := strconv.Atoi(m[1])
		return stage, KindUnexpectedStatus, n
	}
	for _, k := range transportKinds {
		if strings.HasSuffix(e, ": "+k) {
			return stage, k, 0
		}
	}
	if stage != StageRemote {
		// What is left after a successful GET is a JSON decoding error.
		return stage, KindNotJSON, 0
	}
	return stage, KindOther, 0
}
