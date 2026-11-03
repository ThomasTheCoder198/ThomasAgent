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
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// Audit vocabulary of the Composio settings (spec §12). Metadata never carries the key.
const (
	auditActorUserPrefix = "user:"
	auditActorSystem     = "system"
	auditTargetComposio  = "composio"

	auditActionKeySet          = "composio.key.set"
	auditActionToolkitsUpdated = "composio.toolkits.updated"
	auditActionDeleted         = "composio.deleted"

	metaCreated  = "created"
	metaToolkits = "toolkits"

	// insertAttempts covers the race of two first-time PUT /composio/key calls: the loser retries as a replacement.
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
	InsertSource(ctx context.Context, db postgres.DBTX, kind string) (uuid.UUID, error)
}

// SecretStore is the vault as this service uses it, always under the tenant in ctx; vault.Store implements it.
type SecretStore interface {
	Put(ctx context.Context, db postgres.DBTX, plaintext string) (uuid.UUID, error)
	Replace(ctx context.Context, db postgres.DBTX, id uuid.UUID, plaintext string) error
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (string, error)
	Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
}

// SessionClient is Composio's REST API; composioclient.RESTClient implements it.
type SessionClient interface {
	CreateSession(ctx context.Context, apiKey, userID string, toolkits []string) (composioclient.Session, error)
	ListConnectedAccounts(ctx context.Context, apiKey, userID string) ([]composiomodel.Account, error)
}

// TxRunner opens the transaction a step runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// ComposioService is the org's Composio connection (R12, R19): its key, toolkits and Tool Router session.
type ComposioService interface {
	// Settings never fails for an org without a connection: it reports configured=false.
	Settings(ctx context.Context) (composiomodel.Settings, error)
	// SetKey stores or replaces the API key (write-only). The first call creates the tool source and the connection;
	// a replacement drops the stored session, which belonged to the old key.
	SetKey(ctx context.Context, value string) error
	// SetToolkits stores the enabled toolkits and invalidates the stored session.
	SetToolkits(ctx context.Context, toolkits []string) (composiomodel.Settings, error)
	// Delete removes the key, the connection and the tool source with its tools and Agent enablements. Deleting nothing
	// succeeds.
	Delete(ctx context.Context) error
	// EnsureSession returns the stored session, creating one when none is stored or its toolkits differ from the wanted ones.
	EnsureSession(ctx context.Context) (composiomodel.Session, error)
	// Accounts lists the accounts connected under the org's Composio user, live from Composio.
	Accounts(ctx context.Context) ([]composiomodel.Account, error)
	// Refresh opens the session, lists the meta tools and keeps the stored ones in step (R6): new tools get the OD-2
	// policy, a changed definition waits for review, a tool no longer listed is marked missing. A failure is stored on
	// the connection and returned as a Composio code.
	Refresh(ctx context.Context) (composiomodel.SyncResult, error)
	// OpenEndpoint is the MCP endpoint of the org session for one run, creating the session when needed. The second
	// value names the session, so RenewEndpoint can tell a stale one from one a concurrent run already replaced. The
	// key is read once and closed over: it lives as long as the run connection.
	OpenEndpoint(ctx context.Context) (mcpx.Endpoint, string, error)
	// RenewEndpoint replaces the session the caller found dead (MCP 404/410, R12) unless another caller did already.
	RenewEndpoint(ctx context.Context, staleRef string) (mcpx.Endpoint, string, error)
	// RecordFailure stores why a run could not use the session, so the Tools page can say it (R8).
	RecordFailure(ctx context.Context, cause error)
}

type ComposioServiceImpl struct {
	connections ConnectionRepository
	sources     ToolSourceRepository
	secrets     SecretStore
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
}

func NewComposioService(connections ConnectionRepository, sources ToolSourceRepository, secrets SecretStore, client SessionClient,
	tx TxRunner, auditWriter AuditWriter, maxToolkits int, log *slog.Logger, opts ...Option) ComposioService {
	s := &ComposioServiceImpl{connections: connections, sources: sources, secrets: secrets, client: client, tx: tx, audit: auditWriter,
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
		return composiomodel.EmptySettings(), nil
	}
	if err != nil {
		return composiomodel.Settings{}, err
	}
	return settings, nil
}

// settingsOf is the connection as the Tools page shows it, with the meta tools the last refresh stored.
func (s *ComposioServiceImpl) settingsOf(ctx context.Context, db postgres.DBTX, connection composiomodel.Connection) (composiomodel.Settings, error) {
	settings := composiomodel.NewSettings(connection)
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

func (s *ComposioServiceImpl) SetKey(ctx context.Context, value string) error {
	if err := mcpmodel.ValidateSecretValue(value); err != nil {
		return err
	}
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error { return s.storeKey(ctx, tx, tenantID, value) })
		// The loser of a first-time race hits the primary key; its second pass finds the winner's row and replaces.
		if !postgres.IsUniqueViolation(err) || attempt >= insertAttempts {
			return err
		}
	}
}

func (s *ComposioServiceImpl) storeKey(ctx context.Context, tx pgx.Tx, tenantID, value string) error {
	connection, err := s.connections.GetForUpdate(ctx, tx)
	switch {
	case stderrors.Is(err, errors.ErrComposioNotConfigured):
		sourceID, err := s.sources.InsertSource(ctx, tx, composiomodel.SourceKind)
		if err != nil {
			return err
		}
		secretID, err := s.secrets.Put(ctx, tx, value)
		if err != nil {
			return err
		}
		connection = composiomodel.Connection{SourceID: sourceID, SecretID: secretID, Toolkits: []string{}, UserID: composiomodel.UserID(tenantID),
			Status: composiomodel.StatusUnknown}
		if err := s.connections.Insert(ctx, tx, connection); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionKeySet, connection, map[string]any{metaCreated: true})
	case err != nil:
		return err
	}
	if err := s.secrets.Replace(ctx, tx, connection.SecretID, value); err != nil {
		return err
	}
	// The stored session was made with the old key: forget it, and the verdict about it.
	connection.SessionID, connection.MCPURL = "", ""
	connection.Status, connection.LastErrorCode = composiomodel.StatusUnknown, ""
	if err := s.connections.UpdateSettings(ctx, tx, connection); err != nil {
		return err
	}
	return s.record(ctx, tx, auditActionKeySet, connection, map[string]any{metaCreated: false})
}

func (s *ComposioServiceImpl) SetToolkits(ctx context.Context, toolkits []string) (composiomodel.Settings, error) {
	normalized, err := composiomodel.NormalizeToolkits(toolkits, s.maxToolkits)
	if err != nil {
		return composiomodel.Settings{}, err
	}
	var updated composiomodel.Settings
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		connection, err := s.connections.GetForUpdate(ctx, tx)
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
		// The source goes first: its cascade removes the connection row that references the secret.
		if err := s.connections.DeleteSource(ctx, tx, connection); err != nil {
			return err
		}
		if err := s.secrets.Delete(ctx, tx, connection.SecretID); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionDeleted, connection, nil)
	})
	if stderrors.Is(err, errors.ErrComposioNotConfigured) {
		return nil
	}
	return err
}

// readKey returns the connection and its decrypted key. The key is read on every call and never cached, so a rotated or
// deleted key takes effect at once.
func (s *ComposioServiceImpl) readKey(ctx context.Context) (composiomodel.Connection, string, error) {
	var connection composiomodel.Connection
	var key string
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		if connection, err = s.connections.Get(ctx, tx); err != nil {
			return err
		}
		key, err = s.secrets.Get(ctx, tx, connection.SecretID)
		return err
	})
	if stderrors.Is(err, errors.ErrVaultSecretNotFound) {
		return composiomodel.Connection{}, "", errors.ErrComposioNotConfigured
	}
	return connection, key, err
}

func (s *ComposioServiceImpl) EnsureSession(ctx context.Context) (composiomodel.Session, error) {
	session, _, err := s.ensure(ctx)
	return session, err
}

// ensure is EnsureSession that also hands back the decrypted key, for a caller that goes on to use the session.
func (s *ComposioServiceImpl) ensure(ctx context.Context) (composiomodel.Session, string, error) {
	connection, key, err := s.readKey(ctx)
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

func (s *ComposioServiceImpl) Accounts(ctx context.Context) ([]composiomodel.Account, error) {
	connection, key, err := s.readKey(ctx)
	if err != nil {
		return nil, err
	}
	// Until the refresh route of 3b.5-3 exists, listing accounts is what opens (and so verifies) the session.
	if len(connection.Toolkits) > 0 {
		if _, err := s.EnsureSession(ctx); err != nil {
			return nil, err
		}
	}
	return s.client.ListConnectedAccounts(ctx, key, connection.UserID)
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
