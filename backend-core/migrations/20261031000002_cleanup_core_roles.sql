-- +goose Up
DELETE FROM model_roles WHERE role IN ('embedding', 'rerank');
UPDATE agents
SET model_overrides = model_overrides - 'embedding' - 'rerank'
WHERE model_overrides ?| ARRAY['embedding', 'rerank'];
ALTER TABLE model_roles DROP CONSTRAINT model_roles_role_check;
ALTER TABLE model_roles ADD CONSTRAINT model_roles_role_check
    CHECK (role IN ('chat.default', 'chat.fast', 'vision', 'decision'));

-- +goose Down
-- Removed assignments cannot be reconstructed; rollback restores only the supported schema.
ALTER TABLE model_roles DROP CONSTRAINT model_roles_role_check;
ALTER TABLE model_roles ADD CONSTRAINT model_roles_role_check
    CHECK (role IN ('chat.default', 'chat.fast', 'vision', 'embedding', 'rerank', 'decision'));
