package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
	"github.com/thomasthecoder198/thomastheragx/backend-core/migrations"
)

const chatAttachmentsMigration = "20261122000001_chat_attachments.sql"

func insertAttachmentRow(ctx context.Context, db postgres.DBTX, org string, conversation, user uuid.UUID) (uuid.UUID, error) {
	id := uuid.New()
	_, err := db.Exec(ctx, `INSERT INTO chat_attachments (id, tenant_id, conversation_id, user_id, name, media_type, size_bytes)
		VALUES ($1, $2, $3, $4, 'a.pdf', 'application/pdf', 5)`, id, org, conversation, user)
	return id, err
}

// Both directions run on the throwaway container of pgtest, never on a dev database (owner rule).
func TestChatAttachmentsMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	url := pool.Config().ConnString()
	seedReadyOrg(t, pool, "org-a")
	user := seedUser(t, pool, "owner@test.local")
	agent := seedAgent(t, pool, "org-a", "A")

	t.Run("table checks", func(t *testing.T) {
		_, err := insertAttachmentRow(ctx, pool, "default", uuid.New(), user)
		require.Error(t, err, "the platform tenant never owns an attachment")
		_, err = insertAttachmentRow(ctx, pool, "no-such-org", uuid.New(), user)
		require.True(t, postgres.IsForeignKeyViolation(err), "tenant must be an organization: %v", err)
		_, err = pool.Exec(ctx, `INSERT INTO chat_attachments (id, tenant_id, conversation_id, user_id, name, media_type, size_bytes)
			VALUES (gen_random_uuid(), 'org-a', gen_random_uuid(), $1, 'a.pdf', 'application/pdf', 0)`, user)
		require.ErrorContains(t, err, "ck_chat_attachments_size")
		_, err = insertAttachmentRow(ctx, pool, "org-a", uuid.New(), user)
		require.NoError(t, err, "no conversation row is needed: the upload comes first")
	})

	t.Run("deleting a conversation marks its attachments for the purge job", func(t *testing.T) {
		conversation := uuid.New()
		_, err := pool.Exec(ctx, `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES ($1, 'org-a', $2, $3)`, conversation, agent, user)
		require.NoError(t, err)
		mine, err := insertAttachmentRow(ctx, pool, "org-a", conversation, user)
		require.NoError(t, err)
		other, err := insertAttachmentRow(ctx, pool, "org-a", uuid.New(), user)
		require.NoError(t, err)

		_, err = pool.Exec(ctx, `DELETE FROM conversations WHERE id = $1`, conversation)
		require.NoError(t, err)
		marked := func(id uuid.UUID) bool {
			var marked bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT delete_requested_at IS NOT NULL FROM chat_attachments WHERE id = $1`, id).Scan(&marked))
			return marked
		}
		require.True(t, marked(mine))
		require.False(t, marked(other), "another conversation's attachment is untouched")
	})

	t.Run("down drops the table and the trigger, up restores them", func(t *testing.T) {
		require.NoError(t, postgres.MigrateDownTo(ctx, url, migrations.FS, chatAttachmentsMigration))
		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Down))
		var table, function bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('chat_attachments') IS NOT NULL`).Scan(&table))
		require.False(t, table)
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_proc WHERE proname = 'mark_conversation_attachments_deleted')`).Scan(&function))
		require.False(t, function)
		_, err := pool.Exec(ctx, `DELETE FROM conversations WHERE tenant_id = 'org-a'`)
		require.NoError(t, err, "conversation deletes work without the trigger")

		require.NoError(t, postgres.Migrate(ctx, url, migrations.FS, postgres.Up))
		require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass('chat_attachments') IS NOT NULL`).Scan(&table))
		require.True(t, table)
	})
}
