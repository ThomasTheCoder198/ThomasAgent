ALTER TABLE orgs ADD COLUMN deleting boolean NOT NULL DEFAULT false;
CREATE TABLE deleted_orgs (id text PRIMARY KEY, created_at timestamptz NOT NULL DEFAULT now());
