CREATE TABLE chat_attachments (
    id uuid PRIMARY KEY,
    org_id text NOT NULL REFERENCES orgs(id),
    conversation_id uuid NOT NULL,
    name text NOT NULL,
    extension text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    sha256 text,
    status text NOT NULL CHECK (status IN ('uploading','processing','ready','failed')),
    mode text CHECK (mode IN ('inline','indexed','image')),
    page_count integer,
    token_estimate integer,
    error_code text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    deleted_at timestamptz
);
CREATE INDEX chat_attachments_conversation_idx ON chat_attachments (org_id, conversation_id);
