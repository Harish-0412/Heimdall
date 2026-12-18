package controlapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/heimdall-dev/heimdall/internal/controlapi/gen"
	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/heimdall-dev/heimdall/internal/usage"
)

func (s *Server) GetUsage(w http.ResponseWriter, r *http.Request, params gen.GetUsageParams) {
	if !s.allow(w, r, "admin", "member", "viewer") {
		return
	}
	var month string
	if params.Month != nil {
		month = *params.Month
		if _, err := time.Parse("2006-01", month); err != nil || len(r.URL.Query()["month"]) != 1 {
			s.err(w, r, usage.ErrInvalidMonth)
			return
		}
	}
	report, err := s.repo.GetUsage(r.Context(), principal(r), month)
	if err != nil {
		s.err(w, r, err)
		return
	}
	s.json(w, 200, report)
}

func (s *Server) GetBudget(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "admin", "member", "viewer") {
		return
	}
	b, err := s.repo.GetBudget(r.Context(), principal(r))
	if err != nil {
		s.err(w, r, err)
		return
	}
	s.json(w, 200, b)
}

// A PUT always includes every field, including zero prices. Rejecting an
// omitted field prevents a partial client from silently disabling a cap.
func fullBudget(raw json.RawMessage, b *usage.Budget) bool {
	if StrictJSON(raw, b) != nil || !b.Valid() {
		return false
	}
	canonical, err := json.Marshal(*b)
	if err != nil {
		return false
	}
	var want, got any
	return json.Unmarshal(canonical, &want) == nil && json.Unmarshal(raw, &got) == nil && reflect.DeepEqual(want, got)
}

func (s *Server) SetBudget(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "admin") {
		return
	}
	var wire json.RawMessage
	if !s.decode(w, r, &wire) {
		return
	}
	var b usage.Budget
	if !fullBudget(wire, &b) {
		s.err(w, r, usage.ErrInvalidBudget)
		return
	}
	updated, err := s.repo.SetBudget(r.Context(), principal(r), b)
	if errors.Is(err, domain.ErrConflict) {
		s.fail(w, r, 409, "state.version_conflict", "The budget or quotas changed. Refresh usage and review the latest settings before saving again.")
		return
	}
	if err != nil {
		s.err(w, r, err)
		return
	}
	s.json(w, 200, updated)
}
