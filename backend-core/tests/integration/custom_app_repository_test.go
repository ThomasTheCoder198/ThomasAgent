package integration

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
)

// askToolOf is the id of the sample app's tool whose default policy is `ask` (create_note: not readOnly).
func askToolOf(t *testing.T, app appDetail) uuid.UUID {
	t.Helper()
	for _, tool := range app.Tools {
		if tool.Policy == string(appmodel.PolicyAsk) {
			return uuid.MustParse(tool.ID)
		}
	}
	t.Fatal("the sample app has no ask tool")
	return uuid.Nil
}

// "Always allow" (OD-3) is one repository write: an `ask` tool of a live app in the caller's org becomes `auto`.
func TestCustomAppRepo_SetPolicyAlwaysAllow(t *testing.T) {
	f := newCustomAppFixture(t)
	repo := customapprepository.NewToolRepo()
	ctxA, ctxB := orgContext(f.orgs["org-a"]), orgContext(f.orgs["org-b"])
	app := decodeData[appDetail](t, f.post(t, "org-a", appsPath, map[string]any{"manifest": sampleManifest("1.0.0")}))
	toolID := askToolOf(t, app)

	t.Run("another org's tool changes nothing", func(t *testing.T) {
		from, changed, err := repo.SetPolicyAlwaysAllow(ctxB, f.pool, toolID)
		require.NoError(t, err)
		require.False(t, changed)
		require.Empty(t, from)
		stored, err := repo.Get(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.Equal(t, appmodel.PolicyAsk, stored.Policy)
	})

	t.Run("a live app's ask tool becomes auto", func(t *testing.T) {
		from, changed, err := repo.SetPolicyAlwaysAllow(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.True(t, changed)
		require.Equal(t, appmodel.PolicyAsk, from)
		stored, err := repo.Get(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.Equal(t, appmodel.PolicyAuto, stored.Policy)

		_, changed, err = repo.SetPolicyAlwaysAllow(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.False(t, changed, "already auto: nothing to change, nothing to audit")
	})

	t.Run("an off tool stays off", func(t *testing.T) {
		stored, err := repo.Get(ctxA, f.pool, toolID)
		require.NoError(t, err)
		stored.Policy = appmodel.PolicyOff
		require.NoError(t, repo.Update(ctxA, f.pool, stored))

		_, changed, err := repo.SetPolicyAlwaysAllow(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.False(t, changed, "an operator's off is never overridden by an old approval")
		after, err := repo.Get(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.Equal(t, appmodel.PolicyOff, after.Policy)
	})

	t.Run("a soft-deleted app's tool changes nothing", func(t *testing.T) {
		stored, err := repo.Get(ctxA, f.pool, toolID)
		require.NoError(t, err)
		stored.Policy = appmodel.PolicyAsk
		require.NoError(t, repo.Update(ctxA, f.pool, stored))
		require.Equal(t, http.StatusNoContent, f.delete(t, "org-a", appPath(app)).Code)

		_, changed, err := repo.SetPolicyAlwaysAllow(ctxA, f.pool, toolID)
		require.NoError(t, err)
		require.False(t, changed)
		var policy string
		require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT policy FROM tools WHERE id = $1`, toolID).Scan(&policy))
		require.Equal(t, "ask", policy, "the policy is unchanged")
	})
}
