package client

import (
	"context"
	stderrors "errors"
	"math"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/apptoken"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
)

const (
	decimalBase    = 10
	retryAfterBits = 64
	maxRetryAfter  = time.Duration(math.MaxInt64)
)

// retryClass is how safe it is to send the request again (R12).
type retryClass int

const (
	// classTerminal: never retried.
	classTerminal retryClass = iota
	// classAnyTool: the request never reached the App, or the App refused it before acting (429, 503).
	classAnyTool
	// classIdempotentOnly: the App may have acted; only a tool declared idempotent is sent again, with the same key.
	classIdempotentOnly
)

type outcome struct {
	result     AppResult
	err        error
	class      retryClass
	retryAfter time.Duration
}

func terminal(err error) outcome { return outcome{err: err, class: classTerminal} }

func (o outcome) mayRetry(idempotent bool) bool {
	return o.class == classAnyTool || (o.class == classIdempotentOnly && idempotent)
}

// attempts runs the attempt loop inside the call's deadline. It does not use retry.Do: that maps every failure to the
// provider's catalog code and cannot tell a request that was never written from one that was.
func (c *AppClient) attempts(ctx context.Context, call AppCall, prepared request, run *callRun) (AppResult, error) {
	policy := retry.Policy{
		RetryConfig: config.RetryConfig{MaxAttempts: c.cfg.MaxAttempts, BaseDelay: c.cfg.RetryBaseDelay, MaxDelay: c.cfg.RetryMaxDelay},
		Sleep:       c.sleep, Rand: c.rand,
	}
	deadline, _ := ctx.Deadline()
	for attempt := 0; ; attempt++ {
		run.attempts = attempt + 1
		current := c.attempt(ctx, call, prepared, run)
		if current.err == nil {
			return current.result, nil
		}
		if !current.mayRetry(call.App.Tool.Idempotent) || run.attempts >= c.cfg.MaxAttempts {
			return AppResult{}, current.err
		}
		delay := max(retry.Backoff(policy, attempt), current.retryAfter)
		if time.Until(deadline) <= delay {
			return AppResult{}, errors.ErrAppUnavailable.WithDetails(map[string]any{detailReason: reasonRetryAfterBeyondWindow}).WithCause(current.err)
		}
		if err := c.sleep(ctx, delay); err != nil {
			return AppResult{}, contextFailure(ctx)
		}
	}
}

// attempt sends the request once with a fresh token (its exp stays valid and its jti is new).
func (c *AppClient) attempt(ctx context.Context, call AppCall, prepared request, run *callRun) outcome {
	issued, err := c.signer.Issue(claimsFor(call, prepared))
	if err != nil {
		return terminal(err)
	}
	run.jti = issued.ID

	// Safety depends on whether the request was written, not on the kind of error: the trace says so.
	var written atomic.Bool
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { written.Store(true) }})
	req, err := http.NewRequestWithContext(traced, http.MethodPost, prepared.target.String(), newBody(call.Input))
	if err != nil {
		return terminal(errors.ErrAppDestinationRejected.WithDetails(map[string]any{detailReason: reasonURL}))
	}
	req.GetBody = nil
	req.Header.Set(httpx.HeaderAuthorization, httpx.AuthSchemeBearer+" "+issued.Token)
	req.Header.Set(httpx.HeaderContentType, httpx.MediaTypeJSON)
	req.Header.Set(httpx.HeaderAccept, httpx.MediaTypeJSON)
	req.Header.Set(httpx.HeaderUserAgent, userAgentName)
	req.Header.Set(requestid.Header, prepared.requestID)
	req.Header.Set(httpx.HeaderIdempotencyKey, call.IdempotencyKey)

	res, err := c.http.Do(req)
	if err != nil {
		return transportOutcome(ctx, err, written.Load())
	}
	defer func() { _ = res.Body.Close() }()
	run.status = res.StatusCode
	return c.responseOutcome(ctx, res)
}

func claimsFor(call AppCall, prepared request) apptoken.Claims {
	claims := apptoken.Claims{
		OrgID: prepared.orgID, Scope: apptoken.ToolScope(call.App.Tool.Name), RequestID: prepared.requestID,
		Audience: call.App.AppID.String(), Channel: string(call.Channel), VisitorID: call.VisitorID,
	}
	if call.AgentID != uuid.Nil {
		claims.AgentID = call.AgentID.String()
	}
	return claims
}

// transportOutcome maps a failure of Do. The error from net/http is a *url.Error whose text holds the URL, so it is
// never wrapped or logged: only the guard's catalog error inside it, or a code of our own, leaves this function.
func transportOutcome(ctx context.Context, err error, written bool) outcome {
	if stderrors.Is(err, errors.ErrAppDestinationRejected) {
		return terminal(errors.ToAppError(err))
	}
	if ctx.Err() != nil {
		return terminal(contextFailure(ctx))
	}
	class := classAnyTool
	if written {
		class = classIdempotentOnly
	}
	if stderrors.Is(err, errors.ErrDependencyTimeout) {
		return outcome{err: errors.ErrDependencyTimeout.WithDetails(map[string]any{detailReason: reasonTimeout}), class: class}
	}
	return outcome{err: errors.ErrAppUnavailable.WithDetails(map[string]any{detailReason: reasonTransport}), class: class}
}

// contextFailure is what an expired or canceled call context means: the tool ran out of time, or the run was stopped.
func contextFailure(ctx context.Context) error {
	if stderrors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.ErrDependencyTimeout.WithDetails(map[string]any{detailReason: reasonTimeout})
	}
	return errors.ErrAppUnavailable.WithDetails(map[string]any{detailReason: reasonCanceled}).WithCause(ctx.Err())
}

func (c *AppClient) responseOutcome(ctx context.Context, res *http.Response) outcome {
	status := res.StatusCode
	switch {
	case status >= http.StatusOK && status < http.StatusMultipleChoices:
		return c.successOutcome(ctx, res)
	case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable:
		return outcome{err: unavailableByStatus(status), class: classAnyTool, retryAfter: retryAfter(res.Header)}
	case status >= http.StatusInternalServerError:
		return outcome{err: unavailableByStatus(status), class: classIdempotentOnly, retryAfter: retryAfter(res.Header)}
	case status >= http.StatusBadRequest:
		return c.toolFailureOutcome(ctx, res)
	case status >= http.StatusMultipleChoices && status < http.StatusBadRequest && res.Header.Get(httpx.HeaderLocation) != "":
		// net/http follows a 301/302/303 through CheckRedirect (the guard refuses it), but returns a 307/308 as the
		// response when the request has no GetBody, which is how we send it. Either way a redirect is refused.
		return terminal(errors.ErrAppDestinationRejected.WithDetails(map[string]any{detailReason: reasonRedirect}))
	default:
		return terminal(invalidResponse(reasonStatus))
	}
}

func unavailableByStatus(status int) *errors.AppError {
	return errors.ErrAppUnavailable.WithDetails(map[string]any{detailReason: reasonHTTPStatus, detailStatus: status})
}

// retryAfter reads the delay an App asks for, as delta-seconds or an HTTP date; anything else is no request.
func retryAfter(header http.Header) time.Duration {
	value := strings.TrimSpace(header.Get(httpx.HeaderRetryAfter))
	seconds, err := strconv.ParseUint(value, decimalBase, retryAfterBits)
	// Saturate a valid delay that cannot fit in a Duration: it exceeds the call deadline, rather than meaning no delay.
	if stderrors.Is(err, strconv.ErrRange) || (err == nil && seconds > uint64(maxRetryAfter/time.Second)) {
		return maxRetryAfter
	}
	if err == nil {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(time.Until(at), 0)
	}
	return 0
}
