package outbound_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
)

type fakeResolver map[string][]netip.Addr

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if addrs, ok := f[host]; ok {
		return addrs, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

type recordingDialer struct{ dialed []string }

func (d *recordingDialer) DialContext(_ context.Context, _, address string) (net.Conn, error) {
	d.dialed = append(d.dialed, address)
	return nil, errors.ErrProviderUnavailable // no real connection in the policy table
}

func appGuard() outbound.GuardConfig {
	return outbound.GuardConfig{Timeout: time.Second, PrivateAllowlist: []string{"sample-app:8100", "metadata.allowed:80"},
		Rejected: errors.ErrAppDestinationRejected, Unavailable: errors.ErrAppUnavailable, TimedOut: errors.ErrDependencyTimeout}
}

func TestGuardedClient_SSRFTable(t *testing.T) {
	resolver := fakeResolver{
		"public.example":      {netip.MustParseAddr("93.184.216.34")},
		"mixed.example":       {netip.MustParseAddr("93.184.216.34"), netip.MustParseAddr("10.0.0.7")},
		"rebind.example":      {netip.MustParseAddr("127.0.0.1")},
		"metadata.internal":   {netip.MustParseAddr("169.254.169.254")},
		"v6private.example":   {netip.MustParseAddr("fd00::1")},
		"v6linklocal.example": {netip.MustParseAddr("fe80::1")},
		"mapped.example":      {netip.MustParseAddr("::ffff:10.0.0.1")},
		"sample-app":          {netip.MustParseAddr("172.18.0.5")},
		"metadata.allowed":    {netip.MustParseAddr("169.254.169.254")},
		"cgnat.example":       {netip.MustParseAddr("100.64.0.9")},
	}
	cases := []struct {
		url      string
		rejected bool // true: Rejected before any dial; false: the dial is attempted (policy passed)
	}{
		{"https://public.example/x", false},
		{"https://mixed.example/x", true},          // any denied answer rejects (no partial use)
		{"https://rebind.example/x", true},         // the answer at dial time is what counts
		{"https://metadata.internal/latest", true}, // cloud metadata
		{"http://169.254.169.254/latest", true},
		{"https://[fd00::1]/", true},
		{"https://v6private.example/", true},
		{"https://v6linklocal.example/", true},
		{"https://mapped.example/", true},
		{"https://[::ffff:127.0.0.1]/", true},
		{"https://0.0.0.0/", true},
		{"https://cgnat.example/", true},
		{"https://2130706433/", true}, // numeric last label (R13)
		{"https://0177.0.0.1/", true},
		{"http://public.example/x", true},     // http only for allowlisted host:port
		{"http://sample-app:8100/t", false},   // allowlisted private destination
		{"http://sample-app:8101/t", true},    // wrong port: not allowlisted
		{"http://metadata.allowed:80/", true}, // link-local stays blocked even when allowlisted
		{"https://user:pw@public.example/", true},
	}
	for _, c := range cases {
		t.Run(c.url, func(t *testing.T) {
			dialer := &recordingDialer{}
			client, err := outbound.NewGuardedClientForTest(appGuard(), resolver, dialer)
			require.NoError(t, err)
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, c.url, nil)
			_, err = client.Do(req) //nolint:bodyclose // every case expects an error, so there is no response
			require.Error(t, err)
			if c.rejected {
				require.ErrorIs(t, err, errors.ErrAppDestinationRejected)
				require.Empty(t, dialer.dialed)
			} else {
				require.ErrorIs(t, err, errors.ErrAppUnavailable) // the fake dialer refuses after the policy passed
				require.NotEmpty(t, dialer.dialed)
				for _, address := range dialer.dialed {
					host, _, _ := net.SplitHostPort(address)
					_, parseErr := netip.ParseAddr(host)
					require.NoError(t, parseErr, "dials a checked IP literal, never the hostname")
				}
			}
		})
	}
}

func TestGuardedClient_RedirectIsRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest", http.StatusFound)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	cfg := appGuard()
	cfg.PrivateAllowlist = []string{"127.0.0.1:" + strings.Split(host, ":")[1]}
	client, err := outbound.NewGuardedClient(cfg)
	require.NoError(t, err)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/tool", nil)
	_, err = client.Do(req) //nolint:bodyclose // every case expects an error, so there is no response
	require.ErrorIs(t, err, errors.ErrAppDestinationRejected)
}

func TestNewClient_KeepsLLMErrorMapping(t *testing.T) {
	client, err := outbound.NewClient(time.Second, nil)
	require.NoError(t, err)
	req, _ := http.NewRequest(http.MethodGet, "http://public.example/", nil)
	_, err = client.Do(req) //nolint:bodyclose // every case expects an error, so there is no response
	require.ErrorIs(t, err, errors.ErrLLMProviderRejected)
}

func TestGuardedClient_LinkLocalStaysBlockedEvenWhenAllowlisted(t *testing.T) {
	cfg := appGuard()
	cfg.PrivateAllowlist = []string{"ll-app:8100"}
	for _, address := range []string{"fe80::1", "169.254.10.10", "fd00::5"} {
		dialer := &recordingDialer{}
		client, err := outbound.NewGuardedClientForTest(cfg, fakeResolver{"ll-app": {netip.MustParseAddr(address)}}, dialer)
		require.NoError(t, err)
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://ll-app:8100/t", nil)
		_, err = client.Do(req)   //nolint:bodyclose // every case expects an error, so there is no response
		if address == "fd00::5" { // a private (not link-local) answer is the allowed case: the dial happens
			require.ErrorIs(t, err, errors.ErrAppUnavailable, address)
			require.NotEmpty(t, dialer.dialed, address)
			continue
		}
		require.ErrorIs(t, err, errors.ErrAppDestinationRejected, address)
		require.Empty(t, dialer.dialed, address)
	}
}

func TestNewGuardedClient_RefusesAnIncompleteMapping(t *testing.T) {
	cfg := appGuard()
	cfg.Rejected = ""
	_, err := outbound.NewGuardedClient(cfg)
	require.ErrorIs(t, err, errors.ErrValidationFailed)
	cfg = appGuard()
	cfg.Timeout = 0
	_, err = outbound.NewGuardedClient(cfg)
	require.ErrorIs(t, err, errors.ErrValidationFailed)
}
