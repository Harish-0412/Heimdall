package previewgateway

import (
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/api/v1alpha1"
	"github.com/heimdall-dev/heimdall/internal/githubapp"
	"github.com/heimdall-dev/heimdall/internal/source"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestTargetsOnlyResolveCurrentAPIManagedPreview(t *testing.T) {
	const agentNamespace = "heimdall-system"
	ref := githubapp.RepoRef{FullName: "team/app", InstallationID: 15, RepositoryID: 71}
	ready := func() *v1alpha1.PreviewEnvironment {
		return &v1alpha1.PreviewEnvironment{
			ObjectMeta: metav1.ObjectMeta{Name: "pr41", Namespace: agentNamespace, UID: "test-uid", Generation: 4,
				Labels: map[string]string{source.LabelSource: "api"}},
			Spec: v1alpha1.PreviewEnvironmentSpec{Repository: "Team/App", Generation: 3, DesiredState: v1alpha1.DesiredRunning,
				ExpiresAt: metav1.NewTime(time.Now().Add(time.Hour))},
			Status: v1alpha1.PreviewEnvironmentStatus{Phase: v1alpha1.PhaseReady, ObservedGeneration: 4,
				DeployedGeneration: 3, URLs: []v1alpha1.URL{{Service: "web", URL: "https://" + aliceHost}}},
		}
	}
	for _, tc := range []struct {
		name          string
		change        func(*v1alpha1.PreviewEnvironment)
		allowed, fail bool
	}{
		{"ready", func(*v1alpha1.PreviewEnvironment) {}, true, false},
		{"expired", func(p *v1alpha1.PreviewEnvironment) { p.Spec.ExpiresAt = metav1.Now() }, false, false},
		{"wrong namespace", func(p *v1alpha1.PreviewEnvironment) { p.Namespace = "elsewhere" }, false, false},
		{"manual CR", func(p *v1alpha1.PreviewEnvironment) { p.Labels = nil }, false, false},
		{"sleep intent", func(p *v1alpha1.PreviewEnvironment) { p.Spec.DesiredState = v1alpha1.DesiredSleeping }, false, false},
		{"waking", func(p *v1alpha1.PreviewEnvironment) { p.Status.Phase = v1alpha1.PhaseWaking }, false, false},
		{"unobserved", func(p *v1alpha1.PreviewEnvironment) { p.Generation++ }, false, false},
		{"new deployment", func(p *v1alpha1.PreviewEnvironment) { p.Spec.Generation++ }, false, false},
		{"unlisted repo", func(p *v1alpha1.PreviewEnvironment) { p.Spec.Repository = "team/unknown" }, false, true},
		{"invalid URL", func(p *v1alpha1.PreviewEnvironment) { p.Status.URLs[0].URL = "https://user@" + aliceHost }, false, false},
		{"ambiguous", func(p *v1alpha1.PreviewEnvironment) { p.Status.URLs = append(p.Status.URLs, p.Status.URLs[0]) }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ready()
			tc.change(p)
			scheme := runtime.NewScheme()
			if err := v1alpha1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p).Build()
			resolver, err := NewTargets(reader, agentNamespace, []githubapp.RepoRef{ref})
			if err != nil {
				t.Fatal(err)
			}
			target, err := resolver.Resolve(t.Context(), aliceHost)
			if (err != nil) != tc.fail || (target.ID != "") != tc.allowed {
				t.Fatalf("unexpected target %+v with %v", target, err)
			}
			if tc.allowed && target.Repository != ref {
				t.Fatal("wrong repository")
			}
		})
	}
}
