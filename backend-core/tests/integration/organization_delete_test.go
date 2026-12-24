package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	mcprepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/mcpserver/repository"
	orgclient "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/client"
	orgcontroller "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/controller"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/redisx/redistest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

func TestOrganizationDeleteHTTP_DurablePurgeAndIsolation(t *testing.T) {
	for _, ragxStatus := range []int{http.StatusNoContent, http.StatusNotFound, http.StatusServiceUnavailable, http.StatusAccepted} {
		t.Run(http.StatusText(ragxStatus), func(t *testing.T) {
			fake := newFakeRagx(t)
			router, pool, _ := newOrganizationRouter(t, fake)
			cache := redistest.Start(t)
			_, org := createOrg(t, router, "Delete me")
			_, survivor := createOrg(t, router, "Keep me")
			id := org["id"].(string)
			otherID := survivor["id"].(string)
			ctx := platformContext(context.Background())
			orphanRuns := map[string]uuid.UUID{id: uuid.New(), otherID: uuid.New()}
			providerIDs := map[string]uuid.UUID{id: uuid.New(), otherID: uuid.New()}
			for _, tenantID := range []string{id, otherID} {
				_, err := pool.Exec(ctx, `INSERT INTO agents (id, tenant_id, name, kb_id) VALUES ($1,$2,'Agent',$3)`, uuid.New(), tenantID, uuid.New())
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `INSERT INTO secrets (id, tenant_id, key_id, nonce, ciphertext) VALUES ($1,$2,'v1','nonce','secret')`, uuid.New(), tenantID)
				require.NoError(t, err)
				require.NoError(t, cache.Set(ctx, "org:"+tenantID+":cached", "private", 0).Err())
				require.NoError(t, cache.XAdd(ctx, &redis.XAddArgs{Stream: "chat.runs", Values: map[string]any{"tenant_id": tenantID, "payload": "private"}}).Err())
				payload, err := json.Marshal(map[string]string{"runId": orphanRuns[tenantID].String()})
				require.NoError(t, err)
				_, err = pool.Exec(ctx, `INSERT INTO outbox(tenant_id,topic,payload) VALUES($1,'chat.runs',$2)`, tenantID, payload)
				require.NoError(t, err)
				require.NoError(t, cache.Set(ctx, "run:"+orphanRuns[tenantID].String(), "orphaned private stream", 0).Err())
				_, err = pool.Exec(ctx, `INSERT INTO providers(id,tenant_id,kind,name) VALUES($1,$2,'openai','Tenant provider')`, providerIDs[tenantID], tenantID)
				require.NoError(t, err)
				require.NoError(t, cache.Set(ctx, "core:models:"+providerIDs[tenantID].String()+":current", "private model cache", 0).Err())
			}
			path := "/api/v1/orgs/" + id + "?confirmName=" + url.QueryEscape("Delete me")
			ownerID, conversationID, runID := uuid.New(), uuid.New(), uuid.New()
			_, err := pool.Exec(ctx, `INSERT INTO users(id,tenant_id,email,password_hash, kind) VALUES($1,'default','operator@example.test','test-hash', 'platform_admin')`, ownerID)
			require.NoError(t, err)
			var agentID uuid.UUID
			require.NoError(t, pool.QueryRow(ctx, `SELECT id FROM agents WHERE tenant_id=$1`, id).Scan(&agentID))
			_, err = pool.Exec(ctx, `INSERT INTO conversations(id,tenant_id,agent_id,user_id) VALUES($1,$2,$3,$4)`, conversationID, id, agentID, ownerID)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO runs(id,tenant_id,conversation_id,assistant_message_id,status,deadline_at) VALUES($1,$2,$3,'assistant','running',now()+interval '1 minute')`, runID, id, conversationID)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO approvals(id,tenant_id,run_id,conversation_id,tool_call_id,tool_name,input_sha256,status,expires_at) VALUES('approval',$1,$2,$3,'call','tool','sha','pending',now()+interval '1 minute')`, id, runID, conversationID)
			require.NoError(t, err)
			mcpKeyHash := []byte("0123456789abcdef0123456789abcdef")
			mcpKeyID := uuid.New()
			_, err = pool.Exec(ctx, `INSERT INTO agent_mcp_keys(id,tenant_id,agent_id,name,key_prefix,key_hash) VALUES($1,$2,$3,'purge key','mcp_abcd',$4)`, mcpKeyID, id, agentID, mcpKeyHash)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO conversations(id,tenant_id,agent_id,channel,mcp_key_id) VALUES($1,$2,$3,'mcp',$4)`, uuid.New(), id, agentID, mcpKeyID)
			require.NoError(t, err)
			_, err = pool.Exec(ctx, `INSERT INTO llm_usage(call_key,tenant_id,run_id,conversation_id,provider,model_ref,role,cost_usd,cost_source,outcome,request_id,mcp_key_id) VALUES('billable',$1,$2,$3,'openrouter','test-model','chat.fast',0.25,'provider','success','req_org-delete-billing',$4)`, id, runID, conversationID, mcpKeyID)
			require.NoError(t, err)
			wrong := send(router, http.MethodDelete, "/api/v1/orgs/"+id+"?confirmName=wrong", "", nil)
			require.Equal(t, http.StatusBadRequest, wrong.Code, wrong.Body.String())
			refused := send(router, http.MethodDelete, "/api/v1/orgs/default?confirmName=default", "", nil)
			require.Equal(t, http.StatusConflict, refused.Code)
			for range 2 {
				accepted := send(router, http.MethodDelete, path, "", nil)
				require.Equal(t, http.StatusAccepted, accepted.Code, accepted.Body.String())
				require.Equal(t, "ready", dataOf(t, accepted)["ragxStatus"])
				require.NotNil(t, dataOf(t, accepted)["deletedAt"])
			}
			_, err = mcprepository.NewKeyRepo().GetByHash(ctx, pool, mcpKeyHash)
			require.Error(t, err, "a soft-deleted org's MCP key no longer authenticates")
			_, err = pool.Exec(ctx, `UPDATE agent_mcp_keys SET last_used_at=now() WHERE id=$1`, mcpKeyID)
			require.Error(t, err, "late key writes are fenced during the restore window")
			provision := send(router, http.MethodPost, "/api/v1/orgs/"+id+"/provision", "", nil)
			require.Equal(t, http.StatusConflict, provision.Code)
			var runStatus, approvalStatus string
			require.NoError(t, pool.QueryRow(ctx, `SELECT status FROM runs WHERE id=$1`, runID).Scan(&runStatus))
			require.NoError(t, pool.QueryRow(ctx, `SELECT status FROM approvals WHERE run_id=$1`, runID).Scan(&approvalStatus))
			require.Equal(t, "cancelled", runStatus)
			require.Equal(t, "cancelled", approvalStatus)
			var payload []byte
			var queued int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE topic=$1`, orgservice.StreamOrganizationDeletes).Scan(&queued))
			require.Zero(t, queued, "soft delete never queues a purge")
			require.Len(t, fake.calls(), 2, "no ragx call during soft delete")
			scheduler := orgservice.NewRetentionService(pool, func() time.Time { return time.Now().Add(721 * time.Hour) }, 10)
			purging, err := scheduler.EnqueueDue(ctx)
			require.NoError(t, err)
			require.Equal(t, int64(1), purging)
			var audits int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action='organization.delete' AND target_id=$1`, id).Scan(&audits))
			require.Equal(t, 1, audits, "the lifecycle transition is audited once")
			require.NoError(t, pool.QueryRow(ctx, `SELECT payload FROM outbox WHERE topic=$1`, orgservice.StreamOrganizationDeletes).Scan(&payload))
			// Simulate a process dying after one committed batch and before its stream entry was acknowledged.
			count, err := orgrepository.NewDeletionRepo().DeleteBatch(tenant.WithID(ctx, id), pool, "secrets", 1)
			require.NoError(t, err)
			require.Equal(t, int64(1), count)
			caller := fake.caller(t, &bytes.Buffer{})
			policy := retry.NewPolicy(config.RetryConfig{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
			organizations := orgservice.NewOrganizationService(pool, orgrepository.NewOrganizationRepo(), caller, policy, uuid.NewString)
			nonOperator := httpx.NewRouter(httpx.NewSlogErrorLogger(logger(t, &bytes.Buffer{})))
			nonOperator.Use(func(c *gin.Context) {
				c.Request = c.Request.WithContext(tenant.WithID(c.Request.Context(), otherID))
				c.Next()
			})
			nonOperator.DELETE("/api/v1/orgs/:orgId", orgcontroller.NewOrganizationController(organizations, testMaxBodyBytes, testListLimits, 0).HandleDeleteOrganization)
			forbidden := send(nonOperator, http.MethodDelete, path, "", nil)
			require.Equal(t, http.StatusForbidden, forbidden.Code)
			worker := orgservice.NewDeletionService(pool, organizations, caller, orgclient.NewDeletionCache(pool, orgrepository.NewDeletionRepo(), cache, 2, nil), 1, 0)
			fake.setResponder(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(ragxStatus) })
			message := jobs.Message{TenantID: tenant.PlatformID, Payload: payload}
			if ragxStatus == http.StatusServiceUnavailable || ragxStatus == http.StatusAccepted {
				require.Error(t, worker.Handle(ctx, message))
				still := send(router, http.MethodGet, "/api/v1/orgs/"+id, "", nil)
				require.Equal(t, "deleting", dataOf(t, still)["ragxStatus"])
				require.NotNil(t, dataOf(t, still)["ragxErrorCode"])
				fake.setResponder(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) })
			}
			require.NoError(t, worker.Handle(ctx, message))
			last := fake.calls()[len(fake.calls())-1]
			require.Equal(t, http.MethodDelete, last.method)
			require.Equal(t, id, last.claims["oid"])
			require.Equal(t, "org:provision", last.claims["scp"])
			require.NoError(t, worker.Handle(ctx, message), "redelivery after completion is harmless")
			gone := send(router, http.MethodDelete, path, "", nil)
			require.Equal(t, http.StatusNotFound, gone.Code)
			tables, err := orgrepository.NewDeletionRepo().TenantTables(ctx, pool)
			require.NoError(t, err)
			for _, table := range tables {
				var count int
				// Names come from PostgreSQL's catalog, never a client.
				require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM "`+table+`" WHERE tenant_id=$1`, id).Scan(&count))
				require.Zero(t, count, table)
			}
			var untouched int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM agents WHERE tenant_id=$1`, otherID).Scan(&untouched))
			require.Equal(t, 1, untouched)
			var retained int
			require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM llm_usage WHERE tenant_id='default' AND cost_usd=0.25 AND run_id IS NULL AND conversation_id IS NULL AND mcp_key_id IS NULL AND request_id='' AND call_key LIKE 'deleted-usage:%'`).Scan(&retained))
			require.Equal(t, 1, retained)
			require.Equal(t, int64(0), cache.Exists(ctx, "org:"+id+":cached").Val())
			require.Equal(t, int64(1), cache.Exists(ctx, "org:"+otherID+":cached").Val())
			require.Equal(t, int64(0), cache.Exists(ctx, "run:"+orphanRuns[id].String()).Val())
			require.Equal(t, int64(1), cache.Exists(ctx, "run:"+orphanRuns[otherID].String()).Val())
			require.Equal(t, int64(0), cache.Exists(ctx, "core:models:"+providerIDs[id].String()+":current").Val())
			require.Equal(t, int64(1), cache.Exists(ctx, "core:models:"+providerIDs[otherID].String()+":current").Val())
			entries, err := cache.XRange(ctx, "chat.runs", "-", "+").Result()
			require.NoError(t, err)
			require.Len(t, entries, 1)
			require.Equal(t, otherID, entries[0].Values["tenant_id"])
			var parsed map[string]any
			require.NoError(t, json.Unmarshal(payload, &parsed))
			require.Equal(t, id, parsed["orgId"])
		})
	}
}

func TestOrganizationDeleteMigration_UpDownUp(t *testing.T) {
	fake := newFakeRagx(t)
	router, pool, _ := newOrganizationRouter(t, fake)
	_, org := createOrg(t, router, "Rollback test")
	id := org["id"].(string)
	response := send(router, http.MethodDelete, "/api/v1/orgs/"+id+"?confirmName=Rollback+test", "", nil)
	require.Equal(t, http.StatusAccepted, response.Code)
	ctx := context.Background()
	dsn := pool.Config().ConnString()
	require.NoError(t, postgres.Migrate(ctx, dsn, migrations.FS, postgres.Down))
	require.NoError(t, postgres.Migrate(ctx, dsn, migrations.FS, postgres.Down))
	require.NoError(t, postgres.Migrate(ctx, dsn, migrations.FS, postgres.Down))
	var status string
	require.NoError(t, pool.QueryRow(ctx, `SELECT ragx_status FROM organizations WHERE id=$1`, id).Scan(&status))
	require.Equal(t, "ready", status)
	require.NoError(t, postgres.Migrate(ctx, dsn, migrations.FS, postgres.Up))
	_, err := pool.Exec(ctx, `UPDATE organizations SET ragx_status='deleting' WHERE id=$1`, id)
	require.NoError(t, err)
}
