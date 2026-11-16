-- +goose Up
CREATE TABLE deleted_organization_usage (
    org_id text PRIMARY KEY,
    tenant_id text NOT NULL,
    cost_usd numeric NOT NULL,
    input_tokens numeric NOT NULL,
    output_tokens numeric NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose StatementBegin
CREATE FUNCTION refuse_deleting_tenant_write() RETURNS trigger LANGUAGE plpgsql AS $$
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
-- +goose StatementBegin
DO $$ DECLARE row record;
BEGIN
    FOR row IN SELECT table_name FROM information_schema.columns
        WHERE table_schema = 'public' AND column_name = 'tenant_id'
    LOOP
        EXECUTE format('CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write()', row.table_name);
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$ DECLARE row record;
BEGIN
    FOR row IN SELECT event_object_table FROM information_schema.triggers
        WHERE trigger_schema = 'public' AND trigger_name = 'refuse_deleting_tenant_write'
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS refuse_deleting_tenant_write ON %I', row.event_object_table);
    END LOOP;
END $$;
-- +goose StatementEnd
DROP FUNCTION refuse_deleting_tenant_write();
DROP TABLE deleted_organization_usage;
