package sheets_test

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestTwistedRibJigTabsAndControlHingeTermination(t *testing.T) {
	t.Parallel()
	w := model.WingSpec{
		ID:        "WING_TWIST",
		Name:      "Twisted Wing",
		Role:      "main_wing",
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.0, TwistRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 2.0, Chord: 1.0, TwistRad: -0.08, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
		},
	}
	st := model.StructureSpec{
		NLimitPos:     4.4,
		FrontSparFrac: 0.20,
		RearSparFrac:  0.65,
	}
	ctrl := model.ControlSurfaceSpec{
		ID:           "AIL_OUT",
		ParentID:     "WING_TWIST",
		Type:         "aileron",
		Slot:         model.SlotAileron,
		EtaIn:        0.40,
		EtaOut:       1.00,
		HingeFracIn:  0.72,
		HingeFracOut: 0.72,
	}

	contours := sheets.WingAirfoilRibContours(w, st, ctrl)
	if len(contours) == 0 {
		t.Fatal("expected non-empty wing rib contours")
	}

	var (
		hasJigTabs       bool
		hasHingeTrunc    bool
		hasFullChordRoot bool
		fwdHeight        float64
		aftHeight        float64
		fwdDatum         float64
		aftDatum         float64
	)

	for _, c := range contours {
		if c.Layer == "OML" {
			minX, maxX := math.Inf(1), math.Inf(-1)
			for _, p := range c.Points {
				minX = math.Min(minX, p.X)
				maxX = math.Max(maxX, p.X)
			}
			chordSpan := maxX - minX
			if strings.Contains(c.Label, "HINGE_72") {
				hasHingeTrunc = true
				// Terminated at 72% of 1000mm chord -> span <= 740mm (allowing slight twist rotation).
				if chordSpan > 750.0 {
					t.Fatalf("hinge-terminated rib %s chord span = %.1f mm, want <= 750 mm", c.Label, chordSpan)
				}
			} else if strings.Contains(c.Label, "ETA_0.00") {
				hasFullChordRoot = true
				if chordSpan < 950.0 {
					t.Fatalf("root rib %s outside control surface should retain full ~1000mm chord, got %.1f mm", c.Label, chordSpan)
				}
			}
		}
		if c.Layer == "JIG_TAB" {
			hasJigTabs = true
			minY, maxY := math.Inf(1), math.Inf(-1)
			for _, p := range c.Points {
				minY = math.Min(minY, p.Y)
				maxY = math.Max(maxY, p.Y)
			}
			if strings.Contains(c.Label, "JIG_TAB_FWD_") && fwdHeight == 0 {
				fwdHeight = maxY - minY
				fwdDatum = minY
			}
			if strings.Contains(c.Label, "JIG_TAB_AFT_") && aftHeight == 0 {
				aftHeight = maxY - minY
				aftDatum = minY
			}
		}
	}

	if !hasJigTabs {
		t.Fatal("expected JIG_TAB contours for twisted wing ribs")
	}
	if !hasHingeTrunc {
		t.Fatal("expected outboard ribs inside control surface to terminate at HINGE_72")
	}
	if !hasFullChordRoot {
		t.Fatal("expected root rib outside control surface to keep full chord")
	}
	if math.Abs(fwdDatum-aftDatum) > 1e-3 {
		t.Fatalf("paired forward/aft jig tabs must share flat building-board datum Y: fwd=%.3f aft=%.3f", fwdDatum, aftDatum)
	}
	if math.Abs(fwdHeight-aftHeight) < 1.0 {
		t.Fatalf("twisted rib forward vs aft jig tab heights must differ to encode washout: fwd=%.2fmm aft=%.2fmm", fwdHeight, aftHeight)
	}
}

func TestGAAndFabricationPartsHonorTwinBoomsRadialFinsRotationAndCaps(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "A5_GA_TEST", Name: "Twin-Boom Radial Rocket Plane"},
		Ref:       model.ReferenceGeom{SRef: 12.0, BRef: 8.0, CRef: 1.5},
		Structure: model.StructureSpec{MaterialSpec: "AL 7075-T651"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "CENTER_BODY",
					Name:         "Center Body",
					FrontCapType: model.FuselageCapRound,
					FrontCapLenM: 0.8,
					RearCapType:  model.FuselageCapPoint,
					RearCapLenM:  1.2,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.9, Height: 0.9, Shape: "ellipse"},
						{StationX: 4.0, Width: 0.9, Height: 0.9, Shape: "ellipse"},
					},
				},
				{
					ID:          "TWIN_BOOM",
					Name:        "Tail Boom",
					Role:        "boom",
					Symmetric:   true,
					OriginCAD:   math3d.Vec3{X: 1.0, Y: 1.8, Z: 0.0},
					RotationDeg: math3d.Vec3{X: 0, Y: 2.0, Z: 0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 3.5, Width: 0.15, Height: 0.15, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:          "FIN_SET",
					Name:        "Quad Radial Fins",
					Role:        "vstab",
					RadialCount: 4,
					OriginCAD:   math3d.Vec3{X: 3.4, Y: 0.0, Z: 0.0},
					RotationDeg: math3d.Vec3{X: 15.0, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.2, Chord: 0.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
						{SpanY: 0.9, Chord: 0.3, SweepRad: 0.3, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
					},
				},
			},
		},
	}
	_ = m.Finalize()

	sc := sheets.BuildAircraftScene(m)
	if len(sc.Edges) == 0 {
		t.Fatal("BuildAircraftScene returned empty edges")
	}

	var minX, maxX, minY, maxY, minZ, maxZ float64
	minX, minY, minZ = math.Inf(1), math.Inf(1), math.Inf(1)
	maxX, maxY, maxZ = math.Inf(-1), math.Inf(-1), math.Inf(-1)
	for _, e := range sc.Edges {
		for _, p := range [2]math3d.Vec3{e.A, e.B} {
			minX = math.Min(minX, p.X)
			maxX = math.Max(maxX, p.X)
			minY = math.Min(minY, p.Y)
			maxY = math.Max(maxY, p.Y)
			minZ = math.Min(minZ, p.Z)
			maxZ = math.Max(maxZ, p.Z)
		}
	}
	// Front round cap (-0.8m) and rear point cap (+1.2m past 4.0m = 5.2m) must be reflected in scene X bounds.
	if minX > -0.6 || maxX < 5.0 {
		t.Fatalf("scene X bounds [%.2f, %.2f] did not honor front/rear end caps [-0.8, 5.2]", minX, maxX)
	}
	// Symmetric twin boom at Y=±1.8m must appear on both +Y and -Y sides.
	if minY > -1.7 || maxY < 1.7 {
		t.Fatalf("scene Y bounds [%.2f, %.2f] missing mirrored twin boom at Y=±1.8m", minY, maxY)
	}
	// Quad radial fins must extend into both +Z and -Z.
	if minZ > -0.7 || maxZ < 0.7 {
		t.Fatalf("scene Z bounds [%.2f, %.2f] missing N=4 radial fins", minZ, maxZ)
	}

	parts := sheets.AircraftToFabricationParts(m, nil, "A5", "AL 7075-T651")
	var foundBoomQty, foundFinQty int
	var centerLenMM float64
	for _, p := range parts {
		switch p.ID {
		case "TWIN_BOOM":
			foundBoomQty = p.Quantity
		case "FIN_SET":
			foundFinQty = p.Quantity
		case "CENTER_BODY":
			centerLenMM = p.WidthMM
		}
	}
	if foundBoomQty != 2 {
		t.Fatalf("twin boom Quantity = %d, want 2", foundBoomQty)
	}
	if foundFinQty != 4 {
		t.Fatalf("4-radial fin Quantity = %d, want 4", foundFinQty)
	}
	if centerLenMM < 5900.0 {
		t.Fatalf("capped center body length = %.1f mm, want >= 6000 mm (0.8 + 4.0 + 1.2 m)", centerLenMM)
	}

	gaDoc, _ := sheets.GenerateMasterGAAndSystems(m, sheets.Config{Format: standards.FormatISOA1})
	if gaDoc == nil {
		t.Fatal("GenerateMasterGAAndSystems returned nil GA doc")
	}
}
