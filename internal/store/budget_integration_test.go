//go:build integration

package store_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
	"github.com/heimdall-dev/heimdall/internal/usage"
	"github.com/jackc/pgx/v5"
)

func TestLedgerTracksSleepWakeReleaseAndTenantBoundaries(t *testing.T) {
	f := storetest.New(t)
	ctx, p, s := t.Context(), f.Principal, f.Store
	viewer := p
	viewer.Role = "viewer"
	b, err := s.GetBudget(ctx, p)
	if err != nil || b.Mode != usage.Observe || b.MonthlyLimitCents != 0 {
		t.Fatalf("default: %+v %v", b, err)
	}
	if _, err = s.SetBudget(ctx, viewer, b); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("viewer changed budget")
	}
	if _, err = s.GetUsage(ctx, agentFor(f), ""); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("agent read costs")
	}
	b.MonthlyLimitCents, b.Rates.CPU = 1, 1_000_000
	updated, err := s.SetBudget(ctx, p, b)
	if err != nil || updated.Version != b.Version+1 {
		t.Fatalf("budget update: %+v %v", updated, err)
	}
	if _, err = s.SetBudget(ctx, p, b); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale budget overwrite", err)
	}
	e := shopPreview(t, f, 17)
	check := func(state string, cpu, storage int) {
		t.Helper()
		r, err := s.GetUsage(ctx, viewer, "")
		if err != nil || len(r.Items) != 1 || r.Items[0].PullRequest != 17 || r.Items[0].Repository != f.Repository.FullName || r.Items[0].State != state ||
			r.CanEdit || r.Allocation.CPUMilli != cpu || r.Allocation.StorageMi != storage || r.Unmetered != 0 || r.TenantID != p.TenantID {
			t.Fatalf("expected %s cpu %d disk %d, got %+v %v", state, cpu, storage, r, err)
		}
		if cpu > 0 && (r.Totals.HourlyUSD != float64(cpu)/1000 || r.ProjectedUSD <= 0) {
			t.Fatalf("missing or incorrect forecast %+v", r)
		}
	}
	act := func(kind string) {
		t.Helper()
		e, err = s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: kind}, "")
		if err != nil {
			t.Fatal(err)
		}
	}
	check(usage.Running, 420, 2048)
	if err = s.RecordUsage(ctx, agentFor(f), domain.UsageSample{EnvironmentID: e.ID, CPUMilli: 999999}); err != nil {
		t.Fatal(err)
	}
	check(usage.Running, 420, 2048)
	if other, err := s.GetUsage(ctx, f.Other, ""); err != nil || len(other.Items) != 0 || other.Budget.Rates.CPU != 0 {
		t.Fatal("cross-tenant usage", err)
	}
	act("sleep")
	check(usage.Running, 420, 2048)
	e = runtimePhase(t, f, e, "Sleeping")
	check(usage.Sleeping, 170, 2048)
	act("wake")
	check(usage.Running, 420, 2048)
	e = runtimePhase(t, f, e, "Ready")
	act("delete")
	check(usage.Running, 420, 2048)
	e = runtimePhase(t, f, e, "Destroyed")
	check(usage.Released, 0, 0)
	if _, err = s.GetUsage(ctx, p, "2025-13"); !errors.Is(err, usage.ErrInvalidMonth) {
		t.Fatal(err)
	}
}
func TestBudgetReservationSerializesAdmissionsAndNeverBlocksCleanup(t *testing.T) {
	f := storetest.New(t)
	ctx, p, s := t.Context(), f.Principal, f.Store
	b, err := s.GetBudget(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	b.Mode, b.Rates.CPU = usage.Enforce, 1_000_000
	// With the budget between one and two reservations, exactly one of
	// two simultaneous admissions can succeed, even across month rollover.
	now := time.Now().UTC()
	hours := min(12.0, usage.MonthStart(now).AddDate(0, 1, 0).Sub(now).Hours())
	b.MonthlyLimitCents = int64(max(hours, 12-hours) * 42 * 1.5)
	if b, err = s.SetBudget(ctx, p, b); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		e   domain.Environment
		err error
	}
	outcomes := make(chan outcome, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, number := range []int64{1, 2} {
		in := shopInput(t, f, number)
		wg.Go(func() { <-start; env, err := s.CreateEnvironment(ctx, p, in, ""); outcomes <- outcome{env, err} })
	}
	close(start)
	wg.Wait()
	close(outcomes)
	var e domain.Environment
	var accepted, denied int
	for o := range outcomes {
		switch {
		case o.err == nil:
			accepted++
			e = o.e
		case errors.Is(o.err, usage.ErrBudgetExceeded):
			denied++
		default:
			t.Fatal(o.err)
		}
	}
	if accepted != 1 || denied != 1 {
		t.Fatalf("accepted %d denied %d", accepted, denied)
	}
	e = runtimePhase(t, f, runtimePhase(t, f, e, "Provisioning"), "Ready")
	b.MonthlyLimitCents = 1
	if _, err = s.SetBudget(ctx, p, b); err != nil {
		t.Fatal(err)
	}
	later := e.ExpiresAt.Add(2 * time.Hour)
	deny := func(a domain.Action) {
		t.Helper()
		if _, err := s.ActEnvironment(ctx, p, e.ID, e.Version, a, "denied-"+a.Kind); !errors.Is(err, usage.ErrBudgetExceeded) {
			t.Fatalf("budget bypassed for %s: %v", a.Kind, err)
		}
		same, err := s.GetEnvironment(ctx, p, e.ID)
		if err != nil || same.Version != e.Version || same.Generation != e.Generation || same.DesiredState != e.DesiredState {
			t.Fatal("rejection changed intent")
		}
	}
	deny(domain.Action{Kind: "extend", ExpiresAt: &later})
	deny(domain.Action{Kind: "retry"})
	e, err = s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: "sleep"}, "")
	if err != nil {
		t.Fatal(err)
	}
	e = runtimePhase(t, f, e, "Sleeping")
	deny(domain.Action{Kind: "wake"})
	r, err := s.GetUsage(ctx, p, "")
	if err != nil || len(r.Items) != 1 || r.Allocation.CPUMilli != 170 {
		t.Fatalf("budget rejection leaked a reservation: %+v %v", r, err)
	}
	if _, err = s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: "delete"}, ""); err != nil {
		t.Fatal(err)
	}
}
func TestRequestedResourceQuotasAndBudgetAlerts(t *testing.T) {
	f := storetest.New(t)
	ctx, p, s := t.Context(), f.Principal, f.Store
	b, err := s.GetBudget(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	original := b.Quota
	for _, q := range []domain.Quota{
		{MaxEnvironments: 2, MaxCPUMilli: 419, MaxMemoryMi: 9000, MaxStorageMi: 4096},
		{MaxEnvironments: 2, MaxCPUMilli: 999, MaxMemoryMi: 500, MaxStorageMi: 4096},
		{MaxEnvironments: 2, MaxCPUMilli: 999, MaxMemoryMi: 9000, MaxStorageMi: 2047},
	} {
		b.Quota = q
		if b, err = s.SetBudget(ctx, p, b); err != nil {
			t.Fatal(err)
		}
		if _, err = s.CreateEnvironment(ctx, p, shopInput(t, f, 22), ""); !errors.Is(err, domain.ErrQuotaExceeded) {
			t.Fatalf("ignored quota %+v: %v", q, err)
		}
	}
	b.Quota, b.Rates.CPU, b.MonthlyLimitCents = original, 1_000_000, 10
	if _, err = s.SetBudget(ctx, p, b); err != nil {
		t.Fatal(err)
	}
	env := shopPreview(t, f, 22)
	// A deterministic interval lets us verify actual spend and audit
	// deduplication independently of the current UTC day.
	conn, err := pgx.Connect(ctx, f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	start := time.Date(2024, 11, 3, 0, 0, 0, 0, time.UTC)
	if _, err = conn.Exec(ctx, `UPDATE heimdall.usage_samples SET sampled_at=$2 WHERE environment_id=$1`, env.ID, start); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = s.ReconcileLifecycle(ctx, lifecyclePrincipal(p.TenantID), start.Add(time.Hour), 4); err != nil {
			t.Fatal(err)
		}
	}
	var alerts int
	if err = conn.QueryRow(ctx, `SELECT count(*) FROM heimdall.audit_log WHERE tenant_id=$1 AND action IN ('budget.warning','budget.exceeded','budget.projected')`, p.TenantID).Scan(&alerts); err != nil || alerts != 3 {
		t.Fatalf("alerts %d, err %v", alerts, err)
	}
	r, err := s.GetUsage(ctx, p, "2024-11")
	if err != nil || r.Status != "exceeded" || r.Totals.RunningHours != 28*24 {
		t.Fatalf("historical report %+v %v", r, err)
	}
}
