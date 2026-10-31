package service_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
)

func TestUpload_FirstVersionCreatesAppSourceToolsAndActivates(t *testing.T) {
	h := newHarness(t)
	res, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", "readOnly: true"))})
	require.NoError(t, err)
	require.True(t, res.Created)
	require.Equal(t, "1.0.0", res.App.ActiveVersion().Version)
	require.Len(t, res.App.Tools, 1)
	require.Equal(t, appmodel.PolicyAuto, res.App.Tools[0].Policy, "readOnly defaults to auto (OD-2)")
	require.False(t, res.App.Tools[0].Public)
	require.Equal(t, "app_weather_get_forecast", res.App.Tools[0].ModelName)
	require.Equal(t, []string{"app.version.uploaded", "app.version.activated"}, h.auditActions())
}

func TestUpload_SameVersionSameContentIsIdempotent(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})
	require.NoError(t, err)
	again, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte("# cosmetic\n" + manifestV("1.0.0", ""))})
	require.NoError(t, err)
	require.False(t, again.Created)
	require.Equal(t, 1, h.repo.versionCount())
}

func TestUpload_SameVersionDifferentContentConflicts(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})
	require.NoError(t, err)
	_, err = h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", "readOnly: true"))})
	require.ErrorIs(t, err, errors.ErrAppVersionExists)
}

func TestUpload_SecondVersionDoesNotActivateUnlessAsked(t *testing.T) {
	h := newHarness(t)
	_, _ = h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})
	res, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.1.0", ""))})
	require.NoError(t, err)
	require.Equal(t, "1.0.0", res.App.ActiveVersion().Version)
	res, err = h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.2.0", "")), Activate: true})
	require.NoError(t, err)
	require.Equal(t, "1.2.0", res.App.ActiveVersion().Version)
}

func TestActivate_FingerprintChangeForcesAsk(t *testing.T) {
	h := newHarness(t)
	first, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", "readOnly: true"))})
	require.Equal(t, appmodel.PolicyAuto, first.App.Tools[0].Policy)
	res, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("2.0.0", "readOnly: false")), Activate: true})
	require.NoError(t, err)
	require.Equal(t, appmodel.PolicyAsk, res.App.Tools[0].Policy, "R16: no longer readOnly while auto → ask")
	require.Contains(t, h.auditActions(), "tool.policy.changed")
	// Rolling back to 1.0.0 keeps ask: activation never makes a policy more permissive.
	back, err := h.svc.Activate(h.ctx(), res.App.ID, first.Version.ID)
	require.NoError(t, err)
	require.Equal(t, appmodel.PolicyAsk, back.Tools[0].Policy)
}

func TestActivate_ManifestPublicFalseForcesOperatorPublicOff(t *testing.T) {
	h := newHarness(t)
	first, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", "public: true"))})
	h.repo.setPublic(first.App.Tools[0].ID, true)
	res, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.1.0", "public: false")), Activate: true})
	require.NoError(t, err)
	require.False(t, res.App.Tools[0].Public)
}

func TestUpload_SlugOwnedByAnotherLiveAppInOrgIsUpload(t *testing.T) {
	// Same slug = same app (versions accumulate); a deleted app's slug starts a new app.
	h := newHarness(t)
	a, _ := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})
	require.NoError(t, h.svc.Delete(h.ctx(), a.App.ID))
	b, err := h.svc.Upload(h.ctx(), appmodel.UploadInput{Manifest: []byte(manifestV("1.0.0", ""))})
	require.NoError(t, err)
	require.NotEqual(t, a.App.ID, b.App.ID)
}

func TestGet_DeletedOrUnknownAppIsNotFound(t *testing.T) {
	h := newHarness(t)
	_, err := h.svc.Get(h.ctx(), h.randomID())
	require.ErrorIs(t, err, errors.ErrAppNotFound)
}
