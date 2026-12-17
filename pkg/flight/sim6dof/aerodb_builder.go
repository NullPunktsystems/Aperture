package sim6dof

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// ParametricAeroSpec describes aerodynamic parameters used to build a consistent
// zero-allocation AeroDB when explicit solver overrides or simplified geometry are supplied.
type ParametricAeroSpec struct {
	Ref           aero.RefGeometry
	CL0           float64
	CLAlpha       float64
	CD0           float64
	OswaldE       float64
	Cm0           float64
	CmAlpha       float64
	CnBeta        float64
	ClBeta        float64
	AlphaStallRad float64
}

// BuildParametricAeroDB constructs a full 3D Mach-Alpha-Beta *db.AeroDB with rotary
// damping and standard aerospace control derivatives.
func BuildParametricAeroDB(spec ParametricAeroSpec) (*db.AeroDB, error) {
	ref := spec.Ref
	if !isFinite(ref.SRef) || ref.SRef <= 0.05 {
		ref.SRef = 16.2
	}
	if !isFinite(ref.BRef) || ref.BRef <= 0.1 {
		ref.BRef = 11.0
	}
	if !isFinite(ref.CRef) || ref.CRef <= 0.05 {
		ref.CRef = ref.SRef / ref.BRef
	}
	ref.MRCCAD = sanitizeVec3(ref.MRCCAD)

	ar := (ref.BRef * ref.BRef) / math.Max(ref.SRef, 0.05)
	if ar < 1.2 {
		ar = 3.5
	}
	clAlpha := spec.CLAlpha
	if !isFinite(clAlpha) || clAlpha <= 0.5 {
		clAlpha = (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar))
	}
	cl0 := spec.CL0
	if !isFinite(cl0) {
		cl0 = 0.08
	}
	cd0 := spec.CD0
	if !isFinite(cd0) || cd0 <= 1e-4 {
		cd0 = 0.022
	}
	oswaldE := spec.OswaldE
	if !isFinite(oswaldE) || oswaldE < 0.3 || oswaldE > 1.0 {
		oswaldE = 0.80
	}
	kInd := 1.0 / (math.Pi * ar * oswaldE)

	cmAlpha := spec.CmAlpha
	if !isFinite(cmAlpha) || cmAlpha >= -0.02 {
		cmAlpha = -0.55
	}
	cm0 := spec.Cm0
	if !isFinite(cm0) {
		cm0 = 0.02
	}
	cnBeta := spec.CnBeta
	if !isFinite(cnBeta) || cnBeta <= 0.01 {
		cnBeta = 0.14
	}
	clBeta := spec.ClBeta
	if !isFinite(clBeta) || math.Abs(clBeta) < 1e-4 {
		clBeta = -0.09
	}
	aStall := spec.AlphaStallRad
	if !isFinite(aStall) || aStall <= 0.08 {
		aStall = 16.0 * math.Pi / 180.0
	}

	machs := []float64{0.05, 0.35, 0.75, 1.10, 1.60}
	alphas := []float64{-0.45, -0.28, -aStall, -0.10, 0.0, 0.05, 0.10, aStall, 0.28, 0.45, 0.70}
	// Ensure alphas is strictly ascending even for custom aStall.
	alphas = uniqueSortedAlphas(alphas, aStall)
	betas := []float64{-0.35, -0.15, 0.0, 0.15, 0.35}

	nM, nA, nB := len(machs), len(alphas), len(betas)
	slab := make([]float64, nM*nA*nB*6)

	for iM, mach := range machs {
		wave := 0.0
		if mach > 0.82 {
			u := math.Min(1.0, (mach-0.82)/0.38)
			wave = 0.024 * u * u
		}
		clPosS := cl0 + clAlpha*aStall
		cdPosS := cd0 + wave + kInd*clPosS*clPosS
		clNegS := math.Abs(cl0 - clAlpha*aStall)
		cdNegS := cd0 + wave + kInd*clNegS*clNegS

		for iA, a := range alphas {
			cl := cl0 + clAlpha*a
			cd := cd0 + wave + kInd*cl*cl
			cm := cm0 + cmAlpha*a
			if a > aStall {
				cl, cd = PostStallKirchhoffViterna(a, aStall, math.Abs(clPosS), cdPosS, ar)
			} else if a < -aStall {
				cl, cd = PostStallKirchhoffViterna(a, aStall, clNegS, cdNegS, ar)
			}
			for iB, b := range betas {
				idx := ((iM*nA+iA)*nB + iB) * 6
				slab[idx+0] = cl
				slab[idx+1] = cd + 0.12*b*b
				slab[idx+2] = -0.60 * b
				slab[idx+3] = clBeta * b
				slab[idx+4] = cm
				slab[idx+5] = cnBeta * b
			}
		}
	}

	adb, err := db.NewAeroDB(ref, machs, alphas, betas, slab)
	if err != nil {
		return nil, err
	}
	adb.AlphaStallRad = aStall

	fill := func(v float64) []float64 {
		out := make([]float64, nM)
		for i := range out {
			out[i] = v
		}
		return out
	}
	adb.Rates = db.RateDerivTable{
		CLq:        fill(3.8),
		Cmq:        fill(-12.5),
		Clp:        fill(-0.48),
		Cnp:        fill(-0.035),
		Clr:        fill(0.08),
		Cnr:        fill(-0.22),
		CLAlphaDot: fill(1.4),
		CmAlphaDot: fill(-3.2),
	}
	// Standard aerospace sign convention matching pkg/model/model.go:
	// +SlotElevator = TE down (Cm_de < 0, CL_de > 0)
	// +SlotAileron  = right TE down / left TE up (Cl_da < 0)
	// +SlotRudder   = TE left (Cn_dr < 0, CY_dr > 0)
	adb.Controls.CLDelta[model.SlotElevator] = fill(0.38)
	adb.Controls.CmDelta[model.SlotElevator] = fill(-1.25)
	adb.Controls.CDDelta[model.SlotElevator] = fill(0.015)

	adb.Controls.ClDelta[model.SlotAileron] = fill(-0.34)
	adb.Controls.CnDelta[model.SlotAileron] = fill(0.012)
	adb.Controls.CDDelta[model.SlotAileron] = fill(0.010)

	adb.Controls.CYDelta[model.SlotRudder] = fill(0.20)
	adb.Controls.CnDelta[model.SlotRudder] = fill(-0.13)
	adb.Controls.ClDelta[model.SlotRudder] = fill(0.015)
	adb.Controls.CDDelta[model.SlotRudder] = fill(0.012)

	adb.Controls.CLDelta[model.SlotFlap] = fill(0.55)
	adb.Controls.CDDelta[model.SlotFlap] = fill(0.045)
	adb.Controls.CmDelta[model.SlotFlap] = fill(-0.08)

	adb.Controls.CDDelta[model.SlotSpeedbrake] = fill(0.090)
	adb.Controls.CDDelta[model.SlotGear] = fill(0.025)
	return adb, nil
}

// BuildGeometryAeroDB derives a 6-DOF *db.AeroDB directly from an AircraftModel's
// multi-surface VLM geometry (or Barrowman rocket geometry when IsRocketModel is true).
func BuildGeometryAeroDB(ctx context.Context, m *model.AircraftModel, altitudeM float64) (*db.AeroDB, error) {
	if m == nil {
		return nil, errors.New("sim6dof: nil AircraftModel")
	}
	if !isFinite(altitudeM) || altitudeM < 0 {
		altitudeM = 1000.0
	}
	if geombridge.IsRocketModel(m) {
		if rRes, ok := geombridge.EvaluateRocketBarrowman(m, 0.5, altitudeM); ok && rRes != nil {
			d := math.Max(rRes.CaliberD, 0.05)
			aRef := 0.25 * math.Pi * d * d
			smCal := rRes.StaticMarginWetCal
			if math.Abs(smCal) < 0.2 {
				smCal = 1.5
			}
			return BuildParametricAeroDB(ParametricAeroSpec{
				Ref: aero.RefGeometry{
					SRef:   aRef,
					BRef:   d,
					CRef:   d,
					MRCCAD: math3d.Vec3{X: rRes.XCGWet},
				},
				CL0:           0,
				CLAlpha:       rRes.CNAlphaTotal,
				CD0:           rRes.CDTotal,
				OswaldE:       0.75,
				Cm0:           0,
				CmAlpha:       -rRes.CNAlphaTotal * smCal,
				CnBeta:        rRes.CNAlphaTotal * smCal,
				ClBeta:        -0.02,
				AlphaStallRad: 22.0 * math.Pi / 180.0,
			})
		}
	}
	if len(m.Geometry.Wings) == 0 {
		return BuildParametricAeroDB(ParametricAeroSpec{
			Ref: aero.RefGeometry{
				SRef:   m.Ref.SRef,
				BRef:   m.Ref.BRef,
				CRef:   m.Ref.CRef,
				MRCCAD: m.Ref.MRCCAD,
			},
		})
	}
	machs := []float64{0.12, 0.45, 0.80, 1.20}
	alphas := []float64{
		-0.45, -0.30, -15.0 * math.Pi / 180.0, -0.12, -0.04,
		0.0, 0.04, 0.08, 0.14, 0.20, 15.0 * math.Pi / 180.0, 0.32, 0.48,
	}
	alphas = uniqueSortedAlphas(alphas, 15.0*math.Pi/180.0)
	betas := []float64{-0.25, 0.0, 0.25}
	adb, err := geombridge.BuildAircraftAeroDB(ctx, m, altitudeM, machs, alphas, betas)
	if err != nil {
		return nil, err
	}
	ensureControlFallbackDerivs(adb)
	return adb, nil
}

// ExtractRocketPadConfig derives Barrowman launch-rail & CP/CG parameters from an AircraftModel.
func ExtractRocketPadConfig(m *model.AircraftModel, railLengthM, elevationDeg, azimuthDeg float64) RocketPadConfig {
	cfg := RocketPadConfig{
		Enabled:      true,
		RailLengthM:  railLengthM,
		ElevationDeg: elevationDeg,
		AzimuthDeg:   azimuthDeg,
	}
	if m != nil {
		if rRes, ok := geombridge.EvaluateRocketBarrowman(m, 0.4, 0); ok && rRes != nil {
			cfg.CaliberDM = rRes.CaliberD
			cfg.XCPM = rRes.XCP
			cfg.CNAlpha = rRes.CNAlphaTotal
			cfg.CD0 = rRes.CDTotal
		}
	}
	return cfg.Sanitize()
}

// PostStallKirchhoffViterna computes C0-continuous post-stall lift dropoff and Viterna
// flat-plate high-alpha drag surge for |alpha| > alphaStall.
func PostStallKirchhoffViterna(alpha, alphaStall, clStallMag, cdStall, ar float64) (cl, cd float64) {
	if !isFinite(alpha) || !isFinite(alphaStall) {
		return 0, math.Max(cdStall, 0.02)
	}
	aS := clamp(alphaStall, 0.05, 0.45*math.Pi)
	clS := math.Max(0, clStallMag)
	cdS := math.Max(1e-4, cdStall)
	if !isFinite(ar) || ar < 1.0 {
		ar = 6.0
	}
	absA := math.Abs(alpha)
	signA := 1.0
	if alpha < 0 {
		signA = -1.0
	}
	if absA <= aS {
		return signA * clS, cdS
	}

	excess := absA - aS
	// Kirchhoff trailing-edge flow-separation lift decay near stall peak:
	fSep := math.Exp(-excess / 0.13)
	kirchFactor := 0.25 * (1.0 + math.Sqrt(fSep)) * (1.0 + math.Sqrt(fSep))
	clKirch := clS * kirchFactor * math.Max(0, math.Cos(excess))

	// Viterna high-alpha flat-plate asymptote (sin(2*alpha) lift, CD_max*sin^2(alpha) drag):
	clVit, cdVit := highspeed.ViternaPostStall(alpha, aS, clS, cdS, ar)
	cdMax := math.Min(2.05, 1.11+0.018*ar)
	sA := math.Sin(math.Min(absA, math.Pi))
	cdKirch := cdS + (cdMax-cdS)*sA*sA

	// Smoothly transition from Kirchhoff stall dropoff into deep flat-plate regime:
	u := clamp((excess-0.06)/0.38, 0.0, 1.0)
	w := u * u * (3.0 - 2.0*u)
	// Guarantee lift past stall does not exceed stall peak during initial break:
	clVitCapped := clamp(math.Abs(clVit), 0, 0.88*clS+0.12*cdMax*math.Abs(math.Sin(2.0*absA)))
	clMag := (1.0-w)*clKirch + w*clVitCapped
	if absA > 0.5*math.Pi {
		signA = -signA
	}
	cdOut := math.Max(cdS+0.65*math.Sin(math.Min(excess, 0.5*math.Pi))*math.Sin(math.Min(excess, 0.5*math.Pi)),
		(1.0-w)*cdKirch+w*math.Max(cdVit, cdKirch))
	return signA * clMag, math.Max(cdOut, cdS)
}

func uniqueSortedAlphas(in []float64, aStall float64) []float64 {
	pts := make([]float64, 0, len(in)+2)
	pts = append(pts, in...)
	pts = append(pts, -aStall, aStall)
	// Simple insertion sort for <= 20 breakpoints.
	for i := 1; i < len(pts); i++ {
		v := pts[i]
		j := i - 1
		for j >= 0 && pts[j] > v {
			pts[j+1] = pts[j]
			j--
		}
		pts[j+1] = v
	}
	out := make([]float64, 0, len(pts))
	for _, v := range pts {
		if len(out) == 0 || v-out[len(out)-1] > 1e-4 {
			out = append(out, v)
		}
	}
	return out
}

// ensureControlFallbackDerivs guarantees non-zero primary control authority even on
// blank-canvas wings without explicit ControlSurfaceSpec entries.
func ensureControlFallbackDerivs(adb *db.AeroDB) {
	if adb == nil || len(adb.MachAxis) == 0 {
		return
	}
	nM := len(adb.MachAxis)
	fill := func(v float64) []float64 {
		s := make([]float64, nM)
		for i := range s {
			s[i] = v
		}
		return s
	}
	hasNonZero := func(arr []float64) bool {
		for _, v := range arr {
			if math.Abs(v) > 1e-5 {
				return true
			}
		}
		return false
	}
	hasPitch := hasNonZero(adb.Controls.CmDelta[model.SlotElevator]) ||
		hasNonZero(adb.Controls.CmDelta[model.SlotLeftElevon]) ||
		hasNonZero(adb.Controls.CmDelta[model.SlotCanard])
	if !hasPitch {
		adb.Controls.CLDelta[model.SlotElevator] = fill(0.35)
		adb.Controls.CmDelta[model.SlotElevator] = fill(-1.15)
	}
	hasRoll := hasNonZero(adb.Controls.ClDelta[model.SlotAileron]) ||
		hasNonZero(adb.Controls.ClDelta[model.SlotLeftElevon])
	if !hasRoll {
		adb.Controls.ClDelta[model.SlotAileron] = fill(-0.30)
	}
	if !hasNonZero(adb.Controls.CnDelta[model.SlotRudder]) {
		adb.Controls.CYDelta[model.SlotRudder] = fill(0.18)
		adb.Controls.CnDelta[model.SlotRudder] = fill(-0.11)
	}
	if !hasNonZero(adb.Rates.Cmq) {
		adb.Rates.Cmq = fill(-10.0)
	}
	if !hasNonZero(adb.Rates.Clp) {
		adb.Rates.Clp = fill(-0.42)
	}
	if !hasNonZero(adb.Rates.Cnr) {
		adb.Rates.Cnr = fill(-0.18)
	}
}
