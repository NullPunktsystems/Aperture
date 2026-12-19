package main

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func newWave4TestShell(t *testing.T) *ideShell {
	t.Helper()
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "Wave4-Seam-GA"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2},
						{StationX: 3.0, Width: 1.5, Height: 1.4},
						{StationX: 9.0, Width: 0.5, Height: 0.5},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.5, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.0},
						{SpanY: 5.5, Chord: 1.0},
					},
				},
			},
		},
	}
	ctrl, err := uiapp.NewControllerWithOptions(nil, uiapp.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.SetModel(m)
	appManifest, err := manifest.LoadDefault()
	if err != nil {
		t.Fatalf("manifest.LoadDefault: %v", err)
	}
	reg := panels.NewRegistry(ctrl)
	t.Cleanup(func() {
		if vp, ok := reg["viewport"].(*panels.ViewportPanel); ok && vp != nil {
			_ = vp.Close()
		}
		if st, ok := reg["render_studio"].(*panels.RenderStudioPanel); ok && st != nil {
			_ = st.Close()
		}
	})
	s := &ideShell{
		ctrl:        ctrl,
		appManifest: appManifest,
		th:          theme.New(),
		registry:    reg,
	}
	s.initWave4Seams()
	return s
}

func TestWave4Seam_D2KeepInKeepOutToD6PackagingCheck(t *testing.T) {
	s := newWave4TestShell(t)
	pkgPanel, ok := s.registry["packaging_check"].(*panels.PackagingCheckPanel)
	if !ok || pkgPanel == nil {
		t.Fatal("expected packaging_check panel registered in NewRegistry")
	}

	// Place a hardware item inside the fuselage bay at (3.0, 0.0, 0.0).
	s.ctrl.SetHardwareLayout(&hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "avionics_bay_1",
				Name:        "Avionics Rack",
				PositionCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0},
				LengthM:     0.4,
				WidthM:      0.3,
				HeightM:     0.2,
			},
		},
	})

	// Write a minimal ASCII STL cube overlapping (3.0, 0.0, 0.0) and import as Keep-Out via D2.
	stlContent := `solid keepout_gimbal
  facet normal 0 0 1
    outer loop
      vertex 2.8 -0.2 -0.2
      vertex 3.2 -0.2 -0.2
      vertex 3.2  0.2  0.2
    endloop
  endfacet
  facet normal 0 0 -1
    outer loop
      vertex 2.8 -0.2 -0.2
      vertex 3.2  0.2  0.2
      vertex 2.8  0.2  0.2
    endloop
  endfacet
endsolid keepout_gimbal
`
	stlPath := filepath.Join(t.TempDir(), "keepout_gimbal.stl")
	if err := os.WriteFile(stlPath, []byte(stlContent), 0o644); err != nil {
		t.Fatalf("write stl: %v", err)
	}
	env, err := s.ctrl.ImportReferenceEnvelopeFile(stlPath, cadimport.ImportOptions{
		Name: "Gimbal Keep-Out",
		Kind: cadimport.EnvelopeKeepOut,
	})
	if err != nil {
		t.Fatalf("ImportReferenceEnvelopeFile: %v", err)
	}
	if env == nil || len(s.ctrl.ReferenceEnvelopesSnapshot()) != 1 {
		t.Fatalf("expected 1 imported reference envelope, got %d", len(s.ctrl.ReferenceEnvelopesSnapshot()))
	}

	// Sync and run D6 async evaluation, then wait for completion.
	if n := panels.SyncReferenceEnvelopesToPackaging(s.ctrl, pkgPanel); n != 1 {
		t.Fatalf("expected SyncReferenceEnvelopesToPackaging to bridge 1 envelope, got %d", n)
	}
	pkgPanel.TriggerAsyncEval()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := pkgPanel.Snapshot()
		if !snap.Computing && snap.Packaging != nil {
			if snap.Packaging.CheckedEnvelopes != 1 || len(snap.Packaging.Findings) == 0 {
				t.Fatalf("expected D6 PackagingCheck to evaluate 1 D2 Keep-Out envelope with findings, got checked=%d findings=%d",
					snap.Packaging.CheckedEnvelopes, len(snap.Packaging.Findings))
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for D6 PackagingCheckPanel async eval")
}

func TestWave4Seam_D1CompGeomSnapshotAndHonestWettedArea(t *testing.T) {
	s := newWave4TestShell(t)
	res, err := s.ctrl.RefreshCompGeom(nil)
	if err != nil {
		t.Fatalf("RefreshCompGeom: %v", err)
	}
	if res == nil || res.TotalNetWetAreaM2 <= 0 {
		t.Fatalf("expected positive honest wetted area, got %+v", res)
	}
	if res.TotalNetWetAreaM2 >= res.TotalGrossWetAreaM2 {
		t.Fatalf("expected buried wing root subtraction (net %.3f < gross %.3f)", res.TotalNetWetAreaM2, res.TotalGrossWetAreaM2)
	}
	if got := s.ctrl.HonestWettedAreaM2(); got != res.TotalNetWetAreaM2 {
		t.Fatalf("HonestWettedAreaM2() = %.4f, want %.4f", got, res.TotalNetWetAreaM2)
	}
	if s.ctrl.HonestInternalVolumeM3() <= 0 {
		t.Fatalf("expected positive HonestInternalVolumeM3(), got %.4f", s.ctrl.HonestInternalVolumeM3())
	}
}

func TestWave4Seam_D2D3FileImportExportCommandRouting(t *testing.T) {
	s := newWave4TestShell(t)

	origOpen := pickOpenFile
	origSave := pickSaveFile
	t.Cleanup(func() {
		pickOpenFile = origOpen
		pickSaveFile = origSave
	})

	// Test cancel-safe routing for all File -> Import / Export commands.
	called := make(chan string, 10)
	pickSaveFile = func(title, _, _, _ string) (string, error) {
		called <- title
		return "", filedialog.ErrCanceled
	}
	pickOpenFile = func(title, _, _ string) (string, error) {
		called <- title
		return "", filedialog.ErrCanceled
	}

	cmds := []string{
		"export_vsp3",
		"export_cpacs",
		"import_cpacs",
		"export_step_nurbs",
		"import_ref_keepin",
		"import_ref_keepout",
		"import_rocket_motor",
	}
	for _, cmd := range cmds {
		if !s.dispatchWave4Command(cmd) {
			t.Fatalf("expected dispatchWave4Command(%q) to return true", cmd)
		}
		select {
		case <-called:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for file dialog on command %q", cmd)
		}
	}

	// Verify run_l3_panel triggers async L3 solver without blocking.
	if !s.dispatchWave4Command("run_l3_panel") {
		t.Fatal("expected dispatchWave4Command(\"run_l3_panel\") to return true")
	}
	s.ctrl.CancelL3PanelAnalysis()

	// Verify actual .vsp3 export works end-to-end.
	outVSP3 := filepath.Join(t.TempDir(), "test.vsp3")
	doneVSP := make(chan error, 1)
	s.ctrl.ExportOpenVSP3Async(context.Background(), outVSP3, func(err error) {
		doneVSP <- err
	})
	select {
	case err := <-doneVSP:
		if err != nil {
			t.Fatalf("ExportOpenVSP3Async failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ExportOpenVSP3Async")
	}
	if st, err := os.Stat(outVSP3); err != nil || st.Size() == 0 {
		t.Fatalf("expected non-empty .vsp3 file at %s: %v", outVSP3, err)
	}
}

func TestWave4Seam_WorkspacePanelRegistrationAndLayout(t *testing.T) {
	s := newWave4TestShell(t)
	wantPanels := []dock.PanelID{
		"viewport",
		"render_studio",
		"mission_perf",
		"airfoil_editor",
		"trade_study",
		"packaging_check",
	}
	for _, id := range wantPanels {
		p, ok := s.registry[id]
		if !ok || p == nil {
			t.Fatalf("expected Wave 4 panel %q registered in NewRegistry", id)
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(900, 600)),
		}
		dims := p.Layout(gtx, s.th)
		if dims.Size.X == 0 || dims.Size.Y == 0 {
			t.Fatalf("panel %q returned zero layout dimensions: %v", id, dims.Size)
		}
	}
}
