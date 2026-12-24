package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/actor"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/requestid"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

// Fallback actors. ActorOwner is an operator or member action, ActorSystem work no one signed in for (jobs, syncs);
// Record replaces either with the signed-in user.
const (
	ActorOwner  = "owner"
	ActorSystem = "system"
)

// Event.Actor is the fallback for system work. When ctx carries a signed-in user (platform/actor), Record writes
// that user instead, so no call site names the person (plan RBAC D6).
type Event struct {
	Actor      string
	Action     string
	TargetType string
	TargetID   string
	TenantID   string
	Metadata   map[string]any
}

func Record(ctx context.Context, db postgres.DBTX, e Event) error {
	tenantID, err := tenant.ID(ctx)
	if err != nil {
		return err
	}
	if signedIn, ok := actor.FromContext(ctx); ok {
		e.Actor = signedIn
	}
	if e.Metadata == nil {
		e.Metadata = map[string]any{}
	}
	meta, err := json.Marshal(e.Metadata)
	if err != nil {
		return fmt.Errorf("marshal audit metadata: %w", err)
	}

	_, err = db.Exec(ctx, `INSERT INTO audit_events (tenant_id, actor, action, target_type, target_id, metadata, request_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, tenantID, e.Actor, e.Action, e.TargetType, e.TargetID, meta, requestid.FromContext(ctx))
	if err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}
	return nil
}

// Writer is Record as a value, for services that declare a one-method AuditWriter port (rule 2).
type Writer struct{}

func NewWriter() Writer { return Writer{} }

func (Writer) Record(ctx context.Context, db postgres.DBTX, e Event) error { return Record(ctx, db, e) }
