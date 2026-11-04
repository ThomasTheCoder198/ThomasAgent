package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const (
	widgetsMigration = "20261103000001_widgets.sql"
	widgetID         = "11111111-1111-1111-1111-111111111111"
	otherWidgetID    = "22222222-2222-2222-2222-222222222222"
	visitorID        = "vis_0123456789abcdefghijkl"
	otherVisitorID   = "vis_ABCDEFGHIJKLMNOPQRSTUV"
	appConvID        = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	widgetConvID     = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
)

func insertWidget(t *testing.T, ctx context.Context, db postgres.DBTX, id, org, agent, key string) error {
	t.Helper()
	_, err := db.Exec(ctx, `INSERT INTO widgets (id, tenant_id, agent_id, public_key, retention_days) VALUES ($1, $2, $3, $4, 30)`, id, org, agent, key)
	return err
}

func insertVisitor(t *testing.T, ctx context.Context, db postgres.DBTX, id, org, widget string) error {
	t.Helper()
	_, err := db.Exec(ctx, `INSERT INTO widget_visitors (id, tenant_id, widget_id, credential_hash) VALUES ($1, $2, $3, '\x00')`, id, org, widget)
	return err
}

func TestWidgetMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	user := seedUser(t, pool, "owner@test.local")
	agentA := seedAgent(t, pool, "org-a", "A").String()
	agentA2 := seedAgent(t, pool, "org-a", "A2").String()
	agentB := seedAgent(t, pool, "org-b", "B").String()

	t.Run("widget table checks", func(t *testing.T) {
		_, err := pool.Exec(ctx, `INSERT INTO widgets (id, tenant_id, agent_id, public_key, retention_days) VALUES ($1, 'default', $2, 'wk_x', 30)`, widgetID, agentA)
		require.Error(t, err, "the platform tenant never owns a widget (and is not an organization)")
		require.Error(t, insertWidget(t, ctx, pool, widgetID, "org-a", agentB, "wk_x"), "an agent of another org is a composite FK error")

		require.NoError(t, insertWidget(t, ctx, pool, widgetID, "org-a", agentA, "wk_a"))
		require.Error(t, insertWidget(t, ctx, pool, otherWidgetID, "org-a", agentA, "wk_b"), "one widget per agent")
		require.Error(t, insertWidget(t, ctx, pool, otherWidgetID, "org-a", agentA2, "wk_a"), "the public key is unique")
		require.NoError(t, insertWidget(t, ctx, pool, otherWidgetID, "org-a", agentA2, "wk_b"))

		var visibility, identity, locale string
		var origins []string
		require.NoError(t, pool.QueryRow(ctx, `SELECT citation_visibility, identity_form, locale, allowed_origins FROM widgets WHERE id = $1`, widgetID).
			Scan(&visibility, &identity, &locale, &origins))
		require.Equal(t, []string{"snippet", "off", "vi"}, []string{visibility, identity, locale})
		require.Empty(t, origins, "no origin means it cannot be embedded anywhere")

		for name, set := range map[string]string{
			"accent uppercase":   `accent_color = '#AABBCC'`,
			"accent short":       `accent_color = '#abc'`,
			"visibility":         `citation_visibility = 'full'`,
			"identity":           `identity_form = 'maybe'`,
			"locale":             `locale = 'fr'`,
			"retention zero":     `retention_days = 0`,
			"retention too long": `retention_days = 3651`,
			"negative cap":       `daily_usd = -1`,
		} {
			_, err := pool.Exec(ctx, `UPDATE widgets SET `+set+` WHERE id = $1`, widgetID)
			require.Error(t, err, name)
		}
		_, err = pool.Exec(ctx, `UPDATE widgets SET accent_color = '#0a1b2c', daily_usd = 1.5, visitor_daily_usd = 0.25 WHERE id = $1`, widgetID)
		require.NoError(t, err)
	})

	t.Run("conversation owner check", func(t *testing.T) {
		require.NoError(t, insertVisitor(t, ctx, pool, visitorID, "org-a", widgetID))
		require.Error(t, insertVisitor(t, ctx, pool, "vis_short", "org-a", widgetID), "visitor id is vis_ + 22 base62")
		require.Error(t, insertVisitor(t, ctx, pool, otherVisitorID, "org-b", widgetID), "a visitor cannot name another org's widget")

		const insert = `INSERT INTO conversations (id, tenant_id, agent_id, user_id, channel, widget_id, visitor_id) VALUES ($1, 'org-a', $2, $3, $4, $5, $6)`
		_, err := pool.Exec(ctx, insert, appConvID, agentA, nil, "app", nil, nil)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "an app conversation needs user_id")
		_, err = pool.Exec(ctx, insert, widgetConvID, agentA, nil, "widget", widgetID, nil)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "a widget conversation needs visitor_id")
		_, err = pool.Exec(ctx, insert, widgetConvID, agentA, user, "widget", widgetID, visitorID)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "a widget conversation has no user")
		_, err = pool.Exec(ctx, insert, widgetConvID, agentA, nil, "widget", nil, visitorID)
		require.Error(t, err, "a widget conversation needs widget_id")
		_, err = pool.Exec(ctx, insert, widgetConvID, agentA, nil, "widget", otherWidgetID, visitorID)
		require.True(t, postgres.IsForeignKeyViolation(err), "the visitor belongs to another widget: %v", err)
		_, err = pool.Exec(ctx, insert, appConvID, agentA, user, "app", nil, visitorID)
		require.ErrorContains(t, err, "ck_conversations_channel_owner", "an app conversation has no visitor")
		_, err = pool.Exec(ctx, insert, appConvID, agentA, user, "email", nil, nil)
		require.ErrorContains(t, err, "ck_conversations_channel")

		_, err = pool.Exec(ctx, insert, appConvID, agentA, user, "app", nil, nil)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES (gen_random_uuid(), 'org-a', $1, $2)`, agentA, user)
		require.NoError(t, err, "channel defaults to app, so the existing insert paths are unchanged")
		_, err = pool.Exec(ctx, insert, widgetConvID, agentA, nil, "widget", widgetID, visitorID)
		require.NoError(t, err)
	})

	t.Run("llm_usage columns carry no foreign key", func(t *testing.T) {
		var fks int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid = 'llm_usage'::regclass AND contype = 'f'`).Scan(&fks))
		require.Zero(t, fks, "erasing a visitor must never delete cost rows")
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'llm_usage' AND column_name IN ('widget_id', 'visitor_id')`).Scan(&columns))
		require.Equal(t, 2, columns)
	})

	t.Run("down refuses while a widget conversation exists", func(t *testing.T) {
		require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, widgetsMigration))
		err := postgres.Migrate(ctx, url, migrations.FS, postgres.Down)
		require.ErrorContains(t, err, "widget conversations exist")
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('widgets') IS NOT NULL`).Scan(&present))
		require.True(t, present, "the refused down changed nothing")

		_, err = pool.Exec(ctx, `DELETE FROM conversations WHERE channel = 'widget'`)
		require.NoError(t, err)
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Down))
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('widgets') IS NOT NULL OR to_regclass('widget_visitors') IS NOT NULL`).Scan(&present))
		require.False(t, present)
		var nullable string
		require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_name = 'conversations' AND column_name = 'user_id'`).Scan(&nullable))
		require.Equal(t, "NO", nullable, "user_id is NOT NULL again")
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE (table_name = 'conversations' AND column_name IN ('channel', 'widget_id', 'visitor_id')) OR (table_name = 'llm_usage' AND column_name IN ('widget_id', 'visitor_id'))`).Scan(&columns))
		require.Zero(t, columns)
		var appRows int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM conversations WHERE user_id IS NOT NULL`).Scan(&appRows))
		require.Equal(t, 2, appRows, "app conversations survive the round trip")
	})

	t.Run("up again", func(t *testing.T) {
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
		var present bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('widgets') IS NOT NULL AND to_regclass('widget_visitors') IS NOT NULL`).Scan(&present))
		require.True(t, present)
	})
}
