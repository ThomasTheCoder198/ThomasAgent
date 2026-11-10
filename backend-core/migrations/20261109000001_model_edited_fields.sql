-- +goose Up
-- Which fields of a model the operator edited (displayName, capabilities, contextWindow, inputPricePerMTok,
-- outputPricePerMTok); a sync keeps those and refreshes the rest. provider_values holds what the provider last
-- published, so "reset to provider value" needs no network call and the UI can show the difference.
ALTER TABLE models ADD COLUMN edited_fields text[] NOT NULL DEFAULT '{}';
ALTER TABLE models ADD COLUMN provider_values jsonb;
UPDATE models SET edited_fields = ARRAY['capabilities'] WHERE capabilities_edited;
-- The stored capabilities of an edited row are the operator's, so the provider's value is unknown until the next sync.
UPDATE models SET provider_values = jsonb_build_object(
    'displayName', display_name,
    'capabilities', CASE WHEN capabilities_edited THEN NULL ELSE to_jsonb(capabilities) END,
    'contextWindow', context_window,
    'inputPricePerMTok', input_price_per_mtok,
    'outputPricePerMTok', output_price_per_mtok)
WHERE source = 'sync';

-- +goose Down
ALTER TABLE models DROP COLUMN provider_values;
ALTER TABLE models DROP COLUMN edited_fields;
