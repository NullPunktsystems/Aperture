package server

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/sizing"
	"github.com/NullPunktsystems/Aperture/pkg/aerocomp/thermal"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	blueprintbridge "github.com/NullPunktsystems/Aperture/pkg/blueprint/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// executeCompute dispatches a server-side physics job to Aperture's real engineering kernels.
func executeCompute(ctx context.Context, domain ComputeDomain, m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	if params == nil {
		params = map[string]any{}
	}
	switch domain {
	case ComputeAero:
		return runComputeAero(ctx, m, params)
	case ComputeProp:
		return runComputeProp(m, params)
	case ComputeStructures:
		return runComputeStructures(m, params)
	case ComputeFlight:
		return runComputeFlight(m, params)
	case ComputeRadar:
		return runComputeRadar(ctx, m, params)
	case ComputeBlueprint:
		return runComputeBlueprint(ctx, m, params)
	case ComputeEvo:
		return runComputeEvo(ctx, m, params)
	case ComputeComp:
		return runComputeComp(m, params)
	default:
		return nil, fmt.Errorf("unsupported compute domain %q", domain)
	}
}

func runComputeAero(ctx context.Context, m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	mach := math.Max(0.01, paramFloat(params, "mach", 0.25))
	alphaDeg := paramFloat(params, "alpha_deg", 4.0)
	betaDeg := paramFloat(params, "beta_deg", 0.0)
	altM := paramFloat(params, "altitude_m", 1500.0)
	computeDerivs := paramBool(params, "compute_derivatives", true)

	span := math.Max(2.0, m.Ref.BRef)
	cRoot := math.Max(0.1, m.Ref.CRef*1.15)
	cTip := math.Max(0.05, m.Ref.CRef*0.85)
	sweep := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w := m.Geometry.Wings[0]
		s0, s1 := w.Sections[0], w.Sections[len(w.Sections)-1]
		if s0.Chord > 0.02 {
			cRoot = s0.Chord
		}
		if s1.Chord > 0.02 {
			cTip = s1.Chord
		}
		sweep = s1.SweepRad
		if sweep == 0 && s0.SweepRad != 0 {
			sweep = s0.SweepRad
		}
		if math.IsNaN(sweep) || math.IsInf(sweep, 0) {
			sweep = 0
		} else if sweep < -1.45 {
			sweep = -1.45
		} else if sweep > 1.45 {
			sweep = 1.45
		}
		ds := math.Abs(s1.SpanY - s0.SpanY)
		if ds > 0.1 {
			if w.Symmetric {
				span = 2.0 * ds
			} else {
				span = ds
			}
		}
	}

	vlmMesh := l2.BuildPlanformMesh("main_wing", span, 10, 4,
		func(eta float64) float64 { return cRoot + eta*(cTip-cRoot) },
		func(eta float64) float64 { return eta * (0.5 * span) * math.Tan(sweep) },
	)
	sol, err := l2.Solve(ctx, vlmMesh, l2.Config{
		Formulation:   l2.FormHorseshoe,
		Mach:          math.Min(0.84, mach),
		Alpha:         alphaDeg * math.Pi / 180.0,
		Beta:          betaDeg * math.Pi / 180.0,
		ComputeDerivs: computeDerivs,
	})
	if err != nil {
		return nil, err
	}

	// Coupled Level-0 parasite drag buildup for total L/D.
	state := (atmo.ISA1976{}).Sample(altM)
	sRef := math.Max(1.0, m.Ref.SRef)
	dragRes := l0.Compute(l0.Config{
		SRef:        sRef,
		AspectRatio: (m.Ref.BRef * m.Ref.BRef) / sRef,
		Components: []l0.ComponentSpec{
			{
				Name:          "main_wing",
				Kind:          l0.CompWing,
				WetArea:       2.05 * sRef,
				CharLength:    math.Max(0.5, m.Ref.CRef),
				ThickRatio:    0.12,
				MaxThickXC:    0.30,
				InterferenceQ: 1.0,
				LaminarFrac:   0.10,
			},
		},
		LeakProtFrac: 0.06,
	}, mach, state)

	cdTotal := dragRes.CD0Total + sol.CDiTrefftz
	ld := 0.0
	if cdTotal > 1e-6 {
		ld = sol.CL / cdTotal
	}

	return map[string]any{
		"revision_id":   m.Revision,
		"mach":          mach,
		"alpha_deg":     alphaDeg,
		"beta_deg":      betaDeg,
		"altitude_m":    altM,
		"CL":            sol.CL,
		"CD0":           dragRes.CD0Total,
		"CDi_trefftz":   sol.CDiTrefftz,
		"CD_total":      cdTotal,
		"L_D":           ld,
		"Cm":            sol.Cm,
		"oswald_e":      sol.OswaldE,
		"sweep_deg":     sweep * 180.0 / math.Pi,
		"diagnostics":   sol.Diag,
		"derivatives":   sol.Derivs,
	}, nil
}

func runComputeProp(m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	cycleType := paramString(params, "cycle_type", "turbofan_high_bpr")
	mach := paramFloat(params, "mach", 0.0)
	altM := paramFloat(params, "altitude_m", 0.0)
	cfg := serverCycleConfig(cycleType)
	st := (atmo.ISA1976{}).Sample(altM)
	pt, err := prop.SolveBraytonPoint(cfg, mach, st.T, st.P, 1.0, 0, 0)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":      m.Revision,
		"cycle_type":       cycleType,
		"mach":             mach,
		"altitude_m":       altM,
		"installed_thrust": pt.InstalledN,
		"tsfc_kg_n_s":      pt.TSFC,
		"stations":         pt.Stations,
	}, nil
}

func serverCycleConfig(cycleType string) prop.CycleConfig {
	switch cycleType {
	case "turbojet":
		return prop.CycleConfig{
			Name: "J85-class", Arch: prop.ArchTurbojet, DesignMassFlowKgS: 20.0, OPR: 6.8, Tt4MaxK: 1200,
			EtaComp: 0.84, EtaHPT: 0.87, EtaLPT: 0.87, EtaBurner: 0.98, PiBurner: 0.96, EtaMechH: 0.99, EtaMechL: 0.99,
			Fuel: prop.FuelJetA, Inlet: prop.InletSpec{Type: prop.InletMIL5008B},
			Nozzle: prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98},
		}
	case "turbofan_low_bpr_ab":
		return prop.CycleConfig{
			Name: "F100-class", Arch: prop.EngineArch("turbofan_mixed_ab"), DesignMassFlowKgS: 110.0, BPR: 0.36, FPR: 3.4, OPR: 30.0,
			Tt4MaxK: 1650, Tt7MaxK: 2050, HasAfterburner: true,
			EtaFan: 0.87, EtaComp: 0.88, EtaHPT: 0.90, EtaLPT: 0.90,
			EtaBurner: 0.99, PiBurner: 0.96, PiMixer: 0.98, PiABDry: 0.98, PiABWet: 0.95, EtaAB: 0.92, EtaMechH: 0.99, EtaMechL: 0.99,
			Fuel: prop.FuelJetA, Inlet: prop.InletSpec{Type: prop.InletMIL5008B},
			Nozzle: prop.NozzleSpec{Type: prop.NozzleType("condi"), Cfg: 0.98},
		}
	default:
		return prop.CycleConfig{
			Name: "CFM56-class", Arch: prop.EngineArch("turbofan_separate"), DesignMassFlowKgS: 320.0, BPR: 5.5, FPR: 1.65, OPR: 32.0,
			Tt4MaxK: 1600, EtaFan: 0.90, EtaComp: 0.89, EtaHPT: 0.91, EtaLPT: 0.91,
			EtaBurner: 0.99, PiBurner: 0.96, EtaMechH: 0.99, EtaMechL: 0.99,
			Fuel: prop.FuelJetA, Inlet: prop.InletSpec{Type: prop.InletSubsonic},
			Nozzle:       prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985},
			BypassNozzle: prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985},
		}
	}
}

func runComputeStructures(m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	nz := paramFloat(params, "load_factor_nz", math.Max(3.8, m.Structure.NLimitPos))
	if nz <= 0 {
		nz = math.Max(3.8, m.Structure.NLimitPos)
	}
	sf := paramFloat(params, "safety_factor", 1.5)
	if sf <= 0 {
		sf = 1.5
	}
	altM := paramFloat(params, "altitude_m", 0.0)
	st := (atmo.ISA1976{}).Sample(altM)
	ms, err := buildMassModel(m).Compute()
	if err != nil {
		return nil, err
	}

	vn := structures.GenerateVnEnvelope(structures.VnInput{
		Standard:   structures.LoadStandard("FAR23_NORMAL"),
		MassKg:     ms.MassKg,
		WingAreaM2: math.Max(1.0, m.Ref.SRef),
		MAC:        math.Max(0.5, m.Ref.CRef),
		AltGeomM:   altM,
		RhoKgM3:    st.Rho,
		CLAlpha:    5.0,
		CLMaxPos:   1.5,
		CLMaxNeg:   1.0,
		VCEAS:      paramFloat(params, "v_cruise_eas_m_s", 65.0),
		VDEAS:      paramFloat(params, "v_dive_eas_m_s", 85.0),
		CustomNMax: m.Structure.NLimitPos,
		CustomNMin: m.Structure.NLimitNeg,
	})

	semiSpan := 0.5 * math.Max(4.0, m.Ref.BRef)
	nSta := 10
	stations := make([]structures.SpanStationLoad, nSta)
	boxes := make([]structures.WingboxStationSpec, nSta)
	totalHalfLift := 0.5 * ms.MassKg * 9.80665 * nz
	for i := 0; i < nSta; i++ {
		eta := float64(i) / float64(nSta-1)
		y := eta * semiSpan
		ell := math.Sqrt(math.Max(0, 1.0-eta*eta))
		stations[i] = structures.SpanStationLoad{
			Y:        y,
			Chord:    math.Max(0.4, m.Ref.CRef) * (1.15 - 0.3*eta),
			LiftPerM: (4.0 * totalHalfLift / (math.Pi * semiSpan)) * ell,
		}
		boxes[i] = structures.WingboxStationSpec{
			Y:             y,
			BoxWidthM:     0.45 * stations[i].Chord,
			BoxHeightM:    0.12 * stations[i].Chord,
			SkinUpperM:    0.0025,
			SkinLowerM:    0.0025,
			SparWebFrontM: 0.003,
			SparWebRearM:  0.003,
			StringerArea:  0.0006 * (1.0 - 0.5*eta),
			StringerPitch: 0.15,
			RibSpacingM:   0.50,
			Material:      structures.MatAl2024T3,
		}
	}
	diag := structures.IntegrateSpanLoads("main_wing", stations, nil, nz, 0.05, 0)
	wb := structures.EvaluateWingbox(m.Revision, boxes, diag, sf)

	return map[string]any{
		"revision_id":     m.Revision,
		"mass_kg":         ms.MassKg,
		"vs1_m_s":         vn.VS1,
		"va_m_s":          vn.VA,
		"vc_m_s":          vn.VC,
		"vd_m_s":          vn.VD,
		"n_max":           vn.NMax,
		"n_min":           vn.NMin,
		"wingbox_min_mos": wb.MinOverallMoS,
		"wingbox_pass":    wb.MinOverallMoS >= 0,
	}, nil
}

type serverAeroProvider struct{ ref model.ReferenceGeom }

func (a serverAeroProvider) RefGeom() model.ReferenceGeom { return a.ref }
func (a serverAeroProvider) Lookup(q *flight.AeroQuery, out *flight.AeroCoeffs) error {
	cl := 0.25 + 4.8*q.Alpha + 0.45*q.Controls[model.SlotElevator]
	ar := (a.ref.BRef * a.ref.BRef) / math.Max(1.0, a.ref.SRef)
	cd := 0.028 + (cl*cl)/(math.Pi*ar*0.82)
	cy := -0.45*q.Beta + 0.18*q.Controls[model.SlotRudder]
	ca, sa := math.Cos(q.Alpha), math.Sin(q.Alpha)
	out.CL, out.CD, out.CY = cl, cd, cy
	out.CX = -cd*ca + cl*sa
	out.CZ = -cd*sa - cl*ca
	out.Cl = -0.09*q.Beta - 0.45*q.PHat + 0.12*q.RHat - 0.18*q.Controls[model.SlotAileron]
	out.Cm = 0.04 - 0.65*q.Alpha - 12.0*q.QHat - 1.15*q.Controls[model.SlotElevator]
	out.Cn = 0.08*q.Beta - 0.14*q.RHat - 0.08*q.Controls[model.SlotRudder]
	return nil
}

type serverPropProvider struct{ maxThrustN float64 }

func (p serverPropProvider) Evaluate(in *prop.PropQuery, out *prop.PropState) error {
	st := (atmo.ISA1976{}).Sample(in.AltGeom)
	thrust := p.maxThrustN * in.PLA * math.Pow(st.Rho/1.225, 0.75)
	out.ForceBody = math3d.Vec3{X: thrust}
	out.NetThrustN = thrust
	out.GrossThrustN = thrust
	out.FuelFlowKgS = thrust * 1.6e-5
	return nil
}
func (p serverPropProvider) Reset(*prop.PropQuery) error { return nil }
func (p serverPropProvider) Clone() prop.PropulsionModel { return p }

func runComputeFlight(m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	ms, err := buildMassModel(m).Compute()
	if err != nil {
		return nil, err
	}
	maxT := 4500.0
	if len(m.Propulsion) > 0 && m.Propulsion[0].MaxThrustN > 0 {
		cnt := m.Propulsion[0].Count
		if cnt < 1 {
			cnt = 1
		}
		maxT = m.Propulsion[0].MaxThrustN * float64(cnt)
	}
	ac := &flight.Aircraft6DOF{
		Aero: serverAeroProvider{ref: model.ReferenceGeom{
			SRef: math.Max(1.0, m.Ref.SRef), BRef: math.Max(2.0, m.Ref.BRef), CRef: math.Max(0.5, m.Ref.CRef), MRCCAD: ms.CGCAD,
		}},
		Atmo:     flight.StandardAtmo{},
		Prop:     serverPropProvider{maxThrustN: maxT},
		MassKg:   ms.MassKg,
		CGCAD:    ms.CGCAD,
		IBody:    ms.I,
		IInvBody: ms.IInv,
	}
	alt := paramFloat(params, "altitude_m", 1500.0)
	st := (atmo.ISA1976{}).Sample(alt)
	tas := paramFloat(params, "eas_m_s", 55.0)
	if mach := paramFloat(params, "mach", 0); mach > 0 {
		tas = atmo.TASFromMach(mach, st)
	}
	res, err := flight.SolveTrim(ac, flight.TrimRequest{
		Mode:       flight.TrimLevelCruise,
		TAS:        tas,
		AltM:       alt,
		GammaRad:   paramFloat(params, "gamma_deg", 0) * math.Pi / 180.0,
		BankPhiRad: paramFloat(params, "bank_deg", 0) * math.Pi / 180.0,
		BetaRad:    paramFloat(params, "beta_deg", 0) * math.Pi / 180.0,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":  m.Revision,
		"converged":    res.Diagnostics.Converged,
		"alpha_deg":    res.AlphaRad * 180.0 / math.Pi,
		"beta_deg":     res.BetaRad * 180.0 / math.Pi,
		"tas_m_s":      tas,
		"mach":         tas / st.SpeedOfSound,
		"elevator_deg": res.Input.Controls[model.SlotElevator] * 180.0 / math.Pi,
		"throttle":     res.Input.PLA,
	}, nil
}

func runComputeRadar(ctx context.Context, m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	isStealth := paramBool(params, "apply_ram", m.Meta.ID == "aperture-5thgen-stealth" || m.Meta.Classification == "stealth_fighter")
	var cfg radarbridge.FighterEvalConfig
	if isStealth {
		cfg = radarbridge.DefaultStealthEvalConfig()
	} else {
		cfg = radarbridge.Default4thGenEvalConfig()
	}
	if b := paramString(params, "band", ""); b != "" {
		cfg.FreqHz = radarBandFreqHz(b)
	}
	if f := paramFloat(params, "freq_hz", 0); f > 0 {
		cfg.FreqHz = f
	}
	if alt := paramFloat(params, "altitude_m", 0); alt > 0 {
		cfg.AltM = alt
	}
	if mach := paramFloat(params, "mach", 0); mach > 0 {
		cfg.Mach = mach
	}
	if step := paramFloat(params, "sweep_step_deg", 0); !math.IsNaN(step) && !math.IsInf(step, 0) && step > 0 {
		if step < 0.5 {
			step = 0.5
		}
		cfg.SweepStepDeg = step
	}
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":    m.Revision,
		"aircraft_name":  rep.AircraftName,
		"freq_hz":        cfg.FreqHz,
		"panel_count":    rep.PanelCount,
		"rcs":            rep.RCS,
		"stealth_audit":  rep.StealthAudit,
		"exhaust_temp_k": rep.ExhaustTempK,
		"ir_mwir":        rep.IRMWIR,
		"ir_lwir":        rep.IRLWIR,
	}, nil
}

func radarBandFreqHz(band string) float64 {
	switch strings.ToUpper(band) {
	case "VHF":
		return 150e6
	case "UHF":
		return 450e6
	case "L":
		return 1.3e9
	case "S":
		return 3.0e9
	case "C":
		return 5.5e9
	case "KU":
		return 15.0e9
	case "KA":
		return 35.0e9
	default:
		return 10.0e9
	}
}

func runComputeBlueprint(ctx context.Context, m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	sheetFmt := standards.SheetFormat(strings.ToUpper(paramString(params, "sheet_format", "ISO_A1")))
	units := standards.UnitsMM
	if paramString(params, "units_drawing", "mm") == "in" {
		units = standards.UnitsIN
	}
	proj := standards.ProjectionThirdAngle
	if paramString(params, "projection", "third_angle") == "first_angle" {
		proj = standards.ProjectionFirstAngle
	}
	res, err := blueprintbridge.ExportModelTDP(ctx, m, blueprintbridge.ExportOptions{
		SheetFormat:          sheetFmt,
		Units:                units,
		Projection:           proj,
		AllowPrototypeWaiver: !paramBool(params, "require_dfm_pass", false),
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":     m.Revision,
		"archive_sha256":  res.Bundle.ArchiveSHA,
		"archive_bytes":   len(res.Bundle.ArchiveBytes),
		"sheet_count":     len(res.Package.Sheets),
		"cnc_part_count":  len(res.Package.Nesting.Placements),
		"bom_line_items":  len(res.Package.BOM.Items),
		"fastener_joints": len(res.Sizing.FastenerJoints),
		"wingbox_min_mos": res.Sizing.MinOverallMoS,
		"clash_count":     len(res.Clashes),
		"mass_kg":         res.Inertia.MassKg,
		"dfm_passed":      res.Package.DFMReport.Passed,
	}, nil
}

func runComputeEvo(ctx context.Context, m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	partStr := paramString(params, "part", string(evo.PartAirfoilCST))
	if partStr == "stealth_tail" {
		partStr = string(evo.PartStealthChineTail)
	}
	popSize := paramInt(params, "population", 8)
	if popSize < 2 {
		popSize = 2
	} else if popSize > 128 {
		popSize = 128
	}
	gens := paramInt(params, "generations", 3)
	if gens < 1 {
		gens = 1
	} else if gens > 200 {
		gens = 200
	}
	cfg := evo.EvolutionConfig{
		Part:               evo.PartKind(partStr),
		Backend:            evo.ComputeBackendKind(paramString(params, "backend", string(evo.BackendCPU))),
		ColabGPU:           evo.ColabGPU(paramString(params, "colab_gpu", string(evo.ColabGPUL4))),
		PopSize:            popSize,
		Generations:        gens,
		Seed:               int64(paramInt(params, "seed", 42)),
		FlightMach:         paramFloat(params, "flight_mach", 0.25),
		AltitudeM:          paramFloat(params, "altitude_m", 3000.0),
		AlphaDeg:           paramFloat(params, "alpha_deg", 3.0),
		UseNeuralSurrogate: paramBool(params, "use_surrogate", true),
	}
	res, err := evo.RunEvolution(ctx, m, cfg, nil)
	if err != nil {
		return nil, err
	}
	sanitizeCand := func(c evo.Candidate) evo.Candidate {
		if math.IsNaN(c.CrowdingDist) || math.IsInf(c.CrowdingDist, 0) {
			c.CrowdingDist = 1e9
		}
		for i := range c.Objectives {
			if math.IsNaN(c.Objectives[i]) || math.IsInf(c.Objectives[i], 0) {
				c.Objectives[i] = 0
			}
		}
		return c
	}
	res.Baseline = sanitizeCand(res.Baseline)
	res.Best = sanitizeCand(res.Best)
	for i := range res.ParetoFront {
		res.ParetoFront[i] = sanitizeCand(res.ParetoFront[i])
	}
	return map[string]any{
		"revision_id":    m.Revision,
		"part":           res.Part,
		"backend_used":   res.BackendUsed,
		"routing_reason": res.RoutingReason,
		"elapsed_ms":     res.ElapsedMS,
		"baseline":       res.Baseline,
		"best":           res.Best,
		"pareto_count":   len(res.ParetoFront),
		"generations":    len(res.History),
	}, nil
}

func runComputeComp(m *model.AircraftModel, params map[string]any) (map[string]any, error) {
	sub := paramString(params, "analysis", "sizing")
	switch sub {
	case "thermal":
		mach := paramFloat(params, "mach", 2.2)
		altM := paramFloat(params, "altitude_m", 15000.0)
		mats := thermal.AllMaterials()
		if len(mats) == 0 {
			return nil, fmt.Errorf("no thermal materials available")
		}
		baseMat := mats[0]
		if len(mats) >= 3 {
			baseMat = mats[2]
		}
		zones := thermal.DefaultAirframeZones(baseMat)
		fc := thermal.FlightCondition{Mach: mach, AltitudeM: altM}
		zoneResults := make([]*thermal.ZoneResult, 0, len(zones))
		maxTeqK := 0.0
		for _, z := range zones {
			zr, err := thermal.SolveEquilibrium(z, fc)
			if err != nil {
				return nil, err
			}
			if zr.TEquilibriumK > maxTeqK {
				maxTeqK = zr.TEquilibriumK
			}
			zoneResults = append(zoneResults, zr)
		}
		return map[string]any{
			"revision_id":   m.Revision,
			"analysis":      "thermal",
			"mach":          mach,
			"altitude_m":    altM,
			"peak_eq_temp_k": maxTeqK,
			"zones":         zoneResults,
		}, nil

	default: // "sizing"
		ar := (m.Ref.BRef * m.Ref.BRef) / math.Max(1.0, m.Ref.SRef)
		req := sizing.Requirements{
			Propulsion:    sizing.PropulsionKind(paramString(params, "propulsion", string(sizing.PropPistonProp))),
			Polar:         sizing.AeroPolar{CD0: 0.025, AspectRatio: ar, OswaldE: 0.80, CLMaxClean: 1.5, CLMaxTakeoff: 1.7, CLMaxLanding: 2.0},
			VStallMS:      paramFloat(params, "v_stall_m_s", 26.0),
			TakeoffFieldM: paramFloat(params, "takeoff_field_m", 600.0),
			CruiseMach:    paramFloat(params, "cruise_mach", 0.22),
			CruiseAltM:    paramFloat(params, "cruise_alt_m", 2500.0),
			CeilingAltM:   4500.0,
		}
		diag, err := sizing.ComputeDiagram(req)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"revision_id": m.Revision,
			"analysis":    "sizing",
			"diagram":     diag,
		}, nil
	}
}

func buildMassModel(m *model.AircraftModel) *mass.MassModel {
	mm := &mass.MassModel{
		MAC:       math.Max(0.5, m.Ref.CRef),
		LEMACXCAD: m.Ref.MRCCAD.X - 0.25*m.Ref.CRef,
	}
	for _, it := range m.MassItems {
		mm.Items = append(mm.Items, mass.MassItem{
			ID:       it.ID,
			Category: it.Category,
			MassKg:   it.MassKg,
			PosCAD:   it.CGCAD,
			LocalI:   it.InertiaKgM2,
			Active:   true,
		})
	}
	if len(mm.Items) == 0 {
		mm.Items = []mass.MassItem{
			{ID: "airframe", Category: "structure", MassKg: 750, PosCAD: m.Ref.MRCCAD, LocalI: math3d.Mat3{1200, 0, 0, 0, 1800, 0, 0, 0, 2600}, Active: true},
			{ID: "fuel", Category: "fuel", MassKg: 180, PosCAD: m.Ref.MRCCAD, Active: true},
			{ID: "payload", Category: "payload", MassKg: 180, PosCAD: m.Ref.MRCCAD, Active: true},
		}
	}
	return mm
}

func paramFloat(params map[string]any, key string, def float64) float64 {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	var out float64
	switch x := v.(type) {
	case float64:
		out = x
	case float32:
		out = float64(x)
	case int:
		out = float64(x)
	case int64:
		out = float64(x)
	default:
		return def
	}
	if math.IsNaN(out) || math.IsInf(out, 0) {
		return def
	}
	return out
}

func paramInt(params map[string]any, key string, def int) int {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case int:
		return x
	case int64:
		if x < math.MinInt32 || x > math.MaxInt32 {
			return def
		}
		return int(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x < math.MinInt32 || x > math.MaxInt32 {
			return def
		}
		return int(x)
	default:
		return def
	}
}

func paramBool(params map[string]any, key string, def bool) bool {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

func paramString(params map[string]any, key string, def string) string {
	v, ok := params[key]
	if !ok || v == nil {
		return def
	}
	s, ok := v.(string)
	if !ok || s == "" {
		return def
	}
	return s
}
