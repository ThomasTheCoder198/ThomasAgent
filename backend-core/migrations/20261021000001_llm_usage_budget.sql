-- +goose Up
CREATE TABLE llm_usage (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  call_key text NOT NULL UNIQUE,
  tenant_id text NOT NULL,
  run_id uuid,                          -- NULL for model Test probes
  conversation_id uuid,
  step int NOT NULL DEFAULT 0,
  provider_id uuid,
  provider text NOT NULL,
  model_ref text NOT NULL,
  role text NOT NULL,
  input_tokens bigint NOT NULL DEFAULT 0,
  output_tokens bigint NOT NULL DEFAULT 0,
  cached_tokens bigint NOT NULL DEFAULT 0,
  reasoning_tokens bigint NOT NULL DEFAULT 0,
  attempts int NOT NULL DEFAULT 1,      -- SDK HTTP attempts inside this one call (R2)
  cost_usd numeric(14,6),               -- NULL = unknown (R3)
  cost_source text NOT NULL CHECK (cost_source IN ('provider','price_table','unknown')),
  outcome text NOT NULL CHECK (outcome IN ('success','error')),
  error_code text NOT NULL DEFAULT '',
  duration_ms bigint NOT NULL DEFAULT 0,
  ttft_ms bigint NOT NULL DEFAULT 0,
  request_id text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX llm_usage_created ON llm_usage (created_at);
CREATE INDEX llm_usage_tenant_created ON llm_usage (tenant_id, created_at);
CREATE INDEX llm_usage_run ON llm_usage (run_id) WHERE run_id IS NOT NULL;

CREATE TABLE budget_limits (
  tenant_id text PRIMARY KEY,           -- M4: only tenant 'default' (index R1)
  daily_usd numeric(14,6) NOT NULL CHECK (daily_usd > 0),
  run_usd numeric(14,6) NOT NULL CHECK (run_usd > 0),
  updated_by uuid REFERENCES users (id) ON DELETE SET NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE budget_overrides (
  tenant_id text NOT NULL,
  day date NOT NULL,                    -- UTC date (D3)
  daily_usd numeric(14,6) NOT NULL CHECK (daily_usd > 0),
  created_by uuid REFERENCES users (id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, day)
);

ALTER TABLE runs ADD COLUMN cost_usd numeric(14,6);

-- +goose Down
ALTER TABLE runs DROP COLUMN cost_usd;
DROP TABLE budget_overrides; DROP TABLE budget_limits; DROP TABLE llm_usage;
