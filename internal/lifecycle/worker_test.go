package lifecycle

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
)

type schedule struct {
	discovery int
	scans     []time.Time
	visits    []string
	times     []time.Time
	t         *testing.T
}

var errOutage = errors.New("database unavailable")

func (s *schedule) ActiveTenants(ctx context.Context) ([]string, error) {
	s.discovery++
	s.scans = append(s.scans, time.Now())
	if _, ok := ctx.Deadline(); !ok {
		s.t.Error("discovery lacks timeout")
	}
	if s.discovery == 1 {
		return nil, errOutage
	}
	return []string{"down", "busy", "healthy"}, nil
}
func (s *schedule) ReconcileLifecycle(ctx context.Context, p domain.Principal, at time.Time, limit int) (Result, error) {
	if _, ok := ctx.Deadline(); !ok || p.Kind != "lifecycle" || p.ActorID != "system:lifecycle" || p.Role != "system" || limit != BatchSize {
		s.t.Error("unbounded or unauthorized sweep")
	}
	s.visits = append(s.visits, p.TenantID)
	s.times = append(s.times, at)
	if p.TenantID == "down" {
		return Result{}, errOutage
	}
	if p.TenantID == "busy" && s.discovery == 2 {
		return Result{Expired: BatchSize - 1, Warned: 1}, nil
	}
	return Result{}, nil
}

func TestFairSweep(t *testing.T) {
	s := &schedule{discovery: 1, t: t}
	at := time.Now().UTC()
	backlog, err := Sweep(t.Context(), s, at)
	if !backlog || !errors.Is(err, errOutage) || !slices.Equal(s.visits, []string{"down", "busy", "healthy"}) {
		t.Fatalf("partial sweep %v %v %v", backlog, err, s.visits)
	}
	for _, got := range s.times {
		if !got.Equal(at) {
			t.Fatal("scanner ignored explicit time")
		}
	}
}

func TestRunRecoversAndStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := &schedule{t: t}
		start := time.Now()
		done := make(chan struct{})
		go func() { defer close(done); Run(ctx, s) }()
		synctest.Wait()
		time.Sleep(Interval)
		synctest.Wait()
		time.Sleep(time.Second)
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("worker did not stop immediately")
		}
		want := []time.Time{start, start.Add(Interval), start.Add(Interval + time.Second)}
		if !slices.Equal(s.scans, want) || len(s.visits) != 6 || !s.times[0].IsZero() {
			t.Fatalf("startup, recovery and backlog scans: %v, tenant visits: %v", s.scans, s.visits)
		}
	})
}
