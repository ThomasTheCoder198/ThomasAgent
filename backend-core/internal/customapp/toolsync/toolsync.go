package toolsync

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// The audit actions of a sync (R6): one row per tool found new, changed or gone. MCP and Composio write the same words.
const (
	ActionDiscovered = "tool.discovered"
	ActionChanged    = "tool.changed"
	ActionMissing    = "tool.missing"
)

// Store is the shared tools table as a sync uses it (owned by customapp/repository, index R1).
type Store interface {
	ListBySourceWithDetails(ctx context.Context, db postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error)
	UpsertExternal(ctx context.Context, db postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error)
}

// Recorder writes the audit row of one sync step in the caller's transaction; a failed write fails the sync.
type Recorder func(ctx context.Context, db postgres.DBTX, action string, toolID uuid.UUID, name, fingerprint string) error

// Params says what to reconcile and what differs between sources.
type Params struct {
	Store    Store
	SourceID uuid.UUID
	Kind     appmodel.SourceKind
	// DefaultPolicy is the policy of a tool seen for the first time (R5, OD-2).
	DefaultPolicy func(mcpx.Tool) appmodel.Policy
	// Valid, when set, refuses names the source cannot offer (Composio, R3); a refused name is counted as dropped.
	Valid  func(name string) bool
	Record Recorder
}

// Result counts what one reconcile did: tools listed, new, changed (now waiting for review), no longer listed, and left
// out because their name is empty or refused.
type Result struct {
	Listed, Discovered, Changed, Missing, Dropped int
}

// Reconcile applies a listing to the stored tools of one source (R6), inside the caller's transaction. A new tool is
// inserted with the default policy; a tool whose fingerprint changed takes the new definition, keeps the operator's
// policy and waits for review; a stored tool the listing no longer has is marked missing. A tool whose fingerprint did
// not change and that is not missing is not written at all, so a repeated sync leaves no trace.
func Reconcile(ctx context.Context, db postgres.DBTX, p Params, listed []mcpx.Tool) (Result, error) {
	var result Result
	stored, err := p.Store.ListBySourceWithDetails(ctx, db, p.SourceID)
	if err != nil {
		return result, err
	}
	byName := make(map[string]appmodel.ExternalToolRow, len(stored))
	for _, row := range stored {
		byName[row.Name] = row
	}
	seen, err := reconcileListed(ctx, db, p, byName, listed, &result)
	if err != nil {
		return result, err
	}
	return result, markMissing(ctx, db, p, stored, seen, &result)
}

// reconcileListed stores every listed tool and returns the names it saw.
func reconcileListed(ctx context.Context, db postgres.DBTX, p Params, byName map[string]appmodel.ExternalToolRow, listed []mcpx.Tool, result *Result) (map[string]bool, error) {
	seen := make(map[string]bool, len(listed))
	for _, tool := range listed {
		if tool.Name == "" || (p.Valid != nil && !p.Valid(tool.Name)) {
			result.Dropped++ // a nameless tool cannot be called, and a refused name cannot be offered
			continue
		}
		if seen[tool.Name] {
			continue // a repeated name is one tool
		}
		seen[tool.Name] = true
		result.Listed++
		action, err := syncTool(ctx, db, p, byName, tool)
		if err != nil {
			return seen, err
		}
		switch action {
		case ActionDiscovered:
			result.Discovered++
		case ActionChanged:
			result.Changed++
		}
	}
	return seen, nil
}

// markMissing flags the stored tools the listing no longer has. A tool that is already missing is left alone, so
// identical syncs report it once.
func markMissing(ctx context.Context, db postgres.DBTX, p Params, stored []appmodel.ExternalToolRow, seen map[string]bool, result *Result) error {
	for _, row := range stored {
		if seen[row.Name] || row.Missing {
			continue
		}
		row.Missing = true
		if _, err := p.Store.UpsertExternal(ctx, db, row); err != nil {
			return err
		}
		if err := p.Record(ctx, db, ActionMissing, row.ID, row.Name, row.Fingerprint); err != nil {
			return err
		}
		result.Missing++
	}
	return nil
}

// syncTool stores one listed tool and returns the audit action it wrote, or "" when nothing changed.
func syncTool(ctx context.Context, db postgres.DBTX, p Params, byName map[string]appmodel.ExternalToolRow, tool mcpx.Tool) (string, error) {
	fingerprint, err := mcpx.Fingerprint(tool)
	if err != nil {
		return "", err
	}
	existing, found := byName[tool.Name]
	if found && existing.Fingerprint == fingerprint && !existing.Missing {
		return "", nil
	}
	annotations, err := marshalAnnotations(tool.Annotations)
	if err != nil {
		return "", err
	}
	row := appmodel.ExternalToolRow{Description: tool.Description, InputSchema: tool.InputSchema, Annotations: annotations}
	row.Tool = appmodel.Tool{ID: uuid.New(), SourceID: p.SourceID, Name: tool.Name, Policy: p.DefaultPolicy(tool), Fingerprint: fingerprint, Kind: p.Kind}
	action := ActionDiscovered
	if found {
		row.ID, row.Policy, row.Public = existing.ID, existing.Policy, existing.Public
		// A changed definition stays flagged until the operator confirms it, even if a later sync lists it unchanged.
		row.NeedsReview = existing.NeedsReview || existing.Fingerprint != fingerprint
		if existing.Fingerprint != fingerprint {
			action = ActionChanged
		}
	}
	stored, err := p.Store.UpsertExternal(ctx, db, row)
	if err != nil {
		return "", err
	}
	return action, p.Record(ctx, db, action, stored.ID, tool.Name, fingerprint)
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
