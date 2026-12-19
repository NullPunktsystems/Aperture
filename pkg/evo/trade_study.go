package evo

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// TradeAxisParam identifies a swept design variable in a 1D/2D trade study (#131).
type TradeAxisParam string

const (
	TradeParamSpan      TradeAxisParam = "half_span_m"
	TradeParamSweepDeg  TradeAxisParam = "sweep_deg"
	TradeParamTaper     TradeAxisParam = "taper_ratio"
	TradeParamThickness TradeAxisParam = "thickness_ratio"
	TradeParamTwistDeg  TradeAxisParam = "tip_twist_deg"
	TradeParamCGFrac    TradeAxisParam = "cg_frac_mac"
	TradeParamMach      TradeAxisParam = "flight_mach"
)

// TradeAxisSpec defines one sweep axis for a 1D sensitivity or 2D carpet plot study.
type TradeAxisSpec struct {
	Param TradeAxisParam `json:"param"`
	Min   float64        `json:"min"`
	Max   float64        `json:"max"`
	Steps int            `json:"steps"` // Clamped to [2, 15]
}

// TradeStudyConfig configures a 1D or 2D multi-case aerodynamic trade study.
type TradeStudyConfig struct {
	AxisX              TradeAxisSpec  `json:"axis_x"`
	AxisY              *TradeAxisSpec `json:"axis_y,omitempty"`
	TargetWingID       string         `json:"target_wing_id,omitempty"`
	FlightMach         float64        `json:"flight_mach"`
	AltitudeM          float64        `json:"altitude_m"`
	AlphaDeg           float64        `json:"alpha_deg"`
	MaxStallSpeedMS    float64        `json:"max_stall_speed_ms,omitempty"`
	MinStaticMarginPct float64        `json:"min_static_margin_pct,omitempty"`
}

// TradeStudyPoint holds evaluated metrics at one grid coordinate in the trade matrix.
type TradeStudyPoint struct {
	Row             int     `json:"row"`
	Col             int     `json:"col"`
	XVal            float64 `json:"x_val"`
	YVal            float64 `json:"y_val"`
	LD              float64 `json:"l_over_d"`
	CL              float64 `json:"cl"`
	CD              float64 `json:"cd"`
	StallSpeedMS    float64 `json:"stall_speed_ms"`
	StaticMarginPct float64 `json:"static_margin_pct"`
	WingVolumeM3    float64 `json:"wing_volume_m3"`
	Feasible        bool    `json:"feasible"`
	Valid           bool    `json:"valid"`
}

// TradeStudyResult summarizes a completed 1D or 2D carpet plot trade study.
type TradeStudyResult struct {
	Config            TradeStudyConfig  `json:"config"`
	Is2D              bool              `json:"is_2d"`
	Rows              int               `json:"rows"`
	Cols              int               `json:"cols"`
	XValues           []float64         `json:"x_values"`
	YValues           []float64         `json:"y_values,omitempty"`
	Points            []TradeStudyPoint `json:"points"`
	BestLDIdx         int               `json:"best_ld_idx"`
	MinStallIdx       int               `json:"min_stall_idx"`
	SensitivityLDPerX float64           `json:"sensitivity_ld_per_x"`
	SensitivityLDPerY float64           `json:"sensitivity_ld_per_y"`
	ElapsedMS         int64             `json:"elapsed_ms"`
}

// RunTradeStudy executes a deterministic 1D or 2D parametric trade study over baseModel,
// evaluating L/D, stall speed, Static Margin (% MAC), and wing volume at each grid point.
func RunTradeStudy(ctx context.Context, baseModel *model.AircraftModel, cfg TradeStudyConfig) (*TradeStudyResult, error) {
	t0 := time.Now()
	if baseModel == nil {
		return nil, errors.New("evo: nil base AircraftModel for trade study")
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := validateTradeAxis(cfg.AxisX); err != nil {
		return nil, fmt.Errorf("evo: AxisX: %w", err)
	}
	is2D := cfg.AxisY != nil
	if is2D {
		if err := validateTradeAxis(*cfg.AxisY); err != nil {
			return nil, fmt.Errorf("evo: AxisY: %w", err)
		}
		if cfg.AxisX.Param == cfg.AxisY.Param {
			return nil, fmt.Errorf("evo: AxisX and AxisY cannot sweep the same parameter %q", cfg.AxisX.Param)
		}
	}
	for _, v := range []float64{cfg.FlightMach, cfg.AltitudeM, cfg.AlphaDeg, cfg.MaxStallSpeedMS, cfg.MinStaticMarginPct} {
		if !isFiniteF64(v) {
			return nil, errors.New("evo: non-finite TradeStudyConfig parameter")
		}
	}
	if cfg.FlightMach <= 0 {
		cfg.FlightMach = 0.25
	}
	if cfg.AltitudeM < 0 {
		cfg.AltitudeM = 0
	}
	if cfg.AlphaDeg == 0 {
		cfg.AlphaDeg = 4.0
	}

	xVals := linspaceTrade(cfg.AxisX.Min, cfg.AxisX.Max, clampTradeSteps(cfg.AxisX.Steps))
	var yVals []float64
	rows := 1
	if is2D {
		yVals = linspaceTrade(cfg.AxisY.Min, cfg.AxisY.Max, clampTradeSteps(cfg.AxisY.Steps))
		rows = len(yVals)
	}
	cols := len(xVals)

	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	points := make([]TradeStudyPoint, rows*cols)

	totalPts := rows * cols
	workers := runtime.GOMAXPROCS(0)
	if workers <= 1 || totalPts < 4 {
		for r := 0; r < rows; r++ {
			for c := 0; c < cols; c++ {
				if ctx != nil && ctx.Err() != nil {
					return nil, ctx.Err()
				}
				xv := xVals[c]
				yv := 0.0
				if is2D {
					yv = yVals[r]
				}
				points[r*cols+c] = evaluateTradePoint(ctx, baseModel, baseFuses, st, cfg, r, c, xv, yv, is2D)
			}
		}
	} else {
		if workers > totalPts {
			workers = totalPts
		}
		jobs := make(chan int, totalPts)
		for idx := 0; idx < totalPts; idx++ {
			jobs <- idx
		}
		close(jobs)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if ctx != nil && ctx.Err() != nil {
						continue
					}
					r := idx / cols
					c := idx % cols
					xv := xVals[c]
					yv := 0.0
					if is2D {
						yv = yVals[r]
					}
					points[idx] = evaluateTradePoint(ctx, baseModel, baseFuses, st, cfg, r, c, xv, yv, is2D)
				}
			}()
		}
		wg.Wait()
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}

	bestLDIdx := -1
	bestLD := math.Inf(-1)
	minStallIdx := -1
	minStall := math.Inf(1)
	for idx, pt := range points {
		if pt.Valid {
			if pt.LD > bestLD {
				bestLD = pt.LD
				bestLDIdx = idx
			}
			if pt.StallSpeedMS > 0 && pt.StallSpeedMS < minStall {
				minStall = pt.StallSpeedMS
				minStallIdx = idx
			}
		}
	}

	sensX := 0.0
	if cols >= 2 && math.Abs(xVals[cols-1]-xVals[0]) > 1e-9 {
		midR := rows / 2
		p0 := points[midR*cols]
		p1 := points[midR*cols+(cols-1)]
		if p0.Valid && p1.Valid {
			sensX = (p1.LD - p0.LD) / (xVals[cols-1] - xVals[0])
		}
	}
	sensY := 0.0
	if is2D && rows >= 2 && math.Abs(yVals[rows-1]-yVals[0]) > 1e-9 {
		midC := cols / 2
		p0 := points[midC]
		p1 := points[(rows-1)*cols+midC]
		if p0.Valid && p1.Valid {
			sensY = (p1.LD - p0.LD) / (yVals[rows-1] - yVals[0])
		}
	}

	return &TradeStudyResult{
		Config:            cfg,
		Is2D:              is2D,
		Rows:              rows,
		Cols:              cols,
		XValues:           xVals,
		YValues:           yVals,
		Points:            points,
		BestLDIdx:         bestLDIdx,
		MinStallIdx:       minStallIdx,
		SensitivityLDPerX: sensX,
		SensitivityLDPerY: sensY,
		ElapsedMS:         time.Since(t0).Milliseconds(),
	}, nil
}

func validateTradeAxis(ax TradeAxisSpec) error {
	if ax.Param == "" {
		return errors.New("axis param is empty")
	}
	if !isFiniteF64(ax.Min) || !isFiniteF64(ax.Max) {
		return errors.New("axis bounds must be finite")
	}
	if ax.Min > ax.Max {
		return errors.New("axis min must be <= max")
	}
	return nil
}

func clampTradeSteps(n int) int {
	if n < 2 {
		return 2
	}
	if n > 15 {
		return 15
	}
	return n
}

func linspaceTrade(lo, hi float64, n int) []float64 {
	out := make([]float64, n)
	if n == 1 {
		out[0] = lo
		return out
	}
	step := (hi - lo) / float64(n-1)
	for i := 0; i < n; i++ {
		out[i] = lo + step*float64(i)
	}
	return out
}

func applyTradeParam(m *model.AircraftModel, targetWingID string, param TradeAxisParam, val float64, mach *float64, cgFrac *float64) error {
	switch param {
	case TradeParamMach:
		if val <= 0.02 || val > 3.0 {
			return fmt.Errorf("invalid Mach %.3f", val)
		}
		*mach = val
		return nil
	case TradeParamCGFrac:
		*cgFrac = clamp(val, 0.05, 0.65)
		return nil
	}

	wIdx := findTargetWingIndex(m, targetWingID, "main_wing", "wing")
	if wIdx < 0 || len(m.Geometry.Wings[wIdx].Sections) < 2 {
		return errors.New("no valid target wing found")
	}
	w := &m.Geometry.Wings[wIdx]
	last := len(w.Sections) - 1

	switch param {
	case TradeParamSpan:
		if val <= 0.05 {
			return errors.New("half_span_m must be > 0.05")
		}
		for i := 1; i <= last; i++ {
			eta := float64(i) / float64(last)
			w.Sections[i].SpanY = val * eta
		}
	case TradeParamSweepDeg:
		rad := val * math.Pi / 180.0
		for i := range w.Sections {
			w.Sections[i].SweepRad = rad
		}
	case TradeParamTaper:
		taper := clamp(val, 0.1, 1.5)
		rootC := math.Max(0.1, w.Sections[0].Chord)
		tipC := rootC * taper
		for i := 1; i <= last; i++ {
			eta := float64(i) / float64(last)
			w.Sections[i].Chord = rootC + (tipC-rootC)*eta
		}
	case TradeParamThickness:
		tc := clamp(val, 0.03, 0.24)
		for i := range w.Sections {
			w.Sections[i].Airfoil = updatePreservedAirfoilThickness(w.Sections[i].Airfoil, tc)
		}
	case TradeParamTwistDeg:
		rad := val * math.Pi / 180.0
		for i := 1; i <= last; i++ {
			eta := float64(i) / float64(last)
			w.Sections[i].TwistRad = rad * eta
		}
	default:
		return fmt.Errorf("unsupported trade param %q", param)
	}
	return nil
}

func evaluateTradePoint(
	ctx context.Context,
	baseModel *model.AircraftModel,
	baseFuses []*component.EvaluatedFuselage,
	st atmo.AtmoState,
	cfg TradeStudyConfig,
	row, col int,
	xv, yv float64,
	is2D bool,
) TradeStudyPoint {
	pt := TradeStudyPoint{Row: row, Col: col, XVal: xv, YVal: yv}
	cp, err := baseModel.Clone()
	if err != nil {
		return pt
	}
	mach := cfg.FlightMach
	cgFrac := 0.25
	cgSwept := cfg.AxisX.Param == TradeParamCGFrac || (is2D && cfg.AxisY != nil && cfg.AxisY.Param == TradeParamCGFrac)
	if err := applyTradeParam(cp, cfg.TargetWingID, cfg.AxisX.Param, xv, &mach, &cgFrac); err != nil {
		return pt
	}
	if is2D && cfg.AxisY != nil {
		if err := applyTradeParam(cp, cfg.TargetWingID, cfg.AxisY.Param, yv, &mach, &cgFrac); err != nil {
			return pt
		}
	}

	wIdx := findTargetWingIndex(cp, cfg.TargetWingID, "main_wing", "wing")
	if wIdx < 0 {
		return pt
	}
	ew, err := component.EvaluateWing(cp.Geometry.Wings[wIdx], 15)
	if err != nil {
		return pt
	}
	if ew.Metrics.PlanformArea > 0 {
		cp.Ref.SRef = ew.Metrics.PlanformArea
		cp.Ref.BRef = ew.Metrics.Span
		cp.Ref.CRef = ew.Metrics.MAC
		if cgSwept {
			cp.Ref.MRCCAD = math3d.Vec3{
				X: ew.Metrics.MACLE.X + cgFrac*ew.Metrics.MAC,
				Y: ew.Metrics.MACLE.Y,
				Z: ew.Metrics.MACLE.Z,
			}
		}
	}

	evalWings := []*component.EvaluatedWing{ew}
	for i, ws := range cp.Geometry.Wings {
		if i == wIdx {
			continue
		}
		if tw, terr := component.EvaluateWing(ws, 11); terr == nil {
			evalWings = append(evalWings, tw)
		}
	}

	l0Cfg := geombridge.BuildL0Config(cp, evalWings, baseFuses)
	l0Res := l0.Compute(l0Cfg, mach, st)

	gmVLM := mesh.BuildVLMMesh(evalWings, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
	aeroVLM := geombridge.ConvertVLMMesh(cp, gmVLM)
	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	l2Sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
		Mach:  math.Min(0.80, mach),
		Alpha: alphaRad,
	})
	if err != nil {
		return pt
	}
	// Compute dCm/dCL via finite-difference alpha perturbation for honest Static Margin.
	l2Sol2, err2 := l2.Solve(ctx, aeroVLM, l2.Config{
		Mach:  math.Min(0.80, mach),
		Alpha: alphaRad + 0.02,
	})
	smPct := 10.0
	if err2 == nil && l2Sol2 != nil {
		dCL := l2Sol2.CL - l2Sol.CL
		dCm := l2Sol2.Cm - l2Sol.Cm
		if isFiniteF64(dCL) && math.Abs(dCL) > 1e-4 && isFiniteF64(dCm) {
			smPct = (-dCm / dCL) * 100.0
		}
	}

	tc := 0.12
	if len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil && ew.Stations[0].Airfoil.ThicknessRatio > 0 {
		tc = ew.Stations[0].Airfoil.ThicknessRatio
	}
	cdWave := 0.0
	if mach >= 0.70 {
		sweep := 0.0
		if len(cp.Geometry.Wings[wIdx].Sections) > 0 {
			sweep = math.Abs(cp.Geometry.Wings[wIdx].Sections[len(cp.Geometry.Wings[wIdx].Sections)-1].SweepRad)
		}
		tr := highspeed.EvaluateTransonic(mach, l2Sol.CL, tc, sweep, false)
		if isFiniteF64(tr.CDWave) && tr.CDWave > 0 {
			cdWave = tr.CDWave
		}
	}

	cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+cdWave)
	ld := l2Sol.CL / cdTot
	vStall := estimateStallSpeedMS(cp, cp.Ref.SRef, tc)
	vol := estimateWingVolumeM3(cp.Ref.SRef, cp.Ref.CRef, tc)

	if !isFiniteF64(ld) || !isFiniteF64(l2Sol.CL) || !isFiniteF64(cdTot) || !isFiniteF64(smPct) {
		return pt
	}
	feasible := true
	if cfg.MaxStallSpeedMS > 0 && vStall > cfg.MaxStallSpeedMS {
		feasible = false
	}
	if cfg.MinStaticMarginPct != 0 && smPct < cfg.MinStaticMarginPct {
		feasible = false
	}

	pt.LD = ld
	pt.CL = l2Sol.CL
	pt.CD = cdTot
	pt.StallSpeedMS = vStall
	pt.StaticMarginPct = smPct
	pt.WingVolumeM3 = vol
	pt.Feasible = feasible
	pt.Valid = true
	return pt
}

// DefaultTradeAxisBounds derives sensible sweep bounds from the active aircraft's scale
// so small UAVs, gliders, GA aircraft, and large transports all get physically valid ranges.
func DefaultTradeAxisBounds(m *model.AircraftModel, targetWingID string, param TradeAxisParam) (float64, float64) {
	switch param {
	case TradeParamSpan:
		halfSpan := 1.0
		if m != nil {
			if idx := findTargetWingIndex(m, targetWingID, "main_wing", "wing"); idx >= 0 {
				secs := m.Geometry.Wings[idx].Sections
				if len(secs) >= 2 && secs[len(secs)-1].SpanY > 0.05 {
					halfSpan = secs[len(secs)-1].SpanY
				}
			} else if m.Ref.BRef > 0.1 {
				halfSpan = m.Ref.BRef * 0.5
			}
		}
		lo := math.Max(0.10, halfSpan*0.5)
		hi := math.Max(lo+0.10, halfSpan*2.0)
		return lo, hi
	case TradeParamSweepDeg:
		return 0.0, 25.0
	case TradeParamTaper:
		return 0.35, 1.0
	case TradeParamThickness:
		return 0.08, 0.16
	case TradeParamTwistDeg:
		return -4.0, 2.0
	case TradeParamCGFrac:
		return 0.18, 0.36
	case TradeParamMach:
		return 0.08, 0.35
	default:
		return 0.5, 1.5
	}
}

// ApplyTradePointToModel clones baseModel, applies the swept design variable(s)
// from pt, updates reference geometry (preserving real CG unless TradeParamCGFrac
// is swept), and returns the finalized AircraftModel.
func ApplyTradePointToModel(baseModel *model.AircraftModel, cfg TradeStudyConfig, pt TradeStudyPoint) (*model.AircraftModel, error) {
	if baseModel == nil {
		return nil, errors.New("evo: nil base AircraftModel")
	}
	cp, err := baseModel.Clone()
	if err != nil {
		return nil, err
	}
	mach := cfg.FlightMach
	cgFrac := 0.25
	is2D := cfg.AxisY != nil
	cgSwept := cfg.AxisX.Param == TradeParamCGFrac || (is2D && cfg.AxisY.Param == TradeParamCGFrac)
	if err := applyTradeParam(cp, cfg.TargetWingID, cfg.AxisX.Param, pt.XVal, &mach, &cgFrac); err != nil {
		return nil, err
	}
	if is2D {
		if err := applyTradeParam(cp, cfg.TargetWingID, cfg.AxisY.Param, pt.YVal, &mach, &cgFrac); err != nil {
			return nil, err
		}
	}
	if wIdx := findTargetWingIndex(cp, cfg.TargetWingID, "main_wing", "wing"); wIdx >= 0 {
		if ew, err := component.EvaluateWing(cp.Geometry.Wings[wIdx], 15); err == nil && ew.Metrics.PlanformArea > 0 {
			cp.Ref.SRef = ew.Metrics.PlanformArea
			cp.Ref.BRef = ew.Metrics.Span
			cp.Ref.CRef = ew.Metrics.MAC
			if cgSwept {
				cp.Ref.MRCCAD = math3d.Vec3{
					X: ew.Metrics.MACLE.X + cgFrac*ew.Metrics.MAC,
					Y: ew.Metrics.MACLE.Y,
					Z: ew.Metrics.MACLE.Z,
				}
			}
		}
	}
	cp.ParentRev = baseModel.Revision
	if err := cp.Finalize(); err != nil {
		return nil, err
	}
	return cp, nil
}

// FormatTradeStudyCSV serializes a TradeStudyResult as a deterministic CSV table.
func FormatTradeStudyCSV(res *TradeStudyResult) ([]byte, error) {
	if res == nil {
		return nil, errors.New("evo: nil TradeStudyResult")
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	hdr := []string{
		"row", "col", string(res.Config.AxisX.Param),
	}
	if res.Is2D && res.Config.AxisY != nil {
		hdr = append(hdr, string(res.Config.AxisY.Param))
	} else {
		hdr = append(hdr, "axis_y")
	}
	hdr = append(hdr, "l_over_d", "cl", "cd", "stall_speed_ms", "static_margin_pct", "wing_volume_m3", "feasible", "valid")
	if err := w.Write(hdr); err != nil {
		return nil, err
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 6, 64) }
	for _, pt := range res.Points {
		rec := []string{
			strconv.Itoa(pt.Row),
			strconv.Itoa(pt.Col),
			f(pt.XVal),
			f(pt.YVal),
			f(pt.LD),
			f(pt.CL),
			f(pt.CD),
			f(pt.StallSpeedMS),
			f(pt.StaticMarginPct),
			f(pt.WingVolumeM3),
			strconv.FormatBool(pt.Feasible),
			strconv.FormatBool(pt.Valid),
		}
		if err := w.Write(rec); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// FormatTradeStudyJSON serializes a TradeStudyResult as pretty-printed JSON.
func FormatTradeStudyJSON(res *TradeStudyResult) ([]byte, error) {
	if res == nil {
		return nil, errors.New("evo: nil TradeStudyResult")
	}
	return json.MarshalIndent(res, "", "  ")
}
