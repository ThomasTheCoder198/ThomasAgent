package httpx

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

// StatusClientClosedRequest is the nginx convention for a request the client abandoned before the answer was ready.
const StatusClientClosedRequest = 499

const (
	mediaTypeJSON   = MediaTypeJSON
	contentTypeJSON = mediaTypeJSON + "; charset=utf-8"
)

// PageInfo is meta.page of a list response (spec §18.2); a nil Cursor marks the last page.
type PageInfo struct {
	Cursor *string `json:"cursor"`
	Limit  int     `json:"limit"`
}

type ResponseMeta struct {
	RequestID string    `json:"requestId"`
	Page      *PageInfo `json:"page,omitempty"`
	Counts    any       `json:"counts,omitempty"`
}

type ErrorDetail struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"requestId,omitempty"`
}

type successResponse struct {
	Data any          `json:"data"`
	Meta ResponseMeta `json:"meta"`
}

type errorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorLogger func(ctx context.Context, err *errors.AppError)

type errorLoggerKey struct{}

func Success(c *gin.Context, status int, data any) {
	WriteSuccess(c.Writer, c.Request, status, data)
}

func Fail(c *gin.Context, err error) {
	WriteError(c.Writer, c.Request, err)
	c.Abort()
}

func Respond(c *gin.Context, status int, data any, err error) {
	if err != nil {
		Fail(c, err)
		return
	}
	Success(c, status, data)
}

// RespondPage is Respond for a cursor-paged list.
func RespondPage(c *gin.Context, status int, data any, page PageInfo, err error) {
	RespondPageWithCounts(c, status, data, page, nil, err)
}

func RespondPageWithCounts(c *gin.Context, status int, data any, page PageInfo, counts any, err error) {
	if err != nil {
		Fail(c, err)
		return
	}
	writeJSON(c.Writer, status, successResponse{Data: data, Meta: ResponseMeta{RequestID: requestid.FromContext(c.Request.Context()), Page: &page, Counts: counts}})
}

func withErrorLogger(ctx context.Context, l ErrorLogger) context.Context {
	return context.WithValue(ctx, errorLoggerKey{}, l)
}

func WriteSuccess(w http.ResponseWriter, r *http.Request, status int, data any) {
	writeJSON(w, status, successResponse{Data: data, Meta: ResponseMeta{RequestID: requestid.FromContext(r.Context())}})
}

// FailExposing is Fail for an endpoint whose purpose is to report an upstream failure (the model Test button): the
// listed 5xx codes keep their catalog code and message instead of INTERNAL_ERROR. Their messages are generic, and the
// cause still goes to the log only.
func FailExposing(c *gin.Context, err error, exposed ...errors.Code) {
	WriteErrorExposing(c.Writer, c.Request, err, exposed...)
	c.Abort()
}

// RespondExposing is Respond with FailExposing's error handling.
func RespondExposing(c *gin.Context, status int, data any, err error, exposed ...errors.Code) {
	if err != nil {
		FailExposing(c, err, exposed...)
		return
	}
	Success(c, status, data)
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	WriteErrorExposing(w, r, err)
}

// WriteErrorExposing writes err like WriteError, except that a 5xx error whose code is in exposed keeps its catalog
// code and localized message (rule 4 otherwise masks every 5xx as INTERNAL_ERROR).
func WriteErrorExposing(w http.ResponseWriter, r *http.Request, err error, exposed ...errors.Code) {
	appErr := errors.ToAppError(err)
	if ResponseCommitted(w) {
		// The client already holds part of a response; the failure can only be recorded.
		logBoundaryError(r, appErr)
		return
	}
	status := appErr.HTTPStatus()
	if status >= http.StatusInternalServerError && clientCancelled(r, err) {
		// The client caused this and is gone: not a server fault, so no error log and no body.
		w.WriteHeader(StatusClientClosedRequest)
		return
	}
	body := ErrorDetail{
		Code:      string(appErr.Code),
		Message:   appErr.LocalizedMessage(errors.LangFromHeader(r.Header.Get(HeaderAcceptLanguage))),
		RequestID: requestid.FromContext(r.Context()),
	}
	switch {
	case status < http.StatusInternalServerError:
		body.Details = appErr.Details
	case slices.Contains(exposed, appErr.Code):
		logBoundaryError(r, appErr)
	default:
		internal := errors.ToAppError(errors.ErrInternalError)
		body.Code = string(internal.Code)
		body.Message = internal.LocalizedMessage(errors.LangFromHeader(r.Header.Get(HeaderAcceptLanguage)))
		logBoundaryError(r, appErr)
	}
	writeJSON(w, status, errorResponse{Error: body})
}

// clientCancelled is true only when the request's own context was cancelled and err is that cancellation; a server-side
// deadline (context.DeadlineExceeded) or an unrelated failure stays a server error.
func clientCancelled(r *http.Request, err error) bool {
	return stderrors.Is(r.Context().Err(), context.Canceled) && stderrors.Is(err, context.Canceled)
}

func logBoundaryError(r *http.Request, appErr *errors.AppError) {
	if errorLogger, ok := r.Context().Value(errorLoggerKey{}).(ErrorLogger); ok && errorLogger != nil {
		errorLogger(r.Context(), appErr)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set(HeaderContentType, contentTypeJSON)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
