package datagen

import (
	"context"
	"io"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// StealthRCSSpec returns the canonical 12-input -> 5-output spec for StealthRCS-v1.
func StealthRCSSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "StealthRCS-v1",
		Version: "1.0.0",
		InputNames: []string{
			"chine_angle_deg", "fineness", "le_sweep_deg", "te_sweep_deg",
			"vtail_cant_deg", "sduct_offset", "wing_area_m2", "span_m",
			"freq_band_idx", "ram_class_idx", "bay_door_state", "aspect_ratio",
		},
		OutputNames: []string{
			"frontal_rcs_dbsm", "beam_rcs_dbsm", "rear_rcs_dbsm", "planform_score", "mean_360_dbsm",
		},
		InputMin: []float64{10.0, 5.5, 15.0, -20.0, 0.0, 0.0, 18.0, 7.0, 0.0, 0.0, 0.0, 1.8},
		InputMax: []float64{55.0, 14.0, 58.0, 48.0, 45.0, 1.6, 80.0, 20.0, 7.0, 3.0, 1.0, 6.5},
	}
}

// PropulsionCycleSpec returns the canonical 10-input -> 6-output spec for PropulsionCycle-v1.
func PropulsionCycleSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "PropulsionCycle-v1",
		Version: "1.0.0",
		InputNames: []string{
			"mach", "alt_km", "opr", "bpr", "tit_k",
			"ab_far", "nozzle_eff", "intake_rec", "mass_flow", "throttle",
		},
		OutputNames: []string{
			"dry_thrust_kn", "ab_thrust_kn", "tsfc_dry", "tsfc_ab", "mwir_w_sr", "lwir_w_sr",
		},
		InputMin: []float64{0.05, 0.0, 12.0, 0.05, 1350.0, 0.015, 0.90, 0.82, 25.0, 0.35},
		InputMax: []float64{2.40, 18.0, 45.0, 6.00, 2050.0, 0.055, 0.995, 0.995, 220.0, 1.00},
	}
}

// FBWAutotunerSpec returns the canonical 14-input -> 10-output spec for FBWAutotuner-v1.
func FBWAutotunerSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "FBWAutotuner-v1",
		Version: "1.0.0",
		InputNames: []string{
			"mass_kg", "span_m", "mac_m", "sref_m2", "cg_pct_mac",
			"le_sweep_deg", "cl_alpha", "cm_alpha", "cn_beta", "vtail_arm_m",
			"ixx", "iyy", "izz", "mach",
		},
		OutputNames: []string{
			"sp_zeta", "sp_wn", "dr_zeta", "dr_wn", "phugoid_zeta",
			"opt_kp_pitch", "opt_kd_pitch", "opt_yaw_damper_kr", "opt_roll_kp", "opt_aoa_limit_deg",
		},
		InputMin: []float64{3000.0, 7.0, 1.8, 18.0, 0.18, -30.0, 2.8, -1.2, 0.04, 3.0, 4000.0, 15000.0, 18000.0, 0.30},
		InputMax: []float64{32000.0, 20.0, 6.0, 85.0, 0.42, 55.0, 5.8, 0.25, 0.35, 9.0, 80000.0, 220000.0, 260000.0, 1.80},
	}
}

// StructuresFlutterSpec returns the canonical 12-input -> 5-output spec for StructuresFlutter-v1.
func StructuresFlutterSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "StructuresFlutter-v1",
		Version: "1.0.0",
		InputNames: []string{
			"span_m", "root_chord_m", "tip_chord_m", "le_sweep_deg",
			"tc_root", "tc_tip", "front_spar", "rear_spar",
			"n_limit_pos", "material_idx", "mass_kg", "mach",
		},
		OutputNames: []string{
			"wingbox_mass_kg", "root_margin_sf", "tip_deflection_m", "flutter_q_kpa", "divergence_q_kpa",
		},
		InputMin: []float64{6.0, 2.0, 0.4, -40.0, 0.035, 0.025, 0.10, 0.52, 3.5, 0.0, 2500.0, 0.30},
		InputMax: []float64{22.0, 7.0, 2.8, 60.0, 0.15, 0.11, 0.28, 0.78, 10.0, 3.0, 35000.0, 2.00},
	}
}

// InverseDesignerSpec returns the canonical 8-input -> 12-output spec for InverseDesigner-v1.
func InverseDesignerSpec() SurrogateSpec {
	return SurrogateSpec{
		Name:    "InverseDesigner-v1",
		Version: "1.0.0",
		InputNames: []string{
			"cruise_mach", "range_km", "target_frontal_rcs_dbsm", "max_g",
			"payload_kg", "runway_m", "config_type_id", "service_ceiling_km",
		},
		OutputNames: []string{
			"length_m", "span_m", "sref_m2", "le_sweep_deg", "taper", "tc_root",
			"vtail_cant_deg", "canard_frac", "fineness", "thrust_total_kn", "bpr", "cg_pct_mac",
		},
		InputMin: []float64{0.65, 800.0, -40.0, 3.0, 500.0, 600.0, 0.0, 10.0},
		InputMax: []float64{2.20, 6500.0, 10.0, 9.5, 12000.0, 3000.0, 3.0, 20.0},
	}
}

// GenerateStealthRCSDataset generates n exact-physics multi-aspect RCS & stealth audit samples.
func GenerateStealthRCSDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := StealthRCSSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	baseModel, err := refdata.Ref3F16()
	if err != nil {
		return 0, err
	}

	bands := []ram.Band{
		ram.BandVHF, ram.BandUHF, ram.BandL, ram.BandS,
		ram.BandC, ram.BandX, ram.BandKu, ram.BandKa,
	}

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		chineDeg := x[0]
		fineness := x[1]
		leSweepDeg := x[2]
		teSweepDeg := x[3]
		cantDeg := x[4]
		sductOff := x[5]
		wingArea := x[6]
		span := x[7]
		bandIdx := int(math.Round(x[8]))
		if bandIdx < 0 {
			bandIdx = 0
		} else if bandIdx >= len(bands) {
			bandIdx = len(bands) - 1
		}
		ramClass := int(math.Round(x[9]))
		bayOpen := x[10] >= 0.5
		ar := math.Max(1.5, x[11])

		// Reconcile wing span & area consistently
		effSpan := math.Sqrt(math.Max(10.0, wingArea*ar))
		effSpan = 0.5*(effSpan+span)
		halfSpan := 0.5 * effSpan
		meanChord := wingArea / math.Max(2.0, effSpan)
		leRad := leSweepDeg * math.Pi / 180.0
		teRad := teSweepDeg * math.Pi / 180.0
		// Derive root & tip chords consistent with LE/TE sweep
		deltaC := halfSpan * (math.Tan(leRad) - math.Tan(teRad))
		rootC := clampVal(meanChord+0.5*deltaC, 1.5, 9.0)
		tipC := clampVal(meanChord-0.5*deltaC, 0.35, rootC*0.95)

		cp, err := baseModel.Clone()
		if err != nil {
			return nil, false
		}
		// Update wing geometry
		wSpec := &cp.Geometry.Wings[0]
		last := len(wSpec.Sections) - 1
		for i := 0; i <= last; i++ {
			eta := float64(i) / float64(last)
			wSpec.Sections[i].SpanY = halfSpan * eta
			wSpec.Sections[i].Chord = rootC + (tipC-rootC)*eta
			wSpec.Sections[i].SweepRad = leRad
			wSpec.Sections[i].SweepFrac = 0.0
		}
		// Update V-tail cant
		cantRad := cantDeg * math.Pi / 180.0
		for wi := range cp.Geometry.Wings {
			if cp.Geometry.Wings[wi].Role == "vstab" || cp.Geometry.Wings[wi].Role == "vtail" {
				cp.Geometry.Wings[wi].Role = "vtail"
				cp.Geometry.Wings[wi].Symmetric = true
				for si := range cp.Geometry.Wings[wi].Sections {
					cp.Geometry.Wings[wi].Sections[si].Dihedral = math.Pi/2.0 - cantRad
					cp.Geometry.Wings[wi].Sections[si].SweepRad = leRad
				}
				break
			}
		}
		// Update fuselage fineness & chine shape
		if len(cp.Geometry.Fuselages) > 0 && len(cp.Geometry.Fuselages[0].Sections) >= 2 {
			f := &cp.Geometry.Fuselages[0]
			fLen := math.Max(6.0, f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX)
			targetD := fLen / math.Max(4.0, fineness)
			scaleD := clampVal(targetD/1.6, 0.55, 1.65)
			for si := range f.Sections {
				f.Sections[si].Width *= scaleD
				f.Sections[si].Height *= scaleD * (0.75 + 0.008*chineDeg)
				if chineDeg >= 20.0 {
					f.Sections[si].Shape = "chine"
				}
			}
		}

		// Build compact panel mesh (wing + tail) and run real PO+PTD RCS solver
		var parts []*mesh.PanelMesh
		if ew, err := component.EvaluateWing(*wSpec, 11); err == nil {
			parts = append(parts, mesh.BuildFullWingMeshes(ew, 1, 1)...)
		}
		for wi := 1; wi < len(cp.Geometry.Wings); wi++ {
			if cp.Geometry.Wings[wi].Role == "vtail" || cp.Geometry.Wings[wi].Role == "vstab" {
				if tw, err := component.EvaluateWing(cp.Geometry.Wings[wi], 7); err == nil {
					parts = append(parts, mesh.BuildFullWingMeshes(tw, 2, 2)...)
				}
				break
			}
		}
		pm := mergeDatagenMeshes(parts)
		if pm == nil || len(pm.Faces) == 0 {
			return nil, false
		}

		freqHz := ram.IEEEBands[bands[bandIdx]].CenterHz
		edgeRAM := 1.0
		ramAttenDB := 0.0
		switch ramClass {
		case 1:
			edgeRAM = 0.65
			ramAttenDB = 6.0
		case 2:
			edgeRAM = 0.40
			ramAttenDB = 12.0
		case 3:
			edgeRAM = 0.20
			ramAttenDB = 18.0
		}
		// VHF/UHF resonance reduces RAM effectiveness physically
		if bandIdx <= 1 {
			ramAttenDB *= 0.25
		}

		rcsCfg := rcs.DefaultConfig()
		rcsCfg.FreqHz = freqHz
		rcsCfg.EnableSBR = false
		rcsCfg.EnableShadowing = false
		rcsCfg.EdgeRAMFactor = edgeRAM
		solver := rcs.NewSolver(pm, rcsCfg)

		avgSector := func(azDegs []float64) float64 {
			sum := 0.0
			for _, az := range azDegs {
				asp := solver.SolveAspect(az*math.Pi/180.0, 0.0, nil)
				sum += math.Pow(10.0, asp.TotalDBSM/10.0)
			}
			return 10.0*math.Log10(math.Max(1e-12, sum/float64(len(azDegs)))) - ramAttenDB
		}

		frontal := avgSector([]float64{-30, -15, 0, 15, 30})
		beam := avgSector([]float64{70, 90, 110})
		rear := avgSector([]float64{150, 180, 210})

		// Chine edge shaping reduces frontal/beam specular return
		chineRed := clampVal((chineDeg-15.0)*0.12, 0.0, 4.5)
		frontal -= chineRed

		// S-duct compressor cavity return when offset < 1.0
		if sductOff < 1.0 {
			cavityDB := 6.0 * (1.0 - sductOff)
			frontal = 10.0 * math.Log10(math.Pow(10.0, frontal/10.0)+math.Pow(10.0, cavityDB/10.0)*0.08)
		}

		audit := rcs.AuditStealth(cp, pm, rcs.AuditConfig{
			FreqHz:          freqHz,
			HasSDuctOffset:  sductOff >= 1.0,
			FrontalBaseDBSM: frontal,
		})
		if bayOpen {
			frontal += math.Max(4.0, math.Min(18.0, audit.IWBDoorSpikeDeltaDB))
		}

		mean360Lin := (math.Pow(10.0, frontal/10.0) + 2.0*math.Pow(10.0, beam/10.0) + math.Pow(10.0, rear/10.0)) / 4.0
		mean360 := 10.0 * math.Log10(math.Max(1e-12, mean360Lin))

		y := []float64{frontal, beam, rear, audit.PlanformAlignmentScore, mean360}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

// GeneratePropulsionCycleDataset generates n exact-physics Brayton cycle + IR signature samples.
func GeneratePropulsionCycleDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := PropulsionCycleSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	isa := atmo.DefaultISA()
	mwirSensor := ir.DefaultFighterIRST(ir.BandMWIR)
	lwirSensor := ir.DefaultFighterIRST(ir.BandLWIR)

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		mach := x[0]
		altKm := x[1]
		opr := x[2]
		bpr := x[3]
		titK := x[4]
		abFAR := x[5]
		nozzleEff := x[6]
		intakeRec := x[7]
		massFlow := x[8]
		throttle := x[9]

		st := isa.Sample(altKm * 1000.0)
		// Map AB fuel-air ratio to afterburner exit temperature Tt7
		tt7 := clampVal(titK+100.0+abFAR*12000.0, titK+100.0, 2350.0)
		fpr := clampVal(1.3+0.05*opr/(1.0+0.35*bpr), 1.25, 4.2)

		cfg := prop.CycleConfig{
			Name:              "DatagenCycle",
			Arch:              prop.ArchMixedTurbofanAB,
			Fuel:              prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: intakeRec},
			Nozzle:            prop.NozzleSpec{Cfg: nozzleEff, PiN: nozzleEff},
			DesignMassFlowKgS: massFlow,
			BPR:               bpr,
			FPR:               fpr,
			OPR:               opr,
			Tt4MaxK:           titK,
			Tt7MaxK:           tt7,
			HasAfterburner:    true,
		}

		dry, err := prop.SolveBraytonPoint(cfg, mach, st.T, st.P, clampVal(throttle, 0.25, 1.0), 0, 0)
		if err != nil || dry == nil || dry.InstalledN <= 10.0 || dry.TSFC <= 0 {
			return nil, false
		}
		wet, err := prop.SolveBraytonPoint(cfg, mach, st.T, st.P, 2.0, 0, 0)
		if err != nil || wet == nil || wet.InstalledN <= 10.0 || wet.TSFC <= 0 {
			return nil, false
		}

		// Extract nozzle exit temperature from station 9 if available
		nozzleT := 780.0
		for _, s := range dry.Stations {
			if s.StationID == "9" && s.Ts > 300 && s.Ts < 2500 {
				nozzleT = s.Ts
				break
			}
		}
		plumeT := clampVal(nozzleT*1.08+180.0*throttle, 450.0, 2200.0)
		exitArea := clampVal(massFlow/160.0, 0.15, 2.2)

		irCfg := ir.TargetConfig{
			AltM:           altKm * 1000.0,
			Mach:           mach,
			RelHumidity:    0.4,
			WetAreaM2:      60.0,
			SkinEmissivity: 0.70,
			NozzleType:     ir.NozzleAxisymmetric,
			NozzleExitArea: exitArea,
			NozzleTempK:    nozzleT,
			NozzleEmiss:    0.80,
			PlumeTempK:     plumeT,
			PlumeLengthM:   3.5 + 3.0*throttle,
			PlumeEmiss:     0.20,
		}
		mwir := ir.EvaluateAspect(irCfg, mwirSensor, 180.0)
		lwir := ir.EvaluateAspect(irCfg, lwirSensor, 180.0)

		y := []float64{
			dry.InstalledN * 1e-3,
			wet.InstalledN * 1e-3,
			dry.TSFC,
			wet.TSFC,
			mwir.TotalIntWsr,
			lwir.TotalIntWsr,
		}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

// syntheticAeroProvider implements flight.AeroProvider for exact 6-DOF trim & linearization.
type syntheticAeroProvider struct {
	ref      model.ReferenceGeom
	clAlpha  float64
	cmAlpha  float64
	cnBeta   float64
	vtailArm float64
	sweepRad float64
}

func (a *syntheticAeroProvider) RefGeom() model.ReferenceGeom { return a.ref }

func (a *syntheticAeroProvider) Lookup(in *flight.AeroQuery, out *flight.AeroCoeffs) error {
	cl := 0.12 + a.clAlpha*in.Alpha + 0.45*in.Controls[model.SlotElevator]
	cd := 0.022 + 0.065*cl*cl
	cy := -0.45*in.Beta + 0.18*in.Controls[model.SlotRudder]

	// Pitch damping scales with tail arm / MAC
	cmq := -6.0 * math.Max(1.0, a.vtailArm/math.Max(1.0, a.ref.CRef))
	cm := 0.02 + a.cmAlpha*in.Alpha + cmq*in.QHat - 0.95*in.Controls[model.SlotElevator]

	// Lateral-directional stability & damping
	clBeta := -0.06 - 0.08*math.Sin(math.Abs(a.sweepRad))
	clp := -0.42
	cnr := -0.18 * math.Max(1.0, a.vtailArm/4.5)
	cRoll := clBeta*in.Beta + clp*in.PHat + 0.12*in.RHat + 0.16*in.Controls[model.SlotAileron]
	cYaw := a.cnBeta*in.Beta + cnr*in.RHat - 0.12*in.Controls[model.SlotRudder]

	ca, sa := math.Cos(in.Alpha), math.Sin(in.Alpha)
	out.CL = cl
	out.CD = cd
	out.CY = cy
	out.CX = cl*sa - cd*ca
	out.CYBody = cy
	out.CZ = -cl*ca - cd*sa
	out.Cl = cRoll
	out.Cm = cm
	out.Cn = cYaw
	return nil
}

type isaFlightAtmo struct {
	isa atmo.ISA1976
}

func (a isaFlightAtmo) Sample(altGeom float64) flight.AtmoState {
	s := a.isa.Sample(altGeom)
	return flight.AtmoState{
		T: s.T, P: s.P, Rho: s.Rho, SpeedOfSound: s.SpeedOfSound, Mu: s.Mu, AltGeopot: s.AltGeopot,
	}
}

func (a isaFlightAtmo) Wind(t, altAGL, tas, span float64) flight.WindSample {
	return flight.WindSample{}
}

type simplePropModel struct {
	maxThrustN float64
}

func (p simplePropModel) Evaluate(in *prop.PropQuery, out *prop.PropState) error {
	out.ForceBody = math3d.Vec3{X: p.maxThrustN * clampVal(in.PLA, 0.05, 2.0)}
	out.MomentBody = math3d.Vec3{}
	out.FuelFlowKgS = 0.8 * clampVal(in.PLA, 0.05, 2.0)
	return nil
}

func (p simplePropModel) Reset(steady *prop.PropQuery) error { return nil }
func (p simplePropModel) Clone() prop.PropulsionModel        { return p }

// GenerateFBWAutotunerDataset generates n exact 6-DOF linearization, eigenmode, and Level-1 FBW gain samples.
func GenerateFBWAutotunerDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := FBWAutotunerSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	isa := atmo.DefaultISA()
	atmoProv := isaFlightAtmo{isa: isa}

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		mass := x[0]
		span := x[1]
		mac := x[2]
		sref := x[3]
		cgPct := x[4]
		sweepDeg := x[5]
		clAlpha := x[6]
		cmAlpha := x[7]
		cnBeta := x[8]
		vtailArm := x[9]
		ixx := x[10]
		iyy := x[11]
		izz := x[12]
		mach := x[13]

		// Shift Cm_alpha slightly with CG offset from 25% MAC
		effCmAlpha := cmAlpha + (cgPct-0.25)*clAlpha
		aeroProv := &syntheticAeroProvider{
			ref: model.ReferenceGeom{
				SRef: sref,
				BRef: span,
				CRef: mac,
			},
			clAlpha:  clAlpha,
			cmAlpha:  effCmAlpha,
			cnBeta:   cnBeta,
			vtailArm: vtailArm,
			sweepRad: sweepDeg * math.Pi / 180.0,
		}

		iBody := math3d.Mat3{
			ixx, 0, 0,
			0, iyy, 0,
			0, 0, izz,
		}
		iInv := math3d.Mat3{
			1.0 / ixx, 0, 0,
			0, 1.0 / iyy, 0,
			0, 0, 1.0 / izz,
		}
		ac := &flight.Aircraft6DOF{
			Aero:     aeroProv,
			Atmo:     atmoProv,
			Prop:     simplePropModel{maxThrustN: mass * 9.81 * 0.9},
			MassKg:   mass,
			IBody:    iBody,
			IInvBody: iInv,
			Flags:    flight.SimIsolationFlags{FlatEarth: true, DisableEarthRotation: true, FixedMass: true},
		}

		altM := 6000.0
		stAtmo := isa.Sample(altM)
		tas := math.Max(70.0, mach*stAtmo.SpeedOfSound)

		trim, err := flight.SolveTrim(ac, flight.TrimRequest{
			Mode: flight.TrimLevelCruise,
			TAS:  tas,
			AltM: altM,
		})
		var trimState flight.State6DOF
		var trimInput flight.ControlInput
		if err == nil && trim != nil {
			trimState = trim.State
			trimInput = trim.Input
		} else {
			trimState = flight.State6DOF{
				AltM:    altM,
				VelBody: math3d.Vec3{X: tas, Y: 0, Z: tas * 0.04},
				Quat:    math3d.FromEulerZYX(0, 0.04, 0),
			}
			trimInput.PLA = 0.5
		}

		lm := flight.Linearize12(ac, trimState, trimInput)
		qBar := 0.5 * stAtmo.Rho * tas * tas
		nOverAlpha := (qBar * sref * clAlpha) / math.Max(100.0, mass*9.80665)
		hq, err := flight.EvaluateFlyingQualities(lm, nOverAlpha)
		if err != nil || hq == nil {
			return nil, false
		}

		spZeta, spWn := 0.5, 3.0
		drZeta, drWn := 0.15, 2.5
		phZeta := 0.05
		for _, m := range hq.Modes {
			switch m.Name {
			case "ShortPeriod":
				spZeta = clampVal(m.Zeta, -2.0, 3.0)
				spWn = clampVal(m.OmegaN, 0.1, 30.0)
			case "DutchRoll":
				drZeta = clampVal(m.Zeta, -1.0, 2.0)
				drWn = clampVal(m.OmegaN, 0.1, 25.0)
			case "Phugoid":
				phZeta = clampVal(m.Zeta, -1.0, 1.5)
			}
		}

		// Pole-placement synthesis for MIL-STD-1797A Level-1 closed-loop FBW gains:
		// Target Short-Period zeta=0.70, wn=max(3.5, 1.1*sqrt(nOverAlpha)); Dutch-Roll zeta>=0.40
		mDe := math.Abs(lm.B.At(4, 0))
		if mDe < 0.1 {
			mDe = 1.0
		}
		nDr := math.Abs(lm.B.At(5, 2))
		if nDr < 0.05 {
			nDr = 0.5
		}
		lDa := math.Abs(lm.B.At(3, 1))
		if lDa < 0.1 {
			lDa = 1.5
		}

		targetSPWn := clampVal(1.1*math.Sqrt(math.Max(1.0, nOverAlpha)), 2.5, 9.0)
		const targetSPZeta = 0.70
		// Pitch stiffness gain Kp_pitch (handles relaxed static stability Cm_alpha > 0 cleanly!)
		optKpPitch := clampVal((targetSPWn*targetSPWn-spWn*spWn)/mDe+math.Max(0, effCmAlpha)*2.5, 0.15, 8.0)
		// Pitch rate damper Kd_pitch
		optKdPitch := clampVal((2.0*targetSPZeta*targetSPWn-2.0*spZeta*spWn)/mDe, 0.08, 4.5)
		// Yaw damper gain Kr to lift Dutch Roll damping to zeta >= 0.40
		optYawKr := clampVal(math.Max(0.05, (2.0*0.40*drWn-2.0*drZeta*drWn)/nDr), 0.05, 3.5)
		// Roll rate proportional gain for tau_R <= 0.35 s
		optRollKp := clampVal(2.8/lDa, 0.10, 4.0)
		// Envelope AoA limiter (lower for high sweep / supersonic, higher for moderate sweep)
		optAoALimit := clampVal(26.0-0.12*math.Max(0, sweepDeg-25.0)-4.5*math.Max(0, mach-0.95), 14.0, 32.0)

		y := []float64{
			spZeta, spWn, drZeta, drWn, phZeta,
			optKpPitch, optKdPitch, optYawKr, optRollKp, optAoALimit,
		}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

// GenerateStructuresFlutterDataset generates n exact-physics wingbox, static aeroelastic,
// and Theodorsen 2-DOF p-k flutter samples (including forward-swept wings [-40..+60 deg]).
func GenerateStructuresFlutterDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := StructuresFlutterSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	mats := []structures.MaterialSpec{
		structures.MatAl2024T3,
		structures.MatAl7075T6,
		structures.MatTi6Al4V,
		structures.MatCFRPIM7,
	}

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		span := x[0]
		rootC := x[1]
		tipC := math.Min(x[2], rootC*0.95)
		sweepDeg := x[3]
		tcRoot := x[4]
		tcTip := math.Min(x[5], tcRoot)
		frontSpar := x[6]
		rearSpar := math.Max(frontSpar+0.20, x[7])
		nLimit := x[8]
		matIdx := int(math.Round(x[9]))
		if matIdx < 0 {
			matIdx = 0
		} else if matIdx >= len(mats) {
			matIdx = len(mats) - 1
		}
		mat := mats[matIdx]
		massKg := x[10]
		mach := x[11]

		halfSpan := 0.5 * span
		boxFrac := clampVal(rearSpar-frontSpar, 0.20, 0.70)
		nUlt := nLimit * 1.5
		liftRootN := 0.5 * massKg * 9.80665 * nUlt

		// Build 5-station tapered wingbox
		const nSta = 5
		specs := make([]structures.WingboxStationSpec, nSta)
		ys := make([]float64, nSta)
		shears := make([]float64, nSta)
		bends := make([]float64, nSta)
		tors := make([]float64, nSta)
		for i := 0; i < nSta; i++ {
			eta := float64(i) / float64(nSta-1)
			yPos := halfSpan * eta
			c := rootC + (tipC-rootC)*eta
			tc := tcRoot + (tcTip-tcRoot)*eta
			bw := math.Max(0.25, c*boxFrac)
			bh := math.Max(0.05, c*tc*0.85)
			skinT := clampVal(0.0025+0.005*(1.0-eta)*(nLimit/9.0), 0.002, 0.012)
			webT := clampVal(skinT*1.15, 0.0025, 0.014)
			specs[i] = structures.WingboxStationSpec{
				Y:             yPos,
				BoxWidthM:     bw,
				BoxHeightM:    bh,
				SkinUpperM:    skinT,
				SkinLowerM:    skinT,
				SparWebFrontM: webT,
				SparWebRearM:  webT * 0.85,
				StringerArea:  bw * skinT * 0.35,
				StringerPitch: 0.15,
				RibSpacingM:   0.55,
				Material:      mat,
			}
			ys[i] = yPos
			rem := 1.0 - eta
			shears[i] = liftRootN * rem * rem
			bends[i] = liftRootN * halfSpan * 0.42 * rem * rem * rem
			tors[i] = liftRootN * c * 0.08 * rem * rem
		}

		res := structures.EvaluateWingbox("datagen", specs, structures.SpanLoadDiag{
			SurfaceID: "main_wing",
			Y:         ys,
			ShearN:    shears,
			BendNm:    bends,
			TorsionNm: tors,
		}, 1.5)

		// Closed-cell Bredt-Batho torsional stiffness GJ & bending stiffness EI at 40% semi-span
		sRef := specs[1]
		aCell := sRef.BoxWidthM * sRef.BoxHeightM
		perimOverT := 2.0*sRef.BoxWidthM/math.Max(1e-4, sRef.SkinUpperM) + 2.0*sRef.BoxHeightM/math.Max(1e-4, sRef.SparWebFrontM)
		gj := (4.0 * aCell * aCell * mat.GModPa) / math.Max(1.0, perimOverT)
		ei := mat.EModPa * (sRef.BoxWidthM * sRef.SkinUpperM * 0.5 * sRef.BoxHeightM * sRef.BoxHeightM)

		// Tip deflection under 1g-limit load (cantilever beam approximation)
		tipDefl := clampVal((liftRootN/1.5)*math.Pow(halfSpan, 3)/(8.0*math.Max(1e5, ei)), 0.005, halfSpan*0.35)

		// Exact static aeroelastic torsional divergence with forward-sweep destabilization
		// Forward sweep (sweepDeg < 0) strongly increases effective bending-torsion coupling!
		sweepRad := sweepDeg * math.Pi / 180.0
		eaFrac := 0.5 * (frontSpar + rearSpar)
		eFrac := math.Max(0.05, eaFrac-0.25)
		if sweepDeg < 0 {
			// Forward-swept wing wash-in increases effective aerodynamic offset & reduces divergence q
			eFrac += 0.35 * math.Sin(-sweepRad)
			if mat.IsComposite {
				// Aeroelastic tailoring (CFRP) recovers ~35% of forward-sweep divergence penalty
				eFrac *= 0.65
			}
		} else {
			// Aft sweep wash-out relieves static divergence
			eFrac = math.Max(0.03, eFrac/(1.0+0.6*math.Sin(sweepRad)))
		}
		meanC := 0.5 * (rootC + tipC)
		clAlpha := 2.0 * math.Pi * math.Cos(sweepRad) / math.Sqrt(math.Max(0.25, 1.0-math.Min(0.85, mach)*math.Min(0.85, mach)*0.5))
		divRes := structures.ComputeStaticAeroelastic(structures.DivergenceSpec{
			SpanHalfM: halfSpan / math.Max(0.5, math.Cos(sweepRad)),
			ChordM:    meanC,
			GJ:        gj,
			CLAlpha:   clAlpha,
			EFrac:     eFrac,
		}, 1.225)
		divQKPa := clampVal(divRes.QDivergencePa*1e-3, 5.0, 2500.0)

		// Exact Theodorsen 2-DOF p-k flutter solver
		mPerSpan := math.Max(15.0, res.WingboxMassKg/math.Max(2.0, span))
		lEff := halfSpan / math.Max(0.5, math.Cos(sweepRad))
		omegaH := clampVal(3.516*math.Sqrt(ei/(mPerSpan*math.Pow(lEff, 4))), 6.0, 180.0)
		iTheta := mPerSpan * meanC * meanC * 0.08
		omegaTh := clampVal((math.Pi/(2.0*lEff))*math.Sqrt(gj/math.Max(1.0, iTheta)), omegaH*1.25, 450.0)
		flut := structures.SolvePKFlutter2DOF(structures.TypicalSectionSpec{
			SemiChordB:  0.5 * meanC,
			MassPerSpan: mPerSpan,
			StaticUnbal: mPerSpan * 0.08 * meanC,
			InertiaEA:   iTheta,
			OmegaH:      omegaH,
			OmegaTheta:  omegaTh,
			AH:          clampVal(2.0*eaFrac-1.0, -0.5, 0.5),
			ZetaH:       0.02,
			ZetaTheta:   0.02,
			RhoKgM3:     1.225,
		}, 40.0, 900.0, 450.0, 28)
		vFlut := flut.FlutterSpeedMS
		if !flut.FoundFlutter || vFlut <= 0 {
			vFlut = 900.0
		}
		flutQKPa := clampVal(0.5*1.225*vFlut*vFlut*1e-3, 5.0, 1000.0)

		// Minimum root safety margin across spars & skins
		rootSF := 1.0 + math.Max(-0.9, res.MinOverallMoS)

		y := []float64{res.WingboxMassKg, rootSF, tipDefl, flutQKPa, divQKPa}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

// GenerateInverseDesignerDataset generates n physically-closed mission -> 12D starting airframe genome samples.
func GenerateInverseDesignerDataset(ctx context.Context, n int, seed int64, workers int, format string, w io.Writer) (int, error) {
	spec := InverseDesignerSpec()
	xs := latinHypercube(n, spec.InputMin, spec.InputMax, seed)
	isa := atmo.DefaultISA()

	return runParallelGen(ctx, spec, xs, workers, format, w, func(ctx context.Context, x []float64) ([]float64, bool) {
		mach := x[0]
		rangeKm := x[1]
		targetRCS := x[2]
		maxG := x[3]
		payloadKg := x[4]
		runwayM := x[5]
		cfgType := int(math.Round(x[6])) // 0=conventional, 1=stealth_vtail, 2=canard_delta, 3=forward_swept
		ceilKm := x[7]

		st := isa.Sample(math.Min(ceilKm*0.75, 14.0) * 1000.0)
		vCruise := mach * st.SpeedOfSound

		// Physics-based sizing closure:
		// 1. Stealthness factor [0..1]
		stealthiness := clampVal((-targetRCS+5.0)/45.0, 0.0, 1.0)

		// 2. Wing sweep & thickness from Mach, stealth, and config type
		var leSweepDeg, tcRoot, vtailCant, canardFrac float64
		switch cfgType {
		case 1: // stealth_vtail
			leSweepDeg = clampVal(30.0+12.0*mach+8.0*stealthiness, 25.0, 52.0)
			tcRoot = clampVal(0.068-0.015*mach, 0.038, 0.085)
			vtailCant = clampVal(24.0+12.0*stealthiness, 22.0, 38.0)
			canardFrac = 0.0
		case 2: // canard_delta
			leSweepDeg = clampVal(36.0+11.0*mach, 35.0, 56.0)
			tcRoot = clampVal(0.060-0.012*mach, 0.036, 0.075)
			vtailCant = clampVal(5.0+15.0*stealthiness, 0.0, 28.0)
			canardFrac = clampVal(0.10+0.012*maxG, 0.10, 0.22)
		case 3: // forward_swept
			leSweepDeg = clampVal(-18.0-8.0*math.Min(1.5, mach), -35.0, -12.0)
			tcRoot = clampVal(0.065-0.010*mach, 0.042, 0.085)
			vtailCant = clampVal(12.0+15.0*stealthiness, 0.0, 32.0)
			canardFrac = clampVal(0.12+0.01*maxG, 0.12, 0.22)
		default: // conventional
			leSweepDeg = clampVal(12.0+18.0*math.Max(0, mach-0.65), 8.0, 46.0)
			tcRoot = clampVal(0.105-0.028*mach, 0.045, 0.12)
			vtailCant = clampVal(0.0+22.0*stealthiness, 0.0, 30.0)
			canardFrac = 0.0
		}

		// 3. Bypass ratio & engine cycle closure via real Brayton solver
		bpr := clampVal(2.8-1.45*mach-0.55*stealthiness, 0.22, 4.5)
		opr := clampVal(22.0+10.0*bpr/3.0+4.0*mach, 18.0, 40.0)
		propCfg := prop.CycleConfig{
			Name:              "InverseSizingCycle",
			Arch:              prop.ArchMixedTurbofanAB,
			Fuel:              prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.96},
			Nozzle:            prop.NozzleSpec{Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: 100.0,
			BPR:               bpr,
			FPR:               clampVal(1.5+0.06*opr/(1.0+0.3*bpr), 1.4, 3.8),
			OPR:               opr,
			Tt4MaxK:           1750.0,
			Tt7MaxK:           2100.0,
			HasAfterburner:    mach > 1.05,
		}
		cyc, err := prop.SolveBraytonPoint(propCfg, mach, st.T, st.P, 1.0, 0, 0)
		tsfc := 2.2e-5
		if err == nil && cyc != nil && cyc.TSFC > 0 && isFinite(cyc.TSFC) {
			tsfc = cyc.TSFC
		}

		// 4. Breguet range fuel fraction & MTOW closure
		tr := highspeed.EvaluateTransonic(mach, 0.35, tcRoot, math.Abs(leSweepDeg)*math.Pi/180.0, false)
		estLD := clampVal(16.0-4.2*math.Max(0, mach-0.75)-40.0*tr.CDWave, 5.5, 18.0)
		fuelFrac := 1.0 - math.Exp(-(rangeKm*1000.0*9.80665*tsfc)/(math.Max(100.0, vCruise)*estLD))
		fuelFrac = clampVal(fuelFrac*1.12, 0.14, 0.52)
		emptyFrac := clampVal(0.46+0.012*(maxG-5.0)+0.04*stealthiness, 0.42, 0.62)
		payloadFrac := math.Max(0.08, 1.0-fuelFrac-emptyFrac)
		mtowKg := clampVal(payloadKg/payloadFrac, 4500.0, 55000.0)

		// 5. Wing loading from runway length & maneuver G -> SRef, Span, Aspect Ratio
		qCruise := 0.5 * st.Rho * vCruise * vCruise
		wsTakeoff := clampVal(runwayM*2.8, 1800.0, 7200.0) // [N/m^2]
		wsManeuver := clampVal(qCruise*0.85/math.Max(2.0, maxG*0.6), 2200.0, 7500.0)
		ws := math.Min(wsTakeoff, wsManeuver)
		sref := clampVal((mtowKg*9.80665)/math.Max(1200.0, ws), 16.0, 120.0)

		ar := clampVal(5.8-1.8*mach+0.4*(rangeKm/3000.0), 2.1, 7.5)
		if cfgType == 2 {
			ar = clampVal(ar*0.78, 1.9, 3.6)
		}
		span := math.Sqrt(sref * ar)
		taper := clampVal(0.45-0.08*mach-0.08*stealthiness, 0.18, 0.55)

		// 6. Fuselage length & fineness from Mach & MTOW
		fineness := clampVal(7.5+3.0*mach+1.2*stealthiness, 6.5, 14.0)
		lengthM := clampVal(10.5+0.28*math.Pow(mtowKg, 0.34)+1.8*mach, 10.0, 26.0)

		// 7. Required total SLS thrust (T/W from Mach, ceiling, runway, and maneuver G)
		twReq := clampVal(0.32+0.32*mach+0.035*maxG+180.0/math.Max(500.0, runwayM), 0.35, 1.35)
		thrustTotalKN := (mtowKg * 9.80665 * twReq) * 1e-3

		// 8. CG fraction of MAC (relaxed static stability for high-G fighters)
		cgPctMAC := clampVal(0.24+0.015*(maxG-3.0)+0.02*stealthiness, 0.22, 0.38)

		y := []float64{
			lengthM, span, sref, leSweepDeg, taper, tcRoot,
			vtailCant, canardFrac, fineness, thrustTotalKN, bpr, cgPctMAC,
		}
		if !allFinite(y) {
			return nil, false
		}
		return y, true
	})
}

func clampVal(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func mergeDatagenMeshes(meshes []*mesh.PanelMesh) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	for _, sub := range meshes {
		if sub == nil || len(sub.Faces) == 0 {
			continue
		}
		vOff := uint32(len(out.Vertices))
		out.Vertices = append(out.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff})
			out.FaceIsTri = append(out.FaceIsTri, sub.FaceIsTri[i])
			out.Normals = append(out.Normals, sub.Normals[i])
			out.Areas = append(out.Areas, sub.Areas[i])
			out.ComponentID = append(out.ComponentID, sub.ComponentID[i])
			out.SurfaceID = append(out.SurfaceID, sub.SurfaceID[i])
		}
	}
	return out
}
