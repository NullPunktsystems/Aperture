package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/nesting"
	tracebridge "github.com/NullPunktsystems/Aperture/pkg/bridge/trace"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/diff"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Aperture/pkg/script"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
)

// EquationGraph returns the controller's persistent parametric variable and equation DAG (#145).
func (c *Controller) EquationGraph() *equations.Graph {
	if c == nil {
		return equations.NewGraph()
	}
	return c.wave5State().eqGraph
}

// ApplyParametricEquations evaluates g (or the controller's active EquationGraph),
// applies bound parameters via a reversible model.Command so prior Undo entries
// are preserved, and updates the active aircraft model (#145).
func (c *Controller) ApplyParametricEquations(g *equations.Graph) (*model.AircraftModel, error) {
	if c == nil {
		return nil, errors.New("equations: nil controller")
	}
	cur, _ := c.ModelAndHardwareSnapshot()
	if cur == nil {
		return nil, errors.New("equations: no active aircraft model")
	}
	if g == nil {
		g = c.EquationGraph()
	}
	next, err := g.ApplyToModel(cur)
	if err != nil {
		return nil, err
	}
	RecomputeReferenceGeom(next)
	prevSnap, err := cur.Clone()
	if err != nil {
		return nil, err
	}
	nextSnap, err := next.Clone()
	if err != nil {
		return nil, err
	}
	cmd := &model.FuncCommand{
		CmdID: "wave5.apply_equations",
		Desc:  "Apply parametric equations",
		Paths: []string{"geometry", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			cp, err := nextSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			cp, err := prevSnap.Clone()
			if err != nil {
				return err
			}
			*m = *cp
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return nil, err
	}
	return c.Store.Snapshot(), nil
}

// AutoEvaluateEquationsOnEdit re-evaluates the parametric Equations DAG whenever
// the active aircraft model revision changes due to a CAD edit, and applies any
// derived bindings safely via CommitEditInteractive (zero Undo history wipes).
func (c *Controller) AutoEvaluateEquationsOnEdit() (map[string]float64, bool, error) {
	if c == nil {
		return nil, false, nil
	}
	cur, _ := c.ModelAndHardwareSnapshot()
	if cur == nil {
		return nil, false, nil
	}
	st := c.wave5State()
	st.mu.Lock()
	if st.lastAutoEvalRev == cur.Revision {
		st.mu.Unlock()
		vals, err := st.eqGraph.Evaluate()
		return vals, false, err
	}
	st.lastAutoEvalRev = cur.Revision
	g := st.eqGraph
	st.mu.Unlock()

	vals, err := g.Evaluate()
	if err != nil {
		return nil, false, err
	}
	bindings := g.Bindings()
	if len(bindings) == 0 {
		return vals, false, nil
	}
	// Check whether any bound target currently differs from the evaluated DAG value.
	needsApply := false
	for _, b := range bindings {
		want, ok := vals[b.Variable]
		if !ok {
			continue
		}
		got, rerr := equations.ResolveTarget(cur, b.Target)
		if rerr != nil || math.Abs(got-want) > 1e-6 {
			needsApply = true
			break
		}
	}
	if !needsApply {
		return vals, false, nil
	}
	next, err := c.ApplyParametricEquations(g)
	if err != nil {
		return vals, false, err
	}
	if next != nil {
		st.mu.Lock()
		st.lastAutoEvalRev = next.Revision
		st.mu.Unlock()
	}
	return vals, true, nil
}

// ExportFabricationNestingAsync runs 1:1 mm laser/CNC sheet nesting and optional LW-PLA
// 3MF thin-wall shell slicing off the UI thread (#146, #147).
func (c *Controller) ExportFabricationNestingAsync(outDir string, include3MF bool, onDone func(*Wave5NestingSummary, error)) {
	if c == nil {
		return
	}
	m, _ := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	var gateErr error
	if include3MF {
		gateErr = evalgate.CheckFeature(evalgate.FeatureCADExport)
	} else {
		gateErr = evalgate.CheckSTEPOrDXFExport(m)
	}
	if gateErr != nil {
		c.NotifyLicenseRequired("EXPORT", gateErr.Error())
		c.recordWave5Outcome(gateErr, nil)
		if onDone != nil {
			onDone(nil, gateErr)
		}
		return
	}
	var summary *Wave5NestingSummary
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5Nesting,
		Label: "1:1 Fabrication Nesting and LW-PLA Slicer",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			parts, err := nesting.ExtractKitPartsFromModel(m, nesting.KitExtractOptions{})
			if err != nil || len(parts) == 0 {
				rib, rErr := nesting.NewAirfoilRibPart("rib_root", "Root Rib", model.AirfoilSpec{Type: "naca4", Code: "2412"}, 220.0, 2, 0)
				if rErr != nil {
					return rErr
				}
				parts = []nesting.KitPart2D{rib}
			}
			stock := selectStockForParts(parts)
			plan, err := nesting.NestKitParts(parts, stock)
			if err != nil {
				return err
			}
			var dxfRaw, svgRaw []byte
			for sheetIdx := 0; sheetIdx < len(plan.Sheets); sheetIdx++ {
				sDXF, err := nesting.ExportNestedSheetDXF(plan, sheetIdx)
				if err != nil {
					return err
				}
				sDXF = evalgate.WatermarkDXF(sDXF)
				sSVG, err := nesting.ExportNestedSheetSVG(plan, sheetIdx)
				if err != nil {
					return err
				}
				sSVG = evalgate.WatermarkSVG(sSVG)
				if sheetIdx == 0 {
					dxfRaw = sDXF
					svgRaw = sSVG
				}
				if outDir != "" {
					if err := writeValidatedFile(filepath.Join(outDir, fmt.Sprintf("nested_sheet_%d.dxf", sheetIdx)), sDXF); err != nil {
						return err
					}
					if err := writeValidatedFile(filepath.Join(outDir, fmt.Sprintf("nested_sheet_%d.svg", sheetIdx)), sSVG); err != nil {
						return err
					}
				}
			}

			var threeMF []byte
			secCnt := 0
			if include3MF {
				var allSections []nesting.ShellSectionMesh
				appendLoft := func(compLabel string, stations []nesting.ShellLoftStation) error {
					if len(stations) < 2 {
						return nil
					}
					zSpan := math.Abs(stations[len(stations)-1].ZMM - stations[0].ZMM)
					maxBedZ := math.Max(220.0, zSpan/4.0)
					secs, err := nesting.GeneratePrintableShellSections(nesting.ShellSlicerSpec{
						Name:            compLabel,
						Stations:        stations,
						WallThicknessMM: 1.2,
						MaxBedZMM:       maxBedZ,
						BaffleMode:      nesting.BaffleDiagonalLattice,
						AlignmentPins:   true,
					})
					if err != nil {
						return err
					}
					allSections = append(allSections, secs...)
					return nil
				}
				for i, w := range m.Geometry.Wings {
					label := strings.TrimSpace(w.Name)
					if label == "" {
						label = strings.TrimSpace(w.ID)
					}
					if label == "" {
						label = fmt.Sprintf("Wing_%d", i+1)
					}
					if err := appendLoft(label, nesting.ShellLoftFromWing(w)); err != nil {
						return err
					}
				}
				for i, f := range m.Geometry.Fuselages {
					label := strings.TrimSpace(f.Name)
					if label == "" {
						label = strings.TrimSpace(f.ID)
					}
					if label == "" {
						label = fmt.Sprintf("Fuselage_%d", i+1)
					}
					if err := appendLoft(label, nesting.ShellLoftFromFuselage(f)); err != nil {
						return err
					}
				}
				if len(allSections) > 0 {
					secCnt = len(allSections)
					meta := map[string]string{"Application": "Aperture"}
					if evalgate.RequiresWatermark() {
						meta["License"] = "EVALUATION / NON-COMMERCIAL"
					}
					threeMF, err = nesting.ExportShell3MF(m.Meta.Name, allSections, meta)
					if err != nil {
						return err
					}
					if outDir != "" {
						if err := writeValidatedFile(filepath.Join(outDir, "lwpla_shell.3mf"), threeMF); err != nil {
							return err
						}
					}
				}
			}
			summary = &Wave5NestingSummary{
				Plan:         plan,
				DXFBytes:     dxfRaw,
				SVGBytes:     svgRaw,
				ThreeMFBytes: threeMF,
				SectionCount: secCnt,
			}
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.Nesting = summary
			})
			if onDone != nil {
				onDone(summary, err)
			}
		},
	})
}

// RunRocketStagingAsync runs 1..4-stage sounding rocket staging & dual-deploy recovery (#148).
func (c *Controller) RunRocketStagingAsync(cfg *staging.RocketConfig, onDone func(*staging.SimulationResult, error)) {
	if c == nil {
		return
	}
	m, _ := c.ModelAndHardwareSnapshot()
	var res *staging.SimulationResult
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5Staging,
		Label: "Multi-Stage Sounding Rocket Trajectory and Recovery",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			rc := defaultTwoStageRocketConfig(m)
			if cfg != nil {
				rc = *cfg
			}
			out, err := staging.SimulateStaging(rc)
			if err != nil {
				return err
			}
			res = out
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.Staging = res
			})
			if onDone != nil {
				onDone(res, err)
			}
		},
	})
}

func defaultTwoStageRocketConfig(m *model.AircraftModel) staging.RocketConfig {
	name := "Two-Stage Sounding Rocket"
	if m != nil && m.Meta.Name != "" {
		name = m.Meta.Name
	}
	return staging.RocketConfig{
		Name:           name,
		RefCaliberDiaM: 0.12,
		Nose:           staging.NoseSpec{Law: "von_karman", LengthM: 0.45, MassKg: 0.65},
		PayloadMassKg:  1.2,
		Stages: []staging.StageSpec{
			{
				ID: "booster", Name: "Stage 1 Booster", LengthM: 0.90, OuterDiaM: 0.12,
				DryMassKg: 2.2, PropellantMassKg: 2.4, IspS: 225, BurnTimeS: 2.6, AverageThrustN: 2050,
				Fins: []staging.StageFinSetSpec{{Count: 4, RootChordM: 0.22, TipChordM: 0.11, SemiSpanM: 0.14, SweepDistM: 0.08, XRootLEFromStageFrontM: 0.62}},
			},
			{
				ID: "sustainer", Name: "Stage 2 Sustainer", LengthM: 1.05, OuterDiaM: 0.12,
				DryMassKg: 2.0, PropellantMassKg: 1.8, IspS: 235, BurnTimeS: 3.4, AverageThrustN: 1220,
				Fins: []staging.StageFinSetSpec{{Count: 4, RootChordM: 0.18, TipChordM: 0.09, SemiSpanM: 0.12, SweepDistM: 0.07, XRootLEFromStageFrontM: 0.80}},
			},
		},
		LaunchAngleDeg:    88.0,
		LaunchRailLengthM: 6.0,
		Recovery: &staging.DualDeploySpec{
			MainDeployAltAGLM:     300.0,
			TargetDrogueDescentMS: 22.0,
			TargetMainDescentMS:   5.5,
		},
	}
}

// SetDiffBaselineModel captures a baseline AircraftModel snapshot for revision diffing (#152).
func (c *Controller) SetDiffBaselineModel(base *model.AircraftModel) {
	if c == nil {
		return
	}
	var cloned *model.AircraftModel
	if base != nil {
		cloned, _ = base.Clone()
	}
	st := c.wave5State()
	st.mu.Lock()
	st.diffBaseline = cloned
	st.mu.Unlock()
}

// ComputeModelRevisionDiff computes structural parameter deltas, engineering rollups,
// and 3D ghost overlay meshes between base (or stored baseline) and the active model (#152).
func (c *Controller) ComputeModelRevisionDiff(ctx context.Context, base *model.AircraftModel) (*diff.DiffReport, error) {
	if c == nil {
		return nil, errors.New("diff: nil controller")
	}
	cur, hw := c.ModelAndHardwareSnapshot()
	if cur == nil {
		return nil, errors.New("diff: no active aircraft model")
	}
	if base == nil {
		st := c.wave5State()
		st.mu.RLock()
		base = st.diffBaseline
		st.mu.RUnlock()
		if base == nil {
			base = cur
		}
	}
	c.clearWave5Error()
	rep, err := diff.CompareModels(ctx, base, cur, diff.Options{HardwareB: hw})
	c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
		s.DiffReport = rep
	})
	return rep, err
}

// RunBatchScriptAsync executes a sandboxed parametric sweep script off the UI thread (#153).
func (c *Controller) RunBatchScriptAsync(scriptSrc string, onDone func(*script.ExecutionResult, error)) {
	if c == nil {
		return
	}
	m, _ := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	if scriptSrc == "" {
		scriptSrc = "set cruise_mach = 0.15\nsweep alpha_deg from -2.0 to 8.0 step 2.0 {\n  run aero(mach=cruise_mach, alpha=alpha_deg, alt=1000)\n  record\n}\n"
	}
	var res *script.ExecutionResult
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5Script,
		Label: "Batch Parametric Sweep Script",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			out, err := script.Execute(ctx, scriptSrc, m, script.Options{})
			if err != nil {
				return err
			}
			res = out
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.ScriptResult = res
			})
			if onDone != nil {
				onDone(res, err)
			}
		},
	})
}

// RunMonteCarloDispersionAsync runs seeded parallel Monte Carlo dispersion trials off the UI thread (#154).
func (c *Controller) RunMonteCarloDispersionAsync(numSamples int, seed uint64, onDone func(*montecarlo.Report, error)) {
	if c == nil {
		return
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	if numSamples <= 0 {
		numSamples = 64
	}
	if seed == 0 {
		seed = 20260501
	}
	var rep *montecarlo.Report
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5MonteCarlo,
		Label: "Monte Carlo Flight Dispersion Studio",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			evalFn, err := montecarlo.NewAircraftDispersionEvaluator(ctx, m, montecarlo.AircraftEvalConfig{
				CruiseAltM:  300.0,
				CruiseTAS:   35.0,
				FlightTimeS: 60.0,
				Hardware:    hw,
			})
			if err != nil {
				return err
			}
			out, err := montecarlo.Run(ctx, montecarlo.Config{
				Seed:       seed,
				NumSamples: numSamples,
				Workers:    4,
				Distributions: []montecarlo.ParamDist{
					{Name: "mass_scale", Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 1.0, Sigma: 0.03},
					{Name: "cg_shift_m", Kind: montecarlo.DistUniform, Min: -0.015, Max: 0.015},
					{Name: "headwind_mps", Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 2.0},
				},
			}, evalFn)
			if err != nil {
				return err
			}
			rep = out
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.MonteCarlo = rep
			})
			if onDone != nil {
				onDone(rep, err)
			}
		},
	})
}

// ImportTraceAvionicsAsync imports and audits a Nullpunkt Trace .np-board assembly off the UI thread,
// updating hardware mass/CG rollup and notifying reference-envelope listeners (#155).
func (c *Controller) ImportTraceAvionicsAsync(boardPath string, rawJSON []byte, opts tracebridge.ImportOptions, onDone func(*tracebridge.CoDesignReport, error)) {
	if c == nil {
		return
	}
	m, hw := c.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	var rep *tracebridge.CoDesignReport
	c.clearWave5Error()
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskW5TraceBridge,
		Label: "Trace Avionics Bay Fit and Thermal Audit",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			var r *tracebridge.CoDesignReport
			var err error
			if len(rawJSON) > 0 {
				r, err = tracebridge.ImportAndAudit(m, rawJSON, opts)
			} else {
				r, err = tracebridge.ImportFileAndAudit(m, boardPath, opts)
			}
			if err != nil {
				return err
			}
			rep = r
			if r != nil && r.Assembly != nil {
				_, _, _, _, _, updHW, rollErr := tracebridge.ComputeAirframeRollupDelta(m, hw, r.Assembly)
				if rollErr == nil && updHW != nil {
					c.SetHardwareLayout(updHW)
				}
				if r.Assembly.STEPEnvelope != nil {
					c.AddReferenceEnvelope(r.Assembly.STEPEnvelope)
				}
			}
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.recordWave5Outcome(err, func(s *Wave5StateSnapshot) {
				s.TraceReport = rep
			})
			if onDone != nil {
				onDone(rep, err)
			}
		},
	})
}

func selectStockForParts(parts []nesting.KitPart2D) nesting.StockSheet {
	stock := nesting.StandardStockBirchPly600x300(0.20)
	var needW, needH float64
	for _, p := range parts {
		if len(p.OuterLoop) == 0 {
			continue
		}
		minX, maxX := p.OuterLoop[0].X, p.OuterLoop[0].X
		minY, maxY := p.OuterLoop[0].Y, p.OuterLoop[0].Y
		for _, pt := range p.OuterLoop[1:] {
			if pt.X < minX {
				minX = pt.X
			}
			if pt.X > maxX {
				maxX = pt.X
			}
			if pt.Y < minY {
				minY = pt.Y
			}
			if pt.Y > maxY {
				maxY = pt.Y
			}
		}
		if w := (maxX - minX) + 2*stock.EdgeMarginMM + 20.0; w > needW {
			needW = w
		}
		if h := (maxY - minY) + 2*stock.EdgeMarginMM + 20.0; h > needH {
			needH = h
		}
	}
	if needW > stock.WidthMM || needH > stock.HeightMM {
		stock.Name = "Industrial CNC Sheet"
		stock.WidthMM = math.Max(2440.0, needW)
		stock.HeightMM = math.Max(1220.0, needH)
	}
	return stock
}
