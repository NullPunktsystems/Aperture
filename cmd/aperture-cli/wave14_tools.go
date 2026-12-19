package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

func dispatchWave14StudioCLI(ctx context.Context, sub string, args []string, stdout, stderr io.Writer) (int, bool) {
	switch sub {
	case "trade_study_run":
		fs := flag.NewFlagSet("trade_study_run", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		xParam := fs.String("axis-x", "half_span_m", "X sweep parameter")
		xMin := fs.Float64("axis-x-min", 0, "X sweep min (0 = auto scale)")
		xMax := fs.Float64("axis-x-max", 0, "X sweep max (0 = auto scale)")
		xSteps := fs.Int("axis-x-steps", 3, "X sweep steps (2..15)")
		yParam := fs.String("axis-y", "", "Optional Y sweep parameter for 2D carpet plot")
		yMin := fs.Float64("axis-y-min", 0, "Y sweep min")
		yMax := fs.Float64("axis-y-max", 0, "Y sweep max")
		ySteps := fs.Int("axis-y-steps", 3, "Y sweep steps (2..15)")
		mach := fs.Float64("mach", 0.20, "Freestream Mach number")
		alt := fs.Float64("alt", 1500.0, "Altitude (m)")
		alpha := fs.Float64("alpha", 4.0, "Angle of attack (deg)")
		format := fs.String("format", "json", "Output format (json|csv)")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		m := map[string]any{
			"axis_x_param": *xParam,
			"axis_x_steps": *xSteps,
			"flight_mach":  *mach,
			"altitude_m":   *alt,
			"alpha_deg":    *alpha,
			"format":       *format,
		}
		if *xMin != 0 || *xMax != 0 {
			m["axis_x_min"] = *xMin
			m["axis_x_max"] = *xMax
		}
		if strings.TrimSpace(*yParam) != "" {
			m["axis_y_param"] = *yParam
			m["axis_y_steps"] = *ySteps
			if *yMin != 0 || *yMax != 0 {
				m["axis_y_min"] = *yMin
				m["axis_y_max"] = *yMax
			}
		}
		return execAndPrint(ctx, *proj, *ref, "trade_study_run", m, stdout, stderr), true

	case "equations_list":
		fs := flag.NewFlagSet("equations_list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		return execAndPrint(ctx, *proj, *ref, "equations_list", map[string]any{}, stdout, stderr), true

	case "equations_set":
		fs := flag.NewFlagSet("equations_set", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		name := fs.String("name", "", "Variable or equation name")
		val := fs.Float64("value", 0, "Numeric value for independent variable")
		expr := fs.String("expr", "", "Derived formula expression")
		bind := fs.String("bind", "", "Optional canonical target path")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		payload := map[string]any{"name": *name}
		if strings.TrimSpace(*expr) != "" {
			payload["expr"] = *expr
		} else {
			payload["value"] = *val
		}
		if strings.TrimSpace(*bind) != "" {
			payload["bind_target"] = *bind
		}
		return execAndPrint(ctx, *proj, *ref, "equations_set", payload, stdout, stderr), true

	case "equations_eval":
		fs := flag.NewFlagSet("equations_eval", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		apply := fs.Bool("apply", false, "Apply bound parameters to active model")
		seed := fs.Bool("seed", true, "Seed baseline variables from active model")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		return execAndPrint(ctx, *proj, *ref, "equations_eval", map[string]any{
			"apply":           *apply,
			"seed_from_model": *seed,
		}, stdout, stderr), true

	case "script_execute":
		fs := flag.NewFlagSet("script_execute", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		src := fs.String("source", "", "Inline Aperture script source")
		file := fs.String("file", "", "Path to Aperture script file")
		format := fs.String("format", "json", "Output format (json|csv)")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		scriptSrc := strings.TrimSpace(*src)
		if scriptSrc == "" && strings.TrimSpace(*file) != "" {
			raw, err := os.ReadFile(strings.TrimSpace(*file))
			if err != nil {
				fmt.Fprintf(stderr, "script_execute: read file: %v\n", err)
				return 1, true
			}
			scriptSrc = string(raw)
		}
		return execAndPrint(ctx, *proj, *ref, "script_execute", map[string]any{
			"source": scriptSrc,
			"format": *format,
		}, stdout, stderr), true

	case "montecarlo_run":
		fs := flag.NewFlagSet("montecarlo_run", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		samples := fs.Int("samples", 16, "Number of Monte Carlo samples (4..512)")
		seed := fs.Int("seed", 42, "Deterministic PRNG seed")
		alt := fs.Float64("alt", 300.0, "Cruise altitude (m)")
		tas := fs.Float64("tas", 35.0, "Cruise true airspeed (m/s)")
		duration := fs.Float64("duration", 60.0, "Flight time (s)")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		return execAndPrint(ctx, *proj, *ref, "montecarlo_run", map[string]any{
			"num_samples":   *samples,
			"seed":          *seed,
			"cruise_alt_m":  *alt,
			"cruise_tas_ms": *tas,
			"flight_time_s": *duration,
		}, stdout, stderr), true

	case "report_export":
		fs := flag.NewFlagSet("report_export", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "c172", "Reference aircraft if --project omitted")
		format := fs.String("format", "markdown", "Report format (markdown|json|csv)")
		out := fs.String("out", "", "Optional output path")
		mach := fs.Float64("mach", 0.20, "Evaluation Mach")
		alt := fs.Float64("alt", 1500.0, "Evaluation altitude (m)")
		alpha := fs.Float64("alpha", 4.0, "Evaluation angle of attack (deg)")
		if err := fs.Parse(args); err != nil {
			return 2, true
		}
		return execAndPrint(ctx, *proj, *ref, "report_export", map[string]any{
			"format":      *format,
			"output_path": *out,
			"mach":        *mach,
			"altitude_m":  *alt,
			"alpha_deg":   *alpha,
		}, stdout, stderr), true
	}
	return 0, false
}
