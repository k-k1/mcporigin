package reading

import "testing"

func TestErrorKind(t *testing.T) {
	cases := []struct {
		in, stage, kind string
		status          int
	}{
		{"", "", "", 0},
		{"not an https URL", StageRemote, KindNotHTTPS, 0},
		{"remote: timeout", StageRemote, "timeout", 0},
		{"remote: TLS certificate not valid for the host", StageRemote, "TLS certificate not valid for the host", 0},
		{"remote: something new", StageRemote, KindOther, 0},
		{"prm: https://a.example/.well-known/oauth-protected-resource: 404 Not Found", StageProtectedResourceMetadata, KindUnexpectedStatus, 404},
		{"prm: https://a.example/.well-known/oauth-protected-resource: no resource or authorization_servers", StageProtectedResourceMetadata, KindIncomplete, 0},
		{"prm: https://a.example/x: content type text/html", StageProtectedResourceMetadata, KindNotJSON, 0},
		{"prm: https://a.example/x: name does not resolve", StageProtectedResourceMetadata, "name does not resolve", 0},
		{"prm: https://a.example/x: invalid character '<' looking for beginning of value", StageProtectedResourceMetadata, KindNotJSON, 0},
		{"as https://i.example/?token=s: issuer is not an https URL without query or fragment", StageAuthorizationServerMetadata, KindIssuerNotValid, 0},
		{`as https://i.example: https://i.example/.well-known/openid-configuration states issuer "https://x"`, StageAuthorizationServerMetadata, KindIssuerMismatch, 0},
		{"as https://i.example: https://i.example/.well-known/openid-configuration: 500 Internal Server Error", StageAuthorizationServerMetadata, KindUnexpectedStatus, 500},
		{"something else", StageRemote, KindOther, 0},
	}
	known := map[string]bool{}
	for _, k := range ErrorKinds() {
		known[k] = true
	}
	for _, c := range cases {
		s, k, n := ErrorKind(c.in)
		if s != c.stage || k != c.kind || n != c.status {
			t.Errorf("%q: got %q %q %d, want %q %q %d", c.in, s, k, n, c.stage, c.kind, c.status)
		}
		if k != "" && !known[k] {
			t.Errorf("%q: kind %q is not in ErrorKinds", c.in, k)
		}
	}
}
