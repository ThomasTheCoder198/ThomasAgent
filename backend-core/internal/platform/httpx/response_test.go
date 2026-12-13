package httpx

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
)

const testRequestID = "req_3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21"

type responseBody struct {
	Data  json.RawMessage `json:"data"`
	Meta  *ResponseMeta   `json:"meta"`
	Error *ErrorDetail    `json:"error"`
}

func decodeResponse(t *testing.T, rec *httptest.ResponseRecorder) responseBody {
	t.Helper()
	var response responseBody
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	return response
}

func newTestRouter(logged *[]*errors.AppError) *gin.Engine {
	r := NewRouter(func(_ context.Context, e *errors.AppError) { *logged = append(*logged, e) })
	r.GET("/ok", wrapHTTP(func(w http.ResponseWriter, req *http.Request) {
		WriteSuccess(w, req, http.StatusOK, map[string]string{"hello": "world"})
	}))
	r.GET("/conflict", wrapHTTP(func(w http.ResponseWriter, req *http.Request) {
		WriteError(w, req, errors.New(errors.CodeConflict, errors.WithDetails(map[string]any{"field": "name"})))
	}))
	r.GET("/boom", wrapHTTP(func(w http.ResponseWriter, req *http.Request) {
		WriteError(w, req, context.DeadlineExceeded)
	}))
	r.GET("/panic", wrapHTTP(func(http.ResponseWriter, *http.Request) { panic("secret internal state") }))
	return r
}

func performRequest(r http.Handler, method, path, lang string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	req.Header.Set("Accept-Language", lang)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestWriteSuccess_ResponseIncludesRequestID(t *testing.T) {
	var logged []*errors.AppError
	rec := performRequest(newTestRouter(&logged), http.MethodGet, "/ok", "vi")
	require.Equal(t, http.StatusOK, rec.Code)
	response := decodeResponse(t, rec)
	require.JSONEq(t, `{"hello":"world"}`, string(response.Data))
	require.NotEmpty(t, response.Meta.RequestID)
	require.Equal(t, response.Meta.RequestID, rec.Header().Get(requestid.Header))
}

func TestWriteError_UsesCatalogAndLanguage(t *testing.T) {
	var logged []*errors.AppError
	rec := performRequest(newTestRouter(&logged), http.MethodGet, "/conflict", "en")
	require.Equal(t, http.StatusConflict, rec.Code)
	response := decodeResponse(t, rec)
	require.Equal(t, "CONFLICT", response.Error.Code)
	require.Equal(t, "The request conflicts with the current state.", response.Error.Message)
	require.Equal(t, "name", response.Error.Details["field"])
	require.Empty(t, logged, "4xx errors are not logged as failures")
}

func TestWriteError_InternalErrorHidesCauseAndIsLoggedOnce(t *testing.T) {
	var logged []*errors.AppError
	rec := performRequest(newTestRouter(&logged), http.MethodGet, "/boom", "vi")
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	response := decodeResponse(t, rec)
	require.Equal(t, "INTERNAL_ERROR", response.Error.Code)
	require.NotContains(t, rec.Body.String(), "deadline")
	require.Nil(t, response.Error.Details)
	require.Len(t, logged, 1)
}

func TestRouter_UnknownRouteUsesResponse(t *testing.T) {
	var logged []*errors.AppError
	rec := performRequest(newTestRouter(&logged), http.MethodGet, "/missing", "vi")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "NOT_FOUND", decodeResponse(t, rec).Error.Code)
}

func TestRouter_WrongMethodUsesResponse(t *testing.T) {
	var logged []*errors.AppError
	rec := performRequest(newTestRouter(&logged), http.MethodPost, "/ok", "vi")
	require.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	require.Equal(t, "METHOD_NOT_ALLOWED", decodeResponse(t, rec).Error.Code)
}

func TestRecoverPanics_ReturnsInternalResponse(t *testing.T) {
	var logged []*errors.AppError
	rec := performRequest(newTestRouter(&logged), http.MethodGet, "/panic", "vi")
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, "INTERNAL_ERROR", decodeResponse(t, rec).Error.Code)
	require.NotContains(t, rec.Body.String(), "secret internal state")
	require.NotContains(t, rec.Body.String(), "goroutine")
	require.Len(t, logged, 1)
}

func TestWriteError_ServerErrorSanitizesOverridesAndCarriesRequestID(t *testing.T) {
	ctx := requestid.NewContext(context.Background(), testRequestID)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "en")
	rec := httptest.NewRecorder()
	WriteError(rec, req, errors.New(errors.CodeProviderUnavailable,
		errors.WithMessage("secret override"), errors.WithDetails(map[string]any{"secret": "value"})))
	response := decodeResponse(t, rec)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "INTERNAL_ERROR", response.Error.Code)
	require.Equal(t, "Something went wrong. Please try again.", response.Error.Message)
	require.Equal(t, testRequestID, response.Error.RequestID)
	require.Nil(t, response.Error.Details)
	require.NotContains(t, rec.Body.String(), "secret")
	require.NotContains(t, rec.Body.String(), "traceId")
}

func TestRecoverPanics_ReturnsClientRequestIDWithNilLogger(t *testing.T) {
	r := NewRouter(nil)
	r.GET("/panic", wrapHTTP(func(http.ResponseWriter, *http.Request) { panic("secret panic") }))
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/panic", nil)
	req.Header.Set(requestid.Header, testRequestID)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Equal(t, testRequestID, decodeResponse(t, rec).Error.RequestID)
	require.Equal(t, testRequestID, rec.Header().Get(requestid.Header))
	require.NotContains(t, rec.Body.String(), "secret panic")
}

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestMountHealth_ReadinessReportsUnavailableDependency(t *testing.T) {
	var logged []*errors.AppError
	r := NewRouter(func(_ context.Context, e *errors.AppError) { logged = append(logged, e) })
	MountHealth(r, map[string]ReadinessDependency{"postgres": fakePinger{err: context.DeadlineExceeded}})
	rec := performRequest(r, http.MethodGet, "/readyz", "vi")
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.Equal(t, "INTERNAL_ERROR", decodeResponse(t, rec).Error.Code)
	require.Equal(t, errors.CodeProviderUnavailable, logged[0].Code)
	require.Len(t, logged, 1)
}

func TestWriteError_AfterCommitOnlyLogs(t *testing.T) {
	var logged []*errors.AppError
	r := NewRouter(func(_ context.Context, e *errors.AppError) { logged = append(logged, e) })
	r.GET("/late", wrapHTTP(func(w http.ResponseWriter, req *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("partial"))
		WriteError(w, req, errors.ErrProviderUnavailable)
	}))
	rec := performRequest(r, http.MethodGet, "/late", "vi")
	require.Equal(t, "partial", rec.Body.String())
	require.Len(t, logged, 1)
	require.Equal(t, errors.CodeProviderUnavailable, logged[0].Code)
}

func TestResponseCommitted_GinWriterAfterWriteAndFlush(t *testing.T) {
	r := NewRouter(nil)
	r.GET("/write", func(c *gin.Context) {
		require.False(t, ResponseCommitted(c.Writer))
		_, _ = c.Writer.Write([]byte("body"))
		require.True(t, ResponseCommitted(c.Writer))
	})
	r.GET("/flush", func(c *gin.Context) {
		require.False(t, ResponseCommitted(c.Writer))
		c.Writer.Flush()
		require.True(t, ResponseCommitted(c.Writer))
	})
	performRequest(r, http.MethodGet, "/write", "en")
	performRequest(r, http.MethodGet, "/flush", "en")
	require.False(t, ResponseCommitted(httptest.NewRecorder()))
}

func TestRespondPage_WritesMetaPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	res := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(res)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	next := "abc"
	RespondPage(ctx, http.StatusOK, []string{"a"}, PageInfo{Cursor: &next, Limit: 1}, nil)
	require.JSONEq(t, `{"data":["a"],"meta":{"requestId":"","page":{"cursor":"abc","limit":1}}}`, res.Body.String())

	res = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(res)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	RespondPage(ctx, http.StatusOK, []string{}, PageInfo{Limit: 30}, nil)
	require.JSONEq(t, `{"data":[],"meta":{"requestId":"","page":{"cursor":null,"limit":30}}}`, res.Body.String())

	res = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(res)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/x", nil)
	RespondPage(ctx, http.StatusOK, nil, PageInfo{Limit: 1}, errors.ErrNotFound)
	require.Equal(t, http.StatusNotFound, res.Code, "an error is answered like Respond, without a page")
}

func TestWriteErrorExposing_KeepsTheCatalogCodeOfAnAllowedServerError(t *testing.T) {
	var logged []*errors.AppError
	req := httptest.NewRequestWithContext(withErrorLogger(context.Background(), func(_ context.Context, e *errors.AppError) { logged = append(logged, e) }),
		http.MethodPost, "/test", nil)
	req.Header.Set("Accept-Language", "en")
	cause := context.DeadlineExceeded
	for name, tc := range map[string]struct {
		err    error
		status int
		code   errors.Code
	}{
		"unavailable": {errors.ErrProviderUnavailable.WithCause(cause), http.StatusServiceUnavailable, errors.CodeProviderUnavailable},
		"timeout":     {errors.ErrDependencyTimeout.WithCause(cause), http.StatusGatewayTimeout, errors.CodeDependencyTimeout},
		"not allowed": {errors.ErrRagxUnavailable.WithCause(cause), http.StatusServiceUnavailable, errors.CodeInternalError},
	} {
		t.Run(name, func(t *testing.T) {
			logged = nil
			rec := httptest.NewRecorder()

			WriteErrorExposing(rec, req, tc.err, errors.CodeProviderUnavailable, errors.CodeDependencyTimeout)

			require.Equal(t, tc.status, rec.Code)
			body := decodeResponse(t, rec).Error
			require.Equal(t, string(tc.code), body.Code)
			require.NotContains(t, rec.Body.String(), "deadline exceeded", "the cause stays in the log")
			require.Nil(t, body.Details)
			require.Len(t, logged, 1, "a server error is still logged once, at the boundary")
		})
	}
}

func TestWriteError_ClientCancelledRequestIs499WithoutErrorLog(t *testing.T) {
	var logged []*errors.AppError
	logger := func(_ context.Context, e *errors.AppError) { logged = append(logged, e) }
	cancelled, cancel := context.WithCancel(withErrorLogger(context.Background(), logger))
	cancel()
	live := withErrorLogger(context.Background(), logger)
	wrapped := fmt.Errorf("read chat attachments: %w", context.Canceled)
	for name, tc := range map[string]struct {
		ctx    context.Context
		err    error
		status int
		logged int
	}{
		"cancelled ctx and wrapped cancel":     {cancelled, wrapped, StatusClientClosedRequest, 0},
		"deadline on cancelled ctx":            {cancelled, context.DeadlineExceeded, http.StatusInternalServerError, 1},
		"other error on cancelled ctx":         {cancelled, stderrors.New("boom"), http.StatusInternalServerError, 1},
		"cancel error but request ctx is live": {live, wrapped, http.StatusInternalServerError, 1},
		"deadline on live ctx":                 {live, context.DeadlineExceeded, http.StatusInternalServerError, 1},
	} {
		t.Run(name, func(t *testing.T) {
			logged = nil
			req := httptest.NewRequestWithContext(tc.ctx, http.MethodGet, "/x", nil)
			rec := httptest.NewRecorder()

			WriteError(rec, req, tc.err)

			require.Equal(t, tc.status, rec.Code)
			require.Len(t, logged, tc.logged)
			if tc.status == http.StatusInternalServerError {
				require.Equal(t, "INTERNAL_ERROR", decodeResponse(t, rec).Error.Code)
			}
		})
	}
}
