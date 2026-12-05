package integration

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"io"
	"log/slog"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	orgmiddleware "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/middleware"
	orgrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/repository"
	orgservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/organization/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/audit"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/jobs"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/retry"
	widgetrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
)

func TestOrganizationSoftDelete_RestoreWindow(t *testing.T) {
	fake := newFakeRagx(t)
	router, pool, logs := newOrganizationRouter(t, fake)
	ctx := platformContext(context.Background())
	policy := retry.NewPolicy(config.RetryConfig{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
	svc := orgservice.NewOrganizationService(pool, orgrepository.NewOrganizationRepo(), fake.caller(t, logs), policy, uuid.NewString, orgservice.WithDeletionRetention(720*time.Hour, time.Now))
	router.GET("/api/v1/orgs/:orgId/check", orgmiddleware.RequireOrg(svc), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	_, org := createOrg(t, router, "Restore me")
	_, other := createOrg(t, router, "Other")
	id := org["id"].(string)
	path := "/api/v1/orgs/" + id
	agentID := uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO agents(id,tenant_id,name,kb_id) VALUES($1,$2,'preserved',$3)`, agentID, id, fixedDefaultKB)
	require.NoError(t, err)
	ownerID, conversationID, widgetID := uuid.New(), uuid.New(), uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO users(id,tenant_id,email,password_hash, kind) VALUES($1,'default','restore@example.test','hash', 'platform_admin')`, ownerID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO conversations(id,tenant_id,agent_id,user_id,updated_at) VALUES($1,$2,$3,$4,now()-interval '2 days')`, conversationID, id, agentID, ownerID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO audit_events(tenant_id,actor,action,target_type,created_at) VALUES($1,'operator','tool.call','tool',now()-interval '2 days')`, id)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO widgets(id,tenant_id,agent_id,public_key,retention_days) VALUES($1,$2,$3,'restore-public-key',1)`, widgetID, id, agentID)
	require.NoError(t, err)
	deleted := send(router, http.MethodDelete, path+"?confirmName=Restore+me", "", nil)
	require.Equal(t, http.StatusAccepted, deleted.Code, deleted.Body.String())
	require.NotNil(t, dataOf(t, deleted)["deletedAt"])
	deletedAt, err := time.Parse(time.RFC3339Nano, dataOf(t, deleted)["deletedAt"].(string))
	require.NoError(t, err)
	purgeAfter, err := time.Parse(time.RFC3339Nano, dataOf(t, deleted)["purgeAfter"].(string))
	require.NoError(t, err)
	require.Equal(t, 720*time.Hour, purgeAfter.Sub(deletedAt))
	require.Len(t, fake.calls(), 2)
	require.Len(t, listOf(t, send(router, http.MethodGet, "/api/v1/orgs", "", nil)), 1)
	require.Len(t, listOf(t, send(router, http.MethodGet, "/api/v1/orgs?deleted=true&q=Restore", "", nil)), 1)
	require.Equal(t, http.StatusConflict, send(router, http.MethodGet, path+"/check", "", nil).Code)
	require.Equal(t, http.StatusNoContent, send(router, http.MethodGet, "/api/v1/orgs/"+other["id"].(string)+"/check", "", nil).Code)
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM agents WHERE tenant_id=$1 AND id=$2`, id, agentID).Scan(&count))
	require.Equal(t, 1, count)
	_, err = pool.Exec(ctx, `INSERT INTO agents(id,tenant_id,name,kb_id) VALUES($1,$2,'late write',$3)`, uuid.New(), id, fixedDefaultKB)
	require.Error(t, err)
	_, err = pool.Exec(ctx, `DELETE FROM agents WHERE tenant_id=$1`, id)
	require.Error(t, err, "late deletes must preserve restorable data")
	purged, err := convrepository.NewConversationRepo().PurgeInactiveAcrossTenants(ctx, pool, time.Now(), 10)
	require.NoError(t, err)
	require.Zero(t, purged, "retention must leave deleted org conversations intact")
	auditRetention := audit.NewRetention(pool, config.AuditRetentionConfig{ToolCallRetention: time.Hour, RetentionBatch: 10}, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	purged, err = auditRetention.PurgeToolCalls(ctx)
	require.NoError(t, err)
	require.Zero(t, purged)
	widgets, err := widgetrepository.NewRetentionRepo().ListAcrossTenants(ctx, pool)
	require.NoError(t, err)
	require.Empty(t, widgets)
	_, err = widgetrepository.NewWidgetRepo().GetByKey(ctx, pool, "restore-public-key")
	require.Error(t, err)
	scheduler := orgservice.NewRetentionService(pool, func() time.Time { return purgeAfter.Add(-time.Second) }, 10)
	n, err := scheduler.EnqueueDue(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	// A stale pre-retention message must not run the destructive handler.
	worker := orgservice.NewDeletionService(pool, svc, nil, nil, 1, 0)
	require.NoError(t, worker.Handle(ctx, jobs.Message{Payload: []byte(`{"orgId":"` + id + `"}`)}))
	_, replacement := createOrg(t, router, "Restore me")
	refused := send(router, http.MethodPost, path+"/restore", "", nil)
	require.Equal(t, http.StatusConflict, refused.Code, refused.Body.String())
	require.Equal(t, string(errors.CodeOrgNameTaken), errorOf(t, refused)["code"])
	renamed := send(router, http.MethodPatch, "/api/v1/orgs/"+replacement["id"].(string), `{"name":"Replacement renamed"}`, nil)
	require.Equal(t, http.StatusOK, renamed.Code)
	restored := send(router, http.MethodPost, path+"/restore", "", nil)
	require.Equal(t, http.StatusOK, restored.Code, restored.Body.String())
	require.Nil(t, dataOf(t, restored)["deletedAt"])
	require.Nil(t, dataOf(t, restored)["purgeAfter"])
	require.Equal(t, org["defaultKnowledgeBaseId"], dataOf(t, restored)["defaultKnowledgeBaseId"])
	require.Equal(t, http.StatusNoContent, send(router, http.MethodGet, path+"/check", "", nil).Code)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM agents WHERE tenant_id=$1 AND id=$2`, id, agentID).Scan(&count))
	require.Equal(t, 1, count)
	require.Equal(t, http.StatusAccepted, send(router, http.MethodDelete, path+"?confirmName=Restore+me", "", nil).Code)
	scheduler = orgservice.NewRetentionService(pool, func() time.Time { return time.Now().Add(721 * time.Hour) }, 10)
	n, err = scheduler.EnqueueDue(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	n, err = scheduler.EnqueueDue(ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	refused = send(router, http.MethodPost, path+"/restore", "", nil)
	require.Equal(t, http.StatusConflict, refused.Code)
	require.Equal(t, string(errors.CodeOrgRestoreConflict), errorOf(t, refused)["code"])
}

func TestOrganizationSoftDelete_RestorePurgeRace(t *testing.T) {
	fake := newFakeRagx(t)
	router, pool, logs := newOrganizationRouter(t, fake)
	ctx := platformContext(context.Background())
	policy := retry.NewPolicy(config.RetryConfig{MaxAttempts: 1, BaseDelay: time.Millisecond, MaxDelay: time.Millisecond})
	svc := orgservice.NewOrganizationService(pool, orgrepository.NewOrganizationRepo(), fake.caller(t, logs), policy, uuid.NewString)
	for i := range 10 {
		_, org := createOrg(t, router, "Race "+uuid.NewString())
		id := org["id"].(string)
		_, err := pool.Exec(ctx, `UPDATE organizations SET deleted_at=now()-interval '2 days',purge_after=now()-interval '1 day' WHERE id=$1`, id)
		require.NoError(t, err)
		scheduler := orgservice.NewRetentionService(pool, time.Now, 1)
		var wg sync.WaitGroup
		wg.Add(2)
		var restoreErr, purgeErr error
		go func() { defer wg.Done(); _, restoreErr = svc.RestoreOrganization(ctx, id) }()
		go func() { defer wg.Done(); _, purgeErr = scheduler.EnqueueDue(ctx) }()
		wg.Wait()
		require.NoError(t, purgeErr, "iteration %d", i)
		current, err := svc.GetOrganization(ctx, id)
		require.NoError(t, err)
		var queued int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE topic=$1 AND payload->>'orgId'=$2`, orgservice.StreamOrganizationDeletes, id).Scan(&queued))
		if restoreErr == nil {
			require.Nil(t, current.DeletedAt)
			require.Nil(t, current.PurgeStartedAt)
			require.Zero(t, queued)
		} else {
			require.ErrorIs(t, restoreErr, errors.ErrOrgRestoreConflict)
			require.NotNil(t, current.PurgeStartedAt)
			require.Equal(t, 1, queued)
		}
	}
}
