package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCustomAppTenantIsolation(t *testing.T) {
	f := newCustomAppFixture(t)
	a := decodeData[appDetail](t, f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")}))
	b := decodeData[appDetail](t, f.post(t, "org-b", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")}))
	require.NotEqual(t, a.App.ID, b.App.ID, "same slug in two orgs is two apps")

	list := decodeData[[]appSummary](t, f.get(t, "org-a", "/apps"))
	require.Len(t, list, 1)
	require.Equal(t, a.App.ID, list[0].ID)

	for _, res := range []*httptest.ResponseRecorder{
		f.get(t, "org-a", "/apps/"+b.App.ID),
		f.delete(t, "org-a", "/apps/"+b.App.ID),
		f.post(t, "org-a", "/apps/"+b.App.ID+"/versions/"+b.versionID("1.0.0")+"/activate", nil),
		// The two rows below need the 3a.1-5 routes (and a `patch` helper on the fixture, which this task leaves out
		// because the linter rejects an unused one); that task enables them:
		// f.patch(t, "org-a", "/tools/"+b.Tools[0].ID, map[string]any{"policy": "off"}),
		// f.get(t, "org-a", "/tool-calls?appId="+b.App.ID), // empty, never B's rows
	} {
		require.Contains(t, []int{http.StatusNotFound, http.StatusOK}, res.Code)
		if res.Code == http.StatusOK {
			require.JSONEq(t, `[]`, string(rawDataOf(t, res)))
		}
	}
	require.Equal(t, http.StatusNotFound, f.get(t, "org-a", "/apps/"+b.App.ID).Code)
	require.Equal(t, http.StatusNotFound, f.get(t, "default", "/apps").Code, "the platform tenant has no apps route")
}
