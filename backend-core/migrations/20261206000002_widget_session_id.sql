-- +goose Up
-- A widget conversation belongs to the page session that opened it (RBAC plan D10): the public routes read only the
-- caller's own session, so a shared computer cannot reopen earlier chats. Rows from before this change keep NULL and
-- are therefore never publicly readable again; the operator side ignores the column.
ALTER TABLE conversations ADD COLUMN widget_session_id uuid NULL;
CREATE INDEX idx_conversations_widget_session ON conversations (widget_id, widget_session_id) WHERE widget_session_id IS NOT NULL;

-- +goose Down
DROP INDEX idx_conversations_widget_session;
ALTER TABLE conversations DROP COLUMN widget_session_id;
