// Command aperture-datagen generates clean, parallel exact-physics CSV/JSONL
// datasets for training Aperture's pretrained Colab L4 ResNet-MLP neural surrogates.
//
// Usage:
//   aperture-datagen --task=airfoil --samples=12000 --out=airfoil_data.csv
//   aperture-datagen --task=fighter_wing --samples=8000 --out=fighter_wing_data.csv
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/cinderflaer/aperture/pkg/evo/datagen"
)

func main() {
	task := flag.String("task", "airfoil", "dataset task: airfoil | fighter_wing")
	samples := flag.Int("samples", 12000, "number of Latin Hypercube samples to evaluate")
	seed := flag.Int64("seed", 42, "deterministic PRNG seed")
	workers := flag.Int("workers", 0, "number of parallel workers (0 = NumCPU)")
	format := flag.String("format", "csv", "output format: csv | jsonl")
	outPath := flag.String("out", "", "output file path (default stdout)")
	flag.Parse()

	var out *os.File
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
		defer f.Close()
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
	default:
		fmt.Fprintf(os.Stderr, "aperture-datagen: unknown task %q (expected airfoil or fighter_wing)\n", *task)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "aperture-datagen: %v\n", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "aperture-datagen: task=%s wrote %d/%d clean samples (%s) in %v\n",
		*task, n, *samples, *format, time.Since(t0).Round(time.Millisecond))
}
