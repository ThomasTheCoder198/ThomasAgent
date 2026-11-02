package service

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// ToolLister connects to a server with its auth and lists every page of tools/list. It runs outside any transaction:
// a slow server must never hold a database connection.
type ToolLister interface {
	ListTools(ctx context.Context, server mcpmodel.Server) ([]mcpx.Tool, error)
}

// ToolStore is the shared tools table as the sync uses it (owned by customapp/repository, index R1).
type ToolStore interface {
	ListBySourceWithDetails(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error)
	UpsertExternal(ctx context.Context, db postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error)
}

// MCPSyncService probes an MCP server and keeps its stored tools in step with what it lists (R6).
type MCPSyncService interface {
	// Detail is the server with its stored tools.
	Detail(ctx context.Context, id uuid.UUID) (mcpmodel.ServerDetail, error)
	// Test connects and lists with the server's auth and writes only the health fields; a failure is an answer.
	Test(ctx context.Context, id uuid.UUID) (mcpmodel.TestResult, error)
	// Refresh lists every page, then stores new tools, flags changed ones for review and marks missing ones, in one
	// transaction. A failed probe records the health status and returns the error.
	Refresh(ctx context.Context, id uuid.UUID) (mcpmodel.ServerDetail, error)
}

// OAuthDiscoverer learns a server's authorization server after it answered "authorization required" (OD-1);
// OAuthService implements it.
type OAuthDiscoverer interface {
	Discover(ctx context.Context, server mcpmodel.Server) error
}

type MCPSyncServiceImpl struct {
	servers ServerRepository
	tools   ToolStore
	lister  ToolLister
	tx      TxRunner
	audit   AuditWriter
	now     func() time.Time
	oauth   OAuthDiscoverer
}

// SyncOption adds an optional collaborator to the sync.
type SyncOption func(*MCPSyncServiceImpl)

// WithOAuthDiscovery makes a probe of an OAuth server that answers "authorization required" discover (and store) its
// authorization server before the failure is recorded.
func WithOAuthDiscovery(discoverer OAuthDiscoverer) SyncOption {
	return func(s *MCPSyncServiceImpl) { s.oauth = discoverer }
}

func NewMCPSyncService(servers ServerRepository, tools ToolStore, lister ToolLister, tx TxRunner, auditWriter AuditWriter, now func() time.Time, opts ...SyncOption) MCPSyncService {
	s := &MCPSyncServiceImpl{servers: servers, tools: tools, lister: lister, tx: tx, audit: auditWriter, now: now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// listTools lists the server's tools. An OAuth server that refuses with MCP_AUTH_REQUIRED is then discovered: the
// stored metadata is what lets the operator connect it. The probe still fails with the original error, so the status
// becomes auth_required; a discovery failure replaces it, because that is the more useful answer.
func (s *MCPSyncServiceImpl) listTools(ctx context.Context, server mcpmodel.Server) ([]mcpx.Tool, error) {
	tools, err := s.lister.ListTools(ctx, server)
	if err == nil || s.oauth == nil || server.AuthKind != mcpmodel.AuthOAuth || !stderrors.Is(err, errors.ErrMCPAuthRequired) {
		return tools, err
	}
	if discoverErr := s.oauth.Discover(ctx, server); discoverErr != nil {
		return nil, discoverErr
	}
	return nil, err
}

func (s *MCPSyncServiceImpl) Detail(ctx context.Context, id uuid.UUID) (mcpmodel.ServerDetail, error) {
	var detail mcpmodel.ServerDetail
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		server, err := s.servers.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		detail, err = s.detail(ctx, tx, server)
		return err
	})
	return detail, err
}

func (s *MCPSyncServiceImpl) detail(ctx context.Context, tx pgx.Tx, server mcpmodel.Server) (mcpmodel.ServerDetail, error) {
	rows, err := s.tools.ListBySourceWithDetails(ctx, tx, server.SourceID)
	if err != nil {
		return mcpmodel.ServerDetail{}, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	modelNames := mcpmodel.ModelToolNames(server.Slug, names)
	tools := make([]appmodel.ToolView, 0, len(rows))
	for _, row := range rows {
		row.ServerID, row.ServerSlug = server.ID, server.Slug
		tools = append(tools, appmodel.ToolView{Tool: row.Tool, ModelName: modelNames[row.Name], External: &row})
	}
	return mcpmodel.ServerDetail{Server: server, Tools: tools}, nil
}

func (s *MCPSyncServiceImpl) Test(ctx context.Context, id uuid.UUID) (mcpmodel.TestResult, error) {
	server, err := s.read(ctx, id)
	if err != nil {
		return mcpmodel.TestResult{}, err
	}
	tools, err := s.listTools(ctx, server)
	if err != nil {
		code, recordErr := s.recordFailure(ctx, server.ID, err)
		if recordErr != nil {
			return mcpmodel.TestResult{}, recordErr
		}
		return mcpmodel.TestResult{ErrorCode: code}, nil
	}
	if err := s.recordStatus(ctx, server.ID, mcpmodel.StatusOK, ""); err != nil {
		return mcpmodel.TestResult{}, err
	}
	return mcpmodel.TestResult{OK: true, ToolCount: len(tools)}, nil
}

func (s *MCPSyncServiceImpl) Refresh(ctx context.Context, id uuid.UUID) (mcpmodel.ServerDetail, error) {
	server, err := s.read(ctx, id)
	if err != nil {
		return mcpmodel.ServerDetail{}, err
	}
	listed, err := s.listTools(ctx, server)
	if err != nil {
		if _, recordErr := s.recordFailure(ctx, server.ID, err); recordErr != nil {
			return mcpmodel.ServerDetail{}, recordErr
		}
		return mcpmodel.ServerDetail{}, err
	}
	var detail mcpmodel.ServerDetail
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		// The lock orders this sync against another sync, a PATCH and a delete of the same server.
		locked, err := s.servers.GetForUpdate(ctx, tx, id)
		if err != nil {
			return err
		}
		if endpointChanged(server, locked) {
			// The list belongs to the old endpoint; storing it under the new one would mix two servers' tools.
			return errors.ErrConflict.WithMessage("the server changed while it was being refreshed; refresh again")
		}
		if err := s.reconcile(ctx, tx, locked, listed); err != nil {
			return err
		}
		if err := s.servers.UpdateStatus(ctx, tx, id, mcpmodel.StatusUpdate{Status: mcpmodel.StatusOK, CheckedAt: s.now()}); err != nil {
			return err
		}
		// Read again for the new status, check time and tool count.
		fresh, err := s.servers.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		detail, err = s.detail(ctx, tx, fresh)
		return err
	})
	return detail, err
}

func endpointChanged(before, after mcpmodel.Server) bool {
	sameSecret := (before.SecretID == nil) == (after.SecretID == nil) && (before.SecretID == nil || *before.SecretID == *after.SecretID)
	return before.URL != after.URL || before.Transport != after.Transport || before.AuthKind != after.AuthKind ||
		before.HeaderName != after.HeaderName || !sameSecret
}

func (s *MCPSyncServiceImpl) read(ctx context.Context, id uuid.UUID) (mcpmodel.Server, error) {
	var server mcpmodel.Server
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		server, err = s.servers.Get(ctx, tx, id)
		return err
	})
	return server, err
}

// recordFailure stores the health a failed probe implies and returns the catalog code. A probe the caller abandoned
// proves nothing about the server, so it records nothing.
func (s *MCPSyncServiceImpl) recordFailure(ctx context.Context, id uuid.UUID, cause error) (string, error) {
	status, code := mcpmodel.StatusForError(cause)
	if ctx.Err() != nil {
		return code, cause
	}
	return code, s.recordStatus(ctx, id, status, code)
}

// recordStatus writes the health in its own transaction, so it survives the failure of the step that caused it.
func (s *MCPSyncServiceImpl) recordStatus(ctx context.Context, id uuid.UUID, status mcpmodel.Status, code string) error {
	detached := context.WithoutCancel(ctx) // a client that hung up must not stop the status from being recorded
	return s.tx.WithTransaction(detached, func(tx pgx.Tx) error {
		return s.servers.UpdateStatus(detached, tx, id, mcpmodel.StatusUpdate{Status: status, LastErrorCode: code, CheckedAt: s.now()})
	})
}

// reconcile applies the listed tools to the stored ones (R6). A tool whose fingerprint did not change and that is
// not missing is not written at all, so a repeated sync leaves no trace.
func (s *MCPSyncServiceImpl) reconcile(ctx context.Context, tx pgx.Tx, server mcpmodel.Server, listed []mcpx.Tool) error {
	stored, err := s.tools.ListBySourceWithDetails(ctx, tx, server.SourceID)
	if err != nil {
		return err
	}
	byName := make(map[string]appmodel.ExternalToolRow, len(stored))
	for _, row := range stored {
		byName[row.Name] = row
	}
	seen := make(map[string]bool, len(listed))
	for _, tool := range listed {
		if tool.Name == "" || seen[tool.Name] {
			continue // a nameless tool cannot be called, and a repeated name is one tool
		}
		seen[tool.Name] = true
		if err := s.syncTool(ctx, tx, server, byName, tool); err != nil {
			return err
		}
	}
	return s.markMissing(ctx, tx, server, stored, seen)
}

// markMissing flags the stored tools the list no longer has. A tool that is already missing is left alone, so an
// outage-free run of identical syncs reports it once.
func (s *MCPSyncServiceImpl) markMissing(ctx context.Context, tx pgx.Tx, server mcpmodel.Server, stored []appmodel.ExternalToolRow, seen map[string]bool) error {
	for _, row := range stored {
		if seen[row.Name] || row.Missing {
			continue
		}
		row.Missing = true
		if _, err := s.tools.UpsertExternal(ctx, tx, row); err != nil {
			return err
		}
		if err := s.recordTool(ctx, tx, auditActionToolMissing, server, row.ID, row.Name, row.Fingerprint); err != nil {
			return err
		}
	}
	return nil
}

func (s *MCPSyncServiceImpl) syncTool(ctx context.Context, tx pgx.Tx, server mcpmodel.Server, byName map[string]appmodel.ExternalToolRow, tool mcpx.Tool) error {
	fingerprint, err := mcpx.Fingerprint(tool)
	if err != nil {
		return err
	}
	annotations, err := marshalAnnotations(tool.Annotations)
	if err != nil {
		return err
	}
	existing, found := byName[tool.Name]
	if found && existing.Fingerprint == fingerprint && !existing.Missing {
		return nil
	}
	row := appmodel.ExternalToolRow{Description: tool.Description, InputSchema: tool.InputSchema, Annotations: annotations}
	row.Tool = appmodel.Tool{ID: uuid.New(), SourceID: server.SourceID, Name: tool.Name, Policy: mcpmodel.DefaultPolicy(tool.Annotations),
		Fingerprint: fingerprint, Kind: appmodel.SourceKindMCP}
	action := auditActionToolDiscovered
	if found {
		row.ID, row.Policy, row.Public = existing.ID, existing.Policy, existing.Public
		// A changed definition stays flagged until the operator confirms it, even if a later sync lists it unchanged.
		row.NeedsReview = existing.NeedsReview || existing.Fingerprint != fingerprint
		if existing.Fingerprint != fingerprint {
			action = auditActionToolChanged
		}
	}
	stored, err := s.tools.UpsertExternal(ctx, tx, row)
	if err != nil {
		return err
	}
	return s.recordTool(ctx, tx, action, server, stored.ID, tool.Name, fingerprint)
}

func marshalAnnotations(a *mcpx.ToolAnnotations) (json.RawMessage, error) {
	if a == nil {
		return nil, nil
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return nil, errors.ErrMCPResponseInvalid
	}
	return raw, nil
}

// recordTool writes one audit row of a sync. The metadata names the server, the tool and its fingerprint, never the
// description or schema: those are the server's words and can be large.
func (s *MCPSyncServiceImpl) recordTool(ctx context.Context, tx pgx.Tx, action string, server mcpmodel.Server, toolID uuid.UUID, name, fingerprint string) error {
	metadata := map[string]any{metaServerID: server.ID.String(), metaTool: name, metaFingerprint: fingerprint}
	return s.audit.Record(ctx, tx, audit.Event{Actor: actorOf(ctx), Action: action, TargetType: auditTargetTool, TargetID: toolID.String(), Metadata: metadata})
}
