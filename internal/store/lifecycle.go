package store

import (
	"context"
	"errors"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/lifecycle"
)

var errNoDeadline = errors.New("no eligible environment deadline")

// ReconcileLifecycle uses PostgreSQL as the durable schedule. Each transition
// commits separately, so an interrupted batch resumes at the first uncommitted
// deadline. Locked rows stay eligible for the next scan if their writer rolls
// back. Never act on an expiry observed outside the environment row lock.
func (s *Store) ReconcileLifecycle(ctx context.Context, p domain.Principal, at time.Time, limit int) (lifecycle.Result, error) {
	var result lifecycle.Result
	if p.Role != "system" || p.Kind != "lifecycle" {
		return result, domain.ErrForbidden
	}
	if limit < 1 || limit > lifecycle.BatchSize {
		return result, errors.New("invalid lifecycle batch size")
	}
	if at.IsZero() {
		if err := s.pool.QueryRow(ctx, "SELECT statement_timestamp()").Scan(&at); err != nil {
			return result, err
		}
	}
	for range limit {
		expired, err := s.deadline(ctx, p, at)
		if errors.Is(err, errNoDeadline) {
			break
		}
		if err != nil {
			return result, err
		}
		if expired {
			result.Expired++
		} else {
			result.Warned++
		}
	}
	if err := s.startMetering(ctx, p); err != nil {
		return result, err
	}
	return result, s.budgetAlerts(ctx, p, at)
}

func (s *Store) deadline(ctx context.Context, p domain.Principal, at time.Time) (bool, error) {
	tx, err := s.begin(ctx, p)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	e, err := scanEnvironment(tx.QueryRow(ctx, `SELECT `+environmentColumns+`
		FROM heimdall.environments
		WHERE tenant_id=$1 AND desired_state IN ('Running','Sleeping') AND phase<>'Destroyed'
			AND expires_at <= $2 AND (expires_at <= $3 OR
				(build_state='ready' AND expiry_warned_for IS DISTINCT FROM expires_at))
		ORDER BY expires_at, id LIMIT 1 FOR UPDATE SKIP LOCKED`,
		p.TenantID, at.Add(lifecycle.WarningLead), at))
	if errors.Is(err, domain.ErrNotFound) {
		return false, errNoDeadline
	}
	if err != nil {
		return false, err
	}
	if !e.ExpiresAt.After(at) {
		if _, err = act(ctx, tx, p, e, domain.Action{Kind: "delete", Reason: "ttl_expired"}); err != nil {
			return false, err
		}
		return true, tx.Commit(ctx)
	}
	// Keep this marker separate from the optimistic version. An informational
	// warning must not invalidate an extension already in flight.
	if _, err = tx.Exec(ctx, `UPDATE heimdall.environments SET expiry_warned_for=expires_at WHERE id=$1`, e.ID); err != nil {
		return false, err
	}
	meta := map[string]any{"expiresAt": e.ExpiresAt, "generation": e.Generation}
	if err = event(ctx, tx, p, e, "environment.expiring", meta, ""); err != nil {
		return false, err
	}
	if err = audit(ctx, tx, p, "environment.expiring", e.ID, meta); err != nil {
		return false, err
	}
	if err = notify(ctx, tx, p, e); err != nil {
		return false, err
	}
	return false, tx.Commit(ctx)
}
