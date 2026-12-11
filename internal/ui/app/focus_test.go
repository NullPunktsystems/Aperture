package app

import (
	"math"
	"sync"
	"testing"
	"time"
)

func TestFocusSelectedPartGlideAndUnfocusReturn(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.RebuildScene()

	// Nothing selected -> FocusSelectedPart returns false.
	ctrl.SetSelection(0, "", false)
	if ctrl.FocusSelectedPart() {
		t.Fatalf("expected FocusSelectedPart() == false when nothing is selected")
	}

	// Select main wing (component 2 on default F-16: 1=fuselage, 2=main_wing).
	ctrl.SetSelection(2, "", true)
	origCam := ctrl.Camera

	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if !ctrl.focusSelectedPartAt(t0) {
		t.Fatalf("expected focusSelectedPartAt to succeed for component 2")
	}

	snap0 := ctrl.FocusSnapshot()
	if !snap0.Active || snap0.Exiting || !snap0.Animating {
		t.Fatalf("unexpected initial focus snapshot: %+v", snap0)
	}
	if snap0.CompID != 2 {
		t.Fatalf("expected FocusSnapshot.CompID == 2, got %d", snap0.CompID)
	}
	if snap0.ReturnCamera != origCam {
		t.Fatalf("ReturnCamera mismatch: got %+v, want %+v", snap0.ReturnCamera, origCam)
	}

	// Mid-glide (50% duration): easeOutCubic(0.5) = 0.875.
	stillMid := ctrl.StepCameraGlide(t0.Add(FocusGlideDuration / 2))
	if !stillMid {
		t.Fatalf("expected StepCameraGlide to return true mid-glide")
	}
	snapMid := ctrl.FocusSnapshot()
	if snapMid.DimAlpha >= 0.99 || snapMid.DimAlpha <= FocusDimTargetAlpha {
		t.Fatalf("expected mid-glide DimAlpha strictly between %.2f and 1.0, got %.4f", FocusDimTargetAlpha, snapMid.DimAlpha)
	}
	// SceneWithFocus must expose FocusCompID and interpolated FocusDimAlpha.
	scMid := ctrl.SceneWithFocus(ctrl.Scene())
	if scMid.FocusCompID != 2 || math.Abs(float64(scMid.FocusDimAlpha-snapMid.DimAlpha)) > 1e-4 {
		t.Fatalf("SceneWithFocus mismatch: comp=%d alpha=%.4f", scMid.FocusCompID, scMid.FocusDimAlpha)
	}

	// Complete focus glide (100% duration).
	stillEnd := ctrl.StepCameraGlide(t0.Add(FocusGlideDuration))
	if stillEnd {
		t.Fatalf("expected StepCameraGlide to return false once glide completes")
	}
	snapEnd := ctrl.FocusSnapshot()
	if !snapEnd.Active || snapEnd.Animating {
		t.Fatalf("expected settled active focus snapshot, got %+v", snapEnd)
	}
	if math.Abs(float64(snapEnd.DimAlpha-FocusDimTargetAlpha)) > 1e-4 {
		t.Fatalf("expected settled DimAlpha=%.2f, got %.4f", FocusDimTargetAlpha, snapEnd.DimAlpha)
	}
	if ctrl.Camera.Distance >= origCam.Distance {
		t.Fatalf("expected focused camera distance (%.2f) to zoom closer than full-aircraft distance (%.2f)",
			ctrl.Camera.Distance, origCam.Distance)
	}

	// Trigger UnfocusPart and verify smooth return to exact saved ReturnCamera & DimAlpha=1.0.
	t1 := t0.Add(time.Second)
	if !ctrl.unfocusPartAt(t1) {
		t.Fatalf("expected unfocusPartAt to succeed while focused")
	}
	if !ctrl.StepCameraGlide(t1.Add(FocusGlideDuration / 2)) {
		t.Fatalf("expected unfocus mid-glide to return true")
	}
	snapUnMid := ctrl.FocusSnapshot()
	if snapUnMid.DimAlpha <= FocusDimTargetAlpha || snapUnMid.DimAlpha >= 1.0 {
		t.Fatalf("expected unfocus mid-glide DimAlpha between %.2f and 1.0, got %.4f", FocusDimTargetAlpha, snapUnMid.DimAlpha)
	}

	if ctrl.StepCameraGlide(t1.Add(FocusGlideDuration)) {
		t.Fatalf("expected unfocus glide to finish at t1+FocusGlideDuration")
	}
	snapDone := ctrl.FocusSnapshot()
	if snapDone.Active || snapDone.Animating || math.Abs(float64(snapDone.DimAlpha-1.0)) > 1e-4 {
		t.Fatalf("expected focus cleared after unfocus glide, got %+v", snapDone)
	}
	if math.Abs(ctrl.Camera.Distance-origCam.Distance) > 1e-6 ||
		ctrl.Camera.Target.Sub(origCam.Target).Norm() > 1e-6 ||
		math.Abs(ctrl.Camera.YawRad-origCam.YawRad) > 1e-6 ||
		math.Abs(ctrl.Camera.PitchRad-origCam.PitchRad) > 1e-6 {
		t.Fatalf("camera did not glide back to saved ReturnCamera: got %+v, want %+v", ctrl.Camera, origCam)
	}
}

func TestDefaultLiveryForCustomAndBlankHasNoDecals(t *testing.T) {
	for _, refID := range []string{"", "blank", "custom", "ref3_f16", "5thgen"} {
		liv := defaultLiveryForRef(refID, nil)
		if liv == nil {
			t.Fatalf("defaultLiveryForRef(%q) returned nil", refID)
		}
		if len(liv.Decals) != 0 {
			t.Fatalf("defaultLiveryForRef(%q) expected 0 blurry vertex decals, got %d", refID, len(liv.Decals))
		}
		if refID == "" || refID == "blank" || refID == "custom" {
			if liv.ID != "blank" || liv.BaseScheme != "bare_metal" {
				t.Fatalf("defaultLiveryForRef(%q) = {ID:%q, BaseScheme:%q}, want blank/bare_metal", refID, liv.ID, liv.BaseScheme)
			}
		}
	}
}

func TestFocusCameraGlide_ConcurrentAccess(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.mu.Lock()
	ctrl.SelectedComp = 2
	ctrl.mu.Unlock()

	t0 := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				ctrl.focusSelectedPartAt(t0)
				ctrl.StepCameraGlide(t0.Add(time.Duration(j*15) * time.Millisecond))
				_ = ctrl.FocusSnapshot()
				if j%5 == 0 {
					ctrl.unfocusPartAt(t0.Add(FocusGlideDuration))
				}
			}
		}(i)
	}
	wg.Wait()
}
