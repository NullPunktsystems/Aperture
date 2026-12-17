// Package oei implements Aperture's multi-engine One-Engine-Inoperative (OEI)
// asymmetric-thrust lateral-directional equilibrium, climb-gradient loss, and
// Minimum Control Speed (V_MC) solver (#179) per FAR 23.149 and CS-25.149 physics.
package oei

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

var (
	ErrNonFiniteInput     = errors.New("oei: non-finite input parameter")
	ErrInvalidGeometry    = errors.New("oei: invalid reference geometry or aircraft mass")
	ErrInvalidAtmosphere  = errors.New("oei: air density must be strictly positive")
	ErrInvalidAirspeed    = errors.New("oei: airspeed must be strictly positive")
	ErrNoEngines          = errors.New("oei: at least two engines are required for multi-engine OEI analysis")
	ErrInvalidEngineIndex = errors.New("oei: failed engine index out of range")
	ErrInvalidControlLim  = errors.New("oei: maximum rudder and aileron deflections must be strictly positive")
	ErrSingularDerivs     = errors.New("oei: lateral-directional control/stability matrix is singular")
	ErrUncontrollableOEI  = errors.New("oei: asymmetric yaw/roll moment exceeds aerodynamic control authority at all speeds")
)

// PropulsorType classifies the engine propulsor for inoperative drag accounting.
type PropulsorType uint8

const (
	PropulsorPropeller PropulsorType = iota
	PropulsorTurbofanJet
	PropulsorEDF
)

// InopMode selects the failed engine's rotor/propeller drag state.
type InopMode uint8

const (
	InopFeathered InopMode = iota
	InopWindmilling
	InopStoppedRotor
)

// BankMode selects how bank angle phi is scheduled during OEI trim and V_MC search.
type BankMode uint8

const (
	// BankMaxTowardLive applies up to MaxBankRad (standard 5 deg per FAR 23.149 / CS-25.149)
	// toward the operative thrust side.
	BankMaxTowardLive BankMode = iota
	// BankZeroSideslip solves for the bank angle toward the operative side that zeroes
	// steady sideslip beta, clamped to [-MaxBankRad, +MaxBankRad].
	BankZeroSideslip
	// BankFixed holds FixedBankRad (+phi = right wing down in Body FRD).
	BankFixed
)

// EngineSpec defines a single engine's installation geometry, thrust, and failed-drag parameters
// in Body FRD coordinates (+X forward, +Y right wing, +Z down).
type EngineSpec struct {
	ID                 string
	Type               PropulsorType
	LateralYM          float64 // Spanwise moment arm y_eng from CG (+Y right, -Y left) [m]
	VerticalZM         float64 // Vertical offset z_eng from CG (+Z below CG, -Z above CG) [m]
	AxialXM            float64 // Longitudinal station x_eng from CG (+X forward) [m]
	ToeInYawRad        float64 // Thrust-axis yaw cant in Body XY plane (+yaw = thrust nose-right) [rad]
	PitchTiltRad       float64 // Thrust-axis pitch tilt (+pitch = thrust tilted upward -Z) [rad]
	MaxTakeoffThrustN  float64 // Rated max takeoff thrust at V -> 0 [N]
	ThrustLapsePerMPS  float64 // Optional linear thrust decay dT/dV >= 0 [N/(m/s)] (0 = constant thrust)
	DiameterM          float64 // Propeller, fan, or ducted rotor diameter [m]
	BladeSolidity      float64 // Blade area ratio B*c/(pi*R) (0 uses type default)
	WindmillDiskCD     float64 // Optional explicit windmilling drag coeff on disk area (0 uses physics model)
	FeatheredDiskCD    float64 // Optional explicit feathered drag coeff on disk area (0 uses physics model)
	ExplicitInopDragN  float64 // Optional fixed additive drag when inoperative [N]
	SlipstreamRollLoss float64 // Optional blown-lift loss rolling moment factor dCl_loss per unit CT (default 0)
}

// LateralDerivatives holds non-dimensional lateral-directional stability and control derivatives
// in Body/Stability FRD convention (angles in radians).
type LateralDerivatives struct {
	CYBeta, CYDeltaA, CYDeltaR float64
	ClBeta, ClDeltaA, ClDeltaR float64
	CnBeta, CnDeltaA, CnDeltaR float64
}

// PolarParams defines symmetric drag polar and OEI trim-drag penalty coefficients.
type PolarParams struct {
	CD0        float64 // Clean/takeoff zero-lift parasitic drag coefficient
	OswaldE    float64 // Span efficiency factor e in (0, 1.5] (default 0.80)
	CLMax      float64 // Maximum lift coefficient for VS1 reference (optional)
	CDBeta2    float64 // Sideslip drag penalty d(CD)/d(beta^2) [1/rad^2] (default 0.25)
	CDRudder2  float64 // Rudder trim drag penalty d(CD)/d(delta_r^2) [1/rad^2] (default 0.04)
	CDAileron2 float64 // Aileron trim drag penalty d(CD)/d(delta_a^2) [1/rad^2] (default 0.02)
}

// Config specifies the complete aircraft, engine array, failure state, and certification limits.
type Config struct {
	MassKg            float64 // Aircraft gross mass [kg]
	SRefM2            float64 // Wing reference area S [m^2]
	BRefM             float64 // Wing span b [m]
	AirDensityKgM3    float64 // Ambient air density rho [kg/m^3] (0 defaults to ISA sea level 1.225)
	Engines           []EngineSpec
	FailedEngineIndex int     // Index into Engines for single-engine failure (or primary failed engine)
	AdditionalFailed  []int   // Optional extra failed engine indices for 3/4-engine multi-failure cases
	FailureMode       InopMode
	Derivs            LateralDerivatives
	Polar             PolarParams
	MaxRudderRad      float64  // Maximum rudder travel |delta_r|_max [rad]
	MaxAileronRad     float64  // Maximum aileron travel |delta_a|_max [rad] (0 defaults to 25 deg)
	BankMode          BankMode // Bank scheduling rule
	MaxBankRad        float64  // Maximum allowed bank toward live engine [rad] (0 defaults to 5 deg when BankMode != BankFixed)
	FixedBankRad      float64  // Used when BankMode == BankFixed [rad]
}

// EquilibriumResult captures the solved OEI lateral-directional trim and climb performance at speed V.
type EquilibriumResult struct {
	TrueAirspeedMPS      float64
	EquivAirspeedMPS     float64
	DynamicPressurePa    float64
	BankAngleRad         float64
	SideslipBetaRad      float64
	AileronRad           float64
	RudderRad            float64
	RudderSaturationFrac float64
	ControlSaturated     bool
	OperativeThrustN     float64
	InopDragN            float64
	AsymSideForceN       float64
	AsymRollMomentNm     float64
	AsymYawMomentNm      float64
	CLRequired           float64
	CDOEI                float64
	ClimbGradientAEO     float64 // sin(gamma) all-engines-operative
	ClimbGradientOEI     float64 // sin(gamma) one-engine-inoperative
	ClimbGradientLoss    float64 // ClimbGradientAEO - ClimbGradientOEI
	ClimbRateOEIMPS      float64
	MeetsSecondSegment   bool // Meets FAR 23.2120 / CS-25.121 second-segment OEI climb gradient floor
}

// VMCResult holds the solved minimum airborne control speed V_MC and limiting equilibrium state.
type VMCResult struct {
	VMCTASMPS        float64 // True airspeed at control limit [m/s]
	VMCEASMPS        float64 // Equivalent airspeed at control limit [m/s]
	VMCKnotsEAS      float64 // Equivalent airspeed in knots [kt]
	VS1TASMPS        float64 // 1-g stall speed (populated when Polar.CLMax > 0) [m/s]
	VMCOverVS1       float64 // V_MC / V_S1 ratio (FAR 23.149(c) recommends <= 1.2)
	LimitingControl  string  // "rudder" or "aileron"
	FailedEngineID   string
	EquilibriumAtVMC EquilibriumResult
}

// CriticalEngineReport summarizes V_MC across every single-engine failure candidate.
type CriticalEngineReport struct {
	CriticalEngineIndex int
	CriticalEngineID    string
	MaxVMC              VMCResult
	PerEngine           []VMCResult
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validateConfig(cfg *Config) (rho, maxAil, maxBank float64, failedMask []bool, err error) {
	if cfg == nil {
		return 0, 0, 0, nil, ErrInvalidGeometry
	}
	scalars := []float64{
		cfg.MassKg, cfg.SRefM2, cfg.BRefM, cfg.AirDensityKgM3,
		cfg.MaxRudderRad, cfg.MaxAileronRad, cfg.MaxBankRad, cfg.FixedBankRad,
		cfg.Derivs.CYBeta, cfg.Derivs.CYDeltaA, cfg.Derivs.CYDeltaR,
		cfg.Derivs.ClBeta, cfg.Derivs.ClDeltaA, cfg.Derivs.ClDeltaR,
		cfg.Derivs.CnBeta, cfg.Derivs.CnDeltaA, cfg.Derivs.CnDeltaR,
		cfg.Polar.CD0, cfg.Polar.OswaldE, cfg.Polar.CLMax,
		cfg.Polar.CDBeta2, cfg.Polar.CDRudder2, cfg.Polar.CDAileron2,
	}
	for _, v := range scalars {
		if !isFinite(v) {
			return 0, 0, 0, nil, ErrNonFiniteInput
		}
	}
	if cfg.MassKg <= 0 || cfg.SRefM2 <= 0 || cfg.BRefM <= 0 {
		return 0, 0, 0, nil, fmt.Errorf("%w: mass=%.2f kg, S=%.3f m^2, b=%.3f m", ErrInvalidGeometry, cfg.MassKg, cfg.SRefM2, cfg.BRefM)
	}
	rho = cfg.AirDensityKgM3
	if rho == 0 {
		rho = atmo.Rho0
	}
	if rho < 0 {
		return 0, 0, 0, nil, fmt.Errorf("%w: rho=%.5f kg/m^3", ErrInvalidAtmosphere, rho)
	}
	if len(cfg.Engines) < 2 {
		return 0, 0, 0, nil, ErrNoEngines
	}
	if cfg.FailedEngineIndex < 0 || cfg.FailedEngineIndex >= len(cfg.Engines) {
		return 0, 0, 0, nil, fmt.Errorf("%w: %d (engines=%d)", ErrInvalidEngineIndex, cfg.FailedEngineIndex, len(cfg.Engines))
	}
	failedMask = make([]bool, len(cfg.Engines))
	failedMask[cfg.FailedEngineIndex] = true
	for _, idx := range cfg.AdditionalFailed {
		if idx < 0 || idx >= len(cfg.Engines) {
			return 0, 0, 0, nil, fmt.Errorf("%w: additional failed index %d", ErrInvalidEngineIndex, idx)
		}
		failedMask[idx] = true
	}
	for i, e := range cfg.Engines {
		for _, v := range []float64{
			e.LateralYM, e.VerticalZM, e.AxialXM, e.ToeInYawRad, e.PitchTiltRad,
			e.MaxTakeoffThrustN, e.ThrustLapsePerMPS, e.DiameterM, e.BladeSolidity,
			e.WindmillDiskCD, e.FeatheredDiskCD, e.ExplicitInopDragN, e.SlipstreamRollLoss,
		} {
			if !isFinite(v) {
				return 0, 0, 0, nil, fmt.Errorf("%w: engine %d", ErrNonFiniteInput, i)
			}
		}
		if e.MaxTakeoffThrustN < 0 || e.DiameterM < 0 || e.ExplicitInopDragN < 0 || e.ThrustLapsePerMPS < 0 {
			return 0, 0, 0, nil, fmt.Errorf("%w: negative physical engine dimension on engine %d", ErrInvalidGeometry, i)
		}
	}
	if cfg.MaxRudderRad <= 0 {
		return 0, 0, 0, nil, fmt.Errorf("%w: MaxRudderRad=%.4f", ErrInvalidControlLim, cfg.MaxRudderRad)
	}
	maxAil = cfg.MaxAileronRad
	if maxAil == 0 {
		maxAil = 25.0 * math.Pi / 180.0
	}
	if maxAil < 0 {
		return 0, 0, 0, nil, fmt.Errorf("%w: MaxAileronRad=%.4f", ErrInvalidControlLim, maxAil)
	}
	maxBank = cfg.MaxBankRad
	if maxBank < 0 {
		return 0, 0, 0, nil, fmt.Errorf("%w: MaxBankRad=%.4f < 0", ErrNonFiniteInput, maxBank)
	}
	if maxBank == 0 && cfg.BankMode != BankFixed {
		maxBank = 5.0 * math.Pi / 180.0 // FAR 23.149 / CS-25.149 5-deg bank limit
	}
	return rho, maxAil, maxBank, failedMask, nil
}

// EngineInopDrag computes the aerodynamic drag [N] of a failed engine at dynamic pressure q [Pa].
func EngineInopDrag(e EngineSpec, mode InopMode, qPa float64) float64 {
	if qPa < 0 {
		qPa = 0
	}
	diskArea := 0.25 * math.Pi * e.DiameterM * e.DiameterM
	solidity := e.BladeSolidity
	if solidity <= 0 {
		switch e.Type {
		case PropulsorPropeller:
			solidity = 0.09
		case PropulsorTurbofanJet:
			solidity = 0.35
		case PropulsorEDF:
			solidity = 0.40
		}
	}

	var cdDisk float64
	switch mode {
	case InopFeathered:
		if e.FeatheredDiskCD > 0 {
			cdDisk = e.FeatheredDiskCD
		} else {
			switch e.Type {
			case PropulsorPropeller:
				cdDisk = 0.015 + 0.12*solidity
			case PropulsorTurbofanJet, PropulsorEDF:
				// Ducted fans/jets cannot feather blades without bypass blockers; use low-drag windmilling spool.
				cdDisk = 0.06 + 0.18*solidity
			}
		}
	case InopWindmilling:
		if e.WindmillDiskCD > 0 {
			cdDisk = e.WindmillDiskCD
		} else {
			switch e.Type {
			case PropulsorPropeller:
				cdDisk = 0.10 + 0.85*solidity
			case PropulsorTurbofanJet:
				cdDisk = 0.12 + 0.35*solidity
			case PropulsorEDF:
				cdDisk = 0.14 + 0.40*solidity
			}
		}
	case InopStoppedRotor:
		cdDisk = 1.15 * solidity
	}
	return e.ExplicitInopDragN + qPa*diskArea*cdDisk
}

func engineOperativeThrust(e EngineSpec, vMPS float64) float64 {
	t := e.MaxTakeoffThrustN - e.ThrustLapsePerMPS*vMPS
	if t < 0 {
		return 0
	}
	return t
}

// computeAsymmetricLoads sums Body-FRD forces and moments across operative and failed engines.
func computeAsymmetricLoads(cfg *Config, failedMask []bool, vMPS, qPa float64) (tAEO, tOEI, dInop, fyAsym, lAsym, nAsym float64) {
	for i, e := range cfg.Engines {
		tAvail := engineOperativeThrust(e, vMPS)
		cosYaw, sinYaw := math.Cos(e.ToeInYawRad), math.Sin(e.ToeInYawRad)
		cosPitch, sinPitch := math.Cos(e.PitchTiltRad), math.Sin(e.PitchTiltRad)
		tAEO += tAvail * cosPitch * cosYaw

		var fx, fy, fz float64
		if !failedMask[i] {
			fx = tAvail * cosPitch * cosYaw
			fy = tAvail * cosPitch * sinYaw
			fz = -tAvail * sinPitch
			tOEI += fx
		} else {
			drag := EngineInopDrag(e, cfg.FailureMode, qPa)
			dInop += drag
			fx = -drag
			if e.SlipstreamRollLoss != 0 {
				// Loss of blown lift on wing hosting failed tractor prop rolls toward failed wing:
				// failed left wing (y < 0) drops -> negative roll moment L < 0; failed right (y > 0) -> L > 0.
				lAsym += math.Copysign(1.0, e.LateralYM) * math.Abs(e.SlipstreamRollLoss) * tAvail * math.Abs(e.LateralYM)
			}
		}

		// Moment M = r x F in Body FRD:
		// Mx (Roll L) = y*Fz - z*Fy
		// Mz (Yaw N)  = x*Fy - y*Fx
		fyAsym += fy
		lAsym += e.LateralYM*fz - e.VerticalZM*fy
		nAsym += e.AxialXM*fy - e.LateralYM*fx
	}
	return
}

// solve3x3 solves A * x = b using Gaussian elimination with partial pivoting.
func solve3x3(a [3][3]float64, b [3]float64) ([3]float64, error) {
	var m [3][4]float64
	for r := 0; r < 3; r++ {
		m[r][0], m[r][1], m[r][2], m[r][3] = a[r][0], a[r][1], a[r][2], b[r]
	}
	for col := 0; col < 3; col++ {
		piv := col
		maxAbs := math.Abs(m[col][col])
		for r := col + 1; r < 3; r++ {
			if v := math.Abs(m[r][col]); v > maxAbs {
				maxAbs = v
				piv = r
			}
		}
		if maxAbs < 1e-12 {
			return [3]float64{}, ErrSingularDerivs
		}
		if piv != col {
			m[col], m[piv] = m[piv], m[col]
		}
		invPiv := 1.0 / m[col][col]
		for r := col + 1; r < 3; r++ {
			fac := m[r][col] * invPiv
			for c := col; c < 4; c++ {
				m[r][c] -= fac * m[col][c]
			}
		}
	}
	var x [3]float64
	for r := 2; r >= 0; r-- {
		sum := m[r][3]
		for c := r + 1; c < 3; c++ {
			sum -= m[r][c] * x[c]
		}
		x[r] = sum / m[r][r]
	}
	return x, nil
}

// SolveEquilibrium solves the coupled lateral-directional OEI equilibrium and climb gradient
// at true airspeed vTASMPS [m/s].
func SolveEquilibrium(cfg Config, vTASMPS float64) (*EquilibriumResult, error) {
	if !isFinite(vTASMPS) || vTASMPS <= 0 {
		return nil, fmt.Errorf("%w: got %.4f m/s", ErrInvalidAirspeed, vTASMPS)
	}
	rho, maxAil, maxBank, failedMask, err := validateConfig(&cfg)
	if err != nil {
		return nil, err
	}
	return solveEquilibriumValidated(&cfg, rho, maxAil, maxBank, failedMask, vTASMPS)
}

func solveEquilibriumValidated(cfg *Config, rho, maxAil, maxBank float64, failedMask []bool, vTASMPS float64) (*EquilibriumResult, error) {
	q := 0.5 * rho * vTASMPS * vTASMPS
	qS := q * cfg.SRefM2
	qSb := qS * cfg.BRefM
	weightN := cfg.MassKg * atmo.G0

	tAEO, tOEI, dInop, fyAsym, lAsym, nAsym := computeAsymmetricLoads(cfg, failedMask, vTASMPS, q)

	// Determine bank angle phi (+phi = right wing down in Body FRD).
	// When right engine is live (nAsym < 0, nose yaws left), banking toward live engine is right-wing-down (phi > 0).
	// When left engine is live (nAsym > 0, nose yaws right), banking toward live engine is left-wing-down (phi < 0).
	d := cfg.Derivs
	var phi float64
	switch cfg.BankMode {
	case BankFixed:
		phi = cfg.FixedBankRad
	case BankMaxTowardLive:
		if math.Abs(nAsym) > 1e-9 {
			phi = -math.Copysign(maxBank, nAsym)
		}
	case BankZeroSideslip:
		// With beta = 0, solve 2x2 (Cl_da*da + Cl_dr*dr = -L/qSb, Cn_da*da + Cn_dr*dr = -N/qSb)
		// and choose sin(phi) = -(qS*(CY_da*da + CY_dr*dr) + fyAsym) / W, clamped to [-maxBank, +maxBank].
		det2 := d.ClDeltaA*d.CnDeltaR - d.ClDeltaR*d.CnDeltaA
		if math.Abs(det2) > 1e-12 {
			rhsL := -lAsym / qSb
			rhsN := -nAsym / qSb
			da0 := (rhsL*d.CnDeltaR - d.ClDeltaR*rhsN) / det2
			dr0 := (d.ClDeltaA*rhsN - rhsL*d.CnDeltaA) / det2
			sinPhi := -(qS*(d.CYDeltaA*da0+d.CYDeltaR*dr0) + fyAsym) / weightN
			sinLim := math.Sin(maxBank)
			if sinPhi > sinLim {
				sinPhi = sinLim
			} else if sinPhi < -sinLim {
				sinPhi = -sinLim
			}
			phi = math.Asin(sinPhi)
		} else if math.Abs(nAsym) > 1e-9 {
			phi = -math.Copysign(maxBank, nAsym)
		}
	}

	mat := [3][3]float64{
		{d.CYBeta, d.CYDeltaA, d.CYDeltaR},
		{d.ClBeta, d.ClDeltaA, d.ClDeltaR},
		{d.CnBeta, d.CnDeltaA, d.CnDeltaR},
	}
	rhs := [3]float64{
		-(weightN/qS)*math.Sin(phi) - fyAsym/qS,
		-lAsym / qSb,
		-nAsym / qSb,
	}
	sol, err := solve3x3(mat, rhs)
	if err != nil {
		return nil, err
	}
	beta, deltaA, deltaR := sol[0], sol[1], sol[2]

	rudFrac := math.Abs(deltaR) / cfg.MaxRudderRad
	ailFrac := math.Abs(deltaA) / maxAil
	saturated := rudFrac > 1.0+1e-9 || ailFrac > 1.0+1e-9

	// OEI vs AEO climb gradient accounting.
	ar := (cfg.BRefM * cfg.BRefM) / cfg.SRefM2
	oswald := cfg.Polar.OswaldE
	if oswald <= 0 {
		oswald = 0.80
	}
	kInd := 1.0 / (math.Pi * ar * oswald)
	cdBeta2 := cfg.Polar.CDBeta2
	if cdBeta2 == 0 {
		cdBeta2 = 0.25
	}
	cdRud2 := cfg.Polar.CDRudder2
	if cdRud2 == 0 {
		cdRud2 = 0.04
	}
	cdAil2 := cfg.Polar.CDAileron2
	if cdAil2 == 0 {
		cdAil2 = 0.02
	}

	clAEO := weightN / qS
	cdAEO := cfg.Polar.CD0 + kInd*clAEO*clAEO
	dragAEO := qS * cdAEO
	gradAEO := (tAEO - dragAEO) / weightN

	cosPhi := math.Max(0.1, math.Cos(phi))
	clOEI := weightN / (qS * cosPhi)
	cdOEI := cfg.Polar.CD0 + kInd*clOEI*clOEI + cdBeta2*beta*beta + cdRud2*deltaR*deltaR + cdAil2*deltaA*deltaA
	dragOEI := qS*cdOEI + dInop
	gradOEI := (tOEI - dragOEI) / weightN

	// FAR 23.2120 / CS-25.121 second-segment minimum OEI climb gradient by engine count.
	minGradReq := 0.024
	if len(cfg.Engines) == 3 {
		minGradReq = 0.027
	} else if len(cfg.Engines) >= 4 {
		minGradReq = 0.030
	}

	vEAS := vTASMPS * math.Sqrt(rho/atmo.Rho0)
	return &EquilibriumResult{
		TrueAirspeedMPS:      vTASMPS,
		EquivAirspeedMPS:     vEAS,
		DynamicPressurePa:    q,
		BankAngleRad:         phi,
		SideslipBetaRad:      beta,
		AileronRad:           deltaA,
		RudderRad:            deltaR,
		RudderSaturationFrac: rudFrac,
		ControlSaturated:     saturated,
		OperativeThrustN:     tOEI,
		InopDragN:            dInop,
		AsymSideForceN:       fyAsym,
		AsymRollMomentNm:     lAsym,
		AsymYawMomentNm:      nAsym,
		CLRequired:           clOEI,
		CDOEI:                cdOEI,
		ClimbGradientAEO:     gradAEO,
		ClimbGradientOEI:     gradOEI,
		ClimbGradientLoss:    gradAEO - gradOEI,
		ClimbRateOEIMPS:      vTASMPS * gradOEI,
		MeetsSecondSegment:   gradOEI >= minGradReq,
	}, nil
}

// SolveVMC solves for the minimum airborne control speed V_MC where control authority
// saturates (|delta_r| == MaxRudderRad or |delta_a| == MaxAileronRad).
func SolveVMC(cfg Config) (*VMCResult, error) {
	rho, maxAil, maxBank, failedMask, err := validateConfig(&cfg)
	if err != nil {
		return nil, err
	}

	satRatio := func(v float64) (float64, *EquilibriumResult, error) {
		eq, err := solveEquilibriumValidated(&cfg, rho, maxAil, maxBank, failedMask, v)
		if err != nil {
			return 0, nil, err
		}
		rFrac := math.Abs(eq.RudderRad) / cfg.MaxRudderRad
		aFrac := math.Abs(eq.AileronRad) / maxAil
		if aFrac > rFrac {
			return aFrac, eq, nil
		}
		return rFrac, eq, nil
	}

	// Check if zero asymmetric load yields V_MC = 0 (e.g. centerline engine failure).
	vLow := 0.5
	rLow, _, err := satRatio(vLow)
	if err != nil {
		return nil, err
	}
	if rLow <= 1.0 {
		eq, _ := solveEquilibriumValidated(&cfg, rho, maxAil, maxBank, failedMask, vLow)
		return buildVMCResult(&cfg, rho, maxAil, vLow, eq), nil
	}

	// Bracket upward until control demand drops below 1.0 (unsaturated).
	// If windmilling drag alone exceeds maximum rudder yaw authority at infinite q,
	// satRatio(vHigh) stays > 1.0 and we report ErrUncontrollableOEI.
	vHigh := 20.0
	var eqHigh *EquilibriumResult
	controllable := false
	for step := 0; step < 14; step++ {
		rHigh, eq, err := satRatio(vHigh)
		if err != nil {
			return nil, err
		}
		if rHigh <= 1.0 {
			controllable = true
			eqHigh = eq
			break
		}
		vLow = vHigh
		vHigh *= 1.8
	}
	if !controllable {
		return nil, ErrUncontrollableOEI
	}

	// Bisection to 1e-10 m/s on V_MC.
	vMid := vHigh
	eqMid := eqHigh
	for iter := 0; iter < 80; iter++ {
		vMid = 0.5 * (vLow + vHigh)
		if vHigh-vLow < 1e-10 {
			break
		}
		rMid, eq, err := satRatio(vMid)
		if err != nil {
			return nil, err
		}
		eqMid = eq
		if rMid > 1.0 {
			vLow = vMid
		} else {
			vHigh = vMid
		}
	}
	eqFinal, err := solveEquilibriumValidated(&cfg, rho, maxAil, maxBank, failedMask, vMid)
	if err != nil {
		eqFinal = eqMid
	}
	return buildVMCResult(&cfg, rho, maxAil, vMid, eqFinal), nil
}

func buildVMCResult(cfg *Config, rho, maxAil, vTAS float64, eq *EquilibriumResult) *VMCResult {
	vEAS := vTAS * math.Sqrt(rho/atmo.Rho0)
	lim := "rudder"
	if math.Abs(eq.AileronRad)/maxAil > math.Abs(eq.RudderRad)/cfg.MaxRudderRad+1e-6 {
		lim = "aileron"
	}
	var vs1, ratio float64
	if cfg.Polar.CLMax > 0 {
		vs1 = math.Sqrt((2.0 * cfg.MassKg * atmo.G0) / (rho * cfg.SRefM2 * cfg.Polar.CLMax))
		if vs1 > 0 {
			ratio = vTAS / vs1
		}
	}
	return &VMCResult{
		VMCTASMPS:        vTAS,
		VMCEASMPS:        vEAS,
		VMCKnotsEAS:      vEAS / 0.5144444444444445,
		VS1TASMPS:        vs1,
		VMCOverVS1:       ratio,
		LimitingControl:  lim,
		FailedEngineID:   cfg.Engines[cfg.FailedEngineIndex].ID,
		EquilibriumAtVMC: *eq,
	}
}

// AnalyzeCriticalEngine evaluates V_MC across every single-engine failure candidate
// in cfg.Engines and identifies the critical engine producing the highest V_MC.
func AnalyzeCriticalEngine(cfg Config) (*CriticalEngineReport, error) {
	if _, _, _, _, err := validateConfig(&cfg); err != nil {
		return nil, err
	}
	report := &CriticalEngineReport{
		CriticalEngineIndex: -1,
		PerEngine:           make([]VMCResult, len(cfg.Engines)),
	}
	for i := range cfg.Engines {
		c := cfg
		c.FailedEngineIndex = i
		c.AdditionalFailed = nil
		res, err := SolveVMC(c)
		if err != nil {
			return nil, fmt.Errorf("engine %d (%s): %w", i, cfg.Engines[i].ID, err)
		}
		report.PerEngine[i] = *res
		if report.CriticalEngineIndex < 0 || res.VMCTASMPS > report.MaxVMC.VMCTASMPS {
			report.CriticalEngineIndex = i
			report.CriticalEngineID = cfg.Engines[i].ID
			report.MaxVMC = *res
		}
	}
	return report, nil
}
