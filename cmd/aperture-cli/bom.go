package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/bom"
	cadbom "github.com/NullPunktsystems/Gongjang-core/pkg/cad/bom"
)

func runBOMCLI(ctx context.Context, args []string) {
	fs := flag.NewFlagSet("bom", flag.ExitOnError)
	proj := fs.String("project", "", "Path to .aperture project file or workspace directory")
	ref := fs.String("ref", "arrow-x1", "Reference aircraft if --project omitted (arrow-x1|5thgen|f16_tp1538|c172|b747_100|hale_uav)")
	format := fs.String("format", "json", "Output format: json|csv|md")
	_ = fs.Parse(args)

	ac, _, _ := loadVideoTarget(ctx, *proj, *ref)
	report, err := bom.BuildAircraftCoreBOM(ac)
	if err != nil {
		fatalf("bom: %v", err)
	}

	switch strings.ToLower(strings.TrimSpace(*format)) {
	case "", "json":
		raw, err := cadbom.FormatJSON(report)
		if err != nil {
			fatalf("bom format json: %v", err)
		}
		_, _ = os.Stdout.Write(raw)
	case "csv":
		fmt.Print(cadbom.FormatCSV(report))
	case "md", "markdown":
		fmt.Print(cadbom.FormatMarkdown(report))
	default:
		fatalf("bom: unsupported format %q (expected json|csv|md)", *format)
	}
}
