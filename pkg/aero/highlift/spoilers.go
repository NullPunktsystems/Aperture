package highlift

import (
	"errors"
	"fmt"
	"math"
)

// SpoilerKind distinguishes wing lift-dump spoilers from fuselage/tail speedbrakes.
type SpoilerKind string

const (
	FlightSpoiler      SpoilerKind = "flight_spoiler"
	GroundLiftDump     SpoilerKind = "ground_lift_dump"
	FuselageSpeedbrake SpoilerKind = "fuselage_speedbrake"
)

// AllSpoilerKinds returns all supported spoiler and speedbrake device kinds.
func AllSpoilerKinds() []SpoilerKind {
	return []SpoilerKind{
		FlightSpoiler,
		GroundLiftDump,
		FuselageSpeedbrake,
	}
}

// Label returns a concise UI label for k.
func (k SpoilerKind) Label() string {
	switch k {
	case FlightSpoiler:
		return "Wing Flight Spoiler"
	case GroundLiftDump:
		return "Ground Lift-Dump Spoiler"
	case FuselageSpeedbrake:
		return "Fuselage / Tail Speedbrake"
	default:
		return string(k)
	}
}

// IsValid reports whether k is a supported SpoilerKind.
func (k SpoilerKind) IsValid() bool {
	switch k {
	case FlightSpoiler, GroundLiftDump, FuselageSpeedbrake:
		return true
	default:
		return false
	}
}

// IsWingMounted reports whether k spoils upper-surface wing circulation.
func (k SpoilerKind) IsWingMounted() bool {
	return k == FlightSpoiler || k == GroundLiftDump
}

// SpoilerSpec defines a wing-mounted spoiler panel or fuselage/tail speedbrake.
type SpoilerSpec struct {
	ID            string
	Name          string
	Kind          SpoilerKind
	EtaIn         float64 // Wing inboard span station [0, 1) (wing spoilers)
	EtaOut        float64 // Wing outboard span station (EtaIn, 1] (wing spoilers)
	ChordRatio    float64 // Spoiler panel chord ratio cs/c in (0, 0.50] (wing spoilers)
	HingeXFrac    float64 // Chordwise hinge station x_h/c in [0.20, 0.90] (defaults to 0.65 when 0)
	HingeSweepDeg float64 // Hinge-line sweep [deg] in (-80, 80)
	BrakeAreaM2   float64 // Physical speedbrake panel area S_sb [m^2] (FuselageSpeedbrake)
	AreaRatio     float64 // Optional S_sb / S_ref fallback when BrakeAreaM2 == 0 (FuselageSpeedbrake)
	DeflectionDeg float64 // Deployment angle [deg] in [0, 90]
	SingleSide    bool    // True for a single left or right wing panel; False for symmetric pair
	IsLeftWing    bool    // When SingleSide is true: false = right (+Y) wing, true = left (-Y) wing
}

// SpoilerResult reports 6-DOF aerodynamic force and moment increments from spoiler
// or speedbrake deployment (Body FRD moments: +Cl right wing down, +Cm nose up, +Cn nose right).
type SpoilerResult struct {
	DeltaCL    float64 // Lift increment (negative for wing lift-dump spoilers)
	DeltaCLMax float64 // Peak lift reduction (<= 0)
	DeltaCD0   float64 // Parasitic bluff-body / separated-wake drag increment (>= 0)
	DeltaK     float64 // Induced-drag span-efficiency penalty (>= 0)
	DeltaCm0   float64 // Pitching-moment increment about 0.25 MAC
	DeltaCl    float64 // Rolling-moment increment (+ right wing drops)
	DeltaCn    float64 // Yawing-moment increment (+ nose right, proverse yaw on right roll)
}

// SpoileronConfig configures roll-assist spoileron mixing combined with symmetric
// flight-spoiler speedbrake / lift-dump deployment.
type SpoileronConfig struct {
	Wing                 WingConfig
	EtaIn                float64 // Inboard spoileron station [0, 1)
	EtaOut               float64 // Outboard spoileron station (EtaIn, 1]
	ChordRatio           float64 // Spoiler chord ratio cs/c in (0, 0.50]
	HingeXFrac           float64 // Chordwise hinge station x_h/c
	HingeSweepDeg        float64 // Hinge sweep [deg]
	MaxDeflectionDeg     float64 // Mechanical maximum spoiler deflection [deg] (e.g. 45 deg)
	MaxAileronDeg        float64 // Full-stick aileron deflection reference [deg] (e.g. 25 deg)
	DeadbandAileronDeg   float64 // Small-input aileron deadband before spoilerons crack open [deg]
	GainDegPerAileronDeg float64 // Spoileron deflection per deg aileron past deadband
}

// DefaultSpoileronConfig returns calibrated transport/utility wing flight-spoileron parameters.
func DefaultSpoileronConfig() SpoileronConfig {
	return SpoileronConfig{
		Wing:                 DefaultWingConfig(),
		EtaIn:                0.38,
		EtaOut:               0.76,
		ChordRatio:           0.14,
		HingeXFrac:           0.68,
		HingeSweepDeg:        10.0,
		MaxDeflectionDeg:     45.0,
		MaxAileronDeg:        25.0,
		DeadbandAileronDeg:   2.5,
		GainDegPerAileronDeg: 1.85,
	}
}

// SpoileronMixResult holds asymmetric left/right spoiler deflections and the
// resulting coupled roll, proverse-yaw, lift-loss, and drag increments.
type SpoileronMixResult struct {
	AileronDeflectDeg float64 // Input roll-right command [deg] (+ roll right, - roll left)
	SymmetricDumpFrac float64 // Input symmetric speedbrake / dump fraction [0, 1]
	LeftDeflectDeg    float64 // Commanded port (-Y) spoiler deflection [deg] in [0, MaxDeflectionDeg]
	RightDeflectDeg   float64 // Commanded starboard (+Y) spoiler deflection [deg] in [0, MaxDeflectionDeg]
	DeltaCl           float64 // Roll-moment coefficient (+ rolls right when RightDeflect > LeftDeflect)
	DeltaCn           float64 // Yaw-moment coefficient (+ yaws right, proverse yaw relief)
	DeltaCL           float64 // Net lift loss (<= 0)
	DeltaCD0          float64 // Net drag increment (>= 0)
	DeltaCm0          float64 // Net pitching-moment increment
}

func validateSpoilerSpec(sp SpoilerSpec) error {
	if !sp.Kind.IsValid() {
		return fmt.Errorf("highlift: invalid SpoilerKind %q", sp.Kind)
	}
	vals := []struct {
		name string
		v    float64
	}{
		{"EtaIn", sp.EtaIn},
		{"EtaOut", sp.EtaOut},
		{"ChordRatio", sp.ChordRatio},
		{"HingeXFrac", sp.HingeXFrac},
		{"HingeSweepDeg", sp.HingeSweepDeg},
		{"BrakeAreaM2", sp.BrakeAreaM2},
		{"AreaRatio", sp.AreaRatio},
		{"DeflectionDeg", sp.DeflectionDeg},
	}
	for _, x := range vals {
		if !isFinite(x.v) {
			return fmt.Errorf("highlift: spoiler %q has non-finite %s", sp.ID, x.name)
		}
	}
	if sp.DeflectionDeg < 0 || sp.DeflectionDeg > 90.0 {
		return fmt.Errorf("highlift: spoiler %q DeflectionDeg %g must lie in [0, 90]", sp.ID, sp.DeflectionDeg)
	}
	if sp.Kind.IsWingMounted() {
		if sp.EtaIn < 0 || sp.EtaOut > 1.0 || sp.EtaOut <= sp.EtaIn {
			return fmt.Errorf("highlift: wing spoiler %q invalid span range [%g, %g]", sp.ID, sp.EtaIn, sp.EtaOut)
		}
		if sp.ChordRatio <= 0 || sp.ChordRatio > 0.50 {
			return fmt.Errorf("highlift: wing spoiler %q ChordRatio %g must lie in (0, 0.50]", sp.ID, sp.ChordRatio)
		}
		if sp.HingeXFrac != 0 && (sp.HingeXFrac < 0.15 || sp.HingeXFrac > 0.95) {
			return fmt.Errorf("highlift: wing spoiler %q HingeXFrac %g must lie in [0.15, 0.95]", sp.ID, sp.HingeXFrac)
		}
		if math.Abs(sp.HingeSweepDeg) >= 80.0 {
			return fmt.Errorf("highlift: wing spoiler %q HingeSweepDeg %g must lie in (-80, 80)", sp.ID, sp.HingeSweepDeg)
		}
	} else {
		if sp.BrakeAreaM2 < 0 || sp.AreaRatio < 0 {
			return fmt.Errorf("highlift: fuselage speedbrake %q area must be >= 0", sp.ID)
		}
		if sp.BrakeAreaM2 <= 0 && sp.AreaRatio <= 0 {
			return fmt.Errorf("highlift: fuselage speedbrake %q requires BrakeAreaM2 > 0 or AreaRatio > 0", sp.ID)
		}
	}
	return nil
}

// EvaluateSpoiler computes aerodynamic force and moment increments for one
// wing-mounted spoiler or fuselage/tail speedbrake.
func EvaluateSpoiler(wing WingConfig, sp SpoilerSpec) (SpoilerResult, error) {
	rw, err := resolveWingConfig(wing)
	if err != nil {
		return SpoilerResult{}, err
	}
	if err := validateSpoilerSpec(sp); err != nil {
		return SpoilerResult{}, err
	}
	if sp.DeflectionDeg <= 1e-9 {
		return SpoilerResult{}, nil
	}

	deflRad := sp.DeflectionDeg * degToRad
	sinDefl := math.Sin(deflRad)

	if sp.Kind == FuselageSpeedbrake {
		areaRatio := sp.AreaRatio
		if sp.BrakeAreaM2 > 0 {
			areaRatio = sp.BrakeAreaM2 / rw.SRef
		}
		if areaRatio > 1.5 {
			return SpoilerResult{}, fmt.Errorf("highlift: fuselage speedbrake area ratio %g exceeds 1.5*SRef", areaRatio)
		}
		// Hoerner bluff flat-plate cavity speedbrake drag: CD_plate ~ 1.18 * sin^2(delta).
		const cdPlate = 1.18
		dCD0 := cdPlate * areaRatio * sinDefl * sinDefl
		return SpoilerResult{
			DeltaCD0: dCD0,
		}, nil
	}

	// Wing-mounted FlightSpoiler or GroundLiftDump (Roskam Part VI Sec. 10.2 / DATCOM 6.2).
	swf := spanAreaFraction(sp.EtaIn, sp.EtaOut, rw.taper, sp.SingleSide)
	cosHinge := math.Cos(sp.HingeSweepDeg * degToRad)
	xh := sp.HingeXFrac
	if xh == 0 {
		xh = 0.65
	}
	// Projected spoiler height above wing contour h_s / c = (cs/c) * sin(delta_s).
	hsOverC := sp.ChordRatio * sinDefl

	// Forward-mounted & ground lift-dump spoilers spoil more upper-surface circulation.
	dumpGain := 1.85
	maxReductionGain := 1.05
	plateDragGain := 1.12
	if sp.Kind == GroundLiftDump {
		dumpGain = 2.35
		maxReductionGain = 1.35
		plateDragGain = 1.28
	}
	aftAtten := clamp(1.25-0.65*xh, 0.55, 1.15)
	slopeRatio := clamp(rw.clAlpha/(2.0*math.Pi), 0.40, 1.0)

	// Lift dump: negative DeltaCL increasing monotonically in magnitude with deflection.
	dCL := -dumpGain * slopeRatio * aftAtten * math.Pow(hsOverC, 0.85) * swf * cosHinge
	dCLMax := -maxReductionGain * dumpGain * 0.62 * aftAtten * math.Pow(hsOverC, 0.85) * swf * cosHinge

	// Separated bluff-wake parasitic drag DeltaCD0 > 0.
	dCD0 := plateDragGain * sp.ChordRatio * swf * cosHinge * math.Pow(sinDefl, 1.75)

	// Spanload wake notch induced-drag penalty DeltaK > 0.
	dK := rw.kClean * 0.55 * swf * sinDefl

	// Aft upper-surface pressure spoilage (xh > 0.25) unloads the aft airfoil chord,
	// shifting remaining lift slightly forward -> small positive (nose-up) or near-zero DeltaCm0.
	dCm0 := -dCL * (xh - 0.35) * 0.28 * cosHinge

	var dCl, dCn float64
	if sp.SingleSide {
		// Area-weighted lateral moment arm eta_bar in (0, 0.5] of full wingspan b:
		// y / b = 0.5 * eta.
		etaMid := spoilerMomentArmEta(sp.EtaIn, sp.EtaOut, rw.taper)
		armOverB := 0.5 * etaMid
		// Right wing (+Y): negative dCL drops right wing -> +DeltaCl; positive dCD0 pulls right wing aft -> +DeltaCn.
		// Left wing (-Y): negative dCL drops left wing -> -DeltaCl; positive dCD0 pulls left wing aft -> -DeltaCn.
		sideSign := 1.0
		if sp.IsLeftWing {
			sideSign = -1.0
		}
		dCl = sideSign * (-dCL) * armOverB
		dCn = sideSign * dCD0 * armOverB
	}

	return SpoilerResult{
		DeltaCL:    dCL,
		DeltaCLMax: dCLMax,
		DeltaCD0:   dCD0,
		DeltaK:     dK,
		DeltaCm0:   dCm0,
		DeltaCl:    dCl,
		DeltaCn:    dCn,
	}, nil
}

// spoilerMomentArmEta computes the chord-weighted centroid span fraction eta in [etaIn, etaOut].
func spoilerMomentArmEta(etaIn, etaOut, taper float64) float64 {
	dEta := etaOut - etaIn
	if dEta <= 1e-9 {
		return 0.5 * (etaIn + etaOut)
	}
	dEta2 := etaOut*etaOut - etaIn*etaIn
	dEta3 := etaOut*etaOut*etaOut - etaIn*etaIn*etaIn
	areaInt := dEta - 0.5*(1.0-taper)*dEta2
	if areaInt <= 1e-12 {
		return 0.5 * (etaIn + etaOut)
	}
	momInt := 0.5*dEta2 - (1.0-taper)*dEta3/3.0
	return clamp(momInt/areaInt, etaIn, etaOut)
}

// EvaluateSpoilers evaluates and sums a slice of spoilers and speedbrakes.
func EvaluateSpoilers(wing WingConfig, spoilers []SpoilerSpec) (SpoilerResult, error) {
	if _, err := resolveWingConfig(wing); err != nil {
		return SpoilerResult{}, err
	}
	var sum SpoilerResult
	for _, sp := range spoilers {
		r, err := EvaluateSpoiler(wing, sp)
		if err != nil {
			return SpoilerResult{}, err
		}
		sum.DeltaCL += r.DeltaCL
		sum.DeltaCLMax += r.DeltaCLMax
		sum.DeltaCD0 += r.DeltaCD0
		sum.DeltaK += r.DeltaK
		sum.DeltaCm0 += r.DeltaCm0
		sum.DeltaCl += r.DeltaCl
		sum.DeltaCn += r.DeltaCn
	}
	return sum, nil
}

// ApplySpoilersToConfig folds a SpoilerResult into an existing high-lift ConfigResult
// so longitudinal polars reflect deployed flight spoilers, ground lift-dump, or speedbrakes.
func ApplySpoilersToConfig(cfg ConfigResult, sp SpoilerResult) ConfigResult {
	out := cfg
	out.DeltaCL0 += sp.DeltaCL
	out.DeltaCLMax += sp.DeltaCLMax
	out.DeltaCD0 += sp.DeltaCD0
	out.DeltaK += sp.DeltaK
	out.DeltaCm0 += sp.DeltaCm0
	out.EffectiveCL0 += sp.DeltaCL
	out.EffectiveCLMax = math.Max(0.05, out.EffectiveCLMax+sp.DeltaCLMax)
	out.EffectiveCD0 = math.Max(0.001, out.EffectiveCD0+sp.DeltaCD0)
	out.EffectiveK = math.Max(1e-4, out.EffectiveK+sp.DeltaK)
	out.EffectiveCm0 += sp.DeltaCm0
	return out
}

// ComputeSpoileronMix evaluates roll-assist spoileron mixing combined with
// symmetric speedbrake / lift-dump fraction using DefaultSpoileronConfig.
//
// Sign conventions (Body FRD):
//   - aileronDeflectDeg > 0: roll-right command -> right spoiler deflects up more
//     than left spoiler, producing DeltaCl > 0 (right wing down) and DeltaCn > 0
//     (proverse right yaw relieving adverse aileron yaw).
//   - symmetricDumpFrac in [0, 1]: baseline symmetric flight-spoiler deployment;
//     when roll is commanded on top of high dump bias, the up-going wing saturates
//     at MaxDeflectionDeg while the opposite spoiler washes out toward 0 deg to
//     preserve lateral roll authority.
func ComputeSpoileronMix(aileronDeflectDeg, symmetricDumpFrac float64) (SpoileronMixResult, error) {
	return ComputeSpoileronMixWithConfig(DefaultSpoileronConfig(), aileronDeflectDeg, symmetricDumpFrac)
}

// ComputeSpoileronMixWithConfig evaluates roll-assist spoileron mixing for a custom
// aircraft wing and spoiler panel configuration.
func ComputeSpoileronMixWithConfig(
	cfg SpoileronConfig,
	aileronDeflectDeg, symmetricDumpFrac float64,
) (SpoileronMixResult, error) {
	if !isFinite(aileronDeflectDeg) || !isFinite(symmetricDumpFrac) {
		return SpoileronMixResult{}, errors.New("highlift: non-finite spoileron command input")
	}
	if symmetricDumpFrac < 0 || symmetricDumpFrac > 1.0 {
		return SpoileronMixResult{}, fmt.Errorf("highlift: symmetricDumpFrac %g must lie in [0, 1]", symmetricDumpFrac)
	}
	if _, err := resolveWingConfig(cfg.Wing); err != nil {
		return SpoileronMixResult{}, err
	}
	if !isFinite(cfg.MaxDeflectionDeg) || cfg.MaxDeflectionDeg <= 0 || cfg.MaxDeflectionDeg > 90.0 {
		return SpoileronMixResult{}, fmt.Errorf("highlift: MaxDeflectionDeg %g must lie in (0, 90]", cfg.MaxDeflectionDeg)
	}
	if !isFinite(cfg.DeadbandAileronDeg) || cfg.DeadbandAileronDeg < 0 || cfg.DeadbandAileronDeg >= 45.0 {
		return SpoileronMixResult{}, fmt.Errorf("highlift: DeadbandAileronDeg %g must lie in [0, 45)", cfg.DeadbandAileronDeg)
	}
	gain := cfg.GainDegPerAileronDeg
	if !isFinite(gain) || gain < 0 {
		return SpoileronMixResult{}, fmt.Errorf("highlift: GainDegPerAileronDeg %g must be finite and >= 0", gain)
	}
	if gain == 0 {
		gain = 1.85
	}
	maxAil := cfg.MaxAileronDeg
	if !isFinite(maxAil) || maxAil <= 0 {
		maxAil = 25.0
	}

	ailClamped := clamp(aileronDeflectDeg, -maxAil*1.5, maxAil*1.5)
	baseDeg := symmetricDumpFrac * cfg.MaxDeflectionDeg

	// Effective roll differential past deadband [deg].
	absAil := math.Abs(ailClamped)
	diffDeg := 0.0
	if absAil > cfg.DeadbandAileronDeg {
		diffDeg = (absAil - cfg.DeadbandAileronDeg) * gain
	}

	leftDeg := baseDeg
	rightDeg := baseDeg
	if diffDeg > 0 {
		if ailClamped > 0 {
			// Roll right: deploy starboard (+Y) spoiler; wash out port (-Y) spoiler by any saturation overflow.
			targetRight := baseDeg + diffDeg
			overflow := math.Max(0, targetRight-cfg.MaxDeflectionDeg)
			rightDeg = math.Min(cfg.MaxDeflectionDeg, targetRight)
			leftDeg = math.Max(0, baseDeg-overflow-0.35*math.Min(baseDeg, diffDeg))
		} else {
			// Roll left: deploy port (-Y) spoiler; wash out starboard (+Y) spoiler by saturation overflow.
			targetLeft := baseDeg + diffDeg
			overflow := math.Max(0, targetLeft-cfg.MaxDeflectionDeg)
			leftDeg = math.Min(cfg.MaxDeflectionDeg, targetLeft)
			rightDeg = math.Max(0, baseDeg-overflow-0.35*math.Min(baseDeg, diffDeg))
		}
	}

	xh := cfg.HingeXFrac
	if xh == 0 {
		xh = 0.68
	}
	rightSpec := SpoilerSpec{
		ID:            "spoileron_right",
		Kind:          FlightSpoiler,
		EtaIn:         cfg.EtaIn,
		EtaOut:        cfg.EtaOut,
		ChordRatio:    cfg.ChordRatio,
		HingeXFrac:    xh,
		HingeSweepDeg: cfg.HingeSweepDeg,
		DeflectionDeg: rightDeg,
		SingleSide:    true,
		IsLeftWing:    false,
	}
	leftSpec := rightSpec
	leftSpec.ID = "spoileron_left"
	leftSpec.DeflectionDeg = leftDeg
	leftSpec.IsLeftWing = true

	rRes, err := EvaluateSpoiler(cfg.Wing, rightSpec)
	if err != nil {
		return SpoileronMixResult{}, err
	}
	lRes, err := EvaluateSpoiler(cfg.Wing, leftSpec)
	if err != nil {
		return SpoileronMixResult{}, err
	}

	return SpoileronMixResult{
		AileronDeflectDeg: aileronDeflectDeg,
		SymmetricDumpFrac: symmetricDumpFrac,
		LeftDeflectDeg:    leftDeg,
		RightDeflectDeg:   rightDeg,
		DeltaCl:           rRes.DeltaCl + lRes.DeltaCl,
		DeltaCn:           rRes.DeltaCn + lRes.DeltaCn,
		DeltaCL:           rRes.DeltaCL + lRes.DeltaCL,
		DeltaCD0:          rRes.DeltaCD0 + lRes.DeltaCD0,
		DeltaCm0:          rRes.DeltaCm0 + lRes.DeltaCm0,
	}, nil
}
