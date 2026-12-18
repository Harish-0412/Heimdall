package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/usage"
	"github.com/jackc/pgx/v5"
)

type allocationProfile struct {
	Running  config.Allocation `json:"running"`
	Sleeping config.Allocation `json:"sleeping"`
}

func reservationProfile(ctx context.Context, tx pgx.Tx, e domain.Environment) (*allocationProfile, error) {
	if e.DesiredState == "Sleeping" || e.Phase == "Waking" {
		// A new build always arrives as Pending. Only sleep/wake may
		// reuse the last reservation. Raw agent measurements are irrelevant.
		var previous *allocationProfile
		err := tx.QueryRow(ctx, `SELECT allocation_profile FROM heimdall.usage_samples
 WHERE tenant_id=$1 AND environment_id=$2 AND allocation_state<>'measurement'
 ORDER BY sampled_at DESC,id DESC LIMIT 1`, e.TenantID, e.ID).Scan(&previous)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if previous != nil {
			return previous, nil
		}
	}
	// Also handles the first observation of a pre-upgrade reservation.
	current, err := getPolicy(ctx, tx, domain.Principal{TenantID: e.TenantID})
	if err != nil {
		return nil, err
	}
	p := config.BaselinePolicy()
	p.MinMemoryRequestPercent = current.MinMemoryRequestPercent
	cfg := e.VerifiedConfig(p)
	if cfg == nil {
		return nil, nil
	}
	return &allocationProfile{
		Running:  cfg.RequestedAllocation(p, false),
		Sleeping: cfg.RequestedAllocation(p, true),
	}, nil
}

// Append only at reservation boundaries. Pending replacement builds retain
// the last committed allocation. Sleep and deletion reduce it only when the
// agent confirms success. This also keeps charging during an outage.
func appendAllocation(ctx context.Context, tx pgx.Tx, e domain.Environment, state string) error {
	var a config.Allocation
	var profile *allocationProfile
	if state != usage.Released {
		var err error
		profile, err = reservationProfile(ctx, tx, e)
		if err != nil {
			return err
		}
		switch {
		case profile == nil:
			state = usage.Unknown
		case state == usage.Sleeping:
			a = profile.Sleeping
		default:
			a = profile.Running
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO heimdall.usage_samples
 (tenant_id,environment_id,cpu_milli,memory_mi,storage_mi,sampled_at,allocation_state,generation,allocation_profile)
 VALUES($1,$2,$3,$4,$5,clock_timestamp(),$6,$7,$8)`, e.TenantID, e.ID, a.CPUMilli, a.MemoryMi, a.StorageMi, state, e.Generation, profile)
	return err
}

// Admission is checked against the proposed allocation inside the intent
// transaction. A rejection rolls back intent, usage, audit and idempotency.
func admitAllocation(ctx context.Context, tx pgx.Tx, p domain.Principal, e domain.Environment, replace bool) error {
	b, err := readBudget(ctx, tx, p, true)
	if err != nil {
		return err
	}
	if replace {
		if err = appendAllocation(ctx, tx, e, usage.Running); err != nil {
			return err
		}
	}
	var cpu, mem, disk int64
	var missing int
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(l.cpu_milli),0),coalesce(sum(l.memory_mi),0),coalesce(sum(l.storage_mi),0),
   count(*) FILTER(WHERE l.allocation_state IS NULL)
   FROM heimdall.environments e LEFT JOIN LATERAL(
    SELECT u.cpu_milli,u.memory_mi,u.storage_mi,u.allocation_state FROM heimdall.usage_samples u
    WHERE u.tenant_id=$1 AND u.environment_id=e.id AND u.allocation_state<>'measurement'
    ORDER BY u.sampled_at DESC,u.id DESC LIMIT 1
   ) l ON true WHERE e.tenant_id=$1 AND e.phase<>'Destroyed' AND e.spec<>'{}'::jsonb`, p.TenantID).Scan(&cpu, &mem, &disk, &missing)
	if err != nil {
		return err
	}
	if missing > 0 || cpu > int64(b.Quota.MaxCPUMilli) || mem > int64(b.Quota.MaxMemoryMi) || disk > int64(b.Quota.MaxStorageMi) {
		return domain.ErrQuotaExceeded
	}
	if b.Mode != usage.Enforce {
		return nil
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return err
	}
	from := usage.MonthStart(now)
	entries, err := ledger(ctx, tx, p, from, now)
	if err != nil {
		return err
	}
	// A late-month creation or extension must also fit in every subsequent
	// month it reserves. The configured TTL is bounded by the tenant policy.
	for month := from; ; month = month.AddDate(0, 1, 0) {
		if !usage.Summarize(entries, month, now, b).AllowsGrowth() {
			return usage.ErrBudgetExceeded
		}
		if !month.AddDate(0, 1, 0).Before(e.ExpiresAt) {
			break
		}
	}
	return nil
}

// A deploy of the new control plane can find resources that predate the
// ledger. Start measuring them now without manufacturing historical spend.
// Locks are skipped so an in-flight extension or cleanup always wins.
func (s *Store) startMetering(ctx context.Context, p domain.Principal) error {
	tx, err := s.begin(ctx, p)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT `+environmentColumns+` FROM heimdall.environments e
 WHERE tenant_id=$1 AND phase<>'Destroyed' AND spec<>'{}'::jsonb
 AND NOT EXISTS (SELECT 1 FROM heimdall.usage_samples u WHERE u.tenant_id=$1 AND u.environment_id=e.id AND u.allocation_state<>'measurement')
 ORDER BY e.id LIMIT 32 FOR UPDATE OF e SKIP LOCKED`, p.TenantID)
	if err != nil {
		return err
	}
	var pending []domain.Environment
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, e)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, e := range pending {
		state := usage.Running
		if e.Phase == "Sleeping" {
			state = usage.Sleeping
		}
		if e.BuildState == "pending" {
			// A replacement may have a different head than the retained spec.
			e.Commit = e.ResetSpec().Commit
		}
		if err = appendAllocation(ctx, tx, e, state); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE heimdall.environments SET sleep_after_seconds=$2 WHERE id=$1`, e.ID, sleepAfter(e)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Only a bounded audit notification is persisted. It is unique per UTC
// month, budget revision and threshold even with multiple API replicas.
func (s *Store) budgetAlerts(ctx context.Context, p domain.Principal, at time.Time) error {
	tx, err := s.begin(ctx, p)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	b, err := readBudget(ctx, tx, p, false)
	if err != nil || b.MonthlyLimitCents == 0 {
		return err
	}
	entries, err := ledger(ctx, tx, p, usage.MonthStart(at), at)
	if err != nil {
		return err
	}
	report := usage.Summarize(entries, at, at, b)
	limit := float64(b.MonthlyLimitCents) / 100
	resource := fmt.Sprintf("%s:%d", report.Month, b.Version)
	for _, threshold := range []struct {
		kind    string
		reached bool
	}{
		{"budget.warning", report.Totals.EstimatedUSD >= limit*float64(b.AlertPercent)/100},
		{"budget.exceeded", report.Totals.EstimatedUSD >= limit},
		{"budget.projected", report.ProjectedUSD >= limit},
	} {
		if !threshold.reached {
			continue
		}
		details := map[string]any{"estimatedUSD": report.Totals.EstimatedUSD, "projectedUSD": report.ProjectedUSD, "limitCents": b.MonthlyLimitCents, "alertPercent": b.AlertPercent}
		_, err = tx.Exec(ctx, `INSERT INTO heimdall.audit_log(tenant_id,actor_id,action,resource,metadata)
   VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, p.TenantID, p.ActorID, threshold.kind, resource, raw(details))
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
