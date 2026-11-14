// Package service holds the MCP server's business rules: the operator's key registry here, authentication and limits
// for MCP calls beside it.
package service

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// AgentReader checks that an Agent exists in the tenant (rule 2: declared by the consumer; the agent lookup answers
// AGENT_NOT_FOUND for another org's id).
type AgentReader interface {
	Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error)
}

// TxRunner opens the transaction a write runs in; postgres.Transactor implements it.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// AuditWriter records an audit row in the caller's transaction; audit.Writer implements it.
type AuditWriter interface {
	Record(ctx context.Context, db postgres.DBTX, e audit.Event) error
}

// MCPKeyService is the operator's key registry: an Agent has many keys, each a separate credential with its own
// limits that can be revoked without touching the others.
type MCPKeyService interface {
	// List pages the Agent's keys newest first with today's calls and spend.
	List(ctx context.Context, agentID uuid.UUID, params pagination.Params) (pagination.Page[model.KeyView], error)
	// Create returns the new key and its secret, which nothing stores and nothing returns again.
	Create(ctx context.Context, agentID uuid.UUID, in model.KeyInput) (model.KeyView, string, error)
	Update(ctx context.Context, agentID, keyID uuid.UUID, patch model.KeyPatch) (model.KeyView, error)
	// Revoke is idempotent: a key already revoked keeps its first revocation time.
	Revoke(ctx context.Context, agentID, keyID uuid.UUID) (model.KeyView, error)
}

// MCPKeyServiceParams groups the collaborators of NewMCPKeyService; Random is crypto/rand.Reader and Now is time.Now in
// production.
type MCPKeyServiceParams struct {
	DB     postgres.DBTX
	Tx     TxRunner
	Keys   repository.KeyRepo
	Agents AgentReader
	Audit  AuditWriter
	Cfg    config.MCPServerConfig
	Random io.Reader
	Now    func() time.Time
}

type MCPKeyServiceImpl struct{ MCPKeyServiceParams }

func NewMCPKeyService(params MCPKeyServiceParams) MCPKeyService {
	return &MCPKeyServiceImpl{params}
}

// requireOrg returns the org in ctx. The platform tenant owns no keys (a CHECK refuses them); answering
// AGENT_NOT_FOUND keeps it indistinguishable from an org without that Agent.
func requireOrg(ctx context.Context) error {
	id, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if id == tenant.PlatformID {
		return errors.ErrAgentNotFound
	}
	return nil
}

func (s *MCPKeyServiceImpl) List(ctx context.Context, agentID uuid.UUID, params pagination.Params) (pagination.Page[model.KeyView], error) {
	if err := requireOrg(ctx); err != nil {
		return pagination.Page[model.KeyView]{}, err
	}
	var at *time.Time
	var afterID string
	if params.Cursor != "" {
		parsed, id, err := decodeKeyCursor(params.Cursor)
		if err != nil {
			return pagination.Page[model.KeyView]{}, err
		}
		at, afterID = &parsed, id
	}
	if _, err := s.Agents.Get(ctx, agentID); err != nil {
		return pagination.Page[model.KeyView]{}, errors.Normalize(err)
	}
	keys, err := s.Keys.ListByAgent(ctx, s.DB, agentID, at, afterID, params.Fetch())
	if err != nil {
		return pagination.Page[model.KeyView]{}, errors.Normalize(err)
	}
	page := pagination.Trim(keys, params, func(k model.Key) string { return pagination.EncodeTime(k.CreatedAt, k.ID.String()) })
	views, err := s.views(ctx, page.Items)
	if err != nil {
		return pagination.Page[model.KeyView]{}, err
	}
	return pagination.Page[model.KeyView]{Items: views, NextCursor: page.NextCursor}, nil
}

// decodeKeyCursor reads a keys cursor; its id is a key id, which core generated, never client text.
func decodeKeyCursor(cursor string) (time.Time, string, error) {
	at, id, err := pagination.DecodeTime(cursor)
	if err != nil {
		return time.Time{}, "", err
	}
	if _, err := uuid.Parse(id); err != nil {
		return time.Time{}, "", errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
	}
	return at, id, nil
}

func (s *MCPKeyServiceImpl) Create(ctx context.Context, agentID uuid.UUID, in model.KeyInput) (model.KeyView, string, error) {
	if err := requireOrg(ctx); err != nil {
		return model.KeyView{}, "", err
	}
	now := s.Now()
	if err := model.NormalizeInput(&in, now, s.Cfg.KeyNameMaxRunes); err != nil {
		return model.KeyView{}, "", err
	}
	if !s.Cfg.Enabled {
		return model.KeyView{}, "", errors.ErrMCPServerDisabled
	}
	secret, prefix, err := model.NewSecret(s.Random)
	if err != nil {
		return model.KeyView{}, "", errors.ErrInternalError.WithCause(err)
	}
	var created model.Key
	err = s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		// Locking the Agent row makes the count and the insert one step, so two creates cannot both pass the limit.
		if err := s.Keys.LockAgent(ctx, tx, agentID); err != nil {
			return err
		}
		active, err := s.Keys.CountActive(ctx, tx, agentID)
		if err != nil {
			return err
		}
		if active >= s.Cfg.MaxKeysPerAgent {
			return errors.ErrMCPKeyLimitReached
		}
		key := model.Key{ID: uuid.New(), AgentID: agentID, Name: in.Name, Prefix: prefix,
			RatePerMinute: in.RatePerMinute, DailyCapUSD: in.DailyCapUSD, ExpiresAt: in.ExpiresAt}
		if created, err = s.Keys.Insert(ctx, tx, key, model.HashSecret(secret)); err != nil {
			return err
		}
		// The audit row names the Agent only: neither the secret nor its hash nor the key's name reaches it.
		return s.Audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: auditActionCreated, TargetType: auditTargetKey,
			TargetID: created.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String()}})
	})
	if err != nil {
		return model.KeyView{}, "", errors.Normalize(err)
	}
	// A key that was never used has no calls or spend to look up.
	return model.KeyView{Key: created, Status: created.Status(now)}, secret, nil
}

func (s *MCPKeyServiceImpl) Update(ctx context.Context, agentID, keyID uuid.UUID, patch model.KeyPatch) (model.KeyView, error) {
	if err := requireOrg(ctx); err != nil {
		return model.KeyView{}, err
	}
	var saved model.Key
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.Keys.Get(ctx, tx, agentID, keyID, true)
		if err != nil {
			return err
		}
		next, err := current.ApplyPatch(patch, s.Now(), s.Cfg.KeyNameMaxRunes)
		if err != nil {
			return err
		}
		if saved, err = s.Keys.Update(ctx, tx, next); err != nil {
			return err
		}
		return s.Audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: auditActionUpdated, TargetType: auditTargetKey,
			TargetID: saved.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String(), auditFieldChanged: model.ChangedFields(current, saved)}})
	})
	if err != nil {
		return model.KeyView{}, errors.Normalize(err)
	}
	return s.view(ctx, saved)
}

func (s *MCPKeyServiceImpl) Revoke(ctx context.Context, agentID, keyID uuid.UUID) (model.KeyView, error) {
	if err := requireOrg(ctx); err != nil {
		return model.KeyView{}, err
	}
	var saved model.Key
	err := s.Tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		current, err := s.Keys.Get(ctx, tx, agentID, keyID, true)
		if err != nil {
			return err
		}
		if saved, err = s.Keys.Revoke(ctx, tx, agentID, keyID); err != nil {
			return err
		}
		if current.RevokedAt != nil {
			return nil // already revoked: nothing changed, so nothing to audit
		}
		return s.Audit.Record(ctx, tx, audit.Event{Actor: auditActorOwner, Action: auditActionRevoked, TargetType: auditTargetKey,
			TargetID: saved.ID.String(), Metadata: map[string]any{auditFieldAgentID: agentID.String()}})
	})
	if err != nil {
		return model.KeyView{}, errors.Normalize(err)
	}
	return s.view(ctx, saved)
}

func (s *MCPKeyServiceImpl) view(ctx context.Context, key model.Key) (model.KeyView, error) {
	views, err := s.views(ctx, []model.Key{key})
	if err != nil {
		return model.KeyView{}, err
	}
	return views[0], nil
}

// views adds the derived fields with one usage query for all keys. "Today" is the UTC day, like every budget in core.
func (s *MCPKeyServiceImpl) views(ctx context.Context, keys []model.Key) ([]model.KeyView, error) {
	now := s.Now().UTC()
	ids := make([]uuid.UUID, 0, len(keys))
	for _, k := range keys {
		ids = append(ids, k.ID)
	}
	usage, err := s.Keys.UsageToday(ctx, s.DB, ids, time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, errors.Normalize(err)
	}
	views := make([]model.KeyView, 0, len(keys))
	for _, k := range keys {
		u := usage[k.ID]
		views = append(views, model.KeyView{Key: k, Status: k.Status(now), CallsToday: u.Calls, SpendTodayUSD: u.SpendUSD})
	}
	return views, nil
}
