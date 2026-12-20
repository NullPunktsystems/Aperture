package stkui

import (
	"math"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

const (
	camMinFOVDeg         = 15.0
	camMaxFOVDeg         = 75.0
	camDefaultFOVDeg     = 45.0
	camMinDistance       = 0.12
	camMaxDistance       = 250.0
	camDefaultDistance   = 14.0
	camMinOrthoHalfH     = 0.06
	camMaxOrthoHalfH     = 150.0
	camDefaultOrthoHalfH = 6.5
	camMaxPitchRad       = math.Pi/2 - 1e-4
	camMinAspect         = 0.1
	camMaxAspect         = 10.0
)

func isFiniteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFiniteFloat(v.X) && isFiniteFloat(v.Y) && isFiniteFloat(v.Z)
}

func clampCameraFloat(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func wrapAngleRad(a float64) float64 {
	a = math.Mod(a+math.Pi, 2*math.Pi)
	if a < 0 {
		a += 2 * math.Pi
	}
	return a - math.Pi
}

func angleDiffRad(a, b float64) float64 {
	return wrapAngleRad(a - b)
}

// sanitizeCameraState guards the active viewport camera against NaN/Inf,
// out-of-range FOV/zoom distortion, and degenerate viewport aspect ratios.
func (s *Shell) sanitizeCameraState(physW, physH int) {
	if s == nil || s.ctrl == nil {
		return
	}
	cam := &s.ctrl.Camera

	if !isFiniteFloat(cam.FOVDeg) || cam.FOVDeg <= 0 {
		cam.FOVDeg = camDefaultFOVDeg
	} else {
		cam.FOVDeg = clampCameraFloat(cam.FOVDeg, camMinFOVDeg, camMaxFOVDeg)
	}

	if !isFiniteFloat(cam.Distance) || cam.Distance <= 0 {
		cam.Distance = camDefaultDistance
	} else {
		cam.Distance = clampCameraFloat(cam.Distance, camMinDistance, camMaxDistance)
	}

	if !isFiniteFloat(cam.OrthoHalfH) || cam.OrthoHalfH <= 0 {
		derived := cam.Distance * math.Tan(cam.FOVDeg*math.Pi/360.0)
		if isFiniteFloat(derived) && derived > 0 {
			cam.OrthoHalfH = clampCameraFloat(derived, camMinOrthoHalfH, camMaxOrthoHalfH)
		} else {
			cam.OrthoHalfH = camDefaultOrthoHalfH
		}
	} else {
		cam.OrthoHalfH = clampCameraFloat(cam.OrthoHalfH, camMinOrthoHalfH, camMaxOrthoHalfH)
	}

	if !isFiniteVec3(cam.Target) {
		if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
			cam.Target = sc.Primary.BBox.Center()
		} else {
			cam.Target = math3d.Vec3{}
		}
	}

	if !isFiniteFloat(cam.YawRad) {
		cam.YawRad = -2.30
	} else if math.Abs(cam.YawRad) > 1e4 {
		cam.YawRad = wrapAngleRad(cam.YawRad)
	}

	if !isFiniteFloat(cam.PitchRad) {
		cam.PitchRad = 0.44
	} else {
		cam.PitchRad = clampCameraFloat(cam.PitchRad, -camMaxPitchRad, camMaxPitchRad)
	}

	if !isFiniteFloat(cam.Near) || cam.Near <= 0 {
		cam.Near = 0.05
	}
	if !isFiniteFloat(cam.Far) || cam.Far <= cam.Near+1.0 {
		cam.Far = 5000.0
	}

	if !isFiniteFloat(cam.OffsetX) {
		cam.OffsetX = 0
	} else {
		cam.OffsetX = clampCameraFloat(cam.OffsetX, -0.5, 0.5)
	}
	if !isFiniteFloat(cam.OffsetY) {
		cam.OffsetY = 0
	} else {
		cam.OffsetY = clampCameraFloat(cam.OffsetY, -0.5, 0.5)
	}

	if cam.Proj != camera.Perspective && cam.Proj != camera.Orthographic {
		cam.Proj = camera.Perspective
	}

	if physW > 0 && physH > 0 {
		aspect := float64(physW) / float64(physH)
		if !isFiniteFloat(aspect) || aspect < camMinAspect || aspect > camMaxAspect {
			// Extreme narrow/wide viewport: keep FOV conservative to prevent edge stretching.
			cam.FOVDeg = clampCameraFloat(cam.FOVDeg, camMinFOVDeg, camDefaultFOVDeg)
		}
	}
}

// resetCameraClean restores a distortion-free default Perspective isometric view
// fitted to the active aircraft and marks the camera dirty.
func (s *Shell) resetCameraClean() {
	if s == nil || s.ctrl == nil {
		return
	}
	cam := &s.ctrl.Camera
	cam.FOVDeg = camDefaultFOVDeg
	cam.Near = 0.05
	cam.Far = 5000.0
	cam.OffsetX = 0
	cam.OffsetY = 0
	cam.Snap(camera.PresetIso)
	cam.Proj = camera.Perspective

	if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		cam.FitBBox(sc.Primary.BBox)
		cam.Target = sc.Primary.BBox.Center()
	} else {
		cam.Target = math3d.Vec3{}
		cam.Distance = camDefaultDistance
		cam.OrthoHalfH = camDefaultOrthoHalfH
	}

	s.sanitizeCameraState(0, 0)
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
	s.statusHint = "Camera reset"
}

// toggleCameraProjection switches between Perspective and Orthographic while
// preserving framing scale and guarding against NaN or extreme zoom values.
func (s *Shell) toggleCameraProjection() {
	if s == nil || s.ctrl == nil {
		return
	}
	s.sanitizeCameraState(0, 0)
	cam := &s.ctrl.Camera
	tanHalf := math.Tan(cam.FOVDeg * math.Pi / 360.0)
	if cam.Proj == camera.Perspective {
		cam.OrthoHalfH = clampCameraFloat(cam.Distance*tanHalf, camMinOrthoHalfH, camMaxOrthoHalfH)
		cam.Proj = camera.Orthographic
		s.statusHint = "Camera: Orthographic"
	} else {
		if isFiniteFloat(tanHalf) && tanHalf > 1e-4 {
			cam.Distance = clampCameraFloat(cam.OrthoHalfH/tanHalf, camMinDistance, camMaxDistance)
		}
		cam.Proj = camera.Perspective
		s.statusHint = "Camera: Perspective"
	}
	s.sanitizeCameraState(0, 0)
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
}

// syncCameraGuardState publishes compact projection and view-preset HUD labels
// to the shell status bar state.
func (s *Shell) syncCameraGuardState(st stk.State) {
	if st == nil {
		return
	}
	if s == nil || s.ctrl == nil {
		st["camProjLabel"] = "PERSP"
		st["camViewLabel"] = "ISO"
		return
	}
	cam := s.ctrl.Camera
	if cam.Proj == camera.Orthographic {
		st["camProjLabel"] = "ORTHO"
	} else {
		st["camProjLabel"] = "PERSP"
	}
	st["camViewLabel"] = classifyCameraViewLabel(s.ctrl.Viewport.LayoutMode, cam)
}

func classifyCameraViewLabel(layoutMode uiapp.ViewportLayoutMode, cam camera.State) string {
	if layoutMode == uiapp.ViewModeQuadCAD {
		return "QUAD"
	}
	if !isFiniteFloat(cam.YawRad) || !isFiniteFloat(cam.PitchRad) {
		return "FREE"
	}
	const tol = 0.08
	yaw := wrapAngleRad(cam.YawRad)
	pitch := cam.PitchRad
	switch {
	case pitch >= math.Pi/2-tol:
		return "TOP"
	case math.Abs(angleDiffRad(yaw, -2.30)) <= tol && math.Abs(pitch-0.44) <= tol:
		return "ISO"
	case math.Abs(angleDiffRad(yaw, math.Pi)) <= tol && math.Abs(pitch) <= tol:
		return "FRONT"
	case math.Abs(angleDiffRad(yaw, 0)) <= tol && math.Abs(pitch) <= tol:
		return "BACK"
	case (math.Abs(angleDiffRad(yaw, math.Pi/2)) <= tol || math.Abs(angleDiffRad(yaw, -math.Pi/2)) <= tol) && math.Abs(pitch) <= tol:
		return "SIDE"
	default:
		return "FREE"
	}
}

// registerCameraGuardActions binds the camera projection toggle and clean reset
// actions for the status bar HUD and keyboard shortcuts.
func (s *Shell) registerCameraGuardActions(a stk.Actions) {
	if a == nil {
		return
	}
	a["cam_toggle_proj"] = func(stk.Event) {
		s.closePopups()
		s.toggleCameraProjection()
	}
	a["cam_reset"] = func(stk.Event) {
		s.closePopups()
		s.resetCameraClean()
	}
}
