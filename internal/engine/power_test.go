package engine

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/render"
)

func TestSleepWakeKeepsDataAndResetHistory(t *testing.T) {
	c, spec, ns := deployedShop(t)
	eng := New(c, time.Minute, nil)
	if _, err := eng.Reset(t.Context(), spec, 7); err != nil {
		t.Fatal(err)
	}
	spec.Scenario = ""
	c.mutations = nil
	before := map[string]any{}
	for k, o := range c.objects {
		if o.GetName() != journalName && o.GetKind() != "HTTPRoute" {
			before[k] = o.DeepCopy()
		}
	}
	result, err := eng.SetSleeping(t.Context(), spec, 5, true)
	if err != nil || result.Phase != "sleeping" || len(result.URLs) != 0 {
		t.Fatalf("sleep %+v %v", result, err)
	}
	for k, o := range c.objects {
		if o.GetKind() == "HTTPRoute" {
			t.Fatalf("route stayed published: %s", k)
		}
		component := o.GetLabels()["app.kubernetes.io/component"]
		if o.GetKind() == "Deployment" && (component == "service" || component == "worker") {
			if number(o, "spec", "replicas") != 0 {
				t.Fatalf("running: %s", k)
			}
		} else if o.GetName() != journalName && !reflect.DeepEqual(before[k], o) {
			t.Fatalf("changed %s", k)
		}
	}
	if _, err = eng.SetSleeping(t.Context(), spec, 5, true); err != nil {
		t.Fatal(err)
	}
	if _, err = eng.Apply(t.Context(), spec); errorCode(err) != "engine.stale_generation" {
		t.Fatalf("delayed apply during sleep: %v", err)
	}
	status, err := eng.Status(t.Context(), spec)
	if err != nil || status.Phase != "sleeping" || len(status.URLs) != 0 {
		t.Fatalf("sleeping status %+v %v", status, err)
	}
	eng = New(c, time.Minute, nil)
	result, err = eng.SetSleeping(t.Context(), spec, 6, false)
	if err != nil || result.Phase != "ready" || len(result.URLs) == 0 {
		t.Fatalf("wake %+v %v", result, err)
	}
	for k, want := range before {
		if !reflect.DeepEqual(c.objects[k], want) {
			t.Errorf("changed deployment or dependency %s", k)
		}
	}
	record, err := decodeRecord(c.objects[keyFor(configmaps, ns, journalName)])
	if err != nil || record.ResetNonce != 7 || !record.ResetComplete || record.Generation != 3 || record.PowerGeneration != 6 {
		t.Fatalf("lost baseline or receipt %+v %v", record, err)
	}
	for _, m := range c.mutations {
		if strings.Contains(m, "Job/") || strings.Contains(m, "Secret/") || strings.Contains(m, "PersistentVolumeClaim/") {
			t.Errorf("destructive action %s", m)
		}
	}
	if _, err = eng.SetSleeping(t.Context(), spec, 5, true); errorCode(err) != "engine.stale_generation" {
		t.Fatalf("stale sleep: %v", err)
	}
	if _, err = eng.Reset(t.Context(), spec, 8); err != nil {
		t.Fatalf("post-wake reset: %v", err)
	}
}

func TestPowerRecoveryAndFences(t *testing.T) {
	for _, fail := range []string{"delete HTTPRoute", "update Deployment", "apply Deployment", "wait Deployment/api", "apply HTTPRoute", "apply HTTPRoute/web"} {
		t.Run(fail, func(t *testing.T) {
			c, spec, _ := deployedShop(t)
			eng := New(c, time.Minute, nil)
			sleep := strings.HasPrefix(fail, "delete") || strings.HasPrefix(fail, "update")
			generation := int64(4)
			if !sleep {
				if _, err := eng.SetSleeping(t.Context(), spec, generation, true); err != nil {
					t.Fatal(err)
				}
				generation++
			}
			c.fail = fail
			if _, err := eng.SetSleeping(t.Context(), spec, generation, sleep); err == nil {
				t.Fatal("failure was ignored")
			}
			if _, err := eng.Apply(t.Context(), spec); errorCode(err) != "engine.stale_generation" {
				t.Fatalf("delayed apply during recovery: %v", err)
			}
			if !sleep {
				for _, o := range c.objects {
					if o.GetKind() == "HTTPRoute" {
						t.Fatal("premature route publication")
					}
				}
			}
			if _, err := New(c, time.Minute, nil).SetSleeping(t.Context(), spec, generation, sleep); err != nil {
				t.Fatal(err)
			}
		})
	}
	c, spec, _ := deployedShop(t)
	eng := New(c, time.Minute, nil)
	drift := spec
	drift.Context.SHA = strings.Repeat("c", 40)
	if _, err := eng.SetSleeping(t.Context(), drift, 4, true); errorCode(err) != "engine.generation_conflict" {
		t.Fatalf("changed inputs: %v", err)
	}
	for _, obj := range c.objects {
		if obj.GetKind() == "Job" {
			delete(obj.Object, "status")
			break
		}
	}
	if _, err := eng.SetSleeping(t.Context(), spec, 4, true); errorCode(err) != "engine.busy" || len(c.mutations) != 0 {
		t.Fatalf("changed active environment %v %v", err, c.mutations)
	}
	for _, obj := range c.objects {
		if obj.GetKind() == "Job" {
			obj.Object["status"] = map[string]any{"conditions": []any{map[string]any{"type": "Complete", "status": "True"}}}
		}
		if obj.GetKind() == "Deployment" {
			labels := obj.GetLabels()
			labels[render.LabelGeneration] = "9"
			obj.SetLabels(labels)
		}
	}
	if _, err := eng.SetSleeping(t.Context(), spec, 4, true); errorCode(err) != "engine.generation_conflict" || len(c.mutations) != 0 {
		t.Fatalf("changed newer workload %v %v", err, c.mutations)
	}
}

func TestSleepingStatusDetectsReplicaAndRouteDrift(t *testing.T) {
	c, spec, ns := deployedShop(t)
	engine := New(c, time.Minute, nil)
	ctx := t.Context()
	routeKey := keyFor(httpRoutes, ns, "web")
	appKey := keyFor(deployments, ns, "web")
	route, app := c.objects[routeKey].DeepCopy(), c.objects[appKey].DeepCopy()
	if route == nil || app == nil {
		t.Fatal("missing deployed storefront")
	}
	sleep := func() {
		t.Helper()
		if _, err := engine.SetSleeping(ctx, spec, 4, true); err != nil {
			t.Fatal(err)
		}
	}
	check := func(phase string) {
		t.Helper()
		st, err := engine.Status(ctx, spec)
		if err != nil || st.Phase != phase || len(st.URLs) != 0 {
			t.Fatalf("expected %s with no URLs: %+v %v", phase, st, err)
		}
	}
	sleep()
	check("sleeping")
	c.objects[appKey] = app
	check("degraded")
	sleep()
	check("sleeping")
	c.objects[routeKey] = route
	check("degraded")
	sleep()
	check("sleeping")
	if c.objects[routeKey] != nil || number(c.objects[appKey], "spec", "replicas") != 0 {
		t.Fatal("repair failed")
	}
}
