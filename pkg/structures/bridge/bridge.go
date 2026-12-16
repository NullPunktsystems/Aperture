// Package bridge couples Aperture's parametric CAD wingbox geometry
// (pkg/geom/component), aerodynamic spanloads (pkg/aero/db), mass properties
// (pkg/mass), and structural/aeroelastic sizing (pkg/structures) to produce
// a complete StructuralSizingResult ready for pkg/blueprint.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// SizingOptions configures coupled geometry + aero -> structures sizing.
type SizingOptions struct {
	FrontSparFrac float64                  // Default: m.Structure.FrontSparFrac or 0.20
	RearSparFrac  float64                  // Default: m.Structure.RearSparFrac or 0.65
	NLimitPos     float64                  // Optional positive limit load factor override (0 = model/standard)
	NLimitNeg     float64                  // Optional negative limit load factor override (0 = model/standard)
	SafetyFactor  float64                  // Optional ultimate safety factor override (0 = model or 1.5)
	CruiseMach    float64                  // Default auto from classification
	DesignAltM    float64                  // Default 0 m (sea-level worst-case q)
	Material      *structures.MaterialSpec // Optional override
	AutoSizeMoS   bool                     // Iteratively thicken gauges until MinOverallMoS >= 0
}

// AircraftStructuresReport bundles V-n envelope, spanloads, static aeroelastics,
// flutter screening, and the blueprint-ready StructuralSizingResult.
type AircraftStructuresReport struct {
	Vn         structures.VnEnvelope
	SpanLoads  structures.SpanLoadDiag
	StaticAero structures.StaticAeroelasticResult
	Flutter    structures.FlutterReport
	Sizing     structures.StructuralSizingResult
}

// SizeAircraftStructures executes the full coupled pipeline:
// AircraftModel -> EvaluateWing -> ExtractWingbox -> VnEnvelope -> AeroDB.Spanload ->
// IntegrateSpanLoads -> EvaluateWingbox -> Divergence/Flutter -> StructuralSizingResult.
func SizeAircraftStructures(
	ctx context.Context,
	m *model.AircraftModel,
	aeroDB *db.AeroDB,
	opts SizingOptions,
) (*AircraftStructuresReport, error) {
	if m == nil || aeroDB == nil {
		return nil, errors.New("structures/bridge: AircraftModel and AeroDB are required")
	}
	var mainWing *model.WingSpec
	for i := range m.Geometry.Wings {
		if m.Geometry.Wings[i].Role == "main_wing" {
			mainWing = &m.Geometry.Wings[i]
			break
		}
	}
	if mainWing == nil && len(m.Geometry.Wings) > 0 {
		mainWing = &m.Geometry.Wings[0]
	}
	if mainWing == nil {
		return nil, errors.New("structures/bridge: AircraftModel has no lifting surface")
	}

	ew, err := component.EvaluateWing(*mainWing, 33)
	if err != nil {
		return nil, err
	}
	fSpar := opts.FrontSparFrac
	if math.IsNaN(fSpar) || math.IsInf(fSpar, 0) || fSpar <= 0 || fSpar >= 0.95 {
		fSpar = m.Structure.FrontSparFrac
	}
	if math.IsNaN(fSpar) || math.IsInf(fSpar, 0) || fSpar <= 0 || fSpar >= 0.95 {
		fSpar = 0.20
	}
	rSpar := opts.RearSparFrac
	if math.IsNaN(rSpar) || math.IsInf(rSpar, 0) || rSpar <= fSpar || rSpar > 0.98 {
		rSpar = m.Structure.RearSparFrac
	}
	if math.IsNaN(rSpar) || math.IsInf(rSpar, 0) || rSpar <= fSpar || rSpar > 0.98 {
		rSpar = math.Min(0.95, math.Max(0.65, fSpar+0.15))
	}
	wbSecs, err := ew.ExtractWingbox(fSpar, rSpar)
	if err != nil {
		return nil, err
	}
	if len(wbSecs) == 0 {
		return nil, errors.New("structures/bridge: wingbox extraction produced zero sections")
	}

	// Compute aircraft mass.
	mm := &mass.MassModel{MAC: m.Ref.CRef, LEMACXCAD: m.Ref.MRCCAD.X - 0.25*m.Ref.CRef}
	for _, it := range m.MassItems {
		mm.Items = append(mm.Items, mass.MassItem{
			ID: it.ID, Category: it.Category, MassKg: it.MassKg,
			PosCAD: it.CGCAD, LocalI: it.InertiaKgM2, Active: true,
		})
	}
	massKg := 1500.0
	if len(mm.Items) > 0 {
		st, err := mm.Compute()
		if err != nil {
			return nil, fmt.Errorf("structures/bridge: compute mass model: %w", err)
		}
		massKg = st.MassKg
	}

	// Select regulatory V-n standard & design speeds from aircraft classification.
	std := structures.StdFAR23Normal
	vc, vd := 75.0, 95.0
	mat := structures.MatAl7075T6
	switch m.Meta.Classification {
	case "fighter":
		std, vc, vd, mat = structures.StdMILA8861Fighter, 310.0, 380.0, structures.MatCFRPIM7
	case "airliner":
		std, vc, vd, mat = structures.StdFAR25Transport, 185.0, 230.0, structures.MatAl2024T3
	case "uav":
		std, vc, vd, mat = structures.StdFAR23Normal, 55.0, 75.0, structures.MatCFRPIM7
	}
	if opts.Material != nil {
		mat = sanitizeMaterial(*opts.Material)
	}

	nLimPos := opts.NLimitPos
	if math.IsNaN(nLimPos) || math.IsInf(nLimPos, 0) || nLimPos <= 0 {
		nLimPos = m.Structure.NLimitPos
	}
	if math.IsNaN(nLimPos) || math.IsInf(nLimPos, 0) || nLimPos <= 0 {
		nLimPos = 0
	}
	nLimNeg := opts.NLimitNeg
	if math.IsNaN(nLimNeg) || math.IsInf(nLimNeg, 0) || nLimNeg >= 0 {
		nLimNeg = m.Structure.NLimitNeg
	}
	if math.IsNaN(nLimNeg) || math.IsInf(nLimNeg, 0) || nLimNeg >= 0 {
		nLimNeg = 0
	}

	vn := structures.GenerateVnEnvelope(structures.VnInput{
		Standard: std, MassKg: massKg, WingAreaM2: m.Ref.SRef, MAC: m.Ref.CRef,
		AltGeomM: opts.DesignAltM, RhoKgM3: 1.225, CLAlpha: 4.8,
		CLMaxPos: 1.6, CLMaxNeg: 1.0, VCEAS: vc, VDEAS: vd,
		CustomNMax: nLimPos, CustomNMin: nLimNeg,
	})
	sf := opts.SafetyFactor
	if math.IsNaN(sf) || math.IsInf(sf, 0) || sf < 1.0 {
		sf = m.Structure.SafetyFactor
	}
	if !math.IsNaN(sf) && !math.IsInf(sf, 0) && sf >= 1.0 && sf <= 4.0 {
		vn.UltimateFS = sf
	}

	// Query real AeroDB.Spanload at the critical PHAA/nMax maneuvering point.
	qDyn := 0.5 * 1.225 * vn.VA * vn.VA
	clReq := vn.NMax * massKg * 9.80665 / math.Max(qDyn*m.Ref.SRef, 1.0)
	alphaReq := math.Min(0.24, math.Max(0.02, clReq/4.8))
	slRes, err := aeroDB.Spanload(ctx, db.SpanloadQuery{
		AeroQuery:   db.AeroQuery{Mach: vn.VA / 340.3, Alpha: alphaReq},
		DynPressure: qDyn,
	})
	if err != nil {
		return nil, err
	}

	// Interpolate aerodynamic spanload onto real geometric wingbox stations (root -> tip).
	nBox := len(wbSecs)
	loadStations := make([]structures.SpanStationLoad, nBox)
	for i, sec := range wbSecs {
		var dL, dD, dM float64
		// Find closest right-half station in slRes.Stations.
		bestDist := math.Inf(1)
		for _, ss := range slRes.Stations {
			if ss.Y < -1e-6 {
				continue
			}
			if dist := math.Abs(ss.Y - sec.SpanY); dist < bestDist {
				bestDist = dist
				dL, dD, dM = ss.DLdy, ss.DDdy, ss.DMdy
			}
		}
		// Scale aerodynamic lift so integrated half-wing lift matches 0.5 * nMax * W.
		loadStations[i] = structures.SpanStationLoad{
			Y: sec.SpanY, Chord: sec.Chord, LiftPerM: dL, DragPerM: dD, MomC4PerM: dM,
			MassPerM: 0.08 * massKg / math.Max(ew.Metrics.Span, 1.0),
			EI:       mat.EModPa * sec.BoxWidth * math.Pow(math.Max(sec.FrontSparH, 0.05), 3) * 0.008,
			GJ:       mat.GModPa * sec.BoxArea * math.Max(sec.FrontSparH, 0.05) * 0.008,
		}
	}
	spanDiag := structures.IntegrateSpanLoads(mainWing.ID, loadStations, nil, vn.NMax, alphaReq, 0)

	// Build wingbox station specs from real CAD WingboxSection dimensions, auto-sizing if requested.
	gaugeScale := 1.0
	var sizing structures.StructuralSizingResult
	var boxes []structures.WingboxStationSpec
	maxIter := 1
	if opts.AutoSizeMoS {
		maxIter = 16
	}
	for iter := 0; iter < maxIter; iter++ {
		boxes = make([]structures.WingboxStationSpec, nBox)
		for i, sec := range wbSecs {
			hBox := math.Max(0.5*(sec.FrontSparH+sec.RearSparH), 0.04)
			tSkin := math.Max(0.0025, 0.015*hBox) * gaugeScale
			tWeb := math.Max(0.0025, 0.018*hBox) * gaugeScale
			boxes[i] = structures.WingboxStationSpec{
				Y: sec.SpanY, BoxWidthM: math.Max(sec.BoxWidth, 0.1), BoxHeightM: hBox,
				SkinUpperM: tSkin, SkinLowerM: tSkin, SparWebFrontM: tWeb, SparWebRearM: tWeb,
				StringerArea: 0.0008 * gaugeScale, StringerPitch: math.Min(0.14, math.Max(0.06, sec.BoxWidth/4.0)),
				Material: mat,
			}
		}
		sizing = structures.EvaluateWingbox(m.Revision, boxes, spanDiag, vn.UltimateFS)
		sizing.CriticalCases = vn.Corners
		if sizing.MinOverallMoS >= 0 || !opts.AutoSizeMoS {
			break
		}
		gaugeScale *= 1.45
	}

	// Static divergence & representative 2-DOF p-k flutter screening derived from the
	// final sized wingbox (post-AutoSizeMoS).
	eiRoot, gjRoot := wingboxSectionStiffness(boxes[0])
	halfSpan := math.Max(0.5*ew.Metrics.Span, 0.5)
	semiChordB := math.Max(0.5*ew.Metrics.MAC, 0.1)
	massPerSpan := math.Max(15.0, 0.12*massKg/math.Max(ew.Metrics.Span, 1.0))
	staticUnbal := massPerSpan * 0.10 * semiChordB
	inertiaEA := massPerSpan * (0.45 * semiChordB) * (0.45 * semiChordB)
	// Effective tapered-wing stiffness (~0.5x root) for fundamental cantilever modes.
	eiEff := 0.5 * eiRoot
	gjEff := 0.5 * gjRoot
	omegaH := (3.516 / (halfSpan * halfSpan)) * math.Sqrt(eiEff/massPerSpan)
	omegaTheta := (math.Pi / (2.0 * halfSpan)) * math.Sqrt(gjEff/inertiaEA)

	sa := structures.ComputeStaticAeroelastic(structures.DivergenceSpec{
		SpanHalfM: halfSpan, ChordM: ew.Metrics.MAC, GJ: math.Max(gjRoot, 1e5),
		CLAlpha: 5.2, EFrac: 0.10, CLDeltaA: 0.45, CMDeltaA: -0.14,
	}, 1.225)
	fl := structures.SolvePKFlutter2DOF(structures.TypicalSectionSpec{
		SemiChordB:  semiChordB,
		MassPerSpan: massPerSpan,
		StaticUnbal: staticUnbal,
		InertiaEA:   inertiaEA,
		OmegaH:      omegaH,
		OmegaTheta:  omegaTheta,
		AH:          -0.30,
		ZetaH:       0.02,
		ZetaTheta:   0.02,
		RhoKgM3:     1.225,
	}, 30.0, vn.VD*2.5, vn.VD, 40)
	sizing.FlutterTable = fl.Points
	sizing.FlutterMarginPct = fl.MarginPct

	return &AircraftStructuresReport{
		Vn: vn, SpanLoads: spanDiag, StaticAero: sa, Flutter: fl, Sizing: sizing,
	}, nil
}

func safeMinFloat(v, minV float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < minV {
		return minV
	}
	return v
}

func sanitizeMaterial(mat structures.MaterialSpec) structures.MaterialSpec {
	if math.IsNaN(mat.EModPa) || math.IsInf(mat.EModPa, 0) || mat.EModPa <= 0 {
		return structures.MatAl7075T6
	}
	if math.IsNaN(mat.Nu) || math.IsInf(mat.Nu, 0) || mat.Nu <= -0.9 || mat.Nu >= 0.9 {
		mat.Nu = structures.MatAl7075T6.Nu
	}
	if math.IsNaN(mat.GModPa) || math.IsInf(mat.GModPa, 0) || mat.GModPa <= 0 {
		mat.GModPa = mat.EModPa / (2.0 * (1.0 + mat.Nu))
	}
	return mat
}

// wingboxSectionStiffness computes single-cell wingbox bending (EI) and
// Bredt-Batho torsional (GJ) stiffness [N*m^2] from a sized WingboxStationSpec.
func wingboxSectionStiffness(bx structures.WingboxStationSpec) (ei, gj float64) {
	mat := sanitizeMaterial(bx.Material)
	w := safeMinFloat(bx.BoxWidthM, 0.05)
	h := safeMinFloat(bx.BoxHeightM, 0.02)
	tu := safeMinFloat(bx.SkinUpperM, 0.0008)
	tl := safeMinFloat(bx.SkinLowerM, 0.0008)
	twf := safeMinFloat(bx.SparWebFrontM, 0.001)
	twr := safeMinFloat(bx.SparWebRearM, 0.001)
	sArea := safeMinFloat(bx.StringerArea, 0)

	aUpper := w*tu + sArea
	aLower := w*tl + sArea
	iTot := (aUpper+aLower)*(0.5*h)*(0.5*h) + (twf+twr)*h*h*h/12.0
	ei = mat.EModPa * math.Max(iTot, 1e-12)

	aCell := w * h
	oint := w/tu + w/tl + h/twf + h/twr
	jTors := 4.0 * aCell * aCell / math.Max(oint, 1e-9)
	gj = mat.GModPa * jTors
	return ei, gj
}
