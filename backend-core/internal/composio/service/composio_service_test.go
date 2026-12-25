package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	composioservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/service"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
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
	// catalog, links and the counters drive the catalog fakes (toolkit_service_test.go).
	catalog     []composiomodel.CatalogToolkit
	linkURL     string
	linkCalls   []linkCall
	deleted     []string
	deleteErr   map[string]error
	catalogHits int
	// pendingOnLink mimics Composio, which creates an INITIATED account as soon as it makes a link.
	pendingOnLink bool
}

type linkCall struct{ sessionID, toolkit, callback string }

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

func (s fakeSources) InsertSource(context.Context, postgres.DBTX, appmodel.SourceKind) (uuid.UUID, error) {
	s.w.sources++
	return uuid.New(), nil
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
func (c fakeClient) ListConnectedAccounts(_ context.Context, _, userID string, _ pagination.Params) (pagination.Page[composiomodel.Account], error) {
	return pagination.Page[composiomodel.Account]{Items: c.w.accounts[userID]}, nil
}

func (c fakeClient) ListAllAccounts(_ context.Context, _, userID string) ([]composiomodel.Account, error) {
	return c.w.accounts[userID], nil
}

func (c fakeClient) ListToolkits(_ context.Context, _ string, q composioclient.CatalogQuery) (pagination.Page[composiomodel.CatalogToolkit], error) {
	c.w.catalogHits++
	return pagination.Page[composiomodel.CatalogToolkit]{Items: c.w.catalog}, nil
}

func (c fakeClient) GetToolkit(_ context.Context, _, slug string) (composiomodel.CatalogToolkit, error) {
	c.w.catalogHits++
	for _, toolkit := range c.w.catalog {
		if toolkit.Slug == slug {
			return toolkit, nil
		}
	}
	return composiomodel.CatalogToolkit{}, errors.ErrComposioToolkitNotFound
}

func (c fakeClient) CreateLink(_ context.Context, _, sessionID, toolkit, callback string) (string, error) {
	c.w.linkCalls = append(c.w.linkCalls, linkCall{sessionID, toolkit, callback})
	if c.w.pendingOnLink && len(c.w.created) > 0 {
		user := c.w.created[len(c.w.created)-1].userID
		c.w.accounts[user] = append(c.w.accounts[user], composiomodel.Account{ID: "ca_pending_" + toolkit, Toolkit: toolkit,
			Status: "INITIATED", CreatedAt: time.Now()})
	}
	return c.w.linkURL, nil
}

func (c fakeClient) DeleteAccount(_ context.Context, _, accountID string) error {
	if err := c.w.deleteErr[accountID]; err != nil {
		return err
	}
	c.w.deleted = append(c.w.deleted, accountID)
	for user, accounts := range c.w.accounts {
		for i, account := range accounts {
			if account.ID == accountID {
				c.w.accounts[user] = append(accounts[:i:i], accounts[i+1:]...)
				break
			}
		}
	}
	return nil
}

type fakeTx struct{}

func (fakeTx) WithTransaction(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }

type fakeAudit struct{ w *world }

func (a fakeAudit) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	a.w.audit = append(a.w.audit, e)
	return nil
}

func newService(w *world) composioservice.ComposioService {
	return composioservice.NewComposioService(fakeRepo{w}, fakeSources{w}, keyOne, fakeClient{w}, fakeTx{}, fakeAudit{w}, 3, nil)
}

func ctxOf(id string) context.Context { return tenant.WithID(context.Background(), id) }

func TestSettings_UnconfiguredOrgReportsNothing(t *testing.T) {
	s, err := newService(newWorld()).Settings(ctxOf(tenantA))
	require.NoError(t, err)
	require.True(t, s.Configured)
	require.True(t, s.HasKey)
	require.NotNil(t, s.Toolkits)
	require.Nil(t, s.SourceID)
}

func TestSetToolkits_RequiresAConnectionAndValidates(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	_, err := svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)

	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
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
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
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
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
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
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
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
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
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
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
	_, setupErr = svc.SetToolkits(ctxOf(tenantB), []string{})
	require.NoError(t, setupErr)

	require.NoError(t, svc.Delete(ctxOf(tenantA)))
	require.NotContains(t, w.connections, tenantA)
	require.Empty(t, w.secrets, "the platform key never enters the vault")
	require.Contains(t, w.connections, tenantB)
	require.Equal(t, "composio.deleted", w.audit[len(w.audit)-1].Action)

	auditRows := len(w.audit)
	require.NoError(t, svc.Delete(ctxOf(tenantA)), "deleting nothing succeeds")
	require.Len(t, w.audit, auditRows, "and writes no audit row")
}

func TestAccounts_AreScopedToTheCallersOrg(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
	w.accounts["thomas-org-tenant-a"] = []composiomodel.Account{{Toolkit: "github", Status: "ACTIVE"}}

	page, err := svc.Accounts(ctxOf(tenantA), pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)

	other, err := svc.Accounts(ctxOf(tenantB), pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, other.Items, "org B cannot reach org A accounts")
}

func TestAccounts_DoesNotNeedASession(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	_, setupErr := svc.SetToolkits(ctxOf(tenantA), []string{})
	require.NoError(t, setupErr)
	_, err := svc.Accounts(ctxOf(tenantA), pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, w.created, "no toolkits: no session")

	_, err = svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.NoError(t, err)
	_, err = svc.Accounts(ctxOf(tenantA), pagination.Params{Limit: 10})
	require.NoError(t, err)
	require.Empty(t, w.created)
}

func TestPlatformKey_MissingRejectsCalls(t *testing.T) {
	w := newWorld()
	svc := composioservice.NewComposioService(fakeRepo{w}, fakeSources{w}, "", fakeClient{w}, fakeTx{}, fakeAudit{w}, 3, nil)
	settings, err := svc.Settings(ctxOf(tenantA))
	require.NoError(t, err)
	require.False(t, settings.Configured)
	_, err = svc.SetToolkits(ctxOf(tenantA), []string{"github"})
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured)
	_, err = svc.EnsureSession(ctxOf(tenantA))
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured)
	_, err = svc.Accounts(ctxOf(tenantA), pagination.Params{Limit: 10})
	require.ErrorIs(t, err, errors.ErrComposioNotConfigured)
	require.Empty(t, w.created)
}
func TestPlatformKey_SharedKeySeparateOrgUsers(t *testing.T) {
	w := newWorld()
	svc := newService(w)
	for _, org := range []string{tenantA, tenantB} {
		_, err := svc.SetToolkits(ctxOf(org), []string{"github"})
		require.NoError(t, err)
		_, err = svc.EnsureSession(ctxOf(org))
		require.NoError(t, err)
	}
	require.Len(t, w.created, 2)
	require.Equal(t, keyOne, w.created[0].key)
	require.Equal(t, keyOne, w.created[1].key)
	require.NotEqual(t, w.created[0].userID, w.created[1].userID)
	require.Empty(t, w.secrets)
}
