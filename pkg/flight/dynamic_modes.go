package flight

import (
	"errors"
	"math"
	"math/cmplx"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// DynamicModeKind names a canonical rigid-body dynamic stability eigenmode (#134).
type DynamicModeKind string

const (
	ModeShortPeriod    DynamicModeKind = "ShortPeriod"
	ModePhugoid        DynamicModeKind = "Phugoid"
	ModeDutchRoll      DynamicModeKind = "DutchRoll"
	ModeRollSubsidence DynamicModeKind = "RollSubsidence"
	ModeSpiral         DynamicModeKind = "Spiral"
)

// ModeEigenVector holds the normalized 4-state complex modal shape vector:
// Longitudinal: [u, w, q, theta], Lateral: [v, p, r, phi].
type ModeEigenVector struct {
	Amplitudes [4]float64 `json:"amplitudes"`
	PhasesRad  [4]float64 `json:"phases_rad"`
}

// DynamicModeSpec combines an EigenMode with its computed 4-state eigenvector for 3D animation.
type DynamicModeSpec struct {
	Kind      DynamicModeKind `json:"kind"`
	Mode      EigenMode       `json:"mode"`
	Vector    ModeEigenVector `json:"vector"`
	IsLateral bool            `json:"is_lateral"`
	TrimTAS   float64         `json:"trim_tas_m_s"`
}

// ModeAnimationFrame is one deterministic 3D pose frame for viewport eigenmode playback.
type ModeAnimationFrame struct {
	Kind          DynamicModeKind `json:"kind"`
	TimeS         float64         `json:"time_s"`
	DeltaPosCAD   math3d.Vec3     `json:"delta_pos_cad"`
	DeltaEulerRad math3d.Vec3     `json:"delta_euler_rad"` // [dPhi, dTheta, dPsi]
	Quat          math3d.Quat     `json:"quat"`
	AlphaDeltaRad float64         `json:"alpha_delta_rad"`
	BetaDeltaRad  float64         `json:"beta_delta_rad"`
	Envelope      float64         `json:"envelope"`
}

// DynamicModeAnimator drives 3D viewport eigenmode playback for Short Period,
// Phugoid, Dutch Roll, Roll Subsidence, and Spiral modes.
type DynamicModeAnimator struct {
	specs        []DynamicModeSpec
	activeIdx    int
	timeS        float64
	playing      bool
	exaggeration float64
	timeScale    float64
	loopPeriodS  float64
	applyDamping bool
}

// NewDynamicModeAnimator constructs an eigenmode animator from a linearized 12-state
// model and its classified HQReport.
func NewDynamicModeAnimator(lm *LinearModel, hq *HQReport, trimTAS float64) (*DynamicModeAnimator, error) {
	if lm == nil || lm.ALon == nil || lm.ALat == nil {
		return nil, errors.New("flight: linear model is nil")
	}
	if hq == nil || len(hq.Modes) == 0 {
		return nil, errors.New("flight: HQReport has no classified eigenmodes")
	}
	if !isFinite(trimTAS) || trimTAS < 5.0 {
		trimTAS = 50.0
	}

	specs := make([]DynamicModeSpec, 0, len(hq.Modes))
	for _, em := range hq.Modes {
		kind := DynamicModeKind(em.Name)
		isLat := kind == ModeDutchRoll || kind == ModeRollSubsidence || kind == ModeSpiral
		mat := lm.ALon
		if isLat {
			mat = lm.ALat
		}
		eig := complex(em.Real, em.Imag)
		vec := computeModeEigenvector4x4(mat, eig)
		specs = append(specs, DynamicModeSpec{
			Kind:      kind,
			Mode:      em,
			Vector:    vec,
			IsLateral: isLat,
			TrimTAS:   trimTAS,
		})
	}
	return &DynamicModeAnimator{
		specs:        specs,
		activeIdx:    0,
		playing:      true,
		exaggeration: 1.0,
		timeScale:    1.0,
		loopPeriodS:  6.0,
		applyDamping: true,
	}, nil
}

// Modes returns a copy of all available dynamic mode specs.
func (a *DynamicModeAnimator) Modes() []DynamicModeSpec {
	if a == nil {
		return nil
	}
	out := make([]DynamicModeSpec, len(a.specs))
	copy(out, a.specs)
	return out
}

// SetActiveMode selects a dynamic mode by kind and resets playback time to 0.
func (a *DynamicModeAnimator) SetActiveMode(kind DynamicModeKind) bool {
	if a == nil {
		return false
	}
	for i, s := range a.specs {
		if s.Kind == kind {
			a.activeIdx = i
			a.timeS = 0
			return true
		}
	}
	return false
}

// ActiveMode returns the currently selected DynamicModeKind.
func (a *DynamicModeAnimator) ActiveMode() DynamicModeKind {
	if a == nil || len(a.specs) == 0 {
		return ""
	}
	return a.specs[a.activeIdx].Kind
}

// SetPlaying starts or pauses animation playback.
func (a *DynamicModeAnimator) SetPlaying(playing bool) {
	if a != nil {
		a.playing = playing
	}
}

// Playing reports whether animation playback is active.
func (a *DynamicModeAnimator) Playing() bool {
	return a != nil && a.playing
}

// SetExaggeration sets the visual amplitude multiplier (clamped to [0.1, 5.0]).
func (a *DynamicModeAnimator) SetExaggeration(scale float64) {
	if a == nil || !isFinite(scale) {
		return
	}
	a.exaggeration = clampFlight(scale, 0.1, 5.0)
}

// SetTimeScale sets the playback speed multiplier (clamped to [0.1, 4.0]).
func (a *DynamicModeAnimator) SetTimeScale(scale float64) {
	if a == nil || !isFinite(scale) {
		return
	}
	a.timeScale = clampFlight(scale, 0.1, 4.0)
}

// SetApplyDamping toggles whether exponential damping exp(Re(lambda)*t) attenuates playback.
func (a *DynamicModeAnimator) SetApplyDamping(enabled bool) {
	if a != nil {
		a.applyDamping = enabled
	}
}

// Step advances playback time by dt seconds (when playing) and returns the current 3D frame.
func (a *DynamicModeAnimator) Step(dt float64) ModeAnimationFrame {
	if a == nil || len(a.specs) == 0 {
		return ModeAnimationFrame{Quat: math3d.IdentityQuat()}
	}
	if a.playing && isFinite(dt) && dt > 0 {
		a.timeS += dt * a.timeScale
		period := a.effectiveLoopPeriod(a.specs[a.activeIdx])
		if a.timeS >= period {
			a.timeS = math.Mod(a.timeS, period)
		}
	}
	return a.SampleAt(a.timeS)
}

// SampleAt evaluates the 3D eigenmode pose deterministically at playback time t [s].
func (a *DynamicModeAnimator) SampleAt(t float64) ModeAnimationFrame {
	if a == nil || len(a.specs) == 0 {
		return ModeAnimationFrame{Quat: math3d.IdentityQuat()}
	}
	if !isFinite(t) || t < 0 {
		t = 0
	}
	spec := a.specs[a.activeIdx]
	period := a.effectiveLoopPeriod(spec)
	tMod := math.Mod(t, period)

	// Visual frequency: use physical imaginary frequency when oscillatory, or a gentle visual
	// rate for aperiodic real modes (Roll Subsidence / Spiral) so motion is clearly readable.
	omega := spec.Mode.Imag
	if omega < 1e-3 {
		omega = 2.0 * math.Pi / period
	}

	env := 1.0
	if a.applyDamping {
		// Clamp damping exponent so unstable spiral modes don't explode off-screen
		// and heavily damped modes remain visible through the loop cycle.
		arg := clampFlight(spec.Mode.Real*tMod, -2.5, 1.2)
		env = math.Exp(arg)
	}
	scale := a.exaggeration * env

	var dPhi, dTheta, dPsi float64
	var dX, dY, dZ float64
	var dAlpha, dBeta float64

	if !spec.IsLateral {
		// Longitudinal state [u, w, q, theta]
		u := spec.Vector.Amplitudes[0] * math.Cos(omega*tMod+spec.Vector.PhasesRad[0])
		w := spec.Vector.Amplitudes[1] * math.Cos(omega*tMod+spec.Vector.PhasesRad[1])
		th := spec.Vector.Amplitudes[3] * math.Cos(omega*tMod+spec.Vector.PhasesRad[3])
		if spec.Kind == ModePhugoid {
			// Phugoid is dominated by speed/altitude exchange and moderate pitch oscillation.
			dTheta = clampFlight(th*0.32*scale, -0.45, 0.45)
			dX = clampFlight(u*0.85*scale, -2.5, 2.5)
			dZ = clampFlight(-math.Sin(omega*tMod+spec.Vector.PhasesRad[3])*1.10*scale, -2.5, 2.5)
			dAlpha = clampFlight((w/spec.TrimTAS)*0.25*scale, -0.25, 0.25)
		} else {
			// Short Period is dominated by rapid pitch/AoA oscillation with small heave.
			dTheta = clampFlight(th*0.35*scale, -0.50, 0.50)
			dZ = clampFlight(w*0.25*scale, -1.2, 1.2)
			dAlpha = clampFlight((w/spec.TrimTAS)*0.55*scale+dTheta*0.5, -0.35, 0.35)
		}
	} else {
		// Lateral state [v, p, r, phi]
		v := spec.Vector.Amplitudes[0] * math.Cos(omega*tMod+spec.Vector.PhasesRad[0])
		r := spec.Vector.Amplitudes[2] * math.Cos(omega*tMod+spec.Vector.PhasesRad[2])
		phi := spec.Vector.Amplitudes[3] * math.Cos(omega*tMod+spec.Vector.PhasesRad[3])

		switch spec.Kind {
		case ModeDutchRoll:
			dPhi = clampFlight(phi*0.42*scale, -0.65, 0.65)
			dPsi = clampFlight(r*0.35*scale, -0.50, 0.50)
			dY = clampFlight(v*0.50*scale, -2.0, 2.0)
			dBeta = clampFlight((v/spec.TrimTAS)*0.65*scale, -0.35, 0.35)
		case ModeRollSubsidence:
			// Exponentially decaying pure roll rate/bank angle.
			dPhi = clampFlight(0.45*scale, -0.75, 0.75)
		case ModeSpiral:
			// Slow diverging/converging bank + heading + lateral drift.
			ramp := math.Sin(0.5 * math.Pi * tMod / period)
			dPhi = clampFlight(0.42*ramp*scale, -0.75, 0.75)
			dPsi = clampFlight(0.32*ramp*scale, -0.65, 0.65)
			dY = clampFlight(0.75*ramp*scale, -2.5, 2.5)
		default:
			dPhi = clampFlight(phi*0.35*scale, -0.60, 0.60)
			dPsi = clampFlight(r*0.25*scale, -0.45, 0.45)
		}
	}

	q := sanitizeQuat(math3d.FromEulerZYX(dPhi, dTheta, dPsi))
	return ModeAnimationFrame{
		Kind:          spec.Kind,
		TimeS:         tMod,
		DeltaPosCAD:   math3d.Vec3{X: dX, Y: dY, Z: dZ},
		DeltaEulerRad: math3d.Vec3{X: dPhi, Y: dTheta, Z: dPsi},
		Quat:          q,
		AlphaDeltaRad: dAlpha,
		BetaDeltaRad:  dBeta,
		Envelope:      env,
	}
}

func (a *DynamicModeAnimator) effectiveLoopPeriod(spec DynamicModeSpec) float64 {
	if spec.Mode.PeriodS > 0.5 && spec.Mode.PeriodS < 20.0 {
		return math.Max(3.0, spec.Mode.PeriodS*2.0)
	}
	if a.loopPeriodS > 0.5 {
		return a.loopPeriodS
	}
	return 6.0
}

// computeModeEigenvector4x4 estimates the dominant nullspace eigenvector of (A - lambda*I)
// via shifted complex inverse iteration on the 4x4 subsystem matrix.
func computeModeEigenvector4x4(m *math3d.DenseMat, eig complex128) ModeEigenVector {
	var out ModeEigenVector
	if m == nil || m.Rows < 4 || m.Cols < 4 {
		out.Amplitudes = [4]float64{0.3, 0.3, 0.5, 1.0}
		return out
	}
	// Shifted matrix M = A - (eig + eps)*I for nonsingular inverse iteration.
	shift := eig + complex(1e-5, 1e-5)
	var a [4][4]complex128
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			a[i][j] = complex(m.At(i, j), 0)
			if i == j {
				a[i][j] -= shift
			}
		}
	}

	v := [4]complex128{0.5, 0.5, 0.5, 0.5}
	for iter := 0; iter < 6; iter++ {
		next, ok := solveComplex4x4(a, v)
		if !ok {
			break
		}
		var maxAbs float64
		for i := 0; i < 4; i++ {
			if mag := cmplx.Abs(next[i]); mag > maxAbs {
				maxAbs = mag
			}
		}
		if maxAbs < 1e-12 || !isFinite(maxAbs) {
			break
		}
		for i := 0; i < 4; i++ {
			v[i] = next[i] / complex(maxAbs, 0)
		}
	}

	// Normalize so max amplitude is 1.0 and phase is finite.
	maxAmp := 0.0
	for i := 0; i < 4; i++ {
		amp := cmplx.Abs(v[i])
		if isFinite(amp) && amp > maxAmp {
			maxAmp = amp
		}
	}
	if maxAmp < 1e-12 {
		out.Amplitudes = [4]float64{0.3, 0.3, 0.5, 1.0}
		return out
	}
	for i := 0; i < 4; i++ {
		amp := cmplx.Abs(v[i]) / maxAmp
		ph := cmplx.Phase(v[i])
		if !isFinite(amp) {
			amp = 0
		}
		if !isFinite(ph) {
			ph = 0
		}
		out.Amplitudes[i] = amp
		out.PhasesRad[i] = ph
	}
	return out
}

func solveComplex4x4(a [4][4]complex128, b [4]complex128) ([4]complex128, bool) {
	var x [4]complex128
	// Gaussian elimination with partial pivoting.
	for col := 0; col < 4; col++ {
		piv := col
		maxMag := cmplx.Abs(a[col][col])
		for row := col + 1; row < 4; row++ {
			if mag := cmplx.Abs(a[row][col]); mag > maxMag {
				maxMag = mag
				piv = row
			}
		}
		if maxMag < 1e-14 || !isFinite(maxMag) {
			return x, false
		}
		if piv != col {
			a[col], a[piv] = a[piv], a[col]
			b[col], b[piv] = b[piv], b[col]
		}
		invPiv := 1.0 / a[col][col]
		for row := col + 1; row < 4; row++ {
			f := a[row][col] * invPiv
			for k := col + 1; k < 4; k++ {
				a[row][k] -= f * a[col][k]
			}
			b[row] -= f * b[col]
		}
	}
	for i := 3; i >= 0; i-- {
		sum := b[i]
		for k := i + 1; k < 4; k++ {
			sum -= a[i][k] * x[k]
		}
		x[i] = sum / a[i][i]
		if !isFinite(real(x[i])) || !isFinite(imag(x[i])) {
			return x, false
		}
	}
	return x, true
}
