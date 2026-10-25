-- +goose Up
ALTER TABLE run_steps ADD COLUMN detail jsonb NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE run_steps DROP COLUMN detail;
