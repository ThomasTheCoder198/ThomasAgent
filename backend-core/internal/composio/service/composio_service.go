package service

import (
	"context"
	stderrors "errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	composioclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/client"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// Audit vocabulary of the Composio settings (spec §12). Metadata never carries the key.
const (
	auditActorUserPrefix = "user:"
	auditActorSystem     = "system"
	auditTargetComposio  = "composio"

	auditActionToolkitsUpdated = "composio.toolkits.updated"
	auditActionDeleted         = "composio.deleted"

	metaToolkits = "toolkits"

	// insertAttempts covers the race of two first-time toolkit updates: the loser retries after rollback.
	insertAttempts = 2
	// statusWriteTimeout bounds the status write that must outlive a cancelled request.
	statusWriteTimeout = 5 * time.Second
)

// ConnectionRepository is what the service needs of composio_connections.
type ConnectionRepository interface {
	Get(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error)
	GetForUpdate(ctx context.Context, db postgres.DBTX) (composiomodel.Connection, error)
	Insert(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) error
	UpdateSettings(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) error
	UpdateStatus(ctx context.Context, db postgres.DBTX, status composiomodel.Status, lastErrorCode string) error
	DeleteSource(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) error
}

// ToolSourceRepository creates the shared tool_sources row (owned by customapp/repository, index R1).
type ToolSourceRepository interface {
	InsertSource(ctx context.Context, db postgres.DBTX, kind appmodel.SourceKind) (uuid.UUID, error)
}

// SessionClient is Composio's REST API; composioclient.RESTClient implements it.
type SessionClient interface {
	CreateSession(ctx context.Context, apiKey, userID string, toolkits []string) (composioclient.Session, error)
	ListConnectedAccounts(ctx context.Context, apiKey, userID string, params pagination.Params) (pagination.Page[composiomodel.Account], error)
	ListAllAccounts(ctx context.Context, apiKey, userID string) ([]composiomodel.Account, error)
	ListToolkits(ctx context.Context, apiKey string, query composioclient.CatalogQuery) (pagination.Page[composiomodel.CatalogToolkit], error)
	GetToolkit(ctx context.Context, apiKey, slug string) (composiomodel.CatalogToolkit, error)
	CreateLink(ctx context.Context, apiKey, sessionID, toolkit, callbackURL string) (string, error)
	DeleteAccount(ctx context.Context, apiKey, accountID string) error
}

// TxRunner opens the transaction a step runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// ComposioService manages org toolkits and sessions with one injected platform credential.
type ComposioService interface {
	// Settings reports platform configuration even before an org creates its connection.
	Settings(ctx context.Context) (composiomodel.Settings, error)
	// SetToolkits stores the enabled toolkits and invalidates the stored session.
	SetToolkits(ctx context.Context, toolkits []string) (composiomodel.Settings, error)
	// Delete removes the org connection and tool source with tools and Agent enablements. Deleting nothing
	// succeeds.
	Delete(ctx context.Context) error
	// EnsureSession returns the stored session, creating one when none is stored or its toolkits differ from the wanted ones.
	EnsureSession(ctx context.Context) (composiomodel.Session, error)
	// Accounts lists the accounts connected under the org's Composio user, live from Composio.
	Accounts(ctx context.Context, params pagination.Params) (pagination.Page[composiomodel.Account], error)
	// Toolkits pages the catalog (or, with q.Connected, the org's own toolkits) with the org's state of each.
	Toolkits(ctx context.Context, q composiomodel.ToolkitQuery, params pagination.Params) (pagination.Page[composiomodel.ToolkitView], error)
	// Toolkit is the live, uncached state of one toolkit: what the UI polls after Connect.
	Toolkit(ctx context.Context, slug string) (composiomodel.ToolkitStatus, error)
	// Connect enables the toolkit for the org and returns the one authorization link to open (none for a toolkit that
	// needs no account). A full list is COMPOSIO_TOOLKIT_LIMIT.
	Connect(ctx context.Context, slug string) (composiomodel.ConnectLink, error)
	// Disconnect deletes every account of the toolkit, then removes it from the org list; a failed delete keeps it.
	Disconnect(ctx context.Context, slug string) error
	// Refresh opens the session, lists the meta tools and keeps the stored ones in step (R6): new tools get the OD-2
	// policy, a changed definition waits for review, a tool no longer listed is marked missing. A failure is stored on
	// the connection and returned as a Composio code.
	Refresh(ctx context.Context) (composiomodel.SyncResult, error)
	// OpenEndpoint is the MCP endpoint of the org session for one run, creating the session when needed. The second
	// value names the session, so RenewEndpoint can tell a stale one from one a concurrent run already replaced. The
	// platform key is closed over for the lifetime of the run connection.
	OpenEndpoint(ctx context.Context) (mcpx.Endpoint, string, error)
	// RenewEndpoint replaces the session the caller found dead (MCP 404/410, R12) unless another caller did already.
	RenewEndpoint(ctx context.Context, staleRef string) (mcpx.Endpoint, string, error)
	// RecordFailure stores why a run could not use the session, so the Tools page can say it (R8).
	RecordFailure(ctx context.Context, cause error)
}

type ComposioServiceImpl struct {
	connections ConnectionRepository
	sources     ToolSourceRepository
	apiKey      string
	client      SessionClient
	tx          TxRunner
	audit       AuditWriter
	maxToolkits int
	log         *slog.Logger
	// tools, lister and now serve Refresh only; WithSync sets them.
	tools  ToolStore
	lister ToolLister
	now    func() time.Time
	// connectHosts and connectTTL serve RewriteConnect (R13); WithConnectLinks sets them. Without them every link is refused.
	connectHosts []string
	connectTTL   time.Duration
	// pages, single and callbackURL serve the catalog; WithCatalog sets them.
	pages       *catalogCache[pagination.Page[composiomodel.CatalogToolkit]]
	single      *catalogCache[composiomodel.CatalogToolkit]
	callbackURL string
}

func NewComposioService(connections ConnectionRepository, sources ToolSourceRepository, apiKey string, client SessionClient,
	tx TxRunner, auditWriter AuditWriter, maxToolkits int, log *slog.Logger, opts ...Option) ComposioService {
	s := &ComposioServiceImpl{connections: connections, sources: sources, apiKey: strings.TrimSpace(apiKey), client: client, tx: tx, audit: auditWriter,
		maxToolkits: maxToolkits, log: log, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *ComposioServiceImpl) Settings(ctx context.Context) (composiomodel.Settings, error) {
	var settings composiomodel.Settings
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		connection, err := s.connections.Get(ctx, tx)
		if err != nil {
			return err
		}
		settings, err = s.settingsOf(ctx, tx, connection)
		return err
	})
	if stderrors.Is(err, errors.ErrComposioNotConfigured) {
		settings := composiomodel.EmptySettings()
		settings.Configured, settings.HasKey = s.apiKey != "", s.apiKey != ""
		settings.MaxToolkits = s.maxToolkits
		return settings, nil
	}
	if err != nil {
		return composiomodel.Settings{}, err
	}
	// "N of max enabled" counts what the org can use; stale entries stay in the stored list until the next write prunes them.
	if len(settings.Toolkits) > 0 && s.apiKey != "" {
		settings.Toolkits = dropSlugs(slices.Clone(settings.Toolkits), s.staleBestEffort(ctx, ""))
	}
	return settings, nil
}

// settingsOf is the connection as the Tools page shows it, with the meta tools the last refresh stored.
func (s *ComposioServiceImpl) settingsOf(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) (composiomodel.Settings, error) {
	settings := composiomodel.NewSettings(connection, s.apiKey != "")
	settings.MaxToolkits = s.maxToolkits
	if s.tools == nil {
		return settings, nil
	}
	rows, err := s.tools.ListBySourceWithDetails(ctx, db, connection.SourceID)
	if err != nil {
		return composiomodel.Settings{}, err
	}
	slices.SortFunc(rows, func(a, b appmodel.ExternalToolRow) int { return strings.Compare(a.Name, b.Name) })
	settings.Tools = make([]appmodel.ToolView, 0, len(rows))
	for i := range rows {
		row := rows[i]
		settings.Tools = append(settings.Tools, appmodel.ToolView{Tool: row.Tool, ModelName: row.Name, External: &row}) // R3: verbatim
	}
	return settings, nil
}

func (s *ComposioServiceImpl) connectionForUpdate(ctx context.Context, tx pgx.Tx) (composiomodel.Connection, error) {
	connection, err := s.connections.GetForUpdate(ctx, tx)
	if !stderrors.Is(err, errors.ErrComposioNotConfigured) {
		return connection, err
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return composiomodel.Connection{}, err
	}
	sourceID, err := s.sources.InsertSource(ctx, tx, appmodel.SourceKindComposio)
	if err != nil {
		return composiomodel.Connection{}, err
	}
	connection = composiomodel.Connection{SourceID: sourceID, UserID: composiomodel.UserID(tenantID), Toolkits: []string{}, Status: composiomodel.StatusUnknown}
	return connection, s.connections.Insert(ctx, tx, connection)
}

func (s *ComposioServiceImpl) SetToolkits(ctx context.Context, toolkits []string) (composiomodel.Settings, error) {
	if s.apiKey == "" {
		return composiomodel.Settings{}, errors.ErrComposioNotConfigured
	}
	normalized, err := composiomodel.NormalizeToolkits(toolkits, s.maxToolkits)
	if err != nil {
		return composiomodel.Settings{}, err
	}
	var updated composiomodel.Settings
	for attempt := 1; ; attempt++ {
		err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
			connection, err := s.connectionForUpdate(ctx, tx)
			if err != nil {
				return err
			}
			connection.Toolkits = normalized
			connection.SessionID, connection.MCPURL = "", ""
			connection.Status, connection.LastErrorCode = composiomodel.StatusUnknown, ""
			if err := s.connections.UpdateSettings(ctx, tx, connection); err != nil {
				return err
			}
			if updated, err = s.settingsOf(ctx, tx, connection); err != nil {
				return err
			}
			return s.record(ctx, tx, auditActionToolkitsUpdated, connection, map[string]any{metaToolkits: normalized})
		})
		if !postgres.IsUniqueViolation(err) || attempt >= insertAttempts {
			break
		}
	}
	if err != nil {
		return composiomodel.Settings{}, err
	}
	return updated, nil
}

func (s *ComposioServiceImpl) Delete(ctx context.Context) error {
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		connection, err := s.connections.GetForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		// Cascading source deletion also removes the org connection, tools and Agent enablements.
		if err := s.connections.DeleteSource(ctx, tx, connection); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionDeleted, connection, nil)
	})
	if stderrors.Is(err, errors.ErrComposioNotConfigured) {
		return nil
	}
	return err
}

func (s *ComposioServiceImpl) readConnection(ctx context.Context) (composiomodel.Connection, string, error) {
	if s.apiKey == "" {
		return composiomodel.Connection{}, "", errors.ErrComposioNotConfigured
	}
	var connection composiomodel.Connection
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		connection, err = s.connections.Get(ctx, tx)
		return err
	})
	return connection, s.apiKey, err
}

func (s *ComposioServiceImpl) EnsureSession(ctx context.Context) (composiomodel.Session, error) {
	session, _, err := s.ensure(ctx)
	return session, err
}

// ensure also returns the platform key for the run connection.
func (s *ComposioServiceImpl) ensure(ctx context.Context) (composiomodel.Session, string, error) {
	connection, key, err := s.readConnection(ctx)
	if err != nil {
		return composiomodel.Session{}, "", err
	}
	if connection.HasSession() {
		return sessionOf(connection), key, nil
	}
	if len(connection.Toolkits) == 0 {
		return composiomodel.Session{}, "", errors.ErrComposioNotConfigured
	}
	// The REST call runs outside any transaction: it can take seconds and must not hold a row lock.
	created, err := s.client.CreateSession(ctx, key, connection.UserID, connection.Toolkits)
	if err != nil {
		s.recordFailure(ctx, err)
		return composiomodel.Session{}, "", err
	}
	var stored composiomodel.Connection
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.connections.GetForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		// A concurrent caller may have stored a session for these toolkits already: keep the first one.
		if current.HasSession() {
			stored = current
			return nil
		}
		current.SessionID, current.MCPURL = created.SessionID, created.MCPURL
		current.SessionToolkits = slices.Clone(connection.Toolkits)
		current.Status, current.LastErrorCode = composiomodel.StatusOK, ""
		stored = current
		return s.connections.UpdateSettings(ctx, tx, current)
	})
	if err != nil {
		return composiomodel.Session{}, "", err
	}
	return sessionOf(stored), key, nil
}

func sessionOf(c composiomodel.Connection) composiomodel.Session {
	return composiomodel.Session{ID: c.SessionID, MCPURL: c.MCPURL, Toolkits: c.SessionToolkits}
}

// recordFailure stores why the session could not be opened, so the Tools page can say it. The write outlives a
// cancelled request; a failed write is logged and never replaces the error the caller gets.
func (s *ComposioServiceImpl) recordFailure(ctx context.Context, cause error) {
	status := composiomodel.StatusUnavailable
	if stderrors.Is(cause, errors.ErrComposioRejected) {
		status = composiomodel.StatusRejected
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), statusWriteTimeout)
	defer cancel()
	err := s.tx.WithTransaction(writeCtx, func(tx pgx.Tx) error {
		return s.connections.UpdateStatus(writeCtx, tx, status, string(errors.CodeOf(cause)))
	})
	if err != nil && s.log != nil {
		s.log.WarnContext(ctx, "composio status write failed", logging.FieldErrorCode, string(errors.CodeOf(err)))
	}
}

func (s *ComposioServiceImpl) Accounts(ctx context.Context, params pagination.Params) (pagination.Page[composiomodel.Account], error) {
	if s.apiKey == "" {
		return pagination.Page[composiomodel.Account]{}, errors.ErrComposioNotConfigured
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return pagination.Page[composiomodel.Account]{}, err
	}
	return s.client.ListConnectedAccounts(ctx, s.apiKey, composiomodel.UserID(tenantID), params)
}

// record writes one audit row in the step's transaction; a failed write fails the step.
func (s *ComposioServiceImpl) record(ctx context.Context, tx pgx.Tx, action string, connection composiomodel.Connection, extra map[string]any) error {
	metadata := map[string]any{}
	for key, value := range extra {
		metadata[key] = value
	}
	return s.audit.Record(ctx, tx, audit.Event{Actor: actorOf(ctx), Action: action, TargetType: auditTargetComposio,
		TargetID: connection.SourceID.String(), Metadata: metadata})
}

// actorOf names the signed-in user (RequireSession puts it in ctx); work without one is the system's.
func actorOf(ctx context.Context) string {
	if user, ok := authmiddleware.UserFromContext(ctx); ok {
		return auditActorUserPrefix + user.ID.String()
	}
	return auditActorSystem
}
