package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	tenantA = "tenant-a"
	tenantB = "tenant-b"
	keyOne  = "ak_first_key"
	keyTwo  = "ak_second_key"
)

// world is the in-memory state behind every fake: connections and secrets per tenant, the sources created, the audit.
type world struct {
	connections map[string]composiomodel.Connection
	secrets     map[uuid.UUID]string
	sources     int
	audit       []audit.Event
	created     []createCall
	createErr   error
	accounts    map[string][]composiomodel.Account
	statusWrote []composiomodel.Status
}

type createCall struct {
	key, userID string
	toolkits    []string
}

func newWorld() *world {
	return &world{connections: map[string]composiomodel.Connection{}, secrets: map[uuid.UUID]string{}, accounts: map[string][]composiomodel.Account{}}
}

func tenantOf(ctx context.Context) string {
	id, _ := tenant.ID(ctx)
	return id
}

type fakeRepo struct{ w *world }

func (r fakeRepo) Get(ctx context.Context, _ postgres.DBTX) (composiomodel.Connection, error) {
	c, ok := r.w.connections[tenantOf(ctx)]
	if !ok {
		return composiomodel.Connection{}, errors.ErrComposioNotConfigured
	}
	return c, nil
}
func (r fakeRepo) GetForUpdate(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error) {
	return r.Get(ctx, db)
}
func (r fakeRepo) Insert(ctx context.Context, _ postgres.DBTX, c composiomodel.Connection) error {
	r.w.connections[tenantOf(ctx)] = c
	return nil
}
func (r fakeRepo) UpdateSettings(ctx context.Context, _ postgres.DBTX, c composiomodel.Connection) error {
	r.w.connections[tenantOf(ctx)] = c
	return nil
}
func (r fakeRepo) UpdateStatus(ctx context.Context, _ postgres.DBTX, status composiomodel.Status, code string) error {
	c := r.w.connections[tenantOf(ctx)]
	c.Status, c.LastErrorCode = status, code
	r.w.connections[tenantOf(ctx)] = c
	r.w.statusWrote = append(r.w.statusWrote, status)
	return nil
}
func (r fakeRepo) DeleteSource(ctx context.Context, _ postgres.DBTX, _ composiomodel.Connection) error {
	delete(r.w.connections, tenantOf(ctx))
	return nil
}

type fakeSources struct{ w *world }

func (s fakeSources) InsertSource(context.Context, postgres.DBTX, string) (uuid.UUID, error) {
	s.w.sources++
	return uuid.New(), nil
}

type fakeSecrets struct{ w *world }

func (s fakeSecrets) Put(_ context.Context, _ postgres.DBTX, plaintext string) (uuid.UUID, error) {
	id := uuid.New()
	s.w.secrets[id] = plaintext
	return id, nil
}
func (s fakeSecrets) Replace(_ context.Context, _ postgres.DBTX, id uuid.UUID, plaintext string) error {
	s.w.secrets[id] = plaintext
	return nil
}
func (s fakeSecrets) Get(_ context.Context, _ postgres.DBTX, id uuid.UUID) (string, error) {
	value, ok := s.w.secrets[id]
	if !ok {
		return "", errors.ErrVaultSecretNotFound
	}
	return value, nil
}
func (s fakeSecrets) Delete(_ context.Context, _ postgres.DBTX, id uuid.UUID) error {
	delete(s.w.secrets, id)
	return nil
}

type fakeClient struct{ w *world }

func (c fakeClient) CreateSession(_ context.Context, key, userID string, toolkits []string) (composioclient.Session, error) {
	c.w.created = append(c.w.created, createCall{key: key, userID: userID, toolkits: toolkits})
	if c.w.createErr != nil {
		return composioclient.Session{}, c.w.createErr
	}
	n := len(c.w.created)
	return composioclient.Session{SessionID: "session-" + string(rune('0'+n)), MCPURL: "https://backend.composio.dev/mcp/" + string(rune('0'+n))}, nil
}
func (c fakeClient) ListConnectedAccounts(_ context.Context, _, userID string) ([]composiomodel.Account, error) {
	return c.w.accounts[userID], nil
}

type fakeTx struct{}

func (fakeTx) WithTransaction(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }

type fakeAudit struct{ w *world }

func (a fakeAudit) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	a.w.audit = append(a.w.audit, e)
	return nil
}

func newService(w *world) composioservice.ComposioService {
	return composioservice.NewComposioService(fakeRepo{w}, fakeSources{w}, fakeSecrets{w}, fakeClient{w}, fakeTx{}, fakeAudit{w}, 3, nil)
}

func ctxOf(id string) context.Context { return tenant.WithID(context.Background(), id) }

func TestSettings_UnconfiguredOrgReportsNothing(t *testing.T) {
	s, err := newService(newWorld()).Settings(ctxOf(tenantA))
	require.NoError(t, err)
	require.False(t, s.Configured)
	require.False(t, s.HasKey)
	require.NotNil(t, s.Toolkits)
	require.Nil(t, s.SourceID)
}

func TestSetKey_FirstUseCreatesSourceAndConnection(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))

	require.Equal(t, 1, w.sources)
	c := w.connections[tenantA]
	require.Equal(t, "thomas-org-tenant-a", c.UserID, "the Composio user is derived from the tenant (OD-3)")
	require.Equal(t, keyOne, w.secrets[c.SecretID])
	s, err := svc.Settings(ctxOf(tenantA))
	require.NoError(t, err)
	require.True(t, s.HasKey)
	require.False(t, s.Configured, "a key without toolkits cannot open a session")
	require.NotNil(t, s.SourceID)
	require.Len(t, w.audit, 1)
	require.Equal(t, "composio.key.set", w.audit[0].Action)
	require.NotContains(t, w.audit[0].Metadata, "value")
	require.Equal(t, true, w.audit[0].Metadata["created"])
}

func TestSetKey_RejectsBadValues(t *testing.T) {
	svc := newService(newWorld())
	for _, value := range []string{"", "line\nbreak", "tab\x00nul"} {
		require.ErrorIs(t, svc.SetKey(ctxOf(tenantA), value), errors.ErrValidationFailed, value)
	}
}

func TestSetKey_ReplaceKeepsTheSourceAndDropsTheSession(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)
	_, err = svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)
	before := w.connections[tenantA]
	require.NotEmpty(t, before.SessionID)

	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyTwo))

	after := w.connections[tenantA]
	require.Equal(t, 1, w.sources, "no second source")
	require.Equal(t, before.SourceID, after.SourceID)
	require.Equal(t, before.SecretID, after.SecretID)
	require.Equal(t, keyTwo, w.secrets[after.SecretID])
	require.Empty(t, after.SessionID, "a session made with the old key is forgotten")
	require.Equal(t, composiomodel.StatusUnknown, after.Status)
	require.Equal(t, []string{"github"}, after.Toolkits)
	require.Equal(t, false, w.audit[len(w.audit)-1].Metadata["created"])
}

func TestSetToolkits_RequiresAConnectionAndValidates(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured)

	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	for _, bad := range [][]string{nil, {"Bad"}, {"a", "b", "c", "d"}} {
		_, err := svc.SetToolkits(ctxOf(tenantA), bad)
		require.ErrorIs(t, err, errors.ErrValidationFailed)
	}
	s, err := svc.SetToolkits(ctxOf(tenantA), []string{"github", "gmail", "github"})
	require.NoError(t, err)
	require.Equal(t, []string{"github", "gmail"}, s.Toolkits)
	require.True(t, s.Configured)
	require.Equal(t, "composio.toolkits.updated", w.audit[len(w.audit)-1].Action)
}

func TestEnsureSession_CreatesOnceThenReuses(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.EnsureSession(ctxOf(tenantA))
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured, "no toolkits yet")
	_, err = svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)

	first, err := svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)
	second, err := svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)

	require.Equal(t, first, second)
	require.Len(t, w.created, 1, "the stored session is reused")
	require.Equal(t, createCall{key: keyOne, userID: "thomas-org-tenant-a", toolkits: []string{"github"}}, w.created[0])
	c := w.connections[tenantA]
	require.Equal(t, composiomodel.StatusOK, c.Status)
	require.Equal(t, []string{"github"}, c.SessionToolkits)
	require.Equal(t, first.ID, c.SessionID)
	require.Equal(t, first.MCPURL, c.MCPURL)
}

func TestEnsureSession_ToolkitChangeInvalidatesTheSession(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)
	first, err := svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)

	_, err = svc.SetToolkits(ctxOf(tenantA), []string{"github", "gmail"})
	require.NoError(t, err)
	require.Empty(t, w.connections[tenantA].SessionID, "session_id is cleared by the change")

	second, err := svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
	require.Len(t, w.created, 2)
	require.Equal(t, []string{"github", "gmail"}, w.created[1].toolkits)
}

func TestEnsureSession_MismatchedSessionToolkitsRecreate(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)
	_, err = svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)
	c := w.connections[tenantA]
	c.Toolkits = []string{"slack"} // toolkits changed behind the service's back
	w.connections[tenantA] = c

	_, err = svc.EnsureSession(ctxOf(tenantA))
	require.NoError(t, err)
	require.Len(t, w.created, 2)
}

func TestEnsureSession_FailureRecordsStatusAndKeepsTheError(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)

	w.createErr = errors.ErrComposioRejected
	_, err = svc.EnsureSession(ctxOf(tenantA))
	require.ErrorIs(t, err, errors.ErrComposioRejected)
	c := w.connections[tenantA]
	require.Equal(t, composiomodel.StatusRejected, c.Status)
	require.Equal(t, "COMPOSIO_REJECTED", c.LastErrorCode)
	require.Empty(t, c.SessionID)

	w.createErr = errors.ErrComposioUnavailable
	_, err = svc.EnsureSession(ctxOf(tenantA))
	require.ErrorIs(t, err, errors.ErrComposioUnavailable)
	require.Equal(t, composiomodel.StatusUnavailable, w.connections[tenantA].Status)
}

func TestDelete_RemovesEverythingAndIsIdempotent(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	require.NoError(t, svc.SetKey(ctxOf(tenantB), keyTwo))

	require.NoError(t, svc.Delete(ctxOf(tenantA)))
	require.NotContains(t, w.connections, tenantA)
	require.Len(t, w.secrets, 1, "only org A's secret is removed")
	require.Contains(t, w.connections, tenantB)
	require.Equal(t, "composio.deleted", w.audit[len(w.audit)-1].Action)

	auditRows := len(w.audit)
	require.NoError(t, svc.Delete(ctxOf(tenantA)), "deleting nothing succeeds")
	require.Len(t, w.audit, auditRows, "and writes no audit row")
}

func TestAccounts_AreScopedToTheCallersOrg(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	w.accounts["thomas-org-tenant-a"] = []composiomodel.Account{{Toolkit: "github", Status: "ACTIVE"}}

	accounts, err := svc.Accounts(ctxOf(tenantA))
	require.NoError(t, err)
	require.Len(t, accounts, 1)

	_, err = svc.Accounts(ctxOf(tenantB))
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured, "org B has no connection and cannot reach org A's accounts")
}

func TestAccounts_OpensTheSessionWhenToolkitsAreSet(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	require.NoError(t, svc.SetKey(ctxOf(tenantA), keyOne))
	_, err := svc.Accounts(ctxOf(tenantA))
	require.NoError(t, err)
	require.Empty(t, w.created, "no toolkits: no session")

	_, err = svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)
	_, err = svc.Accounts(ctxOf(tenantA))
	require.NoError(t, err)
	require.Len(t, w.created, 1)
}
