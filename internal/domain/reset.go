package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/heimdall-dev/heimdall/internal/config"
)

// ResetInputs is a bounded description of the deployment. Only digest
// components of image references are needed to compare runs.
type ResetInputs struct {
	DeploymentGeneration int64             `json:"deploymentGeneration"`
	Commit               string            `json:"commit"`
	ConfigDigest         string            `json:"configDigest"`
	SeedDigest           string            `json:"seedDigest,omitempty"`
	Images               map[string]string `json:"images"`
	Dependencies         []string          `json:"dependencies"`
	BaselineCheck        bool              `json:"baselineCheck"`
	SmokeTests           int               `json:"smokeTests"`
	PublicRoutes         bool              `json:"publicRoutes"`
}

type ResetPlan struct {
	Inputs    ResetInputs           `json:"inputs"`
	Scenarios []config.ScenarioInfo `json:"scenarios"`
}

type ResetRequest struct {
	ReplayOf int64                `json:"replayOf,omitempty"`
	Actor    string               `json:"actor"`
	Nonce    int64                `json:"nonce"`
	Inputs   ResetInputs          `json:"inputs"`
	Scenario *config.ScenarioInfo `json:"scenario,omitempty"`
}

type RunStep struct {
	Name            string     `json:"name"`
	State           string     `json:"state"`
	DurationSeconds int64      `json:"durationSeconds,omitempty"`
	Code            string     `json:"code,omitempty"`
	StartedAt       *time.Time `json:"startedAt,omitempty"`
}

type ResetRun struct {
	DeploymentDigest string       `json:"deploymentDigest,omitempty"`
	StartedAt        *time.Time   `json:"startedAt,omitempty"`
	CompletedAt      *time.Time   `json:"completedAt,omitempty"`
	Generation       int64        `json:"generation"`
	Request          ResetRequest `json:"request"`
	RequestedAt      time.Time    `json:"requestedAt"`
	UpdatedAt        time.Time    `json:"updatedAt"`
	Phase            string       `json:"phase"`
	Code             string       `json:"code,omitempty"`
	Steps            []RunStep    `json:"steps"`
}

type ResetHistory struct {
	Version    int64      `json:"version"`
	Generation int64      `json:"generation"`
	Plan       *ResetPlan `json:"plan,omitempty"`
	Items      []ResetRun `json:"items"`
}

// These fields are sourced from the deployment, never from an action body.
type ResetSpec struct {
	DeploymentGeneration int64
	Resume               bool
	Scenario             string
	Commit               string
	Config               struct{ Inline, SHA256 string }
	Data                 struct{ Approval struct{ SHA256 string } }
	Images               map[string]string
}

func (e Environment) ResetSpec() ResetSpec {
	var s ResetSpec
	_ = json.Unmarshal(e.Spec, &s)
	if s.DeploymentGeneration == 0 {
		s.DeploymentGeneration = e.Generation
	}
	return s
}

// VerifiedConfig parses only the configuration pinned to this commit.
// Reading a deployed configuration never authorizes a new deployment.
func (e Environment) VerifiedConfig(policy config.Policy) *config.Config {
	s := e.ResetSpec()
	sum := sha256.Sum256([]byte(s.Config.Inline))
	if s.Config.Inline == "" || s.Config.SHA256 != hex.EncodeToString(sum[:]) || (s.Commit != "" && s.Commit != e.Commit) {
		return nil
	}
	cfg, _ := config.Load(strings.NewReader(s.Config.Inline), policy)
	return cfg
}

func (e Environment) ResetPlan(policy config.Policy) *ResetPlan {
	s := e.ResetSpec()
	cfg := e.VerifiedConfig(policy)
	if cfg == nil {
		return nil
	}
	inputs := ResetInputs{
		DeploymentGeneration: s.DeploymentGeneration, Commit: e.Commit, ConfigDigest: s.Config.SHA256,
		SeedDigest: s.Data.Approval.SHA256, Images: map[string]string{},
		Dependencies: append([]string{}, cfg.EnabledDependencies()...), BaselineCheck: cfg.ResetCheck != nil,
		SmokeTests: len(cfg.SmokeTests), PublicRoutes: cfg.PrimaryService() != "",
	}
	addImage := func(name, ref string) {
		if resolved := s.Images[name]; resolved != "" {
			ref = resolved
		}
		if _, digest, ok := strings.Cut(ref, "@sha256:"); ok && len(digest) == 64 {
			if _, err := hex.DecodeString(digest); err == nil {
				inputs.Images[name] = digest
			}
		}
	}
	for name, service := range cfg.Services {
		addImage(name, service.Image)
	}
	for name, worker := range cfg.Workers {
		addImage(name, worker.Image)
	}
	return &ResetPlan{Inputs: inputs, Scenarios: cfg.ScenarioCatalog()}
}

func (p ResetPlan) Select(name string) *config.ScenarioInfo {
	for i := range p.Scenarios {
		if p.Scenarios[i].Name == name {
			return &p.Scenarios[i]
		}
	}
	return nil
}

// RequiredSteps mirrors the reset engine's completion contract. A reconnect
// can deliver all results at once. Never infer a passed check from its absence.
func (r ResetRequest) RequiredSteps() []string {
	steps := []string{"preflight", "routes/close", "quiesce"}
	// Config.EnabledDependencies and the renderer both sort by name.
	for _, d := range r.Inputs.Dependencies {
		switch d {
		case config.DepPostgres:
			steps = append(steps, "database")
		case config.DepRedis, config.DepRabbitMQ:
			steps = append(steps, "dependencies/"+d)
		}
	}
	if r.Inputs.BaselineCheck {
		steps = append(steps, "baseline/check")
	}
	if r.Scenario != nil && r.Scenario.HasSetup {
		steps = append(steps, "scenario/prepare")
	}
	steps = append(steps, "resume")
	if r.Inputs.SmokeTests > 0 {
		steps = append(steps, "smoke/reset")
	}
	if r.Scenario != nil {
		steps = append(steps, "scenario/verify")
	}
	if r.Inputs.PublicRoutes {
		steps = append(steps, "routes/open")
	}
	return steps
}
