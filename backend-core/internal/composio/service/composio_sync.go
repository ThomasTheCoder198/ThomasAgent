package service

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/toolsync"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// Audit vocabulary of a sync. The actions are toolsync's, shared with MCP (R6, R17): one row per tool found new,
// changed or gone, told apart from MCP by metadata.source.
const (
	auditTargetTool = "tool"

	metaSource      = "source"
	metaTool        = "tool"
	metaFingerprint = "fingerprint"
	// sourceComposio is metadata.source of every Composio audit row of a tool (R17).
	sourceComposio = "composio"

	logToolsDropped = "composio tools dropped"
)

// ToolStore is the shared tools table as the sync uses it (owned by customapp/repository, index R1).
type ToolStore = toolsync.Store

// ToolLister connects to an MCP endpoint and lists every page of tools/list. It runs outside any transaction.
type ToolLister interface {
	ListTools(ctx context.Context, endpoint mcpx.Endpoint) ([]mcpx.Tool, error)
}

// Option adds an optional collaborator to the service.
type Option func(*ComposioServiceImpl)

// WithSync gives the service what Refresh needs: the tools table, a lister for the MCP endpoint and a clock.
func WithSync(tools ToolStore, lister ToolLister, now func() time.Time) Option {
	return func(s *ComposioServiceImpl) { s.tools, s.lister, s.now = tools, lister, now }
}

// WithConnectLinks sets the hosts a connect link may point at and how long it is shown as valid (R13).
func WithConnectLinks(hosts []string, ttl time.Duration) Option {
	return func(s *ComposioServiceImpl) { s.connectHosts, s.connectTTL = hosts, ttl }
}

// RewriteConnect is R13 for the result of COMPOSIO_MANAGE_CONNECTIONS; the run caller applies it to that tool's result.
func (s *ComposioServiceImpl) RewriteConnect(result mcpx.CallResult) (mcpx.CallResult, error) {
	return rewriteConnectResult(result, s.now(), s.connectTTL, s.connectHosts)
}

func (s *ComposioServiceImpl) OpenEndpoint(ctx context.Context) (mcpx.Endpoint, string, error) {
	session, key, err := s.ensure(ctx)
	if err != nil {
		return mcpx.Endpoint{}, "", err
	}
	return endpointOf(session, key), session.ID, nil
}

func (s *ComposioServiceImpl) RenewEndpoint(ctx context.Context, staleRef string) (mcpx.Endpoint, string, error) {
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.connections.GetForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		// Another run may have replaced the dead session while this one waited for the lock: then there is nothing to clear.
		if staleRef == "" || current.SessionID != staleRef {
			return nil
		}
		current.SessionID, current.MCPURL = "", ""
		return s.connections.UpdateSettings(ctx, tx, current)
	})
	if err != nil {
		return mcpx.Endpoint{}, "", err
	}
	return s.OpenEndpoint(ctx)
}

func (s *ComposioServiceImpl) RecordFailure(ctx context.Context, cause error) {
	s.recordFailure(ctx, cause)
}

// endpointOf is the endpoint of a stored session: Streamable HTTP, with the platform key as x-api-key (REST returns no
// MCP headers, S3). The key is captured for the connection's life, injected at service construction.
func endpointOf(session composiomodel.Session, key string) mcpx.Endpoint {
	return mcpx.Endpoint{URL: session.MCPURL, Transport: mcpx.TransportStreamableHTTP,
		Headers: func(context.Context) (http.Header, error) {
			headers := http.Header{}
			headers.Set(composiomodel.HeaderAPIKey, key)
			return headers, nil
		}}
}

func (s *ComposioServiceImpl) Refresh(ctx context.Context) (composiomodel.SyncResult, error) {
	listed, err := s.listMeta(ctx)
	if err != nil {
		return composiomodel.SyncResult{}, err
	}
	var result composiomodel.SyncResult
	err = s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		// The lock orders this sync against another sync, a settings change and a delete of the same connection.
		connection, err := s.connections.GetForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		if result, err = s.reconcile(ctx, tx, connection, listed); err != nil {
			return err
		}
		return s.connections.UpdateStatus(ctx, tx, composiomodel.StatusOK, "")
	})
	if err != nil {
		return composiomodel.SyncResult{}, err
	}
	if result.Dropped > 0 && s.log != nil {
		s.log.WarnContext(ctx, logToolsDropped, logging.FieldCount, result.Dropped)
	}
	return result, nil
}

// listMeta lists the session's tools. A 404 or 410 from the endpoint means the stored session is dead: it is replaced
// once and the list retried, and a second such answer is the endpoint being unavailable (R12).
func (s *ComposioServiceImpl) listMeta(ctx context.Context) ([]mcpx.Tool, error) {
	endpoint, ref, err := s.OpenEndpoint(ctx)
	if err != nil {
		return nil, err
	}
	tools, err := s.lister.ListTools(ctx, endpoint)
	if err != nil && mcpx.IsSessionGone(err) {
		if endpoint, _, err = s.RenewEndpoint(ctx, ref); err != nil {
			return nil, err
		}
		tools, err = s.lister.ListTools(ctx, endpoint)
	}
	if err != nil {
		failure := composiomodel.FromMCP(err)
		s.recordFailure(ctx, failure)
		return nil, failure
	}
	return tools, nil
}

// reconcile applies the listed tools to the stored ones with the sync MCP uses (R6): the Composio rules are the OD-2
// policy table and the provider name filter (R3).
func (s *ComposioServiceImpl) reconcile(ctx context.Context, tx pgx.Tx, connection composiomodel.Connection, listed []mcpx.Tool) (composiomodel.SyncResult, error) {
	result, err := toolsync.Reconcile(ctx, tx, toolsync.Params{Store: s.tools, SourceID: connection.SourceID, Kind: appmodel.SourceKindComposio,
		DefaultPolicy: func(tool mcpx.Tool) appmodel.Policy { return composiomodel.DefaultPolicy(tool.Name, tool.Annotations) },
		Valid:         composiomodel.ValidToolName,
		Record: func(ctx context.Context, db postgres.DBTX, action string, toolID uuid.UUID, name, fingerprint string) error {
			return s.recordTool(ctx, db, action, toolID, name, fingerprint)
		}}, listed)
	return composiomodel.SyncResult(result), err
}

// recordTool writes one audit row of a sync. The metadata names the tool and its fingerprint, never the description or
// schema: those are Composio's words and can be large.
func (s *ComposioServiceImpl) recordTool(ctx context.Context, tx postgres.DBTX, action string, toolID uuid.UUID, name, fingerprint string) error {
	metadata := map[string]any{metaSource: sourceComposio, metaTool: name, metaFingerprint: fingerprint}
	return s.audit.Record(ctx, tx, audit.Event{Actor: authmiddleware.AuditActorFromContext(ctx), Action: action, TargetType: auditTargetTool, TargetID: toolID.String(), Metadata: metadata})
}
