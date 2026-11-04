-- +goose Up
-- Development credentials are discarded; the deployment secret is authoritative.
CREATE TEMP TABLE composio_retired_secrets ON COMMIT DROP AS SELECT secret_id FROM composio_connections;
DELETE FROM tool_sources WHERE kind = 'composio';
DELETE FROM secrets WHERE id IN (SELECT secret_id FROM composio_retired_secrets);
ALTER TABLE composio_connections DROP COLUMN secret_id;

-- +goose Down
-- Restore the former schema only; discarded credentials cannot be recovered.
DELETE FROM tool_sources WHERE kind = 'composio';
ALTER TABLE composio_connections ADD COLUMN secret_id uuid NOT NULL REFERENCES secrets (id);
