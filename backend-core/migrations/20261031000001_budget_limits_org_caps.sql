-- +goose Up
-- An org may cap only the day or only the run, or clear a cap again (M6 6.2-5): NULL means "no cap here". The platform
-- row keeps both caps, which the second constraint now enforces in the database instead of relying on the service.
ALTER TABLE budget_limits ALTER COLUMN daily_usd DROP NOT NULL;
ALTER TABLE budget_limits ALTER COLUMN run_usd DROP NOT NULL;
ALTER TABLE budget_limits ADD CONSTRAINT budget_limits_platform_caps_set
  CHECK (tenant_id <> 'default' OR (daily_usd IS NOT NULL AND run_usd IS NOT NULL));

-- +goose Down
-- Rows with a missing cap are org rows (the constraint above); they cannot satisfy NOT NULL, so they are dropped.
ALTER TABLE budget_limits DROP CONSTRAINT budget_limits_platform_caps_set;
DELETE FROM budget_limits WHERE daily_usd IS NULL OR run_usd IS NULL;
ALTER TABLE budget_limits ALTER COLUMN daily_usd SET NOT NULL;
ALTER TABLE budget_limits ALTER COLUMN run_usd SET NOT NULL;
