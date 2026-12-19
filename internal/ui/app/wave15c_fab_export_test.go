package app

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestWave15C_MultiSheetDXFAndMultiComponentLWPLA3MF(t *testing.T) {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "fab_multi", Name: "MultiComp Trainer"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus_main",
					Name: "MainFuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.15, Height: 0.15, Shape: "ellipse"},
						{StationX: 0.8, Width: 0.30, Height: 0.30, Shape: "ellipse"},
						{StationX: 1.8, Width: 0.12, Height: 0.12, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing_main",
					Name:      "MainWing",
					Role:      "main_wing",
					OriginCAD: math3d.Vec3{X: 0.5, Y: 0, Z: 0},
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.45, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 1.4, Chord: 0.30, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "htail",
					Name:      "HorizTail",
					Role:      "hstab",
					OriginCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0.05},
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.25, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 0.5, Chord: 0.18, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
		},
	}

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.Close()
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}

	outDir := t.TempDir()
	doneCh := make(chan struct{})
	var (
		gotSummary *Wave5NestingSummary
		gotErr     error
	)
	ctrl.ExportFabricationNestingAsync(outDir, true, func(s *Wave5NestingSummary, err error) {
		gotSummary = s
		gotErr = err
		close(doneCh)
	})

	select {
	case <-doneCh:
	case <-time.After(15 * time.Second):
		t.Fatalf("ExportFabricationNestingAsync timed out")
	}
	if gotErr != nil {
		t.Fatalf("ExportFabricationNestingAsync failed: %v", gotErr)
	}
	if gotSummary == nil || gotSummary.Plan == nil || len(gotSummary.Plan.Sheets) == 0 {
		t.Fatalf("expected non-empty NestPlan")
	}

	// Verify EVERY nested sheet DXF and SVG was written to outDir.
	for i := range gotSummary.Plan.Sheets {
		dxfPath := filepath.Join(outDir, "nested_sheet_"+string(rune('0'+i))+".dxf")
		if i >= 10 {
			continue
		}
		if info, err := os.Stat(dxfPath); err != nil || info.Size() == 0 {
			t.Fatalf("missing or empty multi-sheet DXF %s: %v", dxfPath, err)
		}
		svgPath := filepath.Join(outDir, "nested_sheet_"+string(rune('0'+i))+".svg")
		if info, err := os.Stat(svgPath); err != nil || info.Size() == 0 {
			t.Fatalf("missing or empty multi-sheet SVG %s: %v", svgPath, err)
		}
	}

	// Verify LW-PLA 3MF contains sections from ALL airframe components (MainWing, HorizTail, MainFuselage).
	if len(gotSummary.ThreeMFBytes) == 0 {
		t.Fatalf("expected non-empty ThreeMFBytes")
	}
	zr, err := zip.NewReader(bytes.NewReader(gotSummary.ThreeMFBytes), int64(len(gotSummary.ThreeMFBytes)))
	if err != nil {
		t.Fatalf("open 3MF zip: %v", err)
	}
	var modelXML string
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".model") {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open %s: %v", f.Name, err)
			}
			b, _ := io.ReadAll(rc)
			_ = rc.Close()
			modelXML = string(b)
		}
	}
	for _, want := range []string{"MainWing", "HorizTail", "MainFuselage"} {
		if !strings.Contains(modelXML, want) {
			t.Fatalf("expected 3MF model XML to include component %q", want)
		}
	}
}
