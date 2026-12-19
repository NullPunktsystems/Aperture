package evo

import (
	"context"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
)

func buildWingPlanformProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Extract baseline wing parameters from AircraftModel
	halfSpan0 := 4.8
	sweep0 := 32.0 * math.Pi / 180.0
	taper0 := 0.30
	twist0 := -2.0 * math.Pi / 180.0
	dihed0 := 0.0
	if idx := findTargetWingIndex(baseModel, cfg.TargetWingID, "main_wing", "wing"); idx >= 0 {
		w := baseModel.Geometry.Wings[idx]
		if len(w.Sections) >= 2 {
			last := w.Sections[len(w.Sections)-1]
			if last.SpanY > 0.05 {
				halfSpan0 = last.SpanY
			}
			sweep0 = last.SweepRad
			if w.Sections[0].Chord > 0 {
				taper0 = math.Max(0.15, math.Min(1.0, last.Chord/w.Sections[0].Chord))
			}
			twist0 = last.TwistRad
			dihed0 = last.Dihedral
		}
	}

	lo := []float64{halfSpan0 * 0.78, -10.0 * math.Pi / 180.0, 0.18, -5.0 * math.Pi / 180.0, -4.0 * math.Pi / 180.0}
	hi := []float64{halfSpan0 * 1.28, 52.0 * math.Pi / 180.0, 1.0, 2.0 * math.Pi / 180.0, 8.0 * math.Pi / 180.0}
	base := clampGenome([]float64{halfSpan0, sweep0, taper0, twist0, dihed0}, lo, hi)

	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	baseSRef := baseModel.Ref.SRef

	return &problemSpec{
		part:           PartWingPlanform,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_L_over_D", "CD_wave", "frontal_rcs_dbsm", "wing_mass_kg"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			cp, err := baseModel.Clone()
			if err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}
			candTmp := Candidate{ID: id, Part: PartWingPlanform, Genome: g}
			if err := mutateModelForCandidateWithConfig(cp, candTmp, cfg); err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			wIdx := findTargetWingIndex(cp, cfg.TargetWingID, "main_wing", "wing")
			if wIdx < 0 {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}
			ew, err := component.EvaluateWing(cp.Geometry.Wings[wIdx], 15)
			if err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			// Include full-aircraft fuselage parasitic drag so shrinking SRef cannot game L/D.
			l0Cfg := geombridge.BuildL0Config(cp, []*component.EvaluatedWing{ew}, baseFuses)
			l0Res := l0.Compute(l0Cfg, cfg.FlightMach, st)
			gmVLM := mesh.BuildVLMMesh([]*component.EvaluatedWing{ew}, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
			aeroVLM := geombridge.ConvertVLMMesh(cp, gmVLM)
			l2Sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
				Mach:  math.Min(0.80, cfg.FlightMach),
				Alpha: alphaRad,
			})
			if err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			// High-speed transonic/supersonic wave drag (only in transonic/supersonic Mach regime)
			tc := 0.06
			if len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil && ew.Stations[0].Airfoil.ThicknessRatio > 0 {
				tc = ew.Stations[0].Airfoil.ThicknessRatio
			}
			cdWave := 0.0
			if cfg.FlightMach >= 0.70 {
				tr := highspeed.EvaluateTransonic(cfg.FlightMach, l2Sol.CL, tc, math.Abs(g[1]), false)
				if isFiniteF64(tr.CDWave) && tr.CDWave > 0 {
					cdWave = tr.CDWave
				}
			}
			cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+cdWave)
			ld := l2Sol.CL / cdTot

			// Mirrored full-wing multi-angle frontal sector RCS {-30, -15, 0, +15, +30} deg
			var frontalDBSM float64
			if hasResearchObservables {
				pm := mergeEvoPanelMeshes(mesh.BuildFullWingMeshes(ew, 1, 1))
				frontalDBSM = evalFrontalSectorDBSM(pm, false)
			}

			// Minimum wing-area / stall-speed / volume constraints
			viol := 0.0
			if baseSRef > 0 && cp.Ref.SRef < 0.94*baseSRef {
				viol += ((0.94*baseSRef - cp.Ref.SRef) / baseSRef) * 150.0
			}
			vStall := estimateStallSpeedMS(cp, cp.Ref.SRef, tc)
			wingVol := estimateWingVolumeM3(cp.Ref.SRef, cp.Ref.CRef, tc)
			if cfg.MaxStallSpeedMS > 0 && vStall > cfg.MaxStallSpeedMS {
				viol += (vStall - cfg.MaxStallSpeedMS) * 12.0
			}
			if cfg.MinFuelVolumeM3 > 0 && wingVol < cfg.MinFuelVolumeM3 {
				viol += (cfg.MinFuelVolumeM3 - wingVol) * 80.0
			}

			// Structural wing mass estimate (Raymer fighter wing weight scaling with span^1.2 * S^0.6 / cos(sweep))
			cosSweep := math.Max(0.45, math.Cos(g[1]))
			wingMassKg := 12.5 * math.Pow(cp.Ref.SRef, 0.65) * math.Pow(cp.Ref.BRef, 0.75) / (cosSweep * math.Sqrt(math.Max(0.04, tc)))

			obj := []float64{-ld + viol, cdWave + viol*0.01, frontalDBSM + viol, wingMassKg + viol*10.0}
			score := ld*1.5 - cdWave*200.0 - frontalDBSM*0.35 - wingMassKg*0.008 - viol
			switch cfg.Objective {
			case ObjectiveMaxRange:
				score = ld*2.6 - cdWave*180.0 - frontalDBSM*0.12 - wingMassKg*0.005 - viol
			case ObjectiveMinRCS:
				score = ld*0.8 - cdWave*150.0 - frontalDBSM*0.90 - wingMassKg*0.005 - viol
			case ObjectiveLightWeight:
				score = ld*1.0 - cdWave*150.0 - frontalDBSM*0.20 - wingMassKg*0.025 - viol
			}
			return sanitizeCandidate(Candidate{
				ID:             id,
				Part:           PartWingPlanform,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_L_over_D", "CD_wave", "frontal_rcs_dbsm", "wing_mass_kg"},
				Metrics: map[string]float64{
					"L_D":              ld,
					"CL":               l2Sol.CL,
					"CD_wave":          cdWave,
					"frontal_rcs_dbsm": frontalDBSM,
					"wing_mass_kg":     wingMassKg,
					"sweep_deg":        g[1] * 180.0 / math.Pi,
					"stall_speed_ms":   vStall,
					"wing_volume_m3":   wingVol,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			})
		},
	}
}

func buildStealthTailProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Genome: [cantDeg (15..42), leSweepDeg (25..55), teSweepDeg (10..48)]
	lo := []float64{15.0, 25.0, 10.0}
	hi := []float64{42.0, 55.0, 48.0}
	evalBase := []float64{16.0, 40.0, 18.0}
	if tIdx := findWingByRoles(baseModel, "vtail"); tIdx >= 0 {
		tw := baseModel.Geometry.Wings[tIdx]
		if len(tw.Sections) >= 2 {
			last := tw.Sections[len(tw.Sections)-1]
			cantDeg := 90.0 - math.Abs(last.Dihedral)*180.0/math.Pi
			leSweepDeg := math.Abs(last.SweepRad) * 180.0 / math.Pi
			evalBase = clampGenome([]float64{cantDeg, leSweepDeg, 18.0}, lo, hi)
		}
	}

	// Precompute baseline fuselage mesh so tail-fuselage interaction is modeled.
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	var fuseMeshes []*mesh.PanelMesh
	for i, f := range baseFuses {
		rings := make([][]math3d.Vec3, len(f.Rings))
		for j, r := range f.Rings {
			rings[j] = r.Ring3D
		}
		fuseMeshes = append(fuseMeshes, mesh.BuildClosedLoftMesh(rings, uint32(10+i), uint32(10+i)))
	}
	baseFusePM := mergeEvoPanelMeshes(fuseMeshes)

	return &problemSpec{
		part:           PartStealthChineTail,
		lo:             lo,
		hi:             hi,
		baseline:       evalBase,
		objectiveNames: []string{"frontal_rcs_dbsm", "neg_alignment_score"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			cp, err := baseModel.Clone()
			if err != nil {
				return invalidCandidate(id, PartStealthChineTail, gen, g, 2)
			}
			if err := mutateModelForCandidate(cp, Candidate{ID: id, Part: PartStealthChineTail, Genome: g}); err != nil {
				return invalidCandidate(id, PartStealthChineTail, gen, g, 2)
			}
			var frontalDBSM float64
			alignScore, cornerPen := 100.0, 0.0
			if hasResearchObservables {
				tIdx := findWingByRoles(cp, "vtail", "vstab")
				var parts []*mesh.PanelMesh
				if baseFusePM != nil && len(baseFusePM.Faces) > 0 {
					parts = append(parts, baseFusePM)
				}
				if tIdx >= 0 {
					if ew, err := component.EvaluateWing(cp.Geometry.Wings[tIdx], 13); err == nil {
						parts = append(parts, mesh.BuildFullWingMeshes(ew, 2, 2)...)
					}
				}
				pm := mergeEvoPanelMeshes(parts)
				if pm != nil && len(pm.Faces) > 0 {
					frontalDBSM = evalFrontalSectorDBSM(pm, false)
				}
				alignScore, cornerPen = evalPlanformAudit(cp, pm, frontalDBSM)
			}
			// Penalize cant angles < 20 deg
			if g[0] < 20.0 {
				cornerPen += (20.0 - g[0]) * 2.0
			}

			obj := []float64{frontalDBSM + cornerPen, -alignScore + cornerPen}
			score := alignScore - frontalDBSM*1.2 - cornerPen
			if cfg.Objective == ObjectiveMinRCS {
				score = alignScore*1.3 - frontalDBSM*1.8 - cornerPen
			}
			return sanitizeCandidate(Candidate{
				ID:             id,
				Part:           PartStealthChineTail,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"frontal_rcs_dbsm", "neg_alignment_score"},
				Metrics: map[string]float64{
					"frontal_rcs_dbsm":         frontalDBSM,
					"planform_alignment_score": alignScore,
					"cant_deg":                 g[0],
					"le_sweep_deg":             g[1],
					"te_sweep_deg":             g[2],
				},
				ConstraintViol: cornerPen,
				ScalarScore:    score,
			})
		},
	}
}

func buildSDuctNozzleProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Genome: [sDuctOffsetRatio (0.4..1.6), sDuctLengthRatio (2.5..6.0), nozzleAspectRatio (1.0..4.5)]
	lo := []float64{0.4, 2.5, 1.0}
	hi := []float64{1.6, 6.0, 4.5}
	base := []float64{0.6, 3.0, 1.2} // Partially exposed duct + near-axisymmetric nozzle baseline

	return &problemSpec{
		part:           PartSDuctNozzle,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_pressure_recovery", "neg_los_shielding", "ir_tail_kw_sr"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			offsetR := g[0] // H/D: >= 1.0 gives 100% compressor LOS shielding
			lengthR := g[1] // L/D: longer duct reduces curvature loss
			nozzleAR := g[2]

			// Serpentine S-duct total pressure recovery (curvature + friction loss)
			curv := offsetR / math.Max(1.0, lengthR)
			etaR := 0.992 - 0.14*curv*curv - 0.0045*lengthR
			etaR = math.Max(0.80, math.Min(0.99, etaR))

			// Compressor face LOS shielding fraction (1.0 when offsetR >= 1.05)
			losShield := math.Min(1.0, offsetR/1.05)

			irKwSr := evalNozzleIRKwSr(cfg.AltitudeM, cfg.FlightMach, nozzleAR)

			viol := 0.0
			if losShield < 1.0 {
				viol += (1.0 - losShield) * 50.0
			}
			obj := []float64{-etaR + viol*0.01, -losShield, irKwSr}
			score := etaR*100.0 + losShield*40.0 - irKwSr*2.5 - viol
			switch cfg.Objective {
			case ObjectiveMinRCS:
				score = etaR*80.0 + losShield*60.0 - irKwSr*4.0 - viol
			case ObjectiveMaxRange:
				score = etaR*140.0 + losShield*30.0 - irKwSr*1.5 - viol
			}
			return sanitizeCandidate(Candidate{
				ID:             id,
				Part:           PartSDuctNozzle,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_pressure_recovery", "neg_los_shielding", "ir_tail_kw_sr"},
				Metrics: map[string]float64{
					"pressure_recovery":  etaR,
					"los_shielding_frac": losShield,
					"ir_tail_kw_sr":      irKwSr,
					"nozzle_aspect":      nozzleAR,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			})
		},
	}
}

func buildFullAircraftProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// 11-gene full-aircraft genome:
	// [0] wingSweepDeg (-35..+55), [1] halfSpanM, [2] taper, [3] tcRatio,
	// [4] tailAreaFrac, [5] tailArmFrac, [6] vtailCantDeg, [7] fuseFineness,
	// [8] engineOPR, [9] engineBPR, [10] cgFracMAC
	halfSpan0 := 5.0
	sweep0Deg := 32.0
	taper0 := 0.28
	tc0 := 0.055
	if idx := findTargetWingIndex(baseModel, cfg.TargetWingID, "main_wing", "wing"); idx >= 0 {
		w := baseModel.Geometry.Wings[idx]
		if len(w.Sections) >= 2 {
			last := w.Sections[len(w.Sections)-1]
			if last.SpanY > 0.05 {
				halfSpan0 = last.SpanY
			}
			sweep0Deg = last.SweepRad * 180.0 / math.Pi
			if w.Sections[0].Chord > 0 {
				taper0 = clamp(last.Chord/w.Sections[0].Chord, 0.18, 1.0)
			}
			if w.Sections[0].Airfoil.ThickMax > 0.02 {
				tc0 = clamp(w.Sections[0].Airfoil.ThickMax, 0.035, 0.18)
			}
		}
	}
	opr0, bpr0 := 28.0, 0.45
	if len(baseModel.Propulsion) > 0 {
		if baseModel.Propulsion[0].OPR > 10 {
			opr0 = clamp(baseModel.Propulsion[0].OPR, 18.0, 42.0)
		}
		if baseModel.Propulsion[0].BypassRatio > 0.05 {
			bpr0 = clamp(baseModel.Propulsion[0].BypassRatio, 0.20, 2.50)
		}
	}

	lo := []float64{-35.0, halfSpan0 * 0.75, 0.18, 0.035, 0.12, 0.25, 15.0, 6.0, 18.0, 0.20, 0.20}
	hi := []float64{55.0, halfSpan0 * 1.30, 0.65, 0.12, 0.35, 0.55, 42.0, 14.0, 42.0, 2.50, 0.40}
	base := clampGenome([]float64{sweep0Deg, halfSpan0, taper0, tc0, 0.22, 0.38, 28.0, 9.5, opr0, bpr0, 0.28}, lo, hi)

	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	baseSRef := baseModel.Ref.SRef

	return &problemSpec{
		part:           PartFullAircraft,
		lo:             lo,
		hi:             hi,
		baseline:       base,
		objectiveNames: []string{"neg_L_over_D", "frontal_rcs_dbsm", "tsfc_dry", "wing_mass_kg"},
		eval: func(ctx context.Context, g []float64, id string, gen int) Candidate {
			cp, err := baseModel.Clone()
			if err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			if err := mutateModelForCandidateWithConfig(cp, Candidate{ID: id, Part: PartFullAircraft, Genome: g}, cfg); err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			wIdx := findTargetWingIndex(cp, cfg.TargetWingID, "main_wing", "wing")
			if wIdx < 0 {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			ew, err := component.EvaluateWing(cp.Geometry.Wings[wIdx], 15)
			if err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}

			l0Cfg := geombridge.BuildL0Config(cp, []*component.EvaluatedWing{ew}, baseFuses)
			l0Res := l0.Compute(l0Cfg, cfg.FlightMach, st)
			gmVLM := mesh.BuildVLMMesh([]*component.EvaluatedWing{ew}, mesh.VLMConfig{NChord: 2, NSpanPerSeg: 5, CosineChord: true})
			aeroVLM := geombridge.ConvertVLMMesh(cp, gmVLM)
			l2Sol, err := l2.Solve(ctx, aeroVLM, l2.Config{
				Mach:  math.Min(0.80, cfg.FlightMach),
				Alpha: alphaRad,
			})
			if err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}

			sweepRad := g[0] * math.Pi / 180.0
			tc := g[3]
			cdWave := 0.0
			if cfg.FlightMach >= 0.70 {
				tr := highspeed.EvaluateTransonic(cfg.FlightMach, l2Sol.CL, tc, math.Abs(sweepRad), false)
				finenessMod := math.Pow(9.5/math.Max(5.0, g[7]), 1.35)
				if isFiniteF64(tr.CDWave) && tr.CDWave > 0 {
					cdWave = tr.CDWave * clamp(finenessMod, 0.55, 1.8)
				}
			}
			cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+cdWave)
			ld := l2Sol.CL / cdTot

			// Frontal sector RCS across wing + canted V-tail
			var frontalDBSM float64
			if hasResearchObservables {
				var rcsParts []*mesh.PanelMesh
				rcsParts = append(rcsParts, mesh.BuildFullWingMeshes(ew, 1, 1)...)
				if tIdx := findWingByRoles(cp, "vtail", "vstab"); tIdx >= 0 {
					if tw, err := component.EvaluateWing(cp.Geometry.Wings[tIdx], 9); err == nil {
						rcsParts = append(rcsParts, mesh.BuildFullWingMeshes(tw, 2, 2)...)
					}
				}
				pm := mergeEvoPanelMeshes(rcsParts)
				frontalDBSM = evalFrontalSectorDBSM(pm, false)
			}
			// Cant angle corner-reflector penalty
			if g[6] < 20.0 {
				frontalDBSM += (20.0 - g[6]) * 0.8
			}

			// Coupled Brayton propulsion cycle evaluation
			propCfg := prop.CycleConfig{
				Name:              "EvoCycle",
				Arch:              prop.ArchMixedTurbofanAB,
				Fuel:              prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletDSI, PiDMax: 0.97},
				Nozzle:            prop.NozzleSpec{Cfg: 0.98, PiN: 0.98},
				DesignMassFlowKgS: 95.0,
				BPR:               g[9],
				FPR:               clamp(1.6+0.06*(g[8]-18.0), 1.5, 3.8),
				OPR:               g[8],
				Tt4MaxK:           1760.0,
				Tt7MaxK:           2100.0,
				HasAfterburner:    true,
			}
			dryRes, perr := prop.SolveBraytonPoint(propCfg, cfg.FlightMach, st.T, st.P, 1.0, 0, 0)
			tsfcDry := 2.4e-5
			dryThrustKN := 65.0
			if perr == nil && dryRes != nil && dryRes.TSFC > 0 && !math.IsNaN(dryRes.TSFC) {
				tsfcDry = dryRes.TSFC
				dryThrustKN = math.Max(1.0, dryRes.InstalledN*1e-3)
			}

			// Structural mass & forward-sweep divergence penalty
			cosSweep := math.Max(0.45, math.Cos(sweepRad))
			wingMassKg := 12.5 * math.Pow(math.Max(5.0, cp.Ref.SRef), 0.65) * math.Pow(math.Max(4.0, cp.Ref.BRef), 0.75) / (cosSweep * math.Sqrt(math.Max(0.035, tc)))
			if g[0] < -5.0 {
				// Forward-swept composite aeroelastic tailoring mass penalty
				wingMassKg *= 1.0 + 0.004*math.Abs(g[0]+5.0)
			}

			// Stability, RCS ceiling, & wing-loading constraints
			viol := 0.0
			if baseSRef > 0 && cp.Ref.SRef < 0.88*baseSRef {
				viol += ((0.88*baseSRef - cp.Ref.SRef) / baseSRef) * 120.0
			}
			// Static margin proxy: CG vs neutral point shift from tail volume
			tailVol := g[4] * g[5]
			npFrac := 0.25 + 0.55*tailVol
			staticMargin := npFrac - g[10]
			minSM := -0.06
			if cfg.MinStaticMarginPct != 0 {
				minSM = cfg.MinStaticMarginPct / 100.0
			}
			if staticMargin < minSM {
				viol += (minSM - staticMargin) * 200.0
			}
			if staticMargin > 0.22 {
				viol += (staticMargin - 0.22) * 100.0
			}
			if cfg.MaxRCSdBsm != 0 && frontalDBSM > cfg.MaxRCSdBsm {
				viol += (frontalDBSM - cfg.MaxRCSdBsm) * 15.0
			}
			vStall := estimateStallSpeedMS(cp, cp.Ref.SRef, tc)
			wingVol := estimateWingVolumeM3(cp.Ref.SRef, cp.Ref.CRef, tc)
			if cfg.MaxStallSpeedMS > 0 && vStall > cfg.MaxStallSpeedMS {
				viol += (vStall - cfg.MaxStallSpeedMS) * 12.0
			}
			if cfg.MinFuelVolumeM3 > 0 && wingVol < cfg.MinFuelVolumeM3 {
				viol += (cfg.MinFuelVolumeM3 - wingVol) * 80.0
			}

			// Agility index: higher wing area, lower static margin, forward/moderate sweep, high thrust/mass
			agilityIdx := clamp(
				10.0*(dryThrustKN/math.Max(30.0, wingMassKg*0.045))+
					12.0*(0.15-math.Abs(staticMargin-0.02))+
					0.08*(25.0-g[0]),
				0.0, 100.0,
			)
			// Range efficiency index: Breguet L/D / TSFC
			rangeIdx := ld / math.Max(1e-5, tsfcDry*1e5)

			tsfcScaled := tsfcDry * 1e5
			obj := []float64{-ld + viol, frontalDBSM + viol, tsfcScaled + viol*0.1, wingMassKg + viol*10.0}
			score := ld*1.6 - cdWave*180.0 - frontalDBSM*0.40 - tsfcScaled*2.2 - wingMassKg*0.006 + agilityIdx*0.12 - viol
			switch cfg.Objective {
			case ObjectiveMaxRange:
				score = rangeIdx*2.5 + ld*1.8 - frontalDBSM*0.10 - tsfcScaled*4.0 - wingMassKg*0.004 - viol
			case ObjectiveMinRCS:
				score = ld*0.9 - frontalDBSM*1.10 - tsfcScaled*1.5 - wingMassKg*0.004 - viol
			case ObjectiveLightWeight:
				score = ld*1.0 - frontalDBSM*0.25 - tsfcScaled*1.5 - wingMassKg*0.022 - viol
			}
			return sanitizeCandidate(Candidate{
				ID:             id,
				Part:           PartFullAircraft,
				Generation:     gen,
				Genome:         append([]float64(nil), g...),
				Objectives:     obj,
				ObjectiveNames: []string{"neg_L_over_D", "frontal_rcs_dbsm", "tsfc_dry", "wing_mass_kg"},
				Metrics: map[string]float64{
					"L_D":              ld,
					"CL":               l2Sol.CL,
					"CD_wave":          cdWave,
					"frontal_rcs_dbsm": frontalDBSM,
					"tsfc_dry":         tsfcDry,
					"dry_thrust_kn":    dryThrustKN,
					"wing_mass_kg":     wingMassKg,
					"sweep_deg":        g[0],
					"static_margin":    staticMargin,
					"agility_index":    agilityIdx,
					"range_index":      rangeIdx,
					"stall_speed_ms":   vStall,
					"wing_volume_m3":   wingVol,
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			})
		},
	}
}

