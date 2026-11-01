package service_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
)

type fixedManifest struct {
	tools []appmodel.ToolDef
	ok    bool
	seen  int
}

func (f *fixedManifest) Tools(context.Context) ([]appmodel.ToolDef, bool) {
	f.seen++
	return f.tools, f.ok
}

func TestManifestKBSource_UsesTheManifestWhenItIsAvailableElseTheEmbeddedDefinitions(t *testing.T) {
	embedded := kbDefs(t)
	manifest := &fixedManifest{ok: false}
	source := service.NewManifestKBSource(embedded, manifest)
	require.Equal(t, embedded, source.KBToolDefs(context.Background()), "no manifest yet: embedded")

	manifest.tools, manifest.ok = []appmodel.ToolDef{{Name: "kb_search", Description: "from ragx", InputSchema: map[string]any{"type": "object"},
		TimeoutMS: 7000, FailureMode: appmodel.FailureModeSkip, Public: true}}, true
	got := source.KBToolDefs(context.Background())
	require.Equal(t, "from ragx", got[0].Description)
	require.Equal(t, embedded[1], got[1])
}

func TestRun_OffersTheKBToolsOfTheSource(t *testing.T) {
	h := newHarness(t, func(h *harness) {
		manifest := &fixedManifest{ok: true, tools: []appmodel.ToolDef{{Name: "kb_search", Description: "described by the ragx manifest",
			InputSchema: map[string]any{"type": "object"}, TimeoutMS: 9000, FailureMode: appmodel.FailureModeSkip, Public: true}}}
		embedded, err := service.KBToolDefs()
		require.NoError(t, err)
		h.deps.KBTools = service.NewManifestKBSource(embedded, manifest)
	})
	h.scriptCall("call_1", "kb_search", `{"query":"x"}`, "ok")
	h.kbReturnsOneSource()
	_, err := h.execute(t, tenantContext(), "x")
	require.NoError(t, err)
	require.Contains(t, h.offeredToolNames(0), "kb_search")
	offered, err := json.Marshal(h.server.Requests()[0].Body["tools"])
	require.NoError(t, err)
	require.Contains(t, string(offered), "described by the ragx manifest")
}

func TestRun_KBCallUsesTheManifestTimeoutElseTheConfiguredOne(t *testing.T) {
	const perCallSlack = time.Second
	run := func(t *testing.T, timeoutMS int) time.Duration {
		h := newHarness(t, func(h *harness) {
			h.deps.ToolTimeout = 30 * time.Second
			embedded, err := service.KBToolDefs()
			require.NoError(t, err)
			for i := range embedded {
				embedded[i].TimeoutMS = timeoutMS
			}
			h.deps.KBTools = service.NewManifestKBSource(embedded, &fixedManifest{})
		})
		h.scriptCall("call_1", "kb_search", `{"query":"x"}`, "ok")
		h.kbReturnsOneSource()
		_, err := h.execute(t, tenantContext(), "x")
		require.NoError(t, err)
		require.Len(t, h.tools.timeouts, 1)
		return h.tools.timeouts[0]
	}
	t.Run("the tool's own timeout wins", func(t *testing.T) {
		left := run(t, 2000)
		require.LessOrEqual(t, left, 2*time.Second)
		require.Greater(t, left, 2*time.Second-perCallSlack)
	})
	t.Run("no timeout in the manifest keeps deps.ToolTimeout", func(t *testing.T) {
		require.Greater(t, run(t, 0), 29*time.Second)
	})
}
