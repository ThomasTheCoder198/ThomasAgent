-- The two-column key allows one row per (model, text): keep the earliest and drop the other sizes.
DELETE FROM embedding_cache c
USING embedding_cache d
WHERE c.model_id = d.model_id
  AND c.content_sha256 = d.content_sha256
  AND (d.created_at, d.ctid) < (c.created_at, c.ctid);
ALTER TABLE embedding_cache
    DROP CONSTRAINT embedding_cache_pkey,
    ADD PRIMARY KEY (model_id, content_sha256);
