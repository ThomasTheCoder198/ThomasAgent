package mcpx

import (
	"context"
	stderrors "errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const (
	reasonKey      = "reason"
	reasonTooLarge = "too_large"
	// reasonSessionGone marks the MCP_UNAVAILABLE of a 404 or 410: the server no longer knows the endpoint's session.
	reasonSessionGone = "session_gone"
)

type endpointTransport struct {
	base     http.RoundTripper
	origin   *url.URL
	headers  func(context.Context) (http.Header, error)
	maxBytes int64
}

func endpointClient(base *http.Client, origin *url.URL, headers func(context.Context) (http.Header, error), maxBytes int64) *http.Client {
	client := *base
	rt := base.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	client.Transport = &endpointTransport{base: rt, origin: origin, headers: headers, maxBytes: maxBytes}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.ErrMCPDestinationRejected }
	// A persistent SSE response must outlive a connect or call deadline; individual operations own their contexts.
	client.Timeout = 0
	client.Jar = nil
	return &client
}

func (t *endpointTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.roundTrip(req)
	if err != nil {
		recordFailure(req.Context(), err)
	}
	return response, err
}

func (t *endpointTransport) roundTrip(req *http.Request) (*http.Response, error) {
	if !sameOrigin(t.origin, req.URL) {
		return nil, errors.ErrMCPDestinationRejected
	}
	clone := req.Clone(req.Context())
	if t.headers != nil {
		headers, err := t.headers(req.Context())
		if err != nil {
			return nil, mapError(err, false)
		}
		for name, values := range headers {
			clone.Header.Del(name)
			for _, value := range values {
				clone.Header.Add(name, value)
			}
		}
	}
	clone.Header.Del(requestid.Header)
	response, err := t.base.RoundTrip(clone)
	if err != nil {
		return nil, err
	}
	if err = responseError(response.StatusCode); err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	if response.ContentLength > t.maxBytes {
		_ = response.Body.Close()
		return nil, tooLarge()
	}
	response.Body = &cappedBody{ReadCloser: response.Body, remaining: t.maxBytes, ctx: req.Context()}
	return response, nil
}

func responseError(status int) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return errors.ErrMCPAuthRequired
	case status >= http.StatusMultipleChoices && status < http.StatusBadRequest:
		return errors.ErrMCPDestinationRejected
	case status == http.StatusNotFound || status == http.StatusGone:
		return errors.ErrMCPUnavailable.WithDetails(map[string]any{reasonKey: reasonSessionGone})
	case status >= http.StatusInternalServerError:
		return errors.ErrMCPUnavailable
	default:
		return nil
	}
}

// IsSessionGone says the endpoint answered 404 or 410, so a session stored for it (Composio, R12) is stale and a new one
// may be created. Everything else, 5xx included, is the server being unreachable.
func IsSessionGone(err error) bool {
	var app *errors.AppError
	return stderrors.As(err, &app) && app.Details[reasonKey] == reasonSessionGone
}

func sameOrigin(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && originPort(a) == originPort(b) && b.User == nil
}
func originPort(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}
func tooLarge() error {
	return errors.ErrMCPResponseInvalid.WithDetails(map[string]any{reasonKey: reasonTooLarge})
}

type cappedBody struct {
	io.ReadCloser
	remaining int64
	ctx       context.Context
}

func (b *cappedBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining <= 0 {
		return b.probe()
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	return n, err
}

func (b *cappedBody) probe() (int, error) {
	var probe [1]byte
	n, err := b.ReadCloser.Read(probe[:])
	if n == 0 {
		return 0, err
	}
	if b.ctx != nil {
		recordFailure(b.ctx, tooLarge())
	}
	return 0, tooLarge()
}

// The SDK formats some read errors with %v. Carry only catalog errors alongside the operation so concurrent calls
// preserve their own failure mapping without inspecting strings or exposing third-party responses.
type failureKey struct{}
type failureState struct {
	mu  sync.Mutex
	err error
}

func recordFailure(ctx context.Context, err error) {
	if state, ok := ctx.Value(failureKey{}).(*failureState); ok {
		state.mu.Lock()
		state.err = mapError(err, false)
		state.mu.Unlock()
	}
}
func (s *failureState) failure() error { s.mu.Lock(); defer s.mu.Unlock(); return s.err }
func operationContext(ctx context.Context) (context.Context, *failureState) {
	state := &failureState{}
	return context.WithValue(ctx, failureKey{}, state), state
}
