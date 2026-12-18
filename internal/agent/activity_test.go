package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/heimdall-dev/heimdall/internal/controlapi/gen"
	"github.com/heimdall-dev/heimdall/internal/controlclient"
	"github.com/prometheus/client_golang/prometheus"
)

func activityFixture(now time.Time) []activitySeries {
	out := []activitySeries{}
	for _, name := range []string{"requests", "in_flight", "active_jobs", "queue_depth"} {
		out = append(out, activitySeries{Metric: map[string]string{"cluster_id": "cluster", "environment_id": "env-7", "generation": "7", "signal": name},
			Values: [][]json.RawMessage{{json.RawMessage(strconv.FormatInt(now.Unix(), 10)), json.RawMessage(`"0"`)}}})
	}
	return out
}

func TestActivitySourceChecksEverySignalAndTime(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	env := gen.Environment{Generation: 7}
	for name, change := range map[string]func([]activitySeries) []activitySeries{
		"missing":   func(s []activitySeries) []activitySeries { return s[:3] },
		"duplicate": func(s []activitySeries) []activitySeries { s[2] = s[1]; return s },
		"nan":       func(s []activitySeries) []activitySeries { s[0].Values[0][1] = json.RawMessage(`"NaN"`); return s },
		"negative":  func(s []activitySeries) []activitySeries { s[0].Values[0][1] = json.RawMessage(`"-1"`); return s },
		"partial":   func(s []activitySeries) []activitySeries { s[2].Values = nil; return s },
		"unaligned": func(s []activitySeries) []activitySeries { s[2] = activityFixture(now.Add(-time.Second))[2]; return s },
		"stale":     func([]activitySeries) []activitySeries { return activityFixture(now.Add(-90 * time.Second)) },
	} {
		t.Run(name, func(t *testing.T) {
			if _, ok := activitySample(env, change(activityFixture(now)), now); ok {
				t.Fatal("ambiguous sample treated as idle")
			}
		})
	}
}
func TestOutboundActivityNeverSharesCredentialsWithPrometheus(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	series := activityFixture(now)
	series[0].Values[0][1] = json.RawMessage(`"0.2"`)
	extra := activityFixture(now)
	extra[0].Metric["generation"] = "6"
	extra[1].Metric["cluster_id"] = "other"
	extra[2].Metric["environment_id"] = "wrong"
	metrics := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/query" || r.Header.Get("Authorization") != "" || !strings.Contains(r.URL.Query().Get("query"), `cluster_id="cluster"}[60s]`) {
			t.Error("invalid metrics request or credential sent")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": append(series, extra[:3]...)}})
	}))
	defer metrics.Close()
	var sent atomic.Int64
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in gen.ActivityReport
		if r.URL.Path != "/v1/agent/environments/env-7/activity" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer access" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Generation != 7 || in.Requests != 1 || !in.ObservedAt.Equal(now) {
			t.Errorf("incorrect report %+v", in)
		}
		sent.Add(1)
		w.WriteHeader(204)
	}))
	defer api.Close()
	session := &reporterSession{session: controlclient.Session{Pair: gen.TokenPair{ClusterID: "cluster", AccessToken: "access", AccessExpiresAt: time.Now().Add(time.Hour)}}}
	control, err := controlclient.New(api.URL, "cluster", "test", session, true)
	if err != nil {
		t.Fatal(err)
	}
	seconds := int64(600)
	env := gen.Environment{Id: "env-7", ClusterID: "cluster", Phase: "Ready", DesiredState: "Running", Generation: 7, SleepAfterSeconds: &seconds}
	reg := prometheus.NewRegistry()
	a := activityReporter{origin: metrics.URL, cluster: "cluster", control: control, windows: activityWindows(reg), records: func() map[string]gen.Environment { return map[string]gen.Environment{"env-7": env} }}
	if err = a.report(t.Context()); err != nil {
		t.Fatal(err)
	}
	env.ActivityObservedAt = &now
	if err = a.report(t.Context()); err != nil {
		t.Fatal(err)
	}
	if sent.Load() != 1 {
		t.Fatalf("got %d activity calls", sent.Load())
	}
	env.Generation++
	if err = a.report(t.Context()); err != nil {
		t.Fatal(err)
	}
	metrics.Close()
	if err = a.report(t.Context()); err == nil {
		t.Fatal("expected a source failure")
	}
	families, err := reg.Gather()
	if err != nil || len(families) != 1 || families[0].GetName() != "heimdall_agent_activity_windows_total" {
		t.Fatal("missing activity metrics", err)
	}
	want := map[string]bool{"reported": true, "unchanged": true, "incomplete": true, "source_error": true}
	for _, sample := range families[0].Metric {
		if len(sample.Label) != 1 || sample.Label[0].GetName() != "result" || !want[sample.Label[0].GetValue()] || sample.Counter.GetValue() != 1 {
			t.Fatalf("unexpected activity metric %v", sample)
		}
		delete(want, sample.Label[0].GetValue())
	}
	if len(want) != 0 {
		t.Fatalf("missing outcomes %v", want)
	}
}
func TestActivityURLIsOnlyAnOperatorOrigin(t *testing.T) {
	for _, origin := range []string{"https://metrics.example.org", "http://untrusted.test", "https://user:password@foo.test", "https://foo.test/path", "https://foo.test?token=x"} {
		doc := "platform: {baseDomain: preview.example.com, gateway: {namespace: internal, name: previews, sectionName: http}}\n" +
			fmt.Sprintf("source:\n  type: api\n  controlPlane: {url: 'https://api.example.org', clusterID: cluster, authSecret: agent, privatePreviewGateway: true, activityPrometheusURL: '%s'}\n", origin)
		_, err := ParseConfig([]byte(doc))
		if (err == nil) != (origin == "https://metrics.example.org") {
			t.Fatalf("unexpected validation %q: %v", origin, err)
		}
	}
}
