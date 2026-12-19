// Package bridge couples Aperture's parametric CAD wingbox geometry
// (pkg/geom/component), aerodynamic spanloads (pkg/aero/db), unified mass
// rollup (pkg/mass), CLT composites (pkg/structures/composites), 3D aeroelastic
// workbench (pkg/structures/aeroelastic), and structural sizing (pkg/structures)
// to produce a complete StructuralSizingResult ready for pkg/blueprint.
package bridge

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Aperture/pkg/structures/aeroelastic"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
)

// SizingOptions configures coupled geometry + aero -> structures sizing.
type SizingOptions struct {
	FrontSparFrac     float64                  // Default: m.Structure.FrontSparFrac or 0.20
	RearSparFrac      float64                  // Default: m.Structure.RearSparFrac or 0.65
	NLimitPos         float64                  // Optional positive limit load factor override (0 = model/standard)
	NLimitNeg         float64                  // Optional negative limit load factor override (0 = model/standard)
	SafetyFactor      float64                  // Optional ultimate safety factor override (0 = model or 1.5)
	CruiseMach        float64                  // Default auto from classification
	DesignAltM        float64                  // Default 0 m (sea-level worst-case q)
	Material          *structures.MaterialSpec // Optional override
	HardwareLayout    *hardware.HardwareLayout // Optional hardware layout for unified mass rollup
	CompositeLaminate *composites.Laminate     // Optional CLT composite layup for skin stiffness & FPF
	AutoSizeMoS       bool                     // Iteratively thicken gauges until MinOverallMoS >= 0
}

// CaseSpanLoad records one evaluated V-n load case (positive/negative maneuver or gust).
type CaseSpanLoad struct {
	Case          structures.CriticalLoadCase
	SpanLoads     structures.SpanLoadDiag
	MinOverallMoS float64
}

// AircraftStructuresReport bundles V-n envelope, multi-case spanloads, CLT
// composite analysis, static aeroelastics, coupled 3D flutter screening, and
// the blueprint-ready StructuralSizingResult.
type AircraftStructuresReport struct {
	Vn             structures.VnEnvelope
	SpanLoads      structures.SpanLoadDiag
	EvaluatedCases []CaseSpanLoad
	GoverningCase  string
	CLTProperties  *composites.CLTProperties
	CLTStrength    *composites.StrengthAnalysis
	StaticAero     structures.StaticAeroelasticResult
	Flutter        structures.FlutterReport
	CoupledFlutter *aeroelastic.CoupledFlutterResult
	Sizing         structures.StructuralSizingResult
}

// SizeAircraftStructures executes the full coupled pipeline:
// AircraftModel -> BuildUnifiedMassRollup -> EvaluateWing -> ExtractWingbox ->
// VnEnvelope -> Multi-case AeroDB.Spanload (+maneuver/-maneuver/gust) ->
// IntegrateSpanLoads (with point-mass relief) -> EvaluateWingbox (+ CLT) ->
// Aeroelastic Workbench Divergence/Flutter -> StructuralSizingResult.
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

	// Unified additive mass rollup (zero hardcoded 1500 kg fallback).
	// Auto-estimate OML shell mass only when discrete MassItems are absent so
	// models with explicit structural MassItems (e.g. C172) are never double-counted.
	rollup := mass.BuildUnifiedMassRollup(m, opts.HardwareLayout, mass.RollupOptions{
		FuelFraction: -1,
		OML:          mass.OMLMassOptions{IncludeDefaultAutoShell: len(m.MassItems) == 0},
	})
	massKg := rollup.Inertia.MassKg
	if !rollup.HasMass || math.IsNaN(massKg) || math.IsInf(massKg, 0) || massKg <= 0 {
		return nil, errors.New("structures/bridge: unified mass rollup produced zero mass")
	}

	sRef := m.Ref.SRef
	if math.IsNaN(sRef) || math.IsInf(sRef, 0) || sRef <= 0 {
		sRef = math.Max(ew.Metrics.PlanformArea, 0.05)
	}
	mac := m.Ref.CRef
	if math.IsNaN(mac) || math.IsInf(mac, 0) || mac <= 0 {
		mac = math.Max(ew.Metrics.MAC, 0.05)
	}
	span := math.Max(ew.Metrics.Span, 0.2)
	halfSpan := 0.5 * span

	// Select regulatory V-n standard, scale-aware design speeds, and material.
	std := structures.StdFAR23Normal
	vc, vd := 75.0, 95.0
	mat := structures.MatAl7075T6
	switch m.Meta.Classification {
	case "fighter":
		std, vc, vd, mat = structures.StdMILA8861Fighter, 310.0, 380.0, structures.MatCFRPIM7
	case "airliner":
		std, vc, vd, mat = structures.StdFAR25Transport, 185.0, 230.0, structures.MatAl2024T3
	case "uav":
		std, mat = structures.StdFAR23Normal, structures.MatCFRPIM7
		vs1Est := math.Sqrt(2.0 * massKg * 9.80665 / math.Max(1.225*sRef*1.4, 1e-3))
		vc = math.Max(16.0, math.Min(65.0, 2.2*vs1Est))
		vd = math.Max(vc*1.30, 24.0)
	}
	if opts.Material != nil {
		mat = sanitizeMaterial(*opts.Material)
	}

	// Optional CLT composite coupling: compute laminate [A B; B D] engineering moduli.
	var activeLam *composites.Laminate
	var cltProps *composites.CLTProperties
	if opts.CompositeLaminate != nil {
		lamCopy := *opts.CompositeLaminate
		activeLam = &lamCopy
	} else if mat.IsComposite {
		plies := []composites.PlyLayer{
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 0},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 45},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: -45},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 90},
		}
		if massKg < 50.0 {
			// Light UAV thin 4-ply symmetric laminate ([0/45]s ~ 0.5 mm).
			plies = []composites.PlyLayer{
				{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 0},
				{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 45},
			}
		}
		defaultLam := composites.Laminate{
			ID:        "wingbox_skin_qi",
			Name:      "Quasi-Isotropic CFRP Skin",
			Symmetric: true,
			Plies:     plies,
		}
		activeLam = &defaultLam
	}
	if activeLam != nil {
		if props, cltErr := composites.EvaluateCLT(*activeLam); cltErr == nil {
			cltProps = &props
			if props.ExGPa > 0 {
				mat.EModPa = props.ExGPa * 1e9
			}
			if props.GxyGPa > 0 {
				mat.GModPa = props.GxyGPa * 1e9
			}
			if props.NuXY > -0.8 && props.NuXY < 0.8 {
				mat.Nu = props.NuXY
			}
			mat.IsComposite = true
		}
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
		Standard: std, MassKg: massKg, WingAreaM2: sRef, MAC: mac,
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

	// Extract outboard wing point masses for per-case inertial relief (ForceZN = -Nz * m * g).
	type wingPointMass struct {
		y      float64
		massKg float64
	}
	var wingMasses []wingPointMass
	if rollup.MassModel != nil {
		for _, it := range rollup.MassModel.Items {
			if !it.Active || it.MassKg <= 0 {
				continue
			}
			absY := math.Abs(it.PosCAD.Y)
			if absY > 0.05*halfSpan && absY <= halfSpan*1.05 && it.PosCAD.Y >= 0 {
				wingMasses = append(wingMasses, wingPointMass{y: absY, massKg: it.MassKg})
			}
		}
	}

	// Build multi-case V-n load list: positive maneuver, negative maneuver, and gust cases.
	loadCases := selectMultiCases(vn)
	nBox := len(wbSecs)
	caseDiags := make([]structures.SpanLoadDiag, len(loadCases))
	for ci, lc := range loadCases {
		qDyn := 0.5 * 1.225 * lc.VEAS * lc.VEAS
		if qDyn < 1.0 {
			qDyn = 1.0
		}
		clReq := lc.Nz * massKg * 9.80665 / math.Max(qDyn*sRef, 1e-3)
		alphaReq := math.Max(-0.22, math.Min(0.24, clReq/4.8))
		slRes, slErr := aeroDB.Spanload(ctx, db.SpanloadQuery{
			AeroQuery:   db.AeroQuery{Mach: lc.VEAS / 340.3, Alpha: alphaReq},
			DynPressure: qDyn,
		})
		if slErr != nil {
			return nil, fmt.Errorf("structures/bridge: spanload %s: %w", lc.Name, slErr)
		}

		loadStations := make([]structures.SpanStationLoad, nBox)
		for i, sec := range wbSecs {
			var dL, dD, dM float64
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
			loadStations[i] = structures.SpanStationLoad{
				Y: sec.SpanY, Chord: sec.Chord, LiftPerM: dL, DragPerM: dD, MomC4PerM: dM,
				MassPerM: 0.08 * massKg / span,
				EI:       mat.EModPa * sec.BoxWidth * math.Pow(math.Max(sec.FrontSparH, 0.006), 3) * 0.008,
				GJ:       mat.GModPa * sec.BoxArea * math.Max(sec.FrontSparH, 0.006) * 0.008,
			}
		}
		// Normalize half-wing lift distribution so integrated lift matches 0.5 * Nz * W.
		var rawHalfLift float64
		for i := 0; i < nBox-1; i++ {
			dy := math.Abs(loadStations[i+1].Y - loadStations[i].Y)
			rawHalfLift += 0.5 * (loadStations[i].LiftPerM + loadStations[i+1].LiftPerM) * dy
		}
		targetHalfLift := 0.5 * lc.Nz * massKg * 9.80665
		if math.Abs(rawHalfLift) > 1e-6 && math.Abs(targetHalfLift) > 1e-6 {
			liftScale := targetHalfLift / rawHalfLift
			for i := range loadStations {
				loadStations[i].LiftPerM *= liftScale
			}
		} else if math.Abs(targetHalfLift) > 1e-6 {
			// Fallback elliptical distribution if AeroDB returned zero lift at alpha~0.
			for i := range loadStations {
				eta := math.Min(0.999, loadStations[i].Y/math.Max(halfSpan, 1e-3))
				loadStations[i].LiftPerM = (4.0 * targetHalfLift / (math.Pi * math.Max(halfSpan, 1e-3))) * math.Sqrt(math.Max(0, 1.0-eta*eta))
			}
		}
		var pointLoads []structures.PointLoad
		for _, wm := range wingMasses {
			pointLoads = append(pointLoads, structures.PointLoad{
				Y:       wm.y,
				ForceZN: -lc.Nz * wm.massKg * 9.80665,
			})
		}
		caseDiags[ci] = structures.IntegrateSpanLoads(mainWing.ID, loadStations, pointLoads, lc.Nz, alphaReq, 0)
	}

	// Scale-aware initial wingbox gauge floors (0.25 mm CFRP/Al for 2 kg UAVs up to 2.0 mm for GA/airliners).
	scaleFrac := math.Max(0.0, math.Min(1.0, (massKg-20.0)/480.0))
	skinFloor := 0.00025 + scaleFrac*(0.0020-0.00025)
	webFloor := 0.00035 + scaleFrac*(0.0022-0.00035)
	stringerFloor := 1.0e-5 + scaleFrac*(0.0006-1.0e-5)

	gaugeScale := 1.0
	var sizing structures.StructuralSizingResult
	var boxes []structures.WingboxStationSpec
	var evalCases []CaseSpanLoad
	govIdx := 0
	maxIter := 1
	if opts.AutoSizeMoS {
		maxIter = 16
	}
	for iter := 0; iter < maxIter; iter++ {
		boxes = make([]structures.WingboxStationSpec, nBox)
		for i, sec := range wbSecs {
			hBox := math.Max(0.5*(sec.FrontSparH+sec.RearSparH), 0.006)
			wBox := math.Max(sec.BoxWidth, 0.015)
			tSkin := math.Max(skinFloor, 0.015*hBox) * gaugeScale
			tWeb := math.Max(webFloor, 0.018*hBox) * gaugeScale
			if cltProps != nil && cltProps.TotalThicknessMM > 0 {
				tSkin = math.Max(tSkin, (cltProps.TotalThicknessMM*1e-3)*gaugeScale)
			}
			strArea := math.Max(stringerFloor, 0.006*wBox*hBox) * gaugeScale
			boxes[i] = structures.WingboxStationSpec{
				Y: sec.SpanY, BoxWidthM: wBox, BoxHeightM: hBox,
				SkinUpperM: tSkin, SkinLowerM: tSkin, SparWebFrontM: tWeb, SparWebRearM: tWeb,
				StringerArea:  strArea,
				StringerPitch: math.Min(0.14, math.Max(0.02, wBox/4.0)),
				Material:      mat,
			}
		}

		// Evaluate wingbox across all V-n cases and select governing minimum MoS.
		evalCases = make([]CaseSpanLoad, len(loadCases))
		govIdx = 0
		worstMoS := math.Inf(1)
		for ci, lc := range loadCases {
			cand := structures.EvaluateWingbox(m.Revision, boxes, caseDiags[ci], vn.UltimateFS)
			evalCases[ci] = CaseSpanLoad{
				Case:          lc,
				SpanLoads:     caseDiags[ci],
				MinOverallMoS: cand.MinOverallMoS,
			}
			if cand.MinOverallMoS < worstMoS {
				worstMoS = cand.MinOverallMoS
				sizing = cand
				govIdx = ci
			}
		}
		sizing.CriticalCases = vn.Corners
		if sizing.MinOverallMoS >= 0 || !opts.AutoSizeMoS {
			break
		}
		gaugeScale *= 1.45
	}

	govDiag := caseDiags[govIdx]
	govName := loadCases[govIdx].Name

	// Evaluate CLT ply-by-ply strength at the governing root skin load when active.
	var cltStrength *composites.StrengthAnalysis
	if activeLam != nil && len(boxes) > 0 && len(govDiag.BendNm) > 0 {
		b0 := boxes[0]
		mUlt := math.Abs(govDiag.BendNm[0]) * vn.UltimateFS
		vUlt := math.Abs(govDiag.ShearN[0]) * vn.UltimateFS
		tUlt := math.Abs(govDiag.TorsionNm[0]) * vn.UltimateFS
		nx := mUlt / math.Max(b0.BoxWidthM*b0.BoxHeightM, 1e-6)
		if govDiag.BendNm[0] >= 0 {
			nx = -nx // Upper skin compression under positive bending
		}
		nxy := vUlt/(2.0*math.Max(b0.BoxHeightM, 1e-4)) + tUlt/(2.0*math.Max(b0.BoxWidthM*b0.BoxHeightM, 1e-6))
		if strRes, sErr := composites.EvaluateStrength(*activeLam, composites.InPlaneAndBendingLoad{
			Nx:  nx,
			Nxy: nxy,
		}); sErr == nil {
			cltStrength = &strRes
			cltMoS := strRes.MinTsaiWuRF - 1.0
			if !math.IsNaN(cltMoS) && !math.IsInf(cltMoS, 0) && cltMoS < sizing.MinOverallMoS {
				sizing.MinOverallMoS = cltMoS
			}
		}
	}

	// Static divergence & representative 2-DOF p-k flutter screening derived from the
	// final sized wingbox (post-AutoSizeMoS), plus coupled 3D aeroelastic Workbench.
	eiRoot, gjRoot := wingboxSectionStiffness(boxes[0])
	semiChordB := math.Max(0.5*mac, 0.04)
	massPerSpan := math.Max(0.05, 0.12*massKg/span)
	staticUnbal := massPerSpan * 0.10 * semiChordB
	inertiaEA := massPerSpan * (0.45 * semiChordB) * (0.45 * semiChordB)
	eiEff := 0.5 * eiRoot
	gjEff := 0.5 * gjRoot
	omegaH := (3.516 / (halfSpan * halfSpan)) * math.Sqrt(eiEff/massPerSpan)
	omegaTheta := (math.Pi / (2.0 * halfSpan)) * math.Sqrt(gjEff/inertiaEA)

	sa := structures.ComputeStaticAeroelastic(structures.DivergenceSpec{
		SpanHalfM: halfSpan, ChordM: mac, GJ: math.Max(gjRoot, 1.0),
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
	}, math.Max(10.0, 0.25*vn.VS1), vn.VD*2.5, vn.VD, 40)

	var coupledFl *aeroelastic.CoupledFlutterResult
	if len(boxes) >= 2 {
		chords := make([]float64, len(wbSecs))
		for i, sec := range wbSecs {
			chords[i] = math.Max(sec.Chord, 0.03)
		}
		beamStations := resampleBeamStations(aeroelastic.StationsFromWingbox(boxes, chords, 0.35, 0.42), 5)
		machRef := opts.CruiseMach
		if machRef <= 0 || machRef >= 0.85 || math.IsNaN(machRef) || math.IsInf(machRef, 0) {
			machRef = math.Min(0.75, vc/340.3)
		}
		wbHalfSpan := halfSpan
		for i := range beamStations {
			if beamStations[i].YM > wbHalfSpan {
				wbHalfSpan = beamStations[i].YM
			}
			if beamStations[i].EI <= 1.0 {
				beamStations[i].EI = 10.0
			}
			if beamStations[i].GJ <= 1.0 {
				beamStations[i].GJ = 10.0
			}
		}
		wb, wbErr := aeroelastic.NewWorkbench(ctx, aeroelastic.WingSpec{
			Name:           mainWing.ID,
			SpanHalfM:      wbHalfSpan,
			AircraftMassKg: massKg,
			RhoKgM3:        1.225,
			Mach:           machRef,
			Disable3DVLM:   true,
			Stations:       beamStations,
		})
		if wbErr == nil {
			if qDiv, vDiv := wb.Divergence(); qDiv > 0 && vDiv > 0 && !math.IsInf(vDiv, 0) && !math.IsNaN(vDiv) {
				sa.QDivergencePa = qDiv
				sa.VDivergenceMS = vDiv
			}
			if cfl, flErr := wb.SolveCoupledFlutter(aeroelastic.FlutterSweepConfig{
				VMinMS:   math.Max(10.0, 0.25*vn.VS1),
				VMaxMS:   vn.VD * 2.5,
				NumSteps: 40,
				VDiveMS:  vn.VD,
			}); flErr == nil {
				coupledFl = cfl
			}
		}
	}

	sizing.FlutterTable = fl.Points
	sizing.FlutterMarginPct = fl.MarginPct

	return &AircraftStructuresReport{
		Vn:             vn,
		SpanLoads:      govDiag,
		EvaluatedCases: evalCases,
		GoverningCase:  govName,
		CLTProperties:  cltProps,
		CLTStrength:    cltStrength,
		StaticAero:     sa,
		Flutter:        fl,
		CoupledFlutter: coupledFl,
		Sizing:         sizing,
	}, nil
}

// selectMultiCases returns positive maneuver, negative maneuver, and gust load
// cases from the V-n envelope corners (deduplicating identical VEAS/Nz points).
func selectMultiCases(vn structures.VnEnvelope) []structures.CriticalLoadCase {
	var out []structures.CriticalLoadCase
	seen := make(map[string]bool)
	add := func(c structures.CriticalLoadCase) {
		if math.IsNaN(c.VEAS) || math.IsInf(c.VEAS, 0) || c.VEAS <= 0 ||
			math.IsNaN(c.Nz) || math.IsInf(c.Nz, 0) || math.Abs(c.Nz) < 1e-6 {
			return
		}
		key := fmt.Sprintf("%.1f:%.2f", c.VEAS, c.Nz)
		if !seen[key] {
			seen[key] = true
			out = append(out, c)
		}
	}
	for _, c := range vn.Corners {
		add(c)
	}
	if len(out) == 0 {
		add(structures.CriticalLoadCase{Name: "PHAA", VEAS: math.Max(vn.VA, 15.0), Nz: vn.NMax, NzUlt: vn.NMax * vn.UltimateFS, Source: "maneuver"})
		if vn.NMin < 0 {
			add(structures.CriticalLoadCase{Name: "NHAA", VEAS: math.Max(vn.VC, 15.0), Nz: vn.NMin, NzUlt: vn.NMin * vn.UltimateFS, Source: "maneuver"})
		}
	}
	return out
}

// resampleBeamStations linearly subdivides a coarse (e.g. 2-section root-to-tip)
// beam station list to at least minN stations so aeroelastic.NewWorkbench can
// integrate cantilevered flexibility matrices on simple trapezoidal wings.
func resampleBeamStations(in []aeroelastic.BeamStation, minN int) []aeroelastic.BeamStation {
	if len(in) >= minN || len(in) < 2 {
		return in
	}
	out := make([]aeroelastic.BeamStation, minN)
	lerp := func(a, b, t float64) float64 { return a + (b-a)*t }
	y0, y1 := in[0].YM, in[len(in)-1].YM
	for i := 0; i < minN; i++ {
		frac := float64(i) / float64(minN-1)
		y := lerp(y0, y1, frac)
		// Locate enclosing segment in `in`.
		seg := 0
		for seg < len(in)-2 && in[seg+1].YM < y {
			seg++
		}
		a, b := in[seg], in[seg+1]
		t := 0.0
		if dy := b.YM - a.YM; dy > 1e-9 {
			t = math.Max(0, math.Min(1, (y-a.YM)/dy))
		}
		out[i] = aeroelastic.BeamStation{
			YM:                y,
			ChordM:            lerp(a.ChordM, b.ChordM, t),
			EI:                lerp(a.EI, b.EI, t),
			GJ:                lerp(a.GJ, b.GJ, t),
			XEAChordFrac:      lerp(a.XEAChordFrac, b.XEAChordFrac, t),
			XACChordFrac:      lerp(a.XACChordFrac, b.XACChordFrac, t),
			XCGChordFrac:      lerp(a.XCGChordFrac, b.XCGChordFrac, t),
			MassPerSpanKgM:    lerp(a.MassPerSpanKgM, b.MassPerSpanKgM, t),
			PolarInertiaEAKgM: lerp(a.PolarInertiaEAKgM, b.PolarInertiaEAKgM, t),
			AileronWeight:     lerp(a.AileronWeight, b.AileronWeight, t),
		}
	}
	return out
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
	w := safeMinFloat(bx.BoxWidthM, 0.005)
	h := safeMinFloat(bx.BoxHeightM, 0.004)
	tu := safeMinFloat(bx.SkinUpperM, 0.00015)
	tl := safeMinFloat(bx.SkinLowerM, 0.00015)
	twf := safeMinFloat(bx.SparWebFrontM, 0.0002)
	twr := safeMinFloat(bx.SparWebRearM, 0.0002)
	sArea := safeMinFloat(bx.StringerArea, 0)

	aUpper := w*tu + sArea
	aLower := w*tl + sArea
	iTot := (aUpper+aLower)*(0.5*h)*(0.5*h) + (twf+twr)*h*h*h/12.0
	ei = mat.EModPa * math.Max(iTot, 1e-14)

	aCell := w * h
	oint := w/tu + w/tl + h/twf + h/twr
	jTors := 4.0 * aCell * aCell / math.Max(oint, 1e-9)
	gj = mat.GModPa * jTors
	return ei, gj
}
