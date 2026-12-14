package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/heimdall-dev/heimdall/internal/config"
)

func runScenarios(args []string, out, stderr io.Writer) int {
	fs := flag.NewFlagSet("scenarios", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "text", "output format: text or json")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return ExitOK
	}
	if err != nil || len(pos) > 1 || (*format != "text" && *format != "json") {
		fs.Usage()
		return ExitUsage
	}
	file := defaultConfigFile
	if len(pos) == 1 {
		file = pos[0]
	}
	cfg, code := loadConfig(file, config.DefaultPolicy(), stderr)
	if cfg == nil {
		return code
	}
	scenarios := cfg.ScenarioCatalog()
	deps := append([]string{}, cfg.EnabledDependencies()...)
	if *format == "json" {
		err = json.NewEncoder(out).Encode(map[string]any{"dependencies": deps, "baselineCheck": cfg.ResetCheck != nil, "smokeTests": len(cfg.SmokeTests), "scenarios": scenarios})
	} else {
		coverage := strings.Join(deps, ", ")
		if coverage == "" {
			coverage = "no managed data stores"
		}
		_, err = fmt.Fprintf(out, "Reset covers %s · baseline check %t · smoke tests %d\n", coverage, cfg.ResetCheck != nil, len(cfg.SmokeTests))
		if len(scenarios) == 0 && err == nil {
			_, err = fmt.Fprintln(out, "No QA scenarios declared.")
		}
		for _, s := range scenarios {
			if err == nil {
				err = writeScenario(out, s)
			}
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, "heimdall:", err)
		return ExitUsage
	}
	return ExitOK
}

func writeScenario(out io.Writer, s config.ScenarioInfo) error {
	if _, err := fmt.Fprintf(out, "\n%s · %s\n", s.Name, s.Digest); err != nil {
		return err
	}
	for i, step := range s.Steps {
		if _, err := fmt.Fprintf(out, "  %d. %s\n", i+1, step); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintf(out, "  Expected result — %s\n", s.Expected)
	return err
}
