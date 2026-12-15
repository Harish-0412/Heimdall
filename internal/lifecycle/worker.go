// Package lifecycle reconciles durable control-plane deadlines. Every API
// replica may run it, independently of the GitHub integration and the agent.
package lifecycle

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
)

const (
	BatchSize   = 32
	Interval    = 30 * time.Second
	WarningLead = 4 * time.Hour
)

type Result struct {
	Expired, Warned int
}

func (r Result) Count() int { return r.Expired + r.Warned }

type Store interface {
	ActiveTenants(context.Context) ([]string, error)
	ReconcileLifecycle(context.Context, domain.Principal, time.Time, int) (Result, error)
}

// Sweep gives each tenant a bounded turn. A zero timestamp uses the database
// clock. Tests can advance a fixed instant without waiting for wall time.
func Sweep(ctx context.Context, db Store, at time.Time) (bool, error) {
	discover, stop := context.WithTimeout(ctx, 10*time.Second)
	tenants, err := db.ActiveTenants(discover)
	stop()
	if err != nil {
		return false, err
	}
	var failures []error
	backlog := false
	for _, id := range tenants {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		p := domain.Principal{TenantID: id, ActorID: "system:lifecycle", Role: "system", Kind: "lifecycle"}
		tenantCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		result, err := db.ReconcileLifecycle(tenantCtx, p, at, BatchSize)
		cancel()
		if err != nil {
			failures = append(failures, err)
		}
		if result.Count() > 0 {
			slog.Info("preview deadlines reconciled", "tenant", id, "expired", result.Expired, "warned", result.Warned)
		}
		backlog = backlog || result.Count() == BatchSize
	}
	return backlog, errors.Join(failures...)
}

// Run scans immediately on startup and retries database failures without
// turning an outage into a permanent loss of scheduled work.
func Run(ctx context.Context, db Store) {
	for ctx.Err() == nil {
		backlog, err := Sweep(ctx, db, time.Time{})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Error("preview lifecycle sweep incomplete, retrying", "error", err)
		}
		delay := Interval
		if backlog {
			delay = time.Second
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
