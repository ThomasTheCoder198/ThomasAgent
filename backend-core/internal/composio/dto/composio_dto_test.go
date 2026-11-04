package dto_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	composiodto "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/dto"
	composiomodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/composio/model"
)

func TestSettingsResponse_CarriesNoToolArray(t *testing.T) {
	source := uuid.New()
	settings := composiomodel.Settings{Configured: true, HasKey: true, Toolkits: []string{"github"}, Status: composiomodel.StatusOK, SourceID: &source}

	raw, err := json.Marshal(composiodto.NewSettingsResponse(settings))
	require.NoError(t, err)

	require.NotContains(t, string(raw), `"tools"`)
	require.Contains(t, string(raw), `"toolkits":["github"]`)
}

func TestAccountResponses_CarryOnlyToolkitStatusAndCreatedAt(t *testing.T) {
	created := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

	raw, err := json.Marshal(composiodto.NewAccountResponses([]composiomodel.Account{{Toolkit: "github", Status: "ACTIVE", CreatedAt: created}}))
	require.NoError(t, err)

	require.JSONEq(t, `[{"toolkit":"github","status":"ACTIVE","createdAt":"2026-11-03T09:00:00Z"}]`, string(raw))
	empty, err := json.Marshal(composiodto.NewAccountResponses(nil))
	require.NoError(t, err)
	require.Equal(t, "[]", string(empty))
}
