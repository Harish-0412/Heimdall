// Package usage estimates the cost of declared allocations from immutable
// transition samples. It has no dependencies on a clock, database or provider.
package usage

import (
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
)

const (
	Running  = "running"
	Sleeping = "sleeping"
	Released = "released"
	Unknown  = "unknown"
	Observe  = "observe"
	Enforce  = "enforce"
)

// Rates are integer millionths of USD per unit-hour. Fixed cluster and node
// costs are separate optional pools, each charged once per occupied cluster.
type Rates struct {
	CPU     int64 `json:"cpuMicrosPerCoreHour"`
	Memory  int64 `json:"memoryMicrosPerGiBHour"`
	Storage int64 `json:"storageMicrosPerGiBHour"`
	Cluster int64 `json:"clusterMicrosPerHour"`
	Nodes   int64 `json:"nodeMicrosPerHour"`
}

type Budget struct {
	Version           int64        `json:"version"`
	Mode              string       `json:"mode"`
	MonthlyLimitCents int64        `json:"monthlyLimitCents"`
	AlertPercent      int          `json:"alertPercent"`
	Rates             Rates        `json:"rates"`
	Quota             domain.Quota `json:"quota"`
}

var ErrInvalidBudget = errors.New("invalid budget, rate or quota")
var ErrInvalidMonth = errors.New("invalid usage month")
var ErrBudgetExceeded = errors.New("tenant budget would be exceeded")

func (b Budget) Valid() bool {
	r, q := b.Rates, b.Quota
	return b.Version > 0 && (b.Mode == Observe || b.Mode == Enforce) &&
		b.MonthlyLimitCents >= 0 && b.MonthlyLimitCents <= 1_000_000_000 &&
		(b.Mode != Enforce || b.MonthlyLimitCents > 0) && (b.MonthlyLimitCents == 0 || r != (Rates{})) &&
		b.AlertPercent >= 1 && b.AlertPercent <= 100 &&
		min(r.CPU, r.Memory, r.Storage, r.Cluster, r.Nodes) >= 0 &&
		max(r.CPU, r.Memory, r.Storage, r.Cluster, r.Nodes) <= 1_000_000_000 &&
		min(q.MaxEnvironments, q.MaxCPUMilli, q.MaxMemoryMi, q.MaxStorageMi) > 0 &&
		q.MaxEnvironments <= 100000 && max(q.MaxCPUMilli, q.MaxMemoryMi, q.MaxStorageMi) <= math.MaxInt32
}

type Identity struct {
	EnvironmentID string `json:"environmentID"`
	RepositoryID  string `json:"repositoryID"`
	Repository    string `json:"repository"`
	PullRequest   int64  `json:"pullRequest"`
	ClusterID     string `json:"clusterID"`
}

type Sample struct {
	Identity
	At, ExpiresAt time.Time
	State         string
	Resources     config.Allocation
}

type Totals struct {
	RunningHours    float64 `json:"runningHours"`
	SleepingHours   float64 `json:"sleepingHours"`
	UnknownHours    float64 `json:"unknownHours"`
	CPUCoreHours    float64 `json:"cpuCoreHours"`
	MemoryGiBHours  float64 `json:"memoryGiBHours"`
	StorageGiBHours float64 `json:"storageGiBHours"`
	ComputeUSD      float64 `json:"computeUSD"`
	StorageUSD      float64 `json:"storageUSD"`
	ClusterUSD      float64 `json:"clusterUSD"`
	NodesUSD        float64 `json:"nodesUSD"`
	EstimatedUSD    float64 `json:"estimatedUSD"`
	HourlyUSD       float64 `json:"hourlyUSD"`
}

type Line struct {
	Identity
	Totals
	State      string            `json:"state"`
	Allocation config.Allocation `json:"allocation"`
}
type Report struct {
	CanEdit      bool              `json:"canEdit"`
	TenantID     string            `json:"tenantID"`
	Month        string            `json:"month"`
	From         time.Time         `json:"from"`
	Through      time.Time         `json:"through"`
	Budget       Budget            `json:"budget"`
	Totals       Totals            `json:"totals"`
	Allocation   config.Allocation `json:"allocation"`
	Items        []Line            `json:"items"`
	ProjectedUSD float64           `json:"projectedUSD"`
	Status       string            `json:"status"`
	Unmetered    int               `json:"unmetered"`
}

func MonthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Summarize clips every interval to the UTC month, including a reservation
// started before the first day. Samples with the same timestamp must arrive
// in insertion order. The current price schedule applies to the entire view.
func Summarize(samples []Sample, month, now time.Time, b Budget) Report {
	start := MonthStart(month)
	end := start.AddDate(0, 1, 0)
	through := now.UTC()
	if through.After(end) {
		through = end
	}
	if through.Before(start) {
		through = start
	}
	events := slices.Clone(samples)
	slices.SortStableFunc(events, func(a, b Sample) int { return a.At.Compare(b.At) })
	lines := integrate(events, start, through, b.Rates)
	report := Report{Month: start.Format("2006-01"), From: start, Through: through, Budget: b, Items: make([]Line, 0, len(lines))}
	for _, l := range lines {
		report.Items = append(report.Items, *l)
	}
	slices.SortFunc(report.Items, func(a, b Line) int { return strings.Compare(a.EnvironmentID, b.EnvironmentID) })
	for _, l := range report.Items {
		report.Totals.add(l.Totals)
		report.Allocation.CPUMilli += l.Allocation.CPUMilli
		report.Allocation.MemoryMi += l.Allocation.MemoryMi
		report.Allocation.StorageMi += l.Allocation.StorageMi
		if l.State == Unknown {
			report.Unmetered++
		}
	}
	report.ProjectedUSD = report.Totals.EstimatedUSD
	if through.Before(end) {
		future := forecast(events, now, end)
		for _, l := range integrate(future, through, end, b.Rates) {
			report.ProjectedUSD += l.EstimatedUSD
		}
	}
	report.Status = report.status()
	return report
}

func forecast(events []Sample, now, end time.Time) []Sample {
	// Reserve resources through expiry. An overdue deployment without a
	// destruction acknowledgement remains chargeable until the month ends.
	latest := map[string]Sample{}
	for _, s := range events {
		if !s.At.After(now) {
			latest[s.EnvironmentID] = s
		}
	}
	out := make([]Sample, 0, 2*len(latest))
	for _, s := range latest {
		if s.State == Released {
			continue
		}
		s.At = now
		out = append(out, s)
		if s.ExpiresAt.After(now) && s.ExpiresAt.Before(end) {
			out = append(out, Sample{Identity: s.Identity, At: s.ExpiresAt, State: Released})
		}
	}
	slices.SortFunc(out, func(a, b Sample) int {
		if cmp := a.At.Compare(b.At); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.EnvironmentID, b.EnvironmentID)
	})
	return out
}

func (r Report) status() string {
	switch {
	case r.Unmetered > 0 || r.Totals.UnknownHours > 0:
		return "incomplete"
	case r.Budget.Rates == (Rates{}):
		return "unpriced"
	case r.Budget.MonthlyLimitCents == 0:
		return "unlimited"
	case r.atLimit(r.Totals.EstimatedUSD):
		return "exceeded"
	case r.atLimit(r.ProjectedUSD):
		return "projected"
	case math.Round(r.Totals.EstimatedUSD*1e6) >= float64(r.Budget.MonthlyLimitCents)*float64(r.Budget.AlertPercent)*100:
		return "warning"
	default:
		return "healthy"
	}
}
func (r Report) atLimit(usd float64) bool {
	return math.Round(usd*1e6) >= float64(r.Budget.MonthlyLimitCents)*10000
}

// AllowsGrowth checks both spend already incurred and reservations. A
// projection exactly at the cap is allowed until actual spend reaches it.
func (r Report) AllowsGrowth() bool {
	return r.Budget.Mode != Enforce || (r.Unmetered == 0 && r.Totals.UnknownHours == 0 && !r.atLimit(r.Totals.EstimatedUSD) &&
		math.Round(r.ProjectedUSD*1e6) <= float64(r.Budget.MonthlyLimitCents)*10000)
}

func (t *Totals) add(v Totals) {
	t.RunningHours += v.RunningHours
	t.SleepingHours += v.SleepingHours
	t.UnknownHours += v.UnknownHours
	t.CPUCoreHours += v.CPUCoreHours
	t.MemoryGiBHours += v.MemoryGiBHours
	t.StorageGiBHours += v.StorageGiBHours
	t.ComputeUSD += v.ComputeUSD
	t.StorageUSD += v.StorageUSD
	t.ClusterUSD += v.ClusterUSD
	t.NodesUSD += v.NodesUSD
	t.EstimatedUSD += v.EstimatedUSD
	t.HourlyUSD += v.HourlyUSD
}
