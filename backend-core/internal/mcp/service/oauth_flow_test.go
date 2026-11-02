package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	flowStateTTL     = 10 * time.Minute
	flowAccessValue  = "access-marker-3301"
	flowRefreshValue = "refresh-marker-3302"
	flowCode         = "code-marker-3303"
)

type stateFake struct {
	states map[string]mcpmodel.OAuthState
	order  []string
}

func (s *stateFake) Insert(ctx context.Context, _ postgres.DBTX, st mcpmodel.OAuthState) error {
	st.TenantID = "org-a"
	s.states[st.State] = st
	s.order = append(s.order, st.State)
	return nil
}

func (s *stateFake) Consume(_ context.Context, _ postgres.DBTX, state string, userID uuid.UUID) (mcpmodel.OAuthState, bool, error) {
	st, ok := s.states[state]
	if !ok || st.UserID != userID {
		return mcpmodel.OAuthState{}, false, nil
	}
	delete(s.states, state)
	return st, true, nil
}

func (s *stateFake) DeleteExpired(_ context.Context, _ postgres.DBTX, now time.Time) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	for key, st := range s.states {
		if st.ExpiresAt.Before(now) {
			ids = append(ids, st.VerifierSecretID)
			delete(s.states, key)
		}
	}
	return ids, nil
}

func (s *stateFake) DeleteForServer(_ context.Context, _ postgres.DBTX, serverID uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	for key, st := range s.states {
		if st.ServerID == serverID {
			ids = append(ids, st.VerifierSecretID)
			delete(s.states, key)
		}
	}
	return ids, nil
}

type tokenFake struct {
	tokens map[uuid.UUID]mcpmodel.OAuthToken
}

func (t *tokenFake) Get(_ context.Context, _ postgres.DBTX, id uuid.UUID) (mcpmodel.OAuthToken, bool, error) {
	token, ok := t.tokens[id]
	return token, ok, nil
}

func (t *tokenFake) Upsert(_ context.Context, _ postgres.DBTX, id, access uuid.UUID, refresh *uuid.UUID, expires *time.Time, scope string) error {
	t.tokens[id] = mcpmodel.OAuthToken{ServerID: id, AccessSecretID: access, RefreshSecretID: refresh, ExpiresAt: expires, Scope: scope}
	return nil
}

func (t *tokenFake) Delete(_ context.Context, _ postgres.DBTX, id uuid.UUID) (mcpmodel.OAuthToken, bool, error) {
	token, ok := t.tokens[id]
	delete(t.tokens, id)
	return token, ok, nil
}

// exchangeFake records what the service sends to the token endpoint; it also builds the URL the way the real client does.
type exchangeFake struct {
	got     []mcpmodel.TokenExchange
	err     error
	set     mcpmodel.OAuthTokenSet
	authURL mcpmodel.AuthorizationRequest
}

func (e *exchangeFake) AuthorizationURL(req mcpmodel.AuthorizationRequest) string {
	e.authURL = req
	digest := sha256.Sum256([]byte(req.Verifier))
	q := url.Values{"state": {req.State}, "client_id": {req.ClientID}, "code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}}
	return req.AuthorizationEndpoint + "?" + q.Encode()
}

func (e *exchangeFake) Exchange(_ context.Context, req mcpmodel.TokenExchange) (mcpmodel.OAuthTokenSet, error) {
	e.got = append(e.got, req)
	return e.set, e.err
}

type flowRig struct {
	*oauthRig
	states *stateFake
	tokens *tokenFake
	ex     *exchangeFake
	user   authmodel.User
	now    time.Time
}

func newFlowRig(t *testing.T) *flowRig {
	t.Helper()
	f := &fakes{servers: map[uuid.UUID]mcpmodel.Server{}, vault: map[uuid.UUID]string{}}
	o := &oauthFakes{fakes: f, clients: map[uuid.UUID]mcpmodel.OAuthClient{}, meta: mcpmodel.OAuthMetadata{
		Issuer: issuerOne, AuthorizationEndpoint: issuerOne + "/authorize", TokenEndpoint: issuerOne + "/token",
		RegistrationEndpoint: issuerOne + "/register", Resource: "https://mcp.example.com/mcp"}}
	server := mcpmodel.Server{ID: uuid.New(), SourceID: uuid.New(), Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp",
		AuthKind: mcpmodel.AuthOAuth, Status: mcpmodel.StatusAuthRequired, LastErrorCode: "MCP_AUTH_REQUIRED"}
	f.servers[server.ID] = server
	o.clients[server.ID] = mcpmodel.OAuthClient{ServerID: server.ID, ClientID: "client-1", OAuthMetadata: mcpmodel.OAuthMetadata{
		Issuer: issuerOne, AuthorizationEndpoint: issuerOne + "/authorize", TokenEndpoint: issuerOne + "/token", Scopes: []string{"notes"}, Resource: server.URL}}
	r := &flowRig{oauthRig: &oauthRig{o: o, server: server}, states: &stateFake{states: map[string]mcpmodel.OAuthState{}},
		tokens: &tokenFake{tokens: map[uuid.UUID]mcpmodel.OAuthToken{}}, ex: &exchangeFake{}, user: authmodel.User{ID: uuid.New()},
		now: time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
	r.ex.set = mcpmodel.OAuthTokenSet{AccessToken: flowAccessValue, RefreshToken: flowRefreshValue, Scope: "notes"}
	r.svc = mcpservice.NewOAuthService(f, o, o, fakeVault{f}, f, f, oauthRedirect,
		mcpservice.WithAuthorizationFlow(mcpservice.OAuthFlow{States: r.states, Tokens: r.tokens, Exchanger: r.ex, StateTTL: flowStateTTL, Now: func() time.Time { return r.now }}))
	return r
}

func (r *flowRig) ctx() context.Context { return authmiddleware.WithUser(orgContext(), r.user) }

func (r *flowRig) start(t *testing.T) string {
	t.Helper()
	raw, err := r.svc.Start(r.ctx(), r.server.ID)
	require.NoError(t, err)
	parsed, err := url.Parse(raw)
	require.NoError(t, err)
	return parsed.Query().Get("state")
}

func TestOAuthStart_StoresAStateAndTheVerifierInTheVault(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	stored, ok := r.states.states[state]
	require.True(t, ok)
	require.Equal(t, r.user.ID, stored.UserID)
	require.Equal(t, r.server.ID, stored.ServerID)
	require.Equal(t, r.now.Add(flowStateTTL), stored.ExpiresAt)
	require.GreaterOrEqual(t, len(state), 43, "32 random bytes, base64url")

	verifier := r.o.vault[stored.VerifierSecretID]
	require.NotEmpty(t, verifier)
	require.Equal(t, verifier, r.ex.authURL.Verifier, "the URL's PKCE challenge comes from the vaulted verifier")
	require.Equal(t, "client-1", r.ex.authURL.ClientID)
	require.Equal(t, oauthRedirect, r.ex.authURL.RedirectURL)
	require.Equal(t, []string{"notes"}, r.ex.authURL.Scopes)
	require.Equal(t, r.server.URL, r.ex.authURL.Resource, "RFC 8707 resource is the MCP server URL")
	require.NotEqual(t, r.start(t), state, "every start gets its own state")
}

func TestOAuthStart_Refusals(t *testing.T) {
	r := newFlowRig(t)
	_, err := r.svc.Start(orgContext(), r.server.ID)
	requireCode(t, err, errors.CodeUnauthenticated)

	client := r.o.clients[r.server.ID]
	client.ClientID = ""
	r.o.clients[r.server.ID] = client
	_, err = r.svc.Start(r.ctx(), r.server.ID)
	requireCode(t, err, errors.CodeConflict)

	delete(r.o.clients, r.server.ID)
	_, err = r.svc.Start(r.ctx(), r.server.ID)
	requireCode(t, err, errors.CodeConflict)

	server := r.o.servers[r.server.ID]
	server.AuthKind = mcpmodel.AuthNone
	r.o.servers[r.server.ID] = server
	_, err = r.svc.Start(r.ctx(), r.server.ID)
	require.Error(t, err)
	require.Empty(t, r.states.states, "a refused start leaves no state behind")
}

func TestOAuthStart_WithoutARedirectURLIsRefused(t *testing.T) {
	r := newFlowRig(t)
	svc := mcpservice.NewOAuthService(r.o.fakes, r.o, r.o, fakeVault{r.o.fakes}, r.o.fakes, r.o.fakes, "",
		mcpservice.WithAuthorizationFlow(mcpservice.OAuthFlow{States: r.states, Tokens: r.tokens, Exchanger: r.ex, StateTTL: flowStateTTL, Now: time.Now}))
	_, err := svc.Start(r.ctx(), r.server.ID)
	requireCode(t, err, errors.CodeMCPOAuthFailed)
}

func TestOAuthStart_PurgesExpiredStatesAndTheirVerifiers(t *testing.T) {
	r := newFlowRig(t)
	old := r.start(t)
	oldVerifier := r.states.states[old].VerifierSecretID
	r.now = r.now.Add(flowStateTTL + time.Second)
	r.start(t)
	_, stillThere := r.states.states[old]
	require.False(t, stillThere)
	require.NotContains(t, r.o.vault, oldVerifier, "the expired state's verifier left the vault")
}

func TestOAuthCallback_ExchangesOnceAndStoresTheTokensInTheVault(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	verifier := r.o.vault[r.states.states[state].VerifierSecretID]

	serverID, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: state, Code: flowCode})
	require.NoError(t, err)
	require.Equal(t, r.server.ID, serverID)

	require.Len(t, r.ex.got, 1)
	require.Equal(t, mcpmodel.TokenExchange{TokenEndpoint: issuerOne + "/token", ClientID: "client-1", RedirectURL: oauthRedirect,
		Code: flowCode, Verifier: verifier, Resource: r.server.URL}, r.ex.got[0])

	token := r.tokens.tokens[r.server.ID]
	require.Equal(t, flowAccessValue, r.o.vault[token.AccessSecretID])
	require.NotNil(t, token.RefreshSecretID)
	require.Equal(t, flowRefreshValue, r.o.vault[*token.RefreshSecretID])
	require.Equal(t, "notes", token.Scope)
	stored := r.o.servers[r.server.ID]
	require.Equal(t, mcpmodel.StatusUnknown, stored.Status, "the next test or sync decides the health")
	require.Empty(t, stored.LastErrorCode)
	require.Empty(t, r.states.states)

	for _, event := range r.o.audits {
		require.NotContains(t, event.Metadata, "token")
		require.NotContains(t, event.Metadata, "code")
	}
	require.Contains(t, r.actions(), "mcp.server.oauth.connected")
	for id, plain := range r.o.vault {
		require.NotEqual(t, verifier, plain, "the verifier is gone from the vault after the exchange: %s", id)
	}
}

func TestOAuthCallback_StateIsSingleUse(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	_, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: state, Code: flowCode})
	require.NoError(t, err)
	serverID, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: state, Code: flowCode})
	requireCode(t, err, errors.CodeMCPOAuthFailed)
	require.Equal(t, uuid.Nil, serverID, "an unknown state names no server to redirect to")
	require.Len(t, r.ex.got, 1)
}

func TestOAuthCallback_ExpiredStateIsRefusedAndConsumed(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	r.now = r.now.Add(flowStateTTL + time.Second)
	serverID, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: state, Code: flowCode})
	requireCode(t, err, errors.CodeMCPOAuthFailed)
	require.Equal(t, uuid.Nil, serverID)
	require.Empty(t, r.ex.got)
	require.Empty(t, r.states.states)
	require.Empty(t, r.tokens.tokens)
}

func TestOAuthCallback_AnotherUserCannotUseTheState(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	other := authmiddleware.WithUser(orgContext(), authmodel.User{ID: uuid.New()})
	serverID, err := r.svc.Callback(other, mcpmodel.OAuthCallback{State: state, Code: flowCode})
	requireCode(t, err, errors.CodeMCPOAuthFailed)
	require.Equal(t, uuid.Nil, serverID)
	require.Empty(t, r.ex.got)
	require.Contains(t, r.states.states, state, "the legitimate user's pending authorization survives the attempt")
}

func TestOAuthCallback_WithoutASessionUserIsUnauthenticated(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	_, err := r.svc.Callback(orgContext(), mcpmodel.OAuthCallback{State: state, Code: flowCode})
	requireCode(t, err, errors.CodeUnauthenticated)
	require.Contains(t, r.states.states, state)
}

func TestOAuthCallback_ExchangeFailureKeepsTheServerAndStoresNoToken(t *testing.T) {
	r := newFlowRig(t)
	r.ex.err = errors.ErrMCPOAuthFailed
	state := r.start(t)
	serverID, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: state, Code: flowCode})
	requireCode(t, err, errors.CodeMCPOAuthFailed)
	require.Equal(t, r.server.ID, serverID, "a valid state names the server so the UI can say it failed")
	require.Empty(t, r.tokens.tokens)
	require.Empty(t, r.states.states, "the failed attempt cannot be retried with the same state")
	require.Equal(t, mcpmodel.StatusAuthRequired, r.o.servers[r.server.ID].Status)
}

func TestOAuthCallback_ProviderErrorIsAFailureWithoutAnExchange(t *testing.T) {
	r := newFlowRig(t)
	state := r.start(t)
	serverID, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: state, ProviderError: "access_denied"})
	requireCode(t, err, errors.CodeMCPOAuthFailed)
	require.Equal(t, r.server.ID, serverID)
	require.Empty(t, r.ex.got)
	require.Empty(t, r.states.states)
}

func TestOAuthCallback_ReconnectReplacesTheOldTokenSecrets(t *testing.T) {
	r := newFlowRig(t)
	_, err := r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: r.start(t), Code: flowCode})
	require.NoError(t, err)
	first := r.tokens.tokens[r.server.ID]

	r.ex.set = mcpmodel.OAuthTokenSet{AccessToken: "access-second-1"}
	_, err = r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: r.start(t), Code: flowCode})
	require.NoError(t, err)
	second := r.tokens.tokens[r.server.ID]
	require.NotEqual(t, first.AccessSecretID, second.AccessSecretID)
	require.Nil(t, second.RefreshSecretID)
	require.NotContains(t, r.o.vault, first.AccessSecretID)
	require.NotContains(t, r.o.vault, *first.RefreshSecretID, "a reconnect leaves no stale refresh token in the vault")
}

func TestOAuthAccessToken(t *testing.T) {
	r := newFlowRig(t)
	_, err := r.svc.AccessToken(r.ctx(), r.server)
	requireCode(t, err, errors.CodeMCPAuthRequired)

	_, err = r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: r.start(t), Code: flowCode})
	require.NoError(t, err)
	value, err := r.svc.AccessToken(r.ctx(), r.server)
	require.NoError(t, err)
	require.Equal(t, flowAccessValue, value)
}

func TestOAuthPurge_RemovesTokensClientAndStatesWithTheirSecrets(t *testing.T) {
	r := newFlowRig(t)
	secretID, err := fakeVault{r.o.fakes}.Put(r.ctx(), nil, clientSecret)
	require.NoError(t, err)
	client := r.o.clients[r.server.ID]
	client.ClientSecretID = &secretID
	r.o.clients[r.server.ID] = client
	_, err = r.svc.Callback(r.ctx(), mcpmodel.OAuthCallback{State: r.start(t), Code: flowCode})
	require.NoError(t, err)
	pendingState := r.start(t)

	require.NoError(t, r.svc.Purge(r.ctx(), nil, r.server.ID))
	require.Empty(t, r.tokens.tokens)
	require.Empty(t, r.o.clients)
	require.NotContains(t, r.states.states, pendingState)
	require.Empty(t, r.o.vault, "every OAuth secret of the server left the vault")
}
