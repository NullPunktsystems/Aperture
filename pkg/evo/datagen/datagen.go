// Package datagen provides deterministic parallel exact-physics dataset generators
// for training Aperture's pretrained Colab L4 ResNet-MLP neural surrogates:
//   - AirfoilSurrogate-v1 (12 inputs -> 6 real l1+highspeed outputs)
//   - FighterWingStealthSurrogate-v1 (10 inputs -> 7 real l2+l0+highspeed+rcs+structures outputs)
package datagen

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/rand"
	"runtime"
	"strconv"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l1"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// SurrogateSpec defines the canonical input/output feature schema and sampling bounds.
type SurrogateSpec struct {
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	InputNames  []string  `json:"input_names"`
	OutputNames []string  `json:"output_names"`
	InputMin    []float64 `json:"input_min"`
	InputMax    []float64 `json:"input_max"`
}

// Sample is one exact-physics training record.
type Sample struct {
	X []float64 `json:"x"`
	Y []float64 `json:"y"`
}

// AirfoilSurrogateSpec returns the canonical 12-input -> 6-output spec for AirfoilSurrogate-v1.
func AirfoilSurrogateSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "AirfoilSurrogate-v1",
		Version: "1.0.0",
		InputNames: []string{
			"u0", "u1", "u2", "u3",
			"l0", "l1", "l2", "l3",
			"mach", "log10_re", "alpha_deg", "te_gap",
		},
		OutputNames: []string{"Cl", "Cd", "Cm", "L_D", "Mdd", "tc"},
		InputMin:    []float64{0.06, 0.06, 0.05, 0.03, -0.28, -0.28, -0.22, -0.16, 0.15, 5.5, -4.0, 0.0005},
		InputMax:    []float64{0.38, 0.38, 0.32, 0.26, -0.01, -0.01, 0.02, 0.06, 0.85, 7.5, 14.0, 0.0050},
	}
}

// FighterWingStealthSurrogateSpec returns the canonical 10-input -> 7-output spec
// for FighterWingStealthSurrogate-v1.
func FighterWingStealthSurrogateSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "FighterWingStealthSurrogate-v1",
		Version: "1.0.0",
		InputNames: []string{
			"span_m", "root_chord_m", "tip_chord_m", "sweep_deg", "dihedral_deg",
			"twist_deg", "tc_ratio", "tail_cant_deg", "mach", "alpha_deg",
		},
		OutputNames: []string{"CL", "CDi", "CD0", "CDw", "Cm_alpha", "FrontalRCS_dBsm", "WingMassKg"},
		InputMin:    []float64{7.0, 2.5, 0.5, 15.0, -5.0, -6.0, 0.03, 0.0, 0.4, -2.0},
		InputMax:    []float64{16.0, 6.5, 2.5, 55.0, 10.0, 2.0, 0.10, 40.0, 2.0, 12.0},
	}
}

// GenerateAirfoilDataset generates n exact-physics samples for AirfoilSurrogate-v1
// in parallel using Latin Hypercube Sampling and writes CSV (format="csv") or JSONL (format="jsonl").
func GenerateAirfoilDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := AirfoilSurrogateSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	l1Cfg := l1.DefaultConfig()
	l1Cfg.Viscous = true

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		sec, err := airfoil.FromCST("dg", x[0:4], x[4:8], 0.5, 1.0, x[11], 40)
		if err != nil || sec.ThicknessRatio < 0.02 || sec.ThicknessRatio > 0.30 {
			return nil, false
		}
		aeroSec := &aero.AirfoilSection{
			ID:             "dg",
			Points:         sec.Points,
			Chord:          1.0,
			ThicknessRatio: sec.ThicknessRatio,
			MaxThickXC:     sec.MaxThickX,
			CamberRatio:    sec.CamberRatio,
			TEGap:          x[11],
		}
		re := math.Pow(10.0, x[9])
		alphaRad := x[10] * math.Pi / 180.0
		mach := x[8]
		polar, err := l1.SolvePolar(ctx, aeroSec, math.Min(0.78, mach), re, []float64{alphaRad}, l1Cfg)
		if err != nil || len(polar.Points) == 0 {
			return nil, false
		}
		pt := polar.Points[0]
		if !isFinite(pt.Cl) || !isFinite(pt.Cd) || !isFinite(pt.CmC4) {
			return nil, false
		}
		// Physical bounds: flat-plate minimum drag floor and reject unphysical Karman-Tsien blowups
		cd := math.Max(0.0035, pt.Cd)
		if math.Abs(pt.Cl) > 3.5 || cd > 0.8 {
			return nil, false
		}
		tr := highspeed.EvaluateTransonic(mach, pt.Cl, sec.ThicknessRatio, 0.0, false)
		ld := pt.Cl / cd
		y := []float64{pt.Cl, cd, pt.CmC4, ld, tr.Mdd, sec.ThicknessRatio}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

// GenerateFighterWingStealthDataset generates n exact-physics samples for
// FighterWingStealthSurrogate-v1 in parallel and writes CSV or JSONL.
func GenerateFighterWingStealthDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := FighterWingStealthSurrogateSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	baseF16, err := refdata.Ref3F16()
	if err != nil {
		return 0, err
	}

	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false
	rcsCfg.EnableShadowing = false
	st := atmo.DefaultISA().Sample(9000.0)

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		span := x[0]
		rootC := x[1]
		tipC := math.Min(x[2], rootC*0.95)
		sweepRad := x[3] * math.Pi / 180.0
		dihedRad := x[4] * math.Pi / 180.0
		twistRad := x[5] * math.Pi / 180.0
		tc := x[6]
		cantRad := x[7] * math.Pi / 180.0
		mach := x[8]
		alphaRad := x[9] * math.Pi / 180.0

		cp, err := baseF16.Clone()
		if err != nil {
			return nil, false
		}
		halfSpan := 0.5 * span
		taper := tipC / math.Max(0.1, rootC)

		wSpec := &cp.Geometry.Wings[0]
		last := len(wSpec.Sections) - 1
		for i := 0; i <= last; i++ {
			eta := float64(i) / float64(last)
			wSpec.Sections[i].SpanY = halfSpan * eta
			wSpec.Sections[i].Chord = rootC + (tipC-rootC)*eta
			wSpec.Sections[i].SweepRad = sweepRad
			wSpec.Sections[i].TwistRad = twistRad * eta
			wSpec.Sections[i].Dihedral = dihedRad
			wSpec.Sections[i].Airfoil = model.AirfoilSpec{Type: "biconvex", ThickMax: tc}
		}
		cp.Ref.SRef = (rootC + tipC) * halfSpan
		cp.Ref.BRef = span
		cp.Ref.CRef = (2.0 / 3.0) * rootC * (1.0 + taper + taper*taper) / (1.0 + taper)

		// Apply canted tail angle if vstab/vtail present
		for wi := range cp.Geometry.Wings {
			if cp.Geometry.Wings[wi].Role == "vstab" || cp.Geometry.Wings[wi].Role == "vtail" {
				cp.Geometry.Wings[wi].Role = "vtail"
				cp.Geometry.Wings[wi].Symmetric = true
				for si := range cp.Geometry.Wings[wi].Sections {
					cp.Geometry.Wings[wi].Sections[si].Dihedral = math.Pi/2.0 - cantRad
				}
				break
			}
		}

		ew, err := component.EvaluateWing(*wSpec, 15)
		if err != nil {
			return nil, false
		}
		l0Cfg := geombridge.BuildL0Config(cp, []*component.EvaluatedWing{ew}, nil)
		l0Res := l0.Compute(l0Cfg, mach, st)

		gmVLM := mesh.BuildVLMMesh([]*component.EvaluatedWing{ew}, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
		aeroVLM := geombridge.ConvertVLMMesh(cp, gmVLM)
		l2Sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
			Mach:          math.Min(0.80, mach),
			Alpha:         alphaRad,
			ComputeDerivs: true,
		})
		if err != nil {
			return nil, false
		}
		tr := highspeed.EvaluateTransonic(mach, l2Sol.CL, tc, sweepRad, false)

		pm := mesh.BuildWingMesh(ew, 1, 1)
		solver := rcs.NewSolver(pm, rcsCfg)
		frontalDBSM := widebandSectorRCSDBSM(solver, len(pm.Faces), 10e9, []float64{-20, -10, 0, 10, 20}, 0.0)

		// Wingbox structural mass evaluation via pkg/structures
		boxW := math.Max(0.3, rootC*0.50)
		boxH := math.Max(0.06, rootC*tc)
		wb := structures.EvaluateWingbox(cp.Revision, []structures.WingboxStationSpec{{
			Y:             0.0,
			BoxWidthM:     boxW,
			BoxHeightM:    boxH,
			SkinUpperM:    0.004,
			SkinLowerM:    0.004,
			SparWebFrontM: 0.005,
			SparWebRearM:  0.004,
			RibSpacingM:   0.5,
			Material:      structures.MatAl7075T6,
		}}, structures.SpanLoadDiag{
			SurfaceID: "main_wing",
			Y:         []float64{0.0},
			ShearN:    []float64{80000.0},
			BendNm:    []float64{80000.0 * halfSpan * 0.4},
			TorsionNm: []float64{15000.0},
		}, 1.5)
		cosSweep := math.Max(0.45, math.Cos(sweepRad))
		wingMassKg := wb.WingboxMassKg + 12.5*math.Pow(cp.Ref.SRef, 0.65)*math.Pow(cp.Ref.BRef, 0.75)/(cosSweep*math.Sqrt(math.Max(0.03, tc)))

		y := []float64{l2Sol.CL, l2Sol.CDiTrefftz, l0Res.CD0Total, tr.CDWave, l2Sol.Derivs.CmAlpha, frontalDBSM, wingMassKg}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

// widebandSectorRCSDBSM evaluates wideband, multi-aspect threat-sector power-averaged
// RCS [dBsm] using incoherent facet PO power plus PTD sharp-edge diffraction power across
// 3 wideband frequencies (0.85f, 1.0f, 1.15f) and the given azimuth sector.
// For electrically large airframes (L >> lambda), wideband/sector power averaging eliminates
// single-ray coherent speckle nulls while remaining 100% grounded in the 3D PO+PTD solver.
func widebandSectorRCSDBSM(solver *rcs.Solver, numFaces int, centerFreqHz float64, azDegs []float64, ramAttenDB float64) float64 {
	if solver == nil || len(azDegs) == 0 {
		return -80.0
	}
	freqMults := [3]float64{0.85, 1.0, 1.15}
	facetEnergy := make([]float64, numFaces)
	sumM2 := 0.0
	count := 0
	for _, fm := range freqMults {
		solver.Cfg.FreqHz = centerFreqHz * fm
		for _, az := range azDegs {
			clear(facetEnergy)
			asp := solver.SolveAspect(az*math.Pi/180.0, 0.0, facetEnergy)
			incohPO := 0.0
			for _, e := range facetEnergy {
				incohPO += e
			}
			// Combine incoherent PO facet power with PTD edge diffraction power.
			sumM2 += incohPO + asp.PTDM2
			count++
		}
	}
	solver.Cfg.FreqHz = centerFreqHz
	if count == 0 {
		return -80.0
	}
	return 10.0*math.Log10(math.Max(1e-12, sumM2/float64(count))) - ramAttenDB
}

func runParallelGen(
	ctx context.Context,
	spec SurrogateSpec,
	xs [][]float64,
	workers int,
	format string,
	w io.Writer,
	eval func(ctx context.Context, x []float64) ([]float64, bool),
) (int, error) {
	if w == nil {
		return 0, errors.New("datagen: nil output writer")
	}
	if eval == nil {
		return 0, errors.New("datagen: nil evaluator")
	}
	if workers <= 0 {
		workers = runtime.NumCPU()
		if workers < 1 {
			workers = 1
		}
	}
	if len(xs) > 0 && workers > len(xs) {
		workers = len(xs)
	}
	results := make([]*Sample, len(xs))
	if len(xs) > 0 {
		jobs := make(chan int, len(xs))
		for i := range xs {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		for wi := 0; wi < workers; wi++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if ctx != nil && ctx.Err() != nil {
						return
					}
					if y, ok := eval(ctx, xs[idx]); ok {
						results[idx] = &Sample{X: xs[idx], Y: y}
					}
				}
			}()
		}
		wg.Wait()
	}
	if ctx != nil && ctx.Err() != nil {
		return 0, ctx.Err()
	}

	if format == "jsonl" {
		bw := bufio.NewWriter(w)
		written := 0
		for _, s := range results {
			if s == nil {
				continue
			}
			line, err := json.Marshal(s)
			if err != nil {
				return written, err
			}
			if _, err := bw.Write(line); err != nil {
				return written, err
			}
			if err := bw.WriteByte('\n'); err != nil {
				return written, err
			}
			written++
		}
		return written, bw.Flush()
	}

	// Default CSV output with header
	cw := csv.NewWriter(w)
	header := make([]string, 0, len(spec.InputNames)+len(spec.OutputNames))
	header = append(header, spec.InputNames...)
	header = append(header, spec.OutputNames...)
	if err := cw.Write(header); err != nil {
		return 0, err
	}
	row := make([]string, len(header))
	written := 0
	for _, s := range results {
		if s == nil {
			continue
		}
		k := 0
		for _, v := range s.X {
			row[k] = strconv.FormatFloat(v, 'g', 8, 64)
			k++
		}
		for _, v := range s.Y {
			row[k] = strconv.FormatFloat(v, 'g', 8, 64)
			k++
		}
		if err := cw.Write(row); err != nil {
			return written, err
		}
		written++
	}
	cw.Flush()
	return written, cw.Error()
}

func latinHypercube(n int, lo, hi []float64, seed int64) [][]float64 {
	if n <= 0 {
		return nil
	}
	d := min(len(lo), len(hi))
	rng := rand.New(rand.NewSource(seed))
	out := make([][]float64, n)
	for i := range out {
		out[i] = make([]float64, d)
	}
	for dim := 0; dim < d; dim++ {
		perm := rng.Perm(n)
		span := hi[dim] - lo[dim]
		for i := 0; i < n; i++ {
			u := (float64(perm[i]) + rng.Float64()) / float64(n)
			out[i][dim] = lo[dim] + u*span
		}
	}
	return out
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func allFinite(vs []float64) bool {
	for _, v := range vs {
		if !isFinite(v) {
			return false
		}
	}
	return true
}
