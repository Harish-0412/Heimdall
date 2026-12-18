package engine

import (
	"context"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/render"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

// Destroy never strips finalizers or force-deletes. A failed wait leaves the
// namespace and evidence available for diagnosis or explicit break-glass.
func (e *Engine) Destroy(ctx context.Context, spec Spec) (*Result, error) {
	p, err := render.CleanupPlan(spec.Context)
	if err != nil {
		return nil, err
	}
	result := &Result{Namespace: p.Namespace, Generation: spec.Context.Generation, Phase: "destroying"}
	ns, err := e.ensureNamespace(ctx, p, false)
	if apierrors.IsNotFound(err) {
		result.Phase = "destroyed"
		return result, nil
	}
	if errorCode(err) == "engine.terminating" {
		wait, cancel := context.WithTimeout(ctx, e.timeout)
		defer cancel()
		err = e.cluster.Wait(wait, namespaces, ns, true)
		if err == nil {
			result.Phase = "destroyed"
		}
		return result, err
	}
	if err != nil {
		return result, err
	}
	work, s, err := e.acquire(ctx, p.Namespace, identity(p))
	if err != nil {
		return result, err
	}
	defer s.close()
	digest, err := spec.Digest()
	if err != nil {
		return result, err
	}
	if err = s.begin(work, spec.Context.Generation, digest, "destroy"); err != nil {
		return result, err
	}
	return e.destroyContents(work, s, result, p.Namespace, identity(p))
}

// identityKeys are the labels that scope an environment's ownership.
var identityKeys = []string{render.LabelTenant, render.LabelRepo, render.LabelPR, render.LabelEnv, managedBy}

// DestroyOrphan removes a preview namespace that no authoritative desired
// state wants any more (the agent's sweeper decides that; ADR 0005). The
// namespace's own labels only scope what may be touched, never intent: every
// object deleted must carry the same identity. Deletion follows Destroy's
// order and rules, is serialised by the same journal (an active operation
// makes this fail with engine.busy), and never removes finalizers.
func (e *Engine) DestroyOrphan(ctx context.Context, name string) (*Result, error) {
	result := &Result{Namespace: name, Phase: "destroying"}
	ns, err := e.cluster.Get(ctx, namespaces, "", name)
	if apierrors.IsNotFound(err) {
		result.Phase = "destroyed"
		return result, nil
	}
	if err != nil {
		return result, err
	}
	id := map[string]string{}
	for _, key := range identityKeys {
		v := ns.GetLabels()[key]
		if v == "" {
			return result, failure("engine.ownership", "namespace "+name+" lacks Heimdall ownership labels", nil)
		}
		id[key] = v
	}
	if id[managedBy] != render.ManagedBy || ns.GetLabels()[render.LabelPreview] != "true" || !strings.HasPrefix(name, render.NamespacePrefix) {
		return result, failure("engine.ownership", "namespace "+name+" is not a Heimdall preview", nil)
	}
	if ns.GetDeletionTimestamp() != nil {
		wait, cancel := context.WithTimeout(ctx, e.timeout)
		defer cancel()
		if err = e.cluster.Wait(wait, namespaces, ns, true); err != nil {
			return result, err
		}
		result.Phase = "destroyed"
		return result, nil
	}
	work, s, err := e.acquire(ctx, name, id)
	if err != nil {
		return result, err
	}
	defer s.close()
	s.mu.Lock()
	s.record.Operation = "destroy"
	s.record.Phase = "destroying"
	result.Generation = s.record.Generation
	err = s.save(work)
	s.mu.Unlock()
	if err != nil {
		return result, err
	}
	return e.destroyContents(work, s, result, name, id)
}

// Prepare creates the environment's namespace if it does not exist and checks
// that it is an owned, live preview namespace. A caller whose rights inside
// preview namespaces come from a per-namespace RoleBinding (the agent) binds
// it between Prepare and Apply.
func (e *Engine) Prepare(ctx context.Context, spec Spec) (string, error) {
	p, err := e.plan(spec)
	if err != nil {
		return "", err
	}
	_, err = e.ensureNamespace(ctx, p, true)
	return p.Namespace, err
}

// destroyContents deletes workloads, then pods and claims, then the
// namespace, verifying each is gone.
func (e *Engine) destroyContents(work context.Context, s *session, result *Result, namespace string, id map[string]string) (*Result, error) {
	var err error
	selector := labels.SelectorFromSet(id).String()
	for _, r := range []Resource{jobs, deployments, statefulsets, pods, claims} {
		if err = e.step(work, s, result, "destroy/"+r.GVR.Resource, func(c context.Context) error {
			objects, err := e.cluster.List(c, r, namespace, selector)
			if err != nil {
				return err
			}
			for i := range objects {
				if err = e.deleteAndWait(c, r, &objects[i]); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return result, err
		}
	}
	// Persist the last event before deleting its namespace.
	if err = s.event(work, Event{Operation: "destroy", Stage: "namespace", State: "destroying", Generation: result.Generation, At: time.Now().UTC()}); err != nil {
		return result, err
	}
	// The journal itself is about to disappear. Stop renewal without cancelling
	// the deletion watch; a missing journal during namespace GC is expected.
	s.renewCancel()
	<-s.stopped
	wait, cancel := context.WithTimeout(work, e.timeout)
	defer cancel()
	s.mu.Lock()
	leaseUntil := s.record.LeaseUntil
	s.mu.Unlock()
	// Once renewal stops, namespace mutations must finish within the lease.
	// Otherwise a newer operation could acquire the journal while this old
	// destroy is still capable of deleting its namespace. Only the read-only
	// deletion watch may outlive ownership after Delete has been accepted.
	remove, removeCancel := context.WithDeadline(wait, leaseUntil)
	defer removeCancel()
	leaseError := func(err error) error {
		if work.Err() == nil && !time.Now().Before(leaseUntil) {
			return s.lose(err)
		}
		return err
	}
	ns, err := e.cluster.Get(remove, namespaces, "", namespace)
	if err != nil {
		return result, leaseError(err)
	}
	if err = ownership(ns, id); err != nil {
		return result, err
	}
	if err = remove.Err(); err != nil {
		return result, leaseError(err)
	}
	if err = e.cluster.Delete(remove, namespaces, ns); err != nil {
		return result, leaseError(err)
	}
	removeCancel()
	if err = e.cluster.Wait(wait, namespaces, ns, true); err != nil {
		return result, failure("engine.destroy_stuck", "namespace deletion did not finish; inspect namespace conditions and finalizers", err)
	}
	result.Phase = "destroyed"
	return result, nil
}

type ObjectStatus struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
	Code  string `json:"code,omitempty"`
}
type Status struct {
	Result
	Objects             []ObjectStatus `json:"objects"`
	NamespaceConditions []any          `json:"namespaceConditions,omitempty"`
}

func (e *Engine) Status(ctx context.Context, spec Spec) (*Status, error) {
	p, err := e.plan(spec)
	if err != nil {
		return nil, err
	}
	result := &Status{Result: Result{Namespace: p.Namespace, Generation: spec.Context.Generation, Phase: "absent", URLs: p.URLs}}
	ns, err := e.ensureNamespace(ctx, p, false)
	switch {
	case apierrors.IsNotFound(err):
		return result, nil
	case errorCode(err) == "engine.terminating":
		result.Phase = "destroying"
		result.NamespaceConditions = conditions(ns)
		return result, nil
	case err != nil:
		return nil, err
	}
	recordObject, err := e.cluster.Get(ctx, configmaps, p.Namespace, journalName)
	if err != nil {
		return nil, err
	}
	if err = ownership(recordObject, identity(p)); err != nil {
		return nil, err
	}
	rec, err := decodeRecord(recordObject)
	if err != nil {
		return nil, err
	}
	result.Generation = rec.Generation
	result.Phase = rec.Phase
	if rec.Phase != "ready" {
		result.URLs = nil
	}
	result.Events = rec.Events
	result.Reset = rec.Reset
	if rec.Operation == "reset" && !rec.ResetComplete {
		result.URLs = nil
		if rec.Phase != "failed" {
			result.Phase = "resetting"
		}
	}
	for _, r := range []Resource{deployments, statefulsets, jobs} {
		items, err := e.cluster.List(ctx, r, p.Namespace, labels.SelectorFromSet(identity(p)).String())
		if err != nil {
			return nil, err
		}
		for i := range items {
			ready, err := Ready(&items[i])
			code := ""
			if err != nil {
				code = errorCode(err)
			}
			result.Objects = append(result.Objects, ObjectStatus{r.Kind, items[i].GetName(), ready, code})
			if result.Phase == "sleeping" && r == deployments {
				component := items[i].GetLabels()["app.kubernetes.io/component"]
				if (component == "service" || component == "worker") &&
					(number(&items[i], "spec", "replicas") != 0 || number(&items[i], "status", "replicas") != 0) {
					result.Phase = "degraded"
				}
			}
			if !ready && result.Phase == "ready" && r.Kind != "Job" {
				result.Phase = "degraded"
			}
		}
	}
	if result.Phase == "sleeping" {
		// A gateway route can reappear independently of pod scale. Only
		// check intended route names. Sleep revalidates ownership before
		// withdrawing any of them.
		for _, obj := range p.Objects() {
			if obj.GetObjectKind().GroupVersionKind().Kind != "HTTPRoute" {
				continue
			}
			if _, err = e.cluster.Get(ctx, httpRoutes, p.Namespace, obj.GetName()); err == nil {
				result.Phase = "degraded"
				break
			} else if !apierrors.IsNotFound(err) {
				return nil, err
			}
		}
	}
	return result, nil
}

func (e *Engine) LogPods(ctx context.Context, spec Spec, workload string) ([]unstructured.Unstructured, error) {
	p, err := e.plan(spec)
	if err != nil {
		return nil, err
	}
	if _, err = e.ensureNamespace(ctx, p, false); err != nil {
		return nil, err
	}
	scope := identity(p)
	if workload != "" {
		scope["app.kubernetes.io/name"] = workload
	}
	return e.cluster.List(ctx, pods, p.Namespace, labels.SelectorFromSet(scope).String())
}
