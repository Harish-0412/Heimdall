//go:build integration

package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
)

func agentFor(f *storetest.Fixture) domain.Principal {
	return domain.Principal{TenantID: f.Principal.TenantID, Role: "agent", ClusterID: f.Cluster.ID, ActorID: "agent"}
}

func runtimePhase(t *testing.T, f *storetest.Fixture, e domain.Environment, phase string) domain.Environment {
	t.Helper()
	after, err := f.Store.ReportStatus(t.Context(), agentFor(f), e.ID, domain.StatusUpdate{
		Generation: e.Generation, Version: e.Version, Phase: phase, Status: json.RawMessage(`{}`), EventID: fmt.Sprintf("%s-%d-%d", phase, e.Generation, e.Version),
	})
	if err != nil {
		t.Fatalf("%s -> %s: %v", e.Phase, phase, err)
	}
	return after
}

func TestPowerFencesDuplicateStaleAndExpiredRequests(t *testing.T) {
	f := storetest.New(t)
	s, p, ctx := f.Store, f.Principal, t.Context()
	e := withDeadline(t, f, 43, time.Now().UTC().Add(6*time.Hour))
	act := func(e domain.Environment, kind, key string) domain.Environment {
		t.Helper()
		after, err := s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: kind}, key)
		if err != nil {
			t.Fatalf("action %s: %v", kind, err)
		}
		return after
	}
	deny := func(e domain.Environment, kind string) {
		t.Helper()
		if _, err := s.ActEnvironment(ctx, p, e.ID, e.Version, domain.Action{Kind: kind}, ""); !errors.Is(err, domain.ErrInvalidTransition) {
			t.Fatalf("unexpected %s in %s: %v", kind, e.Phase, err)
		}
	}
	deny(e, "sleep")
	e = runtimePhase(t, f, runtimePhase(t, f, e, "Provisioning"), "Ready")
	deny(e, "wake")
	viewer := p
	viewer.Role = "viewer"
	if _, err := s.ActEnvironment(ctx, viewer, e.ID, e.Version, domain.Action{Kind: "sleep"}, ""); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal(err)
	}
	sleep := act(e, "sleep", "power-request")
	dup := act(e, "sleep", "power-request")
	if dup.Generation != sleep.Generation || sleep.Generation != e.Generation+1 || sleep.DesiredState != "Sleeping" || sleep.Phase != "Suspending" || sleep.ResetSpec().DeploymentGeneration != e.Generation {
		t.Fatalf("incorrect sleep request %+v", sleep)
	}
	deny(sleep, "wake")
	if _, err := s.ReportStatus(ctx, agentFor(f), sleep.ID, domain.StatusUpdate{Generation: e.Generation, Version: sleep.Version, Phase: "Ready", Status: json.RawMessage(`{}`), EventID: "old-ready"}); !errors.Is(err, domain.ErrStaleGeneration) {
		t.Fatalf("late status: %v", err)
	}
	if _, err := s.ReportStatus(ctx, agentFor(f), sleep.ID, domain.StatusUpdate{Generation: sleep.Generation, Version: sleep.Version, Phase: "Ready", Status: json.RawMessage(`{}`), EventID: "wrong-ready"}); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("wrong status: %v", err)
	}
	sleep = runtimePhase(t, f, sleep, "Sleeping")
	deny(sleep, "reset")
	deny(sleep, "retry")
	extended := sleep.ExpiresAt.Add(time.Hour)
	sleep, err := s.ActEnvironment(ctx, p, e.ID, sleep.Version, domain.Action{Kind: "extend", ExpiresAt: &extended}, "")
	if err != nil || !sleep.ExpiresAt.Equal(extended) || sleep.ResetSpec().DeploymentGeneration != e.Generation {
		t.Fatalf("lost sleep baseline %v", err)
	}
	wake := act(sleep, "wake", "")
	if !wake.ResetSpec().Resume || wake.ResetSpec().DeploymentGeneration != e.Generation || wake.Phase != "Waking" || wake.DesiredState != "Running" || wake.ResetNonce != e.ResetNonce {
		t.Fatalf("incorrect wake request %+v", wake)
	}
	deny(wake, "retry")
	deny(wake, "wake")
	failed := runtimePhase(t, f, wake, "Failed")
	deny(failed, "retry")
	deny(failed, "reset")
	wake = act(failed, "wake", "")
	if !wake.ResetSpec().Resume || wake.ResetSpec().DeploymentGeneration != e.Generation || wake.Generation != failed.Generation+1 || wake.Phase != "Waking" {
		t.Fatal("recovery must retry wake against the same deployment")
	}
	wake = runtimePhase(t, f, wake, "Ready")
	sleep = act(wake, "sleep", "")
	if sleep.ResetSpec().Resume || sleep.ResetSpec().DeploymentGeneration != e.Generation {
		t.Fatal("power operation changed physical generation")
	}
	sleep = runtimePhase(t, f, sleep, "Sleeping")
	result, err := s.ReconcileLifecycle(ctx, lifecyclePrincipal(p.TenantID), extended, 5)
	if err != nil || result.Expired != 1 {
		t.Fatalf("expiry while sleeping %+v %v", result, err)
	}
	deleted, err := s.GetEnvironment(ctx, p, e.ID)
	if err != nil || deleted.DesiredState != "Destroyed" {
		t.Fatalf("expiry: %v %v", deleted, err)
	}
	deny(deleted, "wake")
}
