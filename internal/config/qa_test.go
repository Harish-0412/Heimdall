package config

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const qaRecipe = `
resetCheck:
  service: api
  command: check-before
scenarios:
  - name: catalog
    service: api
    prepare: prepare-private
    verify: verify-private
    steps: [Open the storefront]
    expected: The catalog matches the database
`

func TestScenarioIdentityAndPublicInstructions(t *testing.T) {
	cfg, d := load(t, minimalValid+qaRecipe)
	if cfg == nil {
		t.Fatal(d)
	}
	q, ok := cfg.Scenario("catalog")
	if !ok || q.Timeout.Std() != 2*time.Minute || cfg.ResetCheck.Timeout != q.Timeout {
		t.Fatal("missing scenario or deadlines")
	}
	info := cfg.ScenarioCatalog()[0]
	if !info.HasSetup || len(info.Digest) != 64 || info.Name != "catalog" || info.Digest != q.Info().Digest {
		t.Fatalf("invalid catalog %+v", info)
	}
	b, _ := json.Marshal(info)
	if strings.Contains(string(b), "private") || !strings.Contains(string(b), "Open the storefront") {
		t.Errorf("wrong metadata: %s", b)
	}
	explicit, d := load(t, minimalValid+qaRecipe+"    timeout: 120s\n")
	if explicit == nil || explicit.Scenarios[0].Info().Digest != info.Digest {
		t.Fatalf("equivalent deadline changed digest: %v", d)
	}
	for _, change := range []func(*Scenario){
		func(s *Scenario) { s.Verify += " v2" }, func(s *Scenario) { s.Prepare = "" }, func(s *Scenario) { s.Timeout = Duration(time.Minute) }, func(s *Scenario) { s.Steps = []string{"Reload"} }, func(s *Scenario) { s.Expected = "different" },
	} {
		updated := q
		change(&updated)
		if updated.Info().Digest == info.Digest {
			t.Fatal("changed recipe did not change fingerprint")
		}
	}
	legacy, _ := load(t, minimalValid)
	old, _ := json.Marshal(legacy)
	if strings.Contains(string(old), "ResetCheck") || strings.Contains(string(old), "Scenarios") {
		t.Fatalf("changed legacy deployment digest: %s", old)
	}
}

func TestRejectInvalidQARecipes(t *testing.T) {
	many := "scenarios:\n"
	for i := 0; i <= MaxScenarios; i++ {
		many += fmt.Sprintf("  - {name: check-%d, service: api, verify: check, steps: [Open], expected: OK}\n", i)
	}
	cases := map[string]string{
		"unknown service":       strings.Replace(qaRecipe, "service: api", "service: worker", 1),
		"name":                  strings.Replace(qaRecipe, "name: catalog", "name: Catalog", 1),
		"duplicate":             qaRecipe + "  - {name: catalog, service: api, verify: test, steps: [Open], expected: Works}\n",
		"unknown field":         qaRecipe + "    args: [unsafe]\n",
		"blank check":           strings.Replace(qaRecipe, "check-before", "'  '", 1),
		"blank setup":           strings.Replace(qaRecipe, "prepare-private", "'  '", 1),
		"no verification":       strings.Replace(qaRecipe, "verify-private", "''", 1),
		"no instructions":       strings.Replace(qaRecipe, "[Open the storefront]", "[]", 1),
		"blank instruction":     strings.Replace(qaRecipe, "[Open the storefront]", "['   ']", 1),
		"long command":          strings.Replace(qaRecipe, "verify-private", strings.Repeat("a", maxCommand+1), 1),
		"long outcome":          strings.Replace(qaRecipe, "The catalog matches the database", strings.Repeat("a", maxInstruction+1), 1),
		"timeout too long":      qaRecipe + "    timeout: 601s\n",
		"fractional deadline":   qaRecipe + "    timeout: 1.5s\n",
		"missing check value":   "resetCheck: null\n",
		"missing catalog value": "scenarios: null\n",
		"too many":              many,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if cfg, d := load(t, minimalValid+src); cfg != nil || !d.HasErrors() {
				t.Fatalf("accepted %s: %+v", name, d)
			}
		})
	}
}
