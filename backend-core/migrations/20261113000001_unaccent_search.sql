-- +goose Up
CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;

-- The explicit dictionary is fixed: changing its rules requires rebuilding any
-- future expression indexes that use this immutable search fold.
-- +goose StatementBegin
CREATE FUNCTION public.f_unaccent_fold(text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE
AS $$
    SELECT lower(public.unaccent('public.unaccent'::regdictionary, translate($1, 'đĐ', 'dD')));
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION public.f_unaccent_fold(text);
-- Keep the shared extension: it may have existed before this migration, and
-- other database consumers may depend on it. Only our wrapper is owned here.
