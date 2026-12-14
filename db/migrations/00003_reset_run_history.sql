-- +goose Up
-- Run history is read on every active dashboard refresh. Keep request lookup
-- and receipt lookup independent of the size of the general event timeline.
CREATE INDEX events_reset_requests
  ON heimdall.events (environment_id, id DESC)
  WHERE kind = 'environment.reset' AND payload ? 'request';

CREATE INDEX events_reset_status
  ON heimdall.events (environment_id, generation, id)
  WHERE kind = 'status';

-- +goose Down
DROP INDEX heimdall.events_reset_status;
DROP INDEX heimdall.events_reset_requests;
