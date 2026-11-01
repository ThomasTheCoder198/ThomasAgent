package ragx

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	appmanifest "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/manifest"
	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/logging"
)

const (
	logManifestUnavailable = "ragx manifest unavailable"
	logManifestInvalid     = "ragx manifest invalid"
	logManifestToolIgnored = "ragx manifest tool ignored"
	fieldTool              = "tool"

	// defaultManifestMaxBytes is the size cap used when the caller gives no limits (CORE_CUSTOM_APP_MANIFEST_MAX_BYTES
	// is the configured one, passed with WithManifestLimits).
	defaultManifestMaxBytes = 256 << 10
)

// knownKBTools are the tools core can present: it knows their names, statuses and special handling (rewrite-if-empty,
// R8 drop, source numbering). A manifest tool outside this set is ignored.
var knownKBTools = []ToolName{ToolKBSearch, ToolKBOutline, ToolKBReadSection, ToolKBListDocuments}

// KBManifestOption configures NewKBManifest.
type KBManifestOption func(*KBManifest)

// WithManifestLimits sets the bounds manifest.Parse enforces (CORE_CUSTOM_APP_MANIFEST_MAX_BYTES, the contract's
// maximum timeout). RequireService is always false: ragx's own manifest has no service block.
func WithManifestLimits(limits appmanifest.Limits) KBManifestOption {
	return func(m *KBManifest) {
		limits.RequireService = false
		m.limits = limits
	}
}

// KBManifest caches ragx's App manifest for CORE_RAGX_MANIFEST_TTL. The document is the same for every org, so one copy
// serves all runs; a refresh is single-flight (concurrent callers wait for the one fetch). The last good copy survives a
// failed refresh, and before the first good copy Tools reports false so the caller uses its embedded definitions.
type KBManifest struct {
	fetch  func(context.Context) (json.RawMessage, error)
	ttl    time.Duration
	now    func() time.Time
	log    *slog.Logger
	limits appmanifest.Limits

	mu        sync.Mutex
	attempted bool
	fetchedAt time.Time
	tools     []appmodel.ToolDef
	good      bool
}

// NewKBManifest fetches through fetch (Caller.GetManifest in production).
func NewKBManifest(fetch func(context.Context) (json.RawMessage, error), ttl time.Duration, now func() time.Time, log *slog.Logger, opts ...KBManifestOption) *KBManifest {
	m := &KBManifest{fetch: fetch, ttl: ttl, now: now, log: log,
		limits: appmanifest.Limits{MaxBytes: defaultManifestMaxBytes, MaxTimeout: config.MaxCustomAppTimeout}}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Tools returns the KB tools the manifest declares, restricted to the ones core knows, in manifest order. fromManifest
// is false while no valid manifest has been read; the caller then uses its embedded definitions.
func (m *KBManifest) Tools(ctx context.Context) (tools []appmodel.ToolDef, fromManifest bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.attempted || !m.now().Before(m.fetchedAt.Add(m.ttl)) {
		m.refresh(ctx)
	}
	if !m.good {
		return nil, false
	}
	return m.tools, true
}

// Count is the number of KB tools in the cached manifest, 0 before the first good fetch. It never fetches: the Agent
// source check that reads it has no org context to sign a request with.
func (m *KBManifest) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tools)
}

// refresh runs under the lock. A failed refresh still moves fetchedAt: a down ragx must not put a request timeout in
// front of every run, so the next attempt waits for the TTL like a good one. The fetch drops the caller's
// cancellation (a Stop must not poison the shared cache) but keeps its values: the tenant and the request id.
func (m *KBManifest) refresh(ctx context.Context) {
	m.attempted, m.fetchedAt = true, m.now()
	ctx = context.WithoutCancel(ctx)
	raw, err := m.fetch(ctx)
	if err != nil {
		m.log.WarnContext(ctx, logManifestUnavailable, logging.FieldErrorCode, string(errors.CodeOf(err)))
		return
	}
	manifest, _, err := appmanifest.Parse(raw, m.limits)
	if err != nil {
		m.log.WarnContext(ctx, logManifestInvalid, logging.FieldErrorCode, string(errors.CodeOf(err)))
		return
	}
	tools := make([]appmodel.ToolDef, 0, len(manifest.Tools))
	for _, tool := range manifest.Tools {
		if !slices.Contains(knownKBTools, ToolName(tool.Name)) {
			m.log.WarnContext(ctx, logManifestToolIgnored, fieldTool, tool.Name)
			continue
		}
		tools = append(tools, tool)
	}
	m.tools, m.good = tools, true
}
