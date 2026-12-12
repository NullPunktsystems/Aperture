// Package structures implements FAR 23/25 & MIL-A-8861 V-n maneuver & gust
// load envelopes, spanwise aerodynamic + inertial V(y)/M(y)/T(y) load
// integration, multi-cell wingbox/fuselage/CLT-composite/fastener sizing
// (exporting StructuralSizingResult to pkg/blueprint), static torsional
// divergence q_D, control reversal q_R, and Theodorsen modal p-k flutter.
package structures

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// LoadStandard selects the regulatory V-n envelope standard.
type LoadStandard string

const (
	StdFAR23Normal     LoadStandard = "FAR23_NORMAL"
	StdFAR23Utility    LoadStandard = "FAR23_UTILITY"
	StdFAR23Acrobatic  LoadStandard = "FAR23_ACROBATIC"
	StdFAR25Transport  LoadStandard = "FAR25"
	StdMILA8861Fighter LoadStandard = "MIL-A-8861"
)

// VnInput specifies aircraft parameters for V-n envelope generation (SI).
type VnInput struct {
	Standard   LoadStandard `json:"standard"`
	MassKg     float64      `json:"mass_kg"`
	WingAreaM2 float64      `json:"wing_area_m2"`
	MAC        float64      `json:"mac_m"`
	AltGeomM   float64      `json:"alt_geom_m"`
	RhoKgM3    float64      `json:"rho_kg_m3"`
	CLAlpha    float64      `json:"cl_alpha_per_rad"`
	CLMaxPos   float64      `json:"cl_max_pos"`
	CLMaxNeg   float64      `json:"cl_max_neg"` // Magnitude > 0
	VCEAS      float64      `json:"vc_eas_m_s"`
	VDEAS      float64      `json:"vd_eas_m_s"`
	CustomNMax float64      `json:"custom_n_max,omitempty"`
	CustomNMin float64      `json:"custom_n_min,omitempty"`
}

// CriticalLoadCase identifies one bounding corner point on the V-n diagram.
type CriticalLoadCase struct {
	Name   string  `json:"name"` // e.g. "PHAA", "PLAA", "NHAA", "GustPosVC"
	VEAS   float64 `json:"v_eas_m_s"`
	Nz     float64 `json:"nz_limit"`
	NzUlt  float64 `json:"nz_ultimate"`
	Source string  `json:"source"` // "maneuver" or "gust"
}

// VnEnvelope holds the complete FAR/MIL maneuver + Pratt gust load envelope.
type VnEnvelope struct {
	Standard    LoadStandard        `json:"standard"`
	MassKg      float64             `json:"mass_kg"`
	AltGeomM    float64             `json:"alt_geom_m"`
	VS1, VA, VB float64             `json:"-"`
	VC, VD      float64             `json:"-"`
	NMax        float64             `json:"n_max"`
	NMin        float64             `json:"n_min"`
	UltimateFS  float64             `json:"ultimate_fs"`
	KgGust      float64             `json:"kg_gust"`
	ManeuverPos [][2]float64        `json:"maneuver_pos"`
	ManeuverNeg [][2]float64        `json:"maneuver_neg"`
	GustPos     [][2]float64        `json:"gust_pos"`
	GustNeg     [][2]float64        `json:"gust_neg"`
	Corners     []CriticalLoadCase  `json:"corners"`
	Provenance  model.RunProvenance `json:"provenance"`
}

func finiteOr(v, fallback float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fallback
	}
	return v
}

// GenerateVnEnvelope computes the FAR 23/25 or MIL-A-8861 V-n maneuver & Pratt gust envelope.
func GenerateVnEnvelope(in VnInput) VnEnvelope {
	const (
		g0   = 9.80665
		rho0 = 1.225
	)
	massKg := finiteOr(in.MassKg, 1500.0)
	if massKg <= 0 {
		massKg = 1.0
	}
	wingArea := finiteOr(in.WingAreaM2, 0.1)
	if wingArea < 0.1 {
		wingArea = 0.1
	}
	mac := finiteOr(in.MAC, 0.2)
	if mac < 0.2 {
		mac = 0.2
	}
	altGeom := finiteOr(in.AltGeomM, 0)

	wN := massKg * g0
	wLb := massKg * 2.20462262185
	ws := wN / wingArea
	rho := finiteOr(in.RhoKgM3, rho0)
	if rho <= 0 {
		rho = rho0
	}
	clMaxPos := math.Max(finiteOr(in.CLMaxPos, 0.8), 0.8)
	clMaxNeg := math.Max(math.Abs(finiteOr(in.CLMaxNeg, 0.5)), 0.5)
	clAlpha := math.Max(finiteOr(in.CLAlpha, 2.5), 2.5)

	var nMax, nMin float64
	switch in.Standard {
	case StdFAR23Normal:
		nMax = math.Max(2.5, math.Min(3.8, 2.1+24000.0/(wLb+10000.0)))
		nMin = -0.4 * nMax
	case StdFAR23Utility:
		nMax, nMin = 4.4, -1.76
	case StdFAR23Acrobatic:
		nMax, nMin = 6.0, -3.0
	case StdMILA8861Fighter:
		nMax, nMin = 9.0, -3.0
	default: // StdFAR25Transport
		nMax = math.Max(2.5, math.Min(3.8, 2.1+24000.0/(wLb+10000.0)))
		nMin = -1.0
	}
	if customPos := finiteOr(in.CustomNMax, 0); customPos > 0 {
		nMax = customPos
	}
	if customNeg := finiteOr(in.CustomNMin, 0); customNeg < 0 {
		nMin = customNeg
	}

	vs1 := math.Sqrt(2.0 * ws / (rho0 * clMaxPos))
	va := vs1 * math.Sqrt(nMax)
	vc := math.Max(finiteOr(in.VCEAS, 0), va*1.25)
	vd := math.Max(finiteOr(in.VDEAS, 0), vc*1.25)

	// Pratt discrete gust alleviation factor.
	muG := 2.0 * ws / (rho * mac * clAlpha * g0)
	kg := 0.88 * muG / (5.3 + muG)

	// FAR 25.341 altitude-scheduled U_de [m/s] (SL: 20.12@VB, 15.24@VC, 7.62@VD).
	altScale := 1.0
	if altGeom > 6096.0 {
		altScale = math.Max(0.5, 1.0-0.5*(altGeom-6096.0)/9144.0)
	}
	udeC := 15.24 * altScale
	udeD := 7.62 * altScale
	udeB := 20.12 * altScale

	dnGust := func(vEAS, ude float64) float64 {
		return kg * ude * vEAS * clAlpha * rho0 / (2.0 * ws)
	}
	vb := math.Max(vs1*math.Sqrt(1.0+dnGust(vc*0.8, udeB)), vs1*1.3)

	// Sample maneuver curves and close the right boundary at V_D.
	manPos := make([][2]float64, 0, 32)
	manNeg := make([][2]float64, 0, 32)
	for i := 0; i <= 20; i++ {
		v := vd * float64(i) / 20.0
		nStallPos := 0.5 * rho0 * v * v * clMaxPos / ws
		manPos = append(manPos, [2]float64{v, math.Min(nMax, nStallPos)})
		nStallNeg := -0.5 * rho0 * v * v * clMaxNeg / ws
		nLimNeg := nMin
		if v > vc && in.Standard != StdMILA8861Fighter {
			nLimNeg = nMin * (vd - v) / math.Max(vd-vc, 1.0)
		}
		manNeg = append(manNeg, [2]float64{v, math.Max(nLimNeg, nStallNeg)})
	}
	if len(manNeg) > 0 {
		manPos = append(manPos, [2]float64{vd, manNeg[len(manNeg)-1][1]})
	}

	gPosC := 1.0 + dnGust(vc, udeC)
	gNegC := 1.0 - dnGust(vc, udeC)
	gPosD := 1.0 + dnGust(vd, udeD)
	gNegD := 1.0 - dnGust(vd, udeD)

	const fs = 1.5
	corners := []CriticalLoadCase{
		{Name: "PHAA", VEAS: va, Nz: nMax, NzUlt: nMax * fs, Source: "maneuver"},
		{Name: "PLAA", VEAS: vd, Nz: nMax, NzUlt: nMax * fs, Source: "maneuver"},
		{Name: "NHAA", VEAS: vs1 * math.Sqrt(-nMin*clMaxPos/clMaxNeg), Nz: nMin, NzUlt: nMin * fs, Source: "maneuver"},
		{Name: "GustPosVC", VEAS: vc, Nz: gPosC, NzUlt: gPosC * fs, Source: "gust"},
		{Name: "GustNegVC", VEAS: vc, Nz: gNegC, NzUlt: gNegC * fs, Source: "gust"},
		{Name: "GustPosVD", VEAS: vd, Nz: gPosD, NzUlt: gPosD * fs, Source: "gust"},
	}

	return VnEnvelope{
		Standard:    in.Standard,
		MassKg:      massKg,
		AltGeomM:    altGeom,
		VS1:        vs1, VA: va, VB: vb, VC: vc, VD: vd,
		NMax:       nMax, NMin: nMin, UltimateFS: fs, KgGust: kg,
		ManeuverPos: manPos,
		ManeuverNeg: manNeg,
		GustPos:    [][2]float64{{0, 1}, {vb, 1 + dnGust(vb, udeB)}, {vc, gPosC}, {vd, gPosD}},
		GustNeg:    [][2]float64{{0, 1}, {vb, 1 - dnGust(vb, udeB)}, {vc, gNegC}, {vd, gNegD}},
		Corners:    corners,
	}
}

// SpanStationLoad holds aerodynamic + inertial distributed loads at one wing span station y.
type SpanStationLoad struct {
	Y           float64 // Spanwise coordinate [m], monotonic root -> tip
	Chord       float64 // Local chord [m]
	LiftPerM    float64 // Aerodynamic dL/dy [N/m]
	DragPerM    float64 // Aerodynamic dD/dy [N/m]
	MomC4PerM   float64 // Aerodynamic quarter-chord dM/dy [N*m/m]
	MassPerM    float64 // Structural + fuel distributed mass [kg/m]
	XeaFrac     float64 // Elastic axis chord fraction (default 0.38)
	XcgFrac     float64 // Section mass CG chord fraction (default 0.42)
	EI          float64 // Bending stiffness [N*m^2] (optional, for deflection)
	GJ          float64 // Torsional stiffness [N*m^2] (optional, for twist)
}

// PointLoad represents a discrete engine nacelle, pylon/store, or landing gear point load.
type PointLoad struct {
	Y        float64
	ForceZN  float64 // Positive upward [N]
	TorqueNm float64 // About elastic axis [N*m]
}

// SpanLoadDiag holds tip-to-root integrated Shear V(y), Bending M(y), Torsion T(y), and elastic deflection.
type SpanLoadDiag struct {
	SurfaceID   string    `json:"surface_id"`
	Y           []float64 `json:"y_m"`
	ShearN      []float64 `json:"shear_n"`
	BendNm      []float64 `json:"bend_nm"`
	TorsionNm   []float64 `json:"torsion_nm"`
	DeflectionM []float64 `json:"deflection_m"`
	TwistRad    []float64 `json:"twist_rad"`
}

// IntegrateSpanLoads performs tip-to-root trapezoidal integration of aerodynamic + inertial relief loads.
func IntegrateSpanLoads(surfaceID string, stations []SpanStationLoad, pts []PointLoad, nz, alphaRad, rollAccel float64) SpanLoadDiag {
	n := len(stations)
	diag := SpanLoadDiag{
		SurfaceID:   surfaceID,
		Y:           make([]float64, n),
		ShearN:      make([]float64, n),
		BendNm:      make([]float64, n),
		TorsionNm:   make([]float64, n),
		DeflectionM: make([]float64, n),
		TwistRad:    make([]float64, n),
	}
	if n == 0 {
		return diag
	}
	const g0 = 9.80665
	ca, sa := math.Cos(alphaRad), math.Sin(alphaRad)
	wz := make([]float64, n)
	tz := make([]float64, n)

	for i, s := range stations {
		diag.Y[i] = s.Y
		xea := s.XeaFrac
		if xea <= 0 {
			xea = 0.38
		}
		xcg := s.XcgFrac
		if xcg <= 0 {
			xcg = 0.42
		}
		// Net upward running load w_z(y) = aero normal - inertial relief.
		wz[i] = s.LiftPerM*ca + s.DragPerM*sa - (nz*g0+rollAccel*s.Y)*s.MassPerM
		// Running torsion about elastic axis (nose-up positive).
		tz[i] = s.MomC4PerM + s.LiftPerM*(xea-0.25)*s.Chord - nz*g0*s.MassPerM*(xea-xcg)*s.Chord
	}

	// Tip-to-root shear & torsion integration.
	for i := n - 2; i >= 0; i-- {
		dy := stations[i+1].Y - stations[i].Y
		diag.ShearN[i] = diag.ShearN[i+1] + 0.5*(wz[i]+wz[i+1])*dy
		diag.TorsionNm[i] = diag.TorsionNm[i+1] + 0.5*(tz[i]+tz[i+1])*dy
		for _, p := range pts {
			if p.Y > stations[i].Y && p.Y <= stations[i+1].Y {
				diag.ShearN[i] += p.ForceZN
				diag.TorsionNm[i] += p.TorqueNm
			}
		}
	}
	// Tip-to-root bending moment integration.
	for i := n - 2; i >= 0; i-- {
		dy := stations[i+1].Y - stations[i].Y
		diag.BendNm[i] = diag.BendNm[i+1] + 0.5*(diag.ShearN[i]+diag.ShearN[i+1])*dy
	}

	// Root-to-tip cantilevered elastic bending deflection w(y) and twist theta(y).
	slope := 0.0
	for i := 1; i < n; i++ {
		dy := stations[i].Y - stations[i-1].Y
		if stations[i].EI > 1.0 && stations[i-1].EI > 1.0 {
			k0 := diag.BendNm[i-1] / stations[i-1].EI
			k1 := diag.BendNm[i] / stations[i].EI
			slopeNext := slope + 0.5*(k0+k1)*dy
			diag.DeflectionM[i] = diag.DeflectionM[i-1] + 0.5*(slope+slopeNext)*dy
			slope = slopeNext
		}
		if stations[i].GJ > 1.0 && stations[i-1].GJ > 1.0 {
			dt0 := diag.TorsionNm[i-1] / stations[i-1].GJ
			dt1 := diag.TorsionNm[i] / stations[i].GJ
			diag.TwistRad[i] = diag.TwistRad[i-1] + 0.5*(dt0+dt1)*dy
		}
	}
	return diag
}
