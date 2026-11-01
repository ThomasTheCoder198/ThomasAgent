-- +goose Up
-- A sync that no longer sees a tool keeps its row (the operator's policy is remembered, R6) and marks it missing, so the
-- next sync can tell "newly missing" from "still missing" and the toolset never offers it.
ALTER TABLE tools ADD COLUMN missing boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE tools DROP COLUMN missing;
