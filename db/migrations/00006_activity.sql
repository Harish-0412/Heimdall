-- +goose Up
-- Only the two bounds of the current observation window are retained. Raw
-- requests, IP addresses, queue entries and job names never reach this table.
ALTER TABLE heimdall.environments
 ADD COLUMN sleep_after_seconds bigint NOT NULL DEFAULT 0 CHECK (sleep_after_seconds >= 0),
 ADD COLUMN activity_observed_at timestamptz,
 ADD COLUMN idle_since timestamptz,
 ADD CONSTRAINT activity_bounds CHECK (idle_since IS NULL OR (activity_observed_at IS NOT NULL AND idle_since <= activity_observed_at));

-- +goose Down
ALTER TABLE heimdall.environments DROP CONSTRAINT activity_bounds,
 DROP COLUMN idle_since, DROP COLUMN activity_observed_at, DROP COLUMN sleep_after_seconds;
