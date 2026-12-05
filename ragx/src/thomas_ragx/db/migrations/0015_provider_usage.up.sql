-- One row per provider call that ragx paid for (or tried to). No FKs: a deleted KB, file or model keeps its
-- history; org deletion removes the org's rows explicitly (PurgeHandler). cost_usd NULL means unknown, never 0.
CREATE TABLE provider_usage (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id          text        NOT NULL,
    kb_id           uuid,
    file_id         uuid,
    conversation_id uuid,
    flow            text        NOT NULL CHECK (flow IN ('kb_search','attachment_search','ingest','attachment_index','probe')),
    operation       text        NOT NULL CHECK (operation IN ('embedding','rerank','vision','chat','parse')),
    provider_kind   text        NOT NULL,
    model_id        uuid,
    model_name      text        NOT NULL,
    units           integer,
    input_tokens    bigint,
    output_tokens   bigint,
    cost_usd        numeric(18,10),
    cost_source     text        NOT NULL CHECK (cost_source IN ('provider','price_table','unknown')),
    outcome         text        NOT NULL CHECK (outcome IN ('success','error')),
    error_code      text        NOT NULL DEFAULT '',
    duration_ms     integer     NOT NULL DEFAULT 0,
    request_id      text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX provider_usage_org_created ON provider_usage (org_id, created_at);
CREATE INDEX provider_usage_created ON provider_usage (created_at);
