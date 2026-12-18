package previewgateway

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/api/v1alpha1"
	"github.com/heimdall-dev/heimdall/internal/githubapp"
	"github.com/heimdall-dev/heimdall/internal/source"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Targets reads only API-projected CRs in the agent namespace. Operator
// registration supplies immutable GitHub repository and installation IDs.
type Targets struct {
	reader       client.Reader
	namespace    string
	repositories map[string]githubapp.RepoRef
}

func NewTargets(reader client.Reader, namespace string, repositories []githubapp.RepoRef) (*Targets, error) {
	if reader == nil || namespace == "" || len(repositories) == 0 {
		return nil, errors.New("agent namespace and at least one repository registration are required")
	}
	t := &Targets{reader: reader, namespace: namespace, repositories: make(map[string]githubapp.RepoRef)}
	for _, ref := range repositories {
		if err := ref.Validate(); err != nil {
			return nil, errors.New("invalid preview gateway repository registration")
		}
		key := strings.ToLower(ref.FullName)
		if _, exists := t.repositories[key]; exists {
			return nil, errors.New("duplicate preview gateway repository registration")
		}
		t.repositories[key] = ref
	}
	return t, nil
}

func (t *Targets) Resolve(ctx context.Context, host string) (Target, error) {
	var target Target
	var at string
	now := time.Now()
	for range 64 {
		var result v1alpha1.PreviewEnvironmentList
		err := t.reader.List(ctx, &result, client.InNamespace(t.namespace),
			client.MatchingLabels{source.LabelSource: "api"}, client.Limit(128), client.Continue(at))
		if err != nil {
			return Target{}, err
		}
		for i := range result.Items {
			p := &result.Items[i]
			if p.UID == "" || !p.DeletionTimestamp.IsZero() || !p.Spec.ExpiresAt.After(now) ||
				p.Spec.DesiredState != v1alpha1.DesiredRunning || p.Status.Phase != v1alpha1.PhaseReady ||
				p.Status.ObservedGeneration != p.Generation || p.Status.DeployedGeneration != p.Spec.Generation {
				continue
			}
			for _, item := range p.Status.URLs {
				u, err := url.Parse(item.URL)
				if err != nil || u.Host != host || u.Scheme != "https" || u.User != nil ||
					(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
					continue
				}
				if target.ID != "" {
					return Target{}, errors.New("ambiguous preview hostname")
				}
				ref, ok := t.repositories[strings.ToLower(p.Spec.Repository)]
				if !ok {
					return Target{}, errors.New("preview repository registration missing")
				}
				target = Target{Repository: ref, ID: string(p.UID)}
			}
		}
		at = result.Continue
		if at == "" {
			return target, nil
		}
	}
	return Target{}, errors.New("preview registry too large")
}
