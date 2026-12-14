package store

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/heimdall-dev/heimdall/internal/domain"
	"github.com/jackc/pgx/v5"
)

func resetRequest(ctx context.Context, tx pgx.Tx, p domain.Principal, e domain.Environment, name string) (domain.ResetRequest, error) {
	req := domain.ResetRequest{Actor: p.ActorID, Nonce: e.ResetNonce + 1}
	policy, err := getPolicy(ctx, tx, p)
	if err != nil {
		return req, err
	}
	plan := e.ResetPlan(policy)
	if plan == nil {
		if name != "" {
			return req, domain.ErrInvalidScenario
		}
		// Older metadata-only rows cannot advertise any QA coverage. The
		// controller still has to validate and match the actual deployment.
		s := e.ResetSpec()
		if s.Config.SHA256 != "" {
			return req, domain.ErrInvalidTransition
		}
		req.Inputs = domain.ResetInputs{Commit: e.Commit, DeploymentGeneration: s.DeploymentGeneration, Images: map[string]string{}, Dependencies: []string{}}
		return req, nil
	}
	req.Inputs = plan.Inputs
	if name != "" {
		req.Scenario = plan.Select(name)
		if req.Scenario == nil {
			return req, domain.ErrInvalidScenario
		}
	}
	return req, nil
}

// A rerun on a newer commit is allowed only if the selected recipe is
// unchanged. The caller can always request the new definition as a fresh run.
func checkReplay(ctx context.Context, tx pgx.Tx, e domain.Environment, generation int64, request domain.ResetRequest) error {
	if generation < 1 || generation > e.Generation || request.Scenario == nil {
		return domain.ErrInvalidScenario
	}
	var data json.RawMessage
	err := tx.QueryRow(ctx, `SELECT payload->'request' FROM heimdall.events WHERE environment_id=$1 AND generation=$2 AND kind='environment.reset' AND payload ? 'request'`, e.ID, generation).Scan(&data)
	if err != nil {
		return translate(err)
	}
	var prior domain.ResetRequest
	if json.Unmarshal(data, &prior) != nil || prior.Scenario == nil || prior.Scenario.Name != request.Scenario.Name || prior.Scenario.Digest != request.Scenario.Digest {
		return domain.ErrInvalidScenario
	}
	return nil
}

type resetProjection struct {
	LastReset *struct {
		Generation, DeploymentGeneration, ResetNonce int64
		DeploymentDigest, ScenarioDigest             string
		StartedAt, CompletedAt                       time.Time
		Steps                                        []domain.RunStep
	}
	DeployedGeneration, CompletedResetNonce int64
	Operation                               struct {
		Type, Result           string
		Generation, ResetNonce int64
		StartedAt, CompletedAt *time.Time
	}
	Steps     []domain.RunStep
	LastError struct{ Code string }
}

func resetSucceeded(data json.RawMessage, generation int64, req domain.ResetRequest) bool {
	var st resetProjection
	if json.Unmarshal(data, &st) != nil || st.DeployedGeneration != generation || st.CompletedResetNonce != req.Nonce ||
		st.Operation.Generation != generation || st.Operation.Result != "Succeeded" {
		return false
	}
	if (st.Operation.Type != "Reset" || st.Operation.ResetNonce != req.Nonce) && st.Operation.Type != "Apply" {
		return false
	}
	receipt := st.LastReset
	var scenarioDigest string
	if req.Scenario != nil {
		scenarioDigest = req.Scenario.Digest
	}
	if receipt == nil || receipt.Generation != generation || receipt.ResetNonce != req.Nonce ||
		receipt.DeploymentGeneration != req.Inputs.DeploymentGeneration || receipt.ScenarioDigest != scenarioDigest ||
		len(receipt.DeploymentDigest) != 64 || receipt.StartedAt.IsZero() || receipt.CompletedAt.Before(receipt.StartedAt) {
		return false
	}
	if _, err := hex.DecodeString(receipt.DeploymentDigest); err != nil {
		return false
	}
	expected := req.RequiredSteps()
	if len(receipt.Steps) != len(expected) {
		return false
	}
	for i, s := range receipt.Steps {
		if s.Name != expected[i] || s.State != "succeeded" || s.Code != "" || s.DurationSeconds < 0 {
			return false
		}
	}
	return true
}

// Gate the first Ready on evidence for this exact request. Later health or
// repair reports must not replace that evidence.
func validateResetReceipt(ctx context.Context, tx pgx.Tx, e domain.Environment, status json.RawMessage) error {
	var request json.RawMessage
	var accepted bool
	err := tx.QueryRow(ctx, `SELECT r.payload->'request', EXISTS(
 SELECT 1 FROM heimdall.events s WHERE s.environment_id=r.environment_id AND s.generation=r.generation
 AND s.kind='status' AND s.payload->>'phase'='Ready')
 FROM heimdall.events r WHERE r.environment_id=$1 AND r.generation=$2 AND r.kind='environment.reset' AND r.payload ? 'request'`, e.ID, e.Generation).Scan(&request, &accepted)
	if err != nil {
		return err
	}
	if accepted {
		return nil
	}
	var req domain.ResetRequest
	if json.Unmarshal(request, &req) != nil || req.Nonce != e.ResetNonce || !resetSucceeded(status, e.Generation, req) {
		return domain.ErrInvalidTransition
	}
	return nil
}

// ResetRuns uses immutable request events and the first successful receipt
// (or most recent progress/failure). An old link never resolves to the newest
// run. Reads see a consistent version and plan alongside the history.
func (s *Store) ResetRuns(ctx context.Context, p domain.Principal, id string, generation int64) (domain.ResetHistory, error) {
	history := domain.ResetHistory{Items: []domain.ResetRun{}}
	if p.Role != "viewer" && p.Role != "member" && p.Role != "admin" {
		return history, domain.ErrForbidden
	}
	tx, err := s.beginOptions(ctx, p, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return history, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	e, err := getEnvironment(ctx, tx, id, false)
	if err != nil {
		return history, err
	}
	policy, err := getPolicy(ctx, tx, p)
	if err != nil {
		return history, err
	}
	history.Generation, history.Version = e.Generation, e.Version
	if e.BuildState == "ready" && e.DesiredState == "Running" {
		history.Plan = e.ResetPlan(policy)
	}
	rows, err := tx.Query(ctx, `SELECT r.generation,r.payload->'request',r.created_at,
 COALESCE(s.created_at,r.created_at),COALESCE(s.payload->>'phase','Resetting'),s.payload->'status'
 FROM (
   SELECT generation,payload,created_at,environment_id,id FROM heimdall.events
   WHERE environment_id=$1 AND kind='environment.reset' AND payload ? 'request'
   AND ($2::bigint=0 OR generation=$2) ORDER BY id DESC LIMIT 25
 ) r LEFT JOIN LATERAL (
   SELECT payload,created_at FROM heimdall.events
   WHERE environment_id=r.environment_id AND generation=r.generation AND kind='status' AND id>r.id
   AND payload->>'phase' IN ('Ready','Failed','Resetting')
   ORDER BY CASE WHEN payload->>'phase'='Ready' THEN id END ASC NULLS LAST,id DESC LIMIT 1
 ) s ON TRUE ORDER BY r.id DESC`, id, generation)
	if err != nil {
		return history, err
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.ResetRun
		var req, status json.RawMessage
		if err = rows.Scan(&item.Generation, &req, &item.RequestedAt, &item.UpdatedAt, &item.Phase, &status); err != nil {
			return history, err
		}
		if err = json.Unmarshal(req, &item.Request); err != nil {
			return history, err
		}
		var st resetProjection
		if len(status) > 0 {
			if err = json.Unmarshal(status, &st); err != nil {
				return history, err
			}
		}
		if receipt := st.LastReset; item.Phase == "Ready" && receipt != nil && receipt.Generation == item.Generation && receipt.ResetNonce == item.Request.Nonce {
			st.Steps = receipt.Steps
			item.DeploymentDigest = receipt.DeploymentDigest
			item.StartedAt, item.CompletedAt = &receipt.StartedAt, &receipt.CompletedAt
		}
		if op := st.Operation; item.Phase != "Ready" && op.Type == "Reset" && op.Generation == item.Generation && op.ResetNonce == item.Request.Nonce {
			item.StartedAt = op.StartedAt
			if item.Phase == "Failed" && op.Result == "Failed" {
				item.CompletedAt = op.CompletedAt
			}
		}
		item.Steps = append([]domain.RunStep{}, st.Steps...)
		if item.Phase == "Failed" {
			item.Code = st.LastError.Code
		}
		if item.Phase == "Resetting" && item.Generation != e.Generation {
			item.Phase = "Superseded"
		}
		history.Items = append(history.Items, item)
	}
	if err = rows.Err(); err != nil {
		return history, err
	}
	if generation > 0 && len(history.Items) == 0 {
		return history, domain.ErrNotFound
	}
	return history, nil
}
