package render

import (
	"slices"
	"strings"
	"testing"

	"github.com/heimdall-dev/heimdall/internal/config"
	batchv1 "k8s.io/api/batch/v1"
)

func TestScenarioJobsHaveBoundedAccess(t *testing.T) {
	cfg := loadFile(t, shopflowConfig, config.DefaultPolicy())
	ctx := testContext(t, cfg)
	jobs, err := ResetQAJobs(cfg, ctx, 14, "catalog-cache")
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs.Check) != 1 || len(jobs.Prepare) != 1 || len(jobs.Verify) != 1 {
		t.Fatalf("unexpected plan: %+v", jobs)
	}
	seen := map[string]bool{}
	for i, obj := range []Object{jobs.Check[0], jobs.Prepare[0], jobs.Verify[0]} {
		job := obj.(*batchv1.Job)
		pod := job.Spec.Template.Spec
		if violations := checkPod(job, pod, credentialValues(ctx), ctx); len(violations) != 0 {
			t.Fatal(violations)
		}
		if seen[job.Name] || job.Labels[LabelResetNonce] != "14" || job.Spec.Template.Labels[LabelResetNonce] != "14" || job.Labels[LabelGeneration] != "3" {
			t.Fatal("missing job isolation")
		}
		seen[job.Name] = true
		if *job.Spec.ActiveDeadlineSeconds != []int64{60, 120, 120}[i] || *job.Spec.BackoffLimit != 0 {
			t.Error("unbounded scenario or automatic setup retry")
		}
		c := pod.Containers[0]
		cmd := []string{"node src/qa.js baseline", "node src/qa.js warm", "node src/qa.js catalog"}[i]
		if !slices.Equal(c.Command, []string{"sh", "-c", cmd}) || c.Image != ctx.Images["api"] {
			t.Fatalf("unexpected execution %+v", c)
		}
		keys := map[string]bool{}
		for _, e := range c.Env {
			if e.Name == "NODE_ENV" || e.Name == "LOG_LEVEL" {
				t.Fatal("QA inherited user environment")
			}
			if e.ValueFrom == nil {
				continue
			}
			ref := e.ValueFrom.SecretKeyRef
			if ref == nil || ref.Name != CredentialsSecret || !slices.Contains([]string{keyDatabaseURL, keyRedisURL, keyAMQPURL}, ref.Key) {
				t.Fatalf("unexpected credential %s", e.Name)
			}
			keys[ref.Key] = true
		}
		if len(keys) != 3 {
			t.Fatal("missing dependency URL")
		}
	}
	plain, err := ResetQAJobs(cfg, ctx, 15, "")
	if err != nil || len(plain.Check) != 1 || len(plain.Prepare) != 0 || len(plain.Verify) != 0 {
		t.Errorf("plain reset: %+v %v", plain, err)
	}
	if _, err = ResetQAJobs(cfg, ctx, 15, "not-declared"); err == nil {
		t.Fatal("accepted unknown scenario")
	}
	if _, err = ResetQAJobs(cfg, ctx, 0, "catalog-cache"); err == nil {
		t.Fatal("accepted zero nonce")
	}
	db, smoke, err := ResetJobs(cfg, ctx, 14)
	if err != nil || len(db) != 1 || len(smoke) != 2 {
		t.Fatalf("invalid reset plan %v", err)
	}
	for _, obj := range append(db, smoke...) {
		j := obj.(*batchv1.Job)
		if j.Labels[LabelResetNonce] != "14" || j.Spec.Template.Labels[LabelResetNonce] != "14" || seen[j.Name] {
			t.Fatalf("inconsistent reset job %s", j.Name)
		}
		seen[j.Name] = true
	}
	sql := dbScripts["clone.sql"]
	if !strings.Contains(dbScripts["freeze.sql"], "OWNER TO CURRENT_USER") || !strings.Contains(sql, "rolname = CURRENT_USER") {
		t.Fatal("the app must not own the frozen baseline")
	}
	guard := strings.Index(sql, "datistemplate AND NOT datallowconn")
	if guard < 0 || guard > strings.Index(sql, "DROP DATABASE") {
		t.Fatal("guard must precede working database removal")
	}
}

func TestResetCheckWithoutManagedDependencies(t *testing.T) {
	cfg := loadString(t, minimalSrc+"scenarios:\n  - {name: client, service: app, steps: [Open], expected: Ready, verify: check}\n")
	ctx := testContext(t, cfg)
	jobs, err := ResetQAJobs(cfg, ctx, 1, "client")
	if err != nil || len(jobs.Check) != 0 || len(jobs.Prepare) != 0 || len(jobs.Verify) != 1 {
		t.Fatalf("unexpected scenario plan %v", err)
	}
	for _, e := range jobs.Verify[0].(*batchv1.Job).Spec.Template.Spec.Containers[0].Env {
		if e.ValueFrom != nil {
			t.Error("no managed dependency may be accessed")
		}
	}
}
