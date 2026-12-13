package app

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSprint3_4FinSoundingRocket_BarrowmanAndSTEP(t *testing.T) {
	// Start strictly from NewBlankAircraft.
	m := kinematics.NewBlankAircraft("SoundingRocket-4Fin", "rocket")
	const (
		noseLen = 0.45
		bodyDia = 0.12
		bodyLen = 1.20
		finXLE  = 1.40
		finCR   = 0.20
		finCT   = 0.10
		finSpan = 0.12
		finSwpX = 0.08
	)
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID: "nose", Name: "Von Karman Nosecone", Role: "nosecone",
			NoseconeLaw: "von_karman", NoseconeLengthM: noseLen, NoseconeBaseDiaM: bodyDia,
			OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
			Sections:  component.BuildNoseconeSections("von_karman", noseLen, bodyDia, 17),
		},
		{
			ID: "body_tube", Name: "Main Airframe Tube", Role: "fuselage",
			OriginCAD: math3d.Vec3{X: noseLen, Y: 0, Z: 0},
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
				{StationX: bodyLen, Width: bodyDia, Height: bodyDia, Shape: "ellipse"},
			},
		},
	}
	sweepRad := math.Atan2(finSwpX, finSpan)
	m.Geometry.Wings = []model.WingSpec{
		{
			ID: "tail_fins", Name: "4-Fold Radial Fins", Role: "vstab",
			RadialCount: 4,
			OriginCAD:   math3d.Vec3{X: finXLE, Y: 0, Z: 0.5 * bodyDia},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: finCR, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
				{SpanY: finSpan, Chord: finCT, SweepRad: sweepRad, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
			},
		},
	}
	m.MassItems = []model.MassItem{
		{ID: "avionics_struct", Name: "Dry Structure + Avionics", Category: "structure", MassKg: 2.5, CGCAD: math3d.Vec3{X: 0.65, Y: 0, Z: 0}},
	}
	m.Propulsion = []model.PropulsionSpec{
		{
			ID: "solid_motor", Name: "K-Class Solid Motor", Type: "rocket", Count: 1,
			ThrustPointCAD: math3d.Vec3{X: 1.35, Y: 0, Z: 0},
			MaxThrustN:     1200.0, IspS: 230.0, BurnTimeS: 4.0, PropMassKg: 2.0, IsSolid: true,
		},
	}
	RecomputeReferenceGeom(m)

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.SetAeroAltM(200.0)
	ctrl.SetAeroMach(0.45)
	ctrl.RefreshLivePhysics(context.Background())

	ctrl.mu.RLock()
	a := ctrl.LiveAero
	ctrl.mu.RUnlock()

	if !a.RocketMode {
		t.Fatalf("expected RocketMode == true for 4-fin sounding rocket")
	}

	// Analytical subsonic Barrowman verification:
	rBody := 0.5 * bodyDia
	cnNose := 2.0
	xcpNose := 0.50 * noseLen
	lF := math.Hypot(finSpan, finSwpX+0.5*(finCT-finCR))
	kFB := 1.0 + rBody/(finSpan+rBody)
	cnFins := kFB * (4.0 * 4.0 * (finSpan / bodyDia) * (finSpan / bodyDia)) /
		(1.0 + math.Sqrt(1.0+math.Pow(2.0*lF/(finCR+finCT), 2)))
	xcpFins := finXLE + (finSwpX*(finCR+2.0*finCT))/(3.0*(finCR+finCT)) +
		(1.0/6.0)*(finCR+finCT-(finCR*finCT)/(finCR+finCT))
	anaXCP := (cnNose*xcpNose + cnFins*xcpFins) / (cnNose + cnFins)

	relErr := math.Abs(a.RocketXCP-anaXCP) / anaXCP
	if relErr > 0.015 {
		t.Fatalf("Barrowman XCP mismatch: got %.4f m, analytical %.4f m (err=%.2f%% > 1.5%%)", a.RocketXCP, anaXCP, relErr*100)
	}

	// Wet vs Dry static margin in calibers must both be finite and differ measurably.
	assertFinite(t, "RocketStaticMarginWetCal", a.RocketStaticMarginWetCal)
	assertFinite(t, "RocketStaticMarginDryCal", a.RocketStaticMarginDryCal)
	if math.Abs(a.RocketStaticMarginDryCal-a.RocketStaticMarginWetCal) < 1.0 {
		t.Fatalf("expected measurable wet->dry caliber shift as aft propellant burns: wet=%.2f cal, dry=%.2f cal",
			a.RocketStaticMarginWetCal, a.RocketStaticMarginDryCal)
	}

	// EvaluateWing, BuildAircraftPreviewMesh, and ExportSTEPAP242 must all contain all 4 rotated fins.
	ew, err := component.EvaluateWing(m.Geometry.Wings[0], 25)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	if len(ew.BRep.Faces) != 4 {
		t.Fatalf("expected 4 radial fin BRep faces, got %d", len(ew.BRep.Faces))
	}
	preview := scene.BuildAircraftPreviewMesh(m)
	if preview.BBox.Min.Y > -0.15 || preview.BBox.Max.Y < 0.15 || preview.BBox.Min.Z > -0.15 || preview.BBox.Max.Z < 0.15 {
		t.Fatalf("preview mesh missing 4-fold radial fin extents: bbox=%+v", preview.BBox)
	}
	stepBytes, err := cad.ExportSTEPAP242(m, cad.STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	stepStr := string(stepBytes)
	for _, finID := range []string{"tail_fins", "tail_fins_fin_2", "tail_fins_fin_3", "tail_fins_fin_4"} {
		if !strings.Contains(stepStr, finID) {
			t.Fatalf("STEP AP242 output missing radial fin solid %q", finID)
		}
	}
	stepBBox := bboxFromSTEP(t, stepStr)
	if stepBBox[0].Y > -0.15 || stepBBox[1].Y < 0.15 || stepBBox[0].Z > -0.15 || stepBBox[1].Z < 0.15 {
		t.Fatalf("STEP AP242 bbox missing 4-fold radial fin extents: %+v", stepBBox)
	}
}

func TestSprint3_TwinBoomSymmetry_WettedAreaAndSTEP(t *testing.T) {
	makeBoomModel := func(sym bool) *model.AircraftModel {
		m := kinematics.NewBlankAircraft("TwinBoom-Sym", "uav")
		m.Geometry.Fuselages = []model.FuselageSpec{
			{
				ID: "tail_boom", Name: "Tail Boom", Role: "boom",
				Symmetric: sym,
				OriginCAD: math3d.Vec3{X: 0.30, Y: 0.45, Z: 0.02},
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.06, Height: 0.06, Shape: "ellipse"},
					{StationX: 1.10, Width: 0.05, Height: 0.05, Shape: "ellipse"},
				},
			},
		}
		m.Geometry.Wings = []model.WingSpec{
			{
				ID: "wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
				OriginCAD: math3d.Vec3{X: 0.30, Y: 0, Z: 0.05},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 0.30, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 1.0, Chord: 0.25, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				},
			},
		}
		RecomputeReferenceGeom(m)
		return m
	}

	mSingle := makeBoomModel(false)
	mSym := makeBoomModel(true)

	// 1. EvaluateFuselage must produce Mirror for symmetric offset boom.
	ef, err := component.EvaluateFuselage(mSym.Geometry.Fuselages[0], 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage: %v", err)
	}
	if ef.Mirror == nil {
		t.Fatalf("expected non-nil ef.Mirror for Symmetric offset boom")
	}

	// 2. Preview mesh must contain both port (-Y) and starboard (+Y) booms.
	preview := scene.BuildAircraftPreviewMesh(mSym)
	if preview.BBox.Min.Y > -0.40 || preview.BBox.Max.Y < 0.40 {
		t.Fatalf("preview mesh missing symmetric boom extents: Min.Y=%.3f Max.Y=%.3f", preview.BBox.Min.Y, preview.BBox.Max.Y)
	}

	// 3. geombridge.BuildL0Config wetted area for fuselage booms must double.
	w1, f1, err := geombridge.BuildEvaluatedGeometry(mSingle)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry(single): %v", err)
	}
	w2, f2, err := geombridge.BuildEvaluatedGeometry(mSym)
	if err != nil {
		t.Fatalf("BuildEvaluatedGeometry(sym): %v", err)
	}
	l0Single := geombridge.BuildL0Config(mSingle, w1, f1)
	l0Sym := geombridge.BuildL0Config(mSym, w2, f2)
	var wetSingle, wetSym float64
	for _, c := range l0Single.Components {
		if c.Kind == l0.CompFuselage {
			wetSingle += c.WetArea
		}
	}
	for _, c := range l0Sym.Components {
		if c.Kind == l0.CompFuselage {
			wetSym += c.WetArea
		}
	}
	if math.Abs(wetSym-2.0*wetSingle)/math.Max(wetSingle, 1e-6) > 0.05 {
		t.Fatalf("expected symmetric boom wetted area to double: single=%.4f sym=%.4f", wetSingle, wetSym)
	}

	// 4. STEP AP242 must emit both port and starboard boom geometry.
	stepBytes, err := cad.ExportSTEPAP242(mSym, cad.STEPPMIOptions{})
	if err != nil {
		t.Fatalf("ExportSTEPAP242: %v", err)
	}
	stepBBox := bboxFromSTEP(t, string(stepBytes))
	if stepBBox[0].Y > -0.40 || stepBBox[1].Y < 0.40 {
		t.Fatalf("STEP AP242 missing symmetric boom extents: Min.Y=%.3f Max.Y=%.3f", stepBBox[0].Y, stepBBox[1].Y)
	}
}

func TestSprint3_DXF_AirfoilRibsAndBulkheads(t *testing.T) {
	m := kinematics.NewBlankAircraft("DXF-Ribs-UAV", "uav")
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID: "pod", Name: "UAV Pod", Role: "fuselage",
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.04, Height: 0.04, Shape: "ellipse"},
				{StationX: 0.30, Width: 0.24, Height: 0.20, Shape: "ellipse"},
				{StationX: 0.80, Width: 0.20, Height: 0.16, Shape: "ellipse"},
				{StationX: 1.10, Width: 0.04, Height: 0.04, Shape: "ellipse"},
			},
		},
	}
	const rootChordM = 0.35
	m.Geometry.Wings = []model.WingSpec{
		{
			ID: "wing", Name: "Ribbed Wing", Role: "main_wing", Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.30, Y: 0, Z: 0.05},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: rootChordM, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				{SpanY: 1.0, Chord: 0.22, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		},
	}
	RecomputeReferenceGeom(m)

	parts := sheets.AircraftToFabricationParts(m, nil, "AS-TEST", "AL 7075-T6")
	var foundWingRib, foundBulkhead bool
	for _, p := range parts {
		if p.Category == "WING" {
			for _, ct := range p.Contours {
				if strings.HasPrefix(ct.Label, "RIB_01") && ct.Layer == "OML" {
					if len(ct.Points) < 20 {
						t.Fatalf("expected real airfoil rib contour >= 20 vertices, got %d", len(ct.Points))
					}
					minX, maxX := math.Inf(1), math.Inf(-1)
					for _, pt := range ct.Points {
						minX = math.Min(minX, pt.X)
						maxX = math.Max(maxX, pt.X)
					}
					chordMM := maxX - minX
					wantMM := rootChordM * 1000.0
					if math.Abs(chordMM-wantMM)/wantMM > 0.02 {
						t.Fatalf("root rib chord mismatch: got %.2f mm, want %.2f mm", chordMM, wantMM)
					}
					foundWingRib = true
				}
			}
		}
		if p.Category == "FUSELAGE" {
			for _, ct := range p.Contours {
				if strings.HasPrefix(ct.Label, "BULKHEAD_") && ct.Layer == "OML" && len(ct.Points) >= 20 {
					foundBulkhead = true
				}
			}
		}
	}
	if !foundWingRib {
		t.Fatalf("expected 1:1 multi-vertex airfoil rib contour in WING FabricationPart")
	}
	if !foundBulkhead {
		t.Fatalf("expected 1:1 multi-vertex fuselage bulkhead contour in FUSELAGE FabricationPart")
	}

	docs, err := sheets.GeneratePartPlans(m, nil, sheets.SheetConfig{})
	if err != nil || len(docs) == 0 {
		t.Fatalf("GeneratePartPlans failed: len=%d err=%v", len(docs), err)
	}
	dxfBytes, err := vector.ExportDXF(docs[1]) // wing sheet
	if err != nil || len(dxfBytes) < 200 {
		t.Fatalf("vector.ExportDXF failed: len=%d err=%v", len(dxfBytes), err)
	}
	if !strings.Contains(string(dxfBytes), "LWPOLYLINE") && !strings.Contains(string(dxfBytes), "LINE") {
		t.Fatalf("exported DXF missing polyline/line entities")
	}
}

func TestSprint3_PropulsionSizingUICoupling(t *testing.T) {
	m := kinematics.NewBlankAircraft("PropSizing-Blank", "uav")
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}

	// 1. Electric sizing: increase PowerW and PropDiamM -> thrust and power must increase.
	if !ctrl.SetPropulsionType("electric") {
		t.Fatalf("SetPropulsionType(electric) failed")
	}
	ctrl.SetAeroMach(0.06)
	ctrl.RefreshLivePhysics(context.Background())
	ctrl.mu.RLock()
	eBefore := ctrl.LiveProp
	ctrl.mu.RUnlock()

	if !ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) {
		ps.PowerW = 4800.0
		ps.PropDiamM = 0.65
		ps.BatteryCellsS = 12
	}) {
		t.Fatalf("UpdatePrimaryPropulsion(electric) failed")
	}
	ctrl.mu.RLock()
	eAfter := ctrl.LiveProp
	ctrl.mu.RUnlock()
	if eAfter.NetThrustKN <= eBefore.NetThrustKN*1.2 || eAfter.ShaftPowerKW <= eBefore.ShaftPowerKW*1.5 {
		t.Fatalf("electric sizing update did not increase thrust/power: before=(%.4f kN, %.2f kW) after=(%.4f kN, %.2f kW)",
			eBefore.NetThrustKN, eBefore.ShaftPowerKW, eAfter.NetThrustKN, eAfter.ShaftPowerKW)
	}

	// 2. Rocket sizing: change IspS, PropMassKg, BurnTimeS -> Isp & burn time must update.
	if !ctrl.SetPropulsionType("rocket") {
		t.Fatalf("SetPropulsionType(rocket) failed")
	}
	ctrl.RefreshLivePhysics(context.Background())
	ctrl.mu.RLock()
	rBefore := ctrl.LiveProp
	ctrl.mu.RUnlock()

	if !ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) {
		ps.IspS = 320.0
		ps.PropMassKg = 35.0
		ps.BurnTimeS = 24.0
		ps.IsSolid = false
	}) {
		t.Fatalf("UpdatePrimaryPropulsion(rocket) failed")
	}
	ctrl.mu.RLock()
	rAfter := ctrl.LiveProp
	ctrl.mu.RUnlock()
	if math.Abs(rAfter.RocketIspS-rBefore.RocketIspS) < 20.0 || math.Abs(rAfter.RocketBurnS-rBefore.RocketBurnS) < 5.0 {
		t.Fatalf("rocket sizing update did not change Isp/BurnTime: before=(Isp=%.1f, Burn=%.1f) after=(Isp=%.1f, Burn=%.1f)",
			rBefore.RocketIspS, rBefore.RocketBurnS, rAfter.RocketIspS, rAfter.RocketBurnS)
	}
}
