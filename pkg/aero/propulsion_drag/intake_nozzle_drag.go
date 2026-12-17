package propulsion_drag

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
)

const airGamma = 1.4

// InletRecoveryResult breaks down total-pressure recovery eta_r = P_t2 / P_t0 across
// external compression shocks, cowl-lip / submerged-ramp boundary-layer losses,
// straight-duct skin friction, and S-duct Dean-vortex curvature + diffusion losses.
type InletRecoveryResult struct {
	Mach                   float64 `json:"mach"`
	EtaR                   float64 `json:"eta_r"` // Total-pressure recovery P_t2 / P_t0 in (0, 1]
	ExternalShockRecovery  float64 `json:"external_shock_recovery"`
	LipAndBLRecovery       float64 `json:"lip_and_bl_recovery"`
	DuctFrictionLossFrac   float64 `json:"duct_friction_loss_frac"`
	SDuctDeanCurvatureLoss float64 `json:"s_duct_dean_curvature_loss"`
	SDuctDiffusionLoss     float64 `json:"s_duct_diffusion_loss"`
	DeanNumber             float64 `json:"dean_number"`
}

// SpillageDragResult reports compressible pre-entry streamtube additive drag,
// rounded cowl-lip suction recovery, and net spillage drag coefficient DeltaCDSpillage.
type SpillageDragResult struct {
	MassFlowRatio      float64 `json:"mass_flow_ratio"` // A_0 / A_capture
	Mach               float64 `json:"mach"`
	InletFaceMach      float64 `json:"inlet_face_mach"`
	CaptureAreaM2      float64 `json:"capture_area_m2"`
	LipSuctionFactor   float64 `json:"lip_suction_factor"`
	AdditiveDeltaCD    float64 `json:"additive_delta_cd"`
	LipSuctionOffsetCD float64 `json:"lip_suction_offset_cd"`
	DeltaCDSpillage    float64 `json:"delta_cd_spillage"`
}

// NozzleDragResult decomposes aft exhaust-nacelle external boattail pressure drag
// and blunt annular rim base drag referenced to SRefM2.
type NozzleDragResult struct {
	Mach             float64 `json:"mach"`
	BoattailAngleDeg float64 `json:"boattail_angle_deg"`
	BoattailAreaM2   float64 `json:"boattail_area_m2"`
	BaseAreaM2       float64 `json:"base_area_m2"`
	DeltaCDBoattail  float64 `json:"delta_cd_boattail"`
	DeltaCDBase      float64 `json:"delta_cd_base"`
	DeltaCDNozzle    float64 `json:"delta_cd_nozzle"`
}

// EvaluateInletRecovery computes total-pressure recovery eta_r = P_t2 / P_t0 in (0, 1]
// for Pitot, NACA flush, chin, and side-mounted intakes with an optional curved S-duct.
// reynoldsPerM <= 0 defaults to 6.5e6 1/m representative subsonic/transonic flight Reynolds per meter.
func EvaluateInletRecovery(
	inSpec intake.IntakeSpec,
	sduct *intake.SDuctSpec,
	mach float64,
	reynoldsPerM float64,
) (*InletRecoveryResult, error) {
	evIn, err := intake.EvaluateIntake(inSpec)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAeroInput, err)
	}
	if !isFinite(mach) || mach < 0 || mach > 6.0 {
		return nil, fmt.Errorf("%w: mach (%.4f) must be in [0, 6]", ErrInvalidAeroInput, mach)
	}
	if !isFinite(reynoldsPerM) || reynoldsPerM < 0 {
		return nil, fmt.Errorf("%w: reynoldsPerM must be finite and >= 0", ErrInvalidAeroInput)
	}
	if reynoldsPerM == 0 {
		reynoldsPerM = 6.5e6
	}

	// 1. External supersonic shock recovery (SAE ARP1420 / AIA standard ramp vs Rayleigh-Pitot normal shock).
	extShock := 1.0
	if mach > 1.0 {
		ns := normalShockPtRatio(mach, airGamma)
		switch {
		case inSpec.Kind == intake.NACAFlushIntake:
			// Submerged flush scoops experience shock-boundary-layer separation above M = 1.
			extShock = ns * math.Exp(-0.18*(mach-1.0))
		case inSpec.CompressionRampAngleDeg > 0.5:
			// External compression ramp / multi-shock schedule: 1 - 0.075*(M - 1)^1.35 for 1 < M <= 4.5.
			dm := mach - 1.0
			rampRec := 1.0 - 0.075*math.Pow(dm, 1.35)
			extShock = math.Max(ns, clamp(rampRec, 0.15, 1.0))
		default:
			extShock = ns
		}
	}

	// 2. Cowl-lip & boundary-layer ingestion recovery.
	mSub := math.Min(mach, 1.25)
	qOverPt0 := compressibleQOverPt(mach, airGamma)
	lipBL := 1.0
	switch inSpec.Kind {
	case intake.PitotIntake:
		lipPenalty := 0.005
		if evIn.LipBluntnessRatio < 0.02 {
			lipPenalty += 0.006 * (0.02 - evIn.LipBluntnessRatio) / 0.02
		}
		lipBL = 1.0 - lipPenalty*mSub*mSub
	case intake.ChinIntake:
		divRelief := math.Exp(-inSpec.SplitterOffsetM / 0.02)
		lipBL = 1.0 - (0.007+0.006*divRelief)*mSub*mSub
	case intake.SideMountedIntake:
		// Fuselage cheek boundary-layer ingestion penalty when splitter/diverter gap is small.
		divRelief := math.Exp(-inSpec.SplitterOffsetM / 0.025)
		lipBL = 1.0 - (0.009+0.022*divRelief)*mSub*mSub
	case intake.NACAFlushIntake:
		// NACA TN-3013 submerged divergent-ramp ram dynamic-pressure recovery eta_q:
		// peak ~0.90 near rampAngle = 7 deg, aspect ratio W/D = 4.0.
		dRamp := evIn.RampAngleDeg - 7.0
		dAR := evIn.AspectRatio - 4.0
		etaQ := clamp(0.90-0.0045*dRamp*dRamp-0.0075*dAR*dAR, 0.48, 0.92)
		lipBL = 1.0 - (1.0-etaQ)*qOverPt0
	}

	// 3. Internal cowl friction + optional S-duct Dean-vortex curvature & diffusion loss.
	reD := math.Max(2.5e4, reynoldsPerM*evIn.HydraulicDiameterM*math.Max(0.15, mach))
	fDarcy := math.Max(0.013, 0.3164/math.Pow(reD, 0.25))
	cowlLen := inSpec.LengthM
	if cowlLen <= 0 {
		cowlLen = 2.0 * evIn.HydraulicDiameterM
	}
	kFric := fDarcy * (cowlLen / math.Max(evIn.HydraulicDiameterM, 1e-4))

	var kDean, kDiff, deanNum float64
	if sduct != nil {
		evSD, err := intake.SDuctLoft(*sduct)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidAeroInput, err)
		}
		dh := evSD.HydraulicDiameterM
		reSD := math.Max(2.5e4, reynoldsPerM*dh*math.Max(0.15, mach))
		fSD := math.Max(0.013, 0.3164/math.Pow(reSD, 0.25))
		kFric += fSD * (evSD.ArcLengthM / math.Max(dh, 1e-4))

		if evSD.OffsetM > 1e-6 && evSD.MinBendRadiusM < 1e5 {
			curvRatio := dh / (2.0 * evSD.MinBendRadiusM)
			deanNum = reSD * math.Sqrt(curvRatio)
			turnRad := evSD.MaxTurnAngleDeg * math.Pi / 180.0
			// Ito/Idelchik counter-rotating S-bend Dean-vortex loss amplified by adverse diffusion gradient.
			diffAmp := 1.0 + 0.45*math.Max(0, evSD.DiffusionRatio-1.0)
			kDean = 0.34 * (2.0 * turnRad / math.Pi) * math.Sqrt(2.0*curvRatio) * diffAmp
		}
		if evSD.DiffusionRatio > 1.0 {
			term := 1.0 - 1.0/evSD.DiffusionRatio
			schedFactor := 0.15
			if sduct.DiffusionSchedule == intake.DiffusionLinear {
				schedFactor = 0.20
			} else if sduct.DiffusionSchedule == intake.DiffusionGerlach {
				schedFactor = 0.13
			}
			kDiff = schedFactor * term * term
		}
	}

	// Internal duct Mach stays subsonic (behind terminal shock if supersonic, capped ~0.62).
	mDuct := math.Min(0.62, 0.85*mach)
	qDuctOverPt := compressibleQOverPt(mDuct, airGamma)

	fricLoss := kFric * qDuctOverPt
	deanLoss := kDean * qDuctOverPt
	diffLoss := kDiff * qDuctOverPt
	internalFactor := clamp(1.0-(fricLoss+deanLoss+diffLoss), 0.25, 1.0)

	etaR := clamp(extShock*lipBL*internalFactor, 0.05, 1.0)
	return &InletRecoveryResult{
		Mach:                   mach,
		EtaR:                   etaR,
		ExternalShockRecovery:  extShock,
		LipAndBLRecovery:       lipBL,
		DuctFrictionLossFrac:   fricLoss,
		SDuctDeanCurvatureLoss: deanLoss,
		SDuctDiffusionLoss:     diffLoss,
		DeanNumber:             deanNum,
	}, nil
}

// EvaluateSpillageDrag computes compressible pre-entry streamtube additive drag
// and cowl-lip suction relief as a function of MassFlowRatio = A_0 / A_capture.
func EvaluateSpillageDrag(
	inSpec intake.IntakeSpec,
	massFlowRatio float64,
	mach float64,
	sRefM2 float64,
) (*SpillageDragResult, error) {
	evIn, err := intake.EvaluateIntake(inSpec)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAeroInput, err)
	}
	if !isFinite(massFlowRatio) || massFlowRatio < 0 || massFlowRatio > 1.5 {
		return nil, fmt.Errorf("%w: massFlowRatio (%.4f) must be in [0, 1.5]", ErrInvalidAeroInput, massFlowRatio)
	}
	if !isFinite(mach) || mach <= 0 || mach > 6.0 {
		return nil, fmt.Errorf("%w: mach (%.4f) must be in (0, 6]", ErrInvalidAeroInput, mach)
	}
	if !isFinite(sRefM2) || sRefM2 <= 0 {
		return nil, fmt.Errorf("%w: sRefM2 (%.4f) must be > 0", ErrInvalidAeroInput, sRefM2)
	}

	ac := evIn.CaptureAreaM2
	if massFlowRatio >= 1.0 {
		return &SpillageDragResult{
			MassFlowRatio: massFlowRatio,
			Mach:          mach,
			InletFaceMach: math.Min(mach, 1.0),
			CaptureAreaM2: ac,
		}, nil
	}

	// Solve subsonic 1D compressible streamtube deceleration A_0 -> A_c for M_1.
	mRef := math.Min(mach, 1.0)
	targetFlux := massFlowRatio * isentropicMassFluxFunc(mRef, airGamma)
	m1 := invertSubsonicMassFlux(targetFlux, mRef, airGamma)

	// Static pressure ratio P_1 / P_0 assuming isentropic subsonic deceleration (or behind bow shock for M > 1).
	var p1OverP0 float64
	if mach <= 1.0 {
		t0OverT1 := (1.0 + 0.5*(airGamma-1.0)*mach*mach) / (1.0 + 0.5*(airGamma-1.0)*m1*m1)
		p1OverP0 = math.Pow(t0OverT1, airGamma/(airGamma-1.0))
	} else {
		// Detached bow-wave supersonic spillage: stagnation recovery behind normal shock.
		pt2OverPt0 := normalShockPtRatio(mach, airGamma)
		pt0OverP0 := math.Pow(1.0+0.5*(airGamma-1.0)*mach*mach, airGamma/(airGamma-1.0))
		pt2OverP0 := pt2OverPt0 * pt0OverP0
		p1OverP0 = pt2OverP0 / math.Pow(1.0+0.5*(airGamma-1.0)*m1*m1, airGamma/(airGamma-1.0))
	}

	// Exact streamtube pre-entry momentum balance:
	// D_add / (P_0 * A_c) = (P_1/P_0)*(1 + gamma*M_1^2) - MFR*(1 + gamma*M_0^2) - (1 - MFR)
	num := p1OverP0*(1.0+airGamma*m1*m1) - massFlowRatio*(1.0+airGamma*mach*mach) - (1.0 - massFlowRatio)
	q0OverP0 := 0.5 * airGamma * mach * mach
	cdAddAc := math.Max(0, num/math.Max(q0OverP0, 1e-12))

	// Rounded cowl-lip suction factor K_lip (Seddon & Goldsmith / ESDU 81024):
	// subsonic rounded lips recover up to ~75% of additive force; sharp/supersonic lips recover ~0.
	baseK := clamp(2.1*math.Sqrt(evIn.LipBluntnessRatio), 0.08, 0.76)
	if inSpec.Kind == intake.NACAFlushIntake {
		baseK *= 0.25
	}
	var machDecay float64
	switch {
	case mach <= 0.75:
		machDecay = 1.0
	case mach >= 1.15:
		machDecay = 0.0
	default:
		u := (mach - 0.75) / 0.40
		machDecay = 1.0 - u*u*(3.0-2.0*u)
	}
	kLip := baseK * machDecay

	addCD := cdAddAc * (ac / sRefM2)
	suctionCD := kLip * addCD
	netSpillCD := addCD - suctionCD

	return &SpillageDragResult{
		MassFlowRatio:      massFlowRatio,
		Mach:               mach,
		InletFaceMach:      m1,
		CaptureAreaM2:      ac,
		LipSuctionFactor:   kLip,
		AdditiveDeltaCD:    addCD,
		LipSuctionOffsetCD: suctionCD,
		DeltaCDSpillage:    netSpillCD,
	}, nil
}

// EvaluateNozzleDrag computes external aft-nacelle boattail pressure/separation drag
// and blunt annular base rim drag referenced to SRefM2.
// jetPressureRatio (P_t9 / P_0) <= 0 defaults to 2.0 (operating exhaust plume).
func EvaluateNozzleDrag(
	nozSpec intake.NozzleSpec,
	mach float64,
	sRefM2 float64,
	jetPressureRatio float64,
) (*NozzleDragResult, error) {
	evNoz, err := intake.EvaluateNozzle(nozSpec)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAeroInput, err)
	}
	if !isFinite(mach) || mach <= 0 || mach > 6.0 {
		return nil, fmt.Errorf("%w: mach (%.4f) must be in (0, 6]", ErrInvalidAeroInput, mach)
	}
	if !isFinite(sRefM2) || sRefM2 <= 0 {
		return nil, fmt.Errorf("%w: sRefM2 (%.4f) must be > 0", ErrInvalidAeroInput, sRefM2)
	}
	if !isFinite(jetPressureRatio) || jetPressureRatio < 0 {
		return nil, fmt.Errorf("%w: jetPressureRatio must be finite and >= 0", ErrInvalidAeroInput)
	}
	if jetPressureRatio == 0 {
		jetPressureRatio = 2.0
	}

	// 1. Boattail drag on projected aft-facing boattail annulus (Hoerner / Raymer Sec. 12.5.4).
	betaRad := evNoz.BoattailAngleDeg * math.Pi / 180.0
	sinB := math.Sin(betaRad)
	transPeak := 1.0 + 0.55*math.Exp(-math.Pow((mach-0.98)/0.22, 2))
	// Under-expanded jet plume reduces boattail separation slightly compared to power-off windmilling (NPR~1).
	plumeFactor := 1.0
	if jetPressureRatio > 1.2 {
		plumeFactor = clamp(1.08-0.06*math.Log(jetPressureRatio), 0.78, 1.05)
	}
	cdBtProj := (0.022 + 0.92*sinB*sinB) * transPeak * plumeFactor
	deltaCDBt := cdBtProj * (evNoz.BoattailProjAreaM2 / sRefM2)

	// 2. Blunt annular base drag (Raymer Eq. 12.38 subsonic + smooth supersonic continuation).
	var cdBaseArea float64
	if mach <= 1.0 {
		dm := math.Max(0, mach-0.161)
		cdBaseArea = 0.139 + 0.419*dm*dm
	} else {
		cdAt1 := 0.139 + 0.419*(1.0-0.161)*(1.0-0.161) // 0.43394
		cdBaseArea = cdAt1 / math.Pow(mach, 0.85)
	}
	baseRelief := 1.0
	if jetPressureRatio > 1.5 {
		baseRelief = 0.85
	}
	deltaCDBase := cdBaseArea * baseRelief * (evNoz.BaseAreaM2 / sRefM2)

	return &NozzleDragResult{
		Mach:             mach,
		BoattailAngleDeg: evNoz.BoattailAngleDeg,
		BoattailAreaM2:   evNoz.BoattailProjAreaM2,
		BaseAreaM2:       evNoz.BaseAreaM2,
		DeltaCDBoattail:  deltaCDBt,
		DeltaCDBase:      deltaCDBase,
		DeltaCDNozzle:    deltaCDBt + deltaCDBase,
	}, nil
}

func normalShockPtRatio(m, gamma float64) float64 {
	if m <= 1.0 {
		return 1.0
	}
	m2 := m * m
	term1 := ((gamma + 1.0) * m2) / (2.0 + (gamma-1.0)*m2)
	term2 := (gamma + 1.0) / (2.0*gamma*m2 - (gamma - 1.0))
	return math.Pow(term1, gamma/(gamma-1.0)) * math.Pow(term2, 1.0/(gamma-1.0))
}

func compressibleQOverPt(m, gamma float64) float64 {
	if m <= 0 {
		return 0
	}
	pOverPt := math.Pow(1.0+0.5*(gamma-1.0)*m*m, -gamma/(gamma-1.0))
	return 0.5 * gamma * m * m * pOverPt
}

func isentropicMassFluxFunc(m, gamma float64) float64 {
	exp := -(gamma + 1.0) / (2.0 * (gamma - 1.0))
	return m * math.Pow(1.0+0.5*(gamma-1.0)*m*m, exp)
}

func invertSubsonicMassFlux(target, mHi, gamma float64) float64 {
	if target <= 0 {
		return 0
	}
	lo, hi := 0.0, math.Min(mHi, 1.0)
	if target >= isentropicMassFluxFunc(hi, gamma) {
		return hi
	}
	for iter := 0; iter < 44; iter++ {
		mid := 0.5 * (lo + hi)
		if isentropicMassFluxFunc(mid, gamma) < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	return 0.5 * (lo + hi)
}
