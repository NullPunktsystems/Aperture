package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
)

func runCheckClashCLI(ctx context.Context, args []string) {
	fs := flag.NewFlagSet("check-clash", flag.ExitOnError)
	proj := fs.String("project", "", "Path to .aperture project file or workspace directory")
	ref := fs.String("ref", "arrow-x1", "Reference aircraft if --project omitted (arrow-x1|5thgen|f16_tp1538|c172|b747_100|hale_uav)")
	clearance := fs.Float64("clearance", 5.0, "Minimum required assembly clearance in millimeters")
	human := fs.Bool("human", false, "Print concise human-readable summary instead of JSON")
	_ = fs.Parse(args)

	ac, _, _ := loadVideoTarget(ctx, *proj, *ref)
	report, err := cad.CheckAircraftAssemblyClash(ac, *clearance)
	if err != nil {
		fatalf("check-clash: %v", err)
	}

	if *human {
		status := "PASS"
		if !report.Passed {
			status = "FAIL"
		}
		fmt.Printf("CLASH %s · %d items · %d pairs · %d intersections · %d clearance violations (min %.1f mm)\n",
			status, report.ItemCount, report.PairsChecked,
			report.IntersectionCount, report.ClearanceCount, report.MinClearanceMM)
		return
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(report); err != nil {
		fatalf("encode clash report: %v", err)
	}
}
