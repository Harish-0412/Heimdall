package render

import (
	"testing"

	"github.com/heimdall-dev/heimdall/internal/config"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
)

func TestUsageMatchesRenderedRequestsAndRetainedVolumes(t *testing.T) {
	for _, pct := range []int{50, 75} {
		policy := config.DefaultPolicy()
		policy.MinMemoryRequestPercent = pct
		cfg := loadFile(t, shopflowConfig, policy)
		worker := cfg.Workers["notifications"]
		worker.Replicas = 3
		cfg.Workers["notifications"] = worker
		ctx := testContext(t, cfg)
		ctx.Policy = policy
		plan := mustRender(t, cfg, ctx)
		for _, asleep := range []bool{false, true} {
			var expected config.Allocation
			for _, obj := range plan.Objects() {
				var template corev1.PodTemplateSpec
				replicas := 1
				switch workload := obj.(type) {
				case *appsv1.Deployment:
					component := workload.Labels["app.kubernetes.io/component"]
					if asleep && (component == componentWorker || component == componentService) {
						continue
					}
					template = workload.Spec.Template
					if workload.Spec.Replicas != nil {
						replicas = int(*workload.Spec.Replicas)
					}
				case *appsv1.StatefulSet:
					template = workload.Spec.Template
					if workload.Spec.Replicas != nil {
						replicas = int(*workload.Spec.Replicas)
					}
					for _, claim := range workload.Spec.VolumeClaimTemplates {
						expected.StorageMi += int(claim.Spec.Resources.Requests.Storage().Value()>>20) * replicas
					}
				default:
					continue
				}
				for _, c := range template.Spec.Containers {
					expected.CPUMilli += int(c.Resources.Requests.Cpu().MilliValue()) * replicas
					expected.MemoryMi += int(c.Resources.Requests.Memory().Value()>>20) * replicas
				}
			}
			if got := cfg.RequestedAllocation(policy, asleep); got != expected || got.StorageMi != 2048 {
				t.Fatalf("memory %d sleeping %t: got %+v, rendered %+v", pct, asleep, got, expected)
			}
		}
	}
}
