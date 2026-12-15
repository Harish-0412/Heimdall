//go:build integration

package store_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
)

func TestReopenAfterCleanupDoesNotProjectOldDeletion(t *testing.T) {
	f := storetest.New(t)
	ctx, s, p := t.Context(), f.Store, f.Principal
	agent := domain.Principal{TenantID: p.TenantID, Role: "agent", ClusterID: f.Cluster.ID, ActorID: "agent"}
	obs := domain.PullRequestObservation{RepositoryID: f.Repository.ID, Number: 7, HeadSHA: strings.Repeat("a", 40), State: "open", Owner: "user", ConfigDigest: strings.Repeat("b", 64)}
	observe := func(state string) domain.Environment {
		t.Helper()
		obs.State = state
		e, err := s.ObservePullRequest(ctx, p, obs)
		if err != nil {
			t.Fatal(err)
		}
		obs.ExpectedVersion++
		return e
	}
	e := observe("open")
	build := domain.BuildInput{RepositoryID: f.Repository.ID, Number: 7, HeadSHA: obs.HeadSHA, Bundle: "ghcr.io/alpha/bundle@sha256:" + strings.Repeat("f", 64), ConfigDigest: obs.ConfigDigest, RunID: "108", RunAttempt: 1, WorkflowRef: f.Repository.TrustedWorkflowRef, Spec: json.RawMessage(`{"tenant":"alpha","config":{"inline":"approved"}}`), ExpiresAt: time.Now().Add(-time.Minute)}
	if _, err := s.CommitBuild(ctx, p, build); err != nil {
		t.Fatal(err)
	}
	closed := observe("closed")
	if closed.Phase != "Destroying" {
		t.Fatal("agent cleanup was skipped")
	}
	if _, err := s.ReportStatus(ctx, agent, e.ID, domain.StatusUpdate{Generation: closed.Generation, Version: closed.Version, Phase: "Destroyed", Status: json.RawMessage("{}"), EventID: "gone"}); err != nil {
		t.Fatal(err)
	}
	obs.HeadSHA = strings.Repeat("c", 40)
	reopened := observe("open")
	assertUnprojected := func() {
		t.Helper()
		snap, err := s.Snapshot(ctx, agent)
		if err != nil || len(snap.Environments) != 0 {
			t.Fatalf("unexpected desired state %+v, %v", snap, err)
		}
	}
	if reopened.ID != e.ID || reopened.Generation != closed.Generation+1 || reopened.BuildState != "pending" || !reopened.ExpiresAt.After(time.Now()) {
		t.Fatalf("reopen %+v", reopened)
	}
	assertUnprojected()
	if _, err := s.CommitBuild(ctx, p, build); !errors.Is(err, domain.ErrStaleGeneration) {
		t.Fatalf("old build accepted: %v", err)
	}
	closed = observe("closed")
	if closed.Phase != "Destroyed" || closed.DesiredState != "Destroyed" || string(closed.Spec) != "{}" {
		t.Fatalf("unbuilt close %+v", closed)
	}
	assertUnprojected()
}
