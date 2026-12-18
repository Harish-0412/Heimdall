package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-logr/logr"
	"github.com/heimdall-dev/heimdall/internal/controlapi/gen"
	"github.com/heimdall-dev/heimdall/internal/controlclient"
	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/prometheus/client_golang/prometheus"
)

// This separate, leader-only loop cannot block desired-state pulls or status
// and log reports. Only the operator can configure its Prometheus origin.
type activityReporter struct {
	origin, cluster string
	control         *controlclient.Client
	records         func() map[string]gen.Environment
	log             logr.Logger
	windows         *prometheus.CounterVec
}

func activityWindows(reg prometheus.Registerer) *prometheus.CounterVec {
	windows := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "heimdall_agent_activity_windows_total",
		Help: "Activity window outcomes per eligible preview. Labels do not identify individual previews.",
	}, []string{"result"})
	reg.MustRegister(windows)
	return windows
}

func (a *activityReporter) count(result string, n int) {
	if a.windows != nil {
		a.windows.WithLabelValues(result).Add(float64(n))
	}
}

func (*activityReporter) NeedLeaderElection() bool { return true }
func (a *activityReporter) Start(ctx context.Context) error {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			cycle, cancel := context.WithTimeout(ctx, 18*time.Second)
			if err := a.report(cycle); err != nil {
				a.log.Error(err, "incomplete preview activity report")
			}
			cancel()
		}
	}
}

type activitySeries struct {
	Metric map[string]string   `json:"metric"`
	Values [][]json.RawMessage `json:"values"`
}

func (a *activityReporter) query(ctx context.Context) ([]activitySeries, error) {
	// Range-vector results retain the actual recording-rule timestamps.
	// Instant-vector evaluation time would make a stalled source look fresh.
	query := "heimdall_preview_activity{cluster_id=" + strconv.Quote(a.cluster) + "}[60s]"
	endpoint := strings.TrimSuffix(a.origin, "/") + "/api/v1/query?query=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid activity endpoint")
	}
	// Never send the control-plane credential to the telemetry provider.
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("activity endpoint unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("activity endpoint rejected the query")
	}
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var result struct {
		Status   string
		Warnings []string
		Data     struct {
			ResultType string
			Result     []activitySeries
		}
	}
	if err != nil || len(data) > limit || json.Unmarshal(data, &result) != nil || result.Status != "success" || len(result.Warnings) > 0 || result.Data.ResultType != "matrix" {
		return nil, errors.New("activity response incomplete, invalid or oversized")
	}
	return result.Data.Result, nil
}

// Each environment needs exactly four aligned, nonnegative signals for the
// current logical generation. Missing or ambiguous series are never zeros.
func activitySample(e gen.Environment, series []activitySeries, now time.Time) (gen.ActivityReport, bool) {
	out := gen.ActivityReport{Generation: e.Generation}
	if len(series) != 4 {
		return out, false
	}
	signals := map[string]*int64{"requests": &out.Requests, "in_flight": &out.InFlight, "active_jobs": &out.ActiveJobs, "queue_depth": &out.QueueDepth}
	for _, s := range series {
		dest, ok := signals[s.Metric["signal"]]
		if !ok || len(s.Values) == 0 {
			return out, false
		}
		delete(signals, s.Metric["signal"])
		point := s.Values[len(s.Values)-1]
		var ts float64
		var raw string
		if len(point) != 2 || json.Unmarshal(point[0], &ts) != nil || json.Unmarshal(point[1], &raw) != nil || ts <= 0 || ts > 1e11 {
			return out, false
		}
		at := time.UnixMilli(int64(math.Round(ts * 1000))).UTC()
		if at.After(now) || now.Sub(at) > domain.ActivityWindow || !out.ObservedAt.IsZero() && !at.Equal(out.ObservedAt) {
			return out, false
		}
		out.ObservedAt = at
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > 1<<53 {
			return out, false
		}
		// Even a fractional positive increase counts as activity.
		*dest = int64(math.Ceil(n))
	}
	return out, true
}

func (a *activityReporter) report(ctx context.Context) error {
	eligible := map[string]gen.Environment{}
	for id, e := range a.records() {
		if e.ClusterID == a.cluster && e.Id == id && e.DesiredState == "Running" && e.Phase == "Ready" && e.SleepAfterSeconds != nil && *e.SleepAfterSeconds > 0 {
			eligible[id] = e
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	series, err := a.query(ctx)
	if err != nil {
		a.count("source_error", len(eligible))
		return err
	}
	grouped := map[string][]activitySeries{}
	for _, s := range series {
		id := s.Metric["environment_id"]
		e, ok := eligible[id]
		if ok && s.Metric["cluster_id"] == a.cluster && s.Metric["generation"] == strconv.FormatInt(e.Generation, 10) {
			grouped[id] = append(grouped[id], s)
		}
	}
	var failures []error
	for id, e := range eligible {
		in, ok := activitySample(e, grouped[id], time.Now())
		if !ok {
			a.count("incomplete", 1)
			continue
		}
		if e.ActivityObservedAt != nil && !in.ObservedAt.After(*e.ActivityObservedAt) {
			a.count("unchanged", 1)
			continue
		}
		if err := a.control.Do(ctx, http.MethodPost, "/v1/agent/environments/"+url.PathEscape(e.Id)+"/activity", in, nil); err != nil {
			a.count("delivery_error", 1)
			failures = append(failures, err)
		} else {
			a.count("reported", 1)
		}
	}
	return errors.Join(failures...)
}
