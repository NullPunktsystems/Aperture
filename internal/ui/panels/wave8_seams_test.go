package panels

import (
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
)

func TestWave8Seams_RegistryAndViewportHooks(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	reg := NewRegistry(ctrl)
	vp, ok := reg["viewport"].(*ViewportPanel)
	if !ok || vp == nil {
		t.Fatal("missing viewport panel in registry")
	}
	defer vp.Close()

	wantIDs := []dock.PanelID{
		"wave5_aero",
		"equations_dag",
		"diff_script_mc",
		"gear_intake",
		"safety_acoustics",
	}
	for _, id := range wantIDs {
		p, exists := reg[id]
		if !exists || p == nil {
			t.Fatalf("expected Wave 8 panel %q registered in NewRegistry", id)
		}
		if p.ID() != id {
			t.Fatalf("panel %q reported mismatched ID()=%q", id, p.ID())
		}
	}

	// Verify OnSceneDirty callbacks bump Wave56DirtyRevision across Wave 6 & Wave 8 panels.
	w5Aero := reg["wave5_aero"].(*Wave5AeroPanel)
	eqPanel := reg["equations_dag"].(*EquationsPanel)
	diffPanel := reg["diff_script_mc"].(*DiffScriptMCPanel)
	safetyPanel := reg["safety_acoustics"].(*SafetyAcousticsPanel)
	highLiftPanel := reg["high_lift"].(*HighLiftPanel)
	kinPanel := reg["kinematics"].(*KinematicsPanel)
	gearPanel := reg["gear_intake"].(*GearIntakePanel)
	compPanel := reg["composites"].(*CompositesPanel)

	for name, cb := range map[string]func(){
		"wave5_aero":       w5Aero.OnSceneDirty,
		"equations_dag":    eqPanel.OnSceneDirty,
		"diff_script_mc":   diffPanel.OnSceneDirty,
		"safety_acoustics": safetyPanel.OnSceneDirty,
		"high_lift":        highLiftPanel.OnSceneDirty,
		"kinematics":       kinPanel.OnSceneDirty,
		"gear_intake":      gearPanel.OnSceneDirty,
		"composites":       compPanel.OnSceneDirty,
	} {
		if cb == nil {
			t.Fatalf("expected %s.OnSceneDirty to be wired by RegisterWave8Panels", name)
		}
		revBefore := Wave56DirtyRevision(ctrl)
		cb()
		if Wave56DirtyRevision(ctrl) <= revBefore {
			t.Fatalf("expected %s.OnSceneDirty to bump Wave56DirtyRevision", name)
		}
	}

	// Verify all 5 Blocker-1 Wave 5-6 overlays toggle via production panel setters and emit 3D meshes.
	gcfg := gear.DefaultTricycleConfig()
	ctrl.SetWave6LandingGearConfig(&gcfg)
	ctrl.SetWave6IntakesConfig(app.Wave6IntakesBundle{
		Intakes: []intake.IntakeSpec{intake.DefaultPitotIntake()},
		Nozzles: []intake.NozzleSpec{intake.DefaultConvergentNozzle()},
	})
	ctrl.SetWave6KinematicsConfig(app.Wave6KinematicsBundle{
		Propulsors: []geomkin.VectoringPropulsor{
			{ID: "tvc_main", PivotCAD: math3d.Vec3{X: 8.0, Y: 0, Z: 0}, NozzleOffsetCAD: math3d.Vec3{X: 0.4, Y: 0, Z: 0}},
		},
	})
	ctrl.SetWave6TanksConfig(app.Wave6TanksBundle{
		Wingbox: []tanks.WingboxTankSpec{{ID: "wb_1", EtaIn: 0.15, EtaOut: 0.70, FrontSparFrac: 0.20, RearSparFrac: 0.65}},
	})
	ctrl.SetWave6FOVConfig(app.Wave6FOVBundle{
		Sensors: []fov.SensorFOVConfig{
			{
				ID:        "gimbal_w8",
				OriginCAD: math3d.Vec3{X: 1.4, Y: 0.0, Z: -0.45},
				Shape:     fov.FOVCircular,
				HFOVDeg:   40,
				MaxRangeM: 4.0,
			},
		},
	})

	highLiftPanel.Recompute()
	highLiftPanel.SetShowControlMesh(true)
	kinPanel.SetShowKinematics(true)
	gearPanel.SetShowLandingGear(true)
	gearPanel.SetShowIntakes(true)
	compPanel.SetShowWingboxTanks(true)
	safetyPanel.SetShowFOVCones(true)

	base := ctrl.Scene()
	sc, ch := vp.applyWave56SceneOverlays(base)
	if !ch || sc == nil {
		t.Fatal("expected composed scene with all active Wave 5-6 overlays")
	}
	roles := make(map[string]bool)
	for _, mp := range sc.MovingParts {
		roles[mp.Role] = true
	}
	for _, want := range []string{
		"w8_controlmesh_flap",
		"w8_kinematics_propulsor",
		"w8_landing_gear",
		"w8_intake_shell",
		"w8_tank_conformal",
		"w8_fov_sensor",
	} {
		if !roles[want] {
			t.Errorf("expected 3D Vulkan role %q in MovingParts, got roles=%v", want, roles)
		}
	}

	// Verify DiffScriptMCPanel GhostOverlayEnabled hook activates Scene.Ghost in ViewportPanel.
	diffPanel.SetGhostOverlayEnabled(true)
	scGhost, _ := vp.applyWave56SceneOverlays(ctrl.Scene())
	if diffPanel.GhostModel() != nil && (scGhost == nil || scGhost.Ghost == nil) {
		t.Fatalf("expected DiffScriptMCPanel GhostOverlay hook to populate Scene.Ghost")
	}
}

func TestWave8Seams_L3CpOverlayCacheInvalidationAndZeroAllocIdle(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	reg := NewRegistry(ctrl)
	vp := reg["viewport"].(*ViewportPanel)
	defer vp.Close()
	pg := reg["ide_propgrid"].(*IDEPropertyGridPanel)

	// 1. Zero-allocation idle checks on IDEPropertyGridPanel hooks.
	allocsShow := testing.AllocsPerRun(50, func() {
		_ = pg.ShowL3CpOverlay()
		_ = pg.L3CpUpdatedAt()
		_ = pg.ShowKarmanFairings()
	})
	if allocsShow != 0 {
		t.Fatalf("expected 0 allocs/run for idle L3/Karman hooks, got %.1f", allocsShow)
	}

	// 2. Verify L3CpUpdatedAt invalidates wave56OverlayCacheKey and sets hasActiveWave56L3Cp().
	var ts atomic.Int64
	ts.Store(100)
	ov1 := &scene.AeroOverlay{Channel: scene.ChannelCp, PerPanel: true, Values: []float32{-0.4, 0.2}, MinVal: -0.4, MaxVal: 0.2}
	ov2 := &scene.AeroOverlay{Channel: scene.ChannelCp, PerPanel: true, Values: []float32{-0.8, 0.5}, MinVal: -0.8, MaxVal: 0.5}
	vp.RegisterWave56Hooks(Wave56SceneHooks{
		ShowL3CpOverlay: func() bool { return true },
		L3CpUpdatedAt:   func() int64 { return ts.Load() },
		L3CpOverlay: func(_ *scene.MeshBuffer) *scene.AeroOverlay {
			if ts.Load() == 100 {
				return ov1
			}
			return ov2
		},
	})

	base := ctrl.Scene()
	sc1, ch1 := vp.applyWave56SceneOverlays(base)
	if !ch1 || sc1 == nil || sc1.Aero != ov1 || !vp.hasActiveWave56L3Cp() {
		t.Fatalf("expected L3 Cp overlay ov1 active on first apply")
	}
	// Idle frame returns cached scene with changed==false.
	scIdle, chIdle := vp.applyWave56SceneOverlays(base)
	if chIdle || scIdle != sc1 {
		t.Fatalf("expected idle cache hit for L3 Cp overlay")
	}
	// Bumping L3CpUpdatedAt invalidates cache and swaps in ov2.
	ts.Store(200)
	sc2, ch2 := vp.applyWave56SceneOverlays(base)
	if !ch2 || sc2 == nil || sc2.Aero != ov2 || !vp.hasActiveWave56L3Cp() {
		t.Fatalf("expected L3CpUpdatedAt bump to refresh Scene.Aero to ov2")
	}
}
