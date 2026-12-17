package controlmesh

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func testSweptDihedralWing(t *testing.T) *component.EvaluatedWing {
	t.Helper()
	spec := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Swept Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 3.0, Y: 0.6, Z: 0.0},
		Sections: []model.WingSection{
			{
				SpanY:    0.0,
				Chord:    2.20,
				SweepRad: 22.0 * degToRad,
				Dihedral: 6.0 * degToRad,
				Airfoil:  model.AirfoilSpec{Type: "naca4", Code: "2412"},
			},
			{
				SpanY:    5.4,
				Chord:    1.10,
				SweepRad: 22.0 * degToRad,
				Dihedral: 6.0 * degToRad,
				Airfoil:  model.AirfoilSpec{Type: "naca4", Code: "2410"},
			},
		},
	}
	ew, err := component.EvaluateWing(spec, 33)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	return ew
}

func makeBoxMesh(minPt, maxPt math3d.Vec3, compID uint32) *mesh.PanelMesh {
	rings := [][]math3d.Vec3{
		{
			{X: minPt.X, Y: minPt.Y, Z: minPt.Z},
			{X: minPt.X, Y: maxPt.Y, Z: minPt.Z},
			{X: minPt.X, Y: maxPt.Y, Z: maxPt.Z},
			{X: minPt.X, Y: minPt.Y, Z: maxPt.Z},
		},
		{
			{X: maxPt.X, Y: minPt.Y, Z: minPt.Z},
			{X: maxPt.X, Y: maxPt.Y, Z: minPt.Z},
			{X: maxPt.X, Y: maxPt.Y, Z: maxPt.Z},
			{X: maxPt.X, Y: minPt.Y, Z: maxPt.Z},
		},
	}
	return mesh.BuildClosedLoftMesh(rings, compID, 0)
}

func TestSweptDihedralHingeTransform_RigidInvariantsAndFowlerOrder(t *testing.T) {
	t.Parallel()
	ew := testSweptDihedralWing(t)

	surf, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID:                   "fowler_inboard",
		Kind:                 SurfaceFlap,
		Side:                 SideRight,
		EtaIn:                0.10,
		EtaOut:               0.58,
		ChordRatio:           0.28,
		DeflectionDeg:        38.0,
		FowlerExtensionRatio: 0.24,
		TrackDroopDeg:        6.0,
	}, 101)
	if err != nil {
		t.Fatalf("BuildWingControlSurface: %v", err)
	}

	// 1. Both neutral and deflected meshes must be watertight genus-0 closed shells with identical volume.
	if !surf.NeutralMesh.IsWatertight() || !surf.DeflectedMesh.IsWatertight() {
		t.Fatalf("expected watertight meshes: neutral=%v deflected=%v",
			surf.NeutralMesh.IsWatertight(), surf.DeflectedMesh.IsWatertight())
	}
	vol0 := surf.NeutralMesh.Volume()
	vol1 := surf.DeflectedMesh.Volume()
	if vol0 <= 0 || math.Abs(vol1-vol0)/vol0 > 1e-9 {
		t.Errorf("Rodrigues + translation must preserve volume: neutral=%g deflected=%g", vol0, vol1)
	}

	// 2. Swept + dihedral hinge axis has non-zero X (sweep), Y (span), and Z (dihedral) components.
	ax := surf.Transform.HingeAxis
	if !(ax.X > 0.15 && ax.Y > 0.80 && ax.Z > 0.05) {
		t.Errorf("expected 3D swept + dihedral unit hinge axis (+X,+Y,+Z), got %+v", ax)
	}

	// 3. Any point along the neutral hinge line maps strictly to the translated hinge line (fixed under rotation).
	for _, s := range []float64{0.0, 0.25, 0.5, 0.75, 1.0} {
		pOnHinge := surf.Transform.HingeRoot.Lerp(surf.Transform.HingeTip, s)
		got := surf.Transform.ApplyPoint(pOnHinge)
		want := surf.Transform.TranslatedHingeRoot.Lerp(surf.Transform.TranslatedHingeTip, s)
		if got.Dist(want) > 1e-12 {
			t.Errorf("hinge point s=%g drifted: got %+v, want %+v", s, got, want)
		}
	}

	// 4. Fowler translation moved hinge aft (+X) and slightly down (-Z) prior to TE-down rotation.
	if !(surf.Transform.Translation.X > 0.25 && surf.Transform.Translation.Z < 0) {
		t.Errorf("expected aft+droop Fowler translation, got %+v", surf.Transform.Translation)
	}

	// 5. Bilateral symmetry check for flaps, slats, spoilers, and differential ailerons.
	pairFlaps, err := BuildWingControlPair(ew, ControlSurfaceSpec3D{
		ID:                   "flap",
		Kind:                 SurfaceFlap,
		EtaIn:                0.10,
		EtaOut:               0.55,
		ChordRatio:           0.26,
		FowlerExtensionRatio: 0.18,
	}, 32.0, 32.0, 200)
	if err != nil || len(pairFlaps) != 2 {
		t.Fatalf("BuildWingControlPair flaps: len=%d err=%v", len(pairFlaps), err)
	}
	bbR := pairFlaps[0].DeflectedMesh.ComputeBBox()
	bbL := pairFlaps[1].DeflectedMesh.ComputeBBox()
	if math.Abs(bbR.Min.Z-bbL.Min.Z) > 1e-9 || math.Abs(bbR.Max.X-bbL.Max.X) > 1e-9 || math.Abs(bbR.Max.Y+bbL.Min.Y) > 1e-9 {
		t.Errorf("symmetric port/starboard flap bbox mismatch: R=%+v L=%+v", bbR, bbL)
	}

	// Slat translates forward (-X) and droops LE down (-Z); Spoiler pops TE up (+Z).
	slat, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID: "slat", Kind: SurfaceSlat, EtaIn: 0.2, EtaOut: 0.9, ChordRatio: 0.16,
		DeflectionDeg: 25.0, FowlerExtensionRatio: 0.08,
	}, 210)
	if err != nil {
		t.Fatalf("slat: %v", err)
	}
	if !(slat.Transform.Translation.X < -0.05 && slat.DeflectedMesh.ComputeBBox().Min.Z < slat.NeutralMesh.ComputeBBox().Min.Z) {
		t.Errorf("slat expected forward translation and downward droop, trans=%+v", slat.Transform.Translation)
	}

	spoiler, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID: "spoiler", Kind: SurfaceSpoiler, EtaIn: 0.35, EtaOut: 0.75, ChordRatio: 0.15,
		DeflectionDeg: 40.0,
	}, 211)
	if err != nil {
		t.Fatalf("spoiler: %v", err)
	}
	if !(spoiler.DeflectedMesh.ComputeBBox().Max.Z > spoiler.NeutralMesh.ComputeBBox().Max.Z+0.05) {
		t.Errorf("spoiler expected upward +Z deployment, neutralMaxZ=%g deflMaxZ=%g",
			spoiler.NeutralMesh.ComputeBBox().Max.Z, spoiler.DeflectedMesh.ComputeBBox().Max.Z)
	}
}

func TestVerticalFinRudder_90DegDihedralHinge(t *testing.T) {
	t.Parallel()
	vstab := model.WingSpec{
		ID:        "vstab",
		Name:      "Vertical Fin",
		Role:      "vstab",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 8.5, Y: 0.0, Z: 0.4},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 1.6, SweepRad: 28 * degToRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
			{SpanY: 1.9, Chord: 0.8, SweepRad: 28 * degToRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
		},
	}
	ew, err := component.EvaluateWing(vstab, 25)
	if err != nil {
		t.Fatalf("EvaluateWing vstab: %v", err)
	}
	rudder, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID:            "rudder",
		Kind:          SurfaceRudder,
		Side:          SideCenter,
		EtaIn:         0.08,
		EtaOut:        0.92,
		ChordRatio:    0.30,
		DeflectionDeg: 25.0, // +delta_r -> TE moves left (-Y)
	}, 301)
	if err != nil {
		t.Fatalf("BuildWingControlSurface rudder: %v", err)
	}
	if !(rudder.DeflectedMesh.ComputeBBox().Min.Y < rudder.NeutralMesh.ComputeBBox().Min.Y-0.08) {
		t.Errorf("positive rudder deflection should swing TE toward port (-Y): neutralMinY=%g deflMinY=%g",
			rudder.NeutralMesh.ComputeBBox().Min.Y, rudder.DeflectedMesh.ComputeBBox().Min.Y)
	}
}

func TestDetectClearanceCollisions_ExactGapNeighborAndFuselageClash(t *testing.T) {
	t.Parallel()

	// 1. Exact known Euclidean gap between two separated boxes (0.120 m gap along Y).
	boxA := makeBoxMesh(math3d.Vec3{X: 0, Y: 0, Z: 0}, math3d.Vec3{X: 1, Y: 1, Z: 0.2}, 1)
	boxB := makeBoxMesh(math3d.Vec3{X: 0, Y: 1.12, Z: 0}, math3d.Vec3{X: 1, Y: 2.12, Z: 0.2}, 2)
	repClear, err := DetectClearanceCollisions([]ColliderBody{
		{ID: "flap_in", Name: "Inboard Flap", IsControlSurface: true, Mesh: boxA},
		{ID: "aileron_out", Name: "Outboard Aileron", IsControlSurface: true, Mesh: boxB},
	}, ClearanceOptions{MinSafeClearanceM: 0.010})
	if err != nil {
		t.Fatalf("DetectClearanceCollisions clear: %v", err)
	}
	if repClear.HasCollision || len(repClear.InterferingPairIDs) != 0 {
		t.Errorf("expected zero interference for 120 mm gap, got %+v", repClear)
	}
	if math.Abs(repClear.MinClearanceM-0.12) > 1e-6 {
		t.Errorf("MinClearanceM = %g, want 0.12", repClear.MinClearanceM)
	}

	// 2. Near-miss margin warning (3 mm gap < 10 mm safe threshold) emits witness highlight segment.
	boxNear := makeBoxMesh(math3d.Vec3{X: 0, Y: 1.003, Z: 0}, math3d.Vec3{X: 1, Y: 2.0, Z: 0.2}, 3)
	repWarn, err := DetectClearanceCollisions([]ColliderBody{
		{ID: "flap_in", Name: "Inboard Flap", IsControlSurface: true, Mesh: boxA},
		{ID: "aileron_out", Name: "Outboard Aileron", IsControlSurface: true, Mesh: boxNear},
	}, ClearanceOptions{MinSafeClearanceM: 0.010})
	if err != nil {
		t.Fatalf("DetectClearanceCollisions near-miss: %v", err)
	}
	if repWarn.HasCollision || repWarn.WarningCount != 1 || len(repWarn.InterferingPairIDs) != 1 || len(repWarn.HighlightSegments) == 0 {
		t.Errorf("expected 1 margin warning with witness highlight segment, got %+v", repWarn)
	}

	// 3. Swept wing neighbor + fuselage OML collision when inboard Fowler flap translates/rotates into fuselage belly & adjacent aileron.
	ew := testSweptDihedralWing(t)
	flapClash, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID:                   "flap_right",
		Kind:                 SurfaceFlap,
		Side:                 SideRight,
		EtaIn:                0.00,
		EtaOut:               0.52,
		ChordRatio:           0.32,
		DeflectionDeg:        42.0,
		FowlerExtensionRatio: 0.25,
	}, 401)
	if err != nil {
		t.Fatalf("flapClash: %v", err)
	}
	// Adjacent outboard aileron sharing/slightly overlapping the 0.50 span boundary at opposite deflection.
	aileronAdj, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID:            "aileron_right",
		Kind:          SurfaceAileron,
		Side:          SideRight,
		EtaIn:         0.49,
		EtaOut:        0.92,
		ChordRatio:    0.28,
		DeflectionDeg: 5.0,
	}, 402)
	if err != nil {
		t.Fatalf("aileronAdj: %v", err)
	}
	// Fuselage belly OML obstacle extending out to Y = 0.78 m (overlapping wing root Y = 0.60 m where flap deflects down).
	fuseSpec := model.FuselageSpec{
		ID:   "fuselage_main",
		Name: "Main Fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
			{StationX: 2.0, Width: 1.56, Height: 1.60, Shape: "ellipse"},
			{StationX: 6.5, Width: 1.56, Height: 1.60, Shape: "ellipse"},
			{StationX: 9.5, Width: 0.3, Height: 0.3, Shape: "ellipse"},
		},
	}
	ef, err := component.EvaluateFuselage(fuseSpec, 24)
	if err != nil {
		t.Fatalf("EvaluateFuselage: %v", err)
	}
	fuseMesh := mesh.BuildFuselageMesh(ef, 1, 0)

	repClash, err := DetectClearanceCollisions([]ColliderBody{
		ColliderFromSurface(flapClash),
		ColliderFromSurface(aileronAdj),
		ColliderFromOMLMesh("fuselage_main", "Main Fuselage OML", fuseMesh),
	}, ClearanceOptions{MinSafeClearanceM: 0.005})
	if err != nil {
		t.Fatalf("DetectClearanceCollisions clash: %v", err)
	}
	if !repClash.HasCollision || repClash.CollisionCount < 2 {
		t.Fatalf("expected collisions with both neighbor aileron and fuselage OML, got count=%d pairs=%v",
			repClash.CollisionCount, repClash.CollidingPairIDs)
	}
	if repClash.MinClearanceM >= 0 {
		t.Errorf("expected negative signed clearance on penetrating collision, got %g", repClash.MinClearanceM)
	}
	if len(repClash.HighlightSegments) == 0 || len(repClash.HighlightTriangles) == 0 {
		t.Errorf("expected collision highlight segments (%d) and triangles (%d)",
			len(repClash.HighlightSegments), len(repClash.HighlightTriangles))
	}

	// Trimming inboard flap root away from fuselage (EtaIn=0.14) and leaving a spanwise clearance gap to aileron (EtaOut=0.45 vs 0.54) resolves all collisions!
	flapClean, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID:                   "flap_right",
		Kind:                 SurfaceFlap,
		Side:                 SideRight,
		EtaIn:                0.14,
		EtaOut:               0.45,
		ChordRatio:           0.28,
		DeflectionDeg:        35.0,
		FowlerExtensionRatio: 0.20,
	}, 403)
	if err != nil {
		t.Fatalf("flapClean: %v", err)
	}
	aileronClean, err := BuildWingControlSurface(ew, ControlSurfaceSpec3D{
		ID:            "aileron_right",
		Kind:          SurfaceAileron,
		Side:          SideRight,
		EtaIn:         0.54,
		EtaOut:        0.92,
		ChordRatio:    0.25,
		DeflectionDeg: -18.0,
	}, 404)
	if err != nil {
		t.Fatalf("aileronClean: %v", err)
	}
	repResolved, err := DetectClearanceCollisions([]ColliderBody{
		ColliderFromSurface(flapClean),
		ColliderFromSurface(aileronClean),
		ColliderFromOMLMesh("fuselage_main", "Main Fuselage OML", fuseMesh),
	}, ClearanceOptions{MinSafeClearanceM: 0.005})
	if err != nil {
		t.Fatalf("DetectClearanceCollisions resolved: %v", err)
	}
	if repResolved.HasCollision || repResolved.MinClearanceM <= 0.02 {
		t.Errorf("expected clean clearance > 20 mm after gap adjustment, got %+v", repResolved)
	}
}

func TestControlMesh_FiniteValidationGuards(t *testing.T) {
	t.Parallel()
	if _, err := ComputeHingeTransform(
		math3d.Vec3{X: 1}, math3d.Vec3{X: 1}, math3d.Vec3{X: 1}, math3d.Vec3{Z: 1},
		SurfaceFlap, 20, 0, 0,
	); err == nil {
		t.Error("expected error for zero-length hinge axis")
	}
	if _, err := ComputeHingeTransform(
		math3d.Vec3{X: 0}, math3d.Vec3{Y: 1}, math3d.Vec3{X: 1}, math3d.Vec3{Z: 1},
		SurfaceFlap, math.NaN(), 0, 0,
	); err == nil {
		t.Error("expected error for NaN deflection")
	}
	box := makeBoxMesh(math3d.Vec3{}, math3d.Vec3{X: 1, Y: 1, Z: 1}, 1)
	if _, err := DetectClearanceCollisions([]ColliderBody{
		{ID: "a", IsControlSurface: true, Mesh: box},
		{ID: "b", IsControlSurface: true, Mesh: box},
	}, ClearanceOptions{MinSafeClearanceM: -0.01}); err == nil {
		t.Error("expected error for negative MinSafeClearanceM")
	}
}
