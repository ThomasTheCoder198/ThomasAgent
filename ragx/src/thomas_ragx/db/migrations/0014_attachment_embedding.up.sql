ALTER TABLE chat_attachments
    ADD COLUMN embedding_model_id uuid REFERENCES models(id) ON DELETE RESTRICT,
    ADD COLUMN embedding_dims integer CHECK (embedding_dims > 0),
    ADD CONSTRAINT attachment_embedding_pair CHECK ((embedding_model_id IS NULL) = (embedding_dims IS NULL));

-- Deploy before switching the embedding role: legacy rows did not record their vector space.
UPDATE chat_attachments a SET embedding_model_id=m.id, embedding_dims=m.embedding_dims
FROM model_roles r JOIN models m ON m.id=r.model_id
WHERE r.role='embedding' AND a.mode='indexed';
