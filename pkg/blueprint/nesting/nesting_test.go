package nesting_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/nesting"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

func TestNest18PartsNonOverlapGrainLockTabsDXFAndSVG(t *testing.T) {
	t.Parallel()

	// Build 18 distinct/multi-instance balsa & ply ribs, fins, and formers with
	// spar/stringer slots, mating tabs, interior cutouts, and grain locks.
	var parts []nesting.KitPart2D
	for i := 0; i < 6; i++ {
		chord := 210.0 - float64(i)*18.0
		rib, err := nesting.NewAirfoilRibPart(
			fmt.Sprintf("W_RIB_%02d", i+1),
			fmt.Sprintf("WING RIB %02d", i+1),
			model.AirfoilSpec{Type: "naca4", Code: "2414"},
			chord,
			2, // 12 nested airfoil ribs across left/right wings
			nesting.GrainLock0Or180,
			nesting.TabSlotSpec{Kind: nesting.SlotNotch, PosFrac: 0.25, UpperEdge: true, WidthMM: 5.0, DepthMM: 3.0},
			nesting.TabSlotSpec{Kind: nesting.SlotNotch, PosFrac: 0.25, UpperEdge: false, WidthMM: 5.0, DepthMM: 3.0},
			nesting.TabSlotSpec{Kind: nesting.InteriorCutout, PosFrac: 0.38, WidthMM: 6.0, DepthMM: 6.0},
		)
		if err != nil {
			t.Fatalf("NewAirfoilRibPart %d: %v", i, err)
		}
		parts = append(parts, rib)
	}

	fin, err := nesting.NewTrapezoidalFinPart(
		"VFIN", "VERTICAL FIN",
		130.0, 65.0, 72.0, 28.0,
		4, // 4 radial/tail fins strictly locked to 0 deg grain
		nesting.GrainLock0,
		nesting.TabSlotSpec{Kind: nesting.TabProjection, PosFrac: 0.40, UpperEdge: false, WidthMM: 22.0, DepthMM: 4.5},
	)
	if err != nil {
		t.Fatalf("NewTrapezoidalFinPart: %v", err)
	}
	parts = append(parts, fin)

	former, err := nesting.NewBulkheadFormerPart(
		"FUS_FORMER", "FUSELAGE FORMER",
		nesting.PartFormer,
		78.0, 68.0, 10.0,
		2, // 2 ring formers (total = 12 + 4 + 2 = 18 parts!)
		nesting.GrainLock0Or180,
		nesting.TabSlotSpec{Kind: nesting.SlotNotch, PosFrac: 0.50, UpperEdge: true, WidthMM: 4.0, DepthMM: 3.0},
	)
	if err != nil {
		t.Fatalf("NewBulkheadFormerPart: %v", err)
	}
	parts = append(parts, former)

	stock := nesting.StandardStockBirchPly600x300(0.30)
	plan, err := nesting.NestKitParts(parts, stock)
	if err != nil {
		t.Fatalf("NestKitParts: %v", err)
	}
	if len(plan.Placements) != 18 {
		t.Fatalf("placed count = %d, want 18", len(plan.Placements))
	}
	if plan.UtilizationPct <= 5.0 || plan.UtilizationPct > 100.0 {
		t.Fatalf("unexpected UtilizationPct = %.2f%%", plan.UtilizationPct)
	}

	// Verify kerf expansion (cut contour area > nominal contour area) and
	// explicit pairwise polygon non-overlap + sheet-margin containment + grain locks.
	if err := nesting.VerifyNestPlan(plan); err != nil {
		t.Fatalf("VerifyNestPlan: %v", err)
	}
	for _, pl := range plan.Placements {
		cutArea := math.Abs(nesting.SignedPolygonArea2D(pl.CutOuter))
		nomArea := math.Abs(nesting.SignedPolygonArea2D(pl.NominalOuter))
		if cutArea <= nomArea {
			t.Fatalf("expected outward kerf_mm/2 expansion on %s: cutArea=%.2f <= nomArea=%.2f", pl.InstanceID, cutArea, nomArea)
		}
		if pl.PartID == "VFIN" && (math.Abs(pl.RotationDeg) > 1e-6 || pl.GrainDir.X < 0.9999) {
			t.Fatalf("VFIN violated 0-deg grain lock: rot=%.2f grainDir=%v", pl.RotationDeg, pl.GrainDir)
		}
		if math.Abs(pl.GrainDir.Y) > 1e-6 {
			t.Fatalf("%s violated parallel X grain axis: grainDir=%v", pl.InstanceID, pl.GrainDir)
		}
	}

	// Verify 1:1 DXF output contains $INSUNITS=4 and separated CUT, ETCH_LABEL, GRAIN_ARROW, KERF_REF layers.
	dxfBytes, err := nesting.ExportNestedSheetDXF(plan, 0)
	if err != nil {
		t.Fatalf("ExportNestedSheetDXF: %v", err)
	}
	dxfStr := string(dxfBytes)
	for _, wantToken := range []string{
		"$INSUNITS\n70\n4\n",
		"LWPOLYLINE\n8\nCUT\n",
		"LWPOLYLINE\n8\nKERF_REF\n",
		"LINE\n8\nGRAIN_ARROW\n",
		"TEXT\n8\nETCH_LABEL\n",
	} {
		if !strings.Contains(dxfStr, wantToken) {
			t.Fatalf("DXF missing expected structure %q", wantToken)
		}
	}

	// Verify 1:1 millimeter SVG is valid XML with mm width/height and all 4 layer groups.
	svgBytes, err := nesting.ExportNestedSheetSVG(plan, 0)
	if err != nil {
		t.Fatalf("ExportNestedSheetSVG: %v", err)
	}
	svgStr := string(svgBytes)
	if !strings.Contains(svgStr, `width="600.000mm" height="300.000mm" viewBox="0 0 600.000 300.000"`) {
		t.Fatalf("SVG missing 1:1 mm dimensions: %s", svgStr[:min(220, len(svgStr))])
	}
	var parsedXML any
	if err := xml.Unmarshal(svgBytes, &parsedXML); err != nil {
		t.Fatalf("SVG XML malformed: %v", err)
	}
	for _, layerID := range []string{`id="CUT"`, `id="KERF_REF"`, `id="GRAIN_ARROW"`, `id="ETCH_LABEL"`} {
		if !strings.Contains(svgStr, layerID) {
			t.Fatalf("SVG missing layer %s", layerID)
		}
	}
}

func TestFoamHotWire4AxisAndPathTraversalRejection(t *testing.T) {
	t.Parallel()

	hw, err := nesting.GenerateFoamHotWire4Axis(nesting.FoamWingCoreSpec{
		Name:              "Glider Panel A",
		RootAirfoil:       model.AirfoilSpec{Type: "naca4", Code: "2412"},
		TipAirfoil:        model.AirfoilSpec{Type: "naca4", Code: "0010"},
		RootChordMM:       240.0,
		TipChordMM:        140.0,
		RootTwistDeg:      1.5,
		TipTwistDeg:       -1.5,
		SpanMM:            500.0,
		SweepLEMM:         45.0,
		DihedralTipMM:     20.0,
		TowerSpanMM:       700.0,
		BlockOffsetLeftMM: 100.0,
		WireKerfMM:        0.9,
		FeedMMPerMin:      260.0,
	})
	if err != nil {
		t.Fatalf("GenerateFoamHotWire4Axis: %v", err)
	}
	gcode := string(hw.GCode)
	if !strings.Contains(gcode, "G21") || !strings.Contains(gcode, "G1 X") || !strings.Contains(gcode, " U") || !strings.Contains(gcode, " V") {
		t.Fatalf("unexpected 4-axis G-code output:\n%s", gcode[:min(250, len(gcode))])
	}
	if len(hw.RootDAT) < 64 || len(hw.TipDAT) < 64 || len(hw.Moves) < 40 {
		t.Fatalf("incomplete hot-wire DAT/moves output: moves=%d", len(hw.Moves))
	}

	// Verify path traversal and symlink rejection across file writers.
	tmp := t.TempDir()
	stock := nesting.StandardStockBalsa1000x100(0.2)
	rib, _ := nesting.NewAirfoilRibPart("R1", "R1", model.AirfoilSpec{Type: "naca4", Code: "0012"}, 160, 1, nesting.GrainLock0)
	plan, err := nesting.NestKitParts([]nesting.KitPart2D{rib}, stock)
	if err != nil {
		t.Fatalf("NestKitParts: %v", err)
	}

	if err := nesting.WriteNestedSheetDXF(tmp+"/../escape.dxf", plan, 0); !errors.Is(err, safeio.ErrUnsafePath) {
		t.Fatalf("expected ErrUnsafePath on .. traversal DXF, got %v", err)
	}
	if _, err := nesting.WriteFoamHotWireBundle(tmp, "../badstem", nesting.FoamWingCoreSpec{
		RootChordMM: 200, TipChordMM: 150, SpanMM: 400,
	}); !errors.Is(err, safeio.ErrUnsafePath) {
		t.Fatalf("expected ErrUnsafePath on .. stem, got %v", err)
	}

	realTarget := filepath.Join(tmp, "real.svg")
	if err := os.WriteFile(realTarget, []byte("seed"), 0o600); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	symPath := filepath.Join(tmp, "link.svg")
	if err := os.Symlink(realTarget, symPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := nesting.WriteNestedSheetSVG(symPath, plan, 0); !errors.Is(err, safeio.ErrSymlink) {
		t.Fatalf("expected ErrSymlink writing through symlink, got %v", err)
	}
}

func TestLWPLASplitShellWatertightBafflesPins3MFAndSTL(t *testing.T) {
	t.Parallel()

	sections, err := nesting.GeneratePrintableShellSections(nesting.ShellSlicerSpec{
		Name:               "LWPLA_WING_PANEL",
		WallThicknessMM:    0.65,
		WebThicknessMM:     0.65,
		MaxBedZMM:          180.0,
		BaffleMode:         nesting.BaffleDiagonalLattice,
		AlignmentPins:      true,
		PinDiameterMM:      2.4,
		PinHeightMM:        3.2,
		PinClearanceMM:     0.15,
		ZeroEachSectionBed: true,
		Stations: []nesting.ShellLoftStation{
			{ZMM: 0, ChordMM: 240, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2414"}},
			{ZMM: 250, ChordMM: 195, OffsetXMM: 20, OffsetYMM: 6, TwistDeg: -1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2414"}},
			{ZMM: 500, ChordMM: 145, OffsetXMM: 42, OffsetYMM: 12, TwistDeg: -2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
		},
	})
	if err != nil {
		t.Fatalf("GeneratePrintableShellSections: %v", err)
	}
	if len(sections) != 3 { // 500 mm / 180 mm => 3 bed-height sections
		t.Fatalf("section count = %d, want 3", len(sections))
	}

	var maleCount, femaleCount int
	for i, sec := range sections {
		if sec.HeightMM > 180.0+1e-6 {
			t.Fatalf("section %d height %.2f mm exceeds MaxBedZMM=180", i, sec.HeightMM)
		}
		if !sec.Validation.Watertight || sec.Validation.BoundaryEdges != 0 || sec.Validation.NonManifoldEdges != 0 {
			t.Fatalf("section %d not watertight: %+v", i, sec.Validation)
		}
		if sec.BaffleCount < 3 {
			t.Fatalf("section %d expected >= 3 internal webs/baffles, got %d", i, sec.BaffleCount)
		}
		for _, p := range sec.Pins {
			switch p.Role {
			case "MALE_KEYED_PIN":
				maleCount++
			case "FEMALE_KEYED_SOCKET":
				femaleCount++
			}
		}
	}
	if maleCount < 4 || femaleCount != maleCount {
		t.Fatalf("expected matching male/female alignment pins across 2 split planes, got male=%d female=%d", maleCount, femaleCount)
	}

	// Verify binary and ASCII STL exports.
	binSTL, err := nesting.ExportShellBinarySTL("Aperture Wing Sec 1", sections[0].Triangles)
	if err != nil {
		t.Fatalf("ExportShellBinarySTL: %v", err)
	}
	wantBinLen := 84 + 50*len(sections[0].Triangles)
	if len(binSTL) != wantBinLen {
		t.Fatalf("binary STL size = %d, want %d", len(binSTL), wantBinLen)
	}
	triCount := binary.LittleEndian.Uint32(binSTL[80:84])
	if int(triCount) != len(sections[0].Triangles) {
		t.Fatalf("binary STL header triangle count = %d, want %d", triCount, len(sections[0].Triangles))
	}

	asciiSTL, err := nesting.ExportShellASCIISTL("wing_sec_1", sections[0].Triangles)
	if err != nil {
		t.Fatalf("ExportShellASCIISTL: %v", err)
	}
	if !bytes.HasPrefix(asciiSTL, []byte("solid wing_sec_1\n")) || !strings.Contains(string(asciiSTL), "endsolid wing_sec_1") {
		t.Fatal("malformed ASCII STL output")
	}

	// Verify pure-Go .3mf OPC zip archive structure and millimeter XML mesh payload.
	raw3MF, err := nesting.ExportShell3MF("LW-PLA Wing Build Plate", sections, map[string]string{
		"Material":        "LW-PLA",
		"WallThicknessMM": "0.65",
	})
	if err != nil {
		t.Fatalf("ExportShell3MF: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(raw3MF), int64(len(raw3MF)))
	if err != nil {
		t.Fatalf("open .3mf zip: %v", err)
	}
	entries := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open entry %s: %v", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read entry %s: %v", f.Name, err)
		}
		entries[f.Name] = data
	}

	for _, req := range []string{"[Content_Types].xml", "_rels/.rels", "3D/3dmodel.model"} {
		payload, ok := entries[req]
		if !ok {
			t.Fatalf(".3mf missing required OPC entry %q", req)
		}
		var doc any
		if err := xml.Unmarshal(payload, &doc); err != nil {
			t.Fatalf(".3mf entry %q invalid XML: %v", req, err)
		}
	}
	modelStr := string(entries["3D/3dmodel.model"])
	if !strings.Contains(modelStr, `unit="millimeter"`) || strings.Count(modelStr, `<object id="`) != 3 {
		t.Fatalf("3D/3dmodel.model missing millimeter unit or 3 split section objects")
	}
}

func TestAircraftModelKitExtractionAndFuselageShellLoft(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "kit-uav", Name: "Kit Trainer UAV", Classification: "uav"},
		Structure: model.StructureSpec{
			FrontSparFrac: 0.25,
			RearSparFrac:  0.65,
		},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.20, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 0.6, Chord: 0.14, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:   "vtail",
					Name: "Vertical Fin",
					Role: "vstab",
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.12},
						{SpanY: 0.16, Chord: 0.07},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus",
					Name: "Fuselage",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.06, Height: 0.06, Shape: "ellipse"},
						{StationX: 0.35, Width: 0.10, Height: 0.11, Shape: "ellipse"},
						{StationX: 0.80, Width: 0.05, Height: 0.05, Shape: "ellipse"},
					},
				},
			},
		},
	}

	kitParts, err := nesting.ExtractKitPartsFromModel(m, nesting.KitExtractOptions{
		RibsPerHalfWing: 4,
		DefaultGrain:    nesting.GrainLock0Or180,
	})
	if err != nil {
		t.Fatalf("ExtractKitPartsFromModel: %v", err)
	}
	if len(kitParts) < 6 {
		t.Fatalf("expected >= 6 extracted kit part groups, got %d", len(kitParts))
	}
	plan, err := nesting.NestKitParts(kitParts, nesting.StandardStockBirchPly600x300(0.25))
	if err != nil {
		t.Fatalf("NestKitParts(extracted): %v", err)
	}
	if err := nesting.VerifyNestPlan(plan); err != nil {
		t.Fatalf("VerifyNestPlan(extracted): %v", err)
	}

	fusStations := nesting.ShellLoftFromFuselage(m.Geometry.Fuselages[0])
	fusShells, err := nesting.GeneratePrintableShellSections(nesting.ShellSlicerSpec{
		Name:            "LWPLA_FUS",
		Stations:        fusStations,
		WallThicknessMM: 0.8,
		MaxBedZMM:       300.0,
		BaffleMode:      nesting.BaffleSparShearWebs,
		AlignmentPins:   true,
	})
	if err != nil {
		t.Fatalf("GeneratePrintableShellSections(fuselage): %v", err)
	}
	for i, s := range fusShells {
		if !s.Validation.Watertight {
			t.Fatalf("fuselage shell section %d not watertight: %+v", i, s.Validation)
		}
	}
}
