-- A vector is only valid for one size, so the same text under one model may be cached once per dims.
ALTER TABLE embedding_cache
    DROP CONSTRAINT embedding_cache_pkey,
    ADD PRIMARY KEY (model_id, content_sha256, dims);
