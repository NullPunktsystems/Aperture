package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
)

func runImportSTEPCLI(args []string) {
	fs := flag.NewFlagSet("import-step", flag.ExitOnError)
	fileFlag := fs.String("file", "", "Path to .step/.stp/.p21 file")
	human := fs.Bool("human", false, "Print concise human-readable summary instead of JSON")
	_ = fs.Parse(args)

	path := strings.TrimSpace(*fileFlag)
	if path == "" && fs.NArg() > 0 {
		path = strings.TrimSpace(fs.Arg(0))
	}
	if path == "" {
		fatalf("usage: aperture-cli import-step [--human] <file.step>")
	}

	summary, err := cad.InspectSTEPFile(path)
	if err != nil {
		fatalf("import-step: %v", err)
	}

	if *human {
		fmt.Printf("STEP %s (%s) · %d entities · %d points · %d solids · %d tris · dims %.3f x %.3f x %.3f m\n",
			summary.Schema, summary.Units, summary.EntityCount, summary.PointCount,
			summary.SolidCount, summary.TriangleCount,
			summary.DimensionsM[0], summary.DimensionsM[1], summary.DimensionsM[2])
		return
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(summary); err != nil {
		fatalf("encode STEP summary: %v", err)
	}
}
