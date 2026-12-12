package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/materials"
)

func runMaterialsCLI(args []string) {
	action := "search"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		action = strings.ToLower(strings.TrimSpace(args[0]))
		args = args[1:]
	}

	cat := materials.DefaultCatalog()
	switch action {
	case "stats":
		out := map[string]any{
			"total_materials": cat.Count(),
			"categories":      cat.CategoryCounts(),
		}
		printJSON(out)

	case "search":
		fs := flag.NewFlagSet("materials search", flag.ExitOnError)
		query := fs.String("query", "", "Free-text search query")
		category := fs.String("category", "", "Category filter (aluminum|titanium|superalloy|steel|composite|core|ceramic_tps|ram_stealth|polymer_elastomer|copper_refractory|fastener_bearing)")
		minTemp := fs.Float64("min-temp-k", 0, "Minimum max service temperature (K)")
		maxDens := fs.Float64("max-density", 0, "Maximum density (kg/m^3)")
		limit := fs.Int("limit", 25, "Maximum results (0 for all)")
		_ = fs.Parse(args)

		hits := cat.Search(*query, materials.Category(*category), *minTemp, *maxDens, *limit)
		printJSON(map[string]any{
			"total_catalog": cat.Count(),
			"count":         len(hits),
			"materials":     hits,
		})

	case "get":
		fs := flag.NewFlagSet("materials get", flag.ExitOnError)
		id := fs.String("id", "", "Exact material ID (e.g. al_7075_t6)")
		tempK := fs.Float64("temp-k", 293.0, "Temperature (K) for derated strength evaluation")
		_ = fs.Parse(args)
		if strings.TrimSpace(*id) == "" {
			fatalf("materials get requires --id")
		}
		m, ok := cat.ByID(*id)
		if !ok {
			fatalf("unknown material id %q", *id)
		}
		factor := m.StrengthFactorAtTemp(*tempK)
		printJSON(map[string]any{
			"material":             m,
			"eval_temp_k":          *tempK,
			"derating_factor":      factor,
			"derated_yield_mpa":    m.YieldStrengthMPa * factor,
			"derated_ultimate_mpa": m.UltimateStrengthMPa * factor,
		})

	case "import":
		fs := flag.NewFlagSet("materials import", flag.ExitOnError)
		file := fs.String("file", "", "Path to MatML (.xml/.matml), FreeCAD (.FCMat), CSV (.csv), or JSON (.json)")
		format := fs.String("format", "auto", "Format override (auto|matml|fcmat|csv|json)")
		_ = fs.Parse(args)
		if strings.TrimSpace(*file) == "" {
			fatalf("materials import requires --file")
		}
		mats, err := materials.ImportFile(*file, *format)
		if err != nil {
			fatalf("materials import: %v", err)
		}
		for _, m := range mats {
			if err := cat.Register(m); err != nil {
				fatalf("register %q: %v", m.ID, err)
			}
		}
		printJSON(map[string]any{
			"imported_count":  len(mats),
			"imported":        mats,
			"total_materials": cat.Count(),
		})

	case "export":
		fs := flag.NewFlagSet("materials export", flag.ExitOnError)
		format := fs.String("format", "json", "Export format (json|csv)")
		category := fs.String("category", "", "Optional category filter")
		query := fs.String("query", "", "Optional search query")
		outPath := fs.String("out", "", "Output file path (stdout if omitted)")
		_ = fs.Parse(args)

		mats := cat.Search(*query, materials.Category(*category), 0, 0, 0)
		var buf bytes.Buffer
		var err error
		switch strings.ToLower(*format) {
		case "csv":
			err = materials.ExportCSV(&buf, mats)
		default:
			err = materials.ExportJSON(&buf, mats)
		}
		if err != nil {
			fatalf("materials export: %v", err)
		}
		if *outPath != "" {
			if err := os.WriteFile(*outPath, buf.Bytes(), 0o644); err != nil {
				fatalf("write %s: %v", *outPath, err)
			}
			fmt.Printf("exported %d materials to %s (%d bytes)\n", len(mats), *outPath, buf.Len())
			return
		}
		fmt.Print(buf.String())

	default:
		fatalf("unknown materials subcommand %q (expected search|get|import|export|stats)", action)
	}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		fatalf("encode json: %v", err)
	}
}
