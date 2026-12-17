package panels

import (
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestViewportWave56_RebuildSceneRefreshAndIdleCache(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	vp := newViewportPanel(ctrl)
	defer vp.Close()

	// Populate Wave 6 configs on controller so active overlays generate real meshes.
	gcfg := gear.DefaultTricycleConfig()
	ctrl.SetWave6LandingGearConfig(&gcfg)
	ctrl.SetWave6IntakesConfig(app.Wave6IntakesBundle{
		Intakes: []intake.IntakeSpec{intake.DefaultPitotIntake()},
		Nozzles: []intake.NozzleSpec{intake.DefaultConvergentNozzle()},
	})
	ctrl.SetWave6FOVConfig(app.Wave6FOVBundle{
		Sensors: []fov.SensorFOVConfig{
			{
				ID:        "cam_1",
				OriginCAD: math3d.Vec3{X: 1.0, Y: 0.0, Z: -0.4},
				Shape:     fov.FOVRectangular,
				HFOVDeg:   50,
				VFOVDeg:   35,
				MaxRangeM: 4.0,
			},
		},
	})
	ctrl.AddReferenceEnvelope(&cadimport.ReferenceEnvelope{
		ID:   "env_1",
		Name: "KeepIn Bay",
		Kind: cadimport.EnvelopeKeepIn,
		Bounds: cadimport.Bounds3{
			Min: math3d.Vec3{X: 1.0, Y: -0.3, Z: -0.2},
			Max: math3d.Vec3{X: 2.0, Y: 0.3, Z: 0.2},
		},
	})

	// 1. Default inactive: returns base unchanged and empty badge summary.
	base := ctrl.Scene()
	if base == nil {
		t.Fatal("expected non-nil initial Scene")
	}
	sc0, ch0 := vp.applyWave56SceneOverlays(base)
	if sc0 != base || ch0 {
		t.Fatalf("expected unchanged base scene when all toggles off")
	}
	if sum := vp.activeWave56OverlaySummary(); sum != "" {
		t.Fatalf("expected empty summary when inactive, got %q", sum)
	}

	// 2. Enabling toggles triggers RebuildScene() and bumps SceneVersion & Wave56DirtyRevision.
	verBefore := ctrl.SceneVersion()
	revBefore := Wave56DirtyRevision(ctrl)
	vp.SetWave56Toggles(scene.Wave56OverlayToggles{
		ShowLandingGear: true,
		ShowIntakes:     true,
		ShowFOVCones:    true,
		ShowEnvelopes:   true,
	})
	if ctrl.SceneVersion() <= verBefore {
		t.Fatalf("expected SetWave56Toggles to trigger RebuildScene() and bump SceneVersion (%d -> %d)", verBefore, ctrl.SceneVersion())
	}
	if Wave56DirtyRevision(ctrl) <= revBefore {
		t.Fatalf("expected Wave56DirtyRevision to bump")
	}

	// 3. First apply composes Wave 5-6 MovingParts; second idle apply hits cache (same pointer, changed == false).
	base2 := ctrl.Scene()
	sc1, ch1 := vp.applyWave56SceneOverlays(base2)
	if !ch1 || sc1 == base2 {
		t.Fatalf("expected composed scene on first active apply")
	}
	if len(sc1.MovingParts) <= len(base2.MovingParts) {
		t.Fatalf("expected Wave 5-6 MovingParts appended (%d vs %d)", len(sc1.MovingParts), len(base2.MovingParts))
	}
	sc2, ch2 := vp.applyWave56SceneOverlays(base2)
	if ch2 || sc2 != sc1 {
		t.Fatalf("expected idle frame cache hit returning identical pointer with changed=false")
	}
	if sum := vp.activeWave56OverlaySummary(); sum == "" {
		t.Fatalf("expected non-empty active overlay summary")
	}

	// 4. NotifyWave56SceneDirty triggers RebuildScene() and invalidates cache.
	verBeforeDirty := ctrl.SceneVersion()
	vp.NotifyWave56SceneDirty()
	if ctrl.SceneVersion() <= verBeforeDirty {
		t.Fatalf("expected NotifyWave56SceneDirty to trigger RebuildScene()")
	}

	// 5. Toggle back off clears overlays cleanly.
	vp.SetWave56Toggles(scene.Wave56OverlayToggles{})
	base3 := ctrl.Scene()
	sc3, ch3 := vp.applyWave56SceneOverlays(base3)
	if !ch3 || sc3 != base3 {
		t.Fatalf("expected transition back to base scene when toggles disabled")
	}
}

func TestViewportWave56_Stage2HooksAndRaceSafety(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	vp := newViewportPanel(ctrl)
	defer vp.Close()

	karmanBox := coremesh.BuildBoxMesh(math3d.Vec3{X: 2.0, Y: -0.5, Z: -0.2}, math3d.Vec3{X: 3.5, Y: 0.5, Z: 0.2}, 9100, 1)
	l3Ov := &scene.AeroOverlay{Channel: scene.ChannelCp, PerPanel: true, Values: []float32{-0.5, 0.3}, MinVal: -0.5, MaxVal: 0.3}
	ghostMesh := scene.BuildAircraftPreviewMesh(ctrl.Store.Snapshot())

	vp.RegisterWave56Hooks(Wave56SceneHooks{
		KarmanPanelMesh: func() *coremesh.PanelMesh { return karmanBox },
		L3CpOverlay:     func(_ *scene.MeshBuffer) *scene.AeroOverlay { return l3Ov },
		DiffGhostMesh:   func() *scene.MeshBuffer { return ghostMesh },
	})
	vp.SetWave56Toggles(scene.Wave56OverlayToggles{
		ShowKarmanFairing: true,
		ShowL3CpOverlay:   true,
		ShowDiffGhost:     true,
	})

	sc, ch := vp.applyWave56SceneOverlays(ctrl.Scene())
	if !ch || sc == nil {
		t.Fatalf("expected Stage 2 hooks to compose cleanly")
	}
	if sc.Ghost != ghostMesh {
		t.Fatalf("expected DiffGhostMesh hook applied to Scene.Ghost")
	}
	if sc.Aero != l3Ov {
		t.Fatalf("expected L3CpOverlay hook applied to Scene.Aero")
	}
	foundFairing := false
	for _, mp := range sc.MovingParts {
		if mp.Role == "w8_karman_fairing" {
			foundFairing = true
			break
		}
	}
	if !foundFairing {
		t.Fatalf("expected w8_karman_fairing in MovingParts")
	}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				if id%2 == 0 {
					NotifyViewportWave56Dirty(ctrl)
				} else {
					_, _ = vp.applyWave56SceneOverlays(ctrl.Scene())
				}
			}
		}(i)
	}
	wg.Wait()
}
