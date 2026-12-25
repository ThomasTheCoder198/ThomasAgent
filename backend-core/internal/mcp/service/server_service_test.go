package service_test

import (
	"context"
	stderrors "errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	mcpservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const privateHost = "sample-mcp:8200"

// fakes implement the service's ports in memory; the SQL path is the integration test's.
type fakes struct {
	servers       map[uuid.UUID]mcpmodel.Server
	order         []uuid.UUID
	sources       []string
	removedSource []uuid.UUID
	deletedSecret []uuid.UUID
	vault         map[uuid.UUID]string
	audits        []audit.Event
	failAudit     bool
}

func (f *fakes) List(context.Context, postgres.DBTX, *pagination.Position, int) ([]mcpmodel.Server, error) {
	out := []mcpmodel.Server{}
	for _, id := range f.order {
		if s, ok := f.servers[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakes) Get(_ context.Context, _ postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error) {
	if s, ok := f.servers[id]; ok {
		return s, nil
	}
	return mcpmodel.Server{}, errors.ErrMCPServerNotFound
}

func (f *fakes) GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error) {
	return f.Get(ctx, db, id)
}

func (f *fakes) Insert(_ context.Context, _ postgres.DBTX, s mcpmodel.Server) (mcpmodel.Server, error) {
	for _, existing := range f.servers {
		if existing.Slug == s.Slug {
			return mcpmodel.Server{}, errors.ErrMCPServerSlugTaken
		}
	}
	s.ID = uuid.New()
	s.Status = mcpmodel.StatusUnknown
	f.servers[s.ID] = s
	f.order = append(f.order, s.ID)
	return s, nil
}

func (f *fakes) Update(_ context.Context, _ postgres.DBTX, s mcpmodel.Server) error {
	f.servers[s.ID] = s
	return nil
}

func (f *fakes) UpdateStatus(_ context.Context, _ postgres.DBTX, id uuid.UUID, u mcpmodel.StatusUpdate) error {
	s, ok := f.servers[id]
	if !ok {
		return errors.ErrMCPServerNotFound
	}
	s.Status, s.LastErrorCode, s.LastCheckedAt = u.Status, u.LastErrorCode, &u.CheckedAt
	f.servers[id] = s
	return nil
}

func (f *fakes) SoftDelete(_ context.Context, _ postgres.DBTX, id uuid.UUID) error {
	delete(f.servers, id)
	return nil
}

func (f *fakes) InsertSource(_ context.Context, _ postgres.DBTX, kind appmodel.SourceKind) (uuid.UUID, error) {
	f.sources = append(f.sources, string(kind))
	return uuid.New(), nil
}

func (f *fakes) DeleteForSource(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) error {
	f.removedSource = append(f.removedSource, sourceID)
	return nil
}

func (f *fakes) DeleteSecret(_ context.Context, _ postgres.DBTX, id uuid.UUID) error {
	f.deletedSecret = append(f.deletedSecret, id)
	return nil
}

func (f *fakes) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	if f.failAudit {
		return stderrors.New("audit store down")
	}
	f.audits = append(f.audits, e)
	return nil
}

func (f *fakes) WithTransaction(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }

func newService(t *testing.T) (mcpservice.MCPServerService, *fakes) {
	t.Helper()
	f := &fakes{servers: map[uuid.UUID]mcpmodel.Server{}, vault: map[uuid.UUID]string{}}
	return mcpservice.NewMCPServerService(f, f, f, fakeVault{f}, f, f, []string{privateHost}), f
}

// fakeVault is the in-memory SecretStore: Put and Get hold plaintext, Delete records the id.
type fakeVault struct{ f *fakes }

func (v fakeVault) Put(_ context.Context, _ postgres.DBTX, plaintext string) (uuid.UUID, error) {
	id := uuid.New()
	v.f.vault[id] = plaintext
	return id, nil
}

func (v fakeVault) Get(_ context.Context, _ postgres.DBTX, id uuid.UUID) (string, error) {
	plain, ok := v.f.vault[id]
	if !ok {
		return "", errors.ErrVaultSecretNotFound
	}
	return plain, nil
}

func (v fakeVault) Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error {
	delete(v.f.vault, id)
	return v.f.DeleteSecret(ctx, db, id)
}

func orgContext() context.Context { return tenant.WithID(context.Background(), "org-a") }

func input() mcpmodel.ServerInput {
	return mcpmodel.ServerInput{Slug: "notes", Name: "Notes", URL: "https://mcp.example.com/mcp", Transport: mcpx.TransportStreamableHTTP, AuthKind: mcpmodel.AuthNone}
}

func requireCode(t *testing.T, err error, code errors.Code) {
	t.Helper()
	require.Equal(t, code, errors.CodeOf(err))
}

func TestCreate_StoresSourceServerAndAudit(t *testing.T) {
	svc, f := newService(t)
	server, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	require.Equal(t, mcpmodel.StatusUnknown, server.Status)
	require.Equal(t, []string{"mcp"}, f.sources, "one tool_sources row of kind mcp")
	require.Len(t, f.audits, 1)
	require.Equal(t, "mcp.server.created", f.audits[0].Action)
	require.Equal(t, server.ID.String(), f.audits[0].TargetID)
	require.NotContains(t, f.audits[0].Metadata, "url", "audit never carries the URL")
}

func TestCreate_ValidatesBeforeWriting(t *testing.T) {
	svc, f := newService(t)
	for name, mutate := range map[string]func(*mcpmodel.ServerInput){
		"bad slug":            func(i *mcpmodel.ServerInput) { i.Slug = "Bad" },
		"relative url":        func(i *mcpmodel.ServerInput) { i.URL = "mcp/path" },
		"header without name": func(i *mcpmodel.ServerInput) { i.AuthKind = mcpmodel.AuthHeader },
		"denied header":       func(i *mcpmodel.ServerInput) { i.AuthKind, i.HeaderName = mcpmodel.AuthHeader, "Cookie" },
	} {
		in := input()
		mutate(&in)
		_, err := svc.Create(orgContext(), in)
		requireCode(t, err, errors.CodeValidationFailed)
		require.Empty(t, f.sources, name)
	}
}

func TestCreate_RefusesUnsafeDestinations(t *testing.T) {
	svc, f := newService(t)
	for _, raw := range []string{
		"http://mcp.example.com/mcp",        // plain http, not allowlisted
		"https://169.254.169.254/latest",    // link-local metadata
		"https://127.0.0.1/mcp",             // loopback literal
		"http://sample-mcp:9999/mcp",        // allowlist is exact host:port
		"https://user:pw@mcp.example.com/m", // credentials in the URL
		"https://mcp.example.com/m?x=1",     // query
	} {
		in := input()
		in.URL = raw
		_, err := svc.Create(orgContext(), in)
		requireCode(t, err, errors.CodeMCPDestinationRejected)
		require.Empty(t, f.sources, raw)
	}
	in := input()
	in.URL = "http://" + privateHost + "/mcp"
	_, err := svc.Create(orgContext(), in)
	require.NoError(t, err, "an allowlisted host:port may use http")
}

func TestCreate_SlugTaken(t *testing.T) {
	svc, _ := newService(t)
	_, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	_, err = svc.Create(orgContext(), input())
	requireCode(t, err, errors.CodeMCPServerSlugTaken)
}

func TestCreate_AuditFailureFailsTheStep(t *testing.T) {
	svc, f := newService(t)
	f.failAudit = true
	_, err := svc.Create(orgContext(), input())
	require.Error(t, err)
}

func TestUpdate_RenameKeepsStatusAndAudits(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	stored := f.servers[created.ID]
	stored.Status = mcpmodel.StatusOK
	f.servers[created.ID] = stored

	name := "Renamed"
	updated, err := svc.Update(orgContext(), created.ID, mcpmodel.ServerPatch{Name: &name})
	require.NoError(t, err)
	require.Equal(t, "Renamed", updated.Name)
	require.Equal(t, mcpmodel.StatusOK, updated.Status)
	require.Equal(t, "mcp.server.updated", f.audits[len(f.audits)-1].Action)
}

func TestUpdate_URLChangeResetsStatusAndKeepsSecretUnlessCleared(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	secret := uuid.New()
	stored := f.servers[created.ID]
	stored.Status, stored.SecretID, stored.HasSecret = mcpmodel.StatusOK, &secret, true
	f.servers[created.ID] = stored

	next := "https://other.example.com/mcp"
	updated, err := svc.Update(orgContext(), created.ID, mcpmodel.ServerPatch{URL: &next})
	require.NoError(t, err)
	require.Equal(t, mcpmodel.StatusUnknown, updated.Status)
	require.True(t, updated.HasSecret, "a new URL keeps the secret unless the operator asks to clear it")
	require.Empty(t, f.deletedSecret)

	updated, err = svc.Update(orgContext(), created.ID, mcpmodel.ServerPatch{ClearSecret: true})
	require.NoError(t, err)
	require.False(t, updated.HasSecret)
	require.Equal(t, []uuid.UUID{secret}, f.deletedSecret)
}

func TestUpdate_RefusesBadPatches(t *testing.T) {
	svc, _ := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)

	_, err = svc.Update(orgContext(), created.ID, mcpmodel.ServerPatch{})
	requireCode(t, err, errors.CodeValidationFailed)

	bad := "http://mcp.example.com/mcp"
	_, err = svc.Update(orgContext(), created.ID, mcpmodel.ServerPatch{URL: &bad})
	requireCode(t, err, errors.CodeMCPDestinationRejected)

	_, err = svc.Update(orgContext(), uuid.New(), mcpmodel.ServerPatch{Name: &bad})
	requireCode(t, err, errors.CodeMCPServerNotFound)
}

func TestDelete_RemovesFromAgentsAndAudits(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	secret := uuid.New()
	stored := f.servers[created.ID]
	stored.SecretID = &secret
	f.servers[created.ID] = stored

	require.NoError(t, svc.Delete(orgContext(), created.ID))
	require.Equal(t, []uuid.UUID{created.SourceID}, f.removedSource)
	require.Equal(t, []uuid.UUID{secret}, f.deletedSecret, "a deleted server leaves no secret behind")
	require.Equal(t, "mcp.server.deleted", f.audits[len(f.audits)-1].Action)
	_, err = svc.Get(orgContext(), created.ID)
	requireCode(t, err, errors.CodeMCPServerNotFound)
	requireCode(t, svc.Delete(orgContext(), created.ID), errors.CodeMCPServerNotFound)
}

func TestMarkUnreachable_WritesTheHealthTheCodeImplies(t *testing.T) {
	for code, want := range map[string]mcpmodel.Status{
		"MCP_UNAVAILABLE":   mcpmodel.StatusUnreachable,
		"MCP_AUTH_REQUIRED": mcpmodel.StatusAuthRequired,
	} {
		svc, f := newService(t)
		created, err := svc.Create(orgContext(), input())
		require.NoError(t, err)

		require.NoError(t, svc.MarkUnreachable(orgContext(), created.ID, code))
		got := f.servers[created.ID]
		require.Equal(t, want, got.Status, code)
		require.Equal(t, code, got.LastErrorCode)
		require.NotNil(t, got.LastCheckedAt)
	}
}

func TestMarkUnreachable_SurvivesACancelledRunContext(t *testing.T) {
	svc, f := newService(t)
	created, err := svc.Create(orgContext(), input())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(orgContext())
	cancel() // a Stop must not keep the status from being recorded

	require.NoError(t, svc.MarkUnreachable(ctx, created.ID, "MCP_UNAVAILABLE"))
	require.Equal(t, mcpmodel.StatusUnreachable, f.servers[created.ID].Status)
}

func TestMarkUnreachable_AGoneServerIsNotFound(t *testing.T) {
	svc, _ := newService(t)
	requireCode(t, svc.MarkUnreachable(orgContext(), uuid.New(), "MCP_UNAVAILABLE"), errors.CodeMCPServerNotFound)
}
