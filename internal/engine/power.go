package engine

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/heimdall-dev/heimdall/internal/render"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/labels"
)

// SetSleeping changes only application scale and routes. The deployment
// generation is fixed, even across several resets and sleep/wake cycles.
// The later intent generation fences retries of an earlier power operation.
// A local CLI caller passes zero to use the next journal sequence.
func (e *Engine) SetSleeping(ctx context.Context, spec Spec, generation int64, sleeping bool) (*Result, error) {
	p, err := e.plan(spec)
	if err != nil {
		return nil, err
	}
	if _, err = e.ensureNamespace(ctx, p, false); err != nil {
		return nil, err
	}
	digest, err := spec.Digest()
	if err != nil {
		return nil, err
	}
	work, s, err := e.acquire(ctx, p.Namespace, identity(p))
	if err != nil {
		return nil, err
	}
	defer s.close()
	op, phase := "wake", "ready"
	if sleeping {
		op, phase = "sleep", "sleeping"
	}
	if err = s.beginPower(work, spec.Context.Generation, generation, digest, op); err != nil {
		return nil, err
	}
	result := &Result{Namespace: p.Namespace, Generation: spec.Context.Generation, Phase: op}
	step := func(name string, fn func(context.Context) error) error { return e.step(work, s, result, name, fn) }
	app, _ := p.Stage(render.StageApplication)
	var routes []render.Object
	var waves [][]render.Object
	for _, wave := range app.Steps {
		var workloads []render.Object
		for _, obj := range wave.Objects {
			switch obj.GetObjectKind().GroupVersionKind().Kind {
			case "HTTPRoute":
				routes = append(routes, obj)
			case "Deployment":
				workloads = append(workloads, obj)
			}
		}
		if len(workloads) > 0 {
			waves = append(waves, workloads)
		}
	}
	if err = step("preflight", func(c context.Context) error { return e.powerPreflight(c, p, spec.Context.Generation, !sleeping) }); err != nil {
		return result, err
	}
	if sleeping {
		if err = step("routes/close", func(c context.Context) error { return e.closeRoutes(c, p, routes) }); err != nil {
			return result, err
		}
		if err = step("quiesce", func(c context.Context) error { return e.quiesce(c, p) }); err != nil {
			return result, err
		}
	} else {
		// The immutable plan supplies replica counts and dependency order. Never
		// run a deployment, migration, clone, seed or scenario Job during wake.
		for i, wave := range waves {
			if err = step("resume/"+strconv.Itoa(i+1), func(c context.Context) error { return e.applyObjects(c, p, wave) }); err != nil {
				return result, err
			}
		}
		if err = step("routes/open", func(c context.Context) error {
			if applyErr := e.applyObjects(c, p, routes); applyErr != nil {
				// One route may have been published before another failed.
				// The lease still fences this best-effort rollback, even if
				// the step itself timed out.
				cleanup, cancel := context.WithTimeout(work, 10*time.Second)
				defer cancel()
				return errors.Join(applyErr, e.closeRoutes(cleanup, p, routes))
			}
			return nil
		}); err != nil {
			return result, err
		}
		result.URLs = p.URLs
	}
	if err = s.event(work, Event{At: time.Now().UTC(), Operation: op, State: phase, Stage: "complete", Generation: result.Generation}); err != nil {
		return result, err
	}
	result.Phase = phase
	return result, nil
}

func (s *session) beginPower(ctx context.Context, deployed, generation int64, digest, op string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.record
	if r.Generation != deployed || r.Digest != digest || r.Operation == "destroy" {
		return failure("engine.generation_conflict", "sleep and wake require the exact deployed generation and digest", nil)
	}
	if generation == 0 {
		generation = max(r.PowerGeneration, r.Generation) + 1
	}
	if generation <= deployed || generation < r.PowerGeneration || generation == r.PowerGeneration && op != r.Operation {
		return failure("engine.stale_generation", "a newer operation superseded this request", nil)
	}
	// Re-enter the same operation after interruption. Waking a partial sleep
	// is safe because no dependency or data object was ever removed.
	switch op {
	case "sleep":
		if r.Phase != "ready" && r.Operation != "sleep" {
			return failure("engine.not_ready", "sleep requires a ready deployment", nil)
		}
	case "wake":
		if r.Operation != "sleep" && r.Operation != "wake" {
			return failure("engine.not_ready", "wake requires a previous sleep", nil)
		}
	default:
		return failure("engine.spec_invalid", "invalid power operation", nil)
	}
	r.PowerGeneration = generation
	r.Operation = op
	r.Phase = map[string]string{"sleep": "suspending", "wake": "waking"}[op]
	return s.save(ctx)
}

func (e *Engine) powerPreflight(ctx context.Context, p *render.Plan, generation int64, waking bool) error {
	id := identity(p)
	selector := labels.SelectorFromSet(id).String()
	active, err := e.cluster.List(ctx, jobs, p.Namespace, selector)
	if err != nil {
		return err
	}
	for i := range active {
		if !terminalJob(&active[i]) {
			return failure("engine.busy", "wait for active jobs before changing application scale", nil)
		}
	}
	// Guard against touching a newer generation even if someone changed
	// a workload outside the journal. Retain every dependency and PVC.
	gen := strconv.FormatInt(generation, 10)
	for _, resource := range []Resource{deployments, statefulsets} {
		live, err := e.cluster.List(ctx, resource, p.Namespace, selector)
		if err != nil {
			return err
		}
		for i := range live {
			obj := &live[i]
			if err = ownership(obj, id); err != nil {
				return err
			}
			if obj.GetLabels()[render.LabelGeneration] != gen {
				return failure("engine.generation_conflict", "workload belongs to another deployment", nil)
			}
		}
	}
	for _, obj := range p.Objects() {
		kind := obj.GetObjectKind().GroupVersionKind().Kind
		if kind != "Deployment" && kind != "StatefulSet" && kind != "HTTPRoute" {
			continue
		}
		u, err := asObject(obj)
		if err != nil {
			return err
		}
		r, err := resourceFor(u)
		if err != nil {
			return err
		}
		existing, err := e.cluster.Get(ctx, r, p.Namespace, obj.GetName())
		if kind == "HTTPRoute" && apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return failure("engine.not_ready", "a required workload is missing", err)
		}
		if err = ownership(existing, id); err != nil {
			return err
		}
		if existing.GetLabels()[render.LabelGeneration] != gen {
			return failure("engine.generation_conflict", "deployment generation changed", nil)
		}
		if waking && kind != "HTTPRoute" && existing.GetLabels()["app.kubernetes.io/component"] != "service" && existing.GetLabels()["app.kubernetes.io/component"] != "worker" {
			if err = e.await(ctx, r, existing); err != nil {
				return err
			}
		}
	}
	return nil
}
