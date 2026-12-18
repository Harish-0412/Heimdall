-- +goose Up
-- A warning belongs to one deadline. Updating it does not invalidate a user's
-- If-Match token. An extension naturally makes the next deadline eligible.
ALTER TABLE heimdall.environments ADD COLUMN expiry_warned_for timestamptz;
CREATE INDEX environments_due
  ON heimdall.environments (tenant_id, expires_at, id)
  WHERE desired_state = 'Running' AND phase <> 'Destroyed';

-- +goose Down
DROP INDEX heimdall.environments_due;
ALTER TABLE heimdall.environments DROP COLUMN expiry_warned_for;
