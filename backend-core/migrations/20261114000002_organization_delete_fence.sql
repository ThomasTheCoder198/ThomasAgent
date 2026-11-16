-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_deleting_tenant_write() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE org_status text; org_deleted_at timestamptz; org_purge_started_at timestamptz; write_tenant text;
BEGIN
    IF pg_trigger_depth() > 1 THEN
        IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'DELETE' THEN write_tenant := OLD.tenant_id; ELSE write_tenant := NEW.tenant_id; END IF;
    IF write_tenant <> 'default' THEN
        SELECT ragx_status, deleted_at, purge_started_at INTO org_status, org_deleted_at, org_purge_started_at FROM organizations WHERE id = write_tenant FOR SHARE;
        IF TG_OP = 'DELETE' AND org_purge_started_at IS NOT NULL THEN RETURN OLD; END IF;
        IF org_deleted_at IS NOT NULL OR org_status = 'deleting' OR EXISTS (SELECT 1 FROM deleted_organization_usage WHERE org_id = write_tenant) THEN
            RAISE EXCEPTION 'ORG_DELETING' USING ERRCODE = '55000';
        END IF;
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$ DECLARE row record;
BEGIN
    FOR row IN SELECT event_object_table FROM information_schema.triggers
        WHERE trigger_schema = 'public' AND trigger_name = 'refuse_deleting_tenant_write'
        GROUP BY event_object_table
    LOOP
        EXECUTE format('DROP TRIGGER refuse_deleting_tenant_write ON %I', row.event_object_table);
        EXECUTE format('CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write()', row.event_object_table);
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
DO $$ DECLARE row record;
BEGIN
    FOR row IN SELECT event_object_table FROM information_schema.triggers
        WHERE trigger_schema = 'public' AND trigger_name = 'refuse_deleting_tenant_write'
        GROUP BY event_object_table
    LOOP
        EXECUTE format('DROP TRIGGER refuse_deleting_tenant_write ON %I', row.event_object_table);
        EXECUTE format('CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write()', row.event_object_table);
    END LOOP;
END $$;
-- +goose StatementEnd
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
