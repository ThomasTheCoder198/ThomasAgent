-- +goose Up
-- Identity kinds and org membership (RBAC, spec 2026-12-05 §4, §7.1). Existing users are the platform admin,
-- because the only account that could be created until now was the bootstrapped owner.
ALTER TABLE users ADD COLUMN kind text;
UPDATE users SET kind = 'platform_admin';
-- No default on purpose: every insert must name its kind, so a forgotten column fails instead of minting an admin.
ALTER TABLE users ALTER COLUMN kind SET NOT NULL;
ALTER TABLE users ADD CONSTRAINT ck_users_kind CHECK (kind IN ('platform_admin', 'member'));

-- Members sign in with Google and have no password.
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;
ALTER TABLE users ADD CONSTRAINT ck_users_member_without_password CHECK (kind = 'platform_admin' OR password_hash IS NULL);

ALTER TABLE users ADD COLUMN google_sub text;
CREATE UNIQUE INDEX uq_users_google_sub ON users (google_sub) WHERE google_sub IS NOT NULL;

-- A member's permissions in one org (tenant = the org). user_id stays NULL until the invite is accepted.
-- users rows are never deleted when a member is removed: conversations.user_id cascades from users.
CREATE TABLE org_members (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         text        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    email             text        NOT NULL,
    user_id           uuid        NULL REFERENCES users (id) ON DELETE CASCADE,
    permissions       text[]      NOT NULL DEFAULT '{}',
    status            text        NOT NULL DEFAULT 'invited',
    invited_by        uuid        NOT NULL REFERENCES users (id),
    invited_at        timestamptz NOT NULL DEFAULT now(),
    invite_expires_at timestamptz NOT NULL,
    joined_at         timestamptz NULL,
    email_status      text        NOT NULL DEFAULT 'pending',
    email_sent_at     timestamptz NULL,
    CONSTRAINT uq_org_members_tenant_email UNIQUE (tenant_id, email),
    CONSTRAINT ck_org_members_not_platform CHECK (tenant_id <> 'default'),
    CONSTRAINT ck_org_members_email_normalized CHECK (email = lower(btrim(email))),
    CONSTRAINT ck_org_members_status CHECK (status IN ('invited', 'active')),
    CONSTRAINT ck_org_members_active_has_user CHECK (status = 'invited' OR (user_id IS NOT NULL AND joined_at IS NOT NULL)),
    CONSTRAINT ck_org_members_email_status CHECK (email_status IN ('pending', 'sent', 'failed', 'not_configured'))
);
CREATE INDEX idx_org_members_user ON org_members (user_id);
-- Sign-in looks invites up by email across orgs.
CREATE INDEX idx_org_members_email ON org_members (email);

-- Org deletion fence (20261114000002): a deleted or purging org takes no late write.
CREATE TRIGGER refuse_deleting_tenant_write BEFORE INSERT OR UPDATE OR DELETE ON org_members FOR EACH ROW EXECUTE FUNCTION refuse_deleting_tenant_write();

-- +goose Down
DROP TABLE org_members;
-- password_hash cannot become NOT NULL again while password-less rows exist; deleting them would cascade to
-- their conversations, so refuse and let the operator decide.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM users WHERE password_hash IS NULL) THEN
        RAISE EXCEPTION 'users without a password exist (members): remove them deliberately before migrating down';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX uq_users_google_sub;
ALTER TABLE users DROP COLUMN google_sub;
ALTER TABLE users DROP CONSTRAINT ck_users_member_without_password;
ALTER TABLE users ALTER COLUMN password_hash SET NOT NULL;
ALTER TABLE users DROP CONSTRAINT ck_users_kind;
ALTER TABLE users DROP COLUMN kind;
