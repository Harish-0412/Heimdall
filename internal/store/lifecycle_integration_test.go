//go:build integration

package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/lifecycle"
	"github.com/heimdall-dev/heimdall/internal/store"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
	"github.com/jackc/pgx/v5"
)

func lifecyclePrincipal(tenant string) domain.Principal {
	return domain.Principal{TenantID: tenant, Role: "system", Kind: "lifecycle", ActorID: "system:lifecycle"}
}

func withDeadline(t *testing.T, f *storetest.Fixture, number int64, due time.Time) domain.Environment {
	t.Helper()
	e, err := f.Store.CreateEnvironment(t.Context(), f.Principal, domain.CreateEnvironment{
		RepositoryID: f.Repository.ID, ClusterID: f.Cluster.ID, PullRequest: number, Commit: strings.Repeat("a", 40),
		Owner: "maintainer", ExpiresAt: due, Spec: json.RawMessage(`{"tenant":"alpha","config":{"inline":"metadata only"}}`),
	}, "")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestExpiryHonorsInFlightExtension(t *testing.T) {
	f := storetest.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	s, p := f.Store, f.Principal
	system := lifecyclePrincipal(p.TenantID)
	e := withDeadline(t, f, 1, time.Now().UTC().Add(2*time.Hour))
	newDeadline := e.ExpiresAt.Add(6 * time.Hour)
	// Block only the final revision bump, after the real extension has
	// updated the environment but before it can commit. Its old expiry
	// remains visible to a concurrent READ COMMITTED scanner.
	conn, err := pgx.Connect(ctx, f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SELECT desired_revision FROM heimdall.tenant_policy WHERE tenant_id=$1 FOR UPDATE`, p.TenantID); err != nil {
		t.Fatal(err)
	}
	extended := make(chan error, 1)
	go func() {
		_, err := s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: "extend", ExpiresAt: &newDeadline}, "extension")
		extended <- err
	}()
	for {
		var waiting bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity
			WHERE pg_backend_pid()=ANY(pg_blocking_pids(pid)))`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case err := <-extended:
			t.Fatalf("extension did not reach the intended lock: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	scanCtx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if result, err := s.ReconcileLifecycle(scanCtx, system, e.ExpiresAt, 4); err != nil || result.Count() != 0 {
		t.Fatalf("scanner blocked on or overwrote extension: %+v %v", result, err)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-extended; err != nil {
		t.Fatal(err)
	}
	if _, err = lifecycle.Sweep(ctx, s, e.ExpiresAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetEnvironment(ctx, p, e.ID)
	if err != nil || got.DesiredState != "Running" || got.Generation != e.Generation || !got.ExpiresAt.Equal(newDeadline) || got.Version != e.Version+1 {
		t.Fatalf("successful extension was lost: %+v %v", got, err)
	}
}

func TestExpiryBeforeFirstBuildAndOnReplacement(t *testing.T) {
	f := storetest.New(t)
	ctx, s, p := t.Context(), f.Store, f.Principal
	agent := domain.Principal{TenantID: p.TenantID, Role: "agent", ActorID: "agent", ClusterID: f.Cluster.ID}
	system := lifecyclePrincipal(p.TenantID)
	obs := domain.PullRequestObservation{RepositoryID: f.Repository.ID, Number: 54, HeadSHA: strings.Repeat("a", 40), State: "open", Owner: "developer", ConfigDigest: strings.Repeat("b", 64)}
	e, err := s.ObservePullRequest(ctx, p, obs)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := s.ReconcileLifecycle(ctx, system, e.ExpiresAt.Add(-time.Hour), 1); err != nil || r.Count() != 0 {
		t.Fatalf("unbuilt preview warned %+v %v", r, err)
	}
	if r, err := s.ReconcileLifecycle(ctx, system, e.ExpiresAt, 1); err != nil || r.Expired != 1 {
		t.Fatalf("unbuilt expiry %+v %v", r, err)
	}
	gone, err := s.GetEnvironment(ctx, p, e.ID)
	if err != nil || gone.Phase != "Destroyed" || string(gone.Spec) != "{}" {
		t.Fatalf("phantom generation %+v %v", gone, err)
	}
	build := domain.BuildInput{RepositoryID: f.Repository.ID, Number: obs.Number, HeadSHA: obs.HeadSHA, Bundle: "ghcr.io/alpha/bundle@sha256:" + strings.Repeat("f", 64), ConfigDigest: obs.ConfigDigest, RunID: "321", RunAttempt: 1, WorkflowRef: f.Repository.TrustedWorkflowRef, Spec: json.RawMessage(`{"tenant":"alpha","config":{"inline":"approved"}}`), ExpiresAt: time.Now().Add(time.Hour)}
	if _, err = s.CommitBuild(ctx, p, build); !errors.Is(err, domain.ErrStaleGeneration) {
		t.Fatalf("late build revived expired preview: %v", err)
	}
	obs.Number++
	build.Number = obs.Number
	if _, err = s.ObservePullRequest(ctx, p, obs); err != nil {
		t.Fatal(err)
	}
	deployed, err := s.CommitBuild(ctx, p, build)
	if err != nil {
		t.Fatal(err)
	}
	obs.HeadSHA, obs.ExpectedVersion = strings.Repeat("c", 40), 1
	pending, err := s.ObservePullRequest(ctx, p, obs)
	if err != nil {
		t.Fatal(err)
	}
	later := deployed.ExpiresAt.Add(time.Hour)
	if _, err = s.ActEnvironment(ctx, p, pending.ID, pending.Version, domain.Action{Kind: "extend", ExpiresAt: &later}, ""); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Snapshot(ctx, agent)
	if err != nil || len(snap.Environments) != 1 || string(snap.Environments[0].Spec) != string(deployed.Spec) {
		t.Fatalf("extension published unapproved input %+v %v", snap, err)
	}
	if r, err := s.ReconcileLifecycle(ctx, system, later, 1); err != nil || r.Expired != 1 {
		t.Fatalf("pending replacement expiry %+v %v", r, err)
	}
	snap, err = s.Snapshot(ctx, agent)
	if err != nil || len(snap.Environments) != 1 || snap.Environments[0].DesiredState != "Destroyed" || !strings.Contains(string(snap.Environments[0].Spec), "approved") {
		t.Fatalf("lost previously approved cleanup projection %+v %v", snap, err)
	}
}

func TestDurableExpiryAcrossWorkerAndAgentOutage(t *testing.T) {
	f := storetest.New(t)
	ctx := t.Context()
	s, p := f.Store, f.Principal
	system := lifecyclePrincipal(p.TenantID)
	agent := domain.Principal{TenantID: p.TenantID, Role: "agent", ActorID: "cluster", ClusterID: f.Cluster.ID}
	e := withDeadline(t, f, 11, time.Now().UTC().Add(8*time.Hour))
	other := withDeadline(t, f, 12, e.ExpiresAt.Add(24*time.Hour))
	if _, err := s.ReconcileLifecycle(ctx, p, e.ExpiresAt, 1); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("interactive principal scheduled expiry: %v", err)
	}
	if result, err := s.ReconcileLifecycle(ctx, lifecyclePrincipal(f.Other.TenantID), e.ExpiresAt, 1); err != nil || result.Count() != 0 {
		t.Fatalf("cross tenant sweep %+v %v", result, err)
	}
	sweep := func(at time.Time, want lifecycle.Result) {
		t.Helper()
		result, err := s.ReconcileLifecycle(ctx, system, at, 4)
		if err != nil || result != want {
			t.Fatalf("at %v got %+v %v, want %+v", at, result, err, want)
		}
	}
	warn := e.ExpiresAt.Add(-lifecycle.WarningLead)
	sweep(warn.Add(-time.Second), lifecycle.Result{})
	sweep(warn, lifecycle.Result{Warned: 1})
	sweep(warn, lifecycle.Result{})
	newDeadline := e.ExpiresAt.Add(6 * time.Hour)
	updated, err := s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: "extend", ExpiresAt: &newDeadline}, "")
	if err != nil {
		t.Fatalf("warning conflicted with extension: %v", err)
	}
	sweep(e.ExpiresAt, lifecycle.Result{})
	sweep(newDeadline.Add(-time.Hour), lifecycle.Result{Warned: 1})
	before, err := s.DesiredRevision(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	// No timers or leased work survive an outage. Multiple fresh connections
	// discover the same overdue row, while the agent is completely offline.
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range cap(errs) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			worker, err := store.New(ctx, f.AppDSN)
			if err == nil {
				defer worker.Close()
				_, err = lifecycle.Sweep(ctx, worker, newDeadline.Add(30*time.Minute))
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	sweep(newDeadline.Add(time.Hour), lifecycle.Result{})
	restarted, err := store.New(ctx, f.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	snap, err := restarted.Snapshot(ctx, agent)
	if err != nil || snap.Revision != before+1 || len(snap.Environments) != 2 {
		t.Fatalf("offline intent missing %+v %v", snap, err)
	}
	var deleting domain.Environment
	for _, row := range snap.Environments {
		if row.ID == e.ID {
			deleting = row
		}
	}
	if deleting.Phase != "Destroying" || deleting.DesiredState != "Destroyed" || deleting.Generation != e.Generation+1 || deleting.Version != updated.Version+1 {
		t.Fatalf("expected exactly one deletion intent: %+v", deleting)
	}
	var spec struct {
		Generation   int64
		DesiredState string
	}
	if json.Unmarshal(deleting.Spec, &spec) != nil || spec.Generation != deleting.Generation || spec.DesiredState != "Destroyed" {
		t.Fatal("agent projection not fenced")
	}
	stale := domain.StatusUpdate{EventID: "old", Generation: e.Generation, Version: e.Version, Phase: "Ready", Status: json.RawMessage("{}")}
	if _, err = restarted.ReportStatus(ctx, agent, e.ID, stale); !errors.Is(err, domain.ErrStaleGeneration) {
		t.Fatalf("old generation accepted: %v", err)
	}
	if _, err = restarted.ActEnvironment(ctx, p, e.ID, updated.Version, domain.Action{Kind: "extend", ExpiresAt: &newDeadline}, ""); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("extension reported success after deletion committed: %v", err)
	}
	_, err = restarted.ReportStatus(ctx, agent, e.ID, domain.StatusUpdate{EventID: "reconnected", Generation: deleting.Generation, Version: deleting.Version, Phase: "Destroyed", Status: json.RawMessage("{}")})
	if err != nil {
		t.Fatal(err)
	}
	snap, err = restarted.Snapshot(ctx, agent)
	if err != nil || len(snap.Environments) != 1 || snap.Environments[0].ID != other.ID {
		t.Fatalf("wrong snapshot after recovery: %+v %v", snap, err)
	}
	admin, err := pgx.Connect(ctx, f.AdminDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	var deletes, warnings, audits, deployments, outbox int
	err = admin.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM heimdall.events WHERE environment_id=$1 AND kind='environment.delete' AND payload->>'reason'='ttl_expired'),
		(SELECT count(*) FROM heimdall.events WHERE environment_id=$1 AND kind='environment.expiring'),
		(SELECT count(*) FROM heimdall.audit_log WHERE resource=$1 AND actor_id='system:lifecycle' AND action='environment.delete' AND metadata->>'reason'='ttl_expired'),
		(SELECT count(*) FROM heimdall.deployments WHERE environment_id=$1 AND generation=$2),
		(SELECT count(*) FROM heimdall.outbox WHERE environment_id=$1 AND generation=$2 AND kind='github.preview')`, e.ID, deleting.Generation).Scan(&deletes, &warnings, &audits, &deployments, &outbox)
	if err != nil || deletes != 1 || warnings != 2 || audits != 1 || deployments != 1 || outbox != 2 {
		t.Fatalf("history deletes=%d warnings=%d audit=%d deployments=%d notifications=%d err=%v", deletes, warnings, audits, deployments, outbox, err)
	}
}
