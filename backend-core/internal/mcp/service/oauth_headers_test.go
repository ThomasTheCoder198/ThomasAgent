package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
)

type tokenSourceFake struct {
	token  string
	err    error
	purged []uuid.UUID
}

func (t *tokenSourceFake) AccessToken(context.Context, mcpmodel.Server) (string, error) {
	return t.token, t.err
}

func (t *tokenSourceFake) Purge(_ context.Context, _ pgx.Tx, id uuid.UUID) error {
	t.purged = append(t.purged, id)
	return nil
}

func newOAuthRegistry(t *testing.T, tokens *tokenSourceFake) (mcpservice.MCPServerService, mcpmodel.Server) {
	t.Helper()
	f := &fakes{servers: map[uuid.UUID]mcpmodel.Server{}, vault: map[uuid.UUID]string{}}
	svc := mcpservice.NewMCPServerService(f, f, f, fakeVault{f}, f, f, []string{privateHost}, mcpservice.WithOAuthTokens(tokens))
	in := input()
	in.AuthKind = mcpmodel.AuthOAuth
	server, err := svc.Create(orgContext(), in)
	require.NoError(t, err)
	return svc, server
}

func TestHeadersFor_OAuthServerSendsItsBearerToken(t *testing.T) {
	svc, server := newOAuthRegistry(t, &tokenSourceFake{token: "bearer-marker-1"})
	headers, err := svc.HeadersFor(orgContext(), server)
	require.NoError(t, err)
	require.Equal(t, "Bearer bearer-marker-1", headers.Get("Authorization"))
}

func TestHeadersFor_OAuthServerWithoutATokenNeedsAuthorization(t *testing.T) {
	svc, server := newOAuthRegistry(t, &tokenSourceFake{err: errors.ErrMCPAuthRequired})
	_, err := svc.HeadersFor(orgContext(), server)
	requireCode(t, err, errors.CodeMCPAuthRequired)
}

func TestDelete_PurgesTheServersOAuthRows(t *testing.T) {
	tokens := &tokenSourceFake{}
	svc, server := newOAuthRegistry(t, tokens)
	require.NoError(t, svc.Delete(orgContext(), server.ID))
	require.Equal(t, []uuid.UUID{server.ID}, tokens.purged, "soft delete keeps the row, so the OAuth secrets are purged explicitly")
}

func TestUpdate_ChangingTheURLOrAuthKindOfAnOAuthServerPurgesItsOAuthRows(t *testing.T) {
	tokens := &tokenSourceFake{token: "bearer-marker-2"}
	svc, server := newOAuthRegistry(t, tokens)
	renamed := "Renamed"
	_, err := svc.Update(orgContext(), server.ID, mcpmodel.ServerPatch{Name: &renamed})
	require.NoError(t, err)
	require.Empty(t, tokens.purged, "a rename keeps the connection")

	other := "https://other.example.com/mcp"
	_, err = svc.Update(orgContext(), server.ID, mcpmodel.ServerPatch{URL: &other})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{server.ID}, tokens.purged, "the old token was issued for the old resource")

	kind := mcpmodel.AuthNone
	_, err = svc.Update(orgContext(), server.ID, mcpmodel.ServerPatch{AuthKind: &kind})
	require.NoError(t, err)
	require.Len(t, tokens.purged, 2, "leaving OAuth drops its rows too")
}
