-- +goose Up
-- OAuth 2.1 state of MCP servers (M3b.4, index R10, R19). Every table is pinned to the server's tenant with a composite key
-- (rule 11); secrets stay in the vault and are only referenced here.
CREATE TABLE mcp_oauth_clients (
    server_id              uuid        PRIMARY KEY,
    tenant_id              text        NOT NULL,
    issuer                 text        NOT NULL,
    authorization_endpoint text        NOT NULL,
    token_endpoint         text        NOT NULL,
    registration_endpoint  text        NULL,
    -- NULL until dynamic registration or the operator provides one: discovery alone already stores the metadata.
    client_id              text        NULL,
    client_secret_id       uuid        NULL REFERENCES secrets (id),
    scopes                 text[]      NOT NULL DEFAULT '{}',
    resource               text        NOT NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_mcp_oauth_clients_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_mcp_oauth_clients_secret_needs_client CHECK (client_secret_id IS NULL OR client_id IS NOT NULL),
    CONSTRAINT fk_mcp_oauth_clients_server FOREIGN KEY (server_id, tenant_id) REFERENCES mcp_servers (id, tenant_id) ON DELETE CASCADE
);

CREATE TABLE mcp_oauth_tokens (
    server_id         uuid        PRIMARY KEY,
    tenant_id         text        NOT NULL,
    access_secret_id  uuid        NOT NULL REFERENCES secrets (id),
    refresh_secret_id uuid        NULL REFERENCES secrets (id),
    expires_at        timestamptz NULL,
    scope             text        NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_mcp_oauth_tokens_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT fk_mcp_oauth_tokens_server FOREIGN KEY (server_id, tenant_id) REFERENCES mcp_servers (id, tenant_id) ON DELETE CASCADE
);

-- One row per pending authorization; the callback finds tenant, server and user here and never takes them from the client.
CREATE TABLE mcp_oauth_states (
    state                   text        PRIMARY KEY,
    tenant_id               text        NOT NULL,
    server_id               uuid        NOT NULL,
    user_id                 uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_verifier_secret_id uuid        NOT NULL REFERENCES secrets (id),
    expires_at              timestamptz NOT NULL,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_mcp_oauth_states_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT fk_mcp_oauth_states_server FOREIGN KEY (server_id, tenant_id) REFERENCES mcp_servers (id, tenant_id) ON DELETE CASCADE
);
CREATE INDEX idx_mcp_oauth_states_expires ON mcp_oauth_states (expires_at);

-- +goose Down
DROP INDEX idx_mcp_oauth_states_expires;
DROP TABLE mcp_oauth_states;
DROP TABLE mcp_oauth_tokens;
DROP TABLE mcp_oauth_clients;
