package service

import (
	"context"
	stderrors "errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/actor"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/outbound"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// ServerRepository is what the service needs of the mcp_servers table.
type ServerRepository interface {
	List(ctx context.Context, db postgres.DBTX, after *pagination.Position, limit int) ([]mcpmodel.Server, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error)
	GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (mcpmodel.Server, error)
	Insert(ctx context.Context, db postgres.DBTX, server mcpmodel.Server) (mcpmodel.Server, error)
	Update(ctx context.Context, db postgres.DBTX, server mcpmodel.Server) error
	UpdateStatus(ctx context.Context, db postgres.DBTX, id uuid.UUID, update mcpmodel.StatusUpdate) error
	SoftDelete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
}

// ToolSourceRepository creates the shared tool_sources row (owned by customapp/repository, index R1).
type ToolSourceRepository interface {
	InsertSource(ctx context.Context, db postgres.DBTX, kind appmodel.SourceKind) (uuid.UUID, error)
}

// AgentSourceRepository removes a source from every Agent when its server is deleted.
type AgentSourceRepository interface {
	DeleteForSource(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) error
}

// SecretStore is the vault as the registry uses it, always under the tenant in ctx; vault.Store implements it.
type SecretStore interface {
	Put(ctx context.Context, db postgres.DBTX, plaintext string) (uuid.UUID, error)
	Get(ctx context.Context, db postgres.DBTX, id uuid.UUID) (string, error)
	Delete(ctx context.Context, db postgres.DBTX, id uuid.UUID) error
}

// TxRunner opens the transaction a step runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// MCPServerService is the org's MCP server registry (R1, R2, R19). It never connects: the UI calls test, then refresh.
type MCPServerService interface {
	List(ctx context.Context, params pagination.Params) (pagination.Page[mcpmodel.Server], error)
	Get(ctx context.Context, id uuid.UUID) (mcpmodel.Server, error)
	Create(ctx context.Context, in mcpmodel.ServerInput) (mcpmodel.Server, error)
	Update(ctx context.Context, id uuid.UUID, patch mcpmodel.ServerPatch) (mcpmodel.Server, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// SetSecret stores the header value for a header-auth server, replacing the previous one (write-only, R10).
	SetSecret(ctx context.Context, id uuid.UUID, value string) error
	// HeadersFor decrypts the server's header on every call and never caches it, so a rotated or deleted secret takes
	// effect on the next session. A header server without a secret is MCP_AUTH_REQUIRED.
	HeadersFor(ctx context.Context, server mcpmodel.Server) (http.Header, error)
	// MarkUnreachable records that a chat run found the server unreachable or unauthorized (R8): code is the catalog
	// code that dropped it, and the stored status follows from it. It runs detached from ctx's cancellation, so a Stop
	// cannot keep the health from being written.
	MarkUnreachable(ctx context.Context, id uuid.UUID, code string) error
}

type MCPServerServiceImpl struct {
	servers   ServerRepository
	sources   ToolSourceRepository
	agents    AgentSourceRepository
	secrets   SecretStore
	tx        TxRunner
	audit     AuditWriter
	allowlist []string
	oauth     OAuthTokens
}

// OAuthTokens is the OAuth side the registry leans on: the bearer token of an OAuth server and the removal of its OAuth
// rows with the server. OAuthService implements it.
type OAuthTokens interface {
	AccessToken(ctx context.Context, server mcpmodel.Server) (string, error)
	Purge(ctx context.Context, tx pgx.Tx, serverID uuid.UUID) error
}

// ServerOption adds an optional collaborator to the registry.
type ServerOption func(*MCPServerServiceImpl)

// WithOAuthTokens lets OAuth servers send their bearer token and drops their OAuth rows on delete. Without it an OAuth
// server is MCP_AUTH_REQUIRED, never probed anonymously.
func WithOAuthTokens(tokens OAuthTokens) ServerOption {
	return func(s *MCPServerServiceImpl) { s.oauth = tokens }
}

// NewMCPServerService takes the exact host:port allowlist (CORE_MCP_PRIVATE_ALLOWLIST) the static URL check uses.
func NewMCPServerService(servers ServerRepository, sources ToolSourceRepository, agents AgentSourceRepository, secrets SecretStore,
	tx TxRunner, auditWriter AuditWriter, privateAllowlist []string, opts ...ServerOption) MCPServerService {
	s := &MCPServerServiceImpl{servers: servers, sources: sources, agents: agents, secrets: secrets, tx: tx, audit: auditWriter, allowlist: privateAllowlist}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// checkDestination applies the outbound policy to the URL as written, without DNS (DNS is checked at call time, M3a R13).
func (s *MCPServerServiceImpl) checkDestination(raw string) error {
	if err := outbound.ValidateStaticURL(raw, s.allowlist); err != nil {
		return errors.ErrMCPDestinationRejected.WithCause(err)
	}
	return nil
}

func (s *MCPServerServiceImpl) List(ctx context.Context, params pagination.Params) (pagination.Page[mcpmodel.Server], error) {
	var after *pagination.Position
	if params.Cursor != "" {
		pos, err := pagination.Decode(params.Cursor)
		if err != nil {
			return pagination.Page[mcpmodel.Server]{}, err
		}
		if _, err := uuid.Parse(pos.ID); err != nil {
			return pagination.Page[mcpmodel.Server]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		after = &pos
	}
	var list []mcpmodel.Server
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		list, err = s.servers.List(ctx, tx, after, params.Fetch())
		return err
	})
	return pagination.Trim(list, params, func(m mcpmodel.Server) string { return pagination.Encode(m.Slug, m.ID.String()) }), err
}

func (s *MCPServerServiceImpl) Get(ctx context.Context, id uuid.UUID) (mcpmodel.Server, error) {
	var server mcpmodel.Server
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		server, err = s.servers.Get(ctx, tx, id)
		return err
	})
	return server, err
}

func (s *MCPServerServiceImpl) Create(ctx context.Context, in mcpmodel.ServerInput) (mcpmodel.Server, error) {
	if err := mcpmodel.NormalizeInput(&in); err != nil {
		return mcpmodel.Server{}, err
	}
	if err := s.checkDestination(in.URL); err != nil {
		return mcpmodel.Server{}, err
	}
	var created mcpmodel.Server
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		sourceID, err := s.sources.InsertSource(ctx, tx, appmodel.SourceKindMCP)
		if err != nil {
			return err
		}
		// A taken slug is rolled back with the source row just inserted.
		created, err = s.servers.Insert(ctx, tx, mcpmodel.Server{SourceID: sourceID, Slug: in.Slug, Name: in.Name, URL: in.URL,
			Transport: in.Transport, AuthKind: in.AuthKind, HeaderName: in.HeaderName})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionServerCreated, created, map[string]any{metaAuthKind: string(created.AuthKind), metaTransport: string(created.Transport)})
	})
	return created, err
}

func (s *MCPServerServiceImpl) Update(ctx context.Context, id uuid.UUID, patch mcpmodel.ServerPatch) (mcpmodel.Server, error) {
	if patch.Empty() {
		return mcpmodel.Server{}, errors.ErrValidationFailed.WithMessage(messageNoFieldsToUpdate)
	}
	var updated mcpmodel.Server
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.servers.GetForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		merged, endpointChanged, err := current.Apply(patch)
		if err != nil {
			return err
		}
		if merged.URL != current.URL {
			if err := s.checkDestination(merged.URL); err != nil {
				return err
			}
		}
		if err := s.dropStaleOAuth(ctx, tx, current, merged); err != nil {
			return err
		}
		clearedSecret, err := s.store(ctx, tx, current, &merged, patch.ClearSecret)
		if err != nil {
			return err
		}
		updated, err = s.servers.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionServerUpdated, updated, map[string]any{
			metaFields: changedFields(patch, current, merged), metaStatusReset: endpointChanged, metaSecretCleared: clearedSecret})
	})
	return updated, err
}

// dropStaleOAuth purges the OAuth rows of a server whose URL or auth kind changed: its tokens and client belong to the
// old resource and authorization server, and HeadersFor would otherwise send the old bearer token to the new URL.
func (s *MCPServerServiceImpl) dropStaleOAuth(ctx context.Context, tx pgx.Tx, current, merged mcpmodel.Server) error {
	if s.oauth == nil || current.AuthKind != mcpmodel.AuthOAuth || (current.URL == merged.URL && merged.AuthKind == mcpmodel.AuthOAuth) {
		return nil
	}
	return s.oauth.Purge(ctx, tx, current.ID)
}

// store writes the merged server and, when asked, drops its secret. The row stops referencing the secret first, so the
// foreign key lets the vault delete it.
func (s *MCPServerServiceImpl) store(ctx context.Context, tx pgx.Tx, current mcpmodel.Server, merged *mcpmodel.Server, clearSecret bool) (bool, error) {
	cleared := clearSecret && current.SecretID != nil
	if cleared {
		merged.SecretID, merged.HasSecret = nil, false
	}
	if err := s.servers.Update(ctx, tx, *merged); err != nil {
		return false, err
	}
	if cleared {
		return true, s.secrets.Delete(ctx, tx, *current.SecretID)
	}
	return false, nil
}

// SetSecret writes the new secret row, points the server at it, then deletes the old row (the foreign key needs the
// pointer moved first), all in one transaction. New credentials reset the status like any credential change.
func (s *MCPServerServiceImpl) SetSecret(ctx context.Context, id uuid.UUID, value string) error {
	if err := mcpmodel.ValidateSecretValue(value); err != nil {
		return err
	}
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, err := s.servers.GetForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if server.AuthKind != mcpmodel.AuthHeader {
			return errors.FieldError(mcpmodel.FieldAuthKind, errors.FieldCodeInvalid)
		}
		previous := server.SecretID
		secretID, err := s.secrets.Put(ctx, tx, value)
		if err != nil {
			return err
		}
		server.SecretID, server.HasSecret = &secretID, true
		server.Status, server.LastErrorCode = mcpmodel.StatusUnknown, ""
		if err := s.servers.Update(ctx, tx, server); err != nil {
			return err
		}
		if previous != nil {
			if err := s.secrets.Delete(ctx, tx, *previous); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, auditActionSecretSet, server, nil)
	})
}

func (s *MCPServerServiceImpl) HeadersFor(ctx context.Context, server mcpmodel.Server) (http.Header, error) {
	var value string
	var header string
	var viaOAuth bool
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		// The row is read again: the caller's copy may be older than a secret rotation, a header rename or a delete,
		// and a session must use what is stored now (coordinator ruling for 3b.2-3).
		current, err := s.servers.Get(ctx, tx, server.ID)
		if err != nil {
			return err
		}
		if current.AuthKind == mcpmodel.AuthOAuth {
			viaOAuth = true
			return nil
		}
		if current.AuthKind != mcpmodel.AuthHeader {
			return nil
		}
		if current.SecretID == nil {
			return errors.ErrMCPAuthRequired
		}
		header = current.HeaderName
		value, err = s.secrets.Get(ctx, tx, *current.SecretID)
		return err
	})
	if stderrors.Is(err, errors.ErrVaultSecretNotFound) {
		return nil, errors.ErrMCPAuthRequired
	}
	if err != nil {
		return nil, err
	}
	if viaOAuth {
		return s.bearerHeader(ctx, server)
	}
	if header == "" {
		return http.Header{}, nil
	}
	// A literal map keeps the operator's header name as written; Header.Set would canonicalise it.
	return http.Header{header: {value}}, nil
}

// bearerHeader is the OAuth server's Authorization header. It never probes an OAuth server anonymously: without a token
// store or a stored token the answer is MCP_AUTH_REQUIRED.
func (s *MCPServerServiceImpl) bearerHeader(ctx context.Context, server mcpmodel.Server) (http.Header, error) {
	if s.oauth == nil {
		return nil, errors.ErrMCPAuthRequired
	}
	token, err := s.oauth.AccessToken(ctx, server)
	if err != nil {
		return nil, err
	}
	return http.Header{httpx.HeaderAuthorization: {httpx.AuthSchemeBearer + " " + token}}, nil
}

func (s *MCPServerServiceImpl) MarkUnreachable(ctx context.Context, id uuid.UUID, code string) error {
	detached := context.WithoutCancel(ctx)
	return s.tx.WithTransaction(detached, func(tx pgx.Tx) error {
		return s.servers.UpdateStatus(detached, tx, id, mcpmodel.StatusUpdate{Status: mcpmodel.StatusForCode(code), LastErrorCode: code, CheckedAt: time.Now().UTC()})
	})
}

// changedFields names what the patch really changed (never values: a URL or header name may identify a customer).
func changedFields(patch mcpmodel.ServerPatch, before, after mcpmodel.Server) []string {
	fields := []string{}
	if patch.Name != nil && before.Name != after.Name {
		fields = append(fields, mcpmodel.FieldName)
	}
	if before.URL != after.URL {
		fields = append(fields, mcpmodel.FieldURL)
	}
	if before.Transport != after.Transport {
		fields = append(fields, mcpmodel.FieldTransport)
	}
	if before.AuthKind != after.AuthKind {
		fields = append(fields, mcpmodel.FieldAuthKind)
	}
	if before.HeaderName != after.HeaderName {
		fields = append(fields, mcpmodel.FieldHeaderName)
	}
	return fields
}

// Delete hides the server (its slug becomes free), takes its source off every Agent and drops its secrets (header
// value, OAuth tokens and client secret), in one
// transaction. Its tools stay as rows but every tool query hides them (liveSourceClause).
func (s *MCPServerServiceImpl) Delete(ctx context.Context, id uuid.UUID) error {
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, err := s.servers.GetForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if server.SecretID != nil {
			secretID := *server.SecretID
			server.SecretID = nil
			if err := s.servers.Update(ctx, tx, server); err != nil {
				return err
			}
			if err := s.secrets.Delete(ctx, tx, secretID); err != nil {
				return err
			}
		}
		if s.oauth != nil {
			// Soft delete keeps the row, so the OAuth tokens and client secret are purged here, not by the cascade.
			if err := s.oauth.Purge(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := s.servers.SoftDelete(ctx, tx, id); err != nil {
			return err
		}
		if err := s.agents.DeleteForSource(ctx, tx, server.SourceID); err != nil {
			return err
		}
		return s.record(ctx, tx, auditActionServerDeleted, server, nil)
	})
}

// record writes one audit row in the step's transaction; a failed write fails the step.
func (s *MCPServerServiceImpl) record(ctx context.Context, tx pgx.Tx, action string, server mcpmodel.Server, extra map[string]any) error {
	metadata := map[string]any{metaServerID: server.ID.String(), metaSlug: server.Slug}
	for key, value := range extra {
		metadata[key] = value
	}
	return s.audit.Record(ctx, tx, audit.Event{Actor: actorOf(ctx), Action: action, TargetType: auditTargetServer, TargetID: server.ID.String(), Metadata: metadata})
}

// actorOf names the signed-in user (RequireSession puts it in ctx); work without one is the system's.
func actorOf(ctx context.Context) string {
	if user, ok := authmiddleware.UserFromContext(ctx); ok {
		return actor.UserPrefix + user.ID.String()
	}
	return audit.ActorSystem
}
