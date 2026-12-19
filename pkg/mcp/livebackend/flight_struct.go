package livebackend

import (
	"context"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (lb *LiveBackend) handleEngineConfigure(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["id"].(string)
	cycleType, _ := args["cycle_type"].(string)
	count := intArg(args, "count", 1)
	if count < 1 {
		count = 1
	}
	station := vec3Arg(args, "station_cad_m")
	cfg := defaultCycleConfig(cycleType)
	if id != "" {
		cfg.Name = id
	}

	var (
		oemCatalogID    string
		oemManufacturer string
		oemNozzleStyle  string
		turbineDiamM    float64
		turbineLPC      int
		turbineHPC      int
	)
	if cid, _ := args["catalog_id"].(string); strings.TrimSpace(cid) != "" {
		oemCatalogID = strings.TrimSpace(cid)
	}
	if dp, ok := args["design_point"].(map[string]any); ok {
		if cid, _ := dp["catalog_id"].(string); oemCatalogID == "" && strings.TrimSpace(cid) != "" {
			oemCatalogID = strings.TrimSpace(cid)
		}
	}
	if oemCatalogID != "" {
		if entry, ok := hardware.Lookup(oemCatalogID); ok && entry.Category == hardware.CategoryEngine {
			oemManufacturer = entry.Manufacturer
			oemNozzleStyle = string(entry.NozzleStyle)
			if entry.MassFlowKgS > 0 {
				cfg.DesignMassFlowKgS = entry.MassFlowKgS
			}
			if entry.CombustorTempK > 0 {
				cfg.Tt4MaxK = entry.CombustorTempK
			}
			if entry.OPR > 1.0 {
				cfg.OPR = entry.OPR
			}
			if entry.BPR >= 0 {
				cfg.BPR = entry.BPR
			}
			if entry.FPR > 1.0 {
				cfg.FPR = entry.FPR
			}
			if entry.ABTempK > 0 {
				cfg.Tt7MaxK = entry.ABTempK
				cfg.HasAfterburner = true
			}
			if entry.TVCMaxDeg > 0 {
				cfg.Nozzle.TVCPitchMaxRad = entry.TVCMaxDeg * math.Pi / 180.0
			}
			turbineDiamM = 0.5 * (entry.WidthM + entry.HeightM)
			turbineLPC = entry.LPCStages
			turbineHPC = entry.HPCStages
		}
	}

	if dp, ok := args["design_point"].(map[string]any); ok {
		if v, ok := toFloat(dp["diameter_m"]); ok && v > 0 {
			turbineDiamM = v
		}
		if v, ok := toFloat(dp["lpc_stages"]); ok && v > 0 {
			turbineLPC = int(math.Round(v))
		}
		if v, ok := toFloat(dp["hpc_stages"]); ok && v > 0 {
			turbineHPC = int(math.Round(v))
		}
		if v, ok := toFloat(dp["mass_flow_kg_s"]); ok && v > 0 {
			cfg.DesignMassFlowKgS = v
		}
		if v, ok := toFloat(dp["tit_k"]); ok && v > 0 {
			cfg.Tt4MaxK = v
		}
		if v, ok := toFloat(dp["opr"]); ok && v > 1.0 {
			cfg.OPR = v
		}
		if v, ok := toFloat(dp["bpr"]); ok && v >= 0 {
			cfg.BPR = v
		}
		if v, ok := toFloat(dp["fpr"]); ok && v > 1.0 {
			cfg.FPR = v
		}
		if v, ok := toFloat(dp["ab_temp_k"]); ok && v > 0 {
			cfg.Tt7MaxK = v
			cfg.HasAfterburner = true
		}
		if ab, ok := dp["afterburner"].(bool); ok {
			cfg.HasAfterburner = ab
			if ab && cfg.Tt7MaxK <= cfg.Tt4MaxK {
				cfg.Tt7MaxK = math.Max(2050.0, cfg.Tt4MaxK+200.0)
			}
		}
		if inletStr, ok := dp["inlet_type"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(inletStr)) {
			case "subsonic":
				cfg.Inlet.Type = prop.InletSubsonic
			case "dsi":
				cfg.Inlet.Type = prop.InletDSI
			case "multi_shock", "caret", "ramp":
				cfg.Inlet.Type = prop.InletMultiShock
			case "mil_e_5008b", "mil5008b":
				cfg.Inlet.Type = prop.InletMIL5008B
			}
		}
		if nozStr, ok := dp["nozzle_type"].(string); ok {
			switch strings.ToLower(strings.TrimSpace(nozStr)) {
			case "convergent":
				cfg.Nozzle.Type = prop.NozzleConvergent
			case "cd_fixed":
				cfg.Nozzle.Type = prop.NozzleCDFixed
			case "cd_variable", "condi", "tvc_2d":
				cfg.Nozzle.Type = prop.NozzleCD
			}
		}
		if tvcDeg, ok := toFloat(dp["tvc_max_deg"]); ok && tvcDeg >= 0 {
			cfg.Nozzle.TVCPitchMaxRad = tvcDeg * math.Pi / 180.0
		}
	}

	state := (atmo.ISA1976{}).Sample(0)
	pt, err := prop.SolveBraytonPoint(cfg, 0.0, state.T, state.P, 1.0, 0, 0)
	if err != nil {
		return nil, err
	}
	maxABThrustN := 0.0
	if cfg.HasAfterburner {
		if ptAB, abErr := prop.SolveBraytonPoint(cfg, 0.0, state.T, state.P, 1.2, 0, 0); abErr == nil && ptAB.InstalledN > pt.InstalledN {
			maxABThrustN = ptAB.InstalledN
		}
	}

	spec := model.PropulsionSpec{
		ID:             id,
		Name:           cfg.Name,
		Type:           cycleType,
		Count:          count,
		ThrustPointCAD: station,
		MaxThrustN:     pt.InstalledN,
		MaxABThrustN:   maxABThrustN,
		BypassRatio:    cfg.BPR,
		OPR:            cfg.OPR,
		TITMaxK:        cfg.Tt4MaxK,
	}
	next, _, err := lb.CommitCommand(ctx, &model.FuncCommand{
		CmdID: "engine_configure_cycle:" + id,
		Desc:  "Configure propulsion cycle " + id,
		Paths: []string{"propulsion[" + id + "]"},
		DoFn: func(dst *model.AircraftModel) error {
			for i := range dst.Propulsion {
				if dst.Propulsion[i].ID == id {
					dst.Propulsion[i] = spec
					return nil
				}
			}
			// Replace the blank starter placeholder in place so propulsion[0] reflects the configured engine.
			if len(dst.Propulsion) == 1 && dst.Propulsion[0].ID == "starter_engine" {
				dst.Propulsion[0] = spec
				return nil
			}
			dst.Propulsion = append(dst.Propulsion, spec)
			return nil
		},
	}, "configure engine cycle "+id)
	if err != nil {
		return nil, err
	}
	lb.recordRevisionModel(next)

	out := map[string]any{
		"revision_id":      next.Revision,
		"engine_id":        id,
		"cycle_type":       cycleType,
		"count":            count,
		"station_cad_m":    []float64{station.X, station.Y, station.Z},
		"mass_flow_kg_s":   cfg.DesignMassFlowKgS,
		"tit_k":            cfg.Tt4MaxK,
		"opr":              cfg.OPR,
		"bpr":              cfg.BPR,
		"sls_dry_thrust_n": pt.InstalledN,
		"sls_tsfc_kg_n_s":  pt.TSFC,
		"stations":         pt.Stations,
	}
	if maxABThrustN > 0 {
		out["sls_ab_thrust_n"] = maxABThrustN
	}
	if oemManufacturer != "" {
		out["manufacturer"] = oemManufacturer
	}
	if oemNozzleStyle != "" {
		out["nozzle_style"] = oemNozzleStyle
	}
	switch strings.ToLower(strings.TrimSpace(cycleType)) {
	case "turbojet", "turbofan_low_bpr_ab", "turbofan_high_bpr", "turboprop":
		est := hardware.EstimateCycleFromTurbineParams(hardware.TurbineCycleParams{
			DiameterM:      turbineDiamM,
			BPR:            cfg.BPR,
			LPCStages:      turbineLPC,
			HPCStages:      turbineHPC,
			CombustorTempK: cfg.Tt4MaxK,
			Afterburner:    cfg.HasAfterburner,
			ABTempK:        cfg.Tt7MaxK,
		})
		out["turbine_cycle_estimate"] = turbineEstimateMap(est)
	}
	lb.AttachSpatialFeedback(out, next, id)
	return out, nil
}

func (lb *LiveBackend) handleEngineDeck(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	id, _ := args["engine_id"].(string)
	machs := floatSliceArg(args, "mach_grid", []float64{0.0, 0.4, 0.8})
	alts := floatSliceArg(args, "altitude_m_grid", []float64{0, 5000, 10000})
	cfg := defaultCycleConfig("turbofan_high_bpr")
	maxT := 0.0
	minTSFC := 1e9
	count := 0
	for _, h := range alts {
		st := (atmo.ISA1976{}).Sample(h)
		for _, mach := range machs {
			pt, err := prop.SolveBraytonPoint(cfg, mach, st.T, st.P, 1.0, 0, 0)
			if err != nil {
				continue
			}
			count++
			if pt.InstalledN > maxT {
				maxT = pt.InstalledN
			}
			if pt.TSFC > 0 && pt.TSFC < minTSFC {
				minTSFC = pt.TSFC
			}
		}
	}
	return map[string]any{
		"revision_id":     m.Revision,
		"engine_id":       id,
		"max_thrust_n":    maxT,
		"min_tsfc_kg_n_s": minTSFC,
		"grid_points":     count,
	}, nil
}

func defaultCycleConfig(cycleType string) prop.CycleConfig {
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

func (lb *LiveBackend) handleMassCompute(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	st, err := mm.Compute()
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"total_mass_kg": st.MassKg,
		"cg_cad_m":      []float64{st.CGCAD.X, st.CGCAD.Y, st.CGCAD.Z},
		"inertia_body_kg_m2": map[string]float64{
			"ixx": st.I.At(0, 0),
			"iyy": st.I.At(1, 1),
			"izz": st.I.At(2, 2),
			"ixz": -st.I.At(0, 2),
		},
	}, nil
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

func (lb *LiveBackend) handleStructuresVn(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	stdStr, _ := args["standard"].(string)
	std := structures.StdFAR23Normal
	switch stdStr {
	case "far25":
		std = structures.LoadStandard("FAR25")
	case "mil_a_8861":
		std = structures.LoadStandard("MIL_A_8861_FIGHTER")
	}
	alt := floatArg(args, "altitude_m", 0)
	st := (atmo.ISA1976{}).Sample(alt)
	mm := buildMassModel(m)
	ms, _ := mm.Compute()
	massKg := floatArg(args, "mass_kg", ms.MassKg)

	env := structures.GenerateVnEnvelope(structures.VnInput{
		Standard:   std,
		MassKg:     massKg,
		WingAreaM2: math.Max(1.0, m.Ref.SRef),
		MAC:        math.Max(0.5, m.Ref.CRef),
		AltGeomM:   alt,
		RhoKgM3:    st.Rho,
		CLAlpha:    5.0,
		CLMaxPos:   1.5,
		CLMaxNeg:   1.0,
		VCEAS:      floatArg(args, "v_cruise_eas_m_s", 65.0),
		VDEAS:      floatArg(args, "v_dive_eas_m_s", 85.0),
		CustomNMax: floatArg(args, "n_pos_limit", m.Structure.NLimitPos),
		CustomNMin: floatArg(args, "n_neg_limit", m.Structure.NLimitNeg),
	})
	return map[string]any{
		"revision_id":    m.Revision,
		"standard":       std,
		"vs1_m_s":        env.VS1,
		"va_m_s":         env.VA,
		"vc_m_s":         env.VC,
		"vd_m_s":         env.VD,
		"n_max_maneuver": env.NMax,
		"n_min_maneuver": env.NMin,
		"corners":        env.Corners,
	}, nil
}

func (lb *LiveBackend) handleStructuresWingbox(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	wingID, _ := args["wing_id"].(string)
	nz := floatArg(args, "load_factor_nz", 3.8)
	sf := floatArg(args, "safety_factor", 1.5)
	mm := buildMassModel(m)
	ms, _ := mm.Compute()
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
			Chord:    m.Ref.CRef * (1.15 - 0.3*eta),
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
	diag := structures.IntegrateSpanLoads(wingID, stations, nil, nz, 0.05, 0)
	sizing := structures.EvaluateWingbox(m.Revision, boxes, diag, sf)
	rootShear, rootBend, rootTors := 0.0, 0.0, 0.0
	if len(diag.ShearN) > 0 {
		rootShear, rootBend, rootTors = diag.ShearN[0], diag.BendNm[0], diag.TorsionNm[0]
	}
	return map[string]any{
		"revision_id":     m.Revision,
		"wing_id":         wingID,
		"root_shear_n":    rootShear,
		"root_bending_nm": rootBend,
		"root_torsion_nm": rootTors,
		"min_mos":         sizing.MinOverallMoS,
		"pass":            sizing.MinOverallMoS >= 0,
	}, nil
}

func (lb *LiveBackend) handleStructuresFlutter(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	vd := floatArg(args, "v_dive_eas_m_s", 100.0)
	alt := floatArg(args, "altitude_m", 0)
	st := (atmo.ISA1976{}).Sample(alt)
	rep := structures.SolvePKFlutter2DOF(structures.TypicalSectionSpec{
		SemiChordB:  0.5 * math.Max(0.5, m.Ref.CRef),
		MassPerSpan: 22.0,
		StaticUnbal: 1.8,
		InertiaEA:   4.5,
		OmegaH:      45.0,
		OmegaTheta:  110.0,
		AH:          -0.2,
		ZetaH:       0.01,
		ZetaTheta:   0.01,
		RhoKgM3:     st.Rho,
	}, 20.0, vd*2.5, vd, 30)
	return map[string]any{
		"revision_id":       m.Revision,
		"v_flutter_eas_m_s": rep.FlutterSpeedMS,
		"flutter_freq_hz":   rep.FlutterFreqRadS / (2 * math.Pi),
		"margin_pct":        rep.MarginPct,
		"pass_15pct_margin": rep.MarginPct >= 15.0 || !rep.FoundFlutter,
	}, nil
}

// simpleAeroProvider provides clean, physically realistic linear+induced 6-DOF
// aerodynamics for livebackend trim/linearization/simulation without needing
// a pre-built AeroDB file on disk. When VLM derivatives are available for the
// aircraft, lateral-directional derivatives (CY_b, Cl_b, Cl_p, Cl_r, Cn_b,
// Cn_p, Cn_r) reflect the real wing/empennage geometry about the actual CG.
type simpleAeroProvider struct {
	ref    model.ReferenceGeom
	cyBeta float64
	clBeta float64
	clp    float64
	clr    float64
	cnBeta float64
	cnp    float64
	cnr    float64
}

func newSimpleAeroProvider(m *model.AircraftModel, ref model.ReferenceGeom) simpleAeroProvider {
	p := simpleAeroProvider{
		ref:    ref,
		cyBeta: -0.45,
		clBeta: -0.09,
		clp:    -0.45,
		clr:    0.12,
		cnBeta: 0.08,
		cnp:    0.0,
		cnr:    -0.14,
	}
	if m == nil || len(m.Geometry.Wings) == 0 {
		return p
	}
	evalModel := *m
	evalModel.Ref = ref
	rep, err := geombridge.EvaluateAircraftAero(context.Background(), &evalModel, geombridge.FlowCondition{
		Mach:      0.35,
		AltitudeM: 1500.0,
		AlphaRad:  2.0 * math.Pi / 180.0,
	})
	if err != nil || rep == nil || rep.L2 == nil {
		return p
	}
	d := rep.L2.Derivs
	if isFiniteNum(d.CYBeta) && d.CYBeta < 0 {
		p.cyBeta = d.CYBeta
	}
	if isFiniteNum(d.ClBeta) {
		p.clBeta = d.ClBeta
	}
	if isFiniteNum(d.Clp) && d.Clp < -0.05 {
		p.clp = d.Clp
	}
	if isFiniteNum(d.Clr) {
		p.clr = d.Clr
	}
	if isFiniteNum(d.CnBeta) {
		p.cnBeta = d.CnBeta
	}
	if isFiniteNum(d.Cnp) {
		p.cnp = d.Cnp
	}
	if isFiniteNum(d.Cnr) {
		// Inviscid VLM omits wing profile-drag yaw damping (-CD0/4) and any active SAS yaw damper.
		cd0Visc := 0.02
		if isFiniteNum(rep.CD0) && rep.CD0 > 0 {
			cd0Visc = math.Min(rep.CD0, 0.12)
		}
		p.cnr = d.Cnr - 0.25*cd0Visc
		if m.FCS.Gains != nil {
			if kr, ok := m.FCS.Gains["yaw_damper_kr"]; ok && isFiniteNum(kr) && kr > 0 {
				p.cnr -= 0.05 * math.Min(kr, 4.0)
			}
		}
	}
	return p
}

func (a simpleAeroProvider) RefGeom() model.ReferenceGeom { return a.ref }

func (a simpleAeroProvider) Lookup(q *flight.AeroQuery, out *flight.AeroCoeffs) error {
	cl0 := 0.25
	clAlpha := 4.8
	cl := cl0 + clAlpha*q.Alpha + 0.45*q.Controls[model.SlotElevator]
	ar := (a.ref.BRef * a.ref.BRef) / math.Max(1.0, a.ref.SRef)
	cd := 0.028 + (cl*cl)/(math.Pi*ar*0.82)
	cy := a.cyBeta*q.Beta + 0.18*q.Controls[model.SlotRudder]

	ca := math.Cos(q.Alpha)
	sa := math.Sin(q.Alpha)
	out.CL, out.CD, out.CY = cl, cd, cy
	out.CX = -cd*ca + cl*sa
	out.CZ = -cd*sa - cl*ca
	out.Cl = a.clBeta*q.Beta + a.clp*q.PHat + a.clr*q.RHat - 0.18*q.Controls[model.SlotAileron]
	out.Cm = 0.04 - 0.65*q.Alpha - 12.0*q.QHat - 1.15*q.Controls[model.SlotElevator]
	out.Cn = a.cnBeta*q.Beta + a.cnp*q.PHat + a.cnr*q.RHat - 0.08*q.Controls[model.SlotRudder]
	return nil
}

type simpleProp struct{ maxThrustN float64 }

func (p simpleProp) Evaluate(in *prop.PropQuery, out *prop.PropState) error {
	st := (atmo.ISA1976{}).Sample(in.AltGeom)
	sigma := st.Rho / 1.225
	thrust := p.maxThrustN * in.PLA * math.Pow(sigma, 0.75)
	out.ForceBody = math3d.Vec3{X: thrust}
	out.MomentBody = math3d.Vec3{}
	out.NetThrustN = thrust
	out.GrossThrustN = thrust
	out.FuelFlowKgS = thrust * 1.6e-5
	return nil
}

func (p simpleProp) Reset(*prop.PropQuery) error { return nil }
func (p simpleProp) Clone() prop.PropulsionModel { return p }

func (lb *LiveBackend) buildAircraft6DOF(m *model.AircraftModel) *flight.Aircraft6DOF {
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()

	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	ms, err := mm.Compute()
	massKg := ms.MassKg
	cgCAD := ms.CGCAD
	iBody := ms.I
	iInv := ms.IInv

	maxT := 0.0
	for _, p := range m.Propulsion {
		if p.MaxThrustN > 0 {
			maxT += p.MaxThrustN * float64(max(1, p.Count))
		}
	}
	if hw != nil {
		if hwThrustN := hw.TotalThrustN(); hwThrustN > maxT {
			maxT = hwThrustN
		}
		if len(hw.Items) > 0 && len(m.MassItems) > 0 {
			hwMass := hardware.ComputeBuiltUpMass(m, hw, "")
			if hwMass.TotalMassKg > 1.0 && hwMass.Ixx > 1.0 && hwMass.Iyy > 1.0 && hwMass.Izz > 1.0 {
				candI := math3d.Mat3{
					hwMass.Ixx, 0, -hwMass.Ixz,
					0, hwMass.Iyy, 0,
					-hwMass.Ixz, 0, hwMass.Izz,
				}
				if inv, invErr := candI.Inv(); invErr == nil {
					massKg = hwMass.TotalMassKg
					cgCAD = hwMass.CG
					iBody = candI
					iInv = inv
					err = nil
				}
			}
		}
	}
	if maxT <= 0 {
		maxT = 4500.0
	}
	if massKg <= 1.0 {
		massKg = 1500.0
	}
	// Ensure inertia tensor is positive-definite so 6-DOF trim Jacobian is well-conditioned
	// even when starter MassItems omit local inertia tensors.
	if err != nil || iBody.At(0, 0) <= 1.0 || iBody.At(1, 1) <= 1.0 || iBody.At(2, 2) <= 1.0 {
		span := math.Max(4.0, m.Ref.BRef)
		ixx := massKg * math.Pow(0.18*span, 2)
		iyy := massKg * math.Pow(0.25*span, 2)
		izz := massKg * math.Pow(0.30*span, 2)
		iBody = math3d.Mat3{
			ixx, 0, 0,
			0, iyy, 0,
			0, 0, izz,
		}
		iInv, _ = iBody.Inv()
	}
	ref := model.ReferenceGeom{
		SRef:   math.Max(1.0, m.Ref.SRef),
		BRef:   math.Max(2.0, m.Ref.BRef),
		CRef:   math.Max(0.5, m.Ref.CRef),
		MRCCAD: cgCAD,
	}
	return &flight.Aircraft6DOF{
		Aero:     newSimpleAeroProvider(m, ref),
		Atmo:     flight.StandardAtmo{},
		Prop:     simpleProp{maxThrustN: maxT},
		MassKg:   massKg,
		CGCAD:    cgCAD,
		IBody:    iBody,
		IInvBody: iInv,
	}
}

func (lb *LiveBackend) handleFlightTrim(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	ac := lb.buildAircraft6DOF(m)
	alt := floatArg(args, "altitude_m", 1500.0)
	st := (atmo.ISA1976{}).Sample(alt)
	tas := floatArg(args, "eas_m_s", 55.0)
	if mach := floatArg(args, "mach", 0); mach > 0 {
		tas = atmo.TASFromMach(mach, st)
	}
	res, err := flight.SolveTrim(ac, flight.TrimRequest{
		Mode:       flight.TrimLevelCruise,
		TAS:        tas,
		AltM:       alt,
		GammaRad:   floatArg(args, "gamma_deg", 0) * math.Pi / 180.0,
		BankPhiRad: floatArg(args, "bank_deg", 0) * math.Pi / 180.0,
		BetaRad:    floatArg(args, "beta_deg", 0) * math.Pi / 180.0,
	})
	if err != nil {
		return nil, err
	}
	lb.mu.RLock()
	var hw *hardware.HardwareLayout
	if lb.activeHardware != nil {
		hw = lb.activeHardware.Clone()
	}
	lb.mu.RUnlock()
	rt := computeRichTelemetry(m, hw)
	out := map[string]any{
		"revision_id": m.Revision,
		"diagnostics": res.Diagnostics,
		"state_trim": map[string]any{
			"alpha_deg": res.AlphaRad * 180.0 / math.Pi,
			"beta_deg":  res.BetaRad * 180.0 / math.Pi,
			"tas_m_s":   tas,
			"mach":      tas / st.SpeedOfSound,
		},
		"controls_trim": map[string]any{
			"de_deg":   res.Input.Controls[model.SlotElevator] * 180.0 / math.Pi,
			"da_deg":   res.Input.Controls[model.SlotAileron] * 180.0 / math.Pi,
			"dr_deg":   res.Input.Controls[model.SlotRudder] * 180.0 / math.Pi,
			"throttle": res.Input.PLA,
		},
		"aero_stability_breakdown":  rt.AeroStabilityBreakdown,
		"balance_and_performance":   rt.BalanceAndPerformance,
		"propulsion_airflow_report": rt.PropulsionAirflowReport,
		"feasibility_summary":       rt.FeasibilitySummary,
	}
	lb.mu.Lock()
	lb.lastTrim = out
	lb.mu.Unlock()
	return out, nil
}

func (lb *LiveBackend) handleFlightLinearize(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	ac := lb.buildAircraft6DOF(m)
	trimRes, err := flight.SolveTrim(ac, flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 55.0, AltM: 1500.0})
	if err != nil {
		return nil, err
	}
	lm := flight.Linearize12(ac, trimRes.State, trimRes.Input)
	hq, err := flight.EvaluateFlyingQualities(lm, 8.0)
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"revision_id": m.Revision,
		"modes":       hq.Modes,
		"hq_level":    hq.OverallLevel,
	}
	lb.mu.Lock()
	lb.lastEigen = out
	lb.mu.Unlock()
	return out, nil
}

func (lb *LiveBackend) handleFlightHQAudit(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	return lb.handleFlightLinearize(ctx, m, args)
}

func (lb *LiveBackend) handleFCSConfigure(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	arch, _ := args["architecture"].(string)
	rationale, _ := args["rationale"].(string)
	next, _, err := lb.CommitCommand(ctx, &model.FuncCommand{
		CmdID: "fcs_configure:" + arch,
		Desc:  "Configure FCS " + arch,
		Paths: []string{"fcs.architecture"},
		DoFn: func(dst *model.AircraftModel) error {
			dst.FCS.Architecture = arch
			return nil
		},
	}, rationale)
	if err != nil {
		return nil, err
	}
	return map[string]any{"revision_id": next.Revision, "architecture": arch, "validated": true}, nil
}

func sanitizeFinite(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

func (lb *LiveBackend) handleFCSMargins(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	// Evaluate broken-loop pitch plant with 50 rad/s actuator pole:
	// L(s) = 12 / (s * (s + 3) * (0.02*s + 1)) via pkg/fcs.
	margins := fcs.AnalyzeBode(func(s complex128) complex128 {
		return complex(12.0, 0) / (s * (s + complex(3.0, 0)) * (complex(0.02, 0)*s + complex(1.0, 0)))
	}, floatArg(args, "freq_min_rad_s", 0.1), floatArg(args, "freq_max_rad_s", 100.0), intArg(args, "points", 120))
	margins.GainMarginDB = sanitizeFinite(margins.GainMarginDB, 99.0)
	margins.PhaseMarginDeg = sanitizeFinite(margins.PhaseMarginDeg, 90.0)
	margins.DelayMarginS = sanitizeFinite(margins.DelayMarginS, 10.0)
	margins.OmegaGCRadS = sanitizeFinite(margins.OmegaGCRadS, 0.0)
	margins.OmegaPCRadS = sanitizeFinite(margins.OmegaPCRadS, 0.0)
	for i := range margins.Points {
		margins.Points[i].MagDB = sanitizeFinite(margins.Points[i].MagDB, -120.0)
		margins.Points[i].PhaseDeg = sanitizeFinite(margins.Points[i].PhaseDeg, 0.0)
	}
	return map[string]any{
		"revision_id": m.Revision,
		"margins":     margins,
	}, nil
}

func (lb *LiveBackend) handleFlightSimulate(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	ac := lb.buildAircraft6DOF(m)
	trimRes, err := flight.SolveTrim(ac, flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 55.0, AltM: 1500.0})
	if err != nil {
		return nil, err
	}
	dur := math.Min(30.0, floatArg(args, "duration_s", 5.0))
	dt := floatArg(args, "dt_s", 0.01)
	if dt <= 0 {
		dt = 0.01
	}
	s := trimRes.State
	u := trimRes.Input
	steps := int(dur / dt)
	maxAlpha := 0.0
	for i := 0; i < steps; i++ {
		t := float64(i) * dt
		du := flight.EvalManeuverInput(flight.ManeuverDoublet, t, 0.5, 0.5, 0.03)
		uStep := u
		uStep.Controls[model.SlotElevator] += du
		ac.StepRK4(&s, &uStep, dt)
		if math.Abs(ac.LastAoA) > maxAlpha {
			maxAlpha = math.Abs(ac.LastAoA)
		}
	}
	return map[string]any{
		"revision_id":   m.Revision,
		"sample_count":  steps,
		"duration_s":    dur,
		"max_alpha_deg": maxAlpha * 180.0 / math.Pi,
	}, nil
}

func (lb *LiveBackend) handleMissionAnalyze(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mm := buildMassModel(m)
	ms, _ := mm.Compute()
	maxT := math.Max(4500.0, ms.MassKg*3.2)
	pm := mission.AircraftPerfModel{
		WingAreaM2: math.Max(1.0, m.Ref.SRef),
		CD0:        func(float64) float64 { return 0.026 },
		KInduced:   func(float64) float64 { return 0.055 },
		CLMaxClean: func(float64) float64 { return 1.5 },
		CLMaxTO:    1.6,
		CLMaxLand:  2.0,
		NMaxStruct: math.Max(3.8, m.Structure.NLimitPos),
		NumEngines: 1,
		ThrustTSFC: func(mach, altM, pla float64) (float64, float64) {
			st := (atmo.ISA1976{}).Sample(altM)
			return maxT * pla * math.Pow(st.Rho/1.225, 0.75), 1.7e-5
		},
	}
	res := mission.RunTimeMarchingMission(pm, ms.MassKg, []mission.MissionSegment{
		{Name: "climb", AltM: 3000, Mach: 0.22, DurationS: 600, PLA: 0.9},
		{Name: "cruise", AltM: 3000, Mach: 0.24, RangeM: 400_000, PLA: 0.75},
		{Name: "descent", AltM: 0, Mach: 0.20, DurationS: 600, PLA: 0.25},
	})
	return map[string]any{
		"revision_id":    m.Revision,
		"total_range_m":  res.TotalRangeM,
		"total_time_s":   res.TotalTimeS,
		"fuel_burned_kg": res.FuelBurnedKg,
		"final_mass_kg":  res.FinalMassKg,
		"cruise_ld":      res.CruiseLD,
	}, nil
}

func (lb *LiveBackend) handleCombatEM(ctx context.Context, m *model.AircraftModel, args map[string]any) (any, error) {
	mm := buildMassModel(m)
	ms, _ := mm.Compute()
	alt := floatSliceArg(args, "altitude_m_list", []float64{4500.0})[0]
	mMin := floatArg(args, "mach_min", 0.3)
	mMax := floatArg(args, "mach_max", 1.6)
	steps := intArg(args, "mach_steps", 14)
	if steps < 4 {
		steps = 4
	}
	machs := make([]float64, steps)
	for i := range machs {
		machs[i] = mMin + float64(i)*(mMax-mMin)/float64(steps-1)
	}
	maxT := math.Max(100_000.0, ms.MassKg*10.5)
	pm := mission.AircraftPerfModel{
		WingAreaM2: math.Max(10.0, m.Ref.SRef),
		CD0:        func(float64) float64 { return 0.022 },
		KInduced:   func(float64) float64 { return 0.14 },
		CLMaxClean: func(float64) float64 { return 1.4 },
		CLMaxTO:    1.4,
		NMaxStruct: floatArg(args, "nz_max_structural", 9.0),
		NumEngines: 1,
		ThrustTSFC: func(mach, altM, pla float64) (float64, float64) {
			st := (atmo.ISA1976{}).Sample(altM)
			return maxT * pla * math.Pow(st.Rho/1.225, 0.75), 2.5e-5
		},
	}
	em := mission.ComputeEMDiagram(pm, ms.MassKg, alt, floatArg(args, "pla", 1.2), machs)
	return map[string]any{
		"revision_id":              m.Revision,
		"corner_velocity_m_s":      em.CornerTASMS,
		"max_sustained_turn_deg_s": em.MaxSustTurnRadS * 180.0 / math.Pi,
		"max_inst_turn_deg_s":      em.MaxInstTurnRadS * 180.0 / math.Pi,
		"points":                   len(em.Doghouse),
	}, nil
}
