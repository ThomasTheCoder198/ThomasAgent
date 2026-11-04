package service_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
)

func upload(h *harness, manifest string, activate bool) appmodel.UploadResult {
	h.t.Helper()
	res, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifest), Activate: activate})
	require.NoError(h.t, err)
	return res
}

func TestUpload_IdempotentRepeatWritesNoAuditRow(t *testing.T) {
	h := newHarness(t)
	upload(h, manifestV("1.0.0", ""), false)
	before := len(h.audit.events)
	upload(h, manifestV("1.0.0", ""), false)
	require.Len(t, h.audit.events, before)
}

func TestUpload_RepeatWithActivateActivatesAnInactiveVersion(t *testing.T) {
	h := newHarness(t)
	upload(h, manifestV("1.0.0", ""), false)
	second := upload(h, manifestV("1.1.0", ""), false)
	require.Equal(t, "1.0.0", second.App.ActiveVersion().Version)
	again := upload(h, manifestV("1.1.0", ""), true)
	require.False(t, again.Created)
	require.Equal(t, "1.1.0", again.App.ActiveVersion().Version, "activate: true is honoured on a repeat")
}

func TestUpload_InvalidManifestIsAValidationErrorAndWritesNothing(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte("schemaVersion: 1\nid: x\n")})
	require.Equal(t, errors.CodeValidationFailed, errors.CodeOf(err))
	require.Empty(t, h.repo.apps)
	require.Empty(t, h.audit.events)
}

func TestUpload_AuditActorIsTheSignedInUserOrTheSystem(t *testing.T) {
	h := newHarness(t)
	upload(h, manifestV("1.0.0", ""), false)
	require.Equal(t, "system", h.audit.events[0].Actor)

	user := authmodel.User{ID: uuid.New()}
	ctx := authmiddleware.WithUser(h.ctx(), user)
	_, err := h.svc.Upload(ctx, appmodel.UploadInput{Manifest: []byte(manifestV("1.1.0", ""))})
	require.NoError(t, err)
	last := h.audit.events[len(h.audit.events)-1]
	require.Equal(t, "user:"+user.ID.String(), last.Actor)
	require.Equal(t, "app.version.uploaded", last.Action)
	require.Equal(t, "1.1.0", last.Metadata["version"])
	require.Len(t, last.Metadata["sha256"], 64)
}

func TestActivate_UnknownVersionIsNotFoundAndKeepsTheActiveOne(t *testing.T) {
	h := newHarness(t)
	first := upload(h, manifestV("1.0.0", ""), false)
	_, err := h.svc.Activate(h.ctx(), first.App.ID, uuid.New())
	require.ErrorIs(t, err, errors.ErrAppVersionNotFound)
	_, err = h.svc.Activate(h.ctx(), uuid.New(), first.Version.ID)
	require.ErrorIs(t, err, errors.ErrAppNotFound)
	got, err := h.svc.Get(h.ctx(), first.App.ID)
	require.NoError(t, err)
	require.Equal(t, "1.0.0", got.ActiveVersion().Version)
}

func TestActivate_ManifestPublicOffWritesAnAuditRow(t *testing.T) {
	h := newHarness(t)
	first := upload(h, manifestV("1.0.0", "public: true"), false)
	h.repo.setPublic(first.App.Tools[0].ID, true)
	upload(h, manifestV("1.1.0", "public: false"), true)
	var found bool
	for _, e := range h.audit.events {
		if e.Action == "tool.public.changed" {
			found = true
			require.Equal(t, "manifest", e.Metadata["reason"])
			require.Equal(t, first.App.Tools[0].ID.String(), e.Metadata["toolId"])
		}
	}
	require.True(t, found)
}

func TestActivate_PolicyChangeAuditNamesFromToAndReason(t *testing.T) {
	h := newHarness(t)
	upload(h, manifestV("1.0.0", "readOnly: true"), false)
	upload(h, manifestV("2.0.0", "readOnly: false"), true)
	for _, e := range h.audit.events {
		if e.Action == "tool.policy.changed" {
			require.Equal(t, "auto", e.Metadata["from"])
			require.Equal(t, "ask", e.Metadata["to"])
			require.Equal(t, "fingerprint_changed", e.Metadata["reason"])
			require.Equal(t, "tool", e.TargetType)
			return
		}
	}
	require.FailNow(t, "no tool.policy.changed row")
}

func TestActivate_OperatorPolicySurvivesAnUnchangedDefinition(t *testing.T) {
	h := newHarness(t)
	first := upload(h, manifestV("1.0.0", "readOnly: true"), false)
	off := h.repo.tools[first.App.Tools[0].ID]
	off.Policy = appmodel.PolicyOff
	h.repo.tools[off.ID] = off
	res, err := h.svc.Activate(h.ctx(), first.App.ID, first.Version.ID)
	require.NoError(t, err)
	require.Equal(t, appmodel.PolicyOff, res.Tools[0].Policy, "re-activation keeps the operator's choice")
}

func TestGet_ToolMissingFromTheActiveVersionKeepsItsRowWithoutADefinition(t *testing.T) {
	h := newHarness(t)
	two := strings.Replace(manifestV("2.0.0", ""), "tools:\n", "tools:\n  - name: get_alerts\n    description: Alerts\n    route: /tools/get_alerts\n    inputSchema: {type: object, additionalProperties: false}\n", 1)
	first := upload(h, two, false)
	require.Len(t, first.App.Tools, 2)
	require.Equal(t, "get_alerts", first.App.Tools[0].Name, "manifest order")
	only := upload(h, manifestV("2.1.0", ""), true)
	require.Len(t, only.App.Tools, 2, "the row of a dropped tool stays")
	require.Equal(t, "get_forecast", only.App.Tools[0].Name)
	dropped := only.App.Tools[1]
	require.Equal(t, "get_alerts", dropped.Name)
	require.Nil(t, dropped.Def)
	require.False(t, dropped.ManifestPublic)
	require.Equal(t, "app_weather_get_alerts", dropped.ModelName)
}

func TestListAndDelete(t *testing.T) {
	h := newHarness(t)
	res := upload(h, manifestV("1.0.0", "readOnly: true"), false)
	page, err := h.svc.List(h.ctx(), pagination.Params{Limit: 10})
	require.NoError(t, err)
	list := page.Items
	require.Len(t, list, 1)
	require.Equal(t, "1.0.0", list[0].ActiveVersion)
	require.Equal(t, 1, list[0].ToolCount)

	require.NoError(t, h.svc.Delete(h.ctx(), res.App.ID))
	last := h.audit.events[len(h.audit.events)-1]
	require.Equal(t, "app.deleted", last.Action)
	require.Equal(t, res.App.ID.String(), last.TargetID)
	_, err = h.svc.Get(h.ctx(), res.App.ID)
	require.ErrorIs(t, err, errors.ErrAppNotFound)
	require.ErrorIs(t, h.svc.Delete(h.ctx(), res.App.ID), errors.ErrAppNotFound)
	page, _ = h.svc.List(h.ctx(), pagination.Params{Limit: 10})
	require.Empty(t, page.Items)
}
