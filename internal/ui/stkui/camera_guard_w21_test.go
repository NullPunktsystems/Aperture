package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func TestWave21_CameraGuardSanitizeAndReset(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", true, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()

	// Corrupt camera with NaN/Inf/extreme values.
	ctrl.Camera.FOVDeg = math.NaN()
	ctrl.Camera.Distance = math.Inf(1)
	ctrl.Camera.OrthoHalfH = -999.0
	ctrl.Camera.Target = math3d.Vec3{X: math.NaN(), Y: math.Inf(-1), Z: math.NaN()}
	ctrl.Camera.YawRad = math.NaN()
	ctrl.Camera.PitchRad = 9.0
	ctrl.Camera.OffsetX = math.NaN()
	ctrl.Camera.OffsetY = 5.0
	ctrl.Camera.Near = -1
	ctrl.Camera.Far = 0

	sh.sanitizeCameraState(0, 0)

	if !isFiniteFloat(ctrl.Camera.FOVDeg) || ctrl.Camera.FOVDeg < 15.0 || ctrl.Camera.FOVDeg > 75.0 {
		t.Fatalf("expected sanitized FOVDeg in [15,75], got %v", ctrl.Camera.FOVDeg)
	}
	if !isFiniteFloat(ctrl.Camera.Distance) || ctrl.Camera.Distance < camMinDistance || ctrl.Camera.Distance > camMaxDistance {
		t.Fatalf("expected sanitized Distance in [%v,%v], got %v", camMinDistance, camMaxDistance, ctrl.Camera.Distance)
	}
	if !isFiniteFloat(ctrl.Camera.OrthoHalfH) || ctrl.Camera.OrthoHalfH < camMinOrthoHalfH || ctrl.Camera.OrthoHalfH > camMaxOrthoHalfH {
		t.Fatalf("expected sanitized OrthoHalfH in [%v,%v], got %v", camMinOrthoHalfH, camMaxOrthoHalfH, ctrl.Camera.OrthoHalfH)
	}
	if !isFiniteVec3(ctrl.Camera.Target) {
		t.Fatalf("expected finite Target, got %+v", ctrl.Camera.Target)
	}
	if !isFiniteFloat(ctrl.Camera.YawRad) || !isFiniteFloat(ctrl.Camera.PitchRad) {
		t.Fatalf("expected finite Yaw/Pitch, got yaw=%v pitch=%v", ctrl.Camera.YawRad, ctrl.Camera.PitchRad)
	}

	// Clamp extreme finite FOV and degenerate aspect ratio.
	ctrl.Camera.FOVDeg = 140.0
	sh.sanitizeCameraState(4000, 10)
	if ctrl.Camera.FOVDeg < 15.0 || ctrl.Camera.FOVDeg > 75.0 {
		t.Fatalf("expected clamped FOVDeg in [15,75] under extreme aspect, got %v", ctrl.Camera.FOVDeg)
	}
	ctrl.Camera.FOVDeg = 3.0
	sh.sanitizeCameraState(1280, 720)
	if ctrl.Camera.FOVDeg != 15.0 {
		t.Fatalf("expected min FOV clamp 15.0, got %v", ctrl.Camera.FOVDeg)
	}

	// Toggle projection Perspective <-> Orthographic cleanly without NaN/extreme scale.
	ctrl.Camera.Proj = camera.Perspective
	ctrl.Camera.FOVDeg = 45.0
	ctrl.Camera.Distance = 20.0
	sh.toggleCameraProjection()
	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatalf("expected Orthographic after first toggle, got %v", ctrl.Camera.Proj)
	}
	if !isFiniteFloat(ctrl.Camera.OrthoHalfH) || ctrl.Camera.OrthoHalfH < camMinOrthoHalfH || ctrl.Camera.OrthoHalfH > camMaxOrthoHalfH {
		t.Fatalf("invalid OrthoHalfH after toggle: %v", ctrl.Camera.OrthoHalfH)
	}
	sh.toggleCameraProjection()
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatalf("expected Perspective after second toggle, got %v", ctrl.Camera.Proj)
	}
	if !isFiniteFloat(ctrl.Camera.Distance) || math.Abs(ctrl.Camera.Distance-20.0) > 1e-6 {
		t.Fatalf("expected round-trip Distance ~20.0, got %v", ctrl.Camera.Distance)
	}

	// Reset camera cleanly after orthographic snap + NaN corruption.
	ctrl.Camera.Snap(camera.PresetTop)
	ctrl.Camera.FOVDeg = math.NaN()
	ctrl.Camera.Distance = math.NaN()
	sh.resetCameraClean()
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatalf("expected resetCameraClean to restore Perspective, got %v", ctrl.Camera.Proj)
	}
	if ctrl.Camera.FOVDeg != 45.0 {
		t.Fatalf("expected resetCameraClean FOVDeg=45.0, got %v", ctrl.Camera.FOVDeg)
	}
	if !isFiniteFloat(ctrl.Camera.Distance) || !isFiniteVec3(ctrl.Camera.Target) {
		t.Fatalf("expected finite Distance/Target after reset, got dist=%v target=%+v", ctrl.Camera.Distance, ctrl.Camera.Target)
	}
}

func TestWave21_CameraGuardHUDLabelsAndActions(t *testing.T) {
	ctrl, err := uiapp.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()

	sh, err := NewShell(ctrl, "", true, nil)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	defer sh.Close()

	st := stk.State{}
	ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)

	cases := []struct {
		name     string
		setup    func()
		wantProj string
		wantView string
	}{
		{
			name:     "iso",
			setup:    func() { ctrl.Camera.Snap(camera.PresetIso) },
			wantProj: "PERSP",
			wantView: "ISO",
		},
		{
			name:     "top",
			setup:    func() { ctrl.Camera.Snap(camera.PresetTop) },
			wantProj: "ORTHO",
			wantView: "TOP",
		},
		{
			name:     "front",
			setup:    func() { ctrl.Camera.Snap(camera.PresetFront) },
			wantProj: "ORTHO",
			wantView: "FRONT",
		},
		{
			name:     "back",
			setup:    func() { ctrl.Camera.Snap(camera.PresetRear) },
			wantProj: "ORTHO",
			wantView: "BACK",
		},
		{
			name:     "side",
			setup:    func() { ctrl.Camera.Snap(camera.PresetRight) },
			wantProj: "ORTHO",
			wantView: "SIDE",
		},
		{
			name: "free",
			setup: func() {
				ctrl.Camera.Proj = camera.Perspective
				ctrl.Camera.YawRad = 0.75
				ctrl.Camera.PitchRad = 0.31
			},
			wantProj: "PERSP",
			wantView: "FREE",
		},
		{
			name: "quad",
			setup: func() {
				ctrl.SetViewportLayoutMode(uiapp.ViewModeQuadCAD)
				ctrl.Camera.Proj = camera.Perspective
			},
			wantProj: "PERSP",
			wantView: "QUAD",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl.SetViewportLayoutMode(uiapp.ViewModeSingle)
			tc.setup()
			sh.syncCameraGuardState(st)
			if got := st["camProjLabel"]; got != tc.wantProj {
				t.Fatalf("camProjLabel = %v, want %q", got, tc.wantProj)
			}
			if got := st["camViewLabel"]; got != tc.wantView {
				t.Fatalf("camViewLabel = %v, want %q", got, tc.wantView)
			}
		})
	}

	// Verify registerCameraGuardActions wires both actions cleanly.
	acts := stk.Actions{}
	sh.registerCameraGuardActions(acts)
	if acts["cam_toggle_proj"] == nil || acts["cam_reset"] == nil {
		t.Fatalf("expected cam_toggle_proj and cam_reset to be registered")
	}
	ctrl.Camera.Proj = camera.Perspective
	acts["cam_toggle_proj"](stk.Event{Action: "cam_toggle_proj"})
	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatalf("cam_toggle_proj action did not toggle to Orthographic")
	}
	acts["cam_reset"](stk.Event{Action: "cam_reset"})
	if ctrl.Camera.Proj != camera.Perspective || ctrl.Camera.FOVDeg != 45.0 {
		t.Fatalf("cam_reset action did not restore clean Perspective camera (proj=%v fov=%v)", ctrl.Camera.Proj, ctrl.Camera.FOVDeg)
	}
}
