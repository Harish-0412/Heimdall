package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	MaxScenarios     = 16
	maxScenarioSteps = 12
	maxInstruction   = 384
	maxCommand       = 2048
)

// ResetCheck is executed with the service image, against live preview data,
// after all managed stores have been restored and before any app can write.
type ResetCheck struct {
	Service string   `yaml:"service"`
	Command string   `yaml:"command"`
	Timeout Duration `yaml:"timeout"`
}

type Scenario struct {
	Name     string   `yaml:"name"`
	Service  string   `yaml:"service"`
	Prepare  string   `yaml:"prepare"`
	Verify   string   `yaml:"verify"`
	Steps    []string `yaml:"steps"`
	Expected string   `yaml:"expected"`
	Timeout  Duration `yaml:"timeout"`
}

// ScenarioInfo is safe to put in the review UI and event history without
// distributing command strings or credentials.
type ScenarioInfo struct {
	Name     string   `json:"name"`
	Digest   string   `json:"digest"`
	Steps    []string `json:"steps"`
	Expected string   `json:"expected"`
	HasSetup bool     `json:"hasSetup"`
}

func (q Scenario) Info() ScenarioInfo {
	b, _ := json.Marshal(q)
	sum := sha256.Sum256(b)
	return ScenarioInfo{q.Name, hex.EncodeToString(sum[:]), q.Steps, q.Expected, q.Prepare != ""}
}

func (c *Config) ScenarioCatalog() []ScenarioInfo {
	out := make([]ScenarioInfo, 0, len(c.Scenarios))
	for _, q := range c.Scenarios {
		out = append(out, q.Info())
	}
	return out
}

func ValidScenarioName(name string) bool { return nameRE.MatchString(name) }

func (c *Config) Scenario(name string) (Scenario, bool) {
	for _, q := range c.Scenarios {
		if q.Name == name {
			return q, true
		}
	}
	return Scenario{}, false
}

func (v *validator) qa() {
	job := func(path, service string, timeout Duration) {
		if _, ok := v.cfg.Services[service]; !ok {
			v.errorf("qa.service.unknown", path+".service", "", "select an existing service image")
		}
		d := timeout.Std()
		if d != 0 && (d < time.Second || d > 10*time.Minute || d%time.Second != 0) {
			v.errorf("qa.timeout.out_of_range", path+".timeout", "", "use whole seconds between 1s and 10m")
		}
	}
	text := func(path, value string, limit int) {
		if strings.TrimSpace(value) == "" || len(value) > limit || strings.ContainsRune(value, 0) {
			v.errorf("qa.text.invalid", path, "", "%s must contain non-blank text, at most %d bytes, without NUL", path, limit)
		}
	}
	if check := v.cfg.ResetCheck; check != nil {
		job("resetCheck", check.Service, check.Timeout)
		text("resetCheck.command", check.Command, maxCommand)
	}
	if len(v.cfg.Scenarios) > MaxScenarios {
		v.errorf("qa.too_many", "scenarios", "", "at most %d scenarios are allowed", MaxScenarios)
	}
	seen := map[string]bool{}
	for i, q := range v.cfg.Scenarios {
		path := fmt.Sprintf("scenarios[%d]", i)
		if !nameRE.MatchString(q.Name) || seen[q.Name] {
			v.errorf("qa.name.invalid", path+".name", "", "use a unique lowercase scenario name with letters, digits and hyphens")
		}
		seen[q.Name] = true
		job(path, q.Service, q.Timeout)
		if q.Prepare != "" {
			text(path+".prepare", q.Prepare, maxCommand)
		}
		text(path+".verify", q.Verify, maxCommand)
		text(path+".expected", q.Expected, maxInstruction)
		if len(q.Steps) == 0 || len(q.Steps) > maxScenarioSteps {
			v.errorf("qa.steps.invalid", path+".steps", "", "provide 1 to %d manual steps", maxScenarioSteps)
		}
		for n, step := range q.Steps {
			text(fmt.Sprintf("%s.steps[%d]", path, n), step, maxInstruction)
		}
	}
}
