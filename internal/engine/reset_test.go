package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/render"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

// A namespace-scoped cluster port. Exercise the real render, journal, Apply,
// reset and restart paths without requiring a cluster for failure injection.
type resetCluster struct {
	objects   map[string]*unstructured.Unstructured
	mutations []string
	fail      string
	serial    int
}

func keyFor(r Resource, ns, name string) string { return r.Kind + "/" + ns + "/" + name }
func (c *resetCluster) Get(_ context.Context, r Resource, ns, name string) (*unstructured.Unstructured, error) {
	obj := c.objects[keyFor(r, ns, name)]
	if obj == nil {
		return nil, apierrors.NewNotFound(r.GVR.GroupResource(), name)
	}
	return obj.DeepCopy(), nil
}
func (c *resetCluster) List(_ context.Context, r Resource, ns, selector string) ([]unstructured.Unstructured, error) {
	match, err := labels.Parse(selector)
	if err != nil {
		return nil, err
	}
	var out []unstructured.Unstructured
	for _, o := range c.objects {
		if o.GetNamespace() == ns && o.GetKind() == r.Kind && match.Matches(labels.Set(o.GetLabels())) {
			out = append(out, *o.DeepCopy())
		}
	}
	return out, nil
}
func (c *resetCluster) record(action string, r Resource, o *unstructured.Unstructured) error {
	if o.GetName() == journalName {
		return nil
	}
	change := action + " " + r.Kind + "/" + o.GetName()
	c.mutations = append(c.mutations, change)
	if c.fail != "" && strings.HasPrefix(change, c.fail) {
		c.fail = ""
		return errors.New("injected failure " + change)
	}
	return nil
}
func (c *resetCluster) put(action string, r Resource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	if err := c.record(action, r, o); err != nil {
		return nil, err
	}
	k := keyFor(r, o.GetNamespace(), o.GetName())
	live := o.DeepCopy()
	if old := c.objects[k]; old != nil {
		live.SetUID(old.GetUID())
	} else {
		c.serial++
		live.SetUID(types.UID(fmt.Sprint(c.serial)))
	}
	if r == jobs {
		live.Object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Complete", "status": "True"}}}
	}
	c.objects[k] = live
	return live.DeepCopy(), nil
}
func (c *resetCluster) Create(_ context.Context, r Resource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	return c.put("create", r, o)
}
func (c *resetCluster) Apply(_ context.Context, r Resource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	return c.put("apply", r, o)
}
func (c *resetCluster) Update(_ context.Context, r Resource, o *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	return c.put("update", r, o)
}
func (c *resetCluster) Delete(_ context.Context, r Resource, o *unstructured.Unstructured) error {
	if err := c.record("delete", r, o); err != nil {
		return err
	}
	delete(c.objects, keyFor(r, o.GetNamespace(), o.GetName()))
	return nil
}
func (c *resetCluster) Wait(_ context.Context, r Resource, o *unstructured.Unstructured, gone bool) error {
	if gone {
		return nil
	}
	return c.record("wait", r, o)
}

func deployedShop(t *testing.T) (*resetCluster, Spec, string) {
	t.Helper()
	f, err := os.Open("../../examples/shopflow/heimdall.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, d := config.Load(f, config.DefaultPolicy())
	if cfg == nil {
		t.Fatal(d)
	}
	images := map[string]string{}
	for _, name := range []string{"api", "web", "notifications"} {
		images[name] = "ghcr.io/shop/" + name + "@sha256:" + strings.Repeat("b", 64)
	}
	spec := Spec{Config: cfg, Context: render.Context{Tenant: "acme", Repo: "acme/shop", PR: 42, SHA: strings.Repeat("a", 40), Generation: 3, EnvironmentID: "shop-42", Owner: "reviewer", ExpiresAt: time.Now().Add(time.Hour), URLSuffix: "abcd", Images: images, Policy: config.DefaultPolicy(), Platform: render.Platform{BaseDomain: "preview.example.com"}}}
	cluster := &resetCluster{objects: map[string]*unstructured.Unstructured{}}
	eng := New(cluster, time.Minute, nil)
	result, err := eng.Apply(t.Context(), spec)
	if err != nil {
		t.Fatal(err)
	}
	cluster.mutations = nil
	spec.Scenario = "catalog-cache"
	return cluster, spec, result.Namespace
}

func TestResetFlowAndReplay(t *testing.T) {
	c, spec, ns := deployedShop(t)
	eng := New(c, time.Minute, nil)
	oldRedis := c.objects[keyFor(deployments, ns, "redis")].GetUID()
	oldRabbit := c.objects[keyFor(deployments, ns, "rabbitmq")].GetUID()
	oldPostgres := c.objects[keyFor(statefulsets, ns, "postgres")].GetUID()
	result, err := eng.Reset(t.Context(), spec, 7)
	if err != nil {
		t.Fatalf("reset %v %+v", err, result)
	}
	var actual []string
	for _, ev := range result.Events {
		if ev.ResetNonce != 7 || ev.State != "succeeded" {
			t.Fatalf("unexpected event %+v", ev)
		}
		actual = append(actual, ev.Stage)
	}
	wanted := []string{"preflight", "routes/close", "quiesce", "database", "dependencies/rabbitmq", "dependencies/redis", "baseline/check", "scenario/prepare", "resume", "smoke/reset", "scenario/verify", "routes/open"}
	request := domain.ResetRequest{
		Inputs:   domain.ResetInputs{Dependencies: spec.Config.EnabledDependencies(), SmokeTests: len(spec.Config.SmokeTests), BaselineCheck: spec.Config.ResetCheck != nil, PublicRoutes: spec.Config.PrimaryService() != ""},
		Scenario: result.Reset.Scenario,
	}
	if !slices.Equal(actual, request.RequiredSteps()) {
		t.Fatalf("engine and control plane disagree on the reset receipt %v / %v", actual, request.RequiredSteps())
	}
	if !slices.Equal(actual, wanted) || result.Phase != "ready" || len(result.URLs) != 2 || result.Reset.Scenario.Name != spec.Scenario {
		t.Fatalf("reset result %+v", result)
	}
	if c.objects[keyFor(deployments, ns, "redis")].GetUID() == oldRedis || c.objects[keyFor(deployments, ns, "rabbitmq")].GetUID() == oldRabbit || c.objects[keyFor(statefulsets, ns, "postgres")].GetUID() != oldPostgres {
		t.Fatal("wrong dependencies replaced")
	}
	if !strings.HasPrefix(c.mutations[0], "delete HTTPRoute/") || !strings.HasPrefix(c.mutations[len(c.mutations)-1], "apply HTTPRoute/") {
		t.Fatalf("unexpected routing %v", c.mutations)
	}
	for _, m := range c.mutations {
		if strings.Contains(m, "migrat") || strings.Contains(m, "Secret/") || strings.Contains(m, "StatefulSet/") {
			t.Fatalf("unexpected reset mutation: %s", m)
		}
	}
	c.mutations = nil
	spec.Context.ExpiresAt = spec.Context.ExpiresAt.Add(time.Hour)
	var observed []string
	restart := New(c, time.Minute, func(e Event) {
		if e.State == "succeeded" {
			observed = append(observed, e.Stage)
		}
	})
	replay, err := restart.Reset(t.Context(), spec, 7)
	if err != nil || !slices.Equal(observed, wanted) || !replay.Reset.StartedAt.Equal(result.Reset.StartedAt) {
		t.Fatalf("replay %v %v", err, observed)
	}
	if replay.Reset.CompletedAt == nil || result.Reset.CompletedAt == nil || !replay.Reset.CompletedAt.Equal(*result.Reset.CompletedAt) || result.Reset.CompletedAt.Before(result.Reset.StartedAt) {
		t.Fatal("replay must preserve original completion time")
	}
	if _, err = eng.Reset(t.Context(), spec, 6); errorCode(err) != "engine.stale_reset" {
		t.Fatalf("accepted stale nonce: %v", err)
	}
	spec.Scenario = "order-validation"
	if _, err = eng.Reset(t.Context(), spec, 7); errorCode(err) != "engine.reset_conflict" {
		t.Fatalf("changed recipe: %v", err)
	}
	spec.Scenario = "missing"
	if _, err = eng.Reset(t.Context(), spec, 8); errorCode(err) != "engine.scenario_unknown" {
		t.Fatalf("unknown scenario: %v", err)
	}
	spec.Scenario = ""
	changed := spec
	changed.Context.SHA = strings.Repeat("b", 40)
	if _, err = eng.Reset(t.Context(), changed, 8); errorCode(err) != "engine.generation_conflict" {
		t.Fatalf("wrong revision: %v", err)
	}
	if len(c.mutations) != 0 {
		t.Fatalf("replay mutated objects: %v", c.mutations)
	}
	plain, err := eng.Reset(t.Context(), spec, 8)
	if err != nil || plain.Reset.Scenario != nil || !plain.Reset.BaselineCheck {
		t.Fatalf("plain reset %+v %v", plain, err)
	}
	for _, o := range c.objects {
		if o.GetLabels()[render.LabelResetNonce] == "7" {
			t.Error("superseded job remains")
		}
	}
}

func TestResetRecoversAtEveryBoundary(t *testing.T) {
	for _, boundary := range []string{"delete HTTPRoute/", "update Deployment/", "wait Job/heimdall-reset-1-", "apply Deployment/redis", "apply Deployment/rabbitmq", "wait Job/heimdall-reset-baseline-check", "wait Job/heimdall-reset-scenario-prepare", "apply Deployment/api", "wait Job/heimdall-reset-smoke", "wait Job/heimdall-reset-scenario-verify", "apply HTTPRoute/"} {
		t.Run(boundary, func(t *testing.T) {
			c, spec, ns := deployedShop(t)
			c.fail = boundary
			result, err := New(c, time.Minute, nil).Reset(t.Context(), spec, 1)
			if err == nil || result == nil || result.Phase != "failed" || c.fail != "" || len(result.URLs) != 0 {
				t.Fatalf("failure missed %v %+v", err, result)
			}
			if boundary != "delete HTTPRoute/" {
				for _, o := range c.objects {
					if o.GetKind() == "HTTPRoute" {
						t.Fatal("published before verification")
					}
				}
			}
			st, err := New(c, time.Minute, nil).Status(t.Context(), spec)
			if err != nil || len(st.URLs) != 0 || st.Reset == nil || st.Reset.Nonce != 1 {
				t.Fatalf("failed status %+v %v", st, err)
			}
			c.mutations = nil
			result, err = New(c, time.Minute, nil).Reset(t.Context(), spec, 1)
			if err != nil || result.Phase != "ready" || len(result.Events) != 12 {
				t.Fatalf("recovery %v %+v", err, result)
			}
			if boundary == "apply HTTPRoute/" {
				for _, m := range c.mutations {
					if !strings.HasPrefix(m, "apply HTTPRoute/") {
						t.Fatalf("recovery repeated data mutation: %s", m)
					}
				}
			} else if !slices.Contains(c.mutations, "apply Job/heimdall-reset-1-g3") {
				t.Fatal("did not start with a fresh clone")
			}
			if c.objects[keyFor(deployments, ns, "redis")] == nil || c.objects[keyFor(deployments, ns, "rabbitmq")] == nil {
				t.Fatal("ephemeral dependency missing after retry")
			}
		})
	}
}

func TestResetPreflightRejectsDriftBeforeMutation(t *testing.T) {
	for _, drift := range []string{"foreign", "credentials", "script", "job", "generation", "future-job", "mislabeled-migration", "unmarked-reset", "pod-nonce"} {
		t.Run(drift, func(t *testing.T) {
			c, spec, ns := deployedShop(t)
			switch drift {
			case "foreign":
				c.objects[keyFor(deployments, ns, "redis")].SetLabels(map[string]string{})
			case "credentials":
				delete(c.objects, keyFor(secrets, ns, render.CredentialsSecret))
			case "script":
				for _, o := range c.objects {
					if o.GetKind() == "ConfigMap" && str(o, "data", "clone.sql") != "" {
						_ = unstructured.SetNestedField(o.Object, "changed", "data", "clone.sql")
					}
				}
			case "job":
				for _, o := range c.objects {
					if o.GetKind() == "Job" {
						delete(o.Object, "status")
						break
					}
				}
			case "future-job", "mislabeled-migration", "unmarked-reset", "pod-nonce":
				obj, _, err := render.ResetJobs(spec.Config, spec.Context, 1)
				if err != nil {
					t.Fatal(err)
				}
				j, err := asObject(obj[0])
				if err != nil {
					t.Fatal(err)
				}
				l := j.GetLabels()
				switch drift {
				case "future-job":
					l[render.LabelResetNonce] = "2"
				case "mislabeled-migration":
					j.SetName("heimdall-migrate-g3")
				case "unmarked-reset":
					delete(l, render.LabelResetNonce)
				case "pod-nonce":
					_ = unstructured.SetNestedField(j.Object, "2", "spec", "template", "metadata", "labels", render.LabelResetNonce)
				}
				j.SetLabels(l)
				c.objects[keyFor(jobs, ns, j.GetName())] = j
			case "generation":
				o := c.objects[keyFor(deployments, ns, "rabbitmq")]
				l := o.GetLabels()
				l[render.LabelGeneration] = "5"
				o.SetLabels(l)
			}
			res, err := New(c, time.Minute, nil).Reset(t.Context(), spec, 1)
			if err == nil || res == nil || len(res.Events) != 1 || res.Events[0].Stage != "preflight" || len(c.mutations) > 0 {
				t.Fatalf("drift %s accepted %v %v", drift, err, c.mutations)
			}
		})
	}
}
