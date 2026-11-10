package outbound

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestGuardedClient_DialTimeoutUsesConfiguredCode(t *testing.T) {
	cfg := GuardConfig{
		Timeout:  time.Second,
		Rejected: errors.ErrAppDestinationRejected, Unavailable: errors.ErrAppUnavailable, TimedOut: errors.ErrDependencyTimeout,
	}
	client, err := newGuardedClientWith(cfg,
		&fakeResolver{addresses: []netip.Addr{netip.MustParseAddr("8.8.8.8")}},
		&fakeDialer{err: &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}},
	)
	require.NoError(t, err)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://app.example/", nil)
	require.NoError(t, err)
	res, err := client.Do(req)
	if res != nil {
		require.NoError(t, res.Body.Close())
	}
	require.ErrorIs(t, err, cfg.TimedOut)
}

func TestGuardedPolicy_ContextErrors(t *testing.T) {
	p, err := newPolicyFor(GuardConfig{
		Rejected: errors.ErrAppDestinationRejected, Unavailable: errors.ErrAppUnavailable, TimedOut: errors.ErrDependencyTimeout,
	})
	require.NoError(t, err)
	t.Run("deadline", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(t.Context(), time.Time{})
		defer cancel()
		require.ErrorIs(t, p.safeNetworkError(ctx, ctx.Err()), p.timedOut)
	})
	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := p.safeNetworkError(ctx, ctx.Err())
		require.ErrorIs(t, err, p.unavailable)
		require.ErrorIs(t, err, context.Canceled)
	})
}

func TestGuardedBody_UsesAppMappingWithoutRawCause(t *testing.T) {
	body := safeBody{ReadCloser: secretBody{}, unavailable: errors.ErrAppUnavailable}
	_, err := io.ReadAll(body)
	require.ErrorIs(t, err, errors.ErrAppUnavailable)
	require.NotContains(t, err.Error(), "raw-secret")
	err = body.Close()
	require.ErrorIs(t, err, errors.ErrAppUnavailable)
	require.NotContains(t, err.Error(), "raw-secret")
}

func TestGuardedClient_UnreachableCodeForDNSAndConnectFailures(t *testing.T) {
	cfg := GuardConfig{
		Timeout:  time.Second,
		Rejected: errors.ErrLLMProviderRejected, Unavailable: errors.ErrProviderUnavailable, TimedOut: errors.ErrDependencyTimeout,
		Unreachable: errors.ErrLLMProviderUnreachable,
	}
	for name, tc := range map[string]struct {
		resolver *fakeResolver
		dialer   *fakeDialer
	}{
		"dns": {resolver: &fakeResolver{err: &net.DNSError{Err: "no such host", Name: "x.invalid", IsNotFound: true}}, dialer: &fakeDialer{}},
		"connect": {resolver: &fakeResolver{addresses: []netip.Addr{netip.MustParseAddr("8.8.8.8")}},
			dialer: &fakeDialer{err: &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrPermission}}},
	} {
		t.Run(name, func(t *testing.T) {
			client, err := newGuardedClientWith(cfg, tc.resolver, tc.dialer)
			require.NoError(t, err)
			defer client.CloseIdleConnections()
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://x.invalid/", nil)
			require.NoError(t, err)
			res, err := client.Do(req)
			if res != nil {
				require.NoError(t, res.Body.Close())
			}
			require.ErrorIs(t, err, cfg.Unreachable)
		})
	}
}

func TestGuardedClient_WithoutUnreachableCodeKeepsUnavailable(t *testing.T) {
	p, err := newPolicyFor(GuardConfig{
		Rejected: errors.ErrAppDestinationRejected, Unavailable: errors.ErrAppUnavailable, TimedOut: errors.ErrDependencyTimeout,
	})
	require.NoError(t, err)
	got := p.safeNetworkError(t.Context(), &net.DNSError{Err: "no such host", IsNotFound: true})
	require.ErrorIs(t, got, p.unavailable)
}
