package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	agentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/agent/repository"
	attachmentrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/repository"
	attachmentservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/attachment/service"
	convrepository "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/repository"
	convservice "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/service"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/config"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
)

type purgeFixture struct {
	pool    *pgxpool.Pool
	ragx    *fakeRagx
	service attachmentservice.AttachmentPurgeService
	user    uuid.UUID
	agent   uuid.UUID
	cfg     config.AttachmentConfig
}

func newPurgeFixture(t *testing.T) *purgeFixture {
	t.Helper()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, "org-a")
	seedReadyOrg(t, pool, "org-b")
	fake := newFakeRagx(t)
	fake.setResponder(ragxStatus(http.StatusNoContent))
	cfg := attachmentTestConfig()
	cfg.PurgeBatch = 2
	service := attachmentservice.NewAttachmentPurgeService(attachmentservice.PurgeDeps{
		DB: pool, Repo: attachmentrepository.NewAttachmentRepo(), Ragx: fake.caller(t, discardWriter{}), Config: cfg, Log: logger(t, discardWriter{}),
	})
	return &purgeFixture{pool: pool, ragx: fake, service: service, user: seedUser(t, pool, "owner@test.local"), agent: seedAgent(t, pool, "org-a", "A"), cfg: cfg}
}

type discardWriter struct{}

func (discardWriter) Write(p []byte) (int, error) { return len(p), nil }

// attachment inserts a row aged by age in the org, for the conversation.
func (f *purgeFixture) attachment(t *testing.T, org string, conversation uuid.UUID, age time.Duration) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := f.pool.Exec(context.Background(), `INSERT INTO chat_attachments (id, tenant_id, conversation_id, user_id, name, media_type, size_bytes, created_at)
		VALUES ($1, $2, $3, $4, 'a.pdf', 'application/pdf', 5, now() - make_interval(secs => $5))`, id, org, conversation, f.user, age.Seconds())
	require.NoError(t, err)
	return id
}

func (f *purgeFixture) conversation(t *testing.T, org string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	agent := f.agent
	if org != "org-a" {
		agent = seedAgent(t, f.pool, org, "B")
	}
	_, err := f.pool.Exec(context.Background(), `INSERT INTO conversations (id, tenant_id, agent_id, user_id) VALUES ($1, $2, $3, $4)`, id, org, agent, f.user)
	require.NoError(t, err)
	return id
}

func (f *purgeFixture) exists(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	var present bool
	require.NoError(t, f.pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM chat_attachments WHERE id = $1)`, id).Scan(&present))
	return present
}

func (f *purgeFixture) deletes() []ragxCall {
	var out []ragxCall
	for _, call := range f.ragx.calls() {
		if call.method == http.MethodDelete && strings.HasPrefix(call.path, "/v1/attachments/") {
			out = append(out, call)
		}
	}
	return out
}

func TestAttachmentPurge_Expired(t *testing.T) {
	f := newPurgeFixture(t)
	conversation := f.conversation(t, "org-a")
	old := f.attachment(t, "org-a", conversation, 31*24*time.Hour)
	fresh := f.attachment(t, "org-a", conversation, time.Hour)

	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.False(t, f.exists(t, old))
	require.True(t, f.exists(t, fresh))
	calls := f.deletes()
	require.Len(t, calls, 1)
	require.Equal(t, "/v1/attachments/"+old.String(), calls[0].path)
	require.Equal(t, conversation.String(), calls[0].claims["cv"], "ragx is asked under the attachment's own conversation")
	require.Equal(t, "org-a", calls[0].claims["oid"], "and under its own org, taken from the row")
	require.Equal(t, "attachment:write", calls[0].claims["scp"])
	require.NotContains(t, calls[0].claims, "kb")
}

func TestAttachmentPurge_DeletedConversation(t *testing.T) {
	f := newPurgeFixture(t)
	ctx := conversationContext("org-a", f.user)
	byUser := f.conversation(t, "org-a")
	byRetention := f.conversation(t, "org-a")
	kept := f.conversation(t, "org-a")
	a1 := f.attachment(t, "org-a", byUser, time.Minute)
	a2 := f.attachment(t, "org-a", byRetention, time.Minute)
	a3 := f.attachment(t, "org-a", kept, time.Minute)

	conversations := convservice.NewConversationService(f.pool, convrepository.NewConversationRepo(), convrepository.NewMessageRepo(), convrepository.NewRunRepo(),
		agentrepository.NewAgentRepo(), nil, config.ConversationConfig{PageDefaultLimit: 2, PageMaxLimit: 5}, nil, logger(t, discardWriter{}))
	require.NoError(t, conversations.Delete(ctx, byUser), "the user's delete")
	_, err := f.pool.Exec(context.Background(), `UPDATE conversations SET updated_at = now() - interval '400 days' WHERE id = $1`, byRetention)
	require.NoError(t, err)
	retention := convservice.NewRetentionService(f.pool, convrepository.NewConversationRepo(), config.ConversationConfig{Retention: 24 * time.Hour, RetentionPurgeBatch: 10}, time.Now)
	_, err = retention.PurgeInactiveConversations(context.Background())
	require.NoError(t, err, "the retention purge")

	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 2, removed, "both deleted conversations' files go within one purge run, in two batches of two at most")
	require.False(t, f.exists(t, a1))
	require.False(t, f.exists(t, a2))
	require.True(t, f.exists(t, a3), "a live conversation keeps its files")
	require.Len(t, f.deletes(), 2)
}

func TestAttachmentPurge_OrphanAfterGrace(t *testing.T) {
	f := newPurgeFixture(t)
	orphan := f.attachment(t, "org-a", uuid.New(), 25*time.Hour)
	waiting := f.attachment(t, "org-a", uuid.New(), 23*time.Hour)

	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.False(t, f.exists(t, orphan))
	require.True(t, f.exists(t, waiting), "the first message may still be on its way within the grace")
}

func TestAttachmentPurge_RagxDownKeepsTheRow(t *testing.T) {
	f := newPurgeFixture(t)
	conversation := f.conversation(t, "org-a")
	old := f.attachment(t, "org-a", conversation, 31*24*time.Hour)
	f.ragx.setResponder(ragxError(http.StatusInternalServerError, "INTERNAL_ERROR"))

	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err, "a ragx outage is not the job's failure")
	require.Zero(t, removed)
	require.True(t, f.exists(t, old), "the row stays so the next run retries")

	f.ragx.setResponder(ragxStatus(http.StatusNoContent))
	removed, err = f.service.Purge(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.False(t, f.exists(t, old))
}

func TestAttachmentPurge_AnAlreadyGoneAttachmentIsStillDropped(t *testing.T) {
	f := newPurgeFixture(t)
	old := f.attachment(t, "org-a", f.conversation(t, "org-a"), 31*24*time.Hour)
	f.ragx.setResponder(ragxError(http.StatusNotFound, "ATTACHMENT_NOT_FOUND"))
	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.False(t, f.exists(t, old))
}

func TestAttachmentPurge_LeavesAnOrgBeingDeletedToItsOwnPurge(t *testing.T) {
	f := newPurgeFixture(t)
	old := f.attachment(t, "org-b", f.conversation(t, "org-b"), 31*24*time.Hour)
	_, err := f.pool.Exec(context.Background(), `UPDATE organizations SET deleted_at = now(), purge_after = now() + interval '30 days' WHERE id = 'org-b'`)
	require.NoError(t, err)

	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err)
	require.Zero(t, removed)
	require.True(t, f.exists(t, old), "the org purge deletes its rows and ragx purges its bucket")
	require.Empty(t, f.deletes())
}

func TestAttachmentPurge_AMarkedRowGoesAtOnce(t *testing.T) {
	f := newPurgeFixture(t)
	marked := f.attachment(t, "org-a", f.conversation(t, "org-a"), time.Minute)
	_, err := f.pool.Exec(context.Background(), `UPDATE chat_attachments SET delete_requested_at = now() WHERE id = $1`, marked)
	require.NoError(t, err)
	removed, err := f.service.Purge(context.Background())
	require.NoError(t, err)
	require.EqualValues(t, 1, removed)
	require.False(t, f.exists(t, marked))
}
