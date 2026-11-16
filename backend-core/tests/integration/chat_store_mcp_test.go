package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/mcpcaller"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/postgres/pgtest"
)

// mcpContext is the context of a run started through an MCP key: the tenant of the key and the key as the owner.
func mcpContext(orgID string, keyID, agentID uuid.UUID) context.Context {
	return mcpcaller.With(orgContext(orgID), mcpcaller.Caller{KeyID: keyID, AgentID: agentID})
}

func TestChatStore_MCPKeyOwnsItsConversationOnly(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, "org-a")
	agent := seedAgent(t, pool, "org-a", "A")
	keyA, keyB := uuid.New(), uuid.New()
	require.NoError(t, insertMCPKey(ctx, pool, keyA.String(), "org-a", agent.String(), "a", `\x01`))
	require.NoError(t, insertMCPKey(ctx, pool, keyB.String(), "org-a", agent.String(), "b", `\x02`))
	store := newChatStore(pool)
	conv := uuid.New()
	in := submitInput(conv, agent, "u1", "secret", "a1")
	in.CreateConversation = true

	_, _, err := store.BeginRun(mcpContext("org-a", keyA, agent), in)
	require.NoError(t, err)

	history, err := store.LoadHistory(mcpContext("org-a", keyA, agent), conv, 1, "")
	require.NoError(t, err)
	require.Equal(t, "mcp", history.Conversation.Channel)
	require.NotNil(t, history.Conversation.MCPKeyID)
	require.Equal(t, keyA, *history.Conversation.MCPKeyID)

	_, err = store.LoadHistory(mcpContext("org-a", keyB, agent), conv, 1, "")
	require.Equal(t, errors.CodeConversationNotFound, errors.CodeOf(err))
	_, _, err = store.BeginRun(mcpContext("org-a", keyB, agent), submitInput(conv, agent, "u2", "secret", "a2"))
	require.Equal(t, errors.CodeConversationNotFound, errors.CodeOf(err))
	_, _, err = store.EnsureConversation(mcpContext("org-a", keyB, agent), conv, uuid.Nil, uuid.Nil)
	require.Equal(t, errors.CodeConversationNotFound, errors.CodeOf(err), "another key's id looks like a missing one")
}

func TestChatStore_KeyRunLimit(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Start(t)
	seedReadyOrg(t, pool, "org-a")
	agent := seedAgent(t, pool, "org-a", "A")
	key, other := uuid.New(), uuid.New()
	require.NoError(t, insertMCPKey(ctx, pool, key.String(), "org-a", agent.String(), "a", `\x01`))
	require.NoError(t, insertMCPKey(ctx, pool, other.String(), "org-a", agent.String(), "b", `\x02`))
	store := newChatStore(pool)
	begin := func(keyID uuid.UUID, assistant string) error {
		in := submitInput(uuid.New(), agent, "u-"+assistant, "hi", assistant)
		in.CreateConversation = true
		in.MaxKeyRuns = 1
		_, _, err := store.BeginRun(mcpContext("org-a", keyID, agent), in)
		return err
	}

	require.NoError(t, begin(key, "a1"))

	require.ErrorIs(t, begin(key, "a2"), errors.ErrMCPKeyRunLimit)
	require.NoError(t, begin(other, "a3"), "another key has its own count")
	require.Equal(t, 2, countRows(t, pool, `SELECT count(*) FROM runs WHERE status = 'running'`), "the refused run left no row")
}
