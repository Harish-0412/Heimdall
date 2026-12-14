package controller

import (
	"strings"
	"testing"
	"time"

	v1 "github.com/heimdall-dev/heimdall/internal/api/v1alpha1"
	"github.com/heimdall-dev/heimdall/internal/bundle"
	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/engine"
	"github.com/heimdall-dev/heimdall/internal/render"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestResetProgressAfterMissedStartPatch(t *testing.T) {
	previous := v1.PreviewEnvironmentStatus{
		Phase: v1.PhaseFailed, DeployedGeneration: 4, CompletedResetNonce: 1,
		Operation: &v1.OperationStatus{Type: v1.OperationReset, Generation: 5, ResetNonce: 2, Attempts: 3, Result: v1.ResultFailed},
		LastError: &v1.ErrorStatus{Generation: 5, Code: "engine.job_failed"},
		Diagnoses: []v1.DiagnosisStatus{{Code: "SMOKE_FAILED"}},
		Steps:     []v1.StepStatus{{Name: "scenario/verify", State: "failed"}},
	}
	pe := &v1.PreviewEnvironment{Spec: v1.PreviewEnvironmentSpec{Generation: 6, DeploymentGeneration: 4, ResetNonce: 3}, Status: previous}
	now := time.Now()
	key := opKey{Type: v1.OperationReset, Generation: 6, Nonce: 3}
	op := &operation{key: key, started: now, running: true, steps: []engine.Event{{Stage: "preflight", State: "running", At: now}}}
	r := &Reconciler{}
	r.progress(pe, op)
	s := pe.Status
	if s.Phase != v1.PhaseResetting || s.LastError != nil || len(s.Diagnoses) != 0 || s.Operation.Generation != 6 || s.Operation.ResetNonce != 3 || s.Operation.Attempts != 0 || len(s.Steps) != 1 || s.Steps[0].Name != "preflight" {
		t.Fatalf("progress attributed to previous attempt %+v", s)
	}
	// A retry of the same request still needs its backoff counter.
	trackAttempt(&previous, opKey{Type: v1.OperationReset, Generation: 5, Nonce: 2}, now)
	if previous.Operation.Attempts != 3 || previous.Operation.Result != v1.ResultQueued || previous.LastError != nil || len(previous.Steps) != 0 {
		t.Fatal("retry should clear obsolete evidence and preserve its attempt counter")
	}
}

func TestResetFailureWithoutProgressHidesPriorURLs(t *testing.T) {
	// The reset can finish while the initial status write loses its resource
	// version race. The only update reviewers see is then the failed result.
	pe := &v1.PreviewEnvironment{
		Spec: v1.PreviewEnvironmentSpec{Generation: 6, DeploymentGeneration: 4, ResetNonce: 3},
		Status: v1.PreviewEnvironmentStatus{
			Phase: v1.PhaseReady, DeployedGeneration: 5, CompletedResetNonce: 2,
			URLs:      []v1.URL{{Service: "web", URL: "https://stale.example.com"}},
			Operation: &v1.OperationStatus{Type: v1.OperationReset, Generation: 5, ResetNonce: 2, Result: v1.ResultSucceeded},
		},
	}
	now := time.Now()
	op := &operation{
		key: opKey{Type: v1.OperationReset, Generation: 6, Nonce: 3}, started: now, finished: now.Add(time.Second),
		steps: []engine.Event{{Stage: "scenario/verify", State: "failed", Code: "engine.job_failed"}},
		err:   &engine.Error{Code: "engine.job_failed", Message: "QA verification failed"},
	}
	r := &Reconciler{}
	r.consume(t.Context(), pe, op, op.finished)
	s := pe.Status
	if s.Phase != v1.PhaseFailed || len(s.URLs) != 0 || s.CompletedResetNonce != 2 || s.Operation.Generation != 6 || s.Operation.ResetNonce != 3 ||
		s.LastError == nil || s.LastError.Step != "scenario/verify" || s.LastError.Code != "engine.job_failed" {
		t.Fatalf("failed reset must withdraw stale URLs and retain the last completed nonce: %+v", s)
	}
}

func TestConnectedResetSkipsApplyAndProjectsCorrectGeneration(t *testing.T) {
	doc := "version: 1\nservices:\n  app:\n    image: ghcr.io/acme/app@sha256:" + strings.Repeat("a", 64) + "\n    port: 8080\nscenarios:\n  - {name: checkout, service: app, verify: verify, steps: [Open], expected: Ready}\n"
	pe := &v1.PreviewEnvironment{Spec: v1.PreviewEnvironmentSpec{Tenant: "acme", Repository: "acme/demo", PullRequest: 7, Commit: strings.Repeat("a", 40), Generation: 3, EnvironmentID: "preview", Owner: "octocat", URLSuffix: "abcd", ExpiresAt: metav1.NewTime(time.Now().Add(time.Hour)), Config: v1.ConfigSource{Inline: doc, SHA256: bundle.ConfigDigest([]byte(doc))}}}
	b := SpecBuilder{Policy: config.DefaultPolicy(), Platform: render.Platform{BaseDomain: "preview.example.com"}}
	base, _, err := b.Build(t.Context(), pe)
	if err != nil {
		t.Fatal(err)
	}
	baseDigest, err := base.Digest()
	if err != nil {
		t.Fatal(err)
	}
	pe.Spec.DeploymentGeneration, pe.Spec.Generation, pe.Spec.ResetNonce, pe.Spec.Scenario = 3, 5, 2, "checkout"
	pe.Spec.ExpiresAt = metav1.NewTime(time.Now().Add(2 * time.Hour))
	desired, _, err := b.Build(t.Context(), pe)
	if err != nil {
		t.Fatal(err)
	}
	targetDigest, err := desired.Digest()
	if err != nil || baseDigest != targetDigest || desired.Scenario != "checkout" || desired.Context.Generation != 3 {
		t.Fatalf("reset identity changed %s %s %v", baseDigest, targetDigest, err)
	}
	r := &Reconciler{}
	key, ok := r.desired(pe)
	if !ok || key.Type != v1.OperationReset || key.Nonce != 2 || key.Generation != 5 {
		t.Fatalf("restart wanted %+v", key)
	}
	pe.Status = v1.PreviewEnvironmentStatus{Phase: v1.PhaseReady, DeployedGeneration: 4, CompletedResetNonce: 1, URLs: []v1.URL{{Service: "app", URL: "https://old.example.com"}}}
	if want, ok := r.desired(pe); !ok || want != key {
		t.Fatalf("wanted full deployment instead of reset %+v", want)
	}
	now := time.Now()
	op := &operation{started: now, finished: now.Add(time.Second), key: key, steps: []engine.Event{{Stage: "scenario/verify", State: "succeeded"}}, result: &engine.Result{Namespace: "owned", Generation: 3, URLs: []render.URL{{Service: "app", URL: "https://app.example.com"}}}}
	info := desired.Config.Scenarios[0].Info()
	completed := now.Add(-time.Minute)
	op.result.Reset = &engine.ResetReport{Nonce: 2, StartedAt: now.Add(-2 * time.Minute), CompletedAt: &completed, DeploymentDigest: baseDigest, Scenario: &info}
	r.progress(pe, op)
	if pe.Status.Phase != v1.PhaseResetting || len(pe.Status.URLs) != 0 {
		t.Fatalf("stale ready projection %+v", pe.Status)
	}
	r.consume(t.Context(), pe, op, now.Add(time.Second))
	st := pe.Status
	if st.DeployedGeneration != 5 || st.CompletedResetNonce != 2 || st.Phase != v1.PhaseReady || st.Operation.Type != v1.OperationReset || len(st.URLs) != 1 || st.URLs[0].URL != "https://app.example.com" || len(st.Steps) != 1 || st.Steps[0].Name != "scenario/verify" {
		t.Fatalf("bad receipt %+v", st)
	}
	if st.LastReset == nil || st.LastReset.DeploymentDigest != baseDigest || st.LastReset.ScenarioDigest != info.Digest || st.LastReset.Generation != 5 || st.LastReset.DeploymentGeneration != 3 {
		t.Fatalf("missing receipt %+v", st.LastReset)
	}
	if !st.LastReset.CompletedAt.Time.Equal(completed) {
		t.Fatal("agent restart moved the original completion time")
	}
	repair := &operation{started: now, finished: now.Add(time.Second), key: opKey{Type: v1.OperationApply, Generation: 5}, result: &engine.Result{Generation: 3}}
	r.consume(t.Context(), pe, repair, now.Add(time.Second))
	if pe.Status.LastReset == nil || len(pe.Status.LastReset.Steps) != 1 || pe.Status.LastReset.Steps[0].Name != "scenario/verify" {
		t.Fatal("health repair discarded reset evidence")
	}
	if want, ok := r.desired(pe); ok {
		t.Fatalf("duplicate operation %+v", want)
	}
	pe.Spec.Generation, pe.Spec.DeploymentGeneration, pe.Spec.Scenario = 6, 6, ""
	pe.Status.CompletedResetNonce = 1
	if want, ok := r.desired(pe); !ok || want.Type != v1.OperationApply {
		t.Fatalf("new deployment skipped %+v", want)
	}
	pe.Status.DeployedGeneration = 6
	if want, ok := r.desired(pe); ok {
		t.Fatalf("superseded reset replay %+v", want)
	}
	pe.Spec.DeploymentGeneration = 0
	if want, ok := r.desired(pe); !ok || want.Type != v1.OperationReset {
		t.Fatalf("direct cluster reset skipped %+v", want)
	}
	for _, change := range []func(*v1.PreviewEnvironmentSpec){
		func(s *v1.PreviewEnvironmentSpec) { s.Scenario = "unknown" },
		func(s *v1.PreviewEnvironmentSpec) { s.Scenario = "checkout"; s.ResetNonce = 0 },
		func(s *v1.PreviewEnvironmentSpec) { s.DeploymentGeneration = s.Generation + 1 },
		func(s *v1.PreviewEnvironmentSpec) { s.DeploymentGeneration = 3; s.ResetNonce = 0 },
		func(s *v1.PreviewEnvironmentSpec) { s.Scenario = "checkout"; s.DeploymentGeneration = s.Generation },
	} {
		invalid := pe.DeepCopy()
		change(&invalid.Spec)
		if _, _, err = b.Build(t.Context(), invalid); err == nil {
			t.Fatalf("invalid recipe accepted %+v", invalid.Spec)
		}
	}
}
