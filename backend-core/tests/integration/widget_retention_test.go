package integration

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	convrepo "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/tenant"
	widgetrepo "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/repository"
	widgetservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/widget/service"
)

func TestWidgetRetention_TenantsWindowsVisitorsAndAppIsolation(t *testing.T) {
	pool := pgtest.Start(t)
	ctx := t.Context()
	now := time.Now().UTC()
	var widgetConversations []uuid.UUID
	for index, org := range []string{"widget-retention-a", "widget-retention-b"} {
		days := []int{1, 90}[index]
		agent, user, wid := uuid.New(), uuid.New(), uuid.New()
		_, err := pool.Exec(ctx, `INSERT INTO organizations(id,tenant_id,name,external_parsing) VALUES($1,'default',$1,true)`, org)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO users(id,tenant_id,email,password_hash, kind) VALUES($1,$2,$3,'hash', 'platform_admin')`, user, org, org+"@example.com")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO agents(id,tenant_id,name,kb_id) VALUES($1,$2,'retention',$3)`, agent, org, uuid.New())
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO widgets(id,tenant_id,agent_id,public_key,retention_days) VALUES($1,$2,$3,$4,$5)`, wid, org, agent, "wk_"+uuid.NewString(), days)
		require.NoError(t, err)
		for visitorIndex, age := range []time.Duration{100 * 24 * time.Hour, 2 * 24 * time.Hour, 0, time.Duration(days) * 24 * time.Hour} {
			vid := "vis_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:22]
			_, err = pool.Exec(ctx, `INSERT INTO widget_visitors(id,tenant_id,widget_id,credential_hash,last_seen_at) VALUES($1,$2,$3,'hash',$4)`, vid, org, wid, now.Add(-age))
			require.NoError(t, err)
			cid := uuid.New()
			widgetConversations = append(widgetConversations, cid)
			_, err = pool.Exec(ctx, `INSERT INTO conversations(id,tenant_id,agent_id,channel,widget_id,visitor_id,updated_at) VALUES($1,$2,$3,'widget',$4,$5,$6)`, cid, org, agent, wid, vid, now.Add(-age))
			require.NoError(t, err)
			if visitorIndex == 0 {
				_, err = pool.Exec(ctx, `INSERT INTO llm_usage(id,tenant_id,run_id,provider,model_ref,role,widget_id,visitor_id,cost_usd,call_key,cost_source,outcome) VALUES($1,$2,$3,'fixture','fixture','chat',$4,$5,1,$5,'provider','success')`, uuid.New(), org, uuid.New(), wid, vid)
				require.NoError(t, err)
			}
		}
		cid := uuid.New()
		_, err = pool.Exec(ctx, `INSERT INTO conversations(id,tenant_id,agent_id,user_id,updated_at) VALUES($1,$2,$3,$4,$5)`, cid, org, agent, user, now.Add(-100*24*time.Hour))
		require.NoError(t, err)
	}
	generic := convservice.NewRetentionService(pool, convrepo.NewConversationRepo(), config.ConversationConfig{Retention: 24 * time.Hour, RetentionPurgeBatch: 1}, func() time.Time { return now })
	count, err := generic.PurgeInactiveConversations(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	var remaining int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM conversations WHERE id=ANY($1)`, widgetConversations).Scan(&remaining))
	require.Equal(t, 8, remaining)
	// Wrong tenant cannot purge the other widget, even with its id.
	repo := widgetrepo.NewRetentionRepo()
	var other uuid.UUID
	require.NoError(t, pool.QueryRow(ctx, `SELECT id FROM widgets WHERE tenant_id='widget-retention-b'`).Scan(&other))
	count, err = repo.PurgeConversations(tenant.WithID(ctx, "widget-retention-a"), pool, other, now, 1)
	require.NoError(t, err)
	require.Zero(t, count)
	// Fresh app rows survive the widget purge, including in the one-day widget tenant.
	for _, org := range []string{"widget-retention-a", "widget-retention-b"} {
		_, err = pool.Exec(ctx, `INSERT INTO conversations(id,tenant_id,agent_id,user_id,updated_at) SELECT $1,$2,a.id,u.id,$3 FROM agents a JOIN users u ON u.tenant_id=a.tenant_id WHERE a.tenant_id=$2`, uuid.New(), org, now.Add(-100*24*time.Hour))
		require.NoError(t, err)
	}
	svc := widgetservice.NewRetentionService(pool, postgres.NewTransactor(pool), repo, config.WidgetConfig{PurgeBatch: 1}, func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	count, err = svc.PurgeInactiveConversations(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM conversations`).Scan(&remaining))
	require.Equal(t, 7, remaining)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM widget_visitors`).Scan(&remaining))
	require.Equal(t, 5, remaining)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM llm_usage WHERE visitor_id IS NULL AND cost_usd=1`).Scan(&remaining))
	require.Equal(t, 2, remaining)
	count, err = svc.PurgeInactiveConversations(ctx)
	require.NoError(t, err)
	require.Zero(t, count)
}
