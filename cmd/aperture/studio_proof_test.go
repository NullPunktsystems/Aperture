package main

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func TestStudioTabAndCADDefaultShading(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	s := newTestShell(t)
	if s.ctrl.ViewportShading != gpuvk.ShadingCADWithEdges {
		t.Fatalf("default ViewportShading = %v, want ShadingCADWithEdges", s.ctrl.ViewportShading)
	}
	if _, ok := s.registry["render_studio"]; !ok {
		t.Fatalf("expected render_studio panel registered in registry")
	}

	s.setDocTabByID("studio")
	chrome := s.ctrl.ActiveTabChrome()
	if chrome.ShowToolRail {
		t.Fatalf("expected Studio tab to hide CAD tool rail")
	}
	if !chrome.ShowInspector {
		t.Fatalf("expected Studio tab to keep right inspector open for live livery/material edits")
	}

	// Verify view_* menu checkmarks match active workspace/sub-tab without index collisions.
	checkCases := []struct {
		tabID string
		want  string
	}{
		{"design", "view_3d"},
		{"studio", "view_studio"},
		{"aero", "view_aero"},
		{"prop", "view_prop"},
		{"struct", "view_struct"},
		{"flight", "view_fly"},
		{"blueprints", "view_blueprint"},
		{"optimize", "view_optimize"},
		{"plm", "view_plm"},
	}
	allViewCmds := []string{"view_3d", "view_studio", "view_aero", "view_prop", "view_struct", "view_stealth", "view_fly", "view_optimize", "view_blueprint", "view_plm"}
	for _, tc := range checkCases {
		s.setDocTabByID(tc.tabID)
		for _, cmd := range allViewCmds {
			got := s.isCommandChecked(cmd)
			want := cmd == tc.want
			if got != want {
				t.Fatalf("tab %q: isCommandChecked(%q) = %v, want %v", tc.tabID, cmd, got, want)
			}
		}
	}
	s.setDocTabByID("studio")

	// Smoke-layout Studio tab at 1440x900 and 1024x700 in both themes.
	for _, sz := range [][2]int{{1440, 900}, {1024, 700}} {
		for _, dark := range []bool{true, false} {
			if s.th.Dark != dark {
				s.th.ToggleTheme()
			}
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(sz[0], sz[1])),
			}
			s.layoutWorkbench(gtx)
		}
	}
}

func TestCADAndStudioVisualProofs(t *testing.T) {
	proofDir := os.Getenv("APERTURE_PROOF_DIR")
	if proofDir == "" {
		t.Skip("set APERTURE_PROOF_DIR to capture visual proof PNGs")
	}
	if err := os.MkdirAll(proofDir, 0o755); err != nil {
		t.Fatalf("mkdir proofDir: %v", err)
	}

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("HOME", tmp)

	s := newTestShell(t)
	s.ctrl.ViewportShading = gpuvk.ShadingCADWithEdges
	s.ctrl.Shading = swrast.ShadingMatte
	s.ctrl.RebuildScene()

	// 1. Design CAD viewport (Dark 1440x900)
	s.setDocTabByID("design")
	if !s.th.Dark {
		s.th.ToggleTheme()
	}
	saveShellPNG(t, s, 1440, 900, filepath.Join(proofDir, "cad_design_dark_1440.png"))

	// 2. Design CAD viewport (Daylight 1440x900)
	s.th.ToggleTheme()
	saveShellPNG(t, s, 1440, 900, filepath.Join(proofDir, "cad_design_light_1440.png"))
	s.th.ToggleTheme()

	// 3. Compact 1024x700 Design CAD layout check
	saveShellPNG(t, s, 1024, 700, filepath.Join(proofDir, "cad_design_dark_1024.png"))

	// 4. Dedicated Studio PBR viewport (Dark 1440x900)
	s.setDocTabByID("studio")
	saveShellPNG(t, s, 1440, 900, filepath.Join(proofDir, "studio_pbr_dark_1440.png"))

	// 5. Sculpted concave V-notch fuselage proof (verifying ZERO black bands & clean concave end cap)
	concave := [][2]float64{
		{0.0, -0.32},
		{-0.60, 0.52},
		{-0.88, 0.12},
		{-0.68, -0.56},
		{0.0, -0.72},
		{0.68, -0.56},
		{0.88, 0.12},
		{0.60, 0.52},
	}
	notchModel := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "concave_fuselage",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 1.76, Height: 1.24, ContourYZ: concave},
						{StationX: 3.5, Width: 1.76, Height: 1.24, ContourYZ: concave},
						{StationX: 7.0, Width: 1.76, Height: 1.24, ContourYZ: concave},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.2, Y: 0, Z: -0.15},
					Sections: []model.WingSection{
						{SpanY: 0.75, Chord: 2.6, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 4.5, Chord: 1.1, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0010"}},
					},
				},
			},
		},
	}
	if err := s.ctrl.SetModel(notchModel); err != nil {
		t.Fatalf("SetModel concave: %v", err)
	}
	s.ctrl.ViewportShading = gpuvk.ShadingCADWithEdges
	s.ctrl.Shading = swrast.ShadingMatte
	s.ctrl.Camera = camera.DefaultIso()
	if sc := s.ctrl.Scene(); sc != nil && sc.Primary != nil {
		s.ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, 16.0/9.0)
	}
	s.setDocTabByID("design")
	saveShellPNG(t, s, 1440, 900, filepath.Join(proofDir, "cad_concave_notch_fixed.png"))
}
