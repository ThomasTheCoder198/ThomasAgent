package service_test

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	oauthRedirect = "https://core.example/api/v1/mcp/oauth/callback"
	issuerOne     = "https://as.example"
	clientSecret  = "client-secret-marker-77"
)

// oauthFakes is the OAuthRepo and the discovery client in memory, on top of the registry fakes.
type oauthFakes struct {
	*fakes
	clients     map[uuid.UUID]mcpmodel.OAuthClient
	meta        mcpmodel.OAuthMetadata
	discoverErr error
	registerErr error
	discovered  int
	registered  int
}

func (o *oauthFakes) Get(_ context.Context, _ postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error) {
	client, ok := o.clients[serverID]
	return client, ok, nil
}

func (o *oauthFakes) UpsertMetadata(_ context.Context, _ postgres.DBTX, serverID uuid.UUID, meta mcpmodel.OAuthMetadata) (mcpmodel.OAuthClient, error) {
	client := o.clients[serverID]
	client.ServerID = serverID
	if client.Issuer != meta.Issuer { // what the SQL does: another issuer never keeps the old registration
		client.ClientID, client.ClientSecretID = "", nil
	}
	client.OAuthMetadata = meta
	o.clients[serverID] = client
	return client, nil
}

func (o *oauthFakes) SetClientID(_ context.Context, _ postgres.DBTX, serverID uuid.UUID, clientID string) (bool, error) {
	client := o.clients[serverID]
	if client.ClientID != "" {
		return false, nil
	}
	client.ClientID = clientID
	o.clients[serverID] = client
	return true, nil
}

func (o *oauthFakes) SetCredentials(_ context.Context, _ postgres.DBTX, serverID uuid.UUID, clientID string, secretID *uuid.UUID) error {
	client := o.clients[serverID]
	client.ClientID, client.ClientSecretID = clientID, secretID
	o.clients[serverID] = client
	return nil
}

func (o *oauthFakes) Delete(_ context.Context, _ postgres.DBTX, serverID uuid.UUID) (mcpmodel.OAuthClient, bool, error) {
	client, ok := o.clients[serverID]
	delete(o.clients, serverID)
	return client, ok, nil
}

func (o *oauthFakes) Discover(context.Context, mcpmodel.Server) (mcpmodel.OAuthMetadata, error) {
	o.discovered++
	return o.meta, o.discoverErr
}

func (o *oauthFakes) Register(context.Context, mcpmodel.OAuthMetadata, string) (string, error) {
	o.registered++
	if o.registerErr != nil {
		return "", o.registerErr
	}
	return fmt.Sprintf("client-%d", o.registered), nil
}

type oauthRig struct {
	svc    mcpservice.OAuthService
	o      *oauthFakes
	server mcpmodel.Server
}

func newOAuthRig(t *testing.T, redirect string) *oauthRig {
	t.Helper()
	f := &fakes{servers: map[uuid.UUID]mcpmodel.Server{}, vault: map[uuid.UUID]string{}}
	o := &oauthFakes{fakes: f, clients: map[uuid.UUID]mcpmodel.OAuthClient{}, meta: mcpmodel.OAuthMetadata{
		Issuer: issuerOne, AuthorizationEndpoint: issuerOne + "/authorize", TokenEndpoint: issuerOne + "/token",
		RegistrationEndpoint: issuerOne + "/register", Resource: "https://mcp.example.com/mcp"}}
	server := mcpmodel.Server{ID: uuid.New(), SourceID: uuid.New(), Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp",
		Transport: mcpx.TransportStreamableHTTP, AuthKind: mcpmodel.AuthOAuth, Status: mcpmodel.StatusUnknown}
	f.servers[server.ID] = server
	svc := mcpservice.NewOAuthService(f, o, o, fakeVault{f}, f, f, redirect)
	return &oauthRig{svc: svc, o: o, server: server}
}

func TestOAuthDiscover_StoresMetadataAndRegistersOnce(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	require.NoError(t, r.svc.Discover(orgContext(), r.server))
	stored := r.o.clients[r.server.ID]
	require.Equal(t, issuerOne, stored.Issuer)
	require.Equal(t, "client-1", stored.ClientID, "dynamic registration filled the client id")
	require.Equal(t, 1, r.o.registered)

	// The refresh job probes an unauthorized server every interval: it must not register again each time.
	require.NoError(t, r.svc.Discover(orgContext(), r.server))
	require.Equal(t, 1, r.o.registered)
	require.Equal(t, 2, r.o.discovered, "metadata is fetched again, so a moved authorization server is noticed")
	require.Contains(t, r.actions(), "mcp.server.oauth.registered")
}

func (r *oauthRig) actions() []string {
	out := []string{}
	for _, e := range r.o.audits {
		out = append(out, e.Action)
	}
	return out
}

func TestOAuthDiscover_WithoutRegistrationEndpointTheOperatorMustEnterAClientID(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	r.o.meta.RegistrationEndpoint = ""
	require.NoError(t, r.svc.Discover(orgContext(), r.server))
	require.True(t, r.o.clients[r.server.ID].NeedsClient())
	require.Zero(t, r.o.registered)
}

func TestOAuthDiscover_FailureStoresNothing(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	r.o.discoverErr = errors.ErrMCPOAuthFailed
	requireCode(t, r.svc.Discover(orgContext(), r.server), errors.CodeMCPOAuthFailed)
	require.Empty(t, r.o.clients)
}

func TestOAuthDiscover_RegistrationFailureKeepsTheMetadata(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	r.o.registerErr = errors.ErrMCPOAuthFailed
	requireCode(t, r.svc.Discover(orgContext(), r.server), errors.CodeMCPOAuthFailed)
	require.True(t, r.o.clients[r.server.ID].NeedsClient(), "the operator can still enter a client id")
}

func TestOAuthDiscover_NoRedirectURLMeansNoRegistration(t *testing.T) {
	r := newOAuthRig(t, "")
	requireCode(t, r.svc.Discover(orgContext(), r.server), errors.CodeMCPOAuthFailed)
	require.Zero(t, r.o.registered, "core cannot name a redirect URI it does not have")
}

func TestOAuthDiscover_AnotherIssuerDropsTheOldRegistrationAndItsSecret(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	secret := uuid.New()
	r.o.vault[secret] = clientSecret
	r.o.clients[r.server.ID] = mcpmodel.OAuthClient{ServerID: r.server.ID, ClientID: "old", ClientSecretID: &secret,
		OAuthMetadata: mcpmodel.OAuthMetadata{Issuer: "https://old.example"}}
	require.NoError(t, r.svc.Discover(orgContext(), r.server))
	require.Equal(t, "client-1", r.o.clients[r.server.ID].ClientID)
	require.Nil(t, r.o.clients[r.server.ID].ClientSecretID)
	require.Equal(t, []uuid.UUID{secret}, r.o.deletedSecret)
}

func discovered(r *oauthRig) {
	r.o.clients[r.server.ID] = mcpmodel.OAuthClient{ServerID: r.server.ID, OAuthMetadata: r.o.meta}
}

func TestOAuthSetClient_StoresTheIDAndTheSecretInTheVault(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	discovered(r)
	id, secret := "operator-client", clientSecret
	require.NoError(t, r.svc.SetClient(orgContext(), r.server.ID, mcpmodel.OAuthClientPatch{ClientID: &id, ClientSecret: &secret}))
	stored := r.o.clients[r.server.ID]
	require.Equal(t, id, stored.ClientID)
	require.NotNil(t, stored.ClientSecretID)
	require.Equal(t, clientSecret, r.o.vault[*stored.ClientSecretID])
	require.Equal(t, mcpmodel.StatusUnknown, r.o.servers[r.server.ID].Status)
	require.Equal(t, "mcp.server.oauth.client.set", r.o.audits[len(r.o.audits)-1].Action)
	require.NotContains(t, fmt.Sprintf("%+v", r.o.audits), clientSecret, "the audit row never carries the secret")
}

func TestOAuthSetClient_ReplacingTheClientIDWithoutASecretDropsTheOldSecret(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	discovered(r)
	first, firstSecret := "one", "s1"
	require.NoError(t, r.svc.SetClient(orgContext(), r.server.ID, mcpmodel.OAuthClientPatch{ClientID: &first, ClientSecret: &firstSecret}))
	oldSecret := *r.o.clients[r.server.ID].ClientSecretID
	second := "two"
	require.NoError(t, r.svc.SetClient(orgContext(), r.server.ID, mcpmodel.OAuthClientPatch{ClientID: &second}))
	require.Nil(t, r.o.clients[r.server.ID].ClientSecretID, "a secret belongs to the client id it was issued for")
	require.Contains(t, r.o.deletedSecret, oldSecret)
}

func TestOAuthSetClient_ASecretAloneKeepsTheClientID(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	discovered(r)
	id := "kept"
	require.NoError(t, r.svc.SetClient(orgContext(), r.server.ID, mcpmodel.OAuthClientPatch{ClientID: &id}))
	secret := clientSecret
	require.NoError(t, r.svc.SetClient(orgContext(), r.server.ID, mcpmodel.OAuthClientPatch{ClientSecret: &secret}))
	require.Equal(t, id, r.o.clients[r.server.ID].ClientID)
	require.NotNil(t, r.o.clients[r.server.ID].ClientSecretID)
}

func TestOAuthSetClient_Refusals(t *testing.T) {
	r := newOAuthRig(t, oauthRedirect)
	id := "x"
	patch := mcpmodel.OAuthClientPatch{ClientID: &id}

	// Nothing discovered yet: the metadata columns are mandatory, so the operator must test the server first.
	requireCode(t, r.svc.SetClient(orgContext(), r.server.ID, patch), errors.CodeConflict)
	discovered(r)

	requireCode(t, r.svc.SetClient(orgContext(), uuid.New(), patch), errors.CodeMCPServerNotFound)
	for name, bad := range map[string]mcpmodel.OAuthClientPatch{
		"empty id":      {ClientID: ptr("")},
		"oversized id":  {ClientID: ptr(strings.Repeat("a", mcpmodel.OAuthClientIDMaxBytes+1))},
		"control id":    {ClientID: ptr("a\r\nb")},
		"empty secret":  {ClientSecret: ptr("")},
		"newline value": {ClientSecret: ptr("a\nb")},
		"empty patch":   {},
	} {
		t.Run(name, func(t *testing.T) {
			requireCode(t, r.svc.SetClient(orgContext(), r.server.ID, bad), errors.CodeValidationFailed)
		})
	}
	require.Empty(t, r.o.vault, "a refused value is never stored")

	other := newOAuthRig(t, oauthRedirect)
	discovered(other)
	server := other.o.servers[other.server.ID]
	server.AuthKind = mcpmodel.AuthHeader
	other.o.servers[server.ID] = server
	requireCode(t, other.svc.SetClient(orgContext(), server.ID, patch), errors.CodeValidationFailed)
}

func ptr(s string) *string { return &s }

// The sync hook: only an OAuth server that answers "authorization required" triggers discovery.
type fakeDiscoverer struct {
	calls int
	err   error
}

func (d *fakeDiscoverer) Discover(context.Context, mcpmodel.Server) error { d.calls++; return d.err }

func newOAuthSyncRig(t *testing.T, kind mcpmodel.AuthKind) (*syncRig, *fakeDiscoverer) {
	t.Helper()
	f := &fakes{servers: map[uuid.UUID]mcpmodel.Server{}, vault: map[uuid.UUID]string{}}
	tools := &fakeTools{rows: map[string]appmodel.ExternalToolRow{}}
	lister := &fakeLister{err: errors.ErrMCPAuthRequired}
	discoverer := &fakeDiscoverer{}
	server := mcpmodel.Server{ID: uuid.New(), SourceID: uuid.New(), Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp",
		Transport: mcpx.TransportStreamableHTTP, AuthKind: kind, Status: mcpmodel.StatusUnknown}
	if kind == mcpmodel.AuthHeader {
		server.HeaderName = "X-Api-Key"
	}
	f.servers[server.ID] = server
	svc := mcpservice.NewMCPSyncService(f, tools, lister, f, f, func() time.Time { return syncNow }, mcpservice.WithOAuthDiscovery(discoverer))
	return &syncRig{svc: svc, f: f, tools: tools, lister: lister, server: server}, discoverer
}

func TestTest_OAuthServerThatNeedsAuthIsDiscoveredAndStaysAuthRequired(t *testing.T) {
	r, discoverer := newOAuthSyncRig(t, mcpmodel.AuthOAuth)
	result, err := r.svc.Test(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Equal(t, 1, discoverer.calls)
	require.Equal(t, mcpmodel.TestResult{ErrorCode: string(errors.CodeMCPAuthRequired)}, result)
	require.Equal(t, mcpmodel.StatusAuthRequired, r.f.servers[r.server.ID].Status)
}

func TestTest_DiscoveryFailureIsTheAnswer(t *testing.T) {
	r, discoverer := newOAuthSyncRig(t, mcpmodel.AuthOAuth)
	discoverer.err = errors.ErrMCPOAuthFailed
	result, err := r.svc.Test(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Equal(t, string(errors.CodeMCPOAuthFailed), result.ErrorCode)
	require.Equal(t, string(errors.CodeMCPOAuthFailed), r.f.servers[r.server.ID].LastErrorCode)
}

func TestRefresh_OAuthServerThatNeedsAuthIsDiscoveredAndReturnsAuthRequired(t *testing.T) {
	r, discoverer := newOAuthSyncRig(t, mcpmodel.AuthOAuth)
	_, err := r.svc.Refresh(orgContext(), r.server.ID)
	require.True(t, stderrors.Is(err, errors.ErrMCPAuthRequired), "got %v", err)
	require.Equal(t, 1, discoverer.calls)
	require.Equal(t, mcpmodel.StatusAuthRequired, r.f.servers[r.server.ID].Status)

	discoverer.err = errors.ErrMCPOAuthFailed
	_, err = r.svc.Refresh(orgContext(), r.server.ID)
	require.True(t, stderrors.Is(err, errors.ErrMCPOAuthFailed), "got %v", err)
}

func TestSync_OtherAuthKindsNeverTriggerDiscovery(t *testing.T) {
	for _, kind := range []mcpmodel.AuthKind{mcpmodel.AuthNone, mcpmodel.AuthHeader} {
		r, discoverer := newOAuthSyncRig(t, kind)
		_, err := r.svc.Test(orgContext(), r.server.ID)
		require.NoError(t, err)
		require.Zero(t, discoverer.calls, kind)
	}
	// An unreachable OAuth server is not an authorization problem either.
	r, discoverer := newOAuthSyncRig(t, mcpmodel.AuthOAuth)
	r.lister.err = errors.ErrMCPUnavailable
	_, err := r.svc.Test(orgContext(), r.server.ID)
	require.NoError(t, err)
	require.Zero(t, discoverer.calls)
}
