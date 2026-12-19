package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
)

func TestWave14StudioCLICommandsParity(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	cases := []struct {
		name     string
		args     []string
		contains string
	}{
		{
			name:     "trade_study_run",
			args:     []string{"trade_study_run", "--ref", "c172", "--axis-x", "half_span_m", "--axis-x-steps", "2", "--axis-y", "sweep_deg", "--axis-y-steps", "2"},
			contains: `"is_2d":true`,
		},
		{
			name:     "equations_list",
			args:     []string{"equations_list", "--ref", "c172"},
			contains: `"default_targets"`,
		},
		{
			name:     "equations_set",
			args:     []string{"equations_set", "--ref", "c172", "--name", "span_target", "--value", "11.5", "--bind", "wings.main.span_m"},
			contains: `"span_target":11.5`,
		},
		{
			name:     "equations_eval",
			args:     []string{"equations_eval", "--ref", "c172", "--seed"},
			contains: `"revision_id"`,
		},
		{
			name:     "script_execute",
			args:     []string{"script_execute", "--ref", "c172", "--source", "sweep alpha_deg from 0 to 4 step 2 {\n run aero(mach=0.18, alpha=alpha_deg, alt=1000)\n record\n}"},
			contains: `"rows"`,
		},
		{
			name:     "montecarlo_run",
			args:     []string{"montecarlo_run", "--ref", "c172", "--samples", "8", "--seed", "42"},
			contains: `"seed":42`,
		},
		{
			name:     "report_export",
			args:     []string{"report_export", "--ref", "c172", "--format", "json"},
			contains: `"l_over_d"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var outBuf, errBuf bytes.Buffer
			code := dispatchCLI(context.Background(), tc.args, &outBuf, &errBuf)
			if code != 0 {
				t.Fatalf("CLI %s failed (exit=%d): stderr=%s", tc.name, code, errBuf.String())
			}
			if !strings.Contains(outBuf.String(), tc.contains) {
				t.Fatalf("CLI %s output missing %q:\n%s", tc.name, tc.contains, outBuf.String())
			}
		})
	}

	// Verify Free-Eval blocks batch CLI subcommands cleanly.
	evalgate.EnforceInTests(true)
	var outBuf, errBuf bytes.Buffer
	if code := dispatchCLI(context.Background(), []string{"report_export", "--ref", "c172"}, &outBuf, &errBuf); code == 0 {
		t.Fatalf("expected Free-Eval to block report_export CLI")
	}
}
