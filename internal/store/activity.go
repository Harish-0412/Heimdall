package store

import (
	"context"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
)

func sleepAfter(e domain.Environment) int64 {
	if e.BuildState != "ready" {
		return 0
	}
	cfg := e.VerifiedConfig(config.BaselinePolicy())
	if cfg == nil {
		return 0
	}
	// Round fractional seconds up so that sleep never precedes the user's limit.
	return int64((cfg.Preview.SleepAfter.Std() + time.Second - 1) / time.Second)
}

// ReportActivity uses the same environment lock as reset, extension, status,
// deletion and deployment. Only a fresh observation can trigger sleep. No
// scanner can mistake an offline agent for a quiet environment.
func (s *Store) ReportActivity(ctx context.Context, p domain.Principal, id string, a domain.Activity) error {
	if p.Role != "agent" || p.ClusterID == "" {
		return domain.ErrForbidden
	}
	tx, err := s.begin(ctx, p)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	env, err := getEnvironment(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if err = checkEnvironment(p, env); err != nil {
		return err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return err
	}
	a.ObservedAt = a.ObservedAt.UTC().Truncate(time.Microsecond)
	since, sleep, err := env.ObserveActivity(a, now)
	if err != nil {
		return err
	}
	if sleep {
		system := domain.Principal{TenantID: p.TenantID, Role: "system", Kind: "lifecycle", ActorID: "system:lifecycle"}
		meta := map[string]any{"idleSince": since, "observedAt": a.ObservedAt, "clusterId": p.ClusterID, "generation": a.Generation, "sleepAfterSeconds": env.SleepAfterSeconds}
		if err = audit(ctx, tx, system, "environment.idle", id, meta); err != nil {
			return err
		}
		if _, err = act(ctx, tx, system, env, domain.Action{Kind: "sleep", Reason: "idle_timeout"}); err != nil {
			return err
		}
	} else {
		// Observations are independent of the optimistic intent version and the
		// desired revision, so an open confirmation dialog stays valid.
		if _, err = tx.Exec(ctx, `UPDATE heimdall.environments SET activity_observed_at=$2,idle_since=$3 WHERE id=$1`, env.ID, a.ObservedAt, since); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
