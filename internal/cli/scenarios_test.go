package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/heimdall-dev/heimdall/internal/api/v1alpha1"
	"github.com/heimdall-dev/heimdall/internal/config"
	"github.com/heimdall-dev/heimdall/internal/strictyaml"
)

func TestScenariosAndManifest(t *testing.T) {
	code, out, stderr := run("scenarios", example, "--format", "json")
	var catalog struct {
		Scenarios     []config.ScenarioInfo
		BaselineCheck bool
		Dependencies  []string
		SmokeTests    int
	}
	if code != ExitOK || json.Unmarshal([]byte(out), &catalog) != nil || len(catalog.Scenarios) != 2 || !catalog.BaselineCheck || len(catalog.Dependencies) != 3 || catalog.SmokeTests != 2 || strings.Contains(out, "src/qa.js") {
		t.Fatalf("invalid scenario catalog %s %s", out, stderr)
	}
	if code, out, _ := run("scenarios", example); code != ExitOK || !strings.Contains(out, "order-validation") || !strings.Contains(out, "Expected result") {
		t.Fatal(out)
	}
	if code, _, _ := run("scenarios", "--format", "yaml"); code != ExitUsage {
		t.Fatal("bad format accepted")
	}
	args := append(append([]string{}, fixedManifest...), example, "--scenario", "catalog-cache")
	code, out, stderr = run(args...)
	var pe v1alpha1.PreviewEnvironment
	if code != ExitOK || strictyaml.Unmarshal([]byte(out), &pe) != nil || pe.Spec.Scenario != "catalog-cache" || pe.Spec.ResetNonce != 2 || pe.Spec.DeploymentGeneration != 0 {
		t.Fatalf("manifest %s", stderr)
	}
	for _, flags := range [][]string{{"--reset-nonce", "0"}, {"--scenario", "other"}, {"--destroyed"}} {
		if code, _, _ := run(append(args, flags...)...); code != ExitInvalid {
			t.Errorf("accepted %v", flags)
		}
	}
	if code, _, _ := run("down", "--scenario", "catalog-cache"); code != ExitUsage {
		t.Fatal("wrong command accepted a scenario")
	}
}
