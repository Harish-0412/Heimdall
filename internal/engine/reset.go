package engine

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/render"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

// ResetReport describes the inputs to a run. Actual step outcomes are in
// Result.Events. No customer data, credentials or shell commands are recorded.
type ResetReport struct {
	Nonce            int64                `json:"nonce"`
	Commit           string               `json:"commit"`
	DeploymentDigest string               `json:"deploymentDigest"`
	Dependencies     []string             `json:"dependencies"`
	BaselineCheck    bool                 `json:"baselineCheck"`
	Scenario         *config.ScenarioInfo `json:"scenario,omitempty"`
	StartedAt        time.Time            `json:"startedAt"`
	CompletedAt      *time.Time           `json:"completedAt,omitempty"`
}

// beginReset records the selected recipe and nonce in the same write that
// starts the operation. Never change a recipe during recovery or replay.
func (s *session) beginReset(ctx context.Context, result *Result) (complete, verified bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := result.Reset
	r := &s.record
	if result.Generation != r.Generation || r.Digest != req.DeploymentDigest {
		return false, false, failure("engine.generation_conflict", "reset requires the exact deployed revision and baseline", nil)
	}
	if r.Phase != "ready" && r.Operation != "reset" {
		return false, false, failure("engine.not_ready", "reset requires an applied environment", nil)
	}
	if req.Nonce < r.ResetNonce {
		return false, false, failure("engine.stale_reset", "reset nonce is older than the accepted reset", nil)
	}
	if req.Nonce == r.ResetNonce {
		var previous string
		if r.Reset != nil && r.Reset.Scenario != nil {
			previous = r.Reset.Scenario.Digest
		}
		if (req.Scenario == nil && previous != "") || (req.Scenario != nil && req.Scenario.Digest != previous) {
			return false, false, failure("engine.reset_conflict", "this nonce belongs to a different scenario", nil)
		}
		if r.Reset != nil {
			result.Reset = r.Reset
		}
		if r.ResetComplete || r.ResetVerified {
			// Keep a separate receipt so frequent route retries cannot evict the
			// verified stages from the bounded diagnostic event ring.
			result.Events = append(result.Events, r.ResetSteps...)
			return r.ResetComplete, r.ResetVerified, nil
		}
	} else if r.ResetNonce > 0 && !r.ResetComplete && r.Phase != "failed" {
		return false, false, failure("engine.reset_incomplete", "retry the interrupted reset before requesting a different nonce", nil)
	}
	r.ResetSteps = nil
	r.ResetNonce, r.Reset, r.ResetVerified, r.ResetComplete = req.Nonce, result.Reset, false, false
	return false, false, s.beginLocked(ctx, result.Generation, req.DeploymentDigest, "reset")
}

// Reset restores the working DB, empty ephemeral stores and the selected
// scenario. The public routes remain withdrawn until all checks succeed.
func (e *Engine) Reset(ctx context.Context, spec Spec, nonce int64) (*Result, error) {
	if nonce < 1 {
		return nil, failure("engine.reset_nonce", "reset requires a positive monotonic nonce", nil)
	}
	p, err := e.plan(spec)
	if err != nil {
		return nil, err
	}
	digest, err := spec.Digest()
	if err != nil {
		return nil, err
	}
	report := &ResetReport{Nonce: nonce, Commit: spec.Context.SHA, DeploymentDigest: digest, Dependencies: spec.Config.EnabledDependencies(), BaselineCheck: spec.Config.ResetCheck != nil, StartedAt: time.Now().UTC()}
	if spec.Scenario != "" {
		q, ok := spec.Config.Scenario(spec.Scenario)
		if !ok {
			return nil, failure("engine.scenario_unknown", "select a declared scenario from the deployed configuration", nil)
		}
		info := q.Info()
		report.Scenario = &info
	}
	db, smoke, err := render.ResetJobs(spec.Config, spec.Context, nonce)
	if err != nil {
		return nil, err
	}
	qa, err := render.ResetQAJobs(spec.Config, spec.Context, nonce, spec.Scenario)
	if err != nil {
		return nil, err
	}
	if _, err = e.ensureNamespace(ctx, p, false); err != nil {
		return nil, err
	}
	work, s, err := e.acquire(ctx, p.Namespace, identity(p))
	if err != nil {
		return nil, err
	}
	defer s.close()
	result := &Result{Namespace: p.Namespace, Generation: spec.Context.Generation, Phase: "resetting", Reset: report}
	complete, verified, err := s.beginReset(work, result)
	if err != nil {
		return nil, err
	}
	for _, ev := range result.Events {
		if e.observe != nil {
			e.observe(ev)
		}
	}
	if complete {
		result.Phase, result.URLs = "ready", p.URLs
		return result, nil
	}
	app, _ := p.Stage(render.StageApplication)
	var routes []render.Object
	var waves [][]render.Object
	for _, wave := range app.Steps {
		var objects []render.Object
		for _, obj := range wave.Objects {
			if obj.GetObjectKind().GroupVersionKind().Kind == "HTTPRoute" {
				routes = append(routes, obj)
			} else {
				objects = append(objects, obj)
			}
		}
		waves = append(waves, objects)
	}
	step := func(name string, fn func(context.Context) error) error { return e.step(work, s, result, name, fn) }
	apply := func(name string, objects []render.Object) error {
		if len(objects) == 0 {
			return nil
		}
		return step(name, func(c context.Context) error { return e.applyObjects(c, p, objects) })
	}
	if !verified {
		if err = step("preflight", func(c context.Context) error { return e.resetPreflight(c, spec, p, nonce) }); err != nil {
			return result, err
		}
		if err = step("routes/close", func(c context.Context) error { return e.closeRoutes(c, p, routes) }); err != nil {
			return result, err
		}
		if err = step("quiesce", func(c context.Context) error {
			if err := e.quiesce(c, p); err != nil {
				return err
			}
			return e.clearResetJobs(c, p, spec.Context.Generation, nonce)
		}); err != nil {
			return result, err
		}
		if err = apply("database", db); err != nil {
			return result, err
		}
		deps, _ := p.Stage(render.StageDependencies)
		for _, d := range deps.Steps {
			for _, obj := range d.Objects {
				if obj.GetObjectKind().GroupVersionKind().Kind != "Deployment" || (obj.GetName() != "redis" && obj.GetName() != "rabbitmq") {
					continue
				}
				if err = step("dependencies/"+obj.GetName(), func(c context.Context) error { return e.recreate(c, p, obj) }); err != nil {
					return result, err
				}
			}
		}
		if err = apply("baseline/check", qa.Check); err != nil {
			return result, err
		}
		if err = apply("scenario/prepare", qa.Prepare); err != nil {
			return result, err
		}
		if err = step("resume", func(c context.Context) error {
			for _, wave := range waves {
				if err := e.applyObjects(c, p, wave); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return result, err
		}
		if err = apply("smoke/reset", smoke); err != nil {
			return result, err
		}
		if err = apply("scenario/verify", qa.Verify); err != nil {
			return result, err
		}
		// From here on, retries may only publish routes. A partial publication
		// may already have admitted writes by the time we receive the API error.
		s.mu.Lock()
		s.record.ResetVerified = true
		err = s.save(work)
		s.mu.Unlock()
		if err != nil {
			return result, err
		}
	}
	if err = apply("routes/open", routes); err != nil {
		return result, err
	}
	if err = s.event(work, Event{Operation: "reset", Stage: "complete", State: "ready", Generation: result.Generation, At: time.Now().UTC()}); err != nil {
		result.Phase = "failed"
		return result, err
	}
	result.Phase, result.URLs = "ready", p.URLs
	return result, nil
}

// Fail before stopping reviewers or touching data if the deployed template,
// credential references or ownership cannot be established. Never rotate a
// secret during reset, even when the dependency disappeared mid-retry.
func (e *Engine) resetPreflight(ctx context.Context, spec Spec, p *render.Plan, nonce int64) error {
	want, err := e.credentials(ctx, spec, p)
	if err != nil {
		return err
	}
	scope := identity(p)
	generation := strconv.FormatInt(spec.Context.Generation, 10)
	for _, o := range want.Objects() {
		kind := o.GetObjectKind().GroupVersionKind().Kind
		switch kind {
		case "Secret", "StatefulSet", "Deployment", "HTTPRoute", "Service":
		case "ConfigMap":
			if _, ok := o.(*corev1.ConfigMap).Data["clone.sql"]; !ok {
				continue
			}
		default:
			continue
		}
		target, err := asObject(o)
		if err != nil {
			return err
		}
		r, err := resourceFor(target)
		if err != nil {
			return err
		}
		live, err := e.cluster.Get(ctx, r, p.Namespace, o.GetName())
		if apierrors.IsNotFound(err) {
			if kind == "Deployment" || kind == "HTTPRoute" {
				continue
			}
			return failure("engine.reset_prerequisite", "restore missing "+kind+"/"+o.GetName()+" before resetting", err)
		}
		if err != nil {
			return err
		}
		if err = ownership(live, scope); err != nil {
			return err
		}
		if live.GetLabels()[render.LabelGeneration] != generation {
			return failure("engine.generation_conflict", "a reset prerequisite belongs to a different deployment", nil)
		}
		if kind == "Secret" || kind == "ConfigMap" {
			data, ok, err := unstructured.NestedStringMap(target.Object, "data")
			if !ok || err != nil {
				return failure("engine.reset_prerequisite", "missing rendered reset data", err)
			}
			for k, v := range data {
				if str(live, "data", k) != v {
					return failure("engine.reset_prerequisite", "restore the deployed credentials or database scripts before resetting", nil)
				}
			}
		}
	}
	active, err := e.cluster.List(ctx, jobs, p.Namespace, labels.SelectorFromSet(scope).String())
	if err != nil {
		return err
	}
	for i := range active {
		job := &active[i]
		if _, marked := job.GetLabels()[render.LabelResetNonce]; marked {
			if err := checkResetJob(job, p, spec.Context.Generation, nonce); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(job.GetName(), "heimdall-reset-") && job.GetLabels()[render.LabelGeneration] == generation {
			return failure("engine.reset_prerequisite", "unmarked reset job present; deploy a fresh generation before resetting", nil)
		}
		if !terminalJob(job) {
			return failure("engine.busy", "a deployment job is still active", nil)
		}
	}
	return nil
}

func terminalJob(job *unstructured.Unstructured) bool {
	for _, raw := range conditions(job) {
		c, ok := raw.(map[string]any)
		if ok && c["status"] == "True" && (c["type"] == "Complete" || c["type"] == "Failed") {
			return true
		}
	}
	return false
}

func (e *Engine) closeRoutes(ctx context.Context, p *render.Plan, routes []render.Object) error {
	for _, route := range routes {
		u, err := asObject(route)
		if err != nil {
			return err
		}
		r, err := resourceFor(u)
		if err != nil {
			return err
		}
		current, err := e.cluster.Get(ctx, r, p.Namespace, route.GetName())
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err = ownership(current, identity(p)); err != nil {
			return err
		}
		if current.GetLabels()[render.LabelGeneration] != route.GetLabels()[render.LabelGeneration] {
			return failure("engine.delete_fenced", "route belongs to a different generation", nil)
		}
		if err = e.deleteAndWait(ctx, r, current); err != nil {
			return err
		}
	}
	return nil
}

// Check before withdrawing routes and again immediately before deletion.
// A nonce on a migration or unrelated Job is never sufficient to remove it.
func checkResetJob(job *unstructured.Unstructured, p *render.Plan, generation, nonce int64) error {
	if err := ownership(job, identity(p)); err != nil {
		return err
	}
	n := job.GetLabels()[render.LabelResetNonce]
	previous, err := strconv.ParseInt(n, 10, 64)
	if err != nil || previous < 1 || previous > nonce || strconv.FormatInt(previous, 10) != n ||
		job.GetLabels()[render.LabelGeneration] != strconv.FormatInt(generation, 10) ||
		!strings.HasPrefix(job.GetName(), "heimdall-reset-") ||
		str(job, "spec", "template", "metadata", "labels", render.LabelResetNonce) != n {
		return failure("engine.delete_fenced", "reset job belongs to a different operation", nil)
	}
	return nil
}

// Clear interrupted jobs before restoring the database. A completed setup
// or verification job from an earlier attempt is not proof for new data.
func (e *Engine) clearResetJobs(ctx context.Context, p *render.Plan, generation, nonce int64) error {
	objects, err := e.cluster.List(ctx, jobs, p.Namespace, labels.SelectorFromSet(identity(p)).String())
	if err != nil {
		return err
	}
	for i := range objects {
		o := &objects[i]
		if _, marked := o.GetLabels()[render.LabelResetNonce]; !marked {
			continue
		}
		if err = checkResetJob(o, p, generation, nonce); err != nil {
			return err
		}
		if err = e.deleteAndWait(ctx, jobs, o); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) recreate(ctx context.Context, p *render.Plan, obj render.Object) error {
	live, err := e.cluster.Get(ctx, deployments, p.Namespace, obj.GetName())
	if err == nil {
		if err = ownership(live, identity(p)); err != nil {
			return err
		}
		if live.GetLabels()[render.LabelGeneration] != obj.GetLabels()[render.LabelGeneration] {
			return failure("engine.delete_fenced", "dependency belongs to a different generation", nil)
		}
		if err = e.deleteAndWait(ctx, deployments, live); err != nil {
			return err
		}
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	return e.applyObjects(ctx, p, []render.Object{obj})
}
