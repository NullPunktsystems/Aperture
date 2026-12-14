//go:build internal_research

package main

import (
	"context"
	"flag"
	"io"
)

func isResearchSubcommand(subcmd string) bool {
	return subcmd == "lidar" || subcmd == "radar"
}

func handleResearchSubcommand(ctx context.Context, subcmd string, args []string, stdout, stderr io.Writer) (bool, int) {
	switch subcmd {
	case "lidar":
		fs := flag.NewFlagSet("lidar", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen", "Reference aircraft if --project omitted (c172|b747_100|f16_tp1538|hale_uav|5thgen)")
		coating := fs.String("coating", "lo_dark_matte", "Optical coating ID (bare_aluminum|ti_6al_4v|matte_primer|carbon_composite|lo_dark_matte|cnt_vantablack_absorber)")
		sensor := fs.String("sensor", "tactical_1064", "LiDAR sensor preset (automotive_905|tactical_1064|eyesafe_1550)")
		weather := fs.String("weather", "clear", "Atmospheric condition (clear|haze|maritime|rain|fog)")
		stepDeg := fs.Float64("step-deg", 15.0, "Azimuth sweep step (deg)")
		elevDeg := fs.Float64("elevation-deg", 0.0, "Look elevation angle (deg)")
		if err := fs.Parse(args); err != nil {
			return true, 2
		}
		return true, execAndPrint(ctx, *proj, *ref, "lidar_stealth_analyze", map[string]any{
			"coating_id":       *coating,
			"sensor_preset":    *sensor,
			"weather":          *weather,
			"azimuth_step_deg": *stepDeg,
			"elevation_deg":    *elevDeg,
		}, stdout, stderr)

	case "radar":
		fs := flag.NewFlagSet("radar", flag.ContinueOnError)
		fs.SetOutput(stderr)
		proj := fs.String("project", "", "Path to .aperture project directory")
		ref := fs.String("ref", "5thgen", "Reference fighter if --project omitted (5thgen|f16|arrow-x1)")
		band := fs.String("band", "X", "Radar band (L|S|C|X|Ku|Ka)")
		alt := fs.Float64("alt", 10000.0, "Combat altitude (m)")
		mach := fs.Float64("mach", 0.90, "Combat Mach number")
		if err := fs.Parse(args); err != nil {
			return true, 2
		}
		refKey := *ref
		if refKey == "f16" {
			refKey = "f16_tp1538"
		} else if refKey == "5thgen" {
			refKey = "5thgen_stealth"
		}
		return true, execAndPrint(ctx, *proj, refKey, "radar_bvr_engagement", map[string]any{
			"band":       *band,
			"altitude_m": *alt,
			"mach":       *mach,
			"apply_ram":  refKey == "5thgen_stealth" || refKey == "arrow-x1",
		}, stdout, stderr)
	}
	return false, 0
}

func researchUsageLines() string {
	return "  radar      Run military LO Stealth RCS, IR, AESA & BVR engagement analysis (--ref=5thgen|f16 --band=X)\n" +
		"  lidar      Run 905/1064/1550 nm LiDAR stealth LCS, BRDF, atmospheric extinction & Pd envelope (--coating, --sensor, --weather)\n"
}
