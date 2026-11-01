-- +goose Up
-- Tool approval (M3a, spec §7.1/§7.3, S2): a run that needs the owner's decision ends 'awaiting_approval' with its
-- in-run model messages in pending_approval; the continuation is a new run that points back at it.
-- 'resumed' = a parked run whose decisions were consumed; its continuation carries the chain on (index R1).
ALTER TABLE runs DROP CONSTRAINT ck_runs_status;
ALTER TABLE runs ADD CONSTRAINT ck_runs_status
    CHECK (status IN ('running', 'completed', 'failed', 'cancelled', 'awaiting_approval', 'resumed'));
ALTER TABLE runs ADD COLUMN pending_approval jsonb NULL;
ALTER TABLE runs ADD COLUMN resumed_from_run_id uuid NULL;
-- Composite keys pin tenancy (rule 11); SET NULL (col) (PG15+) keeps tenant_id, which is NOT NULL.
ALTER TABLE runs ADD CONSTRAINT fk_runs_resumed_from FOREIGN KEY (resumed_from_run_id, tenant_id)
    REFERENCES runs (id, tenant_id) ON DELETE SET NULL (resumed_from_run_id);

CREATE TABLE approvals (
    id              text        PRIMARY KEY,
    tenant_id       text        NOT NULL,
    run_id          uuid        NOT NULL,
    conversation_id uuid        NOT NULL,
    tool_call_id    text        NOT NULL,
    tool_name       text        NOT NULL,
    tool_id         uuid        NULL,
    input_sha256    text        NOT NULL,
    status          text        NOT NULL,
    always          boolean     NOT NULL DEFAULT false,
    decided_by      uuid        NULL,
    decided_at      timestamptz NULL,
    expires_at      timestamptz NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ck_approvals_status CHECK (status IN ('pending', 'approved', 'denied', 'expired', 'cancelled', 'superseded')),
    CONSTRAINT uq_approvals_run_call UNIQUE (run_id, tool_call_id),
    CONSTRAINT fk_approvals_run FOREIGN KEY (run_id, tenant_id) REFERENCES runs (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT fk_approvals_conversation FOREIGN KEY (conversation_id, tenant_id) REFERENCES conversations (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT fk_approvals_tool FOREIGN KEY (tool_id, tenant_id) REFERENCES tools (id, tenant_id) ON DELETE SET NULL (tool_id)
);
CREATE INDEX idx_approvals_pending_expiry ON approvals (expires_at) WHERE status = 'pending';
CREATE INDEX idx_approvals_run ON approvals (run_id);

-- +goose Down
DROP TABLE approvals;
UPDATE runs SET status = 'cancelled', pending_approval = NULL WHERE status = 'awaiting_approval';
UPDATE runs SET status = 'completed', pending_approval = NULL WHERE status = 'resumed';
ALTER TABLE runs DROP CONSTRAINT fk_runs_resumed_from;
ALTER TABLE runs DROP COLUMN resumed_from_run_id;
ALTER TABLE runs DROP COLUMN pending_approval;
ALTER TABLE runs DROP CONSTRAINT ck_runs_status;
ALTER TABLE runs ADD CONSTRAINT ck_runs_status CHECK (status IN ('running', 'completed', 'failed', 'cancelled'));
