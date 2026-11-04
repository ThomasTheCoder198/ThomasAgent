package service_test

import (
	"context"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	appmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
)

const (
	testOrg         = "org-a"
	testManifestMax = 262144
	testMaxTimeout  = 30 * time.Second
	// testKBTools is what the KB contributes to every Agent; testMaxTools is the default cap. The cap tests use
	// withMaxTools(testTightMaxTools): 4 KB tools leave room for two App tools.
	testKBTools        = 4
	testMaxTools       = 40
	testTightMaxTools  = 6
	testCallsPageLimit = 2
	testCallsPageMax   = 3
)

// manifestV is the weather manifest of the 3a.1-3 parser tests with the version replaced and extra added as one
// line of the tool (empty = no line, so the tool keeps every default).
func manifestV(version, extra string) string {
	line := ""
	if extra != "" {
		line = "    " + extra + "\n"
	}
	return `schemaVersion: 1
id: weather
name: Weather
version: ` + version + `
service: {baseUrl: "https://weather.example.com/api"}
tools:
  - name: get_forecast
    description: Forecast for a city
    route: /tools/get_forecast
` + line + `    inputSchema:
      type: object
      additionalProperties: false
      required: [city]
      properties: {city: {type: string, maxLength: 80}}
`
}

type harness struct {
	t      *testing.T
	svc    service.AppService
	repo   *memoryStore
	audit  *memoryAudit
	agents *memoryAgents
}

type harnessOption func(*harnessSettings)

type harnessSettings struct {
	maxTools int
	kbTools  func() int
}

// withMaxTools sets the Agent tool cap (CORE_CHAT_MAX_TOOLS) the service enforces.
func withMaxTools(n int) harnessOption { return func(s *harnessSettings) { s.maxTools = n } }

// withKBToolCount makes the KB tool count a function the test can change between calls.
func withKBToolCount(count func() int) harnessOption {
	return func(s *harnessSettings) { s.kbTools = count }
}

func newHarness(t *testing.T, opts ...harnessOption) *harness {
	t.Helper()
	settings := harnessSettings{maxTools: testMaxTools, kbTools: func() int { return testKBTools }}
	for _, opt := range opts {
		opt(&settings)
	}
	repo := newMemoryStore()
	recorder := &memoryAudit{}
	agents := newMemoryAgents()
	cfg := config.CustomAppConfig{
		ManifestMaxBytes: testManifestMax, MaxTimeout: testMaxTimeout,
		ToolCallsPageLimit: testCallsPageLimit, ToolCallsPageMax: testCallsPageMax,
	}
	now := func() time.Time { return time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC) }
	svc := service.NewAppService(repo, memoryTools{repo}, memorySources{repo}, memoryCalls{repo}, agents, inlineTx{}, recorder, cfg, settings.kbTools, settings.maxTools, now)
	return &harness{t: t, repo: repo, audit: recorder, agents: agents, svc: svc}
}

func (h *harness) ctx() context.Context { return tenant.WithID(context.Background(), testOrg) }

func (h *harness) randomID() uuid.UUID { return uuid.New() }

func (h *harness) auditActions() []string {
	actions := make([]string, 0, len(h.audit.events))
	for _, e := range h.audit.events {
		actions = append(actions, e.Action)
	}
	return actions
}

// inlineTx runs the step without a database; the fakes ignore the DBTX they are handed.
type inlineTx struct{}

func (inlineTx) WithTransaction(_ context.Context, fn func(tx pgx.Tx) error) error { return fn(nil) }

type memoryAudit struct{ events []audit.Event }

func (m *memoryAudit) Record(_ context.Context, _ postgres.DBTX, e audit.Event) error {
	m.events = append(m.events, e)
	return nil
}

// memoryStore is one fake behind both repository ports, scoped to one org.
type memoryStore struct {
	apps     map[uuid.UUID]*appmodel.App
	deleted  map[uuid.UUID]bool
	versions []appmodel.AppVersion
	tools    map[uuid.UUID]appmodel.Tool
	external map[uuid.UUID]appmodel.ExternalToolRow // MCP tools: their Tool part lives in tools, like the table
	enabled  map[uuid.UUID][]uuid.UUID              // agent id -> enabled source ids
	servers  map[uuid.UUID]*fakeServer              // MCP source id -> its server
	calls    []appmodel.ToolCallRow                 // newest first, like the repository returns them
}

func newMemoryStore() *memoryStore {
	return &memoryStore{
		apps: map[uuid.UUID]*appmodel.App{}, deleted: map[uuid.UUID]bool{}, tools: map[uuid.UUID]appmodel.Tool{},
		external: map[uuid.UUID]appmodel.ExternalToolRow{}, enabled: map[uuid.UUID][]uuid.UUID{}, servers: map[uuid.UUID]*fakeServer{},
	}
}

func (m *memoryStore) versionCount() int { return len(m.versions) }

func (m *memoryStore) setPublic(toolID uuid.UUID, public bool) {
	tool := m.tools[toolID]
	tool.Public = public
	m.tools[toolID] = tool
}

func (m *memoryStore) FindLiveBySlug(_ context.Context, _ postgres.DBTX, slug string) (appmodel.App, error) {
	for id, app := range m.apps {
		if app.Slug == slug && !m.deleted[id] {
			return *app, nil
		}
	}
	return appmodel.App{}, errors.ErrAppNotFound
}

func (m *memoryStore) Get(_ context.Context, _ postgres.DBTX, id uuid.UUID) (appmodel.App, error) {
	app, ok := m.apps[id]
	if !ok || m.deleted[id] {
		return appmodel.App{}, errors.ErrAppNotFound
	}
	return *app, nil
}

func (m *memoryStore) GetForUpdate(ctx context.Context, db postgres.DBTX, id uuid.UUID) (appmodel.App, error) {
	return m.Get(ctx, db, id)
}

func (m *memoryStore) List(_ context.Context, _ postgres.DBTX, after *pagination.Position, limit int) ([]appmodel.AppSummary, error) {
	var out []appmodel.AppSummary
	for id, app := range m.apps {
		if m.deleted[id] {
			continue
		}
		summary := appmodel.AppSummary{App: *app}
		for _, v := range m.versions {
			if app.ActiveVersionID != nil && v.ID == *app.ActiveVersionID {
				summary.ActiveVersion, summary.ToolCount = v.Version, len(v.Manifest.Tools)
			}
		}
		out = append(out, summary)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	if after != nil {
		out = slices.DeleteFunc(out, func(s appmodel.AppSummary) bool { return s.Slug <= after.Key })
	}
	return out[:min(limit, len(out))], nil
}

func (m *memoryStore) Insert(_ context.Context, _ postgres.DBTX, app appmodel.App) (appmodel.App, error) {
	m.apps[app.ID] = &app
	return app, nil
}

func (m *memoryStore) InsertSource(_ context.Context, _ postgres.DBTX, appID uuid.UUID) (uuid.UUID, error) {
	source := uuid.New()
	m.apps[appID].SourceID = source
	return source, nil
}

func (m *memoryStore) InsertVersion(_ context.Context, _ postgres.DBTX, v appmodel.AppVersion) (appmodel.AppVersion, error) {
	m.versions = append(m.versions, v)
	return v, nil
}

func (m *memoryStore) FindVersion(_ context.Context, _ postgres.DBTX, appID uuid.UUID, version string) (appmodel.AppVersion, error) {
	for _, v := range m.versions {
		if v.AppID == appID && v.Version == version {
			return v, nil
		}
	}
	return appmodel.AppVersion{}, errors.ErrAppVersionNotFound
}

func (m *memoryStore) GetVersion(_ context.Context, _ postgres.DBTX, appID, versionID uuid.UUID) (appmodel.AppVersion, error) {
	for _, v := range m.versions {
		if v.AppID == appID && v.ID == versionID {
			return v, nil
		}
	}
	return appmodel.AppVersion{}, errors.ErrAppVersionNotFound
}

func (m *memoryStore) ListVersions(_ context.Context, _ postgres.DBTX, appID uuid.UUID) ([]appmodel.AppVersion, error) {
	var out []appmodel.AppVersion
	for _, v := range m.versions {
		if v.AppID == appID {
			v.Manifest = appmodel.Manifest{}
			out = append(out, v)
		}
	}
	slices.Reverse(out) // newest first, like the repository
	return out, nil
}

func (m *memoryStore) SetActive(_ context.Context, _ postgres.DBTX, appID, versionID uuid.UUID) error {
	m.apps[appID].ActiveVersionID = &versionID
	return nil
}

func (m *memoryStore) SoftDelete(ctx context.Context, db postgres.DBTX, appID uuid.UUID) error {
	if _, err := m.Get(ctx, db, appID); err != nil {
		return err
	}
	m.deleted[appID] = true
	return nil
}

func (m *memoryStore) ListBySource(_ context.Context, _ postgres.DBTX, sourceID uuid.UUID) ([]appmodel.Tool, error) {
	var out []appmodel.Tool
	for _, tool := range m.tools {
		if tool.SourceID == sourceID {
			out = append(out, tool)
		}
	}
	slices.SortFunc(out, func(a, b appmodel.Tool) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (m *memoryStore) Upsert(_ context.Context, _ postgres.DBTX, tool appmodel.Tool) (appmodel.Tool, error) {
	m.tools[tool.ID] = tool
	return tool, nil
}
