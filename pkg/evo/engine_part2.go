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
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"math/rand"
	"sort"
)

func buildWingPlanformProblem(baseModel *model.AircraftModel, cfg EvolutionConfig) *problemSpec {
	// Extract baseline wing parameters from AircraftModel
	halfSpan0 := 4.8
	sweep0 := 32.0 * math.Pi / 180.0
	taper0 := 0.30
	twist0 := -2.0 * math.Pi / 180.0
	dihed0 := 0.0
	if idx := findWingByRoles(baseModel, "main_wing", "wing"); idx >= 0 {
		w := baseModel.Geometry.Wings[idx]
		if len(w.Sections) >= 2 {
			last := w.Sections[len(w.Sections)-1]
			if last.SpanY > 0.5 {
				halfSpan0 = last.SpanY
			}
			sweep0 = last.SweepRad
			if w.Sections[0].Chord > 0 {
				taper0 = math.Max(0.15, math.Min(0.85, last.Chord/w.Sections[0].Chord))
			}
			twist0 = last.TwistRad
			dihed0 = last.Dihedral
		}
	}

	lo := []float64{halfSpan0 * 0.78, 10.0 * math.Pi / 180.0, 0.18, -5.0 * math.Pi / 180.0, -4.0 * math.Pi / 180.0}
	hi := []float64{halfSpan0 * 1.28, 52.0 * math.Pi / 180.0, 0.65, 2.0 * math.Pi / 180.0, 6.0 * math.Pi / 180.0}
	base := clampGenome([]float64{halfSpan0, sweep0, taper0, twist0, dihed0}, lo, hi)

	alphaRad := cfg.AlphaDeg * math.Pi / 180.0
	st := atmo.DefaultISA().Sample(cfg.AltitudeM)
	_, baseFuses, _ := geombridge.BuildEvaluatedGeometry(baseModel)
	baseSRef := baseModel.Ref.SRef
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false // Fast PO + PTD multi-angle frontal sector evaluation during evolution
	rcsCfg.EnableShadowing = false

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
			if err := mutateModelForCandidate(cp, candTmp); err != nil {
				return invalidCandidate(id, PartWingPlanform, gen, g, 4)
			}

			wIdx := findWingByRoles(cp, "main_wing", "wing")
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

			// High-speed transonic/supersonic wave drag
			tc := 0.06
			if len(ew.Stations) > 0 && ew.Stations[0].Airfoil != nil && ew.Stations[0].Airfoil.ThicknessRatio > 0 {
				tc = ew.Stations[0].Airfoil.ThicknessRatio
			}
			tr := highspeed.EvaluateTransonic(math.Max(0.85, cfg.FlightMach), l2Sol.CL, tc, g[1], false)
			cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+tr.CDWave)
			ld := l2Sol.CL / cdTot

			// Mirrored full-wing multi-angle frontal sector RCS {-30, -15, 0, +15, +30} deg
			pm := mergeEvoPanelMeshes(mesh.BuildFullWingMeshes(ew, 1, 1))
			frontalDBSM := evalFrontalSectorDBSM(pm, rcsCfg)

			// Minimum wing-area / wing-loading constraint relative to baseline
			viol := 0.0
			if baseSRef > 0 && cp.Ref.SRef < 0.94*baseSRef {
				viol += ((0.94*baseSRef - cp.Ref.SRef) / baseSRef) * 150.0
			}

			// Structural wing mass estimate (Raymer fighter wing weight scaling with span^1.2 * S^0.6 / cos(sweep))
			cosSweep := math.Max(0.45, math.Cos(g[1]))
			wingMassKg := 12.5 * math.Pow(cp.Ref.SRef, 0.65) * math.Pow(cp.Ref.BRef, 0.75) / (cosSweep * math.Sqrt(math.Max(0.04, tc)))

			obj := []float64{-ld + viol, tr.CDWave + viol*0.01, frontalDBSM + viol, wingMassKg + viol*10.0}
			score := ld*1.5 - tr.CDWave*200.0 - frontalDBSM*0.35 - wingMassKg*0.008 - viol
			switch cfg.Objective {
			case ObjectiveMaxRange:
				score = ld*2.6 - tr.CDWave*180.0 - frontalDBSM*0.12 - wingMassKg*0.005 - viol
			case ObjectiveMinRCS:
				score = ld*0.8 - tr.CDWave*150.0 - frontalDBSM*0.90 - wingMassKg*0.005 - viol
			case ObjectiveLightWeight:
				score = ld*1.0 - tr.CDWave*150.0 - frontalDBSM*0.20 - wingMassKg*0.025 - viol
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
					"CD_wave":          tr.CDWave,
					"frontal_rcs_dbsm": frontalDBSM,
					"wing_mass_kg":     wingMassKg,
					"sweep_deg":        g[1] * 180.0 / math.Pi,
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

	// Fast PO+PTD multi-angle frontal sector during NSGA-II; full SBR+Shadowing
	// verification runs on the top Pareto candidates in verifyBestWithRealPhysics.
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false
	rcsCfg.EnableShadowing = false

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
			frontalDBSM := 0.0
			if pm != nil && len(pm.Faces) > 0 {
				frontalDBSM = evalFrontalSectorDBSM(pm, rcsCfg)
			}
			audit := rcs.AuditStealth(cp, pm, rcs.AuditConfig{FreqHz: 10e9, FrontalBaseDBSM: frontalDBSM})
			cornerPen := 0.0
			for _, tc := range audit.TailCantChecks {
				if tc.IsCornerRisk {
					cornerPen += 25.0
				}
			}
			// Penalize cant angles < 20 deg (dihedral corner reflector risk)
			if g[0] < 20.0 {
				cornerPen += (20.0 - g[0]) * 2.0
			}

			obj := []float64{frontalDBSM + cornerPen, -audit.PlanformAlignmentScore + cornerPen}
			score := audit.PlanformAlignmentScore - frontalDBSM*1.2 - cornerPen
			if cfg.Objective == ObjectiveMinRCS {
				score = audit.PlanformAlignmentScore*1.3 - frontalDBSM*1.8 - cornerPen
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
					"planform_alignment_score": audit.PlanformAlignmentScore,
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

	mwirSensor := ir.DefaultFighterIRST(ir.BandMWIR)
	lwirSensor := ir.DefaultFighterIRST(ir.BandLWIR)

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

			// 2D stealth nozzle IR suppression (higher aspect ratio mixes exhaust plume faster & shields tailpipe)
			nozzleType := ir.NozzleAxisymmetric
			if nozzleAR >= 2.0 {
				nozzleType = ir.NozzleStealth2D
			}
			mixFactor := 1.0 / (1.0 + 0.18*(nozzleAR-1.0))
			irCfg := ir.TargetConfig{
				AltM:           cfg.AltitudeM,
				Mach:           cfg.FlightMach,
				RelHumidity:    0.4,
				WetAreaM2:      65.0,
				SkinEmissivity: 0.65,
				NozzleType:     nozzleType,
				NozzleExitArea: 0.55 * mixFactor,
				NozzleTempK:    820.0 - 35.0*(nozzleAR-1.0),
				NozzleEmiss:    0.75,
				PlumeTempK:     900.0 - 45.0*(nozzleAR-1.0),
				PlumeLengthM:   4.5 * mixFactor,
				PlumeEmiss:     0.18,
			}
			mwir := ir.EvaluateAspect(irCfg, mwirSensor, 180.0)
			lwir := ir.EvaluateAspect(irCfg, lwirSensor, 180.0)
			irKwSr := (mwir.TotalIntWsr + lwir.TotalIntWsr) * 1e-3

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
	if idx := findWingByRoles(baseModel, "main_wing", "wing"); idx >= 0 {
		w := baseModel.Geometry.Wings[idx]
		if len(w.Sections) >= 2 {
			last := w.Sections[len(w.Sections)-1]
			if last.SpanY > 0.5 {
				halfSpan0 = last.SpanY
			}
			sweep0Deg = last.SweepRad * 180.0 / math.Pi
			if w.Sections[0].Chord > 0 {
				taper0 = clamp(last.Chord/w.Sections[0].Chord, 0.18, 0.65)
			}
			if w.Sections[0].Airfoil.ThickMax > 0.02 {
				tc0 = clamp(w.Sections[0].Airfoil.ThickMax, 0.035, 0.12)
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
	rcsCfg := rcs.DefaultConfig()
	rcsCfg.EnableSBR = false
	rcsCfg.EnableShadowing = false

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
			if err := mutateModelForCandidate(cp, Candidate{ID: id, Part: PartFullAircraft, Genome: g}); err != nil {
				return invalidCandidate(id, PartFullAircraft, gen, g, 4)
			}
			wIdx := findWingByRoles(cp, "main_wing", "wing")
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
			tr := highspeed.EvaluateTransonic(math.Max(0.85, cfg.FlightMach), l2Sol.CL, tc, math.Abs(sweepRad), false)
			// Slender-body fineness wave-drag modulation
			finenessMod := math.Pow(9.5/math.Max(5.0, g[7]), 1.35)
			cdWave := tr.CDWave * clamp(finenessMod, 0.55, 1.8)
			cdTot := math.Max(0.008, l0Res.CD0Total+math.Max(0, l2Sol.CDiTrefftz)+cdWave)
			ld := l2Sol.CL / cdTot

			// Frontal sector RCS across wing + canted V-tail
			var rcsParts []*mesh.PanelMesh
			rcsParts = append(rcsParts, mesh.BuildFullWingMeshes(ew, 1, 1)...)
			if tIdx := findWingByRoles(cp, "vtail", "vstab"); tIdx >= 0 {
				if tw, err := component.EvaluateWing(cp.Geometry.Wings[tIdx], 9); err == nil {
					rcsParts = append(rcsParts, mesh.BuildFullWingMeshes(tw, 2, 2)...)
				}
			}
			pm := mergeEvoPanelMeshes(rcsParts)
			frontalDBSM := evalFrontalSectorDBSM(pm, rcsCfg)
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
				},
				ConstraintViol: viol,
				ScalarScore:    score,
			})
		},
	}
}

// =============================================================================
// NSGA-II Multi-Objective Operators (Deterministic)
// =============================================================================

func candidateHasInvalidValues(c Candidate) bool {
	if !isFiniteF64(c.ConstraintViol) || !isFiniteF64(c.ScalarScore) {
		return true
	}
	for _, v := range c.Objectives {
		if !isFiniteF64(v) {
			return true
		}
	}
	return false
}

func allFiniteF64(xs []float64) bool {
	for _, v := range xs {
		if !isFiniteF64(v) {
			return false
		}
	}
	return true
}

func sanitizeCandidate(c Candidate) Candidate {
	if candidateHasInvalidValues(c) {
		nObj := len(c.Objectives)
		if nObj == 0 {
			nObj = len(c.ObjectiveNames)
		}
		inv := invalidCandidate(c.ID, c.Part, c.Generation, c.Genome, nObj)
		inv.ObjectiveNames = c.ObjectiveNames
		return inv
	}
	for k, v := range c.Metrics {
		if !isFiniteF64(v) {
			c.Metrics[k] = 0
		}
	}
	return c
}

func dominates(a, b Candidate) bool {
	aInvalid := candidateHasInvalidValues(a)
	bInvalid := candidateHasInvalidValues(b)
	if aInvalid && bInvalid {
		return false
	}
	if aInvalid {
		return false
	}
	if bInvalid {
		return true
	}
	if a.ConstraintViol < b.ConstraintViol-1e-9 {
		return true
	}
	if a.ConstraintViol > b.ConstraintViol+1e-9 {
		return false
	}
	betterInOne := false
	for i := 0; i < len(a.Objectives) && i < len(b.Objectives); i++ {
		if a.Objectives[i] > b.Objectives[i] {
			return false
		}
		if a.Objectives[i] < b.Objectives[i] {
			betterInOne = true
		}
	}
	return betterInOne
}

func assignNSGA2Ranks(pop []Candidate) {
	n := len(pop)
	if n == 0 {
		return
	}
	domSet := make([][]int, n)
	domCount := make([]int, n)
	ranked := make([]bool, n)
	var fronts [][]int
	var f0 []int

	for p := 0; p < n; p++ {
		for q := 0; q < n; q++ {
			if p == q {
				continue
			}
			if dominates(pop[p], pop[q]) {
				domSet[p] = append(domSet[p], q)
			} else if dominates(pop[q], pop[p]) {
				domCount[p]++
			}
		}
		if domCount[p] == 0 {
			pop[p].Rank = 0
			ranked[p] = true
			f0 = append(f0, p)
		}
	}
	fronts = append(fronts, f0)

	for r := 0; r < len(fronts) && len(fronts[r]) > 0; r++ {
		var next []int
		for _, p := range fronts[r] {
			for _, q := range domSet[p] {
				domCount[q]--
				if domCount[q] == 0 {
					pop[q].Rank = r + 1
					ranked[q] = true
					next = append(next, q)
				}
			}
		}
		if len(next) > 0 {
			fronts = append(fronts, next)
		}
	}

	var leftover []int
	for i := 0; i < n; i++ {
		if !ranked[i] {
			pop[i].Rank = len(fronts)
			leftover = append(leftover, i)
		}
	}
	if len(leftover) > 0 {
		fronts = append(fronts, leftover)
	}

	// Crowding distance per front
	for _, front := range fronts {
		m := len(front)
		if m == 0 {
			continue
		}
		for _, idx := range front {
			pop[idx].CrowdingDist = 0
		}
		if m <= 2 {
			for _, idx := range front {
				pop[idx].CrowdingDist = math.Inf(1)
			}
			continue
		}
		nObj := len(pop[front[0]].Objectives)
		for _, idx := range front[1:] {
			if len(pop[idx].Objectives) < nObj {
				nObj = len(pop[idx].Objectives)
			}
		}
		for obj := 0; obj < nObj; obj++ {
			order := append([]int(nil), front...)
			sort.Slice(order, func(i, j int) bool {
				vi := pop[order[i]].Objectives[obj]
				vj := pop[order[j]].Objectives[obj]
				fi := isFiniteF64(vi)
				fj := isFiniteF64(vj)
				if fi != fj {
					return fi
				}
				if !fi {
					return false
				}
				return vi < vj
			})
			pop[order[0]].CrowdingDist = math.Inf(1)
			pop[order[m-1]].CrowdingDist = math.Inf(1)
			span := pop[order[m-1]].Objectives[obj] - pop[order[0]].Objectives[obj]
			if !isFiniteF64(span) || span < 1e-12 {
				continue
			}
			for k := 1; k < m-1; k++ {
				if !math.IsInf(pop[order[k]].CrowdingDist, 1) {
					diff := (pop[order[k+1]].Objectives[obj] - pop[order[k-1]].Objectives[obj]) / span
					if isFiniteF64(diff) && diff >= 0 {
						pop[order[k]].CrowdingDist += diff
					}
				}
			}
		}
	}
}

func tournamentSelect(pop []Candidate, rng *rand.Rand) Candidate {
	if len(pop) == 0 {
		return Candidate{}
	}
	if len(pop) == 1 || rng == nil {
		return pop[0]
	}
	a := pop[rng.Intn(len(pop))]
	b := pop[rng.Intn(len(pop))]
	if a.Rank < b.Rank {
		return a
	}
	if b.Rank < a.Rank {
		return b
	}
	aCDValid := !math.IsNaN(a.CrowdingDist)
	bCDValid := !math.IsNaN(b.CrowdingDist)
	if aCDValid && bCDValid {
		if a.CrowdingDist > b.CrowdingDist {
			return a
		}
		if b.CrowdingDist > a.CrowdingDist {
			return b
		}
	} else if aCDValid {
		return a
	} else if bCDValid {
		return b
	}
	aScoreValid := isFiniteF64(a.ScalarScore)
	bScoreValid := isFiniteF64(b.ScalarScore)
	if aScoreValid && !bScoreValid {
		return a
	}
	if !aScoreValid && bScoreValid {
		return b
	}
	if a.ScalarScore >= b.ScalarScore {
		return a
	}
	return b
}

func sbxCrossover(p1, p2, lo, hi []float64, prob, etaC float64, rng *rand.Rand) ([]float64, []float64) {
	n := len(p1)
	if len(p2) < n {
		n = len(p2)
	}
	if len(lo) < n {
		n = len(lo)
	}
	if len(hi) < n {
		n = len(hi)
	}
	c1 := append([]float64(nil), p1...)
	c2 := append([]float64(nil), p2...)
	if n == 0 || rng == nil || !isFiniteF64(prob) || rng.Float64() > prob {
		return c1, c2
	}
	if !isFiniteF64(etaC) || etaC < 0 {
		etaC = 15.0
	}
	for i := 0; i < n; i++ {
		if rng.Float64() > 0.5 {
			continue
		}
		if !isFiniteF64(p1[i]) || !isFiniteF64(p2[i]) {
			c1[i] = clamp(p1[i], lo[i], hi[i])
			c2[i] = clamp(p2[i], lo[i], hi[i])
			continue
		}
		if math.Abs(p1[i]-p2[i]) < 1e-12 {
			continue
		}
		u := rng.Float64()
		var betaq float64
		if u <= 0.5 {
			betaq = math.Pow(2.0*u, 1.0/(etaC+1.0))
		} else {
			betaq = math.Pow(1.0/math.Max(1e-12, 2.0*(1.0-u)), 1.0/(etaC+1.0))
		}
		v1 := 0.5 * ((1.0+betaq)*p1[i] + (1.0-betaq)*p2[i])
		v2 := 0.5 * ((1.0-betaq)*p1[i] + (1.0+betaq)*p2[i])
		c1[i] = clamp(v1, lo[i], hi[i])
		c2[i] = clamp(v2, lo[i], hi[i])
	}
	return c1, c2
}

func polyMutate(g, lo, hi []float64, prob, etaM float64, rng *rand.Rand) {
	polyMutateScaled(g, lo, hi, prob, etaM, 0.25, rng)
}

func polyMutateScaled(g, lo, hi []float64, prob, etaM, sigma float64, rng *rand.Rand) {
	if rng == nil || !isFiniteF64(prob) || prob <= 0 {
		return
	}
	if !isFiniteF64(etaM) || etaM < 0 {
		etaM = 20.0
	}
	if !isFiniteF64(sigma) || sigma <= 0 {
		sigma = 0.25
	}
	n := len(g)
	if len(lo) < n {
		n = len(lo)
	}
	if len(hi) < n {
		n = len(hi)
	}
	for i := 0; i < n; i++ {
		if rng.Float64() > prob {
			continue
		}
		u := rng.Float64()
		var delta float64
		if u < 0.5 {
			delta = math.Pow(2.0*u, 1.0/(etaM+1.0)) - 1.0
		} else {
			delta = 1.0 - math.Pow(2.0*(1.0-u), 1.0/(etaM+1.0))
		}
		g[i] = clamp(g[i]+delta*(hi[i]-lo[i])*sigma, lo[i], hi[i])
	}
}

func bestCandidate(pop []Candidate) Candidate {
	if len(pop) == 0 {
		return Candidate{}
	}
	best := pop[0]
	bestFinite := isFiniteF64(best.ScalarScore)
	for _, c := range pop[1:] {
		cFinite := isFiniteF64(c.ScalarScore)
		if cFinite && (!bestFinite || c.ScalarScore > best.ScalarScore) {
			best = c
			bestFinite = true
		}
	}
	return best
}

func invalidCandidate(id string, part PartKind, gen int, g []float64, nObj int) Candidate {
	objs := make([]float64, nObj)
	for i := range objs {
		objs[i] = 1e6
	}
	return Candidate{
		ID:             id,
		Part:           part,
		Generation:     gen,
		Genome:         append([]float64(nil), g...),
		Objectives:     objs,
		ConstraintViol: 1e6,
		ScalarScore:    -1e6,
	}
}

func clampGenome(g, lo, hi []float64) []float64 {
	out := make([]float64, len(g))
	for i := range g {
		if i < len(lo) && i < len(hi) {
			out[i] = clamp(g[i], lo[i], hi[i])
		} else if isFiniteF64(g[i]) {
			out[i] = g[i]
		}
	}
	return out
}

func clamp(v, lo, hi float64) float64 {
	if lo > hi {
		lo, hi = hi, lo
	}
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func copyMetrics(m map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func buildPretrainedInput(cfg EvolutionConfig, g []float64) []float64 {
	if cfg.Part == PartAirfoilCST && len(g) >= 8 {
		return []float64{g[0], g[1], g[2], g[3], g[4], g[5], g[6], g[7], cfg.FlightMach, 6.477, cfg.AlphaDeg, 0.002}
	}
	if cfg.Part == PartWingPlanform && len(g) >= 5 {
		span := 2.0 * g[0]
		rootC := 4.5
		tipC := rootC * g[2]
		return []float64{span, rootC, tipC, g[1] * 180.0 / math.Pi, g[4] * 180.0 / math.Pi, g[3] * 180.0 / math.Pi, 0.06, 25.0, cfg.FlightMach, cfg.AlphaDeg}
	}
	return g
}
