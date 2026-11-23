-- +goose Up
-- Chat attachments (M5 5.2). Core owns who may see a file; ragx owns the bytes, extraction and status, so this row holds
-- no status. conversation_id has no foreign key on purpose: the upload comes before the conversation row (the first
-- message creates it), and the purge job removes a row whose conversation never appeared.
CREATE TABLE chat_attachments (
    id                  uuid        PRIMARY KEY,
    tenant_id           text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    conversation_id     uuid        NOT NULL,
    user_id             uuid        NOT NULL,
    name                text        NOT NULL,
    media_type          text        NOT NULL,
    size_bytes          bigint      NOT NULL,
    vision_text         text        NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    delete_requested_at timestamptz NULL,
    CONSTRAINT ck_chat_attachments_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_chat_attachments_size CHECK (size_bytes > 0)
);
CREATE INDEX idx_chat_attachments_tenant_conversation ON chat_attachments (tenant_id, conversation_id, created_at, id);
-- The purge job scans by age and by the delete marker across tenants.
CREATE INDEX idx_chat_attachments_created ON chat_attachments (created_at);
CREATE INDEX idx_chat_attachments_delete_requested ON chat_attachments (delete_requested_at) WHERE delete_requested_at IS NOT NULL;
-- Org deletion fence (20261114000002): a deleted or purging org takes no late write. The trigger goes with the table on down.
CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON chat_attachments FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write();

-- A conversation's attachments are marked in the same statement that deletes it, so every path (the user's delete, the
-- retention purge, an Agent or org cascade) hands them to the purge job without each caller remembering to. The fence
-- above lets a nested trigger write through (pg_trigger_depth() > 1).
-- +goose StatementBegin
CREATE FUNCTION mark_conversation_attachments_deleted() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE chat_attachments SET delete_requested_at = now()
        WHERE tenant_id = OLD.tenant_id AND conversation_id = OLD.id AND delete_requested_at IS NULL;
    RETURN OLD;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER mark_conversation_attachments_deleted AFTER DELETE ON conversations FOR EACH ROW EXECUTE FUNCTION mark_conversation_attachments_deleted();

-- +goose Down
DROP TRIGGER mark_conversation_attachments_deleted ON conversations;
DROP FUNCTION mark_conversation_attachments_deleted();
DROP TABLE chat_attachments;
