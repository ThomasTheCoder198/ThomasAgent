package controller_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/controller"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

const patchSecretValue = "oauth-client-secret-marker"

type stubOAuth struct {
	patch  mcpmodel.OAuthClientPatch
	called bool
	err    error
	// The authorization flow: what Start answers and what Callback received and answers.
	startURL       string
	callback       mcpmodel.OAuthCallback
	callbackServer uuid.UUID
	callbackErr    error
}

func (s *stubOAuth) Start(context.Context, uuid.UUID) (string, error) { return s.startURL, s.err }
func (s *stubOAuth) Callback(_ context.Context, cb mcpmodel.OAuthCallback) (uuid.UUID, error) {
	s.callback = cb
	return s.callbackServer, s.callbackErr
}
func (s *stubOAuth) AccessToken(context.Context, mcpmodel.Server) (string, error) { return "", nil }
func (s *stubOAuth) RenewAccessToken(context.Context, mcpmodel.Server) error      { return nil }
func (s *stubOAuth) Purge(context.Context, pgx.Tx, uuid.UUID) error               { return nil }

func (s *stubOAuth) Discover(context.Context, mcpmodel.Server) error { return nil }
func (s *stubOAuth) SetClient(_ context.Context, _ uuid.UUID, p mcpmodel.OAuthClientPatch) error {
	s.called, s.patch = true, p
	return s.err
}

func oauthRouter(svc *stubService, oauth *stubOAuth) http.Handler {
	c := controller.NewMCPServerController(svc, &stubSync{}, bodyLimit, pagination.Limits{Default: 10, Max: 20}, controller.WithOAuth(oauth))
	r := httpx.NewRouter(nil)
	r.PATCH("/mcp-servers/:serverId", c.HandleUpdateServer)
	return r
}

func oauthServer() mcpmodel.Server {
	server := sampleServer()
	server.AuthKind, server.HeaderName, server.SecretID, server.HasSecret = mcpmodel.AuthOAuth, "", nil, false
	server.OAuthClientID = "operator-client"
	return server
}

func TestPatch_OAuthFieldsGoToTheOAuthServiceAndTheSecretIsNeverEchoed(t *testing.T) {
	svc, oauth := &stubService{server: oauthServer()}, &stubOAuth{}
	body := `{"oauthClientId":"operator-client","oauthClientSecret":"` + patchSecretValue + `"}`
	rec := do(oauthRouter(svc, oauth), http.MethodPatch, "/mcp-servers/"+uuid.NewString(), body)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.True(t, oauth.called)
	require.Equal(t, "operator-client", *oauth.patch.ClientID)
	require.Equal(t, patchSecretValue, *oauth.patch.ClientSecret)
	require.True(t, svc.patched.Empty(), "no registry field was sent, so the registry's update is not called")
	require.NotContains(t, rec.Body.String(), patchSecretValue)
	require.Equal(t, "operator-client", dataOf(t, rec)["oauthClientId"], "the public client id is shown")
}

// Two services in two transactions would apply the server fields and then fail on the client (half-applied PATCH), so a
// request names one or the other and each reaches exactly one service.
func TestPatch_MixingServerAndOAuthFieldsIsRefusedBeforeAnyChange(t *testing.T) {
	svc, oauth := &stubService{server: oauthServer()}, &stubOAuth{}
	rec := do(oauthRouter(svc, oauth), http.MethodPatch, "/mcp-servers/"+uuid.NewString(), `{"name":"Renamed","oauthClientId":"c"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.True(t, svc.patched.Empty(), "the registry was not called")
	require.False(t, oauth.called, "the OAuth service was not called")
}

func TestPatch_OAuthServiceErrorsKeepTheirCode(t *testing.T) {
	svc, oauth := &stubService{server: oauthServer()}, &stubOAuth{err: errors.ErrConflict}
	rec := do(oauthRouter(svc, oauth), http.MethodPatch, "/mcp-servers/"+uuid.NewString(), `{"oauthClientId":"c"}`)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	require.False(t, strings.Contains(rec.Body.String(), "oauthClientSecret"))
}

func TestPatch_NonOAuthServerHidesTheClientID(t *testing.T) {
	svc := &stubService{server: sampleServer()}
	svc.server.OAuthClientID = "left-over"
	rec := do(oauthRouter(svc, &stubOAuth{}), http.MethodPatch, "/mcp-servers/"+uuid.NewString(), `{"name":"x"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	_, present := dataOf(t, rec)["oauthClientId"]
	require.False(t, present)
}
