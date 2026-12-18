-- +goose Up
-- Existing point measurements are separate from the control plane's trusted
-- allocation ledger. Both remain append-only under the existing tenant RLS.
ALTER TABLE heimdall.usage_samples
 ADD COLUMN allocation_state text NOT NULL DEFAULT 'measurement'
   CHECK (allocation_state IN ('measurement','running','sleeping','released','unknown')),
 ADD COLUMN generation bigint,
 ADD CONSTRAINT allocation_generation CHECK (allocation_state='measurement' OR (generation IS NOT NULL AND generation>0));
CREATE INDEX usage_ledger ON heimdall.usage_samples (tenant_id,environment_id,sampled_at DESC,id DESC)
 INCLUDE (allocation_state,cpu_milli,memory_mi,storage_mi) WHERE allocation_state<>'measurement';
CREATE INDEX usage_month ON heimdall.usage_samples (tenant_id,sampled_at,id) WHERE allocation_state<>'measurement';

-- The quotas row serializes concurrent reservations and budget changes.
ALTER TABLE heimdall.quotas
 ADD COLUMN budget_version bigint NOT NULL DEFAULT 1 CHECK (budget_version>0),
 ADD COLUMN cost_settings jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(cost_settings)='object' AND octet_length(cost_settings::text)<=4096);
CREATE UNIQUE INDEX monthly_budget_alert ON heimdall.audit_log(tenant_id,action,resource)
 WHERE action IN ('budget.warning','budget.exceeded','budget.projected');

-- +goose Down
DROP INDEX heimdall.monthly_budget_alert;
ALTER TABLE heimdall.quotas DROP COLUMN budget_version, DROP COLUMN cost_settings;
DROP INDEX heimdall.usage_month;
DROP INDEX heimdall.usage_ledger;
ALTER TABLE heimdall.usage_samples DROP CONSTRAINT allocation_generation, DROP COLUMN allocation_state, DROP COLUMN generation;
