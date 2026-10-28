-- +goose Up
-- A candidate is a copy of message content for the owner to label, so it is tied to its conversation (and run) with
-- the same composite foreign keys messages and runs use: deleting a conversation, or the retention purge, removes it.
CREATE TABLE eval_candidates (
  id              uuid PRIMARY KEY,
  tenant_id       text NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
  user_id         uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  run_id          uuid NOT NULL,
  conversation_id uuid NOT NULL,
  question        text NOT NULL,
  history         jsonb NOT NULL DEFAULT '[]',
  answer          text NOT NULL,
  sources         jsonb NOT NULL DEFAULT '[]',
  label           text NOT NULL CHECK (label IN ('good','bad','needs_review')),
  note            text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, user_id, run_id),
  CONSTRAINT fk_eval_candidates_conversation FOREIGN KEY (conversation_id, tenant_id) REFERENCES conversations (id, tenant_id) ON DELETE CASCADE,
  CONSTRAINT fk_eval_candidates_run FOREIGN KEY (run_id, tenant_id) REFERENCES runs (id, tenant_id) ON DELETE CASCADE
);
CREATE INDEX eval_candidates_tenant_user_created ON eval_candidates (tenant_id, user_id, created_at DESC, id DESC);

-- +goose Down
DROP TABLE eval_candidates;
