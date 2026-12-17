package propulsion_drag

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
)

const (
	airGasConst = 287.05287 // J/(kg*K)
	airCp       = 1004.685  // J/(kg*K)
)

// CoolingSystemKind distinguishes ducted liquid-radiator (Meredith) heat exchangers
// from air-cooled piston cylinder-fin baffle installations.
type CoolingSystemKind string

const (
	CoolingLiquidRadiator  CoolingSystemKind = "liquid_radiator"
	CoolingAirCooledPiston CoolingSystemKind = "air_cooled_piston"
)

// CoolingDragInput configures a Meredith-effect liquid radiator or piston cooling-baffle solve.
type CoolingDragInput struct {
	Kind               CoolingSystemKind `json:"kind"`
	Mach               float64           `json:"mach"`
	SRefM2             float64           `json:"s_ref_m2"`
	AmbientPressurePa  float64           `json:"ambient_pressure_pa"` // 0 defaults to 101325 Pa
	AmbientTempK       float64           `json:"ambient_temp_k"`      // 0 defaults to 288.15 K
	CoreAreaM2         float64           `json:"core_area_m2"`        // Radiator matrix or baffle flow frontal area (m^2)
	InletAreaM2        float64           `json:"inlet_area_m2"`       // Cooling scoop capture area (m^2); 0 defaults to 0.35*CoreAreaM2
	VelocityRatio      float64           `json:"velocity_ratio"`      // V_core / V_0 in (0.02, 0.85]; 0 defaults by kind
	CoreLossCoeffK     float64           `json:"core_loss_coeff_k"`   // Core total-pressure drop K = DeltaP / q_core (> 0)
	DiffuserEfficiency float64           `json:"diffuser_efficiency"` // Ram diffuser adiabatic recovery in (0.4, 1.0]
	NozzleEfficiency   float64           `json:"nozzle_efficiency"`   // Exit nozzle velocity efficiency in (0.4, 1.0]
	CowlFlapAngleDeg   float64           `json:"cowl_flap_angle_deg"` // External open cowl-flap angle (deg >= 0)
	HeatRejectedW      float64           `json:"heat_rejected_w"`     // Thermal power rejected into cooling airstream (W >= 0)
}

// CoolingDragResult reports cooling mass flow, air temperature rise, cold internal
// pressure-drop drag, Meredith thermal thrust recovery, cowl-flap drag, and net DeltaCDCooling.
type CoolingDragResult struct {
	Kind                    CoolingSystemKind `json:"kind"`
	Mach                    float64           `json:"mach"`
	FreestreamVelMS         float64           `json:"freestream_vel_ms"`
	ExitVelocityMS          float64           `json:"exit_velocity_ms"`
	ColdExitVelocityMS      float64           `json:"cold_exit_velocity_ms"`
	MassFlowKgS             float64           `json:"mass_flow_kg_s"`
	AirTempRiseK            float64           `json:"air_temp_rise_k"`
	ColdInternalDragN       float64           `json:"cold_internal_drag_n"`
	MeredithThrustRecoveryN float64           `json:"meredith_thrust_recovery_n"`
	CowlExternalDragN       float64           `json:"cowl_external_drag_n"`
	NetCoolingDragN         float64           `json:"net_cooling_drag_n"`
	DeltaCDCooling          float64           `json:"delta_cd_cooling"`
}

// EvaluateCoolingDrag solves the compressible Meredith thermodynamic + momentum cycle
// for ducted liquid radiators and air-cooled piston cylinder baffles.
func EvaluateCoolingDrag(in CoolingDragInput) (*CoolingDragResult, error) {
	switch in.Kind {
	case CoolingLiquidRadiator, CoolingAirCooledPiston:
	default:
		return nil, fmt.Errorf("%w: unsupported cooling system kind %q", ErrInvalidAeroInput, in.Kind)
	}
	if !isFinite(in.Mach) || in.Mach <= 0 || in.Mach > 2.5 {
		return nil, fmt.Errorf("%w: cooling Mach (%.4f) must be in (0, 2.5]", ErrInvalidAeroInput, in.Mach)
	}
	if !isFinite(in.SRefM2) || in.SRefM2 <= 0 {
		return nil, fmt.Errorf("%w: SRefM2 (%.4f) must be > 0", ErrInvalidAeroInput, in.SRefM2)
	}
	if !isFinite(in.CoreAreaM2) || in.CoreAreaM2 <= 0 {
		return nil, fmt.Errorf("%w: CoreAreaM2 (%.4f) must be > 0", ErrInvalidAeroInput, in.CoreAreaM2)
	}
	if !isFinite(in.AmbientPressurePa) || in.AmbientPressurePa < 0 ||
		!isFinite(in.AmbientTempK) || in.AmbientTempK < 0 ||
		!isFinite(in.InletAreaM2) || in.InletAreaM2 < 0 ||
		!isFinite(in.VelocityRatio) || in.VelocityRatio < 0 || in.VelocityRatio > 0.90 ||
		!isFinite(in.CoreLossCoeffK) || in.CoreLossCoeffK < 0 ||
		!isFinite(in.DiffuserEfficiency) || in.DiffuserEfficiency < 0 || in.DiffuserEfficiency > 1.0 ||
		!isFinite(in.NozzleEfficiency) || in.NozzleEfficiency < 0 || in.NozzleEfficiency > 1.0 ||
		!isFinite(in.CowlFlapAngleDeg) || in.CowlFlapAngleDeg < 0 || in.CowlFlapAngleDeg > 65 ||
		!isFinite(in.HeatRejectedW) || in.HeatRejectedW < 0 {
		return nil, fmt.Errorf("%w: out-of-range or non-finite cooling parameter", ErrInvalidAeroInput)
	}

	p0 := in.AmbientPressurePa
	if p0 == 0 {
		p0 = 101325.0
	}
	t0 := in.AmbientTempK
	if t0 == 0 {
		t0 = 288.15
	}
	vr := in.VelocityRatio
	if vr == 0 {
		if in.Kind == CoolingLiquidRadiator {
			vr = 0.20
		} else {
			vr = 0.28
		}
	}
	kCore := in.CoreLossCoeffK
	if kCore == 0 {
		if in.Kind == CoolingLiquidRadiator {
			kCore = 5.5
		} else {
			kCore = 12.5
		}
	}
	etaDiff := in.DiffuserEfficiency
	if etaDiff == 0 {
		if in.Kind == CoolingLiquidRadiator {
			etaDiff = 0.90
		} else {
			etaDiff = 0.72
		}
	}
	etaNoz := in.NozzleEfficiency
	if etaNoz == 0 {
		if in.Kind == CoolingLiquidRadiator {
			etaNoz = 0.93
		} else {
			etaNoz = 0.78
		}
	}
	aInlet := in.InletAreaM2
	if aInlet == 0 {
		aInlet = math.Max(0.12*in.CoreAreaM2, 1.15*vr*in.CoreAreaM2)
	}

	rho0 := p0 / (airGasConst * t0)
	aSound := math.Sqrt(airGamma * airGasConst * t0)
	v0 := in.Mach * aSound
	q0 := 0.5 * rho0 * v0 * v0

	// Station 1 (ahead of radiator matrix / cylinder fins after ram diffusion).
	tt1 := t0 * (1.0 + 0.5*(airGamma-1.0)*in.Mach*in.Mach)
	pt1 := p0 * math.Pow(1.0+etaDiff*0.5*(airGamma-1.0)*in.Mach*in.Mach, airGamma/(airGamma-1.0))

	vCore := vr * v0
	tCore := math.Max(0.5*t0, tt1-0.5*vCore*vCore/airCp)
	rhoCore := pt1 / (airGasConst * tt1)
	if tCore > 0 {
		// Core static density slightly higher than ambient due to ram compression.
		pCore := pt1 * math.Pow(tCore/tt1, airGamma/(airGamma-1.0))
		rhoCore = pCore / (airGasConst * tCore)
	}
	qCore := 0.5 * rhoCore * vCore * vCore
	mDot := rhoCore * vCore * in.CoreAreaM2

	// Cold core exit velocity (Q = 0) for isolating exact Meredith thermal thrust recovery.
	dpCold := kCore * qCore
	pt2Cold := math.Max(p0*1.0001, pt1-dpCold)
	vExitCold := nozzleExitVelocity(pt2Cold, p0, tt1, etaNoz)
	if dpCold >= (pt1 - p0) {
		// Severely choked/high-loss baffle where ram pressure cannot overcome core drop alone:
		// exit flow wakes below freestream proportional to remaining head deficit.
		deficitFrac := clamp((dpCold-(pt1-p0))/math.Max(q0, 1.0), 0, 0.85)
		vExitCold = v0 * (1.0 - 0.55*deficitFrac) * math.Sqrt(etaDiff*etaNoz)
	}
	coldInternalDragN := math.Max(0, mDot*(v0-vExitCold))

	// Heated Station 2 (with Rayleigh heat-addition total-pressure loss qCore * DeltaT / Tt1).
	var dtAir float64
	if mDot > 1e-9 && in.HeatRejectedW > 0 {
		dtAir = in.HeatRejectedW / (mDot * airCp)
	}
	tt2 := tt1 + dtAir
	dpHot := dpCold + qCore*(dtAir/tt1)
	pt2Hot := pt1 - dpHot

	var vExitHot float64
	if pt2Hot > p0 {
		vExitHot = nozzleExitVelocity(pt2Hot, p0, tt2, etaNoz)
	} else {
		vExitHot = vExitCold * math.Sqrt(tt2/tt1) * 0.92
	}

	hotInternalDragN := mDot * (v0 - vExitHot)
	meredithRecoveryN := coldInternalDragN - hotInternalDragN

	// External scoop spillage + open cowl-flap drag.
	a0Cool := (mDot / math.Max(rho0*v0, 1e-9))
	var scoopSpillDragN float64
	if a0Cool < aInlet {
		mfr := a0Cool / aInlet
		cdSpill := 0.16 * (1.0 - mfr) * (1.0 - mfr)
		if in.Kind == CoolingAirCooledPiston {
			cdSpill = 0.28 * (1.0 - mfr) * (1.0 - mfr)
		}
		scoopSpillDragN = q0 * aInlet * cdSpill
	}
	flapRad := in.CowlFlapAngleDeg * math.Pi / 180.0
	cowlFlapDragN := q0 * (0.45 * aInlet) * (0.85 * math.Sin(flapRad) * math.Sin(flapRad))

	extDragN := scoopSpillDragN + cowlFlapDragN
	netDragN := hotInternalDragN + extDragN
	deltaCD := netDragN / (q0 * in.SRefM2)

	return &CoolingDragResult{
		Kind:                    in.Kind,
		Mach:                    in.Mach,
		FreestreamVelMS:         v0,
		ExitVelocityMS:          vExitHot,
		ColdExitVelocityMS:      vExitCold,
		MassFlowKgS:             mDot,
		AirTempRiseK:            dtAir,
		ColdInternalDragN:       coldInternalDragN,
		MeredithThrustRecoveryN: meredithRecoveryN,
		CowlExternalDragN:       extDragN,
		NetCoolingDragN:         netDragN,
		DeltaCDCooling:          deltaCD,
	}, nil
}

func nozzleExitVelocity(pt2, p0, tt2, etaNoz float64) float64 {
	if pt2 <= p0 || tt2 <= 0 {
		return 0
	}
	exp := (airGamma - 1.0) / airGamma
	dhIdeal := airCp * tt2 * (1.0 - math.Pow(p0/pt2, exp))
	if dhIdeal <= 0 {
		return 0
	}
	return math.Sqrt(2.0 * etaNoz * dhIdeal)
}

// InstallationDragInput bundles optional landing gear, intake + S-duct, exhaust nozzle,
// and cooling-system models for a unified aircraft installation-drag evaluation.
type InstallationDragInput struct {
	Mach             float64
	SRefM2           float64
	ReynoldsPerM     float64
	Gear             *gear.GearSystemConfig
	GearDeployFrac   float64
	Intake           *intake.IntakeSpec
	SDuct            *intake.SDuctSpec
	MassFlowRatio    float64
	Nozzle           *intake.NozzleSpec
	JetPressureRatio float64
	Cooling          *CoolingDragInput
}

// InstallationDragSummary aggregates all propulsion-installation and undercarriage drag deltas.
type InstallationDragSummary struct {
	Gear          *GearDragBreakdown   `json:"gear,omitempty"`
	InletRecovery *InletRecoveryResult `json:"inlet_recovery,omitempty"`
	Spillage      *SpillageDragResult  `json:"spillage,omitempty"`
	Nozzle        *NozzleDragResult    `json:"nozzle,omitempty"`
	Cooling       *CoolingDragResult   `json:"cooling,omitempty"`
	TotalDeltaCD0 float64              `json:"total_delta_cd0"`
}

// EvaluateInstallationDrag evaluates all enabled undercarriage and propulsion-installation
// drag and inlet-recovery models at a single flight condition.
func EvaluateInstallationDrag(in InstallationDragInput) (*InstallationDragSummary, error) {
	if !isFinite(in.Mach) || in.Mach <= 0 || !isFinite(in.SRefM2) || in.SRefM2 <= 0 {
		return nil, fmt.Errorf("%w: Mach and SRefM2 must be finite and > 0", ErrInvalidAeroInput)
	}
	sum := &InstallationDragSummary{}

	if in.Gear != nil {
		gd, err := EvaluateGearDrag(*in.Gear, in.GearDeployFrac, in.SRefM2, in.Mach)
		if err != nil {
			return nil, err
		}
		sum.Gear = gd
		sum.TotalDeltaCD0 += gd.TotalDeltaCD0
	}
	if in.Intake != nil {
		rec, err := EvaluateInletRecovery(*in.Intake, in.SDuct, in.Mach, in.ReynoldsPerM)
		if err != nil {
			return nil, err
		}
		sum.InletRecovery = rec

		mfr := in.MassFlowRatio
		if mfr == 0 {
			mfr = 1.0
		}
		sp, err := EvaluateSpillageDrag(*in.Intake, mfr, in.Mach, in.SRefM2)
		if err != nil {
			return nil, err
		}
		sum.Spillage = sp
		sum.TotalDeltaCD0 += sp.DeltaCDSpillage
	}
	if in.Nozzle != nil {
		nd, err := EvaluateNozzleDrag(*in.Nozzle, in.Mach, in.SRefM2, in.JetPressureRatio)
		if err != nil {
			return nil, err
		}
		sum.Nozzle = nd
		sum.TotalDeltaCD0 += nd.DeltaCDNozzle
	}
	if in.Cooling != nil {
		cIn := *in.Cooling
		cIn.Mach = in.Mach
		cIn.SRefM2 = in.SRefM2
		cd, err := EvaluateCoolingDrag(cIn)
		if err != nil {
			return nil, err
		}
		sum.Cooling = cd
		sum.TotalDeltaCD0 += cd.DeltaCDCooling
	}
	return sum, nil
}
