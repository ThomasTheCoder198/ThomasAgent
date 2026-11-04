-- +goose Up
-- Public widget (M7 7.1-3, index R2). A widget belongs to one Agent; its visitors are anonymous, so a widget conversation has
-- no user and names a visitor instead. Every child pins its tenant with a composite key (rule 11).
CREATE TABLE widgets (
    id                 uuid          PRIMARY KEY,
    tenant_id          text          NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    agent_id           uuid          NOT NULL,
    -- Public (it sits in the embed snippet) and identifies only; it never authorises (R4).
    public_key         text          NOT NULL,
    enabled            boolean       NOT NULL DEFAULT false,
    allowed_origins    text[]        NOT NULL DEFAULT '{}',
    citation_visibility text         NOT NULL DEFAULT 'snippet',
    identity_form      text          NOT NULL DEFAULT 'off',
    greeting           text          NOT NULL DEFAULT '',
    accent_color       text          NULL,
    locale             text          NOT NULL DEFAULT 'vi',
    daily_usd          numeric(12,4) NULL,
    visitor_daily_usd  numeric(12,4) NULL,
    retention_days     int           NOT NULL,
    created_at         timestamptz   NOT NULL DEFAULT now(),
    updated_at         timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT uq_widgets_public_key UNIQUE (public_key),
    CONSTRAINT uq_widgets_tenant_agent UNIQUE (tenant_id, agent_id),
    CONSTRAINT uq_widgets_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_widgets_agent FOREIGN KEY (agent_id, tenant_id) REFERENCES agents (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT ck_widgets_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_widgets_citation_visibility CHECK (citation_visibility IN ('snippet', 'viewer')),
    CONSTRAINT ck_widgets_identity_form CHECK (identity_form IN ('off', 'optional', 'required')),
    CONSTRAINT ck_widgets_accent_color CHECK (accent_color IS NULL OR accent_color ~ '^#[0-9a-f]{6}$'),
    CONSTRAINT ck_widgets_locale CHECK (locale IN ('vi', 'en')),
    CONSTRAINT ck_widgets_daily_usd CHECK (daily_usd IS NULL OR daily_usd >= 0),
    CONSTRAINT ck_widgets_visitor_daily_usd CHECK (visitor_daily_usd IS NULL OR visitor_daily_usd >= 0),
    CONSTRAINT ck_widgets_retention_days CHECK (retention_days BETWEEN 1 AND 3650)
);

CREATE TABLE widget_visitors (
    id              text        PRIMARY KEY,
    tenant_id       text        NOT NULL,
    widget_id       uuid        NOT NULL,
    -- Hash of the visitor credential (R5); the credential itself is never stored.
    credential_hash bytea       NOT NULL,
    name            text        NULL,
    email           text        NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    last_seen_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_widget_visitors_id CHECK (id ~ '^vis_[0-9A-Za-z]{22}$'),
    -- Target of conversations' composite key: a conversation cannot name a visitor of another widget or tenant.
    CONSTRAINT uq_widget_visitors_id_widget_tenant UNIQUE (id, widget_id, tenant_id),
    CONSTRAINT fk_widget_visitors_widget FOREIGN KEY (widget_id, tenant_id) REFERENCES widgets (id, tenant_id) ON DELETE CASCADE
);
CREATE INDEX idx_widget_visitors_widget_seen ON widget_visitors (widget_id, last_seen_at);

ALTER TABLE conversations ALTER COLUMN user_id DROP NOT NULL;
ALTER TABLE conversations
    ADD COLUMN channel    text NOT NULL DEFAULT 'app',
    ADD COLUMN widget_id  uuid NULL,
    ADD COLUMN visitor_id text NULL,
    ADD CONSTRAINT fk_conversations_widget FOREIGN KEY (widget_id, tenant_id) REFERENCES widgets (id, tenant_id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_conversations_visitor FOREIGN KEY (visitor_id, widget_id, tenant_id) REFERENCES widget_visitors (id, widget_id, tenant_id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_conversations_channel CHECK (channel IN ('app', 'widget')),
    ADD CONSTRAINT ck_conversations_channel_owner CHECK (
        (channel = 'app' AND user_id IS NOT NULL AND visitor_id IS NULL)
        OR (channel = 'widget' AND user_id IS NULL AND visitor_id IS NOT NULL AND widget_id IS NOT NULL));
CREATE INDEX idx_conversations_tenant_visitor ON conversations (tenant_id, visitor_id) WHERE visitor_id IS NOT NULL;

-- No foreign key on purpose: llm_usage has none to conversations or runs, so erasing a visitor or purging a conversation
-- never deletes cost rows and a visitor cannot reset the widget, org or platform daily sums (R2, R13).
ALTER TABLE llm_usage ADD COLUMN widget_id uuid NULL, ADD COLUMN visitor_id text NULL;
CREATE INDEX idx_llm_usage_widget_created ON llm_usage (widget_id, created_at) WHERE widget_id IS NOT NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM conversations WHERE channel = 'widget') THEN
        RAISE EXCEPTION 'widget conversations exist: erase or purge them before rolling back the widgets migration';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX idx_llm_usage_widget_created;
ALTER TABLE llm_usage DROP COLUMN visitor_id, DROP COLUMN widget_id;
DROP INDEX idx_conversations_tenant_visitor;
ALTER TABLE conversations
    DROP CONSTRAINT ck_conversations_channel_owner,
    DROP CONSTRAINT ck_conversations_channel,
    DROP CONSTRAINT fk_conversations_visitor,
    DROP CONSTRAINT fk_conversations_widget,
    DROP COLUMN visitor_id,
    DROP COLUMN widget_id,
    DROP COLUMN channel;
ALTER TABLE conversations ALTER COLUMN user_id SET NOT NULL;
DROP TABLE widget_visitors;
DROP TABLE widgets;
