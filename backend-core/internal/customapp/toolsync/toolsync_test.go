package toolsync_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/toolsync"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

type store struct {
	rows map[string]appmodel.ExternalToolRow
}

func (s *store) ListBySourceWithDetails(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) ([]appmodel.ExternalToolRow, error) {
	var out []appmodel.ExternalToolRow
	for _, row := range s.rows {
		if row.SourceID == sourceID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *store) UpsertExternal(_ context.Context, _ postgres.DBTX, row appmodel.ExternalToolRow) (appmodel.ExternalToolRow, error) {
	if existing, ok := s.rows[row.Name]; ok {
		row.ID, row.Policy, row.Public = existing.ID, existing.Policy, existing.Public
	}
	s.rows[row.Name] = row
	return row, nil
}

type recorded struct{ action, name string }

func newParams(st *store, source uuid.UUID, log *[]recorded) toolsync.Params {
	return toolsync.Params{Store: st, SourceID: source, Kind: appmodel.SourceKindMCP,
		DefaultPolicy: func(tool mcpx.Tool) appmodel.Policy {
			if tool.Name == "danger" {
				return appmodel.PolicyOff
			}
			return appmodel.PolicyAsk
		},
		Record: func(_ context.Context, _ postgres.DBTX, action string, _ uuid.UUID, name, _ string) error {
			*log = append(*log, recorded{action, name})
			return nil
		}}
}

func tool(name, description string) mcpx.Tool {
	return mcpx.Tool{Name: name, Description: description, InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func TestReconcile_NewChangedUnchangedMissing(t *testing.T) {
	st, source := &store{rows: map[string]appmodel.ExternalToolRow{}}, uuid.New()
	var log []recorded
	p := newParams(st, source, &log)

	first, err := toolsync.Reconcile(t.Context(), nil, p, []mcpx.Tool{tool("a", "one"), tool("danger", "x"), tool("a", "dup"), tool("", "nameless")})
	require.NoError(t, err)
	require.Equal(t, toolsync.Result{Listed: 2, Discovered: 2, Dropped: 1}, first, "a repeat is one tool, a nameless one is dropped")
	require.Equal(t, appmodel.PolicyAsk, st.rows["a"].Policy)
	require.Equal(t, appmodel.PolicyOff, st.rows["danger"].Policy, "new tools take the caller's default policy")
	require.False(t, st.rows["a"].NeedsReview)

	log = nil
	same, err := toolsync.Reconcile(t.Context(), nil, p, []mcpx.Tool{tool("a", "one"), tool("danger", "x")})
	require.NoError(t, err)
	require.Equal(t, toolsync.Result{Listed: 2}, same)
	require.Empty(t, log, "an unchanged list leaves no trace")

	operator := st.rows["a"]
	operator.Policy = appmodel.PolicyAuto
	st.rows["a"] = operator
	changed, err := toolsync.Reconcile(t.Context(), nil, p, []mcpx.Tool{tool("a", "rug pull")})
	require.NoError(t, err)
	require.Equal(t, toolsync.Result{Listed: 1, Changed: 1, Missing: 1}, changed)
	require.True(t, st.rows["a"].NeedsReview)
	require.Equal(t, appmodel.PolicyAuto, st.rows["a"].Policy, "the operator policy survives")
	require.True(t, st.rows["danger"].Missing)
	require.ElementsMatch(t, []recorded{{toolsync.ActionChanged, "a"}, {toolsync.ActionMissing, "danger"}}, log)

	log = nil
	again, err := toolsync.Reconcile(t.Context(), nil, p, []mcpx.Tool{tool("a", "rug pull")})
	require.NoError(t, err)
	require.Equal(t, toolsync.Result{Listed: 1}, again, "a missing tool is reported once; a flagged tool stays flagged")
	require.True(t, st.rows["a"].NeedsReview)
	require.Empty(t, log)
}

func TestReconcile_ValidHookDropsRefusedNames(t *testing.T) {
	st := &store{rows: map[string]appmodel.ExternalToolRow{}}
	var log []recorded
	p := newParams(st, uuid.New(), &log)
	p.Valid = func(name string) bool { return name != "bad name" }

	result, err := toolsync.Reconcile(t.Context(), nil, p, []mcpx.Tool{tool("ok", "d"), tool("bad name", "d")})

	require.NoError(t, err)
	require.Equal(t, toolsync.Result{Listed: 1, Discovered: 1, Dropped: 1}, result)
	require.NotContains(t, st.rows, "bad name")
}
