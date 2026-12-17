package cad

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildMultiSegmentWingTestModel() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta:      model.AircraftMetadata{ID: "CIVIL_UAV_NURBS", Name: "Civil Survey UAV"},
		Ref:       model.ReferenceGeom{SRef: 12.0, BRef: 9.0, CRef: 1.35},
		Structure: model.StructureSpec{MaterialSpec: "AL 7075-T651"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "FUS_MAIN",
					Name:         "Main Fuselage",
					FrontCapType: model.FuselageCapRound,
					FrontCapLenM: 0.3,
					RearCapType:  model.FuselageCapPoint,
					RearCapLenM:  0.4,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.5, Height: 0.5, Shape: "ellipse"},
						{StationX: 2.5, Width: 0.5, Height: 0.5, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "MAIN_WING",
					Name:      "Cranked Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.8, Y: 0.0, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 2.2, Chord: 1.2, SweepRad: 0.12, Dihedral: 0.04, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 4.5, Chord: 0.7, SweepRad: 0.28, Dihedral: 0.09, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2410"}},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{
					ID:           "aileron_outboard",
					ParentID:     "MAIN_WING",
					Type:         "aileron",
					EtaIn:        0.55,
					EtaOut:       0.92,
					HingeFracIn:  0.72,
					HingeFracOut: 0.75,
					MinDeflRad:   -0.35,
					MaxDeflRad:   0.35,
					Symmetric:    true,
					AntiSym:      true,
				},
			},
		},
	}
	_ = m.Finalize()
	return m
}

func TestSTEPAP242Extended_MultiSegmentNURBS_Cutouts_And_LiveHardware(t *testing.T) {
	t.Parallel()
	m := buildMultiSegmentWingTestModel()

	// 1. Verify multi-segment NURBS patches without cutouts: 2 span segments x 2 surfaces x 2 sides = 8 patches.
	plainPatches, err := BuildWingMultiSegmentNURBSPatches(m.Geometry.Wings[0], m.Geometry.Controls, false)
	if err != nil {
		t.Fatalf("BuildWingMultiSegmentNURBSPatches(false): %v", err)
	}
	if len(plainPatches) != 8 {
		t.Fatalf("expected 8 multi-segment patches (2 segs x upper/lower x sym), got %d", len(plainPatches))
	}
	for _, p := range plainPatches {
		if p.DegreeU != 1 || p.DegreeV != 3 {
			t.Fatalf("patch %q unexpected degree (%d,%d)", p.Label, p.DegreeU, p.DegreeV)
		}
		if len(p.ControlPoints) != 2 || len(p.ControlPoints[0]) != nurbsChordSamples {
			t.Fatalf("patch %q unexpected control grid %dx%d", p.Label, len(p.ControlPoints), len(p.ControlPoints[0]))
		}
		if len(p.KnotsV) != len(p.ControlPoints[0])+p.DegreeV+1 {
			t.Fatalf("patch %q invalid V knot length %d", p.Label, len(p.KnotsV))
		}
		// Verify true-airfoil Z thickness is non-flat across chord.
		minZ, maxZ := math.Inf(1), math.Inf(-1)
		for _, pt := range p.ControlPoints[0] {
			if !pt.IsFinite() {
				t.Fatalf("patch %q non-finite control point %+v", p.Label, pt)
			}
			minZ = math.Min(minZ, pt.Z)
			maxZ = math.Max(maxZ, pt.Z)
		}
		if maxZ-minZ < 10.0 { // mm
			t.Fatalf("patch %q appears flat (dZ=%.2f mm), expected true airfoil curvature", p.Label, maxZ-minZ)
		}
	}

	// 2. Build a civilian LiveHardware layout.
	hw := &hardware.HardwareLayout{FuelFraction: 1.0}
	if _, err := hw.AddFromCatalog("np_board_fc_h7", "fc_main", math3d.Vec3{X: 1.0, Y: 0.0, Z: 0.05}, false); err != nil {
		t.Fatalf("AddFromCatalog(np_board_fc_h7): %v", err)
	}
	if _, err := hw.AddFromCatalog("solid_state_battery_pack", "bat_wing", math3d.Vec3{X: 1.2, Y: 0.6, Z: 0.05}, true); err != nil {
		t.Fatalf("AddFromCatalog(solid_state_battery_pack): %v", err)
	}

	// 3. Export extended STEP AP242 with NURBS + control cutouts + LiveHardware solids.
	stp, err := ExportSTEPAP242Extended(m, STEPExportOptions{
		PMI:                   STEPPMIOptions{IncludePMI: true},
		IncludeNURBSPatches:   true,
		IncludeControlCutouts: true,
		Hardware:              hw,
	})
	if err != nil {
		t.Fatalf("ExportSTEPAP242Extended: %v", err)
	}
	text := string(stp)

	// Verify STEP AP242 structure, NURBS patches, cutouts, and LiveHardware solids.
	for _, want := range []string{
		"ISO-10303-21;",
		"B_SPLINE_SURFACE_WITH_KNOTS(",
		"B_SPLINE_CURVE_WITH_KNOTS(",
		"MANIFOLD_SURFACE_SHAPE_REPRESENTATION(",
		"_cutout_fwd_upper",
		"_cutout_fwd_lower",
		"_ctrl_aileron_outboard_",
		"hw_fc_main",
		"hw_bat_wing",
		"hw_bat_wing_port",
		"END-ISO-10303-21;",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("extended STEP AP242 missing expected token %q", want)
		}
	}

	// Verify every entity ID in DATA section is unique and strictly positive.
	reID := regexp.MustCompile(`(?m)^#(\d+)=`)
	seen := make(map[int]bool)
	for _, match := range reID.FindAllStringSubmatch(text, -1) {
		id, err := strconv.Atoi(match[1])
		if err != nil || id <= 0 {
			t.Fatalf("invalid entity ID %q", match[1])
		}
		if seen[id] {
			t.Fatalf("duplicate STEP entity ID #%d", id)
		}
		seen[id] = true
	}

	// Verify STEP round-trip inspection via Gongjang-core stepimport succeeds with finite bounds.
	summary, err := InspectSTEPBytes(stp)
	if err != nil {
		t.Fatalf("InspectSTEPBytes(extended STEP): %v", err)
	}
	if summary.SolidCount < 4 {
		t.Fatalf("expected >= 4 solids (airframe + hardware), got %d", summary.SolidCount)
	}
	if summary.EntityCount < 500 {
		t.Fatalf("expected >= 500 STEP entities, got %d", summary.EntityCount)
	}
	if summary.DimensionsM[1] < 8.0 {
		t.Fatalf("expected wingspan Y dimension >= 8.0m, got %.2fm", summary.DimensionsM[1])
	}
}
