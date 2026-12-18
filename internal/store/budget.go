package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/usage"
	"github.com/jackc/pgx/v5"
)

// The existing quota row is also the serialization point for reservations.
// Every admission acquires locks in environment, quota, policy order.
func readBudget(ctx context.Context, tx pgx.Tx, p domain.Principal, lock bool) (usage.Budget, error) {
	q := `SELECT budget_version,cost_settings,max_environments,max_cpu_milli,max_memory_mi,max_storage_mi FROM heimdall.quotas WHERE tenant_id=$1`
	if lock {
		q += " FOR UPDATE"
	}
	var version int64
	var limits domain.Quota
	var settings []byte
	if err := tx.QueryRow(ctx, q, p.TenantID).Scan(&version, &settings, &limits.MaxEnvironments, &limits.MaxCPUMilli, &limits.MaxMemoryMi, &limits.MaxStorageMi); err != nil {
		return usage.Budget{}, translate(err)
	}
	b := usage.Budget{Mode: usage.Observe, AlertPercent: 80}
	if err := json.Unmarshal(settings, &b); err != nil {
		return b, err
	}
	b.Version, b.Quota = version, limits
	return b, nil
}
func canReadCost(p domain.Principal) bool {
	return p.Role == "admin" || p.Role == "member" || p.Role == "viewer"
}
func (s *Store) GetBudget(ctx context.Context, p domain.Principal) (usage.Budget, error) {
	if !canReadCost(p) {
		return usage.Budget{}, domain.ErrForbidden
	}
	tx, err := s.begin(ctx, p)
	if err != nil {
		return usage.Budget{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return readBudget(ctx, tx, p, false)
}
func (s *Store) SetBudget(ctx context.Context, p domain.Principal, b usage.Budget) (usage.Budget, error) {
	if p.Role != "admin" {
		return usage.Budget{}, domain.ErrForbidden
	}
	if !b.Valid() {
		return usage.Budget{}, usage.ErrInvalidBudget
	}
	tx, err := s.begin(ctx, p)
	if err != nil {
		return usage.Budget{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := b.Quota
	settings := raw(map[string]any{"mode": b.Mode, "rates": b.Rates, "monthlyLimitCents": b.MonthlyLimitCents, "alertPercent": b.AlertPercent})
	err = tx.QueryRow(ctx, `UPDATE heimdall.quotas SET budget_version=budget_version+1,cost_settings=$3,
   max_environments=$4,max_cpu_milli=$5,max_memory_mi=$6,max_storage_mi=$7
   WHERE tenant_id=$1 AND budget_version=$2 RETURNING budget_version`,
		p.TenantID, b.Version, settings, q.MaxEnvironments, q.MaxCPUMilli, q.MaxMemoryMi, q.MaxStorageMi).Scan(&b.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return usage.Budget{}, domain.ErrConflict
	}
	if err != nil {
		return usage.Budget{}, err
	}
	if err = audit(ctx, tx, p, "budget.update", p.TenantID, b); err != nil {
		return usage.Budget{}, err
	}
	return b, tx.Commit(ctx)
}

func (s *Store) GetUsage(ctx context.Context, p domain.Principal, month string) (usage.Report, error) {
	var report usage.Report
	if !canReadCost(p) {
		return report, domain.ErrForbidden
	}
	tx, err := s.beginOptions(ctx, p, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return report, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	b, err := readBudget(ctx, tx, p, false)
	if err != nil {
		return report, err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT transaction_timestamp()").Scan(&now); err != nil {
		return report, err
	}
	from := usage.MonthStart(now)
	if month != "" {
		from, err = time.Parse("2006-01", month)
		if err != nil || from.Year() < 2000 || from.After(now) {
			return report, usage.ErrInvalidMonth
		}
	}
	samples, err := ledger(ctx, tx, p, from, now)
	if err != nil {
		return report, err
	}
	report = usage.Summarize(samples, from, now, b)
	report.TenantID = p.TenantID
	report.CanEdit = p.Role == "admin"
	return report, nil
}

// Include the most recent reservation at the month boundary even when a
// preview has not changed for weeks. An agent's measurements cannot affect
// a tenant's estimate, quota or budget.
func ledger(ctx context.Context, tx pgx.Tx, p domain.Principal, from, now time.Time) ([]usage.Sample, error) {
	until := from.AddDate(0, 1, 0)
	rows, err := tx.Query(ctx, `WITH changes AS (
 (SELECT DISTINCT ON (environment_id) id,environment_id,allocation_state,cpu_milli,memory_mi,storage_mi,sampled_at
  FROM heimdall.usage_samples WHERE tenant_id=$1 AND allocation_state<>'measurement' AND sampled_at<$2
  ORDER BY environment_id,sampled_at DESC,id DESC)
 UNION ALL
 SELECT id,environment_id,allocation_state,cpu_milli,memory_mi,storage_mi,sampled_at
  FROM heimdall.usage_samples WHERE tenant_id=$1 AND allocation_state<>'measurement' AND sampled_at>=$2 AND sampled_at<$3 AND sampled_at<=$4)
 SELECT c.environment_id,e.repository_id::text,r.full_name,e.pull_request,e.cluster_id::text,
        c.sampled_at,e.expires_at,c.allocation_state,c.cpu_milli,c.memory_mi,c.storage_mi
 FROM changes c JOIN heimdall.environments e ON e.tenant_id=$1 AND e.id=c.environment_id
 JOIN heimdall.repositories r ON r.tenant_id=$1 AND r.id=e.repository_id
 WHERE c.sampled_at>=$2 OR c.allocation_state<>'released'
 ORDER BY c.sampled_at,c.id`, p.TenantID, from, until, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []usage.Sample
	for rows.Next() {
		var v usage.Sample
		if err = rows.Scan(&v.EnvironmentID, &v.RepositoryID, &v.Repository, &v.PullRequest, &v.ClusterID, &v.At, &v.ExpiresAt, &v.State, &v.Resources.CPUMilli, &v.Resources.MemoryMi, &v.Resources.StorageMi); err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
