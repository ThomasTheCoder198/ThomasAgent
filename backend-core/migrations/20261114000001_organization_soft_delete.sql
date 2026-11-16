-- +goose Up
ALTER TABLE organizations ADD COLUMN deleted_at timestamptz;
ALTER TABLE organizations ADD COLUMN purge_after timestamptz;
ALTER TABLE organizations ADD COLUMN purge_started_at timestamptz;
UPDATE organizations SET deleted_at = now(), purge_after = now(), purge_started_at = now() WHERE ragx_status = 'deleting';
ALTER TABLE organizations ADD CONSTRAINT ck_organizations_delete_window CHECK (
    (deleted_at IS NULL AND purge_after IS NULL AND purge_started_at IS NULL) OR
    (deleted_at IS NOT NULL AND purge_after IS NOT NULL AND id <> 'default')
);
DROP INDEX uq_organizations_tenant_id_name;
CREATE UNIQUE INDEX uq_organizations_tenant_id_name ON organizations (tenant_id, lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX ix_organizations_purge_after ON organizations (purge_after, id) WHERE deleted_at IS NOT NULL AND purge_started_at IS NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_deleting_tenant_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE org_status text; org_deleted_at timestamptz;
BEGIN
    IF pg_trigger_depth() > 1 THEN RETURN NEW; END IF;
    IF NEW.tenant_id <> 'default' THEN
        SELECT ragx_status, deleted_at INTO org_status, org_deleted_at FROM organizations WHERE id = NEW.tenant_id FOR SHARE;
        IF org_deleted_at IS NOT NULL OR org_status = 'deleting' OR EXISTS (SELECT 1 FROM deleted_organization_usage WHERE org_id = NEW.tenant_id) THEN
            RAISE EXCEPTION 'ORG_DELETING' USING ERRCODE = '55000';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_deleting_tenant_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE org_status text;
BEGIN
    IF pg_trigger_depth() > 1 THEN RETURN NEW; END IF;
    IF NEW.tenant_id <> 'default' THEN
        SELECT ragx_status INTO org_status FROM organizations WHERE id = NEW.tenant_id FOR SHARE;
        IF org_status = 'deleting' OR EXISTS (SELECT 1 FROM deleted_organization_usage WHERE org_id = NEW.tenant_id) THEN
            RAISE EXCEPTION 'ORG_DELETING' USING ERRCODE = '55000';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
DROP INDEX ix_organizations_purge_after;
DROP INDEX uq_organizations_tenant_id_name;
CREATE UNIQUE INDEX uq_organizations_tenant_id_name ON organizations (tenant_id, lower(name));
ALTER TABLE organizations DROP CONSTRAINT ck_organizations_delete_window;
ALTER TABLE organizations DROP COLUMN purge_started_at;
ALTER TABLE organizations DROP COLUMN purge_after;
ALTER TABLE organizations DROP COLUMN deleted_at;
