package controlapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/heimdall-dev/heimdall/internal/domain"
)

func (f *apiRepository) ReportActivity(ctx context.Context, p domain.Principal, id string, a domain.Activity) error {
	e, err := f.GetEnvironment(ctx, p, id)
	if err != nil {
		return err
	}
	if a.Generation != e.Generation {
		return domain.ErrStaleGeneration
	}
	return nil
}

func TestActivityRequiresAgentAndEverySignal(t *testing.T) {
	s := New(apiFixture(), Options{})
	first := `{"generation":1,"observedAt":"2026-02-07T10:20:00Z","inFlight":0,"requests":0,"activeJobs":0`
	all := first + `,"queueDepth":0}`
	for _, tc := range []struct {
		token, report string
		code          int
	}{
		{"admin", all, 403}, {"member", all, 403}, {"viewer", all, 403}, {"other-cluster", all, 404},
		{"agent", first + "}", 400}, {"agent", first + `,"queueDepth":null}`, 400}, {"agent", first + `,"queueDepth":-1}`, 400},
		{"agent", first + `,"queueDepth":0,"requests":1}`, 400}, {"agent", all, 204},
	} {
		w := apiRequest(t, s, http.MethodPost, "/v1/agent/environments/env-7/activity", tc.token, tc.report, nil)
		if w.Code != tc.code {
			t.Fatalf("%s %s: %d %s", tc.token, tc.report, w.Code, w.Body.String())
		}
	}
}
