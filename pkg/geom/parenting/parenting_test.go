package parenting

import (
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func testAircraftModel() *model.AircraftModel {
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "test-ac", Name: "Test Aircraft"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:        "fuse_main",
					Name:      "Fuselage",
					OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.0, Height: 0.0, Shape: "point"},
						{StationX: 2.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
						{StationX: 6.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
						{StationX: 8.0, Width: 0.0, Height: 0.0, Shape: "point"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 4.0, Chord: 0.8, SweepRad: 0.15, Dihedral: 0.05, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "winglet_r",
					Name:      "Winglet",
					Role:      "winglet",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 3.5, Y: 4.0, Z: 0.2},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.8, Dihedral: math.Pi * 0.45, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 0.6, Chord: 0.3, SweepRad: 0.35, Dihedral: math.Pi * 0.45, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID:        "nac_r",
					Name:      "Nacelle R",
					OriginCAD: math3d.Vec3{X: 3.2, Y: 1.8, Z: -0.3},
					Length:    1.5,
					InletDia:  0.4,
					MaxDia:    0.5,
					ExitDia:   0.35,
				},
			},
		},
	}
}

func TestUVAndTipPropagationMultiLevel(t *testing.T) {
	m := testAircraftModel()
	origWingOrigin := m.Geometry.Wings[0].OriginCAD

	specs := []AttachmentSpec{
		// Deliberately specify child before parent to verify topological sorting.
		{
			ChildID:   "winglet_r",
			ParentID:  "wing_main",
			Mode:      AttachTip,
			RotMode:   RotRelative,
			W:         0.0,
			Side:      1,
			OffsetCAD: math3d.Vec3{X: 0.02},
		},
		{
			ChildID:  "wing_main",
			ParentID: "fuse_main",
			Mode:     AttachUV,
			RotMode:  RotRelative,
			U:        0.5,  // X = 4.0 m on [0..8] fuselage
			W:        0.25, // Starboard side (+Y = 0.5 m)
		},
		{
			ChildID:   "nac_r",
			ParentID:  "wing_main",
			Mode:      AttachUV,
			RotMode:   RotRelative,
			U:         0.5,
			W:         0.25,
			Side:      1,
			OffsetCAD: math3d.Vec3{Z: -0.25},
		},
	}

	applied, hier, err := ApplyToModel(m, specs)
	if err != nil {
		t.Fatalf("ApplyToModel: %v", err)
	}

	// Original model must remain immutable.
	if m.Geometry.Wings[0].OriginCAD != origWingOrigin {
		t.Fatalf("ApplyToModel mutated input model: got %v, want %v", m.Geometry.Wings[0].OriginCAD, origWingOrigin)
	}

	// Verify topological depths: fuse_main (0) -> wing_main (1) -> winglet_r (2), nac_r (2).
	if hier.Transforms["fuse_main"].Depth != 0 {
		t.Errorf("fuse_main depth = %d, want 0", hier.Transforms["fuse_main"].Depth)
	}
	if hier.Transforms["wing_main"].Depth != 1 {
		t.Errorf("wing_main depth = %d, want 1", hier.Transforms["wing_main"].Depth)
	}
	if hier.Transforms["winglet_r"].Depth != 2 {
		t.Errorf("winglet_r depth = %d, want 2", hier.Transforms["winglet_r"].Depth)
	}

	wingOrigin := applied.Geometry.Wings[0].OriginCAD
	if math.Abs(wingOrigin.X-4.0) > 0.05 || math.Abs(wingOrigin.Y-0.5) > 0.05 || math.Abs(wingOrigin.Z) > 0.05 {
		t.Errorf("wing_main UV(0.5,0.25) origin = %+v, want near (4.0, 0.5, 0.0)", wingOrigin)
	}

	// Winglet must attach at wing_main's propagated tip (Y ~ 0.5 + 4.0*cos(0.05)).
	tipOrigin := applied.Geometry.Wings[1].OriginCAD
	wantTipY := wingOrigin.Y + 4.0*math.Cos(0.05)
	if math.Abs(tipOrigin.Y-wantTipY) > 0.08 {
		t.Errorf("winglet_r tip Y = %.4f, want near %.4f", tipOrigin.Y, wantTipY)
	}

	// Now shift the fuselage by (+2, 0, +1) and verify both wing and winglet propagate cleanly.
	m2, err := m.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	m2.Geometry.Fuselages[0].OriginCAD = math3d.Vec3{X: 2.0, Y: 0.0, Z: 1.0}
	applied2, _, err := ApplyToModel(m2, specs)
	if err != nil {
		t.Fatalf("ApplyToModel shifted: %v", err)
	}
	dWing := applied2.Geometry.Wings[0].OriginCAD.Sub(wingOrigin)
	dTip := applied2.Geometry.Wings[1].OriginCAD.Sub(tipOrigin)
	if math.Abs(dWing.X-2.0) > 1e-4 || math.Abs(dWing.Z-1.0) > 1e-4 {
		t.Errorf("wing shift delta = %+v, want (+2, 0, +1)", dWing)
	}
	if math.Abs(dTip.X-2.0) > 1e-4 || math.Abs(dTip.Z-1.0) > 1e-4 {
		t.Errorf("winglet shift delta = %+v, want (+2, 0, +1)", dTip)
	}
}

func TestCycleDetection(t *testing.T) {
	cases := []struct {
		name  string
		specs []AttachmentSpec
	}{
		{
			name: "self-cycle",
			specs: []AttachmentSpec{
				{ChildID: "a", ParentID: "a", Mode: AttachRelative},
			},
		},
		{
			name: "two-node-cycle",
			specs: []AttachmentSpec{
				{ChildID: "a", ParentID: "b", Mode: AttachRelative},
				{ChildID: "b", ParentID: "a", Mode: AttachRelative},
			},
		},
		{
			name: "three-node-cycle",
			specs: []AttachmentSpec{
				{ChildID: "a", ParentID: "b", Mode: AttachUV, U: 0.5, W: 0.25},
				{ChildID: "b", ParentID: "c", Mode: AttachTip, W: 0.0},
				{ChildID: "c", ParentID: "a", Mode: AttachRelative},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewHierarchyGraph(tc.specs)
			if err == nil {
				t.Fatalf("expected ErrCycleDetected for %s, got nil", tc.name)
			}
			if !errors.Is(err, ErrCycleDetected) {
				t.Fatalf("expected ErrCycleDetected, got %v", err)
			}
		})
	}
}

func TestInvalidSpecsRejected(t *testing.T) {
	m := testAircraftModel()
	invalid := []AttachmentSpec{
		{ChildID: "wing_main", ParentID: "fuse_main", Mode: AttachUV, U: math.NaN(), W: 0.5},
		{ChildID: "wing_main", ParentID: "fuse_main", Mode: AttachUV, U: 1.5, W: 0.5},
		{ChildID: "wing_main", ParentID: "missing_parent", Mode: AttachRelative},
		{ChildID: "wing_main", ParentID: "fuse_main", Mode: AttachRelative, OffsetCAD: math3d.Vec3{X: math.Inf(1)}},
	}
	for i, sp := range invalid {
		if _, err := ResolveModel(m, []AttachmentSpec{sp}); err == nil {
			t.Errorf("case %d (%+v): expected error, got nil", i, sp)
		}
	}
}

func TestGenerateAndFindSnapNodes(t *testing.T) {
	m := testAircraftModel()
	nodes := GenerateSnapNodes(m)
	if len(nodes) < 16 {
		t.Fatalf("expected >= 16 snap nodes across fuselage/wings/nacelle, got %d", len(nodes))
	}
	var hasRightTip, hasLeftTip, hasNose, hasTail bool
	for _, n := range nodes {
		if !isFiniteVec3(n.PositionCAD) || !isFiniteVec3(n.NormalCAD) {
			t.Fatalf("non-finite snap node: %+v", n)
		}
		if n.ComponentID == "wing_main" && n.Kind == NodeWingTip && n.Side == 1 {
			hasRightTip = true
		}
		if n.ComponentID == "wing_main" && n.Kind == NodeWingTip && n.Side == -1 {
			hasLeftTip = true
		}
		if n.ComponentID == "fuse_main" && n.Kind == NodeNose {
			hasNose = true
		}
		if n.ComponentID == "fuse_main" && n.Kind == NodeTail {
			hasTail = true
		}
	}
	if !hasRightTip || !hasLeftTip || !hasNose || !hasTail {
		t.Fatalf("missing key snap nodes: rightTip=%v leftTip=%v nose=%v tail=%v", hasRightTip, hasLeftTip, hasNose, hasTail)
	}

	// Query near fuselage nose (0,0,0), excluding fuse_main should NOT snap to fuse_main.
	if _, _, ok := FindNearestSnapNode(nodes, math3d.Vec3{X: 0.05}, "fuse_main", 0.5); ok {
		t.Fatalf("expected self-exclusion to skip fuse_main nodes")
	}
	nearest, dist, ok := FindNearestSnapNode(nodes, math3d.Vec3{X: 0.05}, "wing_main", 0.5)
	if !ok || nearest.Kind != NodeNose || dist > 0.1 {
		t.Fatalf("nearest node = %+v (dist=%g, ok=%v), want fuse_main nose", nearest, dist, ok)
	}

	// Round-trip AttachmentForChild through ResolveModel.
	att := nearest.AttachmentForChild("nac_r")
	hier, err := ResolveModel(m, []AttachmentSpec{att})
	if err != nil {
		t.Fatalf("ResolveModel from snap node: %v", err)
	}
	if hier.Transforms["nac_r"].OriginCAD.Dist(nearest.PositionCAD) > 1e-4 {
		t.Errorf("snapped nac_r origin = %+v, want %+v", hier.Transforms["nac_r"].OriginCAD, nearest.PositionCAD)
	}
}
