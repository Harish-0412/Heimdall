-- +goose Up
-- A power transition keeps the same physical deployment. Retain both sets of
-- requests so later policy or renderer default changes cannot re-size it.
ALTER TABLE heimdall.usage_samples ADD COLUMN allocation_profile jsonb
 CHECK (allocation_profile IS NULL OR
   (allocation_state IN ('running','sleeping') AND
    jsonb_typeof(allocation_profile)='object' AND
    allocation_profile ? 'running' AND allocation_profile ? 'sleeping' AND
    octet_length(allocation_profile::text)<=1024));

-- +goose Down
ALTER TABLE heimdall.usage_samples DROP COLUMN allocation_profile;
