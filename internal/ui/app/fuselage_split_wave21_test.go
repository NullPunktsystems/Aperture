package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func makeContourEllipse(w, h float64, n int) [][2]float64 {
	pts, _, _, _ := GenerateFuselagePresetContour("ellipse", w, h, n)
	return pts
}

func contourSpanYZ(pts [][2]float64) (float64, float64) {
	minY, maxY, minZ, maxZ, ok := contourBoundsYZ(pts)
	if !ok {
		return 0, 0
	}
	return maxY - minY, maxZ - minZ
}

func TestExtrudeFuselageStationSpec_JetAndSubMeterUAV_1to1ContourRatio(t *testing.T) {
	cases := []struct {
		name      string
		length    float64
		width     float64
		height    float64
		maxStepX  float64
		maxNewWid float64
	}{
		{
			name:      "jet_scale",
			length:    12.0,
			width:     1.80,
			height:    1.60,
			maxStepX:  0.86,
			maxNewWid: 1.80,
		},
		{
			name:      "uav_0_08m",
			length:    0.60,
			width:     0.08,
			height:    0.08,
			maxStepX:  0.20,
			maxNewWid: 0.08,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fus := model.FuselageSpec{
				ID:   "fus-" + tc.name,
				Name: tc.name,
				Sections: []model.FuselageSection{
					{
						StationX:  0.0,
						Width:     tc.width,
						Height:    tc.height,
						Shape:     "ellipse",
						ContourYZ: makeContourEllipse(tc.width, tc.height, 16),
					},
					{
						StationX:  tc.length * 0.5,
						Width:     tc.width * 1.1,
						Height:    tc.height * 1.1,
						Shape:     "ellipse",
						ContourYZ: makeContourEllipse(tc.width*1.1, tc.height*1.1, 16),
					},
					{
						StationX:  tc.length,
						Width:     tc.width,
						Height:    tc.height,
						Shape:     "ellipse",
						ContourYZ: makeContourEllipse(tc.width, tc.height, 16),
					},
				},
			}

			// Extrude nose (sIdx == 0)
			outNose, noseIdx, ok := ExtrudeFuselageStationSpec(fus, 0)
			if !ok || noseIdx != 0 || len(outNose.Sections) != 4 {
				t.Fatalf("nose extrude failed: ok=%v idx=%d n=%d", ok, noseIdx, len(outNose.Sections))
			}
			extNose := outNose.Sections[0]
			stepNose := fus.Sections[0].StationX - extNose.StationX
			if stepNose <= 0 || stepNose > tc.maxStepX {
				t.Fatalf("nose extrude stepX=%.4f out of proportional range (0, %.4f]", stepNose, tc.maxStepX)
			}
			if extNose.Width >= tc.maxNewWid {
				t.Fatalf("nose extrude width=%.4f should taper below %.4f (not jump to 0.12m floor)", extNose.Width, tc.maxNewWid)
			}
			cw, ch := contourSpanYZ(extNose.ContourYZ)
			if math.Abs(extNose.Width/cw-1.0) > 1e-6 {
				t.Fatalf("nose Width/ContourW ratio = %.6f (Width=%.6f ContourW=%.6f), want 1.0", extNose.Width/cw, extNose.Width, cw)
			}
			if math.Abs(extNose.Height/ch-1.0) > 1e-6 {
				t.Fatalf("nose Height/ContourH ratio = %.6f (Height=%.6f ContourH=%.6f), want 1.0", extNose.Height/ch, extNose.Height, ch)
			}

			// Extrude tail (sIdx == last)
			outTail, tailIdx, ok := ExtrudeFuselageStationSpec(fus, len(fus.Sections)-1)
			if !ok || tailIdx != len(outTail.Sections)-1 || len(outTail.Sections) != 4 {
				t.Fatalf("tail extrude failed: ok=%v idx=%d n=%d", ok, tailIdx, len(outTail.Sections))
			}
			extTail := outTail.Sections[tailIdx]
			stepTail := extTail.StationX - fus.Sections[len(fus.Sections)-1].StationX
			if stepTail <= 0 || stepTail > tc.maxStepX {
				t.Fatalf("tail extrude stepX=%.4f out of proportional range (0, %.4f]", stepTail, tc.maxStepX)
			}
			cwT, chT := contourSpanYZ(extTail.ContourYZ)
			if math.Abs(extTail.Width/cwT-1.0) > 1e-6 {
				t.Fatalf("tail Width/ContourW ratio = %.6f, want 1.0", extTail.Width/cwT)
			}
			if math.Abs(extTail.Height/chT-1.0) > 1e-6 {
				t.Fatalf("tail Height/ContourH ratio = %.6f, want 1.0", extTail.Height/chT)
			}
		})
	}
}

func TestMoveFuselageStationX_CrossNeighborPreservesContoursAndUndo(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	noseContour := makeContourEllipse(0.24, 0.22, 16)
	cabinContour := makeContourEllipse(1.60, 1.40, 16)
	tailContour := makeContourEllipse(0.40, 0.36, 16)

	cmd := &model.FuncCommand{
		CmdID: "setup-3sta-fus",
		Desc:  "Setup 3-station fuselage",
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = []model.FuselageSpec{{
				ID:   "fus-test",
				Name: "TestFus",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.24, Height: 0.22, Shape: "ellipse", ContourYZ: noseContour},
					{StationX: 2.0, Width: 1.60, Height: 1.40, Shape: "ellipse", ContourYZ: cabinContour},
					{StationX: 5.0, Width: 0.40, Height: 0.36, Shape: "ellipse", ContourYZ: tailContour},
				},
			}}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error { return nil },
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		t.Fatalf("setup commit: %v", err)
	}

	// Move S0 (narrow nose, X=0.0) past S1 (wide cabin, X=2.0) to X=3.2.
	newIdx, ok := ctrl.MoveFuselageStationX(0, 0, 3.2)
	if !ok {
		t.Fatal("MoveFuselageStationX returned ok=false")
	}
	if newIdx != 1 || ctrl.ActiveStation != 1 {
		t.Fatalf("expected moved station tracked at index 1, got newIdx=%d ActiveStation=%d", newIdx, ctrl.ActiveStation)
	}

	secs := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections
	if len(secs) != 3 {
		t.Fatalf("expected 3 stations, got %d", len(secs))
	}
	// Station 0 must still be the intact wide cabin!
	if math.Abs(secs[0].StationX-2.0) > 1e-6 || math.Abs(secs[0].Width-1.60) > 1e-6 {
		t.Fatalf("neighbor cabin station corrupted: got X=%.3f W=%.3f, want X=2.000 W=1.600", secs[0].StationX, secs[0].Width)
	}
	cabinW, _ := contourSpanYZ(secs[0].ContourYZ)
	if math.Abs(cabinW-1.60) > 1e-5 {
		t.Fatalf("neighbor cabin ContourYZ width = %.4f, want 1.600", cabinW)
	}
	// Station 1 must be the moved narrow nose at X=3.2!
	if math.Abs(secs[1].StationX-3.2) > 1e-6 || math.Abs(secs[1].Width-0.24) > 1e-6 {
		t.Fatalf("moved nose station mismatch: got X=%.3f W=%.3f, want X=3.200 W=0.240", secs[1].StationX, secs[1].Width)
	}

	// Undo restores original order cleanly.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("expected UndoAny to succeed, got %v", err)
	}
	secsUndo := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections
	if math.Abs(secsUndo[0].StationX-0.0) > 1e-6 || math.Abs(secsUndo[1].Width-1.60) > 1e-6 {
		t.Fatalf("undo did not restore original stations: %+v", secsUndo)
	}
}

func TestGizmoOverlayVisible_ExcludesShowLoopEditor(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })

	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	if !ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible() == true initially")
	}
	ctrl.SetLoopEditorOpen(true)
	if ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible() == false when ShowLoopEditor == true")
	}
	ctrl.SetLoopEditorOpen(false)
	if !ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible() == true after closing loop editor")
	}
}

func TestAdaptiveFuselageStationBounds_UAVNot100m(t *testing.T) {
	uav := model.FuselageSpec{
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.06, Height: 0.06},
			{StationX: 0.5, Width: 0.08, Height: 0.08},
		},
	}
	minX, maxX, maxDim := AdaptiveFuselageStationBounds(uav)
	if maxX-minX > 2.0 {
		t.Fatalf("expected tight UAV X bounds, got [%.3f, %.3f]", minX, maxX)
	}
	if maxDim > 0.5 {
		t.Fatalf("expected tight UAV dim bound, got %.3f", maxDim)
	}
}

func TestFitCameraToSelectionOrScene_PerspAndOrtho(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() { ctrl.Close() })
	ctrl.RebuildScene()

	// Perspective fit scene
	ctrl.Camera.Proj = camera.Perspective
	ctrl.SetMultiSelection(nil, nil, false, true)
	if !ctrl.FitCameraToSelectionOrScene(16.0 / 9.0) {
		t.Fatal("FitCameraToSelectionOrScene (scene, persp) returned false")
	}
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatal("FitCameraToSelectionOrScene unexpectedly changed Perspective projection")
	}
	sceneDist := ctrl.Camera.Distance

	// Orthographic fit selected fuselage
	ctrl.Camera.Proj = camera.Orthographic
	ctrl.SetMultiSelection([]uint32{1}, nil, false, true)
	if !ctrl.FitCameraToSelectionOrScene(16.0 / 9.0) {
		t.Fatal("FitCameraToSelectionOrScene (selected, ortho) returned false")
	}
	if ctrl.Camera.Proj != camera.Orthographic {
		t.Fatal("FitCameraToSelectionOrScene unexpectedly changed Orthographic projection")
	}
	if ctrl.Camera.OrthoHalfH <= 0 || math.IsNaN(ctrl.Camera.OrthoHalfH) {
		t.Fatalf("invalid OrthoHalfH after fit: %v", ctrl.Camera.OrthoHalfH)
	}
	if sceneDist <= 0 || math.IsNaN(sceneDist) {
		t.Fatalf("invalid Distance after fit: %v", sceneDist)
	}
}
