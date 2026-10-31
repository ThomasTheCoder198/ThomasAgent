package integration

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCustomAppTenantIsolation(t *testing.T) {
	f := newCustomAppFixture(t)
	a := decodeData[appDetail](t, f.post(t, "org-a", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")}))
	b := decodeData[appDetail](t, f.post(t, "org-b", "/apps", map[string]any{"manifest": sampleManifest("1.0.0")}))
	require.NotEqual(t, a.App.ID, b.App.ID, "same slug in two orgs is two apps")

	// B has a tool call on record: A must not see it, with or without the appId filter.
	f.seedToolCall(t, "org-b", time.Now(), "app_sample_echo_time", map[string]any{"source": "app", "appId": b.App.ID, "tool": "echo_time", "status": "success"})

	list := decodeData[[]appSummary](t, f.get(t, "org-a", "/apps"))
	require.Len(t, list, 1)
	require.Equal(t, a.App.ID, list[0].ID)

	for _, res := range []*httptest.ResponseRecorder{
		f.get(t, "org-a", "/apps/"+b.App.ID),
		f.delete(t, "org-a", "/apps/"+b.App.ID),
		f.post(t, "org-a", "/apps/"+b.App.ID+"/versions/"+b.versionID("1.0.0")+"/activate", nil),
		f.patch(t, "org-a", "/tools/"+b.Tools[0].ID, map[string]any{"policy": "off"}),
		f.get(t, "org-a", "/tool-calls?appId="+b.App.ID), // empty, never B's rows
	} {
		require.Contains(t, []int{http.StatusNotFound, http.StatusOK}, res.Code)
		if res.Code == http.StatusOK {
			require.JSONEq(t, `[]`, string(rawDataOf(t, res)))
		}
	}
	require.Equal(t, http.StatusNotFound, f.get(t, "org-a", "/apps/"+b.App.ID).Code)
	require.Equal(t, http.StatusNotFound, f.patch(t, "org-a", "/tools/"+b.Tools[0].ID, map[string]any{"policy": "off"}).Code, "B's tool is not found for A")
	require.Equal(t, "auto", storedToolPolicies(t, f, b.App.ID)["echo_time"], "A's refused PATCH changed nothing of B's")
	require.Empty(t, decodeData[[]map[string]any](t, f.get(t, "org-a", "/tool-calls")), "A's own history has none of B's rows")
	require.Len(t, decodeData[[]map[string]any](t, f.get(t, "org-b", "/tool-calls")), 1)
	require.Equal(t, http.StatusNotFound, f.get(t, "default", "/apps").Code, "the platform tenant has no apps route")
}
