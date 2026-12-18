package controlmesh_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/controlmesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func reportKinematicsPercentiles(b *testing.B, samples []float64) {
	b.Helper()
	if len(samples) == 0 {
		return
	}
	slices.Sort(samples)
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(samples)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(samples) {
			idx = len(samples) - 1
		}
		return samples[idx]
	}
	b.ReportMetric(pct(0.50), "p50_ms")
	b.ReportMetric(pct(0.95), "p95_ms")
	b.ReportMetric(pct(0.99), "p99_ms")
}

func makeBenchBoxMesh(minPt, maxPt math3d.Vec3, compID uint32) *mesh.PanelMesh {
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

func makeBenchSweptWing(b *testing.B) (model.WingSpec, *component.EvaluatedWing) {
	b.Helper()
	const degToRad = math.Pi / 180.0
	spec := model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Swept Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 3.0, Y: 0.6, Z: 0.0},
		Sections: []model.WingSection{
			{
				SpanY:    0.0,
				Chord:    2.40,
				SweepRad: 24.0 * degToRad,
				Dihedral: 6.0 * degToRad,
				Airfoil:  model.AirfoilSpec{Type: "naca4", Code: "2412"},
			},
			{
				SpanY:    5.6,
				Chord:    1.15,
				SweepRad: 24.0 * degToRad,
				Dihedral: 6.0 * degToRad,
				Airfoil:  model.AirfoilSpec{Type: "naca4", Code: "2410"},
			},
		},
	}
	ew, err := component.EvaluateWing(spec, 33)
	if err != nil {
		b.Fatalf("EvaluateWing: %v", err)
	}
	return spec, ew
}

func BenchmarkKinematics_FowlerFlapsSlats(b *testing.B) {
	_, ew := makeBenchSweptWing(b)
	fuseOML := makeBenchBoxMesh(
		math3d.Vec3{X: 0.0, Y: -0.58, Z: -0.8},
		math3d.Vec3{X: 9.0, Y: 0.58, Z: 0.8},
		1,
	)
	fuseCollider := controlmesh.ColliderFromOMLMesh("fuse_main", "Fuselage OML", fuseOML)

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		frac := float64(i%41) / 40.0
		flapDeg := 40.0 * frac
		slatDeg := 24.0 * frac

		t0 := time.Now()
		flaps, err := controlmesh.BuildWingControlPair(ew, controlmesh.ControlSurfaceSpec3D{
			ID:                   "fowler_flap",
			Name:                 "Fowler Flap",
			Kind:                 controlmesh.SurfaceFlap,
			Side:                 controlmesh.SideRight,
			EtaIn:                0.10,
			EtaOut:               0.56,
			ChordRatio:           0.28,
			FowlerExtensionRatio: 0.24 * frac,
			TrackDroopDeg:        6.0 * frac,
		}, flapDeg, flapDeg, 101)
		if err != nil {
			b.Fatalf("BuildWingControlPair(flap): %v", err)
		}
		slats, err := controlmesh.BuildWingControlPair(ew, controlmesh.ControlSurfaceSpec3D{
			ID:                   "le_slat",
			Name:                 "Leading-Edge Slat",
			Kind:                 controlmesh.SurfaceSlat,
			Side:                 controlmesh.SideRight,
			EtaIn:                0.12,
			EtaOut:               0.88,
			ChordRatio:           0.15,
			FowlerExtensionRatio: 0.10 * frac,
			TrackDroopDeg:        4.0 * frac,
		}, slatDeg, slatDeg, 103)
		if err != nil {
			b.Fatalf("BuildWingControlPair(slat): %v", err)
		}

		bodies := []controlmesh.ColliderBody{
			fuseCollider,
			controlmesh.ColliderFromSurface(flaps[0]),
			controlmesh.ColliderFromSurface(flaps[1]),
			controlmesh.ColliderFromSurface(slats[0]),
			controlmesh.ColliderFromSurface(slats[1]),
		}
		rep, err := controlmesh.DetectClearanceCollisions(bodies, controlmesh.ClearanceOptions{MinSafeClearanceM: 0.005})
		if err != nil {
			b.Fatalf("DetectClearanceCollisions: %v", err)
		}
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if rep.CheckedPairs == 0 {
			b.Fatal("expected checked clearance pairs > 0")
		}
	}
	b.StopTimer()
	reportKinematicsPercentiles(b, samples)
}

func BenchmarkKinematics_VariableSweepWing(b *testing.B) {
	wingSpec, _ := makeBenchSweptWing(b)
	asm := geomkin.MechanismAssembly{
		Sweep: geomkin.VariableSweepConfig{
			Enabled:       true,
			Symmetric:     true,
			SweepMinDeg:   18.0,
			SweepMaxDeg:   68.0,
			RestSweepDeg:  18.0,
			PivotRightCAD: math3d.Vec3{X: 3.2, Y: 0.85, Z: 0.0},
		},
		WingFold: geomkin.WingFoldConfig{
			Enabled:         true,
			Symmetric:       true,
			FoldSpanEta:     0.60,
			MaxFoldAngleDeg: 90.0,
		},
		MassBodies: []geomkin.RigidMassBody{
			{
				ID:           "fuselage_core",
				Binding:      geomkin.BindFixedAirframe,
				MassKg:       4800.0,
				LocalCG:      math3d.Vec3{X: 5.5, Y: 0.0, Z: 0.05},
				LocalInertia: geomkin.BoxLocalInertia(4800.0, 14.0, 1.8, 1.6),
				EnvelopePoints: geomkin.BoxCornerPoints(math3d.BBox3{
					Min: math3d.Vec3{X: 0.0, Y: -0.9, Z: -0.8},
					Max: math3d.Vec3{X: 14.0, Y: 0.9, Z: 0.8},
				}),
			},
			{
				ID:           "wing_in_r",
				Binding:      geomkin.BindWingInboardRight,
				MassKg:       520.0,
				LocalCG:      math3d.Vec3{X: 4.2, Y: 2.1, Z: 0.1},
				LocalInertia: geomkin.BoxLocalInertia(520.0, 2.2, 2.6, 0.25),
			},
			{
				ID:           "wing_in_l",
				Binding:      geomkin.BindWingInboardLeft,
				MassKg:       520.0,
				LocalCG:      math3d.Vec3{X: 4.2, Y: -2.1, Z: 0.1},
				LocalInertia: geomkin.BoxLocalInertia(520.0, 2.2, 2.6, 0.25),
			},
			{
				ID:           "wing_out_r",
				Binding:      geomkin.BindWingOutboardRight,
				MassKg:       310.0,
				LocalCG:      math3d.Vec3{X: 5.0, Y: 4.8, Z: 0.2},
				LocalInertia: geomkin.BoxLocalInertia(310.0, 1.5, 2.4, 0.18),
			},
			{
				ID:           "wing_out_l",
				Binding:      geomkin.BindWingOutboardLeft,
				MassKg:       310.0,
				LocalCG:      math3d.Vec3{X: 5.0, Y: -4.8, Z: 0.2},
				LocalInertia: geomkin.BoxLocalInertia(310.0, 1.5, 2.4, 0.18),
			},
		},
		WingSpec: &wingSpec,
	}

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		u := float64(i%51) / 50.0
		t0 := time.Now()
		st, err := geomkin.EvaluateMechanismState(asm, geomkin.MechanismInputs{
			SweepNorm:    u,
			WingFoldNorm: 0.0,
		})
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if err != nil {
			b.Fatalf("EvaluateMechanismState: %v", err)
		}
		if st.TotalMassKg <= 0 {
			b.Fatal("expected positive total mass")
		}
	}
	b.StopTimer()
	reportKinematicsPercentiles(b, samples)
}

func BenchmarkKinematics_RetractLandingGearCollision(b *testing.B) {
	cfg := gear.DefaultTricycleConfig()
	fuseBellyOML := makeBenchBoxMesh(
		math3d.Vec3{X: 0.5, Y: -0.75, Z: 0.05},
		math3d.Vec3{X: 6.5, Y: 0.75, Z: 1.4},
		1,
	)
	fuseCollider := controlmesh.ColliderFromOMLMesh("fuse_belly", "Fuselage Belly OML", fuseBellyOML)

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		deployFrac := float64(i%41) / 40.0
		t0 := time.Now()
		ks, err := gear.EvaluateKinematics(cfg, deployFrac, 0.25, false)
		if err != nil {
			b.Fatalf("EvaluateKinematics: %v", err)
		}
		gearMesh, err := gear.BuildGearMesh(cfg, deployFrac)
		if err != nil {
			b.Fatalf("BuildGearMesh: %v", err)
		}
		stow, err := gear.EvaluateBayStowage(cfg)
		if err != nil {
			b.Fatalf("EvaluateBayStowage: %v", err)
		}
		gearCollider := controlmesh.ColliderBody{
			ID:               "landing_gear",
			Name:             "Retractable Gear",
			IsControlSurface: true,
			Mesh:             gearMesh,
			OBB:              controlmesh.ComputeMeshOBB(gearMesh, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}),
		}
		rep, err := controlmesh.DetectClearanceCollisions(
			[]controlmesh.ColliderBody{gearCollider, fuseCollider},
			controlmesh.ClearanceOptions{MinSafeClearanceM: 0.01},
		)
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if err != nil {
			b.Fatalf("DetectClearanceCollisions: %v", err)
		}
		if len(ks.Poses) == 0 || stow == nil || rep.CheckedPairs == 0 {
			b.Fatal("unexpected empty gear collision result")
		}
	}
	b.StopTimer()
	reportKinematicsPercentiles(b, samples)
}

func BenchmarkKinematics_CFK_CLT_ABD_TsaiWu(b *testing.B) {
	baseLam := composites.Laminate{
		ID:        "wing_skin_cfk_sandwich",
		Name:      "CFK IM7/8552 Sandwich Skin",
		Symmetric: true,
		Plies: []composites.PlyLayer{
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 0},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 45},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: -45},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 90},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 0},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 45},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: -45},
			{MaterialID: "CFK_IM7_8552_UD", AngleDeg: 0},
		},
		Core: &composites.SandwichCoreLayer{
			MaterialID:  "CORE_NOMEX_HRH10_48",
			ThicknessMM: 12.0,
		},
	}
	load := composites.InPlaneAndBendingLoad{
		Nx:         -185000.0,
		Ny:         -32000.0,
		Nxy:        48000.0,
		Mx:         650.0,
		My:         120.0,
		Mxy:        85.0,
		DeltaTempC: -55.0,
	}

	samples := make([]float64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// Simulate live ply-angle drag on ply[1] and ply[2] (+/-theta).
		theta := 15.0 + float64(i%61)
		lam := baseLam
		plies := make([]composites.PlyLayer, len(baseLam.Plies))
		copy(plies, baseLam.Plies)
		plies[1].AngleDeg = theta
		plies[2].AngleDeg = -theta
		lam.Plies = plies

		t0 := time.Now()
		clt, err := composites.EvaluateCLT(lam)
		if err != nil {
			b.Fatalf("EvaluateCLT: %v", err)
		}
		str, err := composites.EvaluateStrength(lam, load)
		if err != nil {
			b.Fatalf("EvaluateStrength: %v", err)
		}
		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		samples = append(samples, elapsedMs)
		if clt.ExGPa <= 0 || str.MinTsaiWuRF <= 0 {
			b.Fatalf("unexpected CLT/Tsai-Wu result: Ex=%g RF=%g", clt.ExGPa, str.MinTsaiWuRF)
		}
	}
	b.StopTimer()
	reportKinematicsPercentiles(b, samples)
}

func TestApplyMeshParityZeroDrift(t *testing.T) {
	box := makeBenchBoxMesh(math3d.Vec3{X: 1, Y: 2, Z: -0.5}, math3d.Vec3{X: 2.5, Y: 4.0, Z: 0.3}, 7)
	xf, err := controlmesh.ComputeHingeTransform(
		math3d.Vec3{X: 1.2, Y: 2.0, Z: 0.0},
		math3d.Vec3{X: 2.1, Y: 4.0, Z: 0.25},
		math3d.Vec3{X: 1, Y: 0, Z: 0},
		math3d.Vec3{X: 0, Y: 0, Z: 1},
		controlmesh.SurfaceFlap,
		32.5,
		0.18,
		5.0,
	)
	if err != nil {
		t.Fatalf("ComputeHingeTransform: %v", err)
	}
	out, err := xf.ApplyMesh(box)
	if err != nil {
		t.Fatalf("ApplyMesh: %v", err)
	}
	for i, v := range box.Vertices {
		want := xf.ApplyPoint(v)
		got := out.Vertices[i]
		if got.Sub(want).Norm() > 1e-12 {
			t.Fatalf("vertex %d drift: got %v want %v", i, got, want)
		}
	}
}
