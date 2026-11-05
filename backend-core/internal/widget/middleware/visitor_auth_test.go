package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/visitorctx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/model"
)

type fakeAuth struct {
	claims   model.VisitorClaims
	err      error
	key, tok string
	calls    int
}

func (f *fakeAuth) Authenticate(_ context.Context, key, token string) (model.VisitorClaims, error) {
	f.calls++
	f.key, f.tok = key, token
	return f.claims, f.err
}

func authRouter(a VisitorAuthenticator, seen *model.VisitorClaims, org *string) *gin.Engine {
	router := httpx.NewRouter(nil)
	router.GET("/public/v1/widgets/:key/visitor", VisitorAuth(a), func(c *gin.Context) {
		*seen, _ = ClaimsFromContext(c.Request.Context())
		*org, _ = tenant.ID(c.Request.Context())
		c.Status(http.StatusNoContent)
	})
	return router
}

func get(router http.Handler, header string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/public/v1/widgets/wk_x/visitor", nil)
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestVisitorAuth_PutsTenantAndClaimsInTheContext(t *testing.T) {
	claims := model.VisitorClaims{TenantID: "org-a", WidgetID: uuid.New(), AgentID: uuid.New(), VisitorID: "vis_x", ParentOrigin: "http://h"}
	auth := &fakeAuth{claims: claims}
	var seen model.VisitorClaims
	var org string
	rec := get(authRouter(auth, &seen, &org), "Bearer tok.en.value")
	require.Equal(t, http.StatusNoContent, rec.Code)
	require.Equal(t, claims, seen)
	require.Equal(t, "org-a", org, "the tenant comes from the verified claim")
	require.Equal(t, "wk_x", auth.key)
	require.Equal(t, "tok.en.value", auth.tok)
}

func TestVisitorAuth_EveryFailureIsTheSameCode(t *testing.T) {
	for name, header := range map[string]string{"missing": "", "basic": "Basic abc", "empty bearer": "Bearer ", "no space": "Bearertoken", "two tokens": "Bearer a b"} {
		t.Run(name, func(t *testing.T) {
			auth := &fakeAuth{}
			var seen model.VisitorClaims
			var org string
			rec := get(authRouter(auth, &seen, &org), header)
			require.Equal(t, http.StatusUnauthorized, rec.Code)
			require.Contains(t, rec.Body.String(), `"VISITOR_TOKEN_INVALID"`)
			require.Zero(t, auth.calls, "a malformed header never reaches the service")
		})
	}
	var seen model.VisitorClaims
	var org string
	rec := get(authRouter(&fakeAuth{err: errors.ErrVisitorTokenInvalid}, &seen, &org), "Bearer a.b.c")
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Empty(t, org)
}

func TestVisitorAuth_AnInfrastructureFailureIsNotA401(t *testing.T) {
	var seen model.VisitorClaims
	var org string
	rec := get(authRouter(&fakeAuth{err: errors.ErrInternalError}, &seen, &org), "Bearer a.b.c")
	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestVisitorAuth_PutsTheVisitorOwnerInTheContext(t *testing.T) {
	claims := model.VisitorClaims{TenantID: "org-a", WidgetID: uuid.New(), AgentID: uuid.New(), VisitorID: "vis_x"}
	router := httpx.NewRouter(nil)
	var seen visitorctx.Visitor
	router.GET("/public/v1/widgets/:key/visitor", VisitorAuth(&fakeAuth{claims: claims}), func(c *gin.Context) {
		seen, _ = visitorctx.From(c.Request.Context())
		c.Status(http.StatusNoContent)
	})
	require.Equal(t, http.StatusNoContent, get(router, "Bearer tok.en.value").Code)
	require.Equal(t, visitorctx.Visitor{ID: "vis_x", WidgetID: claims.WidgetID}, seen)
}
