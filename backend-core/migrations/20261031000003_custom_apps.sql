-- +goose Up
-- Custom Apps of an org (M3a, spec §6.1/§12). Versions are immutable; tools survive versions so operator choices
-- (policy, public) are kept; tool_sources is the one place M3b adds mcp/composio sources.
CREATE TABLE apps (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    slug              text        NOT NULL,
    name              text        NOT NULL,
    active_version_id uuid        NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    deleted_at        timestamptz NULL,
    CONSTRAINT ck_apps_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_apps_slug CHECK (slug ~ '^[a-z][a-z0-9]{1,19}$'),
    CONSTRAINT uq_apps_id_tenant UNIQUE (id, tenant_id)
);
CREATE UNIQUE INDEX uq_apps_tenant_slug ON apps (tenant_id, slug) WHERE deleted_at IS NULL;

CREATE TABLE app_versions (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       text        NOT NULL,
    app_id          uuid        NOT NULL,
    version         text        NOT NULL,
    manifest        jsonb       NOT NULL,
    manifest_sha256 text        NOT NULL,
    base_url        text        NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT uq_app_versions_app_version UNIQUE (app_id, version),
    CONSTRAINT uq_app_versions_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_app_versions_id_app_tenant UNIQUE (id, app_id, tenant_id),
    -- Composite keys pin tenancy (rule 11), like fk_runs_conversation: a version can never belong to another org's app.
    CONSTRAINT fk_app_versions_app FOREIGN KEY (app_id, tenant_id) REFERENCES apps (id, tenant_id) ON DELETE CASCADE
);

-- +goose StatementBegin
CREATE FUNCTION app_versions_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'app_versions rows are immutable';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER trg_app_versions_immutable BEFORE UPDATE ON app_versions
    FOR EACH ROW EXECUTE FUNCTION app_versions_immutable();

-- Activation must not attach another app's manifest or destination within the same org.
ALTER TABLE apps ADD CONSTRAINT fk_apps_active_version FOREIGN KEY (active_version_id, id, tenant_id)
    REFERENCES app_versions (id, app_id, tenant_id) DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE tool_sources (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id  text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    kind       text        NOT NULL,
    app_id     uuid        NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_tool_sources_kind CHECK (kind IN ('app', 'mcp', 'composio')),
    CONSTRAINT ck_tool_sources_app CHECK ((kind = 'app') = (app_id IS NOT NULL)),
    CONSTRAINT uq_tool_sources_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_tool_sources_app FOREIGN KEY (app_id, tenant_id) REFERENCES apps (id, tenant_id) ON DELETE CASCADE
);

CREATE TABLE tools (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   text        NOT NULL,
    source_id   uuid        NOT NULL,
    name        text        NOT NULL,
    policy      text        NOT NULL,
    public      boolean     NOT NULL DEFAULT false,
    fingerprint text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_tools_policy CHECK (policy IN ('auto', 'ask', 'off')),
    CONSTRAINT uq_tools_source_name UNIQUE (source_id, name),
    CONSTRAINT uq_tools_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT fk_tools_source FOREIGN KEY (source_id, tenant_id) REFERENCES tool_sources (id, tenant_id) ON DELETE CASCADE
);

CREATE TABLE agent_tool_sources (
    tenant_id  text        NOT NULL,
    agent_id   uuid        NOT NULL,
    source_id  uuid        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (agent_id, source_id),
    -- agents has uq_agents_id_tenant (20261017000001): an org can only enable its own sources on its own agents.
    CONSTRAINT fk_agent_tool_sources_agent FOREIGN KEY (agent_id, tenant_id) REFERENCES agents (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT fk_agent_tool_sources_source FOREIGN KEY (source_id, tenant_id) REFERENCES tool_sources (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_audit_events_tool_calls ON audit_events (tenant_id, created_at DESC) WHERE action = 'tool.call';

-- +goose Down
DROP INDEX idx_audit_events_tool_calls;
DROP TABLE agent_tool_sources;
DROP TABLE tools;
DROP TABLE tool_sources;
ALTER TABLE apps DROP CONSTRAINT fk_apps_active_version;
DROP TRIGGER trg_app_versions_immutable ON app_versions;
DROP FUNCTION app_versions_immutable();
DROP TABLE app_versions;
DROP TABLE apps;
