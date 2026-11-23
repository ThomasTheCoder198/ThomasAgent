-- +goose Up
-- Google Drive connection of an org and the Docs/Sheets linked into its Knowledge Bases (M5 5.4, R11). Tokens stay in the
-- vault: these rows only reference them. The KB lives in ragx, so kb_sources.kb_id has no foreign key.
CREATE TABLE google_connections (
    tenant_id         text        PRIMARY KEY REFERENCES organizations (id) ON DELETE CASCADE,
    id                uuid        NOT NULL UNIQUE,
    email             text        NOT NULL,
    access_secret_id  uuid        NOT NULL REFERENCES secrets (id),
    refresh_secret_id uuid        NULL REFERENCES secrets (id),
    expires_at        timestamptz NOT NULL,
    scopes            text[]      NOT NULL DEFAULT '{}',
    status            text        NOT NULL DEFAULT 'connected',
    connected_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_google_connections_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_google_connections_status CHECK (status IN ('connected', 'revoked'))
);

-- One row per pending authorization; the callback finds tenant and user here and never takes them from the client.
CREATE TABLE google_oauth_states (
    state                   text        PRIMARY KEY,
    tenant_id               text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id                 uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_verifier_secret_id uuid        NOT NULL REFERENCES secrets (id),
    expires_at              timestamptz NOT NULL,
    created_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_google_oauth_states_not_platform CHECK (tenant_id <> 'default')
);
CREATE INDEX idx_google_oauth_states_expires ON google_oauth_states (expires_at);

CREATE TABLE kb_sources (
    id             uuid        PRIMARY KEY,
    tenant_id      text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    kb_id          uuid        NOT NULL,
    kind           text        NOT NULL,
    drive_file_id  text        NOT NULL,
    name           text        NOT NULL,
    file_id        uuid        NULL,
    status         text        NOT NULL DEFAULT 'syncing',
    error_code     text        NULL,
    modified_time  timestamptz NULL,
    last_synced_at timestamptz NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_kb_sources_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_kb_sources_kind CHECK (kind IN ('google_doc', 'google_sheet')),
    CONSTRAINT ck_kb_sources_status CHECK (status IN ('syncing', 'ready', 'failed', 'auth_required')),
    CONSTRAINT uq_kb_sources_drive_file UNIQUE (tenant_id, kb_id, drive_file_id)
);
CREATE INDEX idx_kb_sources_tenant_kb ON kb_sources (tenant_id, kb_id, created_at DESC, id);
-- The periodic sync scans every tenant for sources that are due.
CREATE INDEX idx_kb_sources_status ON kb_sources (status);

-- Org deletion fence (20261114000002): a deleted or purging org takes no late write.
CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON google_connections FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write();
CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON google_oauth_states FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write();
CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON kb_sources FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write();

-- +goose Down
DROP TABLE kb_sources;
DROP INDEX idx_google_oauth_states_expires;
DROP TABLE google_oauth_states;
DROP TABLE google_connections;
