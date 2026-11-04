package model

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

var devHosts = []string{"localhost", "127.0.0.1"}

func TestNormalizeOrigin_Accepts(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"https", "https://shop.example.com", "https://shop.example.com"},
		{"host is lower-cased", "https://Shop.EXAMPLE.com", "https://shop.example.com"},
		{"idn host is lower-cased", "https://BÜCHER.example", "https://xn--bcher-kva.example"},
		{"punycode stays canonical", "https://XN--BCHER-KVA.example:443", "https://xn--bcher-kva.example"},
		{"ipv6", "https://[::1]:443", "https://[::1]"},
		{"scheme is lower-cased", "HTTPS://shop.example.com", "https://shop.example.com"},
		{"default https port dropped", "https://shop.example.com:443", "https://shop.example.com"},
		{"other port kept", "https://shop.example.com:8443", "https://shop.example.com:8443"},
		{"http on a dev host", "http://localhost", "http://localhost"},
		{"default http port dropped on a dev host", "http://localhost:80", "http://localhost"},
		{"dev host with port", "http://127.0.0.1:8300", "http://127.0.0.1:8300"},
		{"surrounding spaces trimmed", "  https://a.example  ", "https://a.example"},
		{"https on a dev host", "https://localhost:3000", "https://localhost:3000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeOrigin(tc.raw, devHosts)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestNormalizeOrigin_Rejects(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"empty", ""},
		{"no scheme", "shop.example.com"},
		{"http on a public host", "http://shop.example.com"},
		{"other scheme", "ftp://shop.example.com"},
		{"path", "https://shop.example.com/app"},
		{"trailing slash", "https://shop.example.com/"},
		{"query", "https://shop.example.com?x=1"},
		{"fragment", "https://shop.example.com#x"},
		{"wildcard", "https://*.example.com"},
		{"star only", "*"},
		{"userinfo", "https://user:pw@shop.example.com"},
		{"empty host", "https://"},
		{"bad port", "https://shop.example.com:99999"},
		{"port zero", "https://shop.example.com:0"},
		{"embedded space", "https://shop .example.com"},
		{"opaque", "https:shop.example.com"},
		{"invalid bracketed host", "https://[not-an-ip]"},
		{"invalid dns host", "https://bad;host.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NormalizeOrigin(tc.raw, devHosts)
			require.ErrorIs(t, err, errors.ErrWidgetOriginInvalid)
		})
	}
}
