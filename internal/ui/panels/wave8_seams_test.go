package panels

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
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

	// Verify OnSceneDirty callbacks bump Wave56DirtyRevision & SceneVersion.
	w5Aero := reg["wave5_aero"].(*Wave5AeroPanel)
	eqPanel := reg["equations_dag"].(*EquationsPanel)
	diffPanel := reg["diff_script_mc"].(*DiffScriptMCPanel)
	safetyPanel := reg["safety_acoustics"].(*SafetyAcousticsPanel)

	for name, cb := range map[string]func(){
		"wave5_aero":       w5Aero.OnSceneDirty,
		"equations_dag":    eqPanel.OnSceneDirty,
		"diff_script_mc":   diffPanel.OnSceneDirty,
		"safety_acoustics": safetyPanel.OnSceneDirty,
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

	// Verify SafetyAcousticsPanel ShowFOVCones hook activates 3D FOV cones in ViewportPanel.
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
	safetyPanel.SetShowFOVCones(true)
	base := ctrl.Scene()
	sc, ch := vp.applyWave56SceneOverlays(base)
	if !ch || sc == nil || len(sc.MovingParts) <= len(base.MovingParts) {
		t.Fatalf("expected SafetyAcousticsPanel ShowFOVCones hook to emit 3D FOV cone mesh")
	}

	// Verify DiffScriptMCPanel GhostOverlayEnabled hook activates Scene.Ghost in ViewportPanel.
	diffPanel.SetGhostOverlayEnabled(true)
	scGhost, _ := vp.applyWave56SceneOverlays(ctrl.Scene())
	if diffPanel.GhostModel() != nil && (scGhost == nil || scGhost.Ghost == nil) {
		t.Fatalf("expected DiffScriptMCPanel GhostOverlay hook to populate Scene.Ghost")
	}
}
