package integration

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCustomAppHTTP_UploadListGetActivateDelete(t *testing.T) {
	f := newCustomAppFixture(t) // org-a and org-b ready, session + CSRF, routes wired like routes.go
	res := f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")})
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	app := decodeData[appDetail](t, res)
	require.Equal(t, app.App.ID, app.Audience)

	res = f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")})
	require.Equal(t, http.StatusOK, res.Code, "idempotent re-upload")

	res = f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifestWith("1.0.0", "readOnly: true")})
	require.Equal(t, http.StatusConflict, res.Code)
	requireErrorCode(t, res, "APP_VERSION_EXISTS")

	res = f.post(t, "org-a", "/apps", map[string]any{"manifest": "schemaVersion: 1\nid: x\n"})
	require.Equal(t, http.StatusBadRequest, res.Code)
	requireErrorCode(t, res, "VALIDATION_FAILED")

	v2 := decodeData[appDetail](t, f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.1.0")}))
	res = f.post(t, "org-a", "/apps/"+app.App.ID+"/versions/"+v2.versionID("1.1.0")+"/activate", nil)
	require.Equal(t, http.StatusOK, res.Code)

	res = f.delete(t, "org-a", "/apps/"+app.App.ID)
	require.Equal(t, http.StatusNoContent, res.Code)
	require.Equal(t, http.StatusNotFound, f.get(t, "org-a", "/apps/"+app.App.ID).Code)
	require.Equal(t, 0, f.countRows(t, "SELECT count(*) FROM agent_tool_sources"))
}

func TestCustomAppHTTP_UnsafeMethodsNeedCSRF(t *testing.T) {
	f := newCustomAppFixture(t)
	res := f.postWithoutCSRF(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")})
	requireErrorCode(t, res, "AUTH_CSRF_INVALID")
}
