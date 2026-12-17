//go:build integration

package store_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/store"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
	"github.com/jackc/pgx/v5"
)

func shopInput(t *testing.T, f *storetest.Fixture, pr int64) domain.CreateEnvironment {
	t.Helper()
	doc, err := os.ReadFile("../../examples/shopflow/heimdall.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	spec, err := json.Marshal(map[string]any{"commit": sha, "config": map[string]string{"inline": string(doc), "sha256": fmt.Sprintf("%x", sha256.Sum256(doc))}})
	if err != nil {
		t.Fatal(err)
	}
	return domain.CreateEnvironment{Owner: "tester", Commit: sha, PullRequest: pr, Spec: spec, RepositoryID: f.Repository.ID, ClusterID: f.Cluster.ID, ExpiresAt: time.Now().UTC().Add(12 * time.Hour)}
}
func shopPreview(t *testing.T, f *storetest.Fixture, pr int64) domain.Environment {
	t.Helper()
	e, err := f.Store.CreateEnvironment(t.Context(), f.Principal, shopInput(t, f, pr), "")
	if err != nil {
		t.Fatal(err)
	}
	return runtimePhase(t, f, runtimePhase(t, f, e, "Provisioning"), "Ready")
}
func TestDurableIdleWindowAndOneSleepAfterRestart(t *testing.T) {
	f := storetest.New(t)
	ctx, p, s, agent := t.Context(), f.Principal, f.Store, agentFor(f)
	env := shopPreview(t, f, 9)
	if env.SleepAfterSeconds != 14400 {
		t.Fatalf("invalid sleep threshold %+v", env)
	}
	first := domain.Activity{Generation: env.Generation, ObservedAt: time.Now().UTC().Add(-30 * time.Second).Truncate(time.Microsecond)}
	if err := s.ReportActivity(ctx, p, env.ID, first); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal(err)
	}
	wrong := agent
	wrong.ClusterID = f.OtherCluster.ID
	if err := s.ReportActivity(ctx, wrong, env.ID, first); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	wrong.TenantID = f.Other.TenantID
	if err := s.ReportActivity(ctx, wrong, env.ID, first); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.ReportActivity(ctx, agent, env.ID, first); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.GetEnvironment(ctx, p, env.ID)
	if err != nil || got.IdleSince == nil || !got.IdleSince.Equal(first.ObservedAt) || got.Version != env.Version {
		t.Fatalf("first observation %+v %v", got, err)
	}
	busy := first
	busy.ObservedAt = first.ObservedAt.Add(10 * time.Second)
	busy.QueueDepth = 3
	if err = s.ReportActivity(ctx, agent, env.ID, busy); err != nil {
		t.Fatal(err)
	}
	if err = s.ReportActivity(ctx, agent, env.ID, first); !errors.Is(err, domain.ErrActivity) {
		t.Fatalf("out of order %v", err)
	}
	if got, err = s.GetEnvironment(ctx, p, env.ID); err != nil || got.IdleSince != nil {
		t.Fatal("late observation rewrote activity")
	}
	// Simulate an already measured window without waiting four hours. Use the
	// restricted app role for all real API operations before and after restart.
	conn, err := pgx.Connect(ctx, f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err = conn.Exec(ctx, `UPDATE heimdall.environments SET idle_since=clock_timestamp()-interval '4 hours 1 second' WHERE id=$1`, env.ID); err != nil {
		t.Fatal(err)
	}
	restarted, err := store.New(ctx, f.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	final := domain.Activity{Generation: env.Generation, ObservedAt: time.Now().UTC().Add(-time.Second)}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() { errs <- restarted.ReportActivity(ctx, agent, env.ID, final) })
	}
	wg.Wait()
	close(errs)
	accepted := 0
	for err := range errs {
		if err == nil {
			accepted++
		} else if !errors.Is(err, domain.ErrStaleGeneration) {
			t.Fatal(err)
		}
	}
	got, err = s.GetEnvironment(ctx, p, env.ID)
	if err != nil || accepted != 1 || got.Generation != env.Generation+1 || got.DesiredState != "Sleeping" || got.Phase != "Suspending" || got.IdleSince != nil || got.ActivityObservedAt != nil {
		t.Fatalf("sleep count %d, state %+v, err %v", accepted, got, err)
	}
	var count int
	if err = conn.QueryRow(ctx, `SELECT count(*) FROM heimdall.audit_log WHERE tenant_id=$1 AND action='environment.sleep' AND metadata->>'reason'='idle_timeout'`, p.TenantID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("missing automatic sleep audit: %d %v", count, err)
	}
}
