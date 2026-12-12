package sheets_test

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestBuildAeroLoadsSheetFighterAndZeroOverlaps(t *testing.T) {
	m, hw := buildTestFighterAndHardware()
	cfg := sheets.Config{
		Format:        standards.FormatISOA1,
		Units:         standards.UnitsMM,
		ReleaseStatus: standards.ReleaseProduction,
		DFMSummary:    "PASS (0 BLOCKS)",
	}
	tb := standards.TitleBlockData{
		DrawingTitle:  "AERODYNAMIC LOADS & STRUCTURAL ENVELOPE",
		DrawingNumber: "AS-PX01-57-A01",
		PartNumber:    "AS-PX01-AERO",
		Revision:      "A",
		SheetNumber:   1,
		TotalSheets:   1,
	}

	doc := sheets.BuildAeroLoadsSheet(m, hw, "AERO-LOADS-001", 1, cfg, tb)
	if doc == nil {
		t.Fatal("BuildAeroLoadsSheet returned nil")
	}

	// Mandatory VV-BP-04 zero text overlaps invariant.
	if overlaps := doc.CountTextOverlaps(); overlaps != 0 {
		t.Fatalf("expected 0 text overlaps on Aero Loads sheet, got %d", overlaps)
	}

	// Verify readable font sizes (>= 3.0 mm) on all non-chrome text entities.
	for _, txt := range doc.Texts {
		if txt.IsChrome {
			continue
		}
		if txt.HeightMM < 3.0 {
			t.Errorf("non-chrome text %q has height %.2fmm < 3.0mm", txt.Content, txt.HeightMM)
		}
		if math.IsNaN(txt.Pos.X) || math.IsNaN(txt.Pos.Y) || math.IsInf(txt.Pos.X, 0) || math.IsInf(txt.Pos.Y, 0) {
			t.Errorf("non-finite text position for %q: %+v", txt.Content, txt.Pos)
		}
	}

	// Verify all polylines have finite coordinates and represent all 4 panels' physics curves.
	if len(doc.Polylines) < 8 {
		t.Fatalf("expected >= 8 polylines across 4 physics panels, got %d", len(doc.Polylines))
	}
	omlCurves := 0
	hiddenCurves := 0
	for i, pl := range doc.Polylines {
		if len(pl.Points) < 2 {
			t.Errorf("polyline %d has < 2 points", i)
		}
		for _, pt := range pl.Points {
			if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsInf(pt.X, 0) || math.IsInf(pt.Y, 0) {
				t.Fatalf("non-finite polyline point in polyline %d: %+v", i, pt)
			}
		}
		if pl.Layer == standards.LayerOMLVisible && len(pl.Points) >= 10 {
			omlCurves++
		}
		if pl.Layer == standards.LayerHidden && len(pl.Points) >= 10 {
			hiddenCurves++
		}
	}
	// Panel A (actual A(x)), Panel B (upper Cp), Panel C (V-n envelope), Panel D (Mx curve) = 4 primary OML curves.
	if omlCurves < 4 {
		t.Fatalf("expected >= 4 multi-point OML physics curves (one per panel), got %d", omlCurves)
	}
	// Panel A (Sears-Haack), Panel B (lower Cp), Panel D (Vz curve) = >= 3 multi-point hidden curves.
	if hiddenCurves < 3 {
		t.Fatalf("expected >= 3 multi-point secondary hidden physics curves, got %d", hiddenCurves)
	}

	// Verify all 4 panel headers and key quantitative engineering readouts are present.
	var allText strings.Builder
	for _, txt := range doc.Texts {
		allText.WriteString(txt.Content)
		allText.WriteByte('\n')
	}
	joined := allText.String()
	for _, want := range []string{
		"A. SUPERSONIC AREA RULE",
		"CD_WAVE=",
		"B. SUPERSONIC SHOCK-EXPANSION",
		"Cl=",
		"C. FLIGHT ENVELOPE (V-n DIAGRAM)",
		"TRANSONIC BUFFET",
		"D. AERO-LOAD DRIVEN STRUCTURAL RIB",
		"ROOT Mx:",
		"ROOT Vz:",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected sheet text to contain %q", want)
		}
	}

	// Verify clean deterministic SVG export with no NaN/Inf.
	svgBytes, err := vector.ExportSVG(doc)
	if err != nil {
		t.Fatalf("ExportSVG: %v", err)
	}
	svgStr := string(svgBytes)
	if !strings.Contains(svgStr, "<svg") || strings.Contains(svgStr, "NaN") || strings.Contains(svgStr, "Inf") {
		t.Fatalf("SVG export invalid or contains NaN/Inf (len=%d)", len(svgStr))
	}
}

func TestBuildAeroLoadsSheetSharpBiconvexAndEmptyModel(t *testing.T) {
	// 1. Sharp supersonic biconvex wing model (direct exact shock-expansion without fallback).
	sharpModel := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "SS01", Name: "Mach 2 Interceptor"},
		Ref:  model.ReferenceGeom{SRef: 34.0, BRef: 10.4, CRef: 3.4},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "W1",
					Name:      "Delta Wing",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 5.2, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
						{SpanY: 5.2, Chord: 0.9, SweepRad: 0.85, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
					},
				},
			},
		},
		Structure: model.StructureSpec{NLimitPos: 9.0, NLimitNeg: -3.0, SafetyFactor: 1.5},
	}
	docSharp := sheets.BuildAeroLoadsSheet(sharpModel, nil, "AERO-SHARP", 1, sheets.Config{}, standards.TitleBlockData{})
	if docSharp.CountTextOverlaps() != 0 {
		t.Fatalf("sharp biconvex sheet has %d text overlaps", docSharp.CountTextOverlaps())
	}
	foundExact := false
	for _, txt := range docSharp.Texts {
		if strings.Contains(txt.Content, "(EXACT)") {
			foundExact = true
			break
		}
	}
	if !foundExact {
		t.Errorf("expected sharp biconvex wing to use direct exact shock-expansion profile")
	}

	// 2. Nil / blank aircraft model must still render cleanly with finite curves and zero overlaps.
	docNil := sheets.BuildAeroLoadsSheet(nil, nil, "AERO-NIL", 1, sheets.Config{}, standards.TitleBlockData{})
	if docNil == nil {
		t.Fatal("nil model returned nil sheet")
	}
	if docNil.CountTextOverlaps() != 0 {
		t.Fatalf("nil model sheet has %d text overlaps", docNil.CountTextOverlaps())
	}
	if len(docNil.Polylines) < 8 {
		t.Fatalf("nil model sheet missing fallback curves: got %d polylines", len(docNil.Polylines))
	}
}

func TestComputeLoadDrivenRibEtasInSheetsPackage(t *testing.T) {
	w := model.WingSpec{
		ID:        "MAIN_WING",
		Name:      "Supersonic Swept Wing",
		Role:      "main_wing",
		Symmetric: true,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 4.5, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
			{SpanY: 2.2, Chord: 2.7, SweepRad: 0.60, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
			{SpanY: 4.8, Chord: 1.0, SweepRad: 0.68, Airfoil: model.AirfoilSpec{Type: "biconvex", ThickMax: 0.04}},
		},
	}

	etas9G := sheets.ComputeLoadDrivenRibEtas(w, 9.0, 14)
	if len(etas9G) != 14 {
		t.Fatalf("expected 14 rib stations, got %d", len(etas9G))
	}
	if etas9G[0] != 0.0 || etas9G[len(etas9G)-1] != 1.0 {
		t.Fatalf("expected [0, 1] endpoints, got [%.4f, %.4f]", etas9G[0], etas9G[len(etas9G)-1])
	}
	for i := 1; i < len(etas9G); i++ {
		if etas9G[i] <= etas9G[i-1] || math.IsNaN(etas9G[i]) {
			t.Fatalf("rib stations not strictly increasing at %d: %v", i, etas9G)
		}
	}

	// Inboard spacing must be significantly denser than outboard spacing where Mx & Vz peak.
	inboardDelta := etas9G[1] - etas9G[0]
	outboardDelta := etas9G[len(etas9G)-1] - etas9G[len(etas9G)-2]
	if inboardDelta >= outboardDelta*0.65 {
		t.Fatalf("expected inboard rib spacing (%.4f) significantly denser than outboard (%.4f)", inboardDelta, outboardDelta)
	}

	// Higher load factor (9G) should concentrate ribs tighter inboard than 3.8G.
	etasLowG := sheets.ComputeLoadDrivenRibEtas(w, 3.8, 14)
	if etas9G[1] >= etasLowG[1] {
		t.Fatalf("expected 9G inboard rib eta[1] (%.4f) < 3.8G eta[1] (%.4f)", etas9G[1], etasLowG[1])
	}
}
