//go:build integration

package store_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/store/storetest"
)

func TestResetRunsAcrossFailuresAndDeployments(t *testing.T) {
	f := storetest.New(t)
	ctx, s, p := t.Context(), f.Store, f.Principal
	viewer := p
	viewer.Role = "viewer"
	agent := domain.Principal{TenantID: p.TenantID, ActorID: "agent", Role: "agent", ClusterID: f.Cluster.ID}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	doc, err := os.ReadFile("../../examples/shopflow/heimdall.yaml")
	must(err)
	encode := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		must(err)
		return b
	}
	spec := func(commit, text string) json.RawMessage {
		images := map[string]string{}
		for _, name := range []string{"web", "api", "notifications"} {
			images[name] = "ghcr.io/acme/" + name + "@sha256:" + strings.Repeat("b", 64)
		}
		return encode(map[string]any{"commit": commit, "images": images, "config": map[string]string{"inline": text, "sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(text)))}})
	}
	sha := strings.Repeat("a", 40)
	e, err := s.CreateEnvironment(ctx, p, domain.CreateEnvironment{RepositoryID: f.Repository.ID, ClusterID: f.Cluster.ID, PullRequest: 78, Owner: "owner", Commit: sha, Spec: spec(sha, string(doc))}, "")
	must(err)
	seq := 0
	report := func(phase string, status any) {
		t.Helper()
		seq++
		e, err = s.ReportStatus(ctx, agent, e.ID, domain.StatusUpdate{Generation: e.Generation, Version: e.Version, EventID: fmt.Sprintf("qa-%d", seq), Phase: phase, Status: encode(status)})
		must(err)
	}
	ready := func() {
		t.Helper()
		report("Provisioning", map[string]any{})
		report("Ready", map[string]any{})
	}
	act := func(a domain.Action) {
		t.Helper()
		e, err = s.ActEnvironment(ctx, p, e.ID, e.Version, a, "")
		must(err)
	}
	read := func(g int64) domain.ResetHistory {
		t.Helper()
		h, err := s.ResetRuns(ctx, viewer, e.ID, g)
		must(err)
		if h.Version != e.Version || h.Generation != e.Generation {
			t.Fatalf("stale plan %+v", h)
		}
		return h
	}
	ready()
	plan := read(0).Plan
	if plan == nil || len(plan.Scenarios) != 2 || len(plan.Inputs.Dependencies) != 3 || len(plan.Inputs.Images) != 3 || !plan.Inputs.PublicRoutes || plan.Inputs.SmokeTests != 2 || !plan.Inputs.BaselineCheck {
		t.Fatalf("incomplete ShopFlow coverage %+v", plan)
	}
	start := domain.Action{Kind: "reset", Scenario: "catalog-cache"}
	if _, err = s.ActEnvironment(ctx, viewer, e.ID, e.Version, start, ""); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("viewer executed reset", err)
	}
	if _, err = s.ActEnvironment(ctx, p, e.ID, e.Version-1, start, ""); !errors.Is(err, domain.ErrConflict) {
		t.Fatal("stale request accepted", err)
	}
	if _, err = s.ResetRuns(ctx, f.Other, e.ID, 0); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("cross-tenant run access", err)
	}
	if _, err = s.ResetRuns(ctx, agent, e.ID, 0); !errors.Is(err, domain.ErrForbidden) {
		t.Fatal("agent read history", err)
	}
	if _, err = s.ResetRuns(ctx, p, e.ID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("non-run generation resolved", err)
	}
	initialVersion := e.Version
	e, err = s.ActEnvironment(ctx, p, e.ID, e.Version, start, "reset-qa-78")
	must(err)
	duplicate, err := s.ActEnvironment(ctx, p, e.ID, initialVersion, start, "reset-qa-78")
	must(err)
	if e.Generation != 2 || e.ResetNonce != 1 || duplicate.Version != e.Version || e.ResetSpec().Scenario != start.Scenario || e.ResetSpec().DeploymentGeneration != 1 {
		t.Fatal("reset did not target original baseline exactly once")
	}
	nextExpiry := e.ExpiresAt.Add(time.Minute)
	act(domain.Action{Kind: "extend", ExpiresAt: &nextExpiry})
	if e.ResetSpec().DeploymentGeneration != 1 || e.ResetSpec().Scenario != start.Scenario || e.Generation != 2 || e.ResetNonce != 1 {
		t.Fatal("expiry edit changed current reset")
	}
	started := time.Now().UTC().Truncate(time.Second)
	report("Resetting", map[string]any{
		"operation": map[string]any{"type": "Reset", "generation": 2, "resetNonce": 1, "result": "Running", "startedAt": started},
	})
	if progress := read(2).Items[0]; progress.StartedAt == nil || !progress.StartedAt.Equal(started) || progress.CompletedAt != nil {
		t.Fatalf("invalid progress timing %+v", progress)
	}
	report("Failed", map[string]any{
		"operation": map[string]any{"type": "Reset", "generation": 2, "resetNonce": 1, "result": "Failed", "startedAt": started, "completedAt": started.Add(time.Second)},
		"lastError": map[string]string{"code": "engine.job_failed"},
		"steps":     []domain.RunStep{{Name: "baseline/check", State: "failed", Code: "engine.job_failed"}},
	})
	prior := read(2).Items[0]
	if prior.StartedAt == nil || prior.CompletedAt == nil || prior.CompletedAt.Sub(*prior.StartedAt) != time.Second {
		t.Fatalf("missing failed attempt timing %+v", prior)
	}
	if prior.Phase != "Failed" || prior.Code != "engine.job_failed" || len(prior.Steps) != 1 || prior.Request.Actor != p.ActorID || prior.Request.Scenario == nil || prior.Request.Scenario.Digest != plan.Select(start.Scenario).Digest {
		t.Fatalf("failure evidence missing %+v", prior)
	}
	start.ReplayOf = 2
	act(start)
	pending := read(3).Items[0]
	if pending.Phase != "Resetting" || pending.Request.ReplayOf != 2 || pending.Request.Nonce != 2 || pending.Request.Inputs.DeploymentGeneration != 1 {
		t.Fatalf("replay lost provenance %+v", pending)
	}
	// The agent was offline for the entire reset and a later health repair.
	// Only its latest Apply and the retained proof arrive after reconnection.
	steps := []domain.RunStep{}
	for _, name := range pending.Request.RequiredSteps() {
		steps = append(steps, domain.RunStep{Name: name, State: "succeeded"})
	}
	receipt := map[string]any{"generation": e.Generation, "deploymentGeneration": 1, "resetNonce": 2,
		"deploymentDigest": strings.Repeat("d", 64), "scenarioDigest": pending.Request.Scenario.Digest,
		"startedAt": time.Now().UTC().Add(-time.Minute), "completedAt": time.Now().UTC(), "steps": steps}
	report("Ready", map[string]any{"deployedGeneration": e.Generation, "completedResetNonce": 2, "lastReset": receipt,
		"operation": map[string]any{"type": "Apply", "generation": e.Generation, "result": "Succeeded"},
		"steps":     []domain.RunStep{{Name: "application/wave", State: "succeeded"}}})
	report("Ready", map[string]any{})
	successful := read(3).Items[0]
	if successful.Phase != "Ready" || successful.StartedAt == nil || successful.CompletedAt == nil || successful.DeploymentDigest != strings.Repeat("d", 64) || len(successful.Steps) != 12 || successful.Steps[11].Name != "routes/open" {
		t.Fatalf("repair overwrote proof %+v", successful)
	}
	act(start)
	act(domain.Action{Kind: "retry"})
	if e.ResetSpec().DeploymentGeneration != e.Generation || e.ResetSpec().Scenario != "" || read(4).Items[0].Phase != "Superseded" {
		t.Fatal("retry kept a pending scenario")
	}
	ready()
	// New build, unchanged recipe. Provenance must distinguish the commits.
	deploy := func(commit, text string) {
		t.Helper()
		e, err = s.DeployEnvironment(ctx, p, e.ID, e.Version, domain.DeployInput{Commit: commit, Spec: spec(commit, text)})
		must(err)
		ready()
	}
	changedSHA := strings.Repeat("c", 40)
	deploy(changedSHA, string(doc))
	act(start)
	newer := read(e.Generation).Items[0]
	if newer.Request.Inputs.Commit != changedSHA || newer.Request.Inputs.DeploymentGeneration != e.Generation-1 || newer.Request.Scenario.Digest != prior.Request.Scenario.Digest {
		t.Fatal("cross-commit replay recorded the wrong inputs")
	}
	deploy(strings.Repeat("d", 40), strings.Replace(string(doc), "node src/qa.js catalog", "node src/qa.js catalog-updated", 1))
	if _, err = s.ActEnvironment(ctx, p, e.ID, e.Version, start, ""); !errors.Is(err, domain.ErrInvalidScenario) {
		t.Fatal("replay allowed a changed recipe", err)
	}
	start.ReplayOf = 0
	act(start)
	current := read(0)
	if len(current.Items) != 5 || current.Items[0].Request.Scenario.Digest == prior.Request.Scenario.Digest || read(2).Items[0].Phase != "Failed" {
		t.Fatal("a new run changed the historical recipe")
	}
	if strings.Contains(string(encode(current)), "node src/qa.js") {
		t.Fatal("private commands leaked into run history")
	}

	// Two people can confirm different recipes against the same old screen.
	// Exactly one request and one new nonce may be accepted.
	fail := func() {
		t.Helper()
		report("Failed", map[string]any{"lastError": map[string]string{"code": "engine.job_failed"}})
	}
	fail()
	before := e
	type attempt struct {
		env domain.Environment
		err error
	}
	results := make(chan attempt, 2)
	for i, name := range []string{"order-validation", "catalog-cache"} {
		go func() {
			member := p
			member.Role, member.ActorID = "member", fmt.Sprintf("reviewer-%d", i)
			res, issue := s.ActEnvironment(ctx, member, before.ID, before.Version, domain.Action{Kind: "reset", Scenario: name}, "confirm-"+name)
			results <- attempt{res, issue}
		}()
	}
	wins, conflicts := 0, 0
	for range 2 {
		r := <-results
		switch {
		case r.err == nil:
			wins++
			e = r.env
		case errors.Is(r.err, domain.ErrConflict):
			conflicts++
		default:
			t.Errorf("unexpected result during concurrent reset %v", r.err)
		}
	}
	if wins != 1 || conflicts != 1 || e.ResetNonce != before.ResetNonce+1 || e.Generation != before.Generation+1 {
		t.Fatalf("concurrent reset created %d winners, %d conflicts", wins, conflicts)
	}
	winner := read(e.Generation).Items[0]
	if winner.Request.Scenario == nil || winner.Request.Scenario.Name != e.ResetSpec().Scenario || !strings.HasPrefix(winner.Request.Actor, "reviewer-") {
		t.Fatal("run evidence did not match the accepted request")
	}

	// Rolling the recent page forward must not expire an exact link. Also
	// exercise repeated reset after failure without advancing the baseline.
	for range 26 {
		fail()
		act(start)
	}
	recent := read(0)
	if len(recent.Items) != 25 || recent.Items[0].Generation != e.Generation || recent.Items[24].Generation != e.Generation-24 {
		t.Fatal("recent run page is unbounded or incorrectly ordered")
	}
	if linked := read(3).Items[0]; linked.Request.Nonce != 2 || linked.DeploymentDigest != successful.DeploymentDigest || linked.CompletedAt == nil || !linked.CompletedAt.Equal(*successful.CompletedAt) {
		t.Fatal("old link no longer identifies the recorded outcome")
	}
	if recent.Items[0].Request.Inputs.DeploymentGeneration != winner.Request.Inputs.DeploymentGeneration {
		t.Fatal("sequential resets changed the baseline")
	}
}
