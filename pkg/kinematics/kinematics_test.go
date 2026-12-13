package kinematics_test

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestRodriguesRotationAccuracy(t *testing.T) {
	const tol = 1e-12

	// 1. 90 deg rotation around +Y axis through origin (1, 2, 3):
	// Point (2, 2, 3) -> r = (1, 0, 0); +90 deg about +Y sends +X -> -Z => (1, 2, 2).
	origin := math3d.Vec3{X: 1, Y: 2, Z: 3}
	axis := math3d.Vec3{X: 0, Y: 3.5, Z: 0} // unnormalized to test normalization
	p := math3d.Vec3{X: 2, Y: 2, Z: 3}
	got := kinematics.RotatePointRodrigues(p, origin, axis, math.Pi/2)
	want := math3d.Vec3{X: 1, Y: 2, Z: 2}
	if d := got.Dist(want); d > tol {
		t.Fatalf("90 deg +Y rotation: got %+v, want %+v (err=%e > %e)", got, want, d, tol)
	}

	// 2. Arbitrary oblique axis: verify distance preservation, axis invariance, and exact invertibility.
	obOrigin := math3d.Vec3{X: 5.25, Y: -1.4, Z: 0.75}
	obAxis := math3d.Vec3{X: 0.6, Y: 1.7, Z: -0.9}
	testPt := math3d.Vec3{X: 8.1, Y: 2.3, Z: -0.4}
	angles := []float64{-1.23456789, -0.35, 0.0, 0.7853981633974483, 2.41, math.Pi}
	origDist := testPt.Dist(obOrigin)
	for _, ang := range angles {
		rot := kinematics.RotatePointRodrigues(testPt, obOrigin, obAxis, ang)
		if err := math.Abs(rot.Dist(obOrigin) - origDist); err > tol {
			t.Fatalf("angle=%.4f distance not preserved: err=%e", ang, err)
		}
		back := kinematics.RotatePointRodrigues(rot, obOrigin, obAxis, -ang)
		if d := back.Dist(testPt); d > tol {
			t.Fatalf("angle=%.4f inverse failed: err=%e", ang, d)
		}
		// Point on axis must be invariant.
		onAxis := obOrigin.Add(obAxis.Normalized().Scale(3.7))
		onAxisRot := kinematics.RotatePointRodrigues(onAxis, obOrigin, obAxis, ang)
		if d := onAxisRot.Dist(onAxis); d > tol {
			t.Fatalf("angle=%.4f point on axis moved by %e", ang, d)
		}
	}
}

func TestNewBlankAircraftValidity(t *testing.T) {
	m := kinematics.NewBlankAircraft("Aperture Custom-1", "fighter")
	if m == nil {
		t.Fatal("NewBlankAircraft returned nil")
	}
	if m.Schema != model.SchemaAircraft {
		t.Fatalf("unexpected schema: %q", m.Schema)
	}
	if m.Revision == "" {
		t.Fatal("Revision not finalized")
	}
	if len(m.Geometry.Fuselages) != 0 {
		t.Fatalf("expected 0 fuselages on blank aircraft, got %d", len(m.Geometry.Fuselages))
	}
	if len(m.Geometry.Wings) != 0 {
		t.Fatalf("expected 0 wings on blank aircraft, got %d", len(m.Geometry.Wings))
	}
	if len(m.Propulsion) != 0 {
		t.Fatalf("expected 0 propulsion units on blank aircraft, got %d", len(m.Propulsion))
	}
	if len(m.MassItems) != 0 {
		t.Fatalf("expected 0 mass items on blank aircraft, got %d", len(m.MassItems))
	}
	if m.Ref != (model.ReferenceGeom{}) {
		t.Fatalf("expected zero Ref on blank aircraft, got %+v", m.Ref)
	}

	rig := kinematics.DefaultRigForModel(m)
	if len(rig.Parts) != 0 {
		t.Fatalf("expected 0 phantom rig parts on empty blank model, got %d", len(rig.Parts))
	}
	meshes := kinematics.BuildArticulatedMeshes(m, rig)
	if len(meshes) != 0 {
		t.Fatalf("expected 0 articulated meshes on empty blank model, got %d", len(meshes))
	}
}

func TestDefaultRigNoOrphanCanopyWithoutFuselage(t *testing.T) {
	m := kinematics.NewBlankAircraft("Wing Only", "fighter")
	m.Geometry.Wings = []model.WingSpec{
		{
			ID:        "main_wing",
			Name:      "Main Wing",
			Role:      "main_wing",
			Symmetric: true,
			Sections: []model.WingSection{
				{SpanY: 0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				{SpanY: 4.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			},
		},
	}
	rig := kinematics.DefaultRigForModel(m)
	if len(rig.Parts) == 0 {
		t.Fatal("expected wing control surfaces on wing-only aircraft")
	}
	for _, p := range rig.Parts {
		if p.Kind == kinematics.KindCanopy {
			t.Fatalf("unexpected orphan canopy synthesized with 0 fuselages: %+v", p)
		}
	}
}

func TestHollowCanopyArchAndCockpitInterior(t *testing.T) {
	rig := kinematics.NewRigState()
	rig.AddPart(kinematics.MovingPart{
		ID:          "canopy",
		Name:        "Cockpit Canopy",
		Kind:        kinematics.KindCanopy,
		HingeOrigin: math3d.Vec3{X: 4.5, Y: 0, Z: 0.8},
		HingeAxis:   math3d.Vec3{Y: 1},
		MinAngleDeg: 0,
		MaxAngleDeg: 48,
		DefaultDeg:  0,
		Dimensions:  [3]float64{2.4, 1.0, 0.55},
	})

	closedMeshes := kinematics.BuildArticulatedMeshes(nil, rig)
	roles := make(map[string]int)
	var glassClosedMaxZ, tubClosedMaxZ float64
	for _, am := range closedMeshes {
		roles[am.Role]++
		if !am.Mesh.IsWatertight() {
			t.Errorf("canopy sub-mesh %q (%s) not watertight", am.PartName, am.Role)
		}
		if vol := am.Mesh.Volume(); vol <= 0 || math.IsNaN(vol) {
			t.Errorf("canopy sub-mesh %q (%s) invalid volume=%v", am.PartName, am.Role, vol)
		}
		if chi := am.Mesh.EulerCharacteristic(); chi != 2 {
			t.Errorf("canopy sub-mesh %q (%s) EulerCharacteristic=%d, want 2", am.PartName, am.Role, chi)
		}
		if am.Role == "canopy" {
			// Hollow arch with nRings >= 16 and nArch >= 18 => >= 2*16*18 = 576 vertices.
			if len(am.Mesh.Vertices) < 2*16*18 {
				t.Errorf("canopy glass vertex count = %d, want >= %d (nRings>=16, nArch>=18)", len(am.Mesh.Vertices), 2*16*18)
			}
			for _, v := range am.Mesh.Vertices {
				if v.Z > glassClosedMaxZ {
					glassClosedMaxZ = v.Z
				}
			}
		}
		if am.Role == "interior_tub" {
			for _, v := range am.Mesh.Vertices {
				if v.Z > tubClosedMaxZ {
					tubClosedMaxZ = v.Z
				}
			}
		}
	}
	for _, wantRole := range []string{"canopy", "arch_frame", "interior_tub", "glare_shield", "ejection_seat"} {
		if roles[wantRole] == 0 {
			t.Errorf("missing expected canopy sub-mesh role %q (got roles=%v)", wantRole, roles)
		}
	}

	// Open canopy 40 deg: glass lifts upward while cockpit tub stays fixed.
	rig.SetAngleDeg("canopy", 40)
	openMeshes := kinematics.BuildArticulatedMeshes(nil, rig)
	var glassOpenMaxZ, tubOpenMaxZ float64
	for _, am := range openMeshes {
		if am.Role == "canopy" {
			for _, v := range am.Mesh.Vertices {
				if v.Z > glassOpenMaxZ {
					glassOpenMaxZ = v.Z
				}
			}
		}
		if am.Role == "interior_tub" {
			for _, v := range am.Mesh.Vertices {
				if v.Z > tubOpenMaxZ {
					tubOpenMaxZ = v.Z
				}
			}
		}
	}
	if !(glassOpenMaxZ > glassClosedMaxZ+0.5) {
		t.Fatalf("expected hinged canopy glass to lift when opened: closedMaxZ=%.3f openMaxZ=%.3f", glassClosedMaxZ, glassOpenMaxZ)
	}
	if math.Abs(tubOpenMaxZ-tubClosedMaxZ) > 1e-9 {
		t.Fatalf("expected fixed cockpit tub to remain stationary: closed=%.4f open=%.4f", tubClosedMaxZ, tubOpenMaxZ)
	}
}

func TestArticulatedMeshesWatertightAllReferenceAircraft(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	f16, err := refdata.Ref3F16()
	hasF16 := err == nil
	if !hasF16 {
		f16, err = refdata.Ref2B747()
		if err != nil {
			t.Fatalf("Ref2B747: %v", err)
		}
	}
	_ = hasF16
	stealth, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}

	cases := []struct {
		name          string
		model         *model.AircraftModel
		requiredKinds []kinematics.PartKind
	}{
		{
			name:  "Ref1C172",
			model: c172,
			requiredKinds: []kinematics.PartKind{
				kinematics.KindAileron,
				kinematics.KindFlap,
				kinematics.KindElevator,
				kinematics.KindRudder,
				kinematics.KindLandingGear,
				kinematics.KindCanopy,
				kinematics.KindPropRotor,
			},
		},
		{
			name:  "5thGenStealth",
			model: stealth,
			requiredKinds: []kinematics.PartKind{
				kinematics.KindFlaperon,
				kinematics.KindFlap,
				kinematics.KindSlat,
				kinematics.KindElevator,
				kinematics.KindRudder,
				kinematics.KindLandingGear,
				kinematics.KindCanopy,
				kinematics.KindWeaponsBayDoor,
				kinematics.KindTVCNozzle,
				kinematics.KindSpeedbrake,
				kinematics.KindSwingWing,
			},
		},
	}
	if hasF16 {
		cases = append(cases, struct {
			name          string
			model         *model.AircraftModel
			requiredKinds []kinematics.PartKind
		}{
			name:  "Ref3F16",
			model: f16,
			requiredKinds: []kinematics.PartKind{
				kinematics.KindAileron,
				kinematics.KindSlat,
				kinematics.KindElevator,
				kinematics.KindRudder,
				kinematics.KindLandingGear,
				kinematics.KindCanopy,
				kinematics.KindWeaponsBayDoor,
				kinematics.KindSpeedbrake,
				kinematics.KindSwingWing,
			},
		})
	} else {
		cases = append(cases, struct {
			name          string
			model         *model.AircraftModel
			requiredKinds []kinematics.PartKind
		}{
			name:  "Ref2B747",
			model: f16,
			requiredKinds: []kinematics.PartKind{
				kinematics.KindAileron,
				kinematics.KindFlap,
				kinematics.KindElevator,
				kinematics.KindRudder,
				kinematics.KindLandingGear,
				kinematics.KindCanopy,
			},
		})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := kinematics.DefaultRigForModel(tc.model)
			seenKinds := make(map[kinematics.PartKind]bool)
			for _, p := range rig.Parts {
				seenKinds[p.Kind] = true
			}
			for _, rk := range tc.requiredKinds {
				if !seenKinds[rk] {
					t.Errorf("%s: missing expected PartKind %q in DefaultRigForModel", tc.name, rk)
				}
			}

			// Test at both neutral state and mid-animation deflected state.
			for _, step := range []struct {
				label string
				dt    float64
			}{
				{"neutral", 0},
				{"animated", 0.35},
			} {
				if step.dt > 0 {
					rig.StepAnimation(step.dt, true)
				}
				meshes := kinematics.BuildArticulatedMeshes(tc.model, rig)
				if len(meshes) == 0 {
					t.Fatalf("%s (%s): no articulated meshes generated", tc.name, step.label)
				}
				for _, am := range meshes {
					if am.Mesh == nil {
						t.Fatalf("%s (%s): nil mesh for part %q", tc.name, step.label, am.PartID)
					}
					if !am.Mesh.IsWatertight() {
						t.Errorf("%s (%s): part %q (%s/%s) is NOT watertight", tc.name, step.label, am.PartID, am.Kind, am.Role)
					}
					if vol := am.Mesh.Volume(); vol <= 0 || math.IsNaN(vol) || math.IsInf(vol, 0) {
						t.Errorf("%s (%s): part %q (%s/%s) invalid volume=%v", tc.name, step.label, am.PartID, am.Kind, am.Role, vol)
					}
					if chi := am.Mesh.EulerCharacteristic(); chi != 2 {
						t.Errorf("%s (%s): part %q (%s/%s) EulerCharacteristic=%d, want 2", tc.name, step.label, am.PartID, am.Kind, am.Role, chi)
					}
					rb := am.Mesh.ToRenderBuffers()
					if len(rb.Positions) == 0 || len(rb.Indices) == 0 {
						t.Errorf("%s (%s): part %q produced empty RenderBuffers", tc.name, step.label, am.PartID)
					}
				}
			}
		})
	}
}

func TestAll14PartKindsWatertight(t *testing.T) {
	m := kinematics.NewBlankAircraft("All-Parts Testbed", "fighter")
	rig := kinematics.NewRigState()

	for i, kind := range kinematics.AllPartKinds() {
		p := kinematics.MovingPart{
			ID:            "part_" + string(kind),
			Name:          string(kind),
			Kind:          kind,
			ParentCompID:  "main_wing",
			HingeOrigin:   math3d.Vec3{X: 2.0 + float64(i)*0.5, Y: 0.8, Z: 0.1},
			HingeAxis:     math3d.Vec3{Y: 1},
			SpanStartFrac: 0.2,
			SpanEndFrac:   0.8,
			ChordFrac:     0.25,
			MinAngleDeg:   -20,
			MaxAngleDeg:   45,
			DefaultDeg:    15,
			Symmetric:     kind != kinematics.KindCanopy && kind != kinematics.KindPropRotor,
			AntiSym:       kind == kinematics.KindAileron || kind == kinematics.KindFlaperon,
			Dimensions:    [3]float64{1.2, 0.35, 0.12},
		}
		if kind == kinematics.KindPropRotor {
			p.HingeAxis = math3d.Vec3{X: 1}
			p.Dimensions = [3]float64{0.9, 0.12, 3}
		}
		rig.AddPart(p)
	}
	rig.AnimationPhase = 0.75

	meshes := kinematics.BuildArticulatedMeshes(m, rig)
	if len(meshes) < len(kinematics.AllPartKinds()) {
		t.Fatalf("expected at least %d meshes, got %d", len(kinematics.AllPartKinds()), len(meshes))
	}
	for _, am := range meshes {
		if !am.Mesh.IsWatertight() || am.Mesh.Volume() <= 0 {
			t.Errorf("kind %q (%s/%s): watertight=%v vol=%v",
				am.Kind, am.Role, am.Side, am.Mesh.IsWatertight(), am.Mesh.Volume())
		}
	}
}

func TestGearRetractionAndPropSpinMotion(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	rig := kinematics.DefaultRigForModel(c172)

	// Check nose gear moves upward when retracting from 0 deg to 90 deg.
	rig.SetAngleDeg("nose_gear", 0)
	deployed := kinematics.BuildArticulatedMeshes(c172, rig)
	rig.SetAngleDeg("nose_gear", 90)
	retracted := kinematics.BuildArticulatedMeshes(c172, rig)

	minZ := func(meshes []kinematics.ArticulatedMesh, partID, role string) float64 {
		z := math.Inf(1)
		for _, am := range meshes {
			if am.PartID == partID && am.Role == role {
				for _, v := range am.Mesh.Vertices {
					if v.Z < z {
						z = v.Z
					}
				}
			}
		}
		return z
	}
	zDep := minZ(deployed, "nose_gear", "tire")
	zRet := minZ(retracted, "nose_gear", "tire")
	if !(zRet > zDep+0.3) {
		t.Fatalf("expected nose gear tire to retract upward: zDep=%.3f zRet=%.3f", zDep, zRet)
	}

	// Check propeller blade vertices actually rotate when AnimationPhase advances.
	rig.AnimationPhase = 0
	m0 := kinematics.BuildArticulatedMeshes(c172, rig)
	rig.AnimationPhase = math.Pi / 3
	m1 := kinematics.BuildArticulatedMeshes(c172, rig)

	var v0, v1 math3d.Vec3
	for _, am := range m0 {
		if am.PartID == "prop_rotor" && am.PartName == "Propeller / Rotor Blade 1" {
			v0 = am.Mesh.Vertices[len(am.Mesh.Vertices)-1]
		}
	}
	for _, am := range m1 {
		if am.PartID == "prop_rotor" && am.PartName == "Propeller / Rotor Blade 1" {
			v1 = am.Mesh.Vertices[len(am.Mesh.Vertices)-1]
		}
	}
	if v0.Dist(v1) < 0.1 {
		t.Fatalf("expected propeller blade to rotate with AnimationPhase: v0=%+v v1=%+v", v0, v1)
	}
}

func TestSweptClashChecker(t *testing.T) {
	m := kinematics.NewBlankAircraft("Clash Test", "fighter")

	// 1. Deliberately overlapping pair: two bay doors placed at the exact same coordinates.
	clashRig := kinematics.NewRigState()
	clashRig.AddPart(kinematics.MovingPart{
		ID:          "door_a",
		Name:        "Door A",
		Kind:        kinematics.KindWeaponsBayDoor,
		HingeOrigin: math3d.Vec3{X: 3.0, Y: 0.4, Z: -0.5},
		HingeAxis:   math3d.Vec3{X: 1},
		MinAngleDeg: 0,
		MaxAngleDeg: 90,
		Dimensions:  [3]float64{2.0, 0.5, 0.05},
	})
	clashRig.AddPart(kinematics.MovingPart{
		ID:          "door_b",
		Name:        "Door B",
		Kind:        kinematics.KindWeaponsBayDoor,
		HingeOrigin: math3d.Vec3{X: 3.2, Y: 0.4, Z: -0.5},
		HingeAxis:   math3d.Vec3{X: 1},
		MinAngleDeg: 0,
		MaxAngleDeg: 90,
		Dimensions:  [3]float64{2.0, 0.5, 0.05},
	})

	clashes := kinematics.CheckSweptClashes(m, clashRig, 9)
	if len(clashes) == 0 {
		t.Fatal("expected CheckSweptClashes to report interference between overlapping door_a and door_b")
	}
	if clashes[0].PartA != "door_a" || clashes[0].PartB != "door_b" || clashes[0].PenetrationM <= 0 {
		t.Fatalf("unexpected clash report: %+v", clashes[0])
	}

	// 2. Well-separated pair: zero clashes.
	cleanRig := kinematics.NewRigState()
	cleanRig.AddPart(kinematics.MovingPart{
		ID:          "canopy_clean",
		Name:        "Canopy",
		Kind:        kinematics.KindCanopy,
		HingeOrigin: math3d.Vec3{X: 3.0, Y: 0, Z: 0.8},
		HingeAxis:   math3d.Vec3{Y: 1},
		MinAngleDeg: 0,
		MaxAngleDeg: 45,
		Dimensions:  [3]float64{1.8, 0.9, 0.45},
	})
	cleanRig.AddPart(kinematics.MovingPart{
		ID:          "nozzle_clean",
		Name:        "Nozzle",
		Kind:        kinematics.KindTVCNozzle,
		HingeOrigin: math3d.Vec3{X: 9.6, Y: 0, Z: 0.0},
		HingeAxis:   math3d.Vec3{Y: 1},
		MinAngleDeg: -20,
		MaxAngleDeg: 20,
		Dimensions:  [3]float64{0.8, 0.8, 0.05},
	})
	if got := kinematics.CheckSweptClashes(m, cleanRig, 9); len(got) != 0 {
		t.Fatalf("expected 0 clashes for well-separated parts, got %+v", got)
	}
}

func TestPhysicsDeltasMonotonicity(t *testing.T) {
	stealth, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}

	// Start with all parts stowed/retracted/neutral.
	baseRig := kinematics.DefaultRigForModel(stealth)
	baseRig.SetAngleDeg("nose_gear", 90) // retracted
	baseRig.SetAngleDeg("main_gear", 90) // retracted

	// 1. Flaps monotonicity: DeltaCD0 and DeltaCLMax strictly increase with deflection.
	var prevCD0, prevCLMax float64
	for i, deg := range []float64{0, 10, 20, 40} {
		r := baseRig.Clone()
		r.SetAngleDeg("main_wing_flap", deg)
		d := kinematics.ComputePhysicsDeltas(stealth, r)
		if i > 0 {
			if !(d.DeltaCD0 > prevCD0) {
				t.Errorf("flap deg=%.0f: DeltaCD0 not monotonic (%v <= %v)", deg, d.DeltaCD0, prevCD0)
			}
			if !(d.DeltaCLMax > prevCLMax) {
				t.Errorf("flap deg=%.0f: DeltaCLMax not monotonic (%v <= %v)", deg, d.DeltaCLMax, prevCLMax)
			}
		}
		prevCD0, prevCLMax = d.DeltaCD0, d.DeltaCLMax
	}

	// 2. Slats monotonicity: DeltaCLMax strictly increases.
	prevCLMax = -1
	for _, deg := range []float64{0, 10, 25} {
		r := baseRig.Clone()
		r.SetAngleDeg("main_wing_slat", deg)
		d := kinematics.ComputePhysicsDeltas(stealth, r)
		if !(d.DeltaCLMax > prevCLMax) {
			t.Errorf("slat deg=%.0f: DeltaCLMax not monotonic (%v <= %v)", deg, d.DeltaCLMax, prevCLMax)
		}
		prevCLMax = d.DeltaCLMax
	}

	// 3. Speedbrake monotonicity: DeltaCD0 strictly increases.
	prevCD0 = -1
	for _, deg := range []float64{0, 25, 55} {
		r := baseRig.Clone()
		r.SetAngleDeg("speedbrake", deg)
		d := kinematics.ComputePhysicsDeltas(stealth, r)
		if !(d.DeltaCD0 > prevCD0) {
			t.Errorf("speedbrake deg=%.0f: DeltaCD0 not monotonic (%v <= %v)", deg, d.DeltaCD0, prevCD0)
		}
		prevCD0 = d.DeltaCD0
	}

	// 4. Landing gear monotonicity: 90 deg (retracted) -> 45 deg -> 0 deg (deployed) increases DeltaCD0 and DeltaRCSdB.
	prevCD0, prevRCS := -1.0, -1.0
	for _, deg := range []float64{90, 45, 0} {
		r := baseRig.Clone()
		r.SetAngleDeg("main_gear", deg)
		d := kinematics.ComputePhysicsDeltas(stealth, r)
		if !(d.DeltaCD0 > prevCD0) || !(d.DeltaRCSdB > prevRCS) {
			t.Errorf("main_gear deg=%.0f: not monotonic CD0=%v (prev %v), RCS=%v (prev %v)",
				deg, d.DeltaCD0, prevCD0, d.DeltaRCSdB, prevRCS)
		}
		prevCD0, prevRCS = d.DeltaCD0, d.DeltaRCSdB
	}

	// 5. Weapons bay doors monotonicity: 0 deg -> 45 deg -> 95 deg increases DeltaRCSdB strictly.
	prevRCS = -1.0
	for _, deg := range []float64{0, 45, 95} {
		r := baseRig.Clone()
		r.SetAngleDeg("weapons_bay_doors", deg)
		d := kinematics.ComputePhysicsDeltas(stealth, r)
		if !(d.DeltaRCSdB > prevRCS) {
			t.Errorf("weapons_bay_doors deg=%.0f: DeltaRCSdB not monotonic (%v <= %v)", deg, d.DeltaRCSdB, prevRCS)
		}
		prevRCS = d.DeltaRCSdB
	}

	// 6. TVC nozzle pitch moment monotonicity: -20 -> 0 -> +20 deg.
	prevM := math.Inf(-1)
	for _, deg := range []float64{-20, -10, 0, 10, 20} {
		r := baseRig.Clone()
		r.SetAngleDeg("tvc_nozzle", deg)
		d := kinematics.ComputePhysicsDeltas(stealth, r)
		if !(d.TVCPitchMomentNm > prevM) {
			t.Errorf("tvc_nozzle deg=%.0f: TVCPitchMomentNm not monotonic (%v <= %v)", deg, d.TVCPitchMomentNm, prevM)
		}
		if deg == 0 && math.Abs(d.TVCPitchMomentNm) > 1e-9 {
			t.Errorf("tvc_nozzle deg=0: expected 0 pitch moment, got %v", d.TVCPitchMomentNm)
		}
		prevM = d.TVCPitchMomentNm
	}
}

func TestConcurrentRaceSafety(t *testing.T) {
	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	baseRig := kinematics.DefaultRigForModel(f16)

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			r := baseRig.Clone()
			r.StepAnimation(0.1*float64(id+1), true)
			meshes := kinematics.BuildArticulatedMeshes(f16, r)
			if len(meshes) == 0 {
				t.Errorf("goroutine %d: empty meshes", id)
			}
			_ = kinematics.ComputePhysicsDeltas(f16, r)
			_ = kinematics.CheckSweptClashes(f16, r, 5)
		}(g)
	}
	wg.Wait()
}

func TestControlSurfaceKindMappingAndNoDuplicateFlapsOrElevators(t *testing.T) {
	t.Parallel()

	typeCases := []struct {
		name     string
		specType string
		parentID string
		wantKind kinematics.PartKind
	}{
		{"flap", "flap", "main_wing", kinematics.KindFlap},
		{"fowler_flap", "fowler_flap", "main_wing", kinematics.KindFlap},
		{"slotted_flap", "slotted_flap", "main_wing", kinematics.KindFlap},
		{"plain_flap", "plain_flap", "main_wing", kinematics.KindFlap},
		{"elevator", "elevator", "hstab", kinematics.KindElevator},
		{"stabilator", "stabilator", "hstab", kinematics.KindElevator},
		{"aileron", "aileron", "main_wing", kinematics.KindAileron},
		{"flaperon", "flaperon", "main_wing", kinematics.KindAileron},
		{"rudder", "rudder", "vstab", kinematics.KindRudder},
		{"slat", "slat", "main_wing", kinematics.KindSlat},
		{"speedbrake", "speedbrake", "main_wing", kinematics.KindSpeedbrake},
	}

	for _, tc := range typeCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := refdata.Ref1C172()
			if err != nil {
				t.Fatal(err)
			}
			m.Geometry.Controls = []model.ControlSurfaceSpec{
				{
					ID:           "custom_" + tc.specType,
					ParentID:     tc.parentID,
					Type:         tc.specType,
					EtaIn:        0.15,
					EtaOut:       0.55,
					HingeFracIn:  0.75,
					HingeFracOut: 0.75,
					MinDeflRad:   -0.35,
					MaxDeflRad:   0.52,
					Symmetric:    tc.parentID != "vstab",
				},
			}
			rig := kinematics.DefaultRigForModel(m)

			found := false
			kindCountOnParent := 0
			for _, p := range rig.Parts {
				if p.ID == "custom_"+tc.specType {
					found = true
					if p.Kind != tc.wantKind {
						t.Errorf("spec type %q mapped to %q, want %q", tc.specType, p.Kind, tc.wantKind)
					}
				}
				if p.ParentCompID == tc.parentID && p.Kind == tc.wantKind {
					kindCountOnParent++
				}
			}
			if !found {
				t.Fatalf("missing explicit control surface custom_%s in rig", tc.specType)
			}
			if kindCountOnParent != 1 {
				t.Errorf("expected exactly 1 %q on %s (no synthesized duplicate), got %d",
					tc.wantKind, tc.parentID, kindCountOnParent)
			}
		})
	}
}

func TestControlSurfaceAerodynamicSigns3D(t *testing.T) {
	t.Parallel()

	meanDelta := func(neutral, deflected []kinematics.ArticulatedMesh, kind kinematics.PartKind, side string) (math3d.Vec3, bool) {
		var baseM, deflM *kinematics.ArticulatedMesh
		for i := range neutral {
			if neutral[i].Kind == kind && neutral[i].Side == side {
				baseM = &neutral[i]
				break
			}
		}
		for i := range deflected {
			if deflected[i].Kind == kind && deflected[i].Side == side {
				deflM = &deflected[i]
				break
			}
		}
		if baseM == nil || deflM == nil || len(baseM.Mesh.Vertices) == 0 || len(baseM.Mesh.Vertices) != len(deflM.Mesh.Vertices) {
			return math3d.Vec3{}, false
		}
		var sum math3d.Vec3
		for i := range baseM.Mesh.Vertices {
			sum = sum.Add(deflM.Mesh.Vertices[i].Sub(baseM.Mesh.Vertices[i]))
		}
		return sum.Scale(1.0 / float64(len(baseM.Mesh.Vertices))), true
	}

	evalMeshes := func(m *model.AircraftModel, axes map[kinematics.InputChannel]float64) (*kinematics.RigState, []kinematics.ArticulatedMesh) {
		rig := kinematics.DefaultRigForModel(m)
		mx := kinematics.DefaultMixerForModel(m)
		defl := mx.Evaluate(axes, 0)
		mx.ApplyToRig(rig, defl)
		return rig, kinematics.BuildArticulatedMeshes(m, rig)
	}

	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	stealth, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}

	_, c172Neutral := evalMeshes(c172, nil)
	_, stealthNeutral := evalMeshes(stealth, nil)

	// 1. Flaps (+1): both starboard and port flap trailing edges MUST move strictly -Z (DOWN),
	//    and LE slats MUST droop strictly -Z (DOWN) at ~18 deg.
	t.Run("FlapsAndSlatsDown", func(t *testing.T) {
		_, c172Flaps := evalMeshes(c172, map[kinematics.InputChannel]float64{kinematics.ChannelFlaps: 1.0})
		for _, side := range []string{"right", "left"} {
			d, ok := meanDelta(c172Neutral, c172Flaps, kinematics.KindFlap, side)
			if !ok {
				t.Fatalf("C172 missing %s flap mesh", side)
			}
			if d.Z >= -0.02 {
				t.Errorf("C172 %s flap TE must move strictly -Z (DOWN), got dZ=%.4f", side, d.Z)
			}
		}

		stealthRig, stealthFlaps := evalMeshes(stealth, map[kinematics.InputChannel]float64{kinematics.ChannelFlaps: 1.0})
		for _, side := range []string{"right", "left"} {
			dFlap, ok := meanDelta(stealthNeutral, stealthFlaps, kinematics.KindFlap, side)
			if !ok {
				t.Fatalf("5thGenStealth missing %s flap mesh", side)
			}
			if dFlap.Z >= -0.02 {
				t.Errorf("5thGenStealth %s flap TE must move strictly -Z (DOWN), got dZ=%.4f", side, dFlap.Z)
			}
			dSlat, ok := meanDelta(stealthNeutral, stealthFlaps, kinematics.KindSlat, side)
			if !ok {
				t.Fatalf("5thGenStealth missing %s slat mesh", side)
			}
			if dSlat.Z >= -0.01 {
				t.Errorf("5thGenStealth %s slat LE must droop strictly -Z (DOWN), got dZ=%.4f", side, dSlat.Z)
			}
		}
		if slatPart, ok := stealthRig.FindPart("main_wing_slat"); ok {
			if got := stealthRig.EffectiveAngleDeg(slatPart); math.Abs(got-18.0) > 0.25 {
				t.Errorf("5thGenStealth slat droop at Flaps=1.0 = %.2f deg, want 18.0 deg", got)
			}
		}
	})

	// 2. Roll RIGHT (+1): starboard aileron/flaperon TE moves strictly +Z (UP), port TE moves strictly -Z (DOWN).
	t.Run("RollRightStarboardUpPortDown", func(t *testing.T) {
		_, c172Roll := evalMeshes(c172, map[kinematics.InputChannel]float64{kinematics.ChannelRoll: 1.0})
		dR, ok := meanDelta(c172Neutral, c172Roll, kinematics.KindAileron, "right")
		if !ok {
			t.Fatal("C172 missing right aileron mesh")
		}
		dL, ok := meanDelta(c172Neutral, c172Roll, kinematics.KindAileron, "left")
		if !ok {
			t.Fatal("C172 missing left aileron mesh")
		}
		if dR.Z <= 0.02 {
			t.Errorf("C172 right aileron TE must move strictly +Z (UP) on Roll=+1, got dZ=%.4f", dR.Z)
		}
		if dL.Z >= -0.02 {
			t.Errorf("C172 left aileron TE must move strictly -Z (DOWN) on Roll=+1, got dZ=%.4f", dL.Z)
		}

		_, stealthRoll := evalMeshes(stealth, map[kinematics.InputChannel]float64{kinematics.ChannelRoll: 1.0})
		sR, ok := meanDelta(stealthNeutral, stealthRoll, kinematics.KindFlaperon, "right")
		if !ok {
			t.Fatal("5thGenStealth missing right flaperon mesh")
		}
		sL, ok := meanDelta(stealthNeutral, stealthRoll, kinematics.KindFlaperon, "left")
		if !ok {
			t.Fatal("5thGenStealth missing left flaperon mesh")
		}
		if sR.Z <= 0.02 {
			t.Errorf("5thGenStealth right flaperon TE must move strictly +Z (UP) on Roll=+1, got dZ=%.4f", sR.Z)
		}
		if sL.Z >= -0.02 {
			t.Errorf("5thGenStealth left flaperon TE must move strictly -Z (DOWN) on Roll=+1, got dZ=%.4f", sL.Z)
		}
	})

	// 3. Pitch UP (+1): aft elevator TE moves strictly +Z (UP), forward canard TE moves strictly -Z (DOWN).
	t.Run("PitchUpAftElevatorUpCanardDown", func(t *testing.T) {
		_, c172Pitch := evalMeshes(c172, map[kinematics.InputChannel]float64{kinematics.ChannelPitch: 1.0})
		for _, side := range []string{"right", "left"} {
			d, ok := meanDelta(c172Neutral, c172Pitch, kinematics.KindElevator, side)
			if !ok {
				t.Fatalf("C172 missing %s elevator mesh", side)
			}
			if d.Z <= 0.02 {
				t.Errorf("C172 %s aft elevator TE must move strictly +Z (UP) on Pitch=+1, got dZ=%.4f", side, d.Z)
			}
		}

		canardAC := kinematics.NewBlankAircraft("Canard Testbed", "fighter")
		canardAC.Geometry.Wings = []model.WingSpec{
			{
				ID:        "fwd_canard",
				Name:      "Forward Canard",
				Role:      "canard",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 3.0, Y: 0.5, Z: 0.1},
				Sections: []model.WingSection{
					{SpanY: 0, Chord: 1.4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
					{SpanY: 1.8, Chord: 0.7, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
				},
			},
		}
		_, canardNeutral := evalMeshes(canardAC, nil)
		_, canardPitch := evalMeshes(canardAC, map[kinematics.InputChannel]float64{kinematics.ChannelPitch: 1.0})
		for _, side := range []string{"right", "left"} {
			d, ok := meanDelta(canardNeutral, canardPitch, kinematics.KindElevator, side)
			if !ok {
				t.Fatalf("Canard testbed missing %s canard mesh", side)
			}
			if d.Z >= -0.02 {
				t.Errorf("Canard %s TE must move strictly -Z (DOWN) on Pitch=+1, got dZ=%.4f", side, d.Z)
			}
		}
	})

	// 4. Yaw RIGHT (+1): single vstab rudder TE AND both port & starboard twin canted V-tail
	//    ruddervator TEs MUST move strictly +Y (RIGHT) together.
	t.Run("YawRightSingleVstabAndTwinVTail", func(t *testing.T) {
		_, c172Yaw := evalMeshes(c172, map[kinematics.InputChannel]float64{kinematics.ChannelYaw: 1.0})
		dVstab, ok := meanDelta(c172Neutral, c172Yaw, kinematics.KindRudder, "center")
		if !ok {
			t.Fatal("C172 missing center rudder mesh")
		}
		if dVstab.Y <= 0.02 {
			t.Errorf("C172 vstab rudder TE must move strictly +Y (RIGHT) on Yaw=+1, got dY=%.4f", dVstab.Y)
		}

		_, stealthYaw := evalMeshes(stealth, map[kinematics.InputChannel]float64{kinematics.ChannelYaw: 1.0})
		for _, side := range []string{"right", "left"} {
			dVtail, ok := meanDelta(stealthNeutral, stealthYaw, kinematics.KindRudder, side)
			if !ok {
				t.Fatalf("5thGenStealth missing %s V-tail ruddervator mesh", side)
			}
			if dVtail.Y <= 0.02 {
				t.Errorf("5thGenStealth %s V-tail ruddervator TE must move strictly +Y (RIGHT) on Yaw=+1, got dY=%.4f", side, dVtail.Y)
			}
		}
	})
}

func TestBlankScratchTubeHasNoAutoCanopy(t *testing.T) {
	t.Parallel()

	makeOpenTube := func() model.FuselageSpec {
		pts := make([][2]float64, 32)
		for i := range 32 {
			ang := 2.0 * math.Pi * float64(i) / 32.0
			pts[i] = [2]float64{0.6 * math.Cos(ang), 0.6 * math.Sin(ang)}
		}
		return model.FuselageSpec{
			ID:       "fuselage-1",
			Name:     "Fuselage 1 (32v Open Ring)",
			Role:     "fuselage",
			OpenNose: true,
			OpenAft:  true,
			Sections: []model.FuselageSection{
				{StationX: -0.6, Width: 1.2, Height: 1.2, Shape: "ellipse", ContourYZ: pts},
				{StationX: 0.6, Width: 1.2, Height: 1.2, Shape: "ellipse", ContourYZ: pts},
			},
		}
	}

	cases := []struct {
		name  string
		build func() *model.AircraftModel
	}{
		{
			name: "blank_scratch_with_open_tube",
			build: func() *model.AircraftModel {
				m := kinematics.NewBlankAircraft("Pure Tube Test", "fighter")
				m.Geometry.Fuselages = []model.FuselageSpec{makeOpenTube()}
				return m
			},
		},
		{
			name: "untagged_model_with_only_open_tube",
			build: func() *model.AircraftModel {
				return &model.AircraftModel{
					Schema: model.SchemaAircraft,
					Meta: model.AircraftMetadata{
						ID:             "ref3_f16",
						Name:           "Cleared Preset Tube",
						Classification: "fighter",
						Tags:           []string{"fighter", "stealth"},
					},
					Geometry: model.GeometryTree{
						Fuselages: []model.FuselageSpec{makeOpenTube()},
					},
				}
			},
		},
	}

	forbidden := map[kinematics.PartKind]bool{
		kinematics.KindCanopy:         true,
		kinematics.KindLandingGear:    true,
		kinematics.KindWeaponsBayDoor: true,
		kinematics.KindSpeedbrake:     true,
		kinematics.KindTVCNozzle:      true,
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rig := kinematics.DefaultRigForModel(tc.build())
			for _, p := range rig.Parts {
				if forbidden[p.Kind] {
					t.Errorf("unexpected auto-synthesized %q part (%q) on pure tube model", p.Kind, p.ID)
				}
			}
		})
	}
}
