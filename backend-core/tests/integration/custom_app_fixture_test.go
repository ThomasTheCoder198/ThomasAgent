package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	agentmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/model"
	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	authmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/middleware"
	customappcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/controller"
	customapprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/repository"
	customappservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/customapp/service"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
)

const (
	customAppRoutePrefix = "/api/v1/orgs/"
	customAppManifestMax = 262144
	customAppRouteBudget = 30 * time.Second
	// The sample manifest points at http://sample-app:8100, which is only allowed through the private allowlist.
	customAppSampleHost = "sample-app:8100"
	sampleManifestPath  = "../../../contracts/examples/app-manifest.valid.yaml"
	sampleVersionLine   = "version: 1.0.0\n"
	// sampleToolAnchor is the one line of the second sample tool (create_note) after which an extra tool line fits.
	sampleToolAnchor = "    failureMode: skip\n"
	// customAppKBTools and customAppMaxTools: the KB adds 4 tools and the Agent cap is 6, so the two-tool sample app
	// fits exactly and a second app does not.
	customAppKBTools  = 4
	customAppMaxTools = 6
	// The tool-call pages are small so a handful of rows exercises the cursor.
	customAppCallsLimit = 2
	customAppCallsMax   = 3
)

// mountCustomAppsForTest registers the App routes exactly as cmd/core/routes.go does (inside RequireOrg there).
func mountCustomAppsForTest(routes gin.IRoutes, c *customappcontroller.AppController, collections *customappcontroller.CollectionController) {
	routes.GET("/api/v1/orgs/:orgId/apps", c.HandleListApps)
	routes.GET("/api/v1/orgs/:orgId/apps/:appId/tools", collections.HandleAppTools)
	routes.GET("/api/v1/orgs/:orgId/apps/:appId/versions", collections.HandleAppVersions)
	routes.GET("/api/v1/orgs/:orgId/mcp-servers/:serverId/tools", collections.HandleMCPTools)
	routes.GET("/api/v1/orgs/:orgId/composio/tools", collections.HandleComposioTools)
	routes.POST("/api/v1/orgs/:orgId/apps", c.HandleUploadApp)
	routes.GET("/api/v1/orgs/:orgId/apps/:appId", collections.HandleAppDetail)
	routes.DELETE("/api/v1/orgs/:orgId/apps/:appId", c.HandleDeleteApp)
	routes.POST("/api/v1/orgs/:orgId/apps/:appId/versions/:versionId/activate", c.HandleActivateVersion)
	routes.PATCH("/api/v1/orgs/:orgId/tools/:toolId", c.HandleUpdateTool)
	routes.GET("/api/v1/orgs/:orgId/agents/:agentId/tool-sources", collections.HandleAgentSources)
	routes.PUT("/api/v1/orgs/:orgId/agents/:agentId/tool-sources", c.HandlePutAgentToolSources)
	routes.POST("/api/v1/orgs/:orgId/agents/:agentId/tool-sources/preview", c.HandlePreviewAgentToolSources)
	routes.GET("/api/v1/orgs/:orgId/tool-calls", c.HandleListToolCalls)
}

// repoAgentReader answers the service's AgentReader from the agent repository, like the agent service does (a
// tenant-scoped read that is AGENT_NOT_FOUND for another org's id), without the ragx lookup the service also makes.
type repoAgentReader struct {
	pool *pgxpool.Pool
	repo agentrepository.AgentRepo
}

func (r repoAgentReader) Get(ctx context.Context, id uuid.UUID) (agentmodel.Agent, error) {
	return r.repo.GetAgent(ctx, r.pool, id)
}

// customAppFixture serves the App routes behind the real session, CSRF and RequireOrg middleware, in the order
// routes.go uses, with two ready orgs and the platform owner's session.
type customAppFixture struct {
	router  http.Handler
	service customappservice.AppService
	pool    *pgxpool.Pool
	headers map[string]string // session cookie + CSRF header of the owner
	ownerID uuid.UUID
	// orgs maps the readable names the tests use ("org-a") to the real org ids: RequireOrg only accepts UUIDs.
	orgs map[string]string
}

func newCustomAppFixture(t *testing.T) *customAppFixture {
	t.Helper()
	auth, _ := newAuthFixture(t)
	orgs := map[string]string{"org-a": uuid.NewString(), "org-b": uuid.NewString()}
	for _, id := range orgs {
		seedReadyOrg(t, auth.pool, id)
	}
	organizations, _, _ := proxyServices(t, newFakeRagx(t), auth.pool, &bytes.Buffer{})
	cfg := config.CustomAppConfig{
		ManifestMaxBytes: customAppManifestMax, MaxTimeout: config.MaxCustomAppTimeout, PrivateAllowlist: []string{customAppSampleHost},
		ToolCallsPageLimit: customAppCallsLimit, ToolCallsPageMax: customAppCallsMax,
	}
	service := customappservice.NewAppService(customapprepository.NewAppRepo(), customapprepository.NewToolRepo(),
		customapprepository.NewAgentSourceRepo(), customapprepository.NewToolCallRepo(),
		repoAgentReader{pool: auth.pool, repo: agentrepository.NewAgentRepo()},
		postgres.NewTransactor(auth.pool), audit.NewWriter(), cfg, func() int { return customAppKBTools }, customAppMaxTools, time.Now)
	router := httpx.NewRouter(nil)
	api := router.Group("", httpx.LimitRequestDuration(customAppRouteBudget))
	session := api.Group("", authmiddleware.RequireSession(auth, false))
	mountCustomAppsForTest(session.Group("", orgmiddleware.RequireOrg(organizations)), customappcontroller.NewAppController(service, cfg.ManifestMaxBytes, testListLimits, pagination.Limits{Default: cfg.ToolCallsPageLimit, Max: cfg.ToolCallsPageMax}), customappcontroller.NewCollectionController(customappservice.NewCollectionService(auth.pool, customapprepository.NewCollectionRepo(), service), testListLimits))

	user, issued, err := auth.Login(platformContext(t.Context()), ownerEmail, ownerPassword)
	require.NoError(t, err)
	return &customAppFixture{router: router, service: service, pool: auth.pool, ownerID: user.ID, headers: sessionHeaders(issued.Token, issued.CSRFToken), orgs: orgs}
}

func (f *customAppFixture) do(method, org, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	payload := ""
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		payload = string(raw)
	}
	if id, named := f.orgs[org]; named {
		org = id
	}
	return send(f.router, method, customAppRoutePrefix+org+path, payload, headers)
}

func (f *customAppFixture) get(t *testing.T, org, path string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(http.MethodGet, org, path, nil, f.headers)
}

func (f *customAppFixture) post(t *testing.T, org, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(http.MethodPost, org, path, body, f.headers)
}

func (f *customAppFixture) postWithoutCSRF(t *testing.T, org, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(http.MethodPost, org, path, body, map[string]string{"Cookie": f.headers["Cookie"]})
}

func (f *customAppFixture) patch(t *testing.T, org, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(http.MethodPatch, org, path, body, f.headers)
}

func (f *customAppFixture) put(t *testing.T, org, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(http.MethodPut, org, path, body, f.headers)
}

func (f *customAppFixture) delete(t *testing.T, org, path string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(http.MethodDelete, org, path, nil, f.headers)
}

func (f *customAppFixture) countRows(t *testing.T, query string, args ...any) int {
	t.Helper()
	return countRows(t, f.pool, query, args...)
}

// appDetail and appSummary decode the {data} of the App routes; only the fields the tests read.
type appDetail struct {
	App struct {
		ID              string  `json:"id"`
		Slug            string  `json:"slug"`
		Name            string  `json:"name"`
		ActiveVersionID *string `json:"activeVersionId"`
	} `json:"app"`
	Versions []struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		SHA256  string `json:"sha256"`
		BaseURL string `json:"baseUrl"`
		Active  bool   `json:"active"`
	} `json:"versions"`
	Tools []struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		ModelName       string `json:"modelName"`
		Policy          string `json:"policy"`
		Public          bool   `json:"public"`
		ManifestPublic  bool   `json:"manifestPublic"`
		ReadOnly        bool   `json:"readOnly"`
		Idempotent      bool   `json:"idempotent"`
		TimeoutMS       int    `json:"timeoutMs"`
		FailureMode     string `json:"failureMode"`
		InActiveVersion bool   `json:"inActiveVersion"`
	} `json:"tools"`
	Audience string `json:"audience"`
	SourceID string `json:"sourceId"`
}

func (a appDetail) versionID(version string) string {
	for _, v := range a.Versions {
		if v.Version == version {
			return v.ID
		}
	}
	return ""
}

type appSummary struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	ActiveVersion string `json:"activeVersion"`
	ToolCount     int    `json:"toolCount"`
}

// decodeData decodes the "data" member of a success response into T.
func decodeData[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var body struct {
		Data T `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body), res.Body.String())
	return body.Data
}

// rawDataOf is the raw "data" member, for assertions on its exact JSON.
func rawDataOf(t *testing.T, res *httptest.ResponseRecorder) []byte {
	t.Helper()
	var body struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body), res.Body.String())
	return body.Data
}

func requireErrorCode(t *testing.T, res *httptest.ResponseRecorder, code string) {
	t.Helper()
	require.Equal(t, code, errorOf(t, res)["code"], res.Body.String())
}

// sampleManifest is contracts/examples/app-manifest.valid.yaml with its version replaced.
func sampleManifest(version string) string {
	raw, err := os.ReadFile(filepath.FromSlash(sampleManifestPath))
	if err != nil {
		panic(err)
	}
	text := string(raw)
	if !strings.Contains(text, sampleVersionLine) {
		panic("sample manifest has no " + sampleVersionLine)
	}
	return strings.Replace(text, sampleVersionLine, "version: "+version+"\n", 1)
}

// sampleManifestWith adds one line to the second sample tool (create_note), which has no readOnly or public line of
// its own, so the result stays valid YAML without a duplicate key and differs in content from sampleManifest.
func sampleManifestWith(version, extra string) string {
	text := sampleManifest(version)
	if !strings.Contains(text, sampleToolAnchor) {
		panic("sample manifest has no " + sampleToolAnchor)
	}
	return strings.Replace(text, sampleToolAnchor, sampleToolAnchor+"    "+extra+"\n", 1)
}

// readAppDetail follows the same metadata/collection split as the production detail fetcher.
func (f *customAppFixture) readAppDetail(t *testing.T, res *httptest.ResponseRecorder) appDetail {
	t.Helper()
	detail := decodeData[appDetail](t, res)
	var org string
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT tenant_id FROM apps WHERE id=$1`, detail.App.ID).Scan(&org))
	tools := f.get(t, org, "/apps/"+detail.App.ID+"/tools")
	versions := f.get(t, org, "/apps/"+detail.App.ID+"/versions")
	require.Equal(t, http.StatusOK, tools.Code, tools.Body.String())
	require.Equal(t, http.StatusOK, versions.Code, versions.Body.String())
	var raw struct {
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(tools.Body.Bytes(), &raw))
	require.NoError(t, json.Unmarshal(raw.Data, &detail.Tools))
	require.NoError(t, json.Unmarshal(versions.Body.Bytes(), &raw))
	require.NoError(t, json.Unmarshal(raw.Data, &detail.Versions))
	return detail
}
