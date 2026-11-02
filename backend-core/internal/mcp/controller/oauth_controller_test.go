package controller_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/controller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

func callbackRouter(oauth *stubOAuth) http.Handler {
	c := controller.NewOAuthController(oauth)
	r := httpx.NewRouter(nil)
	r.POST("/mcp-servers/:serverId/oauth/start", c.HandleStart)
	r.GET(controller.CallbackPath, c.HandleCallback)
	return r
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, http.NoBody))
	return rec
}

func TestOAuthStart_AnswersTheAuthorizationURL(t *testing.T) {
	oauth := &stubOAuth{startURL: "https://as.example/authorize?state=s"}
	rec := do(callbackRouter(oauth), http.MethodPost, "/mcp-servers/"+uuid.NewString()+"/oauth/start", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "https://as.example/authorize?state=s", dataOf(t, rec)["authorizationUrl"])
}

func TestOAuthStart_MalformedIDIsNotFoundAndServiceErrorsKeepTheirCode(t *testing.T) {
	rec := do(callbackRouter(&stubOAuth{}), http.MethodPost, "/mcp-servers/not-a-uuid/oauth/start", "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = do(callbackRouter(&stubOAuth{err: errors.ErrConflict}), http.MethodPost, "/mcp-servers/"+uuid.NewString()+"/oauth/start", "")
	require.Equal(t, http.StatusConflict, rec.Code)
}

func TestOAuthCallback_SuccessRedirectsToTheServerPage(t *testing.T) {
	id := uuid.New()
	oauth := &stubOAuth{callbackServer: id}
	rec := get(callbackRouter(oauth), controller.CallbackPath+"?code=c1&state=s1")
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/tools/mcp/"+id.String()+"?oauth=ok", rec.Header().Get("Location"))
	require.Equal(t, "c1", oauth.callback.Code)
	require.Equal(t, "s1", oauth.callback.State)
}

func TestOAuthCallback_FailureAfterAValidStateRedirectsWithTheCatalogCodeOnly(t *testing.T) {
	id := uuid.New()
	oauth := &stubOAuth{callbackServer: id, callbackErr: errors.ErrMCPOAuthFailed}
	rec := get(callbackRouter(oauth), controller.CallbackPath+"?error=access_denied&error_description=leak&state=s1")
	require.Equal(t, http.StatusFound, rec.Code)
	require.Equal(t, "/tools/mcp/"+id.String()+"?code=MCP_OAUTH_FAILED&oauth=error", rec.Header().Get("Location"))
	require.Equal(t, "access_denied", oauth.callback.ProviderError)
	require.NotContains(t, rec.Header().Get("Location"), "leak")
}

func TestOAuthCallback_InvalidStateIsA400WithNoRedirect(t *testing.T) {
	oauth := &stubOAuth{callbackErr: errors.ErrMCPOAuthFailed}
	rec := get(callbackRouter(oauth), controller.CallbackPath+"?code=c1&state=forged")
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "MCP_OAUTH_FAILED")
	require.Empty(t, rec.Header().Get("Location"))
}

func TestOAuthCallback_InternalFailureIsA500WithoutALeak(t *testing.T) {
	oauth := &stubOAuth{callbackServer: uuid.New(), callbackErr: errors.ErrInternalError}
	rec := get(callbackRouter(oauth), controller.CallbackPath+"?code=c1&state=s1")
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Empty(t, rec.Header().Get("Location"))
}
