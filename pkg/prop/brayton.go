package prop

import (
	"fmt"
	"math"
)

// EngineArch selects the gas-turbine Brayton cycle topology.
type EngineArch string

const (
	ArchTurbojet         EngineArch = "turbojet"
	ArchMixedTurbofanAB  EngineArch = "mixed_turbofan_ab"
	ArchSeparateTurbofan EngineArch = "separate_turbofan"
	ArchTurboprop        EngineArch = "turboprop"
)

// StationState exposes the 1D thermodynamic state at SAE ARP755A stations (0..9, 13, 16, 19)
// for UI cycle schematics and V&V verification against Mattingly / NASA EngineSim.
type StationState struct {
	StationID string  `json:"station_id"`
	Name      string  `json:"name"`
	Tt        float64 `json:"tt_k"`
	Pt        float64 `json:"pt_pa"`
	Ts        float64 `json:"ts_k"`
	Ps        float64 `json:"ps_pa"`
	Mach      float64 `json:"mach"`
	MassFlow  float64 `json:"mass_flow_kg_s"`
	FuelAir   float64 `json:"fuel_air_ratio"`
	Gamma     float64 `json:"gamma"`
	Cp        float64 `json:"cp_j_kg_k"`
	Area      float64 `json:"area_m2"`
}

// CycleConfig defines an on-design/off-design gas-turbine Brayton engine.
type CycleConfig struct {
	Name         string     `json:"name"`
	Arch         EngineArch `json:"arch"`
	Fuel         FuelSpec   `json:"fuel"`
	Inlet        InletSpec  `json:"inlet"`
	Nozzle       NozzleSpec `json:"nozzle"`
	BypassNozzle NozzleSpec `json:"bypass_nozzle"`

	// Design-point airflow & pressure ratios.
	DesignMassFlowKgS float64 `json:"design_mass_flow_kg_s"` // mDot_0 at sea-level static [kg/s]
	BPR               float64 `json:"bpr"`                   // Bypass ratio (0 for turbojet)
	FPR               float64 `json:"fpr"`                   // Fan pressure ratio (1 for turbojet)
	OPR               float64 `json:"opr"`                   // Overall pressure ratio Pt3/Pt2
	Tt4MaxK           float64 `json:"tt4_max_k"`             // Max combustor exit temp [K] (Mil)
	Tt7MaxK           float64 `json:"tt7_max_k"`             // Max afterburner exit temp [K] (Max AB; 0=no AB)
	HasAfterburner    bool    `json:"has_afterburner"`
	TotalAircraft     bool    `json:"total_aircraft,omitempty"` // True when DesignMassFlowKgS already aggregates all engines

	// Component efficiencies & losses.
	EtaFan     float64 `json:"eta_fan"`
	EtaComp    float64 `json:"eta_comp"`
	EtaBurner  float64 `json:"eta_burner"`
	PiBurner   float64 `json:"pi_burner"`
	EtaHPT     float64 `json:"eta_hpt"`
	EtaLPT     float64 `json:"eta_lpt"`
	EtaMechH   float64 `json:"eta_mech_h"`
	EtaMechL   float64 `json:"eta_mech_l"`
	PiMixer    float64 `json:"pi_mixer"`
	PiABDry    float64 `json:"pi_ab_dry"`
	PiABWet    float64 `json:"pi_ab_wet"`
	EtaAB      float64 `json:"eta_ab"`
	CoolingBld float64 `json:"cooling_bleed"` // Turbine cooling bleed fraction
	EtaGearbox float64 `json:"eta_gearbox"`   // Turboprop reduction gearbox efficiency
	PropEta    float64 `json:"prop_eta"`      // Equivalent propulsive efficiency for turboprop ESHP
}

// CyclePointResult is the complete station-by-station output of a 1D Brayton cycle solve.
type CyclePointResult struct {
	Mach           float64        `json:"mach"`
	AltM           float64        `json:"alt_m"`
	PLA            float64        `json:"pla"`
	Stations       []StationState `json:"stations"`
	UninstalledN   float64        `json:"uninstalled_thrust_n"`
	InstalledN     float64        `json:"installed_thrust_n"`
	GrossThrustN   float64        `json:"gross_thrust_n"`
	SpillageDragN  float64        `json:"spillage_drag_n"`
	BleedDragN     float64        `json:"bleed_drag_n"`
	FuelFlowKgS    float64        `json:"fuel_flow_kg_s"`
	TSFC           float64        `json:"tsfc_kg_n_s"` // [kg/(N*s)]
	SpecificThrust float64        `json:"specific_thrust_n_s_kg"`
	ShaftPowerW    float64        `json:"shaft_power_w"`
	ThermalEff     float64        `json:"thermal_eff"`
	PropulsiveEff  float64        `json:"propulsive_eff"`
	ABActive       bool           `json:"ab_active"`
	N1Pct, N2Pct   float64        `json:"-"`
}

func defaultIfZero(v, def float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return def
	}
	return v
}

// SolveBraytonPoint executes the 1D station-by-station variable-gamma(T, f) Brayton solver
// at flight condition (M0, T0, P0, PLA in [0, 1] dry or (1, 2] with AB) with accessory extraction.
func SolveBraytonPoint(cfg CycleConfig, m0, t0, p0, pla, bleedKgS, shaftPowerW float64) (*CyclePointResult, error) {
	for _, v := range []float64{m0, t0, p0, pla, bleedKgS, shaftPowerW, cfg.DesignMassFlowKgS, cfg.OPR, cfg.Tt4MaxK} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, ErrInvalidCycle
		}
	}
	if m0 < 0 || t0 <= 0 || p0 <= 0 || bleedKgS < 0 || shaftPowerW < 0 {
		return nil, ErrInvalidCycle
	}
	if cfg.DesignMassFlowKgS <= 0 || cfg.OPR < 1.0 || cfg.Tt4MaxK <= t0 {
		return nil, ErrInvalidCycle
	}
	fuel := cfg.Fuel
	if math.IsNaN(fuel.LHV) || math.IsInf(fuel.LHV, 0) || fuel.LHV <= 0 {
		fuel = FuelJetA
	}
	etaFan := defaultIfZero(cfg.EtaFan, 0.88)
	etaComp := defaultIfZero(cfg.EtaComp, 0.87)
	etaB := defaultIfZero(cfg.EtaBurner, 0.99)
	piB := defaultIfZero(cfg.PiBurner, 0.95)
	etaHPT := defaultIfZero(cfg.EtaHPT, 0.90)
	etaLPT := defaultIfZero(cfg.EtaLPT, 0.91)
	etaMH := defaultIfZero(cfg.EtaMechH, 0.99)
	etaML := defaultIfZero(cfg.EtaMechL, 0.99)
	piMix := defaultIfZero(cfg.PiMixer, 0.98)
	piABDry := defaultIfZero(cfg.PiABDry, 0.97)
	piABWet := defaultIfZero(cfg.PiABWet, 0.94)
	etaAB := defaultIfZero(cfg.EtaAB, 0.92)
	etaGB := defaultIfZero(cfg.EtaGearbox, 0.98)

	// Clamp PLA: [0.05..1.0] dry core throttle; (1.0..2.0] afterburner zone.
	if pla < 0.05 {
		pla = 0.05
	}
	maxPLA := 1.0
	if cfg.HasAfterburner && cfg.Tt7MaxK > 0 {
		maxPLA = 2.0
	}
	if pla > maxPLA {
		pla = maxPLA
	}
	corePLA := math.Min(pla, 1.0)
	abFrac := math.Max(0.0, pla-1.0)

	// Station 0: Freestream.
	g0 := GasGamma(t0, 0, fuel)
	r0 := GasR(0, fuel)
	a0 := math.Sqrt(g0 * r0 * t0)
	v0 := m0 * a0
	tt0, pt0 := TotalFromStatic(t0, p0, m0, 0, fuel)

	// Station 2: Inlet diffuser exit.
	piD, _ := ComputeInletRecovery(cfg.Inlet, m0, g0)
	tt2 := tt0
	pt2 := pt0 * piD

	// Off-design corrected mass flow & pressure ratio lapse with (theta2, delta2, corePLA).
	theta2 := tt2 / 288.15
	delta2 := pt2 / 101325.0
	spoolFrac := 0.55 + 0.45*corePLA
	// Corrected airflow scales with delta2/sqrt(theta2) and spool speed.
	mDot0 := cfg.DesignMassFlowKgS * (delta2 / math.Sqrt(theta2)) * math.Pow(spoolFrac, 1.15)
	if mDot0 < 1e-4 {
		mDot0 = 1e-4
	}

	// Effective off-design OPR & FPR scaled smoothly with spool speed and theta2.
	oprEff := 1.0 + (cfg.OPR-1.0)*math.Pow(spoolFrac, 1.8)/math.Pow(math.Max(theta2, 0.6), 0.35)
	fprEff := 1.0
	bpr := 0.0
	if cfg.Arch == ArchMixedTurbofanAB || cfg.Arch == ArchSeparateTurbofan {
		bpr = math.Max(0, cfg.BPR)
		fprEff = 1.0 + (math.Max(cfg.FPR, 1.05)-1.0)*math.Pow(spoolFrac, 1.6)/math.Pow(math.Max(theta2, 0.6), 0.25)
	}
	mDotCore := mDot0 / (1.0 + bpr)
	mDotBypass := mDot0 - mDotCore

	stations := make([]StationState, 0, 12)
	addStation := func(id, name string, tt, pt, ts, ps, m, md, f float64) {
		stations = append(stations, StationState{
			StationID: id, Name: name, Tt: tt, Pt: pt, Ts: ts, Ps: ps, Mach: m,
			MassFlow: md, FuelAir: f, Gamma: GasGamma(tt, f, fuel), Cp: GasCp(tt, f, fuel),
		})
	}
	addStation("0", "Freestream", tt0, pt0, t0, p0, m0, mDot0, 0)
	addStation("2", "Compressor/Fan Face", tt2, pt2, tt2, pt2, 0.45, mDot0, 0)

	// Station 2.5 / 13: Fan exit.
	tt25, pt25 := tt2, pt2
	tt13, pt13 := tt2, pt2
	var wFan float64
	if bpr > 0 || fprEff > 1.001 {
		pt13 = pt2 * fprEff
		t13s := IsentropicTemp(tt2, fprEff, 0, fuel)
		h2 := GasEnthalpy(tt2, 0, fuel)
		h13 := h2 + (GasEnthalpy(t13s, 0, fuel)-h2)/etaFan
		tt13 = TempFromEnthalpy(h13, 0, fuel, t13s)
		tt25, pt25 = tt13, pt13
		wFan = mDot0 * (h13 - h2)
		addStation("2.5", "Fan Core Exit", tt25, pt25, tt25, pt25, 0.4, mDotCore, 0)
		addStation("13", "Fan Bypass Exit", tt13, pt13, tt13, pt13, 0.4, mDotBypass, 0)
	}

	// Station 3: HPC exit.
	hpcPR := math.Max(1.0, oprEff/fprEff)
	pt3 := pt25 * hpcPR
	t3s := IsentropicTemp(tt25, hpcPR, 0, fuel)
	h25 := GasEnthalpy(tt25, 0, fuel)
	h3 := h25 + (GasEnthalpy(t3s, 0, fuel)-h25)/etaComp
	tt3 := TempFromEnthalpy(h3, 0, fuel, t3s)
	wHPC := mDotCore * (h3 - h25)
	addStation("3", "HPC Exit", tt3, pt3, tt3, pt3, 0.3, mDotCore, 0)

	// Customer bleed & turbine cooling bleed at Station 3.
	betaCust := math.Min(0.15, math.Max(0, bleedKgS/math.Max(mDotCore, 1e-4)))
	betaCool := math.Min(0.15, math.Max(0, cfg.CoolingBld))
	mDotBurnerAir := mDotCore * (1.0 - betaCust - betaCool)

	// Station 4: Combustor exit.
	tt4Target := tt3 + (cfg.Tt4MaxK-tt3)*math.Pow(corePLA, 0.85)
	if tt4Target > cfg.Tt4MaxK {
		tt4Target = cfg.Tt4MaxK
	}
	if tt4Target < tt3+50.0 {
		tt4Target = tt3 + 50.0
	}
	pt4 := pt3 * piB
	// Solve fuel-air ratio f_b from enthalpy balance: (1+f)*h(Tt4, f) - h(Tt3, 0) = etaB * f * LHV.
	fb := 0.02
	for i := 0; i < 12; i++ {
		h4 := GasEnthalpy(tt4Target, fb, fuel)
		num := h4 - h3
		den := etaB*fuel.LHV - h4
		if den <= 1e3 {
			fb = fuel.FSt
			break
		}
		fb = math.Max(0.0, math.Min(fuel.FSt, num/den))
	}
	mDotFuelCore := mDotBurnerAir * fb
	mDot4 := mDotBurnerAir + mDotFuelCore
	addStation("4", "Combustor Exit", tt4Target, pt4, tt4Target, pt4, 0.2, mDot4, fb)

	// Cooling bleed remix at Station 4.1.
	mDot41 := mDot4 + mDotCore*betaCool
	f41 := mDotFuelCore / math.Max(mDotBurnerAir+mDotCore*betaCool, 1e-6)
	h41 := (mDot4*GasEnthalpy(tt4Target, fb, fuel) + mDotCore*betaCool*h3) / mDot41
	tt41 := TempFromEnthalpy(h41, f41, fuel, tt4Target)

	// Station 4.5: HPT exit (drives HPC + accessory shaft power).
	h45 := h41 - (wHPC+shaftPowerW)/(etaMH*mDot41)
	tt45 := TempFromEnthalpy(h45, f41, fuel, tt41*0.8)
	h45s := h41 - (h41-h45)/etaHPT
	t45s := TempFromEnthalpy(h45s, f41, fuel, tt45)
	r41 := GasR(f41, fuel)
	pt45 := math.Max(1e-6, pt4*math.Exp((GasEntropy0(t45s, f41, fuel)-GasEntropy0(tt41, f41, fuel))/r41))
	addStation("4.5", "HPT Exit", tt45, pt45, tt45, pt45, 0.4, mDot41, f41)

	// Station 5: LPT / Power turbine exit.
	var tt5, pt5, h5, shaftOutW float64
	if cfg.Arch == ArchTurboprop {
		// Expand power turbine down to near-ambient residual nozzle pressure (~1.08*p0).
		pt5Target := math.Max(p0*1.08, pt45*0.18)
		if pt5Target > pt45 {
			pt5Target = pt45
		}
		t5s := IsentropicTemp(tt45, pt5Target/pt45, f41, fuel)
		h5 = h45 - etaLPT*(h45-GasEnthalpy(t5s, f41, fuel))
		tt5 = TempFromEnthalpy(h5, f41, fuel, t5s)
		pt5 = pt5Target
		shaftOutW = math.Max(0, etaGB*etaML*mDot41*(h45-h5)-wFan)
	} else if wFan > 0 {
		h5 = h45 - wFan/(etaML*mDot41)
		tt5 = TempFromEnthalpy(h5, f41, fuel, tt45*0.85)
		h5s := h45 - (h45-h5)/etaLPT
		t5s := TempFromEnthalpy(h5s, f41, fuel, tt5)
		pt5 = math.Max(1e-6, pt45*math.Exp((GasEntropy0(t5s, f41, fuel)-GasEntropy0(tt45, f41, fuel))/r41))
	} else {
		tt5, pt5, h5 = tt45, pt45, h45
	}
	addStation("5", "LPT Exit", tt5, pt5, tt5, pt5, 0.45, mDot41, f41)

	// Station 6 / 7 / 8 / 9: Mixer, Afterburner, Nozzle(s).
	var grossThrustN, mDotFuelAB float64
	if cfg.Arch == ArchSeparateTurbofan {
		coreNoz := SolveNozzle(cfg.Nozzle, tt5, pt5, p0, mDot41, f41, fuel)
		bypSpec := cfg.BypassNozzle
		if bypSpec.Type == "" {
			bypSpec = NozzleSpec{Type: NozzleConvergent, Cfg: 0.985, PiN: 0.99}
		}
		bypNoz := SolveNozzle(bypSpec, tt13, pt13, p0, mDotBypass, 0, fuel)
		grossThrustN = coreNoz.GrossThrustN + bypNoz.GrossThrustN
		addStation("9", "Core Nozzle Exit", tt5, pt5*defaultIfZero(cfg.Nozzle.PiN, 0.98), coreNoz.Ts9, coreNoz.Ps9, coreNoz.Mach9, mDot41, f41)
		addStation("19", "Bypass Nozzle Exit", tt13, pt13*defaultIfZero(bypSpec.PiN, 0.99), bypNoz.Ts9, bypNoz.Ps9, bypNoz.Mach9, mDotBypass, 0)
	} else {
		// Mixed-flow (or pure turbojet / turboprop core).
		mDot6 := mDot41
		f6 := f41
		tt6, pt6, h6 := tt5, pt5, h5
		if cfg.Arch == ArchMixedTurbofanAB && mDotBypass > 0 {
			mDot6 = mDot41 + mDotBypass
			f6 = mDotFuelCore / math.Max(mDot6-mDotFuelCore, 1e-6)
			h6 = (mDot41*h5 + mDotBypass*GasEnthalpy(tt13, 0, fuel)) / mDot6
			tt6 = TempFromEnthalpy(h6, f6, fuel, 0.5*(tt5+tt13))
			// Mass-weighted mixed total pressure with mixer friction loss.
			pt6 = piMix * (mDot41*pt5 + mDotBypass*pt13) / mDot6
			addStation("6", "Mixer Exit", tt6, pt6, tt6, pt6, 0.45, mDot6, f6)
		}

		// Afterburner (Station 6 -> 7).
		tt7, pt7, f7, mDot7 := tt6, pt6, f6, mDot6
		if cfg.HasAfterburner {
			if abFrac > 0.01 && cfg.Tt7MaxK > tt6 {
				tt7 = tt6 + abFrac*(cfg.Tt7MaxK-tt6)
				pt7 = pt6 * piABWet
				fAB := 0.0
				for i := 0; i < 10; i++ {
					fTot := math.Min(fuel.FSt, f6+fAB)
					h7 := GasEnthalpy(tt7, fTot, fuel)
					den := etaAB*fuel.LHV - h7
					if den <= 1e3 {
						fAB = math.Max(0, fuel.FSt-f6)
						break
					}
					fAB = math.Max(0, math.Min(fuel.FSt-f6, (h7-h6)/den))
				}
				mDotFuelAB = (mDot6 - mDotFuelCore) * fAB
				mDot7 = mDot6 + mDotFuelAB
				f7 = (mDotFuelCore + mDotFuelAB) / math.Max(mDot6-mDotFuelCore, 1e-6)
			} else {
				pt7 = pt6 * piABDry
			}
			addStation("7", "Afterburner Exit", tt7, pt7, tt7, pt7, 0.5, mDot7, f7)
		}

		noz := SolveNozzle(cfg.Nozzle, tt7, pt7, p0, mDot7, f7, fuel)
		grossThrustN = noz.GrossThrustN
		addStation("9", "Nozzle Exit", tt7, pt7*defaultIfZero(cfg.Nozzle.PiN, 0.98), noz.Ts9, noz.Ps9, noz.Mach9, mDot7, f7)
	}

	// Net uninstalled & installed thrust.
	ramDrag := mDot0 * v0
	uninstalledN := grossThrustN - ramDrag
	if cfg.Arch == ArchTurboprop {
		propEta := defaultIfZero(cfg.PropEta, 0.82)
		if v0 > 15.0 {
			uninstalledN += propEta * shaftOutW / v0
		} else {
			// Static propeller thrust approximation T_static ~ (2 * rho * A_disk * P^2)^(1/3).
			uninstalledN += 1.45 * math.Pow(shaftOutW, 2.0/3.0)
		}
	}

	// Spillage & bleed installation drag.
	spillageDrag := 0.0
	if cfg.Inlet.CaptureAreaM2 > 0 && v0 > 1.0 {
		rho0 := p0 / (r0 * t0)
		mCap := rho0 * v0 * cfg.Inlet.CaptureAreaM2
		if mCap > mDot0 {
			spillageDrag = cfg.Inlet.SpillageFactor * (mCap - mDot0) * v0 * 0.12
		}
	}
	bleedDrag := cfg.Inlet.BleedFraction * mDot0 * v0 * 0.5
	installedN := uninstalledN - spillageDrag - bleedDrag

	mDotFuelTotal := mDotFuelCore + mDotFuelAB
	tsfc := 0.0
	if installedN > 1.0 {
		tsfc = mDotFuelTotal / installedN
	}
	qFuel := mDotFuelTotal * fuel.LHV
	thermEff, propEff := 0.0, 0.0
	if qFuel > 1.0 && installedN > 0 {
		propPower := installedN * v0
		thermEff = math.Min(1.0, (0.5*mDot0*(math.Pow(v0+installedN/mDot0, 2)-v0*v0))/qFuel)
		if thermEff > 1e-6 {
			propEff = math.Min(1.0, propPower/(qFuel*thermEff))
		}
	}

	return &CyclePointResult{
		Mach:           m0,
		PLA:            pla,
		Stations:       stations,
		UninstalledN:   uninstalledN,
		InstalledN:     installedN,
		GrossThrustN:   grossThrustN,
		SpillageDragN:  spillageDrag,
		BleedDragN:     bleedDrag,
		FuelFlowKgS:    mDotFuelTotal,
		TSFC:           tsfc,
		SpecificThrust: installedN / mDot0,
		ShaftPowerW:    shaftOutW,
		ThermalEff:     thermEff,
		PropulsiveEff:  propEff,
		ABActive:       abFrac > 0.01 && cfg.HasAfterburner,
		N1Pct:          100.0 * spoolFrac,
		N2Pct:          100.0 * (0.60 + 0.40*corePLA),
	}, nil
}

// String formats a compact summary of a CyclePointResult.
func (r *CyclePointResult) String() string {
	return fmt.Sprintf("M=%.2f PLA=%.2f F_inst=%.1fN mdot_f=%.4fkg/s TSFC=%.6fkg/(N*s)",
		r.Mach, r.PLA, r.InstalledN, r.FuelFlowKgS, r.TSFC)
}
