package integration

import (
	"bytes"
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	llmmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/llmprovider/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

func TestRoles_RemovedRolesAreValidationErrors(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	seedReadyOrg(t, fixture.pool, "org-a")
	orgRouter := newOrgRoleRouter(t, fixture)
	id := seedChatModel(t, fixture, provider, "all", llmmodel.CapabilityChat, llmmodel.CapabilityTools,
		llmmodel.CapabilityVision, llmmodel.CapabilityRerank, llmmodel.CapabilityDecision)
	for _, role := range []string{"embedding", "rerank", "unknown", "eval_judge"} {
		t.Run(role, func(t *testing.T) {
			res := send(router, http.MethodPut, "/api/v1/model-roles/"+role, `{"modelId":"`+id.String()+`"}`, nil)
			require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
			require.Equal(t, "VALIDATION_FAILED", errorOf(t, res)["code"])
			require.Contains(t, res.Body.String(), `"field":"role"`)
			orgRes := send(orgRouter, http.MethodPut, "/api/v1/orgs/org-a/model-roles/"+role, `{"modelId":"`+id.String()+`"}`, nil)
			require.Equal(t, http.StatusBadRequest, orgRes.Code, orgRes.Body.String())
			require.Equal(t, "VALIDATION_FAILED", errorOf(t, orgRes)["code"])
		})
	}
}

func TestRolesCleanupMigration_UpDown(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := context.Background()
	url := pool.Config().ConnString()
	const migration = "20261031000002_cleanup_core_roles.sql"
	_, err := migrations.FS.ReadFile(migration)
	require.NoError(t, err)
	// Not a bare Down: later migrations (custom_apps) sit above this one.
	downThroughMigration(t, ctx, url, migration)
	var constraint string
	require.NoError(t, pool.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'model_roles_role_check'`).Scan(&constraint))
	require.Contains(t, constraint, "vision", "down restores the previous role constraint")
	_, err = pool.Exec(ctx, `INSERT INTO providers (id, tenant_id, kind, name) VALUES ($1, 'default', 'openai', 'cleanup')`, uuid.MustParse("01330bbc-8385-41bd-98ac-51200ac9fec1"))
	require.NoError(t, err)
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	id := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO models (id, tenant_id, provider_id, model_ref, display_name) VALUES ($1, 'default', '01330bbc-8385-41bd-98ac-51200ac9fec1', 'cleanup', 'Cleanup')`, id)
	require.NoError(t, err)
	for _, role := range []string{"chat.default", "chat.fast", "decision", "embedding", "rerank", "vision"} {
		for _, tenantID := range []string{"default", "org-a", "org-b"} {
			_, err = pool.Exec(ctx, `INSERT INTO model_roles (tenant_id, role, model_id) VALUES ($1, $2, $3)`, tenantID, role, id)
			require.NoError(t, err)
		}
	}
	for _, tenantID := range []string{"org-a", "org-b"} {
		_, err = pool.Exec(ctx, `INSERT INTO agents (id, tenant_id, name, kb_id, model_overrides) VALUES ($1, $2, 'cleanup', $3, jsonb_build_object('chat.default',$4::text,'chat.fast',$4::text,'vision',$4::text,'embedding',$4::text,'rerank',$4::text))`, uuid.New(), tenantID, uuid.New(), id.String())
		require.NoError(t, err)
	}
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
	for _, tenantID := range []string{"default", "org-a", "org-b"} {
		var roles []string
		require.NoError(t, pool.QueryRow(ctx, `SELECT array_agg(role ORDER BY role) FROM model_roles WHERE tenant_id = $1`, tenantID).Scan(&roles))
		require.Equal(t, []string{"chat.default", "chat.fast", "decision", "vision"}, roles)
	}
	for _, tenantID := range []string{"org-a", "org-b"} {
		var overrides map[string]string
		require.NoError(t, pool.QueryRow(ctx, `SELECT model_overrides FROM agents WHERE name = 'cleanup' AND tenant_id = $1`, tenantID).Scan(&overrides))
		require.Equal(t, map[string]string{"chat.default": id.String(), "chat.fast": id.String(), "vision": id.String()}, overrides)
	}
	for _, role := range []string{"embedding", "rerank", "unknown", "eval_judge"} {
		_, err = pool.Exec(ctx, `INSERT INTO model_roles (tenant_id, role, model_id) VALUES ('default', $1, $2)`, role, id)
		require.ErrorContains(t, err, "model_roles_role_check")
	}
	downThroughMigration(t, ctx, url, migration)
	require.NoError(t, pool.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'model_roles_role_check'`).Scan(&constraint))
	require.Contains(t, constraint, "embedding")
	require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
}

func TestAgentHTTP_RejectsRemovedOverrideRoles(t *testing.T) {
	f := newAgentFixture(t)
	kb := uuid.New()
	f.ragx.setResponder(kbResponder(map[uuid.UUID]string{kb: "KB"}))
	for _, role := range []string{"embedding", "rerank"} {
		res := send(f.router, http.MethodPost, "/api/v1/orgs/org-a/agents", `{"name":"cleanup","kbId":"`+kb.String()+`","modelOverrides":{"`+role+`":"`+uuid.NewString()+`"}}`, nil)
		require.Equal(t, http.StatusBadRequest, res.Code, res.Body.String())
		require.Equal(t, "VALIDATION_FAILED", errorOf(t, res)["code"])
		require.Contains(t, res.Body.String(), "modelOverrides."+role)
	}
}

func TestRoles_VisionIsAssignable(t *testing.T) {
	router, fixture := newProviderRouter(t, &bytes.Buffer{})
	provider := seedProvider(t, fixture)
	seedReadyOrg(t, fixture.pool, "org-a")
	orgRouter := newOrgRoleRouter(t, fixture)
	id := seedChatModel(t, fixture, provider, "vision", llmmodel.CapabilityVision)
	for name, target := range map[string]struct {
		router http.Handler
		path   string
	}{
		"platform": {router, "/api/v1/model-roles/vision"},
		"org":      {orgRouter, "/api/v1/orgs/org-a/model-roles/vision"},
	} {
		t.Run(name, func(t *testing.T) {
			res := send(target.router, http.MethodPut, target.path, `{"modelId":"`+id.String()+`"}`, nil)
			require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		})
	}
}

func TestAgentHTTP_AcceptsVisionOverride(t *testing.T) {
	f := newAgentFixture(t)
	kb := uuid.New()
	f.ragx.setResponder(kbResponder(map[uuid.UUID]string{kb: "KB"}))
	provider := seedProvider(t, f.llm)
	id := seedChatModel(t, f.llm, provider, "vision", llmmodel.CapabilityVision)
	res := send(f.router, http.MethodPost, "/api/v1/orgs/org-a/agents", `{"name":"vision","kbId":"`+kb.String()+`","modelOverrides":{"vision":"`+id.String()+`"}}`, nil)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	require.Equal(t, map[string]any{"vision": id.String()}, dataOf(t, res)["modelOverrides"])
	agentID := dataOf(t, res)["id"].(string)
	res = send(f.router, http.MethodPatch, "/api/v1/orgs/org-a/agents/"+agentID, `{"modelOverrides":{"vision":null}}`, nil)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	require.Equal(t, map[string]any{}, dataOf(t, res)["modelOverrides"])
}
