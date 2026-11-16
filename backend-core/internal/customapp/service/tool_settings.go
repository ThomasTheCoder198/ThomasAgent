package service

import (
	"context"
	stderrors "errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	mcpmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

// Request fields the operator's settings calls report errors on.
const (
	fieldBody      = "body"
	fieldPolicy    = "policy"
	fieldPublic    = "public"
	fieldReviewed  = "reviewed"
	fieldSourceIDs = "sourceIds"
	fieldCursor    = "cursor"
)

func validPolicy(p appmodel.Policy) bool {
	return p == appmodel.PolicyAuto || p == appmodel.PolicyAsk || p == appmodel.PolicyOff
}

// UpdateTool applies the operator's choice to one tool of a live app, MCP server or Composio source. An App's row is
// locked so the change cannot interleave with an activation narrowing the same tool (R16); `public` needs the author's
// consent in the active manifest (R7). An MCP or Composio tool follows updateExternalTool. A value that is already set
// changes nothing and audits nothing.
func (s *AppServiceImpl) UpdateTool(ctx context.Context, toolID uuid.UUID, in appmodel.ToolUpdate) (appmodel.ToolView, error) {
	if in.Policy == nil && in.Public == nil && in.Reviewed == nil {
		return appmodel.ToolView{}, errors.FieldError(fieldBody, errors.FieldCodeRequired)
	}
	if in.Policy != nil && !validPolicy(*in.Policy) {
		return appmodel.ToolView{}, errors.FieldError(fieldPolicy, errors.FieldCodeInvalid)
	}
	if in.Reviewed != nil && !*in.Reviewed {
		return appmodel.ToolView{}, errors.FieldError(fieldReviewed, errors.FieldCodeInvalid) // there is no way to un-review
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
	found, err := s.tools.Get(ctx, tx, toolID)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	if found.Kind.External() {
		return s.updateExternalTool(ctx, tx, toolID, in)
	}
	return s.updateAppTool(ctx, tx, toolID, in)
}

// updateAppTool is the PATCH of an App tool; there is nothing to review in a manifest, so `reviewed` is refused.
func (s *AppServiceImpl) updateAppTool(ctx context.Context, tx pgx.Tx, toolID uuid.UUID, in appmodel.ToolUpdate) (appmodel.ToolView, error) {
	if in.Reviewed != nil {
		return appmodel.ToolView{}, errors.FieldError(fieldReviewed, errors.FieldCodeNotSupportedForSource)
	}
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

// updateExternalTool is the PATCH of an MCP or Composio tool. The tool row is locked, so a sync of its server cannot
// interleave and let a review confirm a definition the operator has not seen (R6). Any policy PATCH confirms the tool
// like `reviewed` does; `public` is refused because those tools never reach the widget (R14).
func (s *AppServiceImpl) updateExternalTool(ctx context.Context, tx pgx.Tx, toolID uuid.UUID, in appmodel.ToolUpdate) (appmodel.ToolView, error) {
	if in.Public != nil && *in.Public {
		return appmodel.ToolView{}, errors.FieldError(fieldPublic, errors.FieldCodeNotSupportedForSource)
	}
	row, err := s.tools.GetExternalForUpdate(ctx, tx, toolID)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	next, err := s.applyExternalUpdate(ctx, tx, row.Tool, in)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	row.Tool = next
	return s.externalView(ctx, tx, row)
}

// applyExternalUpdate writes the policy change and the review confirmation and returns the tool as stored.
func (s *AppServiceImpl) applyExternalUpdate(ctx context.Context, tx pgx.Tx, tool appmodel.Tool, in appmodel.ToolUpdate) (appmodel.Tool, error) {
	next := tool
	if in.Policy != nil && *in.Policy != tool.Policy {
		next.Policy = *in.Policy
		if err := s.setExternalPolicy(ctx, tx, tool, next); err != nil {
			return appmodel.Tool{}, err
		}
	}
	if in.Policy != nil || in.Reviewed != nil {
		via := viaReviewed
		if in.Reviewed == nil {
			via = viaPolicy
		}
		cleared, err := s.confirmExternal(ctx, tx, tool.ID, via)
		if err != nil {
			return appmodel.Tool{}, err
		}
		next.NeedsReview = next.NeedsReview && !cleared
	}
	return next, nil
}

// setExternalPolicy stores the operator's new policy and audits the change.
func (s *AppServiceImpl) setExternalPolicy(ctx context.Context, tx pgx.Tx, before, after appmodel.Tool) error {
	if err := s.tools.Update(ctx, tx, after); err != nil {
		return err
	}
	meta := map[string]any{metaToolID: before.ID.String(), metaFrom: string(before.Policy), metaTo: string(after.Policy), metaReason: reasonOperator}
	return s.record(ctx, tx, auditActionPolicyChanged, auditTargetTool, before.ID.String(), meta)
}

// confirmExternal clears a pending review and audits it; a tool that was not waiting changes nothing and audits nothing.
func (s *AppServiceImpl) confirmExternal(ctx context.Context, tx pgx.Tx, toolID uuid.UUID, via string) (bool, error) {
	cleared, err := s.tools.MarkReviewed(ctx, tx, toolID)
	if err != nil || !cleared {
		return false, err
	}
	meta := map[string]any{metaToolID: toolID.String(), metaVia: via}
	return true, s.record(ctx, tx, auditActionToolReviewed, auditTargetTool, toolID.String(), meta)
}

// externalView names the tool the way the toolset will: names are computed over every tool of the server, so a
// collision is settled the same way in a list and here.
func (s *AppServiceImpl) externalView(ctx context.Context, tx pgx.Tx, row appmodel.ExternalToolRow) (appmodel.ToolView, error) {
	if row.Kind == appmodel.SourceKindComposio {
		return appmodel.ToolView{Tool: row.Tool, ModelName: row.Name, External: &row}, nil // R3: verbatim
	}
	siblings, err := s.tools.ListBySourceWithDetails(ctx, tx, row.SourceID)
	if err != nil {
		return appmodel.ToolView{}, err
	}
	names := make([]string, 0, len(siblings))
	for _, sibling := range siblings {
		names = append(names, sibling.Name)
	}
	return appmodel.ToolView{Tool: row.Tool, ModelName: mcpmodel.ModelToolNames(row.ServerSlug, names)[row.Name], External: &row}, nil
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
	count, err := s.countSourceTools(ctx, tx, ids)
	if err != nil {
		return err
	}
	if count > s.maxTools {
		return errors.FieldError(fieldSourceIDs, errors.FieldCodeTooManyTools)
	}
	return nil
}

func (s *AppServiceImpl) countSourceTools(ctx context.Context, db postgres.DBTX, ids []uuid.UUID) (int, error) {
	if len(ids) == 0 {
		return s.kbToolCount(), nil
	}
	offered, err := s.sources.OfferedForSources(ctx, db, ids)
	if err != nil {
		return 0, err
	}
	external, err := s.sources.OfferedExternalForSources(ctx, db, ids)
	if err != nil {
		return 0, err
	}
	return s.kbToolCount() + len(offered) + len(external), nil
}

func (s *AppServiceImpl) PreviewAgentSources(ctx context.Context, agentID uuid.UUID, sourceIDs []uuid.UUID) (appmodel.AgentSources, error) {
	if _, err := s.agents.Get(ctx, agentID); err != nil {
		return appmodel.AgentSources{}, err
	}
	ids := uniqueIDs(sourceIDs)
	var count int
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		if err := s.validatePreviewSources(ctx, tx, ids); err != nil {
			return err
		}
		var err error
		count, err = s.countSourceTools(ctx, tx, ids)
		return err
	})
	return appmodel.AgentSources{SourceIDs: ids, ToolCount: count, MaxTools: s.maxTools}, err
}

func (s *AppServiceImpl) validatePreviewSources(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	states, err := s.sources.SourceStates(ctx, tx, ids)
	if err != nil {
		return err
	}
	if len(states) != len(ids) {
		return errors.FieldError(fieldSourceIDs, errors.FieldCodeInvalid)
	}
	for _, state := range states {
		if !state.Live {
			return errors.ErrAppNotFound
		}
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
		count, err := s.countSourceTools(ctx, tx, ids)
		if err != nil {
			return err
		}
		out = appmodel.AgentSources{SourceIDs: append([]uuid.UUID{}, ids...), ToolCount: count, MaxTools: s.maxTools}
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

// OfferedExternalTools lists the MCP tools the Agent's enabled servers offer the model right now. Names are settled over
// every tool of the server, as the operator's tool list does, so a tool keeps its name when a sibling is filtered out.
func (s *AppServiceImpl) OfferedExternalTools(ctx context.Context, agentID uuid.UUID) ([]appmodel.OfferedExternalTool, error) {
	var out []appmodel.OfferedExternalTool
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = s.sources.OfferedExternalForAgent(ctx, tx, agentID)
		return err
	})
	if err != nil {
		return nil, err
	}
	names := map[string]map[string]string{}
	offered := out[:0]
	for i := range out {
		tool := &out[i]
		if tool.Kind == appmodel.SourceKindComposio {
			// R3: a Composio meta tool keeps its own name, whose descriptions refer to each other by it. A name the
			// provider would refuse is not offered (the sync already leaves such names out; this guards stored rows).
			if !composiomodel.ValidToolName(tool.Name) {
				continue
			}
			tool.ModelName, tool.SiblingNames = tool.Name, nil
			offered = append(offered, *tool)
			continue
		}
		bySlug, ok := names[tool.ServerSlug]
		if !ok {
			bySlug = mcpmodel.ModelToolNames(tool.ServerSlug, tool.SiblingNames)
			names[tool.ServerSlug] = bySlug
		}
		tool.ModelName, tool.SiblingNames = bySlug[tool.Name], nil
		offered = append(offered, *tool)
	}
	return offered, nil
}

// ListToolCalls returns one page of the org's audited tool calls, newest first.
func (s *AppServiceImpl) ListToolCalls(ctx context.Context, q appmodel.ToolCallQuery) (pagination.Page[appmodel.ToolCallRow], error) {
	var after *appmodel.ToolCallPosition
	if q.Params.Cursor != "" {
		at, id, err := pagination.DecodeTime(q.Params.Cursor)
		if err != nil {
			return pagination.Page[appmodel.ToolCallRow]{}, err
		}
		parsed, err := uuid.Parse(id)
		if err != nil {
			return pagination.Page[appmodel.ToolCallRow]{}, errors.FieldError(pagination.QueryCursor, errors.FieldCodeInvalid)
		}
		after = &appmodel.ToolCallPosition{At: at, ID: parsed}
	}
	var page pagination.Page[appmodel.ToolCallRow]
	err := s.tx.WithTransaction(ctx, func(tx pgx.Tx) error {
		rows, err := s.calls.List(ctx, tx, q.AppID, after, q.Params.Fetch())
		if err != nil {
			return err
		}
		page = pagination.Trim(rows, q.Params, func(r appmodel.ToolCallRow) string { return pagination.EncodeTime(r.At, r.ID.String()) })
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
