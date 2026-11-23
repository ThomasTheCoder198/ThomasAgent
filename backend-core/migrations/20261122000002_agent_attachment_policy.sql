-- +goose Up
-- How an Agent reads attached images (M5 R8). The default keeps every existing Agent on "auto".
ALTER TABLE agents
    ADD COLUMN attachment_policy text NOT NULL DEFAULT 'auto',
    ADD CONSTRAINT ck_agents_attachment_policy CHECK (attachment_policy IN ('auto', 'always_extract', 'native_when_supported'));

-- +goose Down
ALTER TABLE agents
    DROP CONSTRAINT ck_agents_attachment_policy,
    DROP COLUMN attachment_policy;
