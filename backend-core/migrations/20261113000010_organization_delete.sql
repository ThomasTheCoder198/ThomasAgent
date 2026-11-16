-- +goose Up
ALTER TABLE organizations DROP CONSTRAINT ck_organizations_ragx_status;
ALTER TABLE organizations ADD CONSTRAINT ck_organizations_ragx_status
    CHECK (ragx_status IN ('pending', 'ready', 'failed', 'deleting'));

-- +goose Down
UPDATE organizations SET ragx_status = 'failed' WHERE ragx_status = 'deleting';
ALTER TABLE organizations DROP CONSTRAINT ck_organizations_ragx_status;
ALTER TABLE organizations ADD CONSTRAINT ck_organizations_ragx_status
    CHECK (ragx_status IN ('pending', 'ready', 'failed'));
