-- +goose Up
-- Agent MCP server. A key belongs to one Agent and is the principal of every conversation an outside app opens
-- through that Agent's MCP endpoint (channel 'mcp'), so history, ledger, budgets and purge treat it like a visitor.
-- Every child pins its tenant with a composite key (rule 11); tenant 'default' never owns a key.
CREATE TABLE agent_mcp_keys (
    id              uuid          PRIMARY KEY,
    tenant_id       text          NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    agent_id        uuid          NOT NULL,
    name            text          NOT NULL,
    -- The first 8 characters of the secret, shown so operators can tell keys apart; never authorises.
    key_prefix      text          NOT NULL,
    -- SHA-256 of the secret (the secret carries 190 bits of entropy, so a plain hash is enough); the secret is never stored.
    key_hash        bytea         NOT NULL,
    rate_per_minute int           NULL,
    daily_cap_usd   numeric(12,4) NULL,
    expires_at      timestamptz   NULL,
    revoked_at      timestamptz   NULL,
    last_used_at    timestamptz   NULL,
    created_at      timestamptz   NOT NULL DEFAULT now(),
    updated_at      timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_agent_mcp_keys_key_hash UNIQUE (key_hash),
    CONSTRAINT uq_agent_mcp_keys_agent_name UNIQUE (agent_id, name),
    -- Target of conversations' composite key: a conversation cannot name a key of another tenant.
    CONSTRAINT uq_agent_mcp_keys_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_agent_mcp_keys_agent FOREIGN KEY (agent_id, tenant_id) REFERENCES agents (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT ck_agent_mcp_keys_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_agent_mcp_keys_rate_per_minute CHECK (rate_per_minute IS NULL OR rate_per_minute BETWEEN 1 AND 600),
    CONSTRAINT ck_agent_mcp_keys_daily_cap_usd CHECK (daily_cap_usd IS NULL OR daily_cap_usd > 0)
);
CREATE INDEX idx_agent_mcp_keys_tenant_agent_created ON agent_mcp_keys (tenant_id, agent_id, created_at, id);
-- Org deletion fence (20261114000002): a key of a deleted or purging org takes no late write. The trigger goes with the table on down.
CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON agent_mcp_keys FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write();

ALTER TABLE conversations
    ADD COLUMN mcp_key_id uuid NULL,
    ADD CONSTRAINT fk_conversations_mcp_key FOREIGN KEY (mcp_key_id, tenant_id) REFERENCES agent_mcp_keys (id, tenant_id) ON DELETE CASCADE,
    DROP CONSTRAINT ck_conversations_channel,
    DROP CONSTRAINT ck_conversations_channel_owner,
    ADD CONSTRAINT ck_conversations_channel CHECK (channel IN ('app', 'widget', 'mcp')),
    ADD CONSTRAINT ck_conversations_channel_owner CHECK (
        (channel = 'app' AND user_id IS NOT NULL AND visitor_id IS NULL AND mcp_key_id IS NULL)
        OR (channel = 'widget' AND user_id IS NULL AND visitor_id IS NOT NULL AND widget_id IS NOT NULL AND mcp_key_id IS NULL)
        OR (channel = 'mcp' AND user_id IS NULL AND visitor_id IS NULL AND widget_id IS NULL AND mcp_key_id IS NOT NULL));
CREATE INDEX idx_conversations_tenant_mcp_key ON conversations (tenant_id, mcp_key_id) WHERE mcp_key_id IS NOT NULL;

-- No foreign key on purpose, as for widget_id: deleting a key or purging a conversation never deletes cost rows,
-- so the daily sums of the key, org and platform cannot be reset.
ALTER TABLE llm_usage ADD COLUMN mcp_key_id uuid NULL;
-- The per-key daily cap sums a key's rows since midnight on every capped call.
CREATE INDEX idx_llm_usage_tenant_mcp_key_created ON llm_usage (tenant_id, mcp_key_id, created_at) WHERE mcp_key_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM conversations WHERE channel = 'mcp') THEN
        RAISE EXCEPTION 'mcp conversations exist: purge them before rolling back the agent_mcp_keys migration';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX idx_llm_usage_tenant_mcp_key_created;
ALTER TABLE llm_usage DROP COLUMN mcp_key_id;
DROP INDEX idx_conversations_tenant_mcp_key;
ALTER TABLE conversations
    DROP CONSTRAINT ck_conversations_channel_owner,
    DROP CONSTRAINT ck_conversations_channel,
    DROP CONSTRAINT fk_conversations_mcp_key,
    DROP COLUMN mcp_key_id,
    ADD CONSTRAINT ck_conversations_channel CHECK (channel IN ('app', 'widget')),
    ADD CONSTRAINT ck_conversations_channel_owner CHECK (
        (channel = 'app' AND user_id IS NOT NULL AND visitor_id IS NULL)
        OR (channel = 'widget' AND user_id IS NULL AND visitor_id IS NOT NULL AND widget_id IS NOT NULL));
DROP TABLE agent_mcp_keys;
