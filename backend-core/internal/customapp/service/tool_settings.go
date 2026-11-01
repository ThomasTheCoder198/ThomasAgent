package service

import (
	"context"
	stderrors "errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

// Request fields the operator's settings calls report errors on.
const (
	fieldBody      = "body"
	fieldPolicy    = "policy"
	fieldPublic    = "public"
	fieldSourceIDs = "sourceIds"
	fieldCursor    = "cursor"
)

func validPolicy(p appmodel.Policy) bool {
	return p == appmodel.PolicyAuto || p == appmodel.PolicyAsk || p == appmodel.PolicyOff
}

// UpdateTool applies the operator's choice to one tool of a live app. The app row is locked so the change cannot
// interleave with an activation narrowing the same tool (R16); `public` needs the author's consent in the active
// manifest (R7). A value that is already set changes nothing and audits nothing.
func (s *AppServiceImpl) UpdateTool(ctx context.Context, toolID uuid.UUID, in appmodel.ToolUpdate) (appmodel.ToolView, error) {
	if in.Policy == nil && in.Public == nil {
		return appmodel.ToolView{}, errors.FieldError(fieldBody, errors.FieldCodeRequired)
	}
	if in.Policy != nil && !validPolicy(*in.Policy) {
		return appmodel.ToolView{}, errors.FieldError(fieldPolicy, errors.FieldCodeInvalid)
	}
	var view appmodel.ToolView
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		view, err = s.updateTool(ctx, tx, toolID, in)
		return err
	})
	return view, err
}

func (s *AppServiceImpl) updateTool(ctx context.Context, tx pgx.Tx, toolID uuid.UUID, in appmodel.ToolUpdate) (appmodel.ToolView, error) {
	tool, app, err := s.lockToolApp(ctx, tx, toolID)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	def, err := s.activeDef(ctx, tx, app, tool.Name)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	if in.Public != nil && *in.Public && (def == nil || !def.Public) {
		return appmodel.ToolView{}, errors.FieldError(fieldPublic, errors.FieldCodeNotPublicInManifest)
	}
	next, err := s.applyToolUpdate(ctx, tx, tool, in)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	return appmodel.ToolView{Tool: next, Def: def, ModelName: appmodel.ModelToolName(app.Slug, next.Name), ManifestPublic: def != nil && def.Public}, nil
}

// lockToolApp finds the tool and its live app, locks the app row and reads the tool again under the lock. A tool
// whose app is gone (deleted, or a source kind without apps) is not found.
func (s *AppServiceImpl) lockToolApp(ctx context.Context, tx pgx.Tx, toolID uuid.UUID) (appmodel.Tool, appmodel.App, error) {
	tool, err := s.tools.Get(ctx, tx, toolID)
	if err != nil {
		return appmodel.Tool{}, appmodel.App{}, err
	}
	app, err := s.apps.GetBySource(ctx, tx, tool.SourceID)
	if err == nil {
		app, err = s.apps.GetForUpdate(ctx, tx, app.ID)
	}
	if err != nil {
		return appmodel.Tool{}, appmodel.App{}, toolGone(err)
	}
	tool, err = s.tools.Get(ctx, tx, toolID)
	return tool, app, err
}

// toolGone keeps a vanished app a missing tool: the app was deleted between the two reads.
func toolGone(err error) error {
	if stderrors.Is(err, errors.ErrAppNotFound) {
		return errors.ErrToolNotFound
	}
	return err
}

// applyToolUpdate writes the changed fields and one audit row for each.
func (s *AppServiceImpl) applyToolUpdate(ctx context.Context, tx pgx.Tx, tool appmodel.Tool, in appmodel.ToolUpdate) (appmodel.Tool, error) {
	next := tool
	var audits []func() error
	if in.Policy != nil && *in.Policy != tool.Policy {
		next.Policy = *in.Policy
		meta := map[string]any{metaToolID: tool.ID.String(), metaFrom: string(tool.Policy), metaTo: string(next.Policy), metaReason: reasonOperator}
		audits = append(audits, func() error {
			return s.record(ctx, tx, auditActionPolicyChanged, auditTargetTool, tool.ID.String(), meta)
		})
	}
	if in.Public != nil && *in.Public != tool.Public {
		next.Public = *in.Public
		meta := map[string]any{metaToolID: tool.ID.String(), metaFrom: tool.Public, metaTo: next.Public, metaReason: reasonOperator}
		audits = append(audits, func() error {
			return s.record(ctx, tx, auditActionPublicChanged, auditTargetTool, tool.ID.String(), meta)
		})
	}
	if next == tool {
		return tool, nil
	}
	if err := s.tools.Update(ctx, tx, next); err != nil {
		return appmodel.Tool{}, err
	}
	for _, write := range audits {
		if err := write(); err != nil {
			return appmodel.Tool{}, err
		}
	}
	return next, nil
}

// activeDef is the tool's definition in the app's active version, or nil when the version no longer declares it.
func (s *AppServiceImpl) activeDef(ctx context.Context, tx pgx.Tx, app appmodel.App, name string) (*appmodel.ToolDef, error) {
	if app.ActiveVersionID == nil {
		return nil, nil
	}
	active, err := s.apps.GetVersion(ctx, tx, app.ID, *app.ActiveVersionID)
	if err != nil {
		return nil, err
	}
	for _, def := range active.Manifest.Tools {
		if def.Name == name {
			return &def, nil
		}
	}
	return nil, nil
}

// SetAgentSources makes sourceIDs the Apps enabled for the Agent (R17). It checks, in this order, that the Agent
// is the org's, that every id is one of the org's tool sources, that none belongs to a deleted app, and that the
// tools they add up to still fit the Agent's cap.
func (s *AppServiceImpl) SetAgentSources(ctx context.Context, agentID uuid.UUID, sourceIDs []uuid.UUID) error {
	if _, err := s.agents.Get(ctx, agentID); err != nil {
		return err
	}
	ids := uniqueIDs(sourceIDs)
	return s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		if err := s.sources.LockAgent(ctx, tx, agentID); err != nil {
			return err
		}
		if err := s.checkSources(ctx, tx, ids); err != nil {
			return err
		}
		if err := s.sources.Replace(ctx, tx, agentID, ids); err != nil {
			return err
		}
		meta := map[string]any{metaAgentID: agentID.String(), metaSources: idStrings(ids)}
		return s.record(ctx, tx, auditActionSourcesChanged, auditTargetAgent, agentID.String(), meta)
	})
}

func (s *AppServiceImpl) checkSources(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	states, err := s.sources.SourceStates(ctx, tx, ids)
	if err != nil {
		return err
	}
	live := make(map[uuid.UUID]bool, len(states))
	for _, state := range states {
		live[state.SourceID] = state.Live
	}
	for _, id := range ids {
		isLive, known := live[id]
		switch {
		case !known:
			return errors.FieldError(fieldSourceIDs, errors.FieldCodeInvalid) // another org's id is indistinguishable from an unknown one
		case !isLive:
			return errors.ErrAppNotFound
		}
	}
	offered, err := s.sources.OfferedForSources(ctx, tx, ids)
	if err != nil {
		return err
	}
	if s.kbToolCount()+len(offered) > s.maxTools {
		return errors.FieldError(fieldSourceIDs, errors.FieldCodeTooManyTools)
	}
	return nil
}

// AgentSources reads back what SetAgentSources stored, with the tool count the cap is checked against.
func (s *AppServiceImpl) AgentSources(ctx context.Context, agentID uuid.UUID) (appmodel.AgentSources, error) {
	if _, err := s.agents.Get(ctx, agentID); err != nil {
		return appmodel.AgentSources{}, err
	}
	var out appmodel.AgentSources
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		ids, err := s.sources.List(ctx, tx, agentID)
		if err != nil {
			return err
		}
		offered := 0
		if len(ids) > 0 {
			tools, err := s.sources.OfferedForSources(ctx, tx, ids)
			if err != nil {
				return err
			}
			offered = len(tools)
		}
		out = appmodel.AgentSources{SourceIDs: append([]uuid.UUID{}, ids...), ToolCount: s.kbToolCount() + offered, MaxTools: s.maxTools}
		return nil
	})
	return out, err
}

// OfferedTools lists the tools the Agent's enabled Apps offer the model right now (R16, R17).
func (s *AppServiceImpl) OfferedTools(ctx context.Context, agentID uuid.UUID) ([]appmodel.OfferedAppTool, error) {
	var out []appmodel.OfferedAppTool
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = s.sources.OfferedForAgent(ctx, tx, agentID)
		return err
	})
	return out, err
}

// ListToolCalls returns one page of the org's audited tool calls. It reads one row more than the page holds to know
// whether another page exists.
func (s *AppServiceImpl) ListToolCalls(ctx context.Context, q appmodel.ToolCallQuery) (appmodel.ToolCallPage, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = s.callsLimit
	}
	limit = min(limit, s.callsMax)
	var after *appmodel.ToolCallPosition
	if q.Cursor != "" {
		pos, ok := appmodel.ParseToolCallCursor(q.Cursor)
		if !ok {
			return appmodel.ToolCallPage{}, errors.FieldError(fieldCursor, errors.FieldCodeInvalid)
		}
		after = &pos
	}
	page := appmodel.ToolCallPage{Limit: limit, Rows: []appmodel.ToolCallRow{}}
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		rows, err := s.calls.List(ctx, tx, q.AppID, after, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[limit-1]
			page.NextCursor = appmodel.ToolCallPosition{At: last.At, ID: last.ID}.EncodeCursor()
		}
		page.Rows = append(page.Rows, rows...)
		return nil
	})
	return page, err
}

// uniqueIDs drops repeats and keeps the first occurrence's order.
func uniqueIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}
