// Command aperture-datagen generates clean, parallel exact-physics CSV/JSONL
// datasets for training Aperture's pretrained Colab L4 ResNet-MLP neural surrogates.
//
// Usage:
//   aperture-datagen --task=airfoil --samples=12000 --out=airfoil_data.csv
//   aperture-datagen --task=fighter_wing --samples=8000 --out=fighter_wing_data.csv
//   aperture-datagen --task=stealth_rcs --samples=15000 --format=jsonl --out=stealth_rcs.jsonl
//   aperture-datagen --task=propulsion_cycle --samples=15000 --format=jsonl --out=propulsion_cycle.jsonl
//   aperture-datagen --task=fbw_autotuner --samples=12000 --format=jsonl --out=fbw_autotuner.jsonl
//   aperture-datagen --task=structures_flutter --samples=12000 --format=jsonl --out=structures_flutter.jsonl
//   aperture-datagen --task=inverse_designer --samples=15000 --format=jsonl --out=inverse_designer.jsonl
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evo/datagen"
)

func main() {
	task := flag.String("task", "airfoil", "dataset task: airfoil | fighter_wing | stealth_rcs | propulsion_cycle | fbw_autotuner | structures_flutter | inverse_designer")
	samples := flag.Int("samples", 12000, "number of Latin Hypercube samples to evaluate")
	seed := flag.Int64("seed", 42, "deterministic PRNG seed")
	workers := flag.Int("workers", 0, "number of parallel workers (0 = NumCPU)")
	format := flag.String("format", "csv", "output format: csv | jsonl")
	outPath := flag.String("out", "", "output file path (default stdout)")
	flag.Parse()

	var out *os.File
	var outFile *os.File
	if *outPath == "" {
		out = os.Stdout
	} else {
		if dir := filepath.Dir(*outPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fmt.Fprintf(os.Stderr, "aperture-datagen: mkdir %s: %v\n", dir, err)
				os.Exit(1)
			}
		}
		f, err := os.Create(*outPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "aperture-datagen: create %s: %v\n", *outPath, err)
			os.Exit(1)
		}
		outFile = f
		out = f
	}

	t0 := time.Now()
	ctx := context.Background()
	var (
		n   int
		err error
	)
	switch *task {
	case "airfoil":
		n, err = datagen.GenerateAirfoilDataset(ctx, *samples, *seed, *workers, *format, out)
	case "fighter_wing":
		n, err = datagen.GenerateFighterWingStealthDataset(ctx, *samples, *seed, *workers, *format, out)
	case "stealth_rcs":
		n, err = datagen.GenerateStealthRCSDataset(ctx, *samples, *seed, *workers, *format, out)
	case "propulsion_cycle":
		n, err = datagen.GeneratePropulsionCycleDataset(ctx, *samples, *seed, *workers, *format, out)
	case "fbw_autotuner":
		n, err = datagen.GenerateFBWAutotunerDataset(ctx, *samples, *seed, *workers, *format, out)
	case "structures_flutter":
		n, err = datagen.GenerateStructuresFlutterDataset(ctx, *samples, *seed, *workers, *format, out)
	case "inverse_designer":
		n, err = datagen.GenerateInverseDesignerDataset(ctx, *samples, *seed, *workers, *format, out)
	default:
		fmt.Fprintf(os.Stderr, "aperture-datagen: unknown task %q (expected airfoil, fighter_wing, stealth_rcs, propulsion_cycle, fbw_autotuner, structures_flutter, or inverse_designer)\n", *task)
		os.Exit(2)
	}
	if err != nil {
		if outFile != nil {
			_ = outFile.Close()
		}
		fmt.Fprintf(os.Stderr, "aperture-datagen: %v\n", err)
		os.Exit(1)
	}
	if outFile != nil {
		if err := outFile.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "aperture-datagen: close %s: %v\n", *outPath, err)
			os.Exit(1)
		}
	}
	fmt.Fprintf(os.Stderr, "aperture-datagen: task=%s wrote %d/%d clean samples (%s) in %v\n",
		*task, n, *samples, *format, time.Since(t0).Round(time.Millisecond))
}
