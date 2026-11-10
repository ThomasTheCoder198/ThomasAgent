package outbound

import (
	"context"
	stderrors "errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

const resolverNetwork = "ip"

// Resolver and Dialer are the seams of NewGuardedClientWith: a caller's tests run the guard without DNS or sockets, and
// a caller with its own connect timeout supplies a dialer.
type Resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}
type Dialer interface {
	DialContext(context.Context, string, string) (net.Conn, error)
}

type (
	resolver = Resolver
	dialer   = Dialer
)

// GuardConfig carries the transport limits and the per-target catalog mapping: one SSRF policy serves the LLM
// provider and Custom App calls, and each reports its own error codes.
type GuardConfig struct {
	Timeout          time.Duration
	PrivateAllowlist []string
	// Rejected: the policy refused the destination or a redirect. Unavailable: network failure. TimedOut: dial deadline.
	Rejected, Unavailable, TimedOut errors.NamedError
	// Unreachable is optional: when set, a DNS, connect or TLS failure (a wrong or dead host) returns it instead of
	// Unavailable, so the operator can tell a bad address from a provider outage.
	Unreachable errors.NamedError
}

// NewClient is the LLM provider client: it keeps the provider error mapping.
func NewClient(timeout time.Duration, privateAllowlist []string) (*http.Client, error) {
	return NewGuardedClient(llmGuard(timeout, privateAllowlist))
}

func llmGuard(timeout time.Duration, privateAllowlist []string) GuardConfig {
	return GuardConfig{
		Timeout: timeout, PrivateAllowlist: privateAllowlist,
		Rejected: errors.ErrLLMProviderRejected, Unavailable: errors.ErrProviderUnavailable, TimedOut: errors.ErrDependencyTimeout,
		Unreachable: errors.ErrLLMProviderUnreachable,
	}
}

func NewGuardedClient(cfg GuardConfig) (*http.Client, error) {
	return newGuardedClientWith(cfg, &net.Resolver{}, &net.Dialer{Timeout: cfg.Timeout})
}

// NewGuardedClientWith is NewGuardedClient with a caller-chosen resolver and dialer. cfg.Timeout still bounds the TLS
// handshake, the response headers and idle connections, so a caller whose requests run longer than its connect timeout
// sets Timeout to the longest request and bounds the dial itself through its dialer.
func NewGuardedClientWith(cfg GuardConfig, lookup Resolver, connection Dialer) (*http.Client, error) {
	return newGuardedClientWith(cfg, lookup, connection)
}

// newGuardedClientWith is the test seam: tests inject a resolver and a dialer so the policy runs without sockets.
func newGuardedClientWith(cfg GuardConfig, lookup resolver, connection dialer) (*http.Client, error) {
	if cfg.Timeout <= 0 {
		return nil, errors.ErrValidationFailed.WithMessage("outbound timeout must be positive")
	}
	p, err := newPolicyFor(cfg)
	if err != nil {
		return nil, err
	}
	base := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return p.dialContext(ctx, network, address, lookup, connection)
		},
		TLSHandshakeTimeout:   cfg.Timeout,
		ResponseHeaderTimeout: cfg.Timeout,
		IdleConnTimeout:       cfg.Timeout,
		ForceAttemptHTTP2:     true,
	}
	return &http.Client{Timeout: cfg.Timeout, Transport: &transport{policy: p, base: base}, CheckRedirect: p.rejectRedirect}, nil
}

func (p *policy) rejectRedirect(*http.Request, []*http.Request) error {
	return p.rejected.WithMessage("outbound redirects are not permitted")
}

func (p *policy) dialContext(ctx context.Context, network, destination string, lookup resolver, connection dialer) (net.Conn, error) {
	host, port, err := net.SplitHostPort(destination)
	if err != nil || !validHost(host) || !validPort(port) {
		return nil, p.rejected
	}
	addresses, err := resolveAddresses(ctx, host, lookup)
	if err != nil {
		return nil, p.safeNetworkError(ctx, err)
	}
	privateAllowed := p.privateDestinations[net.JoinHostPort(strings.ToLower(host), port)]
	if len(addresses) == 0 {
		return nil, p.unavailable
	}
	for _, address := range addresses {
		if !p.permitsAddress(address, privateAllowed) {
			return nil, p.rejected.WithMessage("outbound address is not permitted")
		}
	}
	// Dial a checked IP rather than the hostname so DNS cannot change between validation and connection.
	var lastDialError error
	for _, address := range addresses {
		conn, err := connection.DialContext(ctx, network, net.JoinHostPort(address.String(), port))
		if err == nil {
			return conn, nil
		}
		lastDialError = err
	}
	return nil, p.safeNetworkError(ctx, lastDialError)
}

func resolveAddresses(ctx context.Context, host string, lookup resolver) ([]netip.Addr, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{address}, nil
	}
	return lookup.LookupNetIP(ctx, resolverNetwork, host)
}

func (p *policy) safeNetworkError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if stderrors.Is(ctxErr, context.DeadlineExceeded) {
			return p.timedOut
		}
		return p.unavailable.WithCause(ctxErr)
	}
	// Socket and DNS deadlines may implement net.Error without wrapping context.DeadlineExceeded.
	var networkErr net.Error
	if stderrors.Is(err, context.DeadlineExceeded) ||
		(stderrors.As(err, &networkErr) && networkErr.Timeout()) {
		return p.timedOut
	}
	if p.unreachable != "" && IsUnreachable(err) {
		return p.unreachable
	}
	return p.unavailable
}

type transport struct {
	policy *policy
	base   *http.Transport
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.policy.validateURL(req.URL); err != nil {
		return nil, err
	}
	res, err := t.base.RoundTrip(req)
	if err != nil {
		var appErr *errors.AppError
		if stderrors.As(err, &appErr) {
			return nil, appErr
		}
		return nil, t.policy.safeNetworkError(req.Context(), err)
	}
	res.Body = safeBody{ReadCloser: res.Body, unavailable: t.policy.unavailable}
	return res, nil
}

func (t *transport) CloseIdleConnections() { t.base.CloseIdleConnections() }

// safeBody hides raw read/close causes behind the target's Unavailable code. It does not cap the size: AppClient
// wraps the body with io.LimitReader (3a.2-4).
type safeBody struct {
	io.ReadCloser
	unavailable errors.NamedError
}

func (b safeBody) Read(buffer []byte) (int, error) {
	count, err := b.ReadCloser.Read(buffer)
	if err != nil && !stderrors.Is(err, io.EOF) {
		return count, b.unavailable
	}
	return count, err
}

func (b safeBody) Close() error {
	if err := b.ReadCloser.Close(); err != nil {
		return b.unavailable
	}
	return nil
}
