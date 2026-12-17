-- +goose Up
ALTER TABLE heimdall.environments
  DROP CONSTRAINT environments_desired_state_check,
  DROP CONSTRAINT environments_phase_check,
  ADD CONSTRAINT environments_desired_state_check CHECK (desired_state IN ('Running','Sleeping','Destroyed')),
  ADD CONSTRAINT environments_phase_check CHECK (phase IN ('Pending','Queued','Provisioning','Ready','Degraded','Resetting','Suspending','Sleeping','Waking','Failed','Destroying','Destroyed'));
DROP INDEX heimdall.environments_due;
CREATE INDEX environments_due ON heimdall.environments (tenant_id, expires_at, id)
  WHERE desired_state IN ('Running','Sleeping') AND phase <> 'Destroyed';

-- +goose Down
-- Refuse downgrade with sleeping or transitioning environments. Wake them
-- first to avoid silently publishing a dormant workload on the old agent.
ALTER TABLE heimdall.environments
  DROP CONSTRAINT environments_desired_state_check,
  DROP CONSTRAINT environments_phase_check,
  ADD CONSTRAINT environments_desired_state_check CHECK (desired_state IN ('Running','Destroyed')),
  ADD CONSTRAINT environments_phase_check CHECK (phase IN ('Pending','Queued','Provisioning','Ready','Degraded','Resetting','Failed','Destroying','Destroyed'));
DROP INDEX heimdall.environments_due;
CREATE INDEX environments_due ON heimdall.environments (tenant_id, expires_at, id)
  WHERE desired_state = 'Running' AND phase <> 'Destroyed';
