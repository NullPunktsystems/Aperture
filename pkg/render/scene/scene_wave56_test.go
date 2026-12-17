package scene

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/wake"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/controlmesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	geommesh "github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func testWave56Aircraft() *model.AircraftModel {
	return &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fus_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2},
						{StationX: 2.0, Width: 1.2, Height: 1.2},
						{StationX: 6.0, Width: 1.2, Height: 1.2},
						{StationX: 9.0, Width: 0.2, Height: 0.2},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0},
						{SpanY: 5.0, Chord: 1.0},
					},
				},
			},
		},
	}
}

func testFullWave56Input(t *testing.T) Wave56OverlayInput {
	t.Helper()
	ac := testWave56Aircraft()

	// 1. Wake buffers (#143)
	lines := []wake.Streamline{
		{
			Points: []math3d.Vec3{
				{X: 3.5, Y: 1.0, Z: 0.0},
				{X: 5.5, Y: 1.05, Z: -0.08},
				{X: 8.0, Y: 1.12, Z: -0.15},
			},
			SpeedMS: []float64{10.0, 20.0, 30.0},
		},
		{
			Points: []math3d.Vec3{
				{X: 3.5, Y: -1.0, Z: 0.0},
				{X: 5.5, Y: -1.05, Z: -0.08},
				{X: 8.0, Y: -1.12, Z: -0.15},
			},
			SpeedMS: []float64{12.0, 22.0, 32.0},
		},
	}
	wb := wake.BuildVulkanBuffers(lines, wake.RibbonConfig{HalfWidthM: 0.06})
	vs := &VortexSheet{
		Positions: []float32{
			4, -1, 0, 4, 1, 0, 6, 1, -0.1, 6, -1, -0.1,
		},
		Gamma: []float32{0.5, 0.5, 0.5, 0.5},
		Quads: []uint32{0, 1, 2, 3},
	}

	// 2. ControlMesh (#163)
	ew, err := component.EvaluateWing(ac.Geometry.Wings[0], 0)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	ctrlSurfs, err := controlmesh.BuildWingControlPair(ew, controlmesh.ControlSurfaceSpec3D{
		ID:            "flap_1",
		Name:          "Main Flap",
		Kind:          controlmesh.SurfaceFlap,
		EtaIn:         0.15,
		EtaOut:        0.55,
		ChordRatio:    0.25,
		DeflectionDeg: 25.0,
	}, 25.0, 25.0, 7001)
	if err != nil {
		t.Fatalf("BuildWingControlPair: %v", err)
	}

	// 3. Kinematics (#164-#167)
	mech := &geomkin.MechanismState{
		SweepAngleDeg: 30.0,
		WingFoldDeg:   15.0,
		Stowage: geomkin.StowageBox{
			BBox:     math3d.BBox3{Min: math3d.Vec3{X: 0, Y: -2, Z: -1}, Max: math3d.Vec3{X: 9, Y: 2, Z: 2}},
			VolumeM3: 108.0,
		},
		HasWingGeometry: true,
		WingGeometry: geomkin.TransformedWingGeometry{
			VLMMesh: &geommesh.VLMMesh{
				Panels: []geommesh.VLMPanel{
					{
						ID: 1,
						P0: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
						P1: math3d.Vec3{X: 3.5, Y: 2.0, Z: 0.1},
						P2: math3d.Vec3{X: 4.5, Y: 2.0, Z: 0.1},
						P3: math3d.Vec3{X: 5.0, Y: 0.0, Z: 0.0},
					},
				},
			},
		},
		PropStates: []geomkin.FoldingPropState{
			{
				ID:        "prop_fold_1",
				BoundsCAD: math3d.BBox3{Min: math3d.Vec3{X: -0.2, Y: -0.5, Z: -0.5}, Max: math3d.Vec3{X: 0.2, Y: 0.5, Z: 0.5}},
				BladeTipPointsCAD: []math3d.Vec3{
					{X: 0.0, Y: 0.45, Z: 0.0},
					{X: 0.0, Y: -0.45, Z: 0.0},
				},
			},
		},
		JointPoses: map[string]geomkin.JointPose{
			"joint_b": {JointID: "joint_b", World: geomkin.Transform{Rotation: math3d.Identity3(), Translation: math3d.Vec3{X: 3.2, Y: 1.5, Z: 0.0}}},
			"joint_a": {JointID: "joint_a", World: geomkin.Transform{Rotation: math3d.Identity3(), Translation: math3d.Vec3{X: 3.2, Y: -1.5, Z: 0.0}}},
		},
	}
	wrench := &geomkin.PropulsorWrench{
		ID:            "tvc_1",
		NozzlePosCAD:  math3d.Vec3{X: 8.8, Y: 0.0, Z: 0.0},
		ThrustUnitCAD: math3d.Vec3{X: -0.95, Y: 0.0, Z: 0.31},
	}

	// 4. Landing Gear (#171)
	gcfg := gear.DefaultTricycleConfig()

	// 5. Intakes (#172)
	inSpec := intake.DefaultPitotIntake()
	sdSpec := intake.DefaultSDuctSpec()
	nzSpec := intake.DefaultConvergentNozzle()

	// 6. Wingbox & Fuselage Tanks (#174)
	wbTank := tanks.WingboxTankSpec{
		ID:            "wb_main",
		EtaIn:         0.15,
		EtaOut:        0.70,
		FrontSparFrac: 0.20,
		RearSparFrac:  0.65,
	}
	fusTank := tanks.FuselageTankSpec{
		ID:       "fus_center",
		XStart:   2.5,
		XEnd:     5.5,
		FloorZ:   -0.4,
		CeilingZ: 0.3,
	}

	// 7. FOV Cones (#180)
	cockpit := &fov.CockpitConfig{
		DesignEyePointCAD:   math3d.Vec3{X: 2.2, Y: 0.0, Z: 0.65},
		TargetDownVisionDeg: 17.0,
	}
	sensors := []fov.SensorFOVConfig{
		{
			ID:        "eo_rect",
			OriginCAD: math3d.Vec3{X: 1.5, Y: 0.0, Z: -0.5},
			Shape:     fov.FOVRectangular,
			PanDeg:    0,
			TiltDeg:   -25,
			HFOVDeg:   60,
			VFOVDeg:   40,
			MaxRangeM: 5.0,
		},
		{
			ID:        "lidar_circ",
			OriginCAD: math3d.Vec3{X: 1.8, Y: 0.0, Z: -0.55},
			Shape:     fov.FOVCircular,
			PanDeg:    15,
			TiltDeg:   -30,
			HFOVDeg:   45,
			MaxRangeM: 4.5,
		},
	}

	// 8. Keep-In / Keep-Out Envelopes (#120)
	envelopes := []*cadimport.ReferenceEnvelope{
		{
			ID:   "env_keepin",
			Name: "Avionics Bay Keep-In",
			Kind: cadimport.EnvelopeKeepIn,
			Bounds: cadimport.Bounds3{
				Min: math3d.Vec3{X: 1.0, Y: -0.3, Z: -0.2},
				Max: math3d.Vec3{X: 2.0, Y: 0.3, Z: 0.2},
			},
		},
		{
			ID:   "env_keepout",
			Name: "Rotor Keep-Out",
			Kind: cadimport.EnvelopeKeepOut,
			Triangles: []cadimport.Triangle{
				{
					A: math3d.Vec3{X: 4.0, Y: 0.0, Z: 0.5},
					B: math3d.Vec3{X: 4.5, Y: 0.5, Z: 0.5},
					C: math3d.Vec3{X: 4.0, Y: 0.5, Z: 1.0},
				},
			},
		},
	}

	// Stage 2 extension slots
	karmanPM := coremesh.BuildBoxMesh(math3d.Vec3{X: 2.8, Y: -0.6, Z: -0.2}, math3d.Vec3{X: 4.2, Y: 0.6, Z: 0.2}, 9001, 1)
	l3Overlay := &AeroOverlay{Channel: ChannelCp, PerPanel: true, Values: []float32{-0.4, 0.2}, MinVal: -0.4, MaxVal: 0.2}

	return Wave56OverlayInput{
		WakeBuffers:       &wb,
		VortexSheet:       vs,
		DeflectedSurfaces: ctrlSurfs,
		HighLiftDevices: []highlift.DeviceSpec{
			{ID: "hl_flap", Kind: highlift.Fowler, EtaIn: 0.15, EtaOut: 0.55, ChordRatio: 0.25, DeflectionDeg: 20},
		},
		Aircraft:        ac,
		Mechanism:       mech,
		TiltWrench:      wrench,
		GearConfig:      &gcfg,
		GearDeployFrac:  1.0,
		GearDeploySet:   true,
		Intakes:         []intake.IntakeSpec{inSpec},
		SDucts:          []intake.SDuctSpec{sdSpec},
		Nozzles:         []intake.NozzleSpec{nzSpec},
		WingboxTanks:    []tanks.WingboxTankSpec{wbTank},
		FuselageTanks:   []tanks.FuselageTankSpec{fusTank},
		CockpitFOV:      cockpit,
		SensorFOVs:      sensors,
		Envelopes:       envelopes,
		KarmanPanelMesh: karmanPM,
		L3CpOverlay:     l3Overlay,
		DiffGhostModel:  ac,
	}
}

func assertOutputsIdentical(t *testing.T, a, b Wave56OverlayOutput) {
	t.Helper()
	if len(a.MovingParts) != len(b.MovingParts) {
		t.Fatalf("MovingParts len mismatch: %d vs %d", len(a.MovingParts), len(b.MovingParts))
	}
	for i := range a.MovingParts {
		pa, pb := a.MovingParts[i], b.MovingParts[i]
		if pa.Role != pb.Role || pa.Color != pb.Color || pa.Deflected != pb.Deflected || pa.External != pb.External {
			t.Fatalf("part[%d] metadata mismatch: %+v vs %+v", i, pa, pb)
		}
		if len(pa.Mesh.Positions) != len(pb.Mesh.Positions) || len(pa.Mesh.Indices) != len(pb.Mesh.Indices) {
			t.Fatalf("part[%d] (%s) buffer len mismatch", i, pa.Role)
		}
		for j := range pa.Mesh.Positions {
			if math.Float32bits(pa.Mesh.Positions[j]) != math.Float32bits(pb.Mesh.Positions[j]) {
				t.Fatalf("part[%d] (%s) position[%d] non-deterministic: %v vs %v", i, pa.Role, j, pa.Mesh.Positions[j], pb.Mesh.Positions[j])
			}
		}
		for j := range pa.Mesh.Indices {
			if pa.Mesh.Indices[j] != pb.Mesh.Indices[j] {
				t.Fatalf("part[%d] (%s) index[%d] non-deterministic: %d vs %d", i, pa.Role, j, pa.Mesh.Indices[j], pb.Mesh.Indices[j])
			}
		}
	}
}

func TestWave56Overlays_ToggleOffZeroTrianglesAndZeroAllocs(t *testing.T) {
	in := testFullWave56Input(t)
	in.Toggles = Wave56OverlayToggles{} // All off

	ov := BuildWave56SceneOverlays(in)
	if !ov.IsEmpty() {
		t.Fatalf("expected empty overlay when all toggles off, got %+v", ov)
	}
	if got := ov.TotalTriangles(); got != 0 {
		t.Fatalf("expected 0 triangles when toggles off, got %d", got)
	}
	if ov.Streamlines != nil || ov.VortexSheet != nil || ov.Ghost != nil || ov.Aero != nil {
		t.Fatalf("expected nil streamline/vortex/ghost/aero when toggles off")
	}

	base := &Scene{Primary: &MeshBuffer{}}
	if composed := ApplyWave56Overlays(base, ov); composed != base {
		t.Fatalf("expected ApplyWave56Overlays to return base pointer unchanged when empty")
	}

	allocs := testing.AllocsPerRun(50, func() {
		_ = BuildWave56SceneOverlays(in)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs/run when toggles off, got %.1f", allocs)
	}
}

func TestWave56Overlays_AllEightTypesDeterministic(t *testing.T) {
	baseIn := testFullWave56Input(t)

	cases := []struct {
		name     string
		toggles  Wave56OverlayToggles
		wantRole string
		wantSL   bool
		wantVS   bool
	}{
		{name: "wake_streamlines", toggles: Wave56OverlayToggles{ShowWakeStreamlines: true}, wantRole: "w8_wake_ribbon", wantSL: true, wantVS: true},
		{name: "controlmesh", toggles: Wave56OverlayToggles{ShowControlMesh: true}, wantRole: "w8_controlmesh_flap"},
		{name: "kinematics", toggles: Wave56OverlayToggles{ShowKinematics: true}, wantRole: "w8_kinematics_joints"},
		{name: "landing_gear", toggles: Wave56OverlayToggles{ShowLandingGear: true}, wantRole: "w8_landing_gear"},
		{name: "intake_lofts", toggles: Wave56OverlayToggles{ShowIntakes: true}, wantRole: "w8_intake_shell"},
		{name: "wingbox_tanks", toggles: Wave56OverlayToggles{ShowWingboxTanks: true}, wantRole: "w8_tank_conformal"},
		{name: "fov_cones", toggles: Wave56OverlayToggles{ShowFOVCones: true}, wantRole: "w8_fov_sensor"},
		{name: "envelopes", toggles: Wave56OverlayToggles{ShowEnvelopes: true}, wantRole: "w8_envelope_keepin"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := baseIn
			in.Toggles = tc.toggles

			out1 := BuildWave56SceneOverlays(in)
			out2 := BuildWave56SceneOverlays(in)
			assertOutputsIdentical(t, out1, out2)

			if out1.TotalTriangles() == 0 {
				t.Fatalf("%s: expected >0 triangles", tc.name)
			}
			if tc.wantSL && (out1.Streamlines == nil || len(out1.Streamlines.Offsets) < 2) {
				t.Fatalf("%s: expected Streamlines populated", tc.name)
			}
			if tc.wantVS && out1.VortexSheet == nil {
				t.Fatalf("%s: expected VortexSheet populated", tc.name)
			}
			foundRole := false
			for _, mp := range out1.MovingParts {
				if mp.Role == tc.wantRole {
					foundRole = true
					break
				}
			}
			if !foundRole {
				t.Fatalf("%s: expected role %q in MovingParts", tc.name, tc.wantRole)
			}
		})
	}
}

func TestWave56Overlays_Stage2ExtensionSlotsAndApplyImmutability(t *testing.T) {
	in := testFullWave56Input(t)
	in.Toggles = Wave56OverlayToggles{
		ShowKarmanFairing: true,
		ShowL3CpOverlay:   true,
		ShowDiffGhost:     true,
	}

	ov := BuildWave56SceneOverlays(in)
	if ov.Ghost == nil || ov.Ghost.TriangleCount() == 0 {
		t.Fatalf("expected DiffGhost mesh populated")
	}
	if ov.Aero == nil || ov.Aero.Channel != ChannelCp {
		t.Fatalf("expected L3CpOverlay populated")
	}
	if len(ov.MovingParts) != 1 || ov.MovingParts[0].Role != "w8_karman_fairing" {
		t.Fatalf("expected w8_karman_fairing part, got %+v", ov.MovingParts)
	}

	base := &Scene{
		Primary:     BuildAircraftPreviewMesh(in.Aircraft),
		MovingParts: []MovingPartMesh{{Role: "existing_part"}},
	}
	composed := ApplyWave56Overlays(base, ov)
	if composed == base {
		t.Fatalf("expected new Scene copy when overlay is non-empty")
	}
	if len(base.MovingParts) != 1 {
		t.Fatalf("ApplyWave56Overlays mutated base.MovingParts")
	}
	if len(composed.MovingParts) != 2 || composed.Ghost == nil || composed.Aero == nil {
		t.Fatalf("expected composed scene to include extension overlays")
	}
}

func TestWave56Overlays_ConcurrentRaceSafety(t *testing.T) {
	in := testFullWave56Input(t)
	in.Toggles = Wave56OverlayToggles{
		ShowWakeStreamlines: true,
		ShowControlMesh:     true,
		ShowKinematics:      true,
		ShowLandingGear:     true,
		ShowIntakes:         true,
		ShowWingboxTanks:    true,
		ShowFOVCones:        true,
		ShowEnvelopes:       true,
	}
	base := &Scene{Primary: BuildAircraftPreviewMesh(in.Aircraft)}

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 4; i++ {
				ov := BuildWave56SceneOverlays(in)
				sc := ApplyWave56Overlays(base, ov)
				if sc == nil || len(sc.MovingParts) == 0 {
					t.Errorf("concurrent build returned empty scene")
				}
			}
		}()
	}
	wg.Wait()
}
