-- NULL = the model's native size; embedding_dims stays the snapshot the collection was created with.
ALTER TABLE knowledge_bases
    ADD COLUMN embedding_dimensions_requested integer CHECK (embedding_dimensions_requested > 0);
