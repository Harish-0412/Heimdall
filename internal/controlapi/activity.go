package controlapi

import (
	"net/http"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
)

// PushActivity deliberately distinguishes an omitted or null counter from an
// explicit zero. Incomplete telemetry must never stop a customer workload.
func (s *Server) PushActivity(w http.ResponseWriter, r *http.Request, id string) {
	if !s.allow(w, r, "agent") {
		return
	}
	var wire struct {
		Generation int64     `json:"generation"`
		ObservedAt time.Time `json:"observedAt"`
		Requests   *int64    `json:"requests"`
		InFlight   *int64    `json:"inFlight"`
		ActiveJobs *int64    `json:"activeJobs"`
		QueueDepth *int64    `json:"queueDepth"`
	}
	if !s.decode(w, r, &wire) {
		return
	}
	if wire.Requests == nil || wire.InFlight == nil || wire.ActiveJobs == nil || wire.QueueDepth == nil {
		s.err(w, r, domain.ErrActivity)
		return
	}
	a := domain.Activity{Generation: wire.Generation, ObservedAt: wire.ObservedAt, Requests: *wire.Requests, InFlight: *wire.InFlight, ActiveJobs: *wire.ActiveJobs, QueueDepth: *wire.QueueDepth}
	if !a.Valid() {
		s.err(w, r, domain.ErrActivity)
		return
	}
	if err := s.repo.ReportActivity(r.Context(), principal(r), id, a); err != nil {
		s.err(w, r, err)
		return
	}
	s.json(w, 204, nil)
}
