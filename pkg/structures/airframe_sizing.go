package structures

import (
	"errors"
	"math"
)

// EmpennageSizingInput defines geometry and limit aerodynamic loads for preliminary
// horizontal or vertical tailplane bending-torsion sizing.
type EmpennageSizingInput struct {
	SurfaceName  string       `json:"surface_name"` // "horizontal_tail" or "vertical_tail"
	SemiSpanM    float64      `json:"semi_span_m"`  // Exposed semi-span (or fin height) [m]
	RootChordM   float64      `json:"root_chord_m"`
	ThicknessRat float64      `json:"thickness_ratio"` // t/c (default 0.10)
	LimitLoadN   float64      `json:"limit_load_n"`    // Limit aerodynamic normal/side load [N]
	TorsionArmM  float64      `json:"torsion_arm_m"`   // CP offset from elastic axis [m]
	SkinGaugeM   float64      `json:"skin_gauge_m"`
	SparWebM     float64      `json:"spar_web_m"`
	SparCapArea  float64      `json:"spar_cap_area_m2"`
	SafetyFactor float64      `json:"safety_factor"` // Default 1.5
	Material     MaterialSpec `json:"material"`
}

// EmpennageSizingResult holds root bending, shear, torsion, buckling MoS, and mass.
type EmpennageSizingResult struct {
	SurfaceName    string  `json:"surface_name"`
	RootBendUltNm  float64 `json:"root_bend_ult_nm"`
	RootShearUltN  float64 `json:"root_shear_ult_n"`
	RootTorsUltNm  float64 `json:"root_tors_ult_nm"`
	MoSBend        float64 `json:"mos_bend"`
	MoSShear       float64 `json:"mos_shear"`
	MoSShearBuckle float64 `json:"mos_shear_buckle"`
	MinMoS         float64 `json:"min_mos"`
	EstMassKg      float64 `json:"est_mass_kg"`
}

// SizeEmpennage performs preliminary single-cell bending-torsion sizing for a
// horizontal or vertical tailplane under ultimate maneuvering/gust loads.
func SizeEmpennage(in EmpennageSizingInput) (EmpennageSizingResult, error) {
	if !isFiniteStruct(in.SemiSpanM) || in.SemiSpanM <= 0 || !isFiniteStruct(in.RootChordM) || in.RootChordM <= 0 {
		return EmpennageSizingResult{}, errors.New("structures: empennage requires positive SemiSpanM and RootChordM")
	}
	fs := sanitizeSF(in.SafetyFactor)
	mat := sanitizeMaterial(in.Material)
	tc := in.ThicknessRat
	if !isFiniteStruct(tc) || tc <= 0.03 || tc > 0.30 {
		tc = 0.10
	}
	hBox := math.Max(0.004, in.RootChordM*tc*0.85)
	wBox := math.Max(0.005, in.RootChordM*0.45)
	tSkin := math.Max(0.00015, finiteOr(in.SkinGaugeM, 0.0012))
	tWeb := math.Max(0.0002, finiteOr(in.SparWebM, 0.0015))
	aCap := math.Max(0, finiteOr(in.SparCapArea, 0.5*wBox*tSkin))

	vUlt := math.Abs(finiteOr(in.LimitLoadN, 0)) * fs
	// Trapezoidal/elliptic spanwise CP at ~0.44 * semi-span.
	mUlt := vUlt * 0.44 * in.SemiSpanM
	arm := finiteOr(in.TorsionArmM, 0.12*in.RootChordM)
	tUlt := vUlt * math.Abs(arm)

	iBox := 2.0*(wBox*tSkin+aCap)*(0.5*hBox)*(0.5*hBox) + 2.0*tWeb*hBox*hBox*hBox/12.0
	sigBend := mUlt * (0.5 * hBox) / math.Max(iBox, 1e-14)
	mosBend := mat.SigmaUlt/math.Max(sigBend, 1.0) - 1.0

	aCell := wBox * hBox
	qTot := vUlt/(2.0*hBox) + tUlt/(2.0*aCell)
	tauWeb := qTot / tWeb
	mosShearUlt := mat.TauUlt/math.Max(tauWeb, 1.0) - 1.0
	plateFactor := math.Pi * math.Pi * mat.EModPa / (12.0 * (1.0 - mat.Nu*mat.Nu))
	tauCr := math.Min(mat.TauUlt, 5.34*plateFactor*(tWeb/hBox)*(tWeb/hBox))
	mosBuckle := tauCr/math.Max(tauWeb, 1.0) - 1.0
	mosShear := math.Min(mosShearUlt, mosBuckle)

	// Tapered box mass estimate (~0.68 average cross-section factor).
	areaRoot := 2.0*(wBox*tSkin+aCap) + 2.0*hBox*tWeb
	estMass := 0.68 * areaRoot * in.SemiSpanM * mat.RhoKgM3

	return EmpennageSizingResult{
		SurfaceName:    in.SurfaceName,
		RootBendUltNm:  mUlt,
		RootShearUltN:  vUlt,
		RootTorsUltNm:  tUlt,
		MoSBend:        mosBend,
		MoSShear:       mosShear,
		MoSShearBuckle: mosBuckle,
		MinMoS:         math.Min(mosBend, mosShear),
		EstMassKg:      estMass,
	}, nil
}

// FuselageSizingInput configures preliminary semi-monocoque fuselage shell sizing
// under combined vertical/lateral tail bending, shear, torsion, and cabin pressure.
type FuselageSizingInput struct {
	RadiusM        float64      `json:"radius_m"`
	LengthM        float64      `json:"length_m"`
	SkinGaugeM     float64      `json:"skin_gauge_m"`
	LongeronAreaM2 float64      `json:"longeron_area_m2"` // Total longeron area around circumference
	FrameSpacingM  float64      `json:"frame_spacing_m"`
	LimitBendNm    float64      `json:"limit_bend_nm"`
	LimitShearN    float64      `json:"limit_shear_n"`
	LimitTorsionNm float64      `json:"limit_torsion_nm"`
	CabinDeltaPPa  float64      `json:"cabin_delta_p_pa"` // Optional pressurization differential [Pa]
	SafetyFactor   float64      `json:"safety_factor"`    // Default 1.5
	Material       MaterialSpec `json:"material"`
}

// FuselageSizingResult holds bending, shear-torsion, pressurization hoop MoS, and shell mass.
type FuselageSizingResult struct {
	SigmaBendPa   float64 `json:"sigma_bend_pa"`
	TauShearPa    float64 `json:"tau_shear_pa"`
	SigmaHoopPa   float64 `json:"sigma_hoop_pa"`
	MoSBend       float64 `json:"mos_bend"`
	MoSShear      float64 `json:"mos_shear"`
	MoSHoop       float64 `json:"mos_hoop"`
	MinMoS        float64 `json:"min_mos"`
	ShellMassKg   float64 `json:"shell_mass_kg"`
}

// SizeFuselage performs thin-walled cylindrical semi-monocoque fuselage sizing.
func SizeFuselage(in FuselageSizingInput) (FuselageSizingResult, error) {
	if !isFiniteStruct(in.RadiusM) || in.RadiusM <= 0 || !isFiniteStruct(in.LengthM) || in.LengthM <= 0 {
		return FuselageSizingResult{}, errors.New("structures: fuselage requires positive RadiusM and LengthM")
	}
	fs := sanitizeSF(in.SafetyFactor)
	mat := sanitizeMaterial(in.Material)
	r := in.RadiusM
	t := math.Max(0.0002, finiteOr(in.SkinGaugeM, 0.0012))
	aLong := math.Max(0, finiteOr(in.LongeronAreaM2, 0))

	mUlt := math.Abs(finiteOr(in.LimitBendNm, 0)) * fs
	vUlt := math.Abs(finiteOr(in.LimitShearN, 0)) * fs
	tUlt := math.Abs(finiteOr(in.LimitTorsionNm, 0)) * fs
	// Cabin pressure uses 2.0 burst factor (CS-25.365 / FAR 25.365).
	pBurst := math.Max(0, finiteOr(in.CabinDeltaPPa, 0)) * 2.0

	// Thin-walled circular shell + smeared longerons: I = pi*R^3*t + 0.5*A_long*R^2.
	iShell := math.Pi*r*r*r*t + 0.5*aLong*r*r
	sigBend := mUlt * r / math.Max(iShell, 1e-14)
	// Classical cylindrical shell local compression buckling (NASA SP-8007 knockdown ~0.3).
	sigCrShell := math.Min(mat.SigmaYield, 0.30*mat.EModPa*(t/r))
	mosBend := math.Min(mat.SigmaUlt/math.Max(sigBend, 1.0)-1.0, sigCrShell/math.Max(sigBend, 1.0)-1.0)

	// Transverse shear max q = V / (pi*R) + Bredt-Batho torsion q = T / (2*pi*R^2).
	tauShear := (vUlt/(math.Pi*r) + tUlt/(2.0*math.Pi*r*r)) / t
	mosShear := mat.TauUlt/math.Max(tauShear, 1.0) - 1.0

	sigHoop := pBurst * r / t
	mosHoop := mat.SigmaUlt/math.Max(sigHoop, 1.0) - 1.0

	minMoS := math.Min(mosBend, mosShear)
	if pBurst > 0 && mosHoop < minMoS {
		minMoS = mosHoop
	}
	areaSec := 2.0*math.Pi*r*t + aLong
	shellMass := areaSec * in.LengthM * mat.RhoKgM3

	return FuselageSizingResult{
		SigmaBendPa: sigBend,
		TauShearPa:  tauShear,
		SigmaHoopPa: sigHoop,
		MoSBend:     mosBend,
		MoSShear:    mosShear,
		MoSHoop:     mosHoop,
		MinMoS:      minMoS,
		ShellMassKg: shellMass,
	}, nil
}

// TailboomSizingInput defines a tubular UAV or twin-boom tailboom under combined
// empennage bending, transverse shear, and fin torsion.
type TailboomSizingInput struct {
	OuterDiamM     float64      `json:"outer_diam_m"`
	WallThickM     float64      `json:"wall_thick_m"`
	LengthM        float64      `json:"length_m"`
	LimitBendNm    float64      `json:"limit_bend_nm"`
	LimitShearN    float64      `json:"limit_shear_n"`
	LimitTorsionNm float64      `json:"limit_torsion_nm"`
	SafetyFactor   float64      `json:"safety_factor"` // Default 1.5
	Material       MaterialSpec `json:"material"`
}

// TailboomSizingResult holds von Mises, shell buckling, torsional buckling MoS, and mass.
type TailboomSizingResult struct {
	SigmaBendPa    float64 `json:"sigma_bend_pa"`
	TauTorsionPa   float64 `json:"tau_torsion_pa"`
	SigmaVonMises  float64 `json:"sigma_von_mises_pa"`
	MoSVonMises    float64 `json:"mos_von_mises"`
	MoSBuckle      float64 `json:"mos_buckle"`
	MoSTorsBuckle  float64 `json:"mos_tors_buckle"`
	MinMoS         float64 `json:"min_mos"`
	TipDeflectionM float64 `json:"tip_deflection_m"`
	TipTwistRad    float64 `json:"tip_twist_rad"`
	BoomMassKg     float64 `json:"boom_mass_kg"`
}

// SizeTailboom analyzes a circular thin-walled tailboom for combined bending-torsion,
// local Brazier/shell compression buckling, torsional buckling, and elastic stiffness.
func SizeTailboom(in TailboomSizingInput) (TailboomSizingResult, error) {
	if !isFiniteStruct(in.OuterDiamM) || in.OuterDiamM <= 0 || !isFiniteStruct(in.WallThickM) || in.WallThickM <= 0 || !isFiniteStruct(in.LengthM) || in.LengthM <= 0 {
		return TailboomSizingResult{}, errors.New("structures: tailboom requires positive OuterDiamM, WallThickM, and LengthM")
	}
	fs := sanitizeSF(in.SafetyFactor)
	mat := sanitizeMaterial(in.Material)
	rOut := 0.5 * in.OuterDiamM
	t := math.Min(in.WallThickM, 0.45*rOut)
	rIn := rOut - t
	rMean := rOut - 0.5*t

	iTube := 0.25 * math.Pi * (math.Pow(rOut, 4) - math.Pow(rIn, 4))
	jTube := 2.0 * iTube
	area := math.Pi * (rOut*rOut - rIn*rIn)

	mUlt := math.Abs(finiteOr(in.LimitBendNm, 0)) * fs
	vUlt := math.Abs(finiteOr(in.LimitShearN, 0)) * fs
	tUlt := math.Abs(finiteOr(in.LimitTorsionNm, 0)) * fs

	sigBend := mUlt * rOut / math.Max(iTube, 1e-16)
	tauTors := tUlt*rOut/math.Max(jTube, 1e-16) + 2.0*vUlt/math.Max(area, 1e-12)
	sigVM := math.Sqrt(sigBend*sigBend + 3.0*tauTors*tauTors)
	mosVM := mat.SigmaUlt/math.Max(sigVM, 1.0) - 1.0

	// Local shell bending buckling (NASA SP-8007) and Donnell torsional cylinder buckling.
	sigCr := math.Min(mat.SigmaYield, 0.30*mat.EModPa*(t/rMean))
	mosBuckle := sigCr/math.Max(sigBend, 1.0) - 1.0

	nu2 := math.Max(0.1, 1.0-mat.Nu*mat.Nu)
	tauCrTors := math.Min(mat.TauUlt, 0.747*mat.EModPa/math.Pow(nu2, 0.625)*math.Pow(t/rMean, 1.25)*math.Sqrt(rMean/in.LengthM))
	mosTorsBuckle := tauCrTors/math.Max(tauTors, 1.0) - 1.0

	gMod := mat.GModPa
	if !isFiniteStruct(gMod) || gMod <= 0 {
		gMod = mat.EModPa / (2.0 * (1.0 + mat.Nu))
	}
	// Limit-load cantilever tip deflection & twist.
	mLim := math.Abs(finiteOr(in.LimitBendNm, 0))
	tLim := math.Abs(finiteOr(in.LimitTorsionNm, 0))
	tipDefl := (mLim * in.LengthM * in.LengthM) / math.Max(2.0*mat.EModPa*iTube, 1e-9)
	tipTwist := (tLim * in.LengthM) / math.Max(gMod*jTube, 1e-9)

	minMoS := math.Min(mosVM, math.Min(mosBuckle, mosTorsBuckle))
	return TailboomSizingResult{
		SigmaBendPa:    sigBend,
		TauTorsionPa:   tauTors,
		SigmaVonMises:  sigVM,
		MoSVonMises:    mosVM,
		MoSBuckle:      mosBuckle,
		MoSTorsBuckle:  mosTorsBuckle,
		MinMoS:         minMoS,
		TipDeflectionM: tipDefl,
		TipTwistRad:    tipTwist,
		BoomMassKg:     area * in.LengthM * mat.RhoKgM3,
	}, nil
}

func sanitizeSF(fs float64) float64 {
	if !isFiniteStruct(fs) || fs <= 0 {
		return 1.5
	}
	return fs
}

func sanitizeMaterial(mat MaterialSpec) MaterialSpec {
	if !isFiniteStruct(mat.EModPa) || mat.EModPa <= 0 {
		return MatAl7075T6
	}
	if !isFiniteStruct(mat.RhoKgM3) || mat.RhoKgM3 <= 0 {
		mat.RhoKgM3 = MatAl7075T6.RhoKgM3
	}
	if !isFiniteStruct(mat.Nu) || mat.Nu <= -0.9 || mat.Nu >= 0.9 {
		mat.Nu = MatAl7075T6.Nu
	}
	if !isFiniteStruct(mat.SigmaYield) || mat.SigmaYield <= 0 {
		mat.SigmaYield = MatAl7075T6.SigmaYield
	}
	if !isFiniteStruct(mat.SigmaUlt) || mat.SigmaUlt <= 0 {
		mat.SigmaUlt = MatAl7075T6.SigmaUlt
	}
	if !isFiniteStruct(mat.TauUlt) || mat.TauUlt <= 0 {
		mat.TauUlt = MatAl7075T6.TauUlt
	}
	return mat
}

func isFiniteStruct(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
