package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	attachmentcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/controller"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"gopkg.in/yaml.v3"

	appcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/appproxy/controller"
	authcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/controller"
	authmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/model"
	authservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/service"
	budgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/budget/controller"
	chatcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/controller"
	chatmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/model"
	chatservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/chat/service"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	evalcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/controller"
	inspectorcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/inspector/controller"
	jobscontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/jobs/controller"
	llmcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/controller"
	mcpservercontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/controller"
	orgcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/controller"
	orgmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/pagination"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/telemetry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	usagecontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/usage/controller"
	widgetcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/controller"
)

const openAPIPath = "../../../contracts/openapi/core.v1.yaml"

func testControllers() ControllerContainer {
	return ControllerContainer{
		AuthController:       authcontroller.NewAuthController(authcontroller.AuthControllerParams{}),
		ProviderController:   llmcontroller.NewProviderController(nil, nil, 1, pagination.Limits{}),
		LLMModelController:   llmcontroller.NewLLMModelController(nil, 1, pagination.Limits{}),
		RoleController:       llmcontroller.NewRoleController(nil, 1),
		OrgRoleController:    llmcontroller.NewOrgRoleController(nil, 1),
		BudgetController:     budgetcontroller.NewBudgetController(nil, 1),
		UsageController:      usagecontroller.NewUsageController(nil, pagination.Limits{}),
		InspectorController:  inspectorcontroller.NewInspectorController(nil),
		CandidateController:  evalcontroller.NewCandidateController(nil, config.ConversationConfig{}, 1),
		JobsController:       jobscontroller.NewJobsController(nil, 1, pagination.Limits{}),
		AttachmentController: attachmentcontroller.NewAttachmentController(nil, pagination.Limits{}, 1, nil, 0),
		MCPKeyController:     mcpservercontroller.NewMCPKeyController(nil, mcpservercontroller.KeyControllerParams{MaxBodyBytes: 1}),

		OrganizationController: orgcontroller.NewOrganizationController(nil, 1, pagination.Limits{}, 0),
		AppProxyController:     appcontroller.NewAppProxyController(nil, 1),
		PublicWidgetController: widgetcontroller.NewPublicWidgetController(nil, httpx.NewClientIPResolver("", nil), 1),
		PublicChatController:   widgetcontroller.NewPublicChatController(nil, httpx.NewClientIPResolver("", nil), config.HTTPConfig{}, 1),
		FrameController:        widgetcontroller.NewFrameController(nil, fstest.MapFS{}, slog.New(slog.NewJSONHandler(io.Discard, nil))),
	}
}

func documentedRoutes(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(openAPIPath)
	require.NoError(t, err)
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	require.NoError(t, yaml.Unmarshal(raw, &doc))
	out := map[string]bool{}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			if method == "parameters" || isPlannedOperation(op) {
				continue
			}
			out[strings.ToUpper(method)+" "+path] = true
		}
	}
	return out
}

// plannedStatus marks an operation the contract describes before its task registers the route (M3b); the task that
// adds the route removes the marker, so a planned operation can never hide an implemented but undocumented route.
const plannedStatus = "planned"

func isPlannedOperation(op any) bool {
	fields, ok := op.(map[string]any)
	return ok && fields["x-status"] == plannedStatus
}

func TestRoutesDocumentedInOpenAPI(t *testing.T) {
	r := httpx.NewRouter(nil)
	registerRoutes(r, testControllers(), middlewares{requestTimeout: time.Second})
	// The public widget routes live on the widget listener's engine; the contract covers both.
	public := httpx.NewRouter(nil)
	registerWidgetListenerRoutes(public, testControllers(), widgetListenerDeps{requestTimeout: time.Second})
	documented := documentedRoutes(t)
	implemented := map[string]bool{}
	var missing []string
	for _, route := range append(r.Routes(), public.Routes()...) {
		key := route.Method + " " + httpx.ContractRoute(route.Path)
		if !documented[key] {
			missing = append(missing, key)
		}
		implemented[key] = true
	}
	sort.Strings(missing)
	require.Empty(t, missing, "add these routes to contracts/openapi/core.v1.yaml, then run task gen")
	var stale []string
	for key := range documented {
		if !implemented[key] {
			stale = append(stale, key)
		}
	}
	sort.Strings(stale)
	require.Empty(t, stale, "remove stale paths from contracts/openapi/core.v1.yaml")
}

func TestRoutes_NoProviderRedirectAndEnvelopedErrors(t *testing.T) {
	r := httpx.NewRouter(nil)
	registerRoutes(r, testControllers(), middlewares{requestTimeout: time.Second})
	for _, tc := range []struct{ method, path, code, body string }{
		{http.MethodPost, "/api/v1/providers", "UNAUTHENTICATED", `"code":"UNAUTHENTICATED"`},
		{http.MethodPost, "/healthz", "METHOD_NOT_ALLOWED", `"code":"METHOD_NOT_ALLOWED"`},
		{http.MethodGet, "/missing", "NOT_FOUND", `"code":"NOT_FOUND"`},
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		require.Contains(t, rec.Body.String(), tc.body)
		require.Empty(t, rec.Header().Get("Location"))
	}
}

func TestRoutes_AppProxyServesOnlySixMethodsBehindTheSession(t *testing.T) {
	r := httpx.NewRouter(nil)
	registerRoutes(r, testControllers(), middlewares{requestTimeout: time.Second})
	path := "/api/v1/orgs/3f2b8c1e-9d4a-4b7e-8f21-0c6d5e4a3b21/apps/ragx/knowledge-bases"
	for _, method := range []string{http.MethodOptions, http.MethodTrace} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		require.Equal(t, http.StatusMethodNotAllowed, rec.Code, method)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code, "the session check runs before RequireOrg and the proxy")
}

// sessionStub authenticates every request as one user of one org; the routes under test only need the middleware chain.
// A zero kind is the platform admin, so the tests that only exercise the middleware chain keep their meaning.
type sessionStub struct {
	authservice.AuthService
	kind authmodel.Kind
}

func (s sessionStub) Authenticate(context.Context, string) (authmodel.User, authmodel.Session, error) {
	kind := s.kind
	if kind == "" {
		kind = authmodel.KindPlatformAdmin
	}
	return authmodel.User{ID: uuid.New(), Kind: kind}, authmodel.Session{TenantID: tenant.PlatformID, CSRFToken: testCSRFToken}, nil
}

type readyOrgs struct{}

func (readyOrgs) GetOrganization(_ context.Context, id string) (orgmodel.Organization, error) {
	return orgmodel.Organization{ID: id, RagxStatus: orgmodel.RagxStatusReady}, nil
}

// deadlineProbe records whether the request context it received carries a deadline.
type deadlineProbe struct {
	chatservice.ChatService
	beginHadDeadline, stopHadDeadline bool
}

func (p *deadlineProbe) Begin(ctx context.Context, _ chatmodel.ChatRequest) (chatmodel.StartedRun, error) {
	_, p.beginHadDeadline = ctx.Deadline()
	return chatmodel.StartedRun{}, errors.ErrRunAlreadyActive // ends the request without a stream
}

func (p *deadlineProbe) Stop(ctx context.Context, _ uuid.UUID) (convmodel.RunStatus, error) {
	_, p.stopHadDeadline = ctx.Deadline()
	return convmodel.RunStatusCancelled, nil
}

// steerProbe records the request context a steer reached the service with.
type steerProbe struct {
	hadDeadline bool
	calls       int
}

func (p *steerProbe) Steer(ctx context.Context, _ uuid.UUID, _ string) error {
	p.calls++
	_, p.hadDeadline = ctx.Deadline()
	return nil
}

// Steer is a short JSON call: it keeps CORE_HTTP_REQUEST_TIMEOUT, and the session, CSRF and org checks run before it.
func TestRoutes_SteerKeepsTheRequestDurationLimitBehindSessionCSRFAndOrg(t *testing.T) {
	probe := &steerProbe{}
	controllers := testControllers()
	controllers.SteerController = chatcontroller.NewSteerController(probe, 1<<20)
	r := httpx.NewRouter(nil)
	registerRoutes(r, controllers, middlewares{authService: sessionStub{}, organizations: readyOrgs{}, requestTimeout: 50 * time.Millisecond})
	path := "/api/v1/orgs/" + routesTestOrg + "/runs/7a6dc18f-0000-4000-8000-000000000007/steer"
	send := func(configure func(*http.Request)) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"text":"x"}`))
		configure(req)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	require.Equal(t, http.StatusUnauthorized, send(func(*http.Request) {}), "no session")
	require.Equal(t, http.StatusForbidden, send(func(req *http.Request) {
		req.AddCookie(&http.Cookie{Name: "thomas_session", Value: "s"})
	}), "no CSRF token")
	require.Zero(t, probe.calls, "neither reached the service")

	require.Equal(t, http.StatusAccepted, send(func(req *http.Request) {
		req.AddCookie(&http.Cookie{Name: "thomas_session", Value: "s"})
		req.Header.Set("X-CSRF-Token", testCSRFToken)
		req.Header.Set("Content-Type", "application/json")
	}))
	require.Equal(t, 1, probe.calls)
	require.True(t, probe.hadDeadline, "POST /runs/{runId}/steer is a short JSON call and keeps the deadline")
}

const (
	testCSRFToken = "csrf-token"
	routesTestOrg = "org-routes"
)

// The chat stream lives as long as a run (CORE_CHAT_RUN_DEADLINE), so it must not inherit CORE_HTTP_REQUEST_TIMEOUT;
// every other route keeps the limit.
func TestRoutes_TheChatStreamIsOutsideTheRequestDurationLimit(t *testing.T) {
	probe := &deadlineProbe{}
	controllers := testControllers()
	controllers.ChatController = chatcontroller.NewChatController(probe, config.HTTPConfig{}, 1<<20)
	r := httpx.NewRouter(nil)
	registerRoutes(r, controllers, middlewares{authService: sessionStub{}, organizations: readyOrgs{}, requestTimeout: 50 * time.Millisecond})
	body := `{"id":"6f5cb07e-0000-4000-8000-000000000006","agentId":"4d3a9e5c-0000-4000-8000-000000000004","trigger":"submit-message",` +
		`"message":{"id":"u1","role":"user","parts":[{"type":"text","text":"x"}]}}`
	send := func(path, payload string) {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
		req.AddCookie(&http.Cookie{Name: "thomas_session", Value: "s"})
		req.Header.Set("X-CSRF-Token", testCSRFToken)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
	}

	send("/api/v1/orgs/"+routesTestOrg+"/chat", body)
	send("/api/v1/orgs/"+routesTestOrg+"/runs/7a6dc18f-0000-4000-8000-000000000007/stop", "")

	require.False(t, probe.beginHadDeadline, "POST /chat must not carry the request-duration deadline")
	require.True(t, probe.stopHadDeadline, "POST /runs/{runId}/stop is a short JSON call and keeps it")
}

// B2-4: only the chat route is traced, and TraceRequests runs before the session check, so a refused request has a span.
func TestRoutes_OnlyTheChatRouteOpensAServerSpan(t *testing.T) {
	exporter := tracetest.NewInMemoryExporter()
	tracer := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter)).Tracer("test")
	r := httpx.NewRouter(nil)
	registerRoutes(r, testControllers(), middlewares{requestTimeout: time.Second, tracer: tracer})

	for _, path := range []string{"/api/v1/providers", "/api/v1/orgs/org-a/chat"} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		require.Equal(t, http.StatusUnauthorized, rec.Code, path)
	}

	spans := exporter.GetSpans()
	require.Len(t, spans, 1)
	require.Equal(t, "POST /api/v1/orgs/{orgId}/chat", spans[0].Name)
}

func TestCoreRuntime_WithoutTracingHasANoopTracerAndNothingToFlush(t *testing.T) {
	rt := &coreRuntime{cfg: config.Config{ShutdownTimeout: time.Second}, telemetry: telemetry.Telemetry{Shutdown: func(context.Context) error { return nil }}}
	_, span := rt.tracer().Start(context.Background(), "x")
	require.False(t, span.IsRecording())
	require.NoError(t, rt.shutdownTelemetry())
}

func TestCoreRuntime_ShutdownFlushesTracing(t *testing.T) {
	flushed := false
	rt := &coreRuntime{
		cfg:       config.Config{ShutdownTimeout: time.Second},
		telemetry: telemetry.Telemetry{Shutdown: func(context.Context) error { return nil }},
		tracing:   telemetry.Tracing{Shutdown: func(context.Context) error { flushed = true; return nil }},
	}
	require.NoError(t, rt.shutdownTelemetry())
	require.True(t, flushed)
}
