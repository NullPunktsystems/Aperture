package kinematics

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertPanelMeshFinite(t *testing.T, label string, pm *mesh.PanelMesh) {
	t.Helper()
	if pm == nil {
		return
	}
	for i, v := range pm.Vertices {
		if !isFiniteVec3(v) {
			t.Fatalf("%s: vertex[%d] non-finite: %+v", label, i, v)
		}
	}
	for i, n := range pm.Normals {
		if !isFiniteVec3(n) {
			t.Fatalf("%s: normal[%d] non-finite: %+v", label, i, n)
		}
	}
	for i, a := range pm.Areas {
		if !isFinite(a) || a < 0 {
			t.Fatalf("%s: area[%d] invalid: %v", label, i, a)
		}
	}
}

func TestEdgeCases_MixerSaturationAndNaNInputs(t *testing.T) {
	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	mx := DefaultMixerForModel(f16)
	mx.AddCustomSlider("BadRange", math.NaN(), math.Inf(1))
	mx.AddLink("elevon_test", ChannelPitch, math.NaN(), false)
	mx.Limits["elevon_test"] = SurfaceLimits{MinDeg: -20, MaxDeg: 20}
	mx.Links = append(mx.Links, SurfaceLink{
		TargetSurfaceID: "elevon_test",
		Channel:         ChannelRoll,
		Gain:            50.0,
		OffsetDeg:       math.NaN(),
	})

	// Extreme out-of-range + NaN/Inf axes across positive/negative saturation and bad dt.
	axisSets := []map[InputChannel]float64{
		{
			ChannelPitch:    1000.0,
			ChannelRoll:     1000.0,
			ChannelYaw:      1000.0,
			ChannelFlaps:    1000.0,
			ChannelAirbrake: 1000.0,
			ChannelGear:     1000.0,
		},
		{
			ChannelPitch:    -1000.0,
			ChannelRoll:     -1000.0,
			ChannelYaw:      -1000.0,
			ChannelFlaps:    -1000.0,
			ChannelAirbrake: -1000.0,
			ChannelGear:     -1000.0,
		},
		{
			ChannelPitch:    math.NaN(),
			ChannelRoll:     math.Inf(1),
			ChannelYaw:      math.Inf(-1),
			ChannelFlaps:    math.NaN(),
			ChannelAirbrake: math.Inf(1),
		},
	}
	dts := []float64{0.016, 0.0, -1.0, math.NaN(), math.Inf(1)}

	for _, sw := range mx.Switches {
		mx.SetSwitch(sw.ID, true)
	}
	for _, sl := range mx.Sliders {
		mx.SetSlider(sl.ID, 1e6)
		mx.SetSlider(sl.ID, math.NaN())
	}

	for _, axes := range axisSets {
		for _, dt := range dts {
			out := mx.Evaluate(axes, dt)
			for id, deg := range out {
				if !isFinite(deg) {
					t.Fatalf("mixer output[%s] non-finite: %v (dt=%v)", id, deg, dt)
				}
				if lim, ok := mx.Limits[id]; ok {
					lo, hi := lim.MinDeg, lim.MaxDeg
					if lo > hi {
						lo, hi = hi, lo
					}
					if deg < lo-1e-9 || deg > hi+1e-9 {
						t.Fatalf("mixer output[%s]=%.4f bypassed limits [%.2f, %.2f]", id, deg, lo, hi)
					}
				}
			}
		}
	}
}

func TestEdgeCases_DirectRigMutationClampBypass(t *testing.T) {
	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}

	// Reference rig pinned cleanly at MaxAngleDeg for every part.
	refRig := DefaultRigForModel(f16)
	for _, p := range refRig.Parts {
		refRig.SetAngleDeg(p.ID, p.MaxAngleDeg)
	}
	refMeshes := BuildArticulatedMeshes(f16, refRig)
	refDeltas := ComputePhysicsDeltas(f16, refRig)

	// Bypass rig: directly inject +9999 deg into rig.Values (bypassing SetAngleDeg & ControlMixer).
	bypassRig := DefaultRigForModel(f16)
	for _, p := range bypassRig.Parts {
		bypassRig.Values[p.ID] = 9999.0
	}
	bypassMeshes := BuildArticulatedMeshes(f16, bypassRig)
	bypassDeltas := ComputePhysicsDeltas(f16, bypassRig)

	if len(bypassMeshes) != len(refMeshes) {
		t.Fatalf("mesh count mismatch: bypass=%d ref=%d", len(bypassMeshes), len(refMeshes))
	}
	for i := range bypassMeshes {
		assertPanelMeshFinite(t, bypassMeshes[i].PartID, bypassMeshes[i].Mesh)
		bv := bypassMeshes[i].Mesh.Vertices
		rv := refMeshes[i].Mesh.Vertices
		if len(bv) != len(rv) {
			t.Fatalf("part %s vertex count mismatch: %d vs %d", bypassMeshes[i].PartID, len(bv), len(rv))
		}
		for k := range bv {
			if bv[k].Dist(rv[k]) > 1e-9 {
				t.Fatalf("part %s bypassed MaxAngleDeg clamp at vertex %d: %+v vs %+v", bypassMeshes[i].PartID, k, bv[k], rv[k])
			}
		}
	}
	if math.Abs(bypassDeltas.DeltaCD0-refDeltas.DeltaCD0) > 1e-12 ||
		math.Abs(bypassDeltas.DeltaCLMax-refDeltas.DeltaCLMax) > 1e-12 ||
		math.Abs(bypassDeltas.DeltaRCSdB-refDeltas.DeltaRCSdB) > 1e-12 ||
		math.Abs(bypassDeltas.TVCPitchMomentNm-refDeltas.TVCPitchMomentNm) > 1e-9 {
		t.Fatalf("ComputePhysicsDeltas bypassed MaxAngleDeg clamp: bypass=%+v ref=%+v", bypassDeltas, refDeltas)
	}

	// NaN/Inf direct rig mutations + NaN AnimationPhase + NaN/negative MaxThrustN must yield finite outputs.
	nanRig := DefaultRigForModel(f16)
	nanRig.AnimationPhase = math.NaN()
	for i, p := range nanRig.Parts {
		switch i % 3 {
		case 0:
			nanRig.Values[p.ID] = math.NaN()
		case 1:
			nanRig.Values[p.ID] = math.Inf(1)
		default:
			nanRig.Values[p.ID] = math.Inf(-1)
		}
	}
	badModel := *f16
	badModel.Propulsion = []model.PropulsionSpec{
		{Count: 1, MaxThrustN: math.NaN()},
		{Count: 2, MaxThrustN: -50000},
	}
	nanMeshes := BuildArticulatedMeshes(&badModel, nanRig)
	for _, am := range nanMeshes {
		assertPanelMeshFinite(t, "nan-"+am.PartID, am.Mesh)
	}
	nanDeltas := ComputePhysicsDeltas(&badModel, nanRig)
	for _, v := range []float64{nanDeltas.DeltaCD0, nanDeltas.DeltaCLMax, nanDeltas.DeltaRCSdB, nanDeltas.TVCPitchMomentNm} {
		if !isFinite(v) {
			t.Fatalf("ComputePhysicsDeltas produced non-finite value: %+v", nanDeltas)
		}
	}
}

func TestEdgeCases_RotateMeshMalformedSpecsAndRace(t *testing.T) {
	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	rig := DefaultRigForModel(f16)
	meshes := BuildArticulatedMeshes(f16, rig)
	if len(meshes) == 0 {
		t.Fatal("expected articulated meshes for F-16")
	}

	// RotateMeshRodrigues must ignore NaN/Inf angle, origin, or axis without corrupting vertices.
	sample := meshes[0].Mesh
	badRotations := []struct {
		origin, axis math3d.Vec3
		angle        float64
	}{
		{math3d.Vec3{}, math3d.Vec3{Y: 1}, math.NaN()},
		{math3d.Vec3{}, math3d.Vec3{Y: 1}, math.Inf(1)},
		{math3d.Vec3{X: math.NaN()}, math3d.Vec3{Y: 1}, 0.5},
		{math3d.Vec3{}, math3d.Vec3{Y: math.NaN()}, 0.5},
	}
	for i, br := range badRotations {
		out := RotateMeshRodrigues(sample, br.origin, br.axis, br.angle)
		assertPanelMeshFinite(t, "bad-rot", out)
		if len(out.Vertices) != len(sample.Vertices) {
			t.Fatalf("badRotations[%d]: vertex count changed", i)
		}
	}

	// Inverted and NaN control surface specs must produce valid finite bounds (MinAngleDeg <= MaxAngleDeg).
	malformed := *f16
	malformed.Geometry.Controls = append([]model.ControlSurfaceSpec(nil), f16.Geometry.Controls...)
	if len(f16.Geometry.Wings) > 0 {
		wID := f16.Geometry.Wings[0].ID
		malformed.Geometry.Controls = append(malformed.Geometry.Controls,
			model.ControlSurfaceSpec{ID: "inv_ctrl", ParentID: wID, Type: "aileron", MinDeflRad: 0.4, MaxDeflRad: -0.4},
			model.ControlSurfaceSpec{ID: "nan_ctrl", ParentID: wID, Type: "flap", MinDeflRad: math.NaN(), MaxDeflRad: math.Inf(1)},
		)
	}
	mRig := DefaultRigForModel(&malformed)
	for _, p := range mRig.Parts {
		if !isFinite(p.MinAngleDeg) || !isFinite(p.MaxAngleDeg) || p.MinAngleDeg > p.MaxAngleDeg {
			t.Fatalf("part %s has invalid limits [%.2f, %.2f]", p.ID, p.MinAngleDeg, p.MaxAngleDeg)
		}
	}
	_ = CheckSweptClashes(&malformed, mRig, 3)

	// Concurrent read-only articulation & physics delta evaluation must be race-free.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 5; k++ {
				ms := BuildArticulatedMeshes(f16, rig)
				if len(ms) == 0 {
					t.Errorf("empty articulated meshes")
				}
				d := ComputePhysicsDeltas(f16, rig)
				if !isFinite(d.DeltaCD0) {
					t.Errorf("non-finite DeltaCD0")
				}
			}
		}()
	}
	wg.Wait()
}
