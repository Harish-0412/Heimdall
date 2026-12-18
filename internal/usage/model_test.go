package usage

import (
	"math"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
)

func testBudget() Budget {
	return Budget{Version: 1, Mode: Enforce, MonthlyLimitCents: 10000, AlertPercent: 80, Rates: Rates{CPU: 1_000_000, Memory: 100_000, Storage: 10_000, Cluster: 2_000_000, Nodes: 1_000_000}, Quota: domain.Quota{MaxEnvironments: 5, MaxCPUMilli: 8000, MaxMemoryMi: 16384, MaxStorageMi: 8192}}
}

func near(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-8 || math.IsNaN(got) {
		t.Fatalf("got %.10f, want %.10f", got, want)
	}
}

func TestAllocationHoursAndApportionedClusterCosts(t *testing.T) {
	start := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	sample := func(id, cluster string, at, expiry int, state string, cpu, mem, disk int) Sample {
		return Sample{Identity: Identity{EnvironmentID: id, ClusterID: cluster}, At: start.Add(time.Duration(at) * time.Hour), ExpiresAt: start.Add(time.Duration(expiry) * time.Hour), State: state, Resources: config.Allocation{CPUMilli: cpu, MemoryMi: mem, StorageMi: disk}}
	}
	data := []Sample{
		sample("B", "cluster-1", 1, 5, Running, 500, 1024, 0),
		sample("A", "cluster-1", -10, 6, Running, 1000, 2048, 1024),
		sample("A", "cluster-1", 2, 6, Sleeping, 100, 256, 1024),
		sample("B", "cluster-1", 3, 5, Released, 0, 0, 0),
		sample("C", "cluster-2", 1, 5, Running, 1000, 1024, 1024),
		sample("D", "cluster-1", -12, 2, Running, 500, 1024, 0),
		sample("D", "cluster-1", 0, 2, Released, 0, 0, 0),
		sample("E", "cluster-1", 1, 2, Sleeping, 0, 0, 0),
	}
	r := Summarize(data, start, start.Add(4*time.Hour), testBudget())
	if len(r.Items) != 4 || r.Items[0].EnvironmentID != "A" || r.Items[1].State != Released {
		t.Fatalf("%+v", r)
	}
	a := r.Items[0]
	near(t, a.RunningHours, 2)
	near(t, a.SleepingHours, 2)
	near(t, a.CPUCoreHours, 2.2)
	near(t, a.MemoryGiBHours, 4.5)
	near(t, a.StorageGiBHours, 4)
	near(t, a.ComputeUSD, 2.65)
	near(t, a.StorageUSD, 0.04)
	// A is alone for two hours and splits two with B. E occupies no resources.
	near(t, a.ClusterUSD, 6)
	near(t, a.NodesUSD, 3)
	near(t, a.EstimatedUSD, 11.69)
	near(t, r.Items[1].EstimatedUSD, 4.2)
	near(t, r.Items[2].EstimatedUSD, 12.33)
	near(t, r.Items[3].EstimatedUSD, 0)
	near(t, r.Totals.EstimatedUSD, 28.22)
	near(t, r.Totals.ClusterUSD, 14)
	near(t, r.Totals.NodesUSD, 7)
	near(t, r.Totals.HourlyUSD, 3.135+4.11)
	near(t, r.ProjectedUSD, 28.22+3.135*2+4.11)
	if r.Allocation.CPUMilli != 1100 || r.Allocation.StorageMi != 2048 {
		t.Fatalf("incorrect current allocation: %+v", r.Allocation)
	}
}
func TestBudgetRolloverAndForecast(t *testing.T) {
	now := time.Date(2028, 2, 29, 23, 0, 0, 0, time.UTC)
	b := testBudget()
	b.Rates = Rates{CPU: 1_000_000}
	b.MonthlyLimitCents = 200
	data := []Sample{{Identity: Identity{EnvironmentID: "one"}, At: now.Add(-time.Hour), ExpiresAt: now.Add(4 * time.Hour), State: Running, Resources: config.Allocation{CPUMilli: 1000}}}
	feb := Summarize(data, now, now, b)
	near(t, feb.ProjectedUSD, 2)
	if !feb.AllowsGrowth() || feb.Status != "projected" {
		t.Fatal(feb)
	}
	march := Summarize(data, now.Add(time.Hour), now, b)
	near(t, march.ProjectedUSD, 3)
	if march.AllowsGrowth() {
		t.Fatal("next-month reservation over budget")
	}
	historical := Summarize(data, now, now.Add(time.Hour), b)
	if historical.AllowsGrowth() || historical.Status != "exceeded" {
		t.Fatal("did not stop admission on spent budget")
	}
	near(t, historical.Totals.EstimatedUSD, 2)
	b.Mode = Observe
	if !Summarize(data, now.Add(time.Hour), now, b).AllowsGrowth() {
		t.Fatal("observation should not gate")
	}
	b.Mode = Enforce
	data[0].State = Unknown
	if Summarize(data, now, now, b).AllowsGrowth() {
		t.Fatal("enforcement must fail closed on unmetered reservations")
	}
}
func TestBudgetValidation(t *testing.T) {
	b := testBudget()
	if !b.Valid() {
		t.Fatal("valid policy rejected")
	}
	for _, mutate := range []func(*Budget){
		func(b *Budget) { b.Mode = "ignore" }, func(b *Budget) { b.MonthlyLimitCents = 0 }, func(b *Budget) { b.AlertPercent = 0 }, func(b *Budget) { b.Rates = Rates{} }, func(b *Budget) { b.Rates.Storage = -1 }, func(b *Budget) { b.Quota.MaxCPUMilli = 0 }, func(b *Budget) { b.Version = 0 },
	} {
		invalid := b
		mutate(&invalid)
		if invalid.Valid() {
			t.Fatal("invalid budget accepted", invalid)
		}
	}
}
