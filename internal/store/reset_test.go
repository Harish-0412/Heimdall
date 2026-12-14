package store

import (
	"strings"
	"testing"
	"time"

	v1 "github.com/heimdall-dev/heimdall/internal/api/v1alpha1"
	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestResetReceiptBindsProofToRequest(t *testing.T) {
	req := domain.ResetRequest{Nonce: 3, Inputs: domain.ResetInputs{DeploymentGeneration: 4,
		Dependencies: []string{"postgres", "rabbitmq", "redis"}, BaselineCheck: true, SmokeTests: 2, PublicRoutes: true},
		Scenario: &config.ScenarioInfo{Name: "checkout", Digest: strings.Repeat("a", 64), HasSetup: true}}
	start := time.Now().UTC().Truncate(time.Second)
	st := v1.PreviewEnvironmentStatus{DeployedGeneration: 7, CompletedResetNonce: 3,
		Operation: &v1.OperationStatus{Type: v1.OperationReset, Generation: 7, ResetNonce: 3, Result: v1.ResultSucceeded, StartedAt: metav1.NewTime(start)},
		LastReset: &v1.ResetReceipt{Generation: 7, DeploymentGeneration: 4, ResetNonce: 3,
			DeploymentDigest: strings.Repeat("b", 64), ScenarioDigest: req.Scenario.Digest, StartedAt: metav1.NewTime(start), CompletedAt: metav1.NewTime(start.Add(time.Minute))}}
	for _, name := range req.RequiredSteps() {
		st.LastReset.Steps = append(st.LastReset.Steps, v1.StepStatus{Name: name, State: "succeeded"})
	}
	if !resetSucceeded(raw(st), 7, req) {
		t.Fatal("valid proof rejected")
	}
	for name, mutate := range map[string]func(*v1.PreviewEnvironmentStatus){
		"missing receipt":    func(s *v1.PreviewEnvironmentStatus) { s.LastReset = nil },
		"old deployment":     func(s *v1.PreviewEnvironmentStatus) { s.LastReset.DeploymentGeneration-- },
		"other generation":   func(s *v1.PreviewEnvironmentStatus) { s.LastReset.Generation-- },
		"other request":      func(s *v1.PreviewEnvironmentStatus) { s.LastReset.ResetNonce-- },
		"old operation":      func(s *v1.PreviewEnvironmentStatus) { s.Operation.Generation-- },
		"old nonce":          func(s *v1.PreviewEnvironmentStatus) { s.Operation.ResetNonce-- },
		"old observed nonce": func(s *v1.PreviewEnvironmentStatus) { s.CompletedResetNonce-- },
		"different recipe":   func(s *v1.PreviewEnvironmentStatus) { s.LastReset.ScenarioDigest = strings.Repeat("c", 64) },
		"invalid digest":     func(s *v1.PreviewEnvironmentStatus) { s.LastReset.DeploymentDigest = strings.Repeat("z", 64) },
		"reversed time": func(s *v1.PreviewEnvironmentStatus) {
			s.LastReset.CompletedAt = metav1.NewTime(start.Add(-time.Second))
		},
		"missing route":     func(s *v1.PreviewEnvironmentStatus) { s.LastReset.Steps = s.LastReset.Steps[:len(s.LastReset.Steps)-1] },
		"duplicate step":    func(s *v1.PreviewEnvironmentStatus) { s.LastReset.Steps[2] = s.LastReset.Steps[1] },
		"early publication": func(s *v1.PreviewEnvironmentStatus) { a := s.LastReset.Steps; a[10], a[11] = a[11], a[10] },
		"failed check":      func(s *v1.PreviewEnvironmentStatus) { s.LastReset.Steps[6].State = "failed" },
		"step error":        func(s *v1.PreviewEnvironmentStatus) { s.LastReset.Steps[6].Code = "engine.job_failed" },
		"failed repair": func(s *v1.PreviewEnvironmentStatus) {
			s.Operation.Type = v1.OperationApply
			s.Operation.Result = v1.ResultFailed
		},
	} {
		t.Run(name, func(t *testing.T) {
			bad := st.DeepCopy()
			mutate(bad)
			if resetSucceeded(raw(bad), 7, req) {
				t.Fatal("accepted invalid reset evidence")
			}
		})
	}
	st.Operation.Type = v1.OperationApply
	st.Operation.ResetNonce = 0
	st.Steps = []v1.StepStatus{{Name: "application/wave", State: "succeeded"}}
	if !resetSucceeded(raw(st), 7, req) {
		t.Fatal("a completed health repair must preserve prior reset evidence")
	}
	req.Scenario = nil
	if resetSucceeded(raw(st), 7, req) {
		t.Fatal("plain reset cannot reuse a scenario receipt")
	}
}
