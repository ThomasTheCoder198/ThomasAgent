-- +goose Up
-- MCP servers and the Composio connection of an org (M3b, index R2). Both register a tool_sources row (kind mcp|composio,
-- already allowed by M3a) and reuse tools / agent_tool_sources. The composio_connections table stays even while the
-- Composio feature is gated: the schema is not the gate.
CREATE TABLE mcp_servers (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    source_id       uuid        NOT NULL UNIQUE,
    slug            text        NOT NULL,
    name            text        NOT NULL,
    url             text        NOT NULL,
    transport       text        NOT NULL,
    auth_kind       text        NOT NULL,
    header_name     text        NULL,
    secret_id       uuid        NULL REFERENCES secrets (id),
    status          text        NOT NULL DEFAULT 'unknown',
    last_error_code text        NULL,
    last_checked_at timestamptz NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz NULL,
    CONSTRAINT ck_mcp_servers_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_mcp_servers_slug CHECK (slug ~ '^[a-z][a-z0-9]{1,19}$'),
    CONSTRAINT ck_mcp_servers_transport CHECK (transport IN ('streamable_http', 'sse')),
    CONSTRAINT ck_mcp_servers_auth_kind CHECK (auth_kind IN ('none', 'header', 'oauth')),
    CONSTRAINT ck_mcp_servers_status CHECK (status IN ('unknown', 'ok', 'unreachable', 'auth_required', 'error')),
    CONSTRAINT ck_mcp_servers_header_name CHECK ((auth_kind = 'header') = (header_name IS NOT NULL)),
    CONSTRAINT uq_mcp_servers_id_tenant UNIQUE (id, tenant_id),
    -- Composite key pins tenancy (rule 11); deleting the source removes the server and, through tools, its tools.
    CONSTRAINT fk_mcp_servers_source FOREIGN KEY (source_id, tenant_id) REFERENCES tool_sources (id, tenant_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX uq_mcp_servers_tenant_slug ON mcp_servers (tenant_id, slug) WHERE deleted_at IS NULL;

CREATE TABLE composio_connections (
    tenant_id        text        PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    source_id        uuid        NOT NULL UNIQUE,
    secret_id        uuid        NOT NULL REFERENCES secrets (id),
    toolkits         text[]      NOT NULL DEFAULT '{}',
    user_id          text        NULL,
    session_id       text        NULL,
    mcp_url          text        NULL,
    session_toolkits text[]      NOT NULL DEFAULT '{}',
    status           text        NOT NULL,
    last_error_code  text        NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_composio_connections_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT fk_composio_connections_source FOREIGN KEY (source_id, tenant_id) REFERENCES tool_sources (id, tenant_id) ON DELETE CASCADE
);

-- App tools keep reading their manifest version: input_schema and annotations stay NULL for them.
ALTER TABLE tools ADD COLUMN description  text    NOT NULL DEFAULT '';
ALTER TABLE tools ADD COLUMN input_schema jsonb   NULL;
ALTER TABLE tools ADD COLUMN annotations  jsonb   NULL;
ALTER TABLE tools ADD COLUMN needs_review boolean NOT NULL DEFAULT false;
CREATE INDEX idx_tools_needs_review ON tools (source_id) WHERE needs_review;

-- +goose Down
DROP INDEX idx_tools_needs_review;
ALTER TABLE tools DROP COLUMN needs_review;
ALTER TABLE tools DROP COLUMN annotations;
ALTER TABLE tools DROP COLUMN input_schema;
ALTER TABLE tools DROP COLUMN description;
DROP TABLE composio_connections;
DROP TABLE mcp_servers;
-- Sources of the dropped kinds are meaningless without their child tables (their tools cascade).
DELETE FROM tool_sources WHERE kind IN ('mcp', 'composio');
