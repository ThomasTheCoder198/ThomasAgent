package genkitx

import (
	"context"
	"net/http"
	"sync/atomic"
)

type attemptsKey struct{}

// Attempts counts the HTTP requests one model call made, so llm.call can report the provider SDK's retries (the SDK
// retries 429 and 5xx inside a single Generate).
type Attempts struct{ n atomic.Int64 }

// WithAttempts returns a context whose calls are counted by the returned Attempts. CountAttempts must sit in the
// HTTP client's transport for anything to be counted.
func WithAttempts(ctx context.Context) (context.Context, *Attempts) {
	attempts := &Attempts{}
	return context.WithValue(ctx, attemptsKey{}, attempts), attempts
}

// Count is the number of requests sent, and at least 1: a call that never reached the transport still was one attempt.
func (a *Attempts) Count() int {
	if a == nil {
		return 1
	}
	return max(int(a.n.Load()), 1)
}

type countingTransport struct{ next http.RoundTripper }

// CountAttempts wraps a transport so each request it sends is added to the Attempts in the request's context.
func CountAttempts(next http.RoundTripper) http.RoundTripper { return countingTransport{next: next} }

func (t countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if attempts, ok := req.Context().Value(attemptsKey{}).(*Attempts); ok {
		attempts.n.Add(1)
	}
	return t.next.RoundTrip(req)
}
