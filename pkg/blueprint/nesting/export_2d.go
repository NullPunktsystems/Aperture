package nesting

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

// Canonical 1:1 CAM DXF & SVG fabrication layer names.
const (
	LayerCut        = "CUT"
	LayerEtchLabel  = "ETCH_LABEL"
	LayerGrainArrow = "GRAIN_ARROW"
	LayerKerfRef    = "KERF_REF"
)

// ExportNestedSheetDXF renders a single nested sheet as a 1:1 true-scale
// millimeter DXF (AC1015 / R2000) with separated CUT, ETCH_LABEL, GRAIN_ARROW,
// and KERF_REF layers using LWPOLYLINE, LINE, and TEXT entities.
func ExportNestedSheetDXF(plan *NestPlan, sheetIdx int) ([]byte, error) {
	if plan == nil || sheetIdx < 0 || sheetIdx >= len(plan.Sheets) {
		return nil, fmt.Errorf("%w: sheet index %d out of range", ErrInvalidStock, sheetIdx)
	}
	sheet := plan.Sheets[sheetIdx]
	var b bytes.Buffer

	// Header section: $ACADVER = AC1015 (R2000), $INSUNITS = 4 (millimeters).
	b.WriteString("0\nSECTION\n2\nHEADER\n")
	b.WriteString("9\n$ACADVER\n1\nAC1015\n")
	b.WriteString("9\n$INSUNITS\n70\n4\n")
	fmt.Fprintf(&b, "9\n$EXTMIN\n10\n0.0\n20\n0.0\n30\n0.0\n")
	fmt.Fprintf(&b, "9\n$EXTMAX\n10\n%.4f\n20\n%.4f\n30\n0.0\n", plan.Stock.WidthMM, plan.Stock.HeightMM)
	b.WriteString("0\nENDSEC\n")

	// Tables section: define the 4 fabrication layers with distinct ACI colors.
	b.WriteString("0\nSECTION\n2\nTABLES\n0\nTABLE\n2\nLAYER\n70\n4\n")
	writeDXFLayerEntry(&b, LayerCut, 1)        // Red: active laser/router cut vector
	writeDXFLayerEntry(&b, LayerEtchLabel, 3)  // Green: low-power part ID engraving
	writeDXFLayerEntry(&b, LayerGrainArrow, 5) // Blue: balsa/plywood grain vector
	writeDXFLayerEntry(&b, LayerKerfRef, 8)    // Gray: uncompensated nominal 1:1 reference
	b.WriteString("0\nENDTAB\n0\nENDSEC\n")

	// Entities section.
	b.WriteString("0\nSECTION\n2\nENTITIES\n")

	// Stock sheet reference border on KERF_REF.
	stockLoop := []math3d.Vec2{
		{X: 0, Y: 0},
		{X: plan.Stock.WidthMM, Y: 0},
		{X: plan.Stock.WidthMM, Y: plan.Stock.HeightMM},
		{X: 0, Y: plan.Stock.HeightMM},
	}
	writeDXFLWPolyline(&b, LayerKerfRef, stockLoop, true)

	for _, pl := range sheet.Placements {
		writeDXFLWPolyline(&b, LayerKerfRef, pl.NominalOuter, true)
		for _, nh := range pl.NominalCutouts {
			writeDXFLWPolyline(&b, LayerKerfRef, nh, true)
		}

		writeDXFLWPolyline(&b, LayerCut, pl.CutOuter, true)
		for _, ch := range pl.Cutouts {
			writeDXFLWPolyline(&b, LayerCut, ch, true)
		}

		// Grain direction arrow on GRAIN_ARROW.
		partSpan := math.Max(pl.AABBMax.X-pl.AABBMin.X, pl.AABBMax.Y-pl.AABBMin.Y)
		arrowHalf := clampFloat(0.14*partSpan, 3.0, 14.0)
		gDir := pl.GrainDir
		if gDir.Norm() < 1e-6 {
			gDir = math3d.Vec2{X: 1, Y: 0}
		} else {
			gDir = gDir.Scale(1.0 / gDir.Norm())
		}
		gPerp := math3d.Vec2{X: -gDir.Y, Y: gDir.X}
		aStart := pl.LabelPosMM.Sub(gDir.Scale(arrowHalf))
		aEnd := pl.LabelPosMM.Add(gDir.Scale(arrowHalf))
		headLen := math.Max(1.5, 0.28*arrowHalf)
		h1 := aEnd.Sub(gDir.Scale(headLen)).Add(gPerp.Scale(0.45 * headLen))
		h2 := aEnd.Sub(gDir.Scale(headLen)).Sub(gPerp.Scale(0.45 * headLen))
		writeDXFLine(&b, LayerGrainArrow, aStart, aEnd)
		writeDXFLine(&b, LayerGrainArrow, aEnd, h1)
		writeDXFLine(&b, LayerGrainArrow, aEnd, h2)

		// Part label on ETCH_LABEL.
		textH := clampFloat(0.06*math.Min(pl.AABBMax.X-pl.AABBMin.X, pl.AABBMax.Y-pl.AABBMin.Y), 1.8, 4.5)
		labelText := sanitizeDXFText(pl.InstanceID)
		if labelText == "" {
			labelText = sanitizeDXFText(pl.Label)
		}
		writeDXFText(&b, LayerEtchLabel, pl.LabelPosMM.Add(math3d.Vec2{X: -0.6 * arrowHalf, Y: 1.1 * textH}), textH, labelText)
	}

	b.WriteString("0\nENDSEC\n0\nEOF\n")
	return b.Bytes(), nil
}

func writeDXFLayerEntry(b *bytes.Buffer, name string, colorCode int) {
	fmt.Fprintf(b, "0\nLAYER\n2\n%s\n70\n0\n62\n%d\n6\nCONTINUOUS\n", sanitizeDXFText(name), colorCode)
}

func writeDXFLWPolyline(b *bytes.Buffer, layer string, pts []math3d.Vec2, closed bool) {
	if len(pts) < 2 {
		return
	}
	flag := 0
	if closed {
		flag = 1
	}
	fmt.Fprintf(b, "0\nLWPOLYLINE\n8\n%s\n90\n%d\n70\n%d\n", layer, len(pts), flag)
	for _, p := range pts {
		fmt.Fprintf(b, "10\n%.4f\n20\n%.4f\n", p.X, p.Y)
	}
}

func writeDXFLine(b *bytes.Buffer, layer string, a, c math3d.Vec2) {
	fmt.Fprintf(b, "0\nLINE\n8\n%s\n10\n%.4f\n20\n%.4f\n30\n0.0\n11\n%.4f\n21\n%.4f\n31\n0.0\n",
		layer, a.X, a.Y, c.X, c.Y)
}

func writeDXFText(b *bytes.Buffer, layer string, pos math3d.Vec2, height float64, txt string) {
	if txt == "" {
		return
	}
	fmt.Fprintf(b, "0\nTEXT\n8\n%s\n10\n%.4f\n20\n%.4f\n30\n0.0\n40\n%.3f\n1\n%s\n",
		layer, pos.X, pos.Y, height, txt)
}

func sanitizeDXFText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c <= 0x7E {
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}

// ExportNestedSheetSVG renders a 1:1 millimeter-unit SVG document of sheetIdx
// with separated KERF_REF, CUT, GRAIN_ARROW, and ETCH_LABEL layer groups.
func ExportNestedSheetSVG(plan *NestPlan, sheetIdx int) ([]byte, error) {
	if plan == nil || sheetIdx < 0 || sheetIdx >= len(plan.Sheets) {
		return nil, fmt.Errorf("%w: sheet index %d out of range", ErrInvalidStock, sheetIdx)
	}
	sheet := plan.Sheets[sheetIdx]
	w, h := plan.Stock.WidthMM, plan.Stock.HeightMM

	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.3fmm" height="%.3fmm" viewBox="0 0 %.3f %.3f">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, `  <title>Aperture 1:1 Kit Sheet %d (%s)</title>`+"\n", sheetIdx+1, xmlEscape(plan.Stock.Name))

	// Note: SVG Y-down maps CAD Y-up cleanly via h - y so profiles appear right-side-up.
	svgY := func(y float64) float64 { return h - y }

	// Layer 1: KERF_REF
	b.WriteString(`  <g id="KERF_REF" fill="none" stroke="#888888" stroke-width="0.10" stroke-dasharray="1.5,1.0">` + "\n")
	fmt.Fprintf(&b, `    <rect x="0" y="0" width="%.3f" height="%.3f"/>`+"\n", w, h)
	for _, pl := range sheet.Placements {
		writeSVGPolygon(&b, pl.NominalOuter, svgY)
		for _, nh := range pl.NominalCutouts {
			writeSVGPolygon(&b, nh, svgY)
		}
	}
	b.WriteString("  </g>\n")

	// Layer 2: CUT
	b.WriteString(`  <g id="CUT" fill="none" stroke="#d00000" stroke-width="0.15">` + "\n")
	for _, pl := range sheet.Placements {
		writeSVGPolygon(&b, pl.CutOuter, svgY)
		for _, ch := range pl.Cutouts {
			writeSVGPolygon(&b, ch, svgY)
		}
	}
	b.WriteString("  </g>\n")

	// Layer 3: GRAIN_ARROW
	b.WriteString(`  <g id="GRAIN_ARROW" fill="none" stroke="#0055cc" stroke-width="0.18">` + "\n")
	for _, pl := range sheet.Placements {
		partSpan := math.Max(pl.AABBMax.X-pl.AABBMin.X, pl.AABBMax.Y-pl.AABBMin.Y)
		arrowHalf := clampFloat(0.14*partSpan, 3.0, 14.0)
		gDir := pl.GrainDir
		if gDir.Norm() < 1e-6 {
			gDir = math3d.Vec2{X: 1, Y: 0}
		} else {
			gDir = gDir.Scale(1.0 / gDir.Norm())
		}
		gPerp := math3d.Vec2{X: -gDir.Y, Y: gDir.X}
		aStart := pl.LabelPosMM.Sub(gDir.Scale(arrowHalf))
		aEnd := pl.LabelPosMM.Add(gDir.Scale(arrowHalf))
		headLen := math.Max(1.5, 0.28*arrowHalf)
		h1 := aEnd.Sub(gDir.Scale(headLen)).Add(gPerp.Scale(0.45 * headLen))
		h2 := aEnd.Sub(gDir.Scale(headLen)).Sub(gPerp.Scale(0.45 * headLen))
		fmt.Fprintf(&b, `    <line x1="%.3f" y1="%.3f" x2="%.3f" y2="%.3f"/>`+"\n", aStart.X, svgY(aStart.Y), aEnd.X, svgY(aEnd.Y))
		fmt.Fprintf(&b, `    <polyline points="%.3f,%.3f %.3f,%.3f %.3f,%.3f"/>`+"\n",
			h1.X, svgY(h1.Y), aEnd.X, svgY(aEnd.Y), h2.X, svgY(h2.Y))
	}
	b.WriteString("  </g>\n")

	// Layer 4: ETCH_LABEL
	b.WriteString(`  <g id="ETCH_LABEL" fill="#007722" font-family="monospace">` + "\n")
	for _, pl := range sheet.Placements {
		textH := clampFloat(0.06*math.Min(pl.AABBMax.X-pl.AABBMin.X, pl.AABBMax.Y-pl.AABBMin.Y), 1.8, 4.5)
		lbl := pl.InstanceID
		if lbl == "" {
			lbl = pl.Label
		}
		fmt.Fprintf(&b, `    <text x="%.3f" y="%.3f" font-size="%.2f" text-anchor="middle">%s</text>`+"\n",
			pl.LabelPosMM.X, svgY(pl.LabelPosMM.Y+0.8*textH), textH, xmlEscape(lbl))
	}
	b.WriteString("  </g>\n</svg>\n")
	return b.Bytes(), nil
}

func writeSVGPolygon(b *bytes.Buffer, pts []math3d.Vec2, svgY func(float64) float64) {
	if len(pts) < 3 {
		return
	}
	b.WriteString(`    <polygon points="`)
	for i, p := range pts {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(b, "%.3f,%.3f", p.X, svgY(p.Y))
	}
	b.WriteString(`"/>` + "\n")
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// WriteNestedSheetDXF writes a 1:1 nested DXF atomically while rejecting ".."
// path traversal and symlink targets or ancestors.
func WriteNestedSheetDXF(outPath string, plan *NestPlan, sheetIdx int) error {
	if err := validateSafeOutputPath(outPath); err != nil {
		return err
	}
	data, err := ExportNestedSheetDXF(plan, sheetIdx)
	if err != nil {
		return err
	}
	return safeio.WriteFileAtomic(outPath, data, 0o644)
}

// WriteNestedSheetSVG writes a 1:1 millimeter nested SVG atomically while
// rejecting ".." path traversal and symlink targets or ancestors.
func WriteNestedSheetSVG(outPath string, plan *NestPlan, sheetIdx int) error {
	if err := validateSafeOutputPath(outPath); err != nil {
		return err
	}
	data, err := ExportNestedSheetSVG(plan, sheetIdx)
	if err != nil {
		return err
	}
	return safeio.WriteFileAtomic(outPath, data, 0o644)
}

func validateSafeOutputPath(outPath string) error {
	if err := safeio.ValidateSafePath(outPath); err != nil {
		return err
	}
	return safeio.RejectSymlinkAncestors(outPath)
}

// FoamWingCoreSpec defines a tapered/swept/twisted foam wing core panel for
// 4-axis (X, Y, U, V) synchronized CNC hot-wire cutting and template DAT output.
type FoamWingCoreSpec struct {
	Name              string            `json:"name"`
	RootAirfoil       model.AirfoilSpec `json:"root_airfoil"`
	TipAirfoil        model.AirfoilSpec `json:"tip_airfoil"`
	RootChordMM       float64           `json:"root_chord_mm"`
	TipChordMM        float64           `json:"tip_chord_mm"`
	RootTwistDeg      float64           `json:"root_twist_deg"`
	TipTwistDeg       float64           `json:"tip_twist_deg"`
	SpanMM            float64           `json:"span_mm"`
	SweepLEMM         float64           `json:"sweep_le_mm"`
	DihedralTipMM     float64           `json:"dihedral_tip_mm"`
	TowerSpanMM       float64           `json:"tower_span_mm"`        // Distance between XY and UV wire carriages (>= SpanMM)
	BlockOffsetLeftMM float64           `json:"block_offset_left_mm"` // Foam root face offset from XY tower
	WireKerfMM        float64           `json:"wire_kerf_mm"`
	LeadInMM          float64           `json:"lead_in_mm"`
	FeedMMPerMin      float64           `json:"feed_mm_per_min"`
	SyncPointsPerSide int               `json:"sync_points_per_side"`
}

// HotWireSyncPoint records one synchronized 4-axis carriage move (X,Y on left tower, U,V on right tower).
type HotWireSyncPoint struct {
	X, Y, U, V float64
}

// FoamHotWireOutput bundles the generated 4-axis CNC G-code, synchronized carriage
// trajectory, and 1:1 millimeter Selig .dat template files for root and tip ribs.
type FoamHotWireOutput struct {
	GCode   []byte             `json:"gcode"`
	RootDAT []byte             `json:"root_dat"`
	TipDAT  []byte             `json:"tip_dat"`
	Moves   []HotWireSyncPoint `json:"moves"`
}

// GenerateFoamHotWire4Axis generates a synchronized 4-axis (X, Y, U, V) CNC
// hot-wire toolpath with taper-aware wire kerf compensation, carriage-plane
// ruling projection, and Selig .dat root/tip coordinate files.
func GenerateFoamHotWire4Axis(spec FoamWingCoreSpec) (*FoamHotWireOutput, error) {
	if !isFinite(spec.RootChordMM) || !isFinite(spec.TipChordMM) || !isFinite(spec.SpanMM) ||
		spec.RootChordMM < 15.0 || spec.TipChordMM < 8.0 || spec.SpanMM < 15.0 {
		return nil, fmt.Errorf("%w: invalid root/tip chord or span", ErrInvalidHotWire)
	}
	if !isFinite(spec.SweepLEMM) || !isFinite(spec.DihedralTipMM) ||
		!isFinite(spec.RootTwistDeg) || !isFinite(spec.TipTwistDeg) {
		return nil, fmt.Errorf("%w: non-finite sweep/dihedral/twist", ErrInvalidHotWire)
	}
	towerSpan := spec.TowerSpanMM
	if towerSpan <= 0 {
		towerSpan = spec.SpanMM
	}
	offsetL := spec.BlockOffsetLeftMM
	if offsetL < 0 {
		offsetL = 0
	}
	if offsetL+spec.SpanMM > towerSpan+1e-6 {
		return nil, fmt.Errorf("%w: foam block (offset=%g + span=%g) exceeds tower_span_mm=%g",
			ErrInvalidHotWire, offsetL, spec.SpanMM, towerSpan)
	}

	nSide := spec.SyncPointsPerSide
	if nSide < 21 {
		nSide = 45
	}
	feed := spec.FeedMMPerMin
	if !isFinite(feed) || feed <= 0 {
		feed = 240.0
	}
	leadIn := spec.LeadInMM
	if !isFinite(leadIn) || leadIn <= 0 {
		leadIn = 15.0
	}
	kerf := spec.WireKerfMM
	if !isFinite(kerf) || kerf < 0 {
		kerf = 0.8
	}

	rootSpec := spec.RootAirfoil
	if rootSpec.Type == "" {
		rootSpec = model.AirfoilSpec{Type: "naca4", Code: "2412"}
	}
	tipSpec := spec.TipAirfoil
	if tipSpec.Type == "" {
		tipSpec = rootSpec
	}

	rootAF, err := airfoil.FromSpec(rootSpec, nSide)
	if err != nil || rootAF == nil {
		return nil, fmt.Errorf("%w: root airfoil: %v", ErrInvalidHotWire, err)
	}
	tipAF, err := airfoil.FromSpec(tipSpec, nSide)
	if err != nil || tipAF == nil {
		return nil, fmt.Errorf("%w: tip airfoil: %v", ErrInvalidHotWire, err)
	}

	// Build synchronized TE -> Upper -> LE -> Lower -> TE stations (2*nSide - 1 points).
	rootNom := buildSeligLoopMM(rootAF, spec.RootChordMM, spec.RootTwistDeg, 0, 0)
	tipNom := buildSeligLoopMM(tipAF, spec.TipChordMM, spec.TipTwistDeg, spec.SweepLEMM, spec.DihedralTipMM)
	if len(rootNom) != len(tipNom) || len(rootNom) < 8 {
		return nil, fmt.Errorf("%w: mismatched root/tip station count", ErrInvalidHotWire)
	}

	// Taper-adjusted wire melt kerf: slower end melts slightly wider kerf inversely with chord ratio.
	taper := clampFloat(spec.TipChordMM/spec.RootChordMM, 0.25, 4.0)
	rootHalfKerf := 0.5 * kerf
	tipHalfKerf := 0.5 * kerf * clampFloat(math.Sqrt(1.0/taper), 0.75, 1.60)
	rootCut := offsetOpenSyncPath(rootNom, rootHalfKerf)
	tipCut := offsetOpenSyncPath(tipNom, tipHalfKerf)

	// Project ruled wire line from foam block faces [z0=offsetL, z1=offsetL+SpanMM]
	// onto left carriage plane z=0 (X, Y) and right carriage plane z=towerSpan (U, V).
	z0 := offsetL
	dz := spec.SpanMM
	moves := make([]HotWireSyncPoint, 0, len(rootCut)+2)

	projectMove := func(pr, pt math3d.Vec2) HotWireSyncPoint {
		slope := pt.Sub(pr).Scale(1.0 / dz)
		xy := pr.Add(slope.Scale(0.0 - z0))
		uv := pr.Add(slope.Scale(towerSpan - z0))
		return HotWireSyncPoint{X: xy.X, Y: xy.Y, U: uv.X, V: uv.Y}
	}

	leadRoot := rootCut[0].Add(math3d.Vec2{X: leadIn, Y: 0})
	leadTip := tipCut[0].Add(math3d.Vec2{X: leadIn, Y: 0})
	startLead := projectMove(leadRoot, leadTip)
	moves = append(moves, startLead)
	for i := range rootCut {
		moves = append(moves, projectMove(rootCut[i], tipCut[i]))
	}
	moves = append(moves, startLead)

	name := sanitizeDXFText(spec.Name)
	if name == "" {
		name = "APERTURE_FOAM_CORE"
	}

	var g bytes.Buffer
	fmt.Fprintf(&g, "; Aperture 4-Axis Synchronized Foam-Core Hot-Wire Path (%s)\n", name)
	g.WriteString("G21 ; millimeters\nG90 ; absolute coordinates\n")
	fmt.Fprintf(&g, "G0 X%.4f Y%.4f U%.4f V%.4f\n", startLead.X, startLead.Y, startLead.U, startLead.V)
	for _, mv := range moves[1:] {
		fmt.Fprintf(&g, "G1 X%.4f Y%.4f U%.4f V%.4f F%.1f\n", mv.X, mv.Y, mv.U, mv.V, feed)
	}
	g.WriteString("M5 ; wire heat off\nM2\n")

	return &FoamHotWireOutput{
		GCode:   g.Bytes(),
		RootDAT: formatSeligDAT(name+" ROOT (mm)", rootNom),
		TipDAT:  formatSeligDAT(name+" TIP (mm)", tipNom),
		Moves:   moves,
	}, nil
}

// WriteFoamHotWireBundle writes <stem>.gcode, <stem>_root.dat, and <stem>_tip.dat
// inside outDir using safeio traversal and symlink checks.
func WriteFoamHotWireBundle(outDir, stem string, spec FoamWingCoreSpec) (*FoamHotWireOutput, error) {
	if err := safeio.ValidateStem(stem); err != nil {
		return nil, err
	}
	safeDir, err := safeio.EnsureSafeDir(outDir)
	if err != nil {
		return nil, err
	}
	res, err := GenerateFoamHotWire4Axis(spec)
	if err != nil {
		return nil, err
	}
	files := []struct {
		name string
		data []byte
	}{
		{stem + ".gcode", res.GCode},
		{stem + "_root.dat", res.RootDAT},
		{stem + "_tip.dat", res.TipDAT},
	}
	for _, f := range files {
		if err := safeio.WriteFileAtomic(filepath.Join(safeDir, f.name), f.data, 0o644); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func buildSeligLoopMM(af *airfoil.Section, chordMM, twistDeg, dxMM, dyMM float64) []math3d.Vec2 {
	rad := twistDeg * math.Pi / 180.0
	sinT, cosT := math.Sincos(rad)
	xform := func(p math3d.Vec2) math3d.Vec2 {
		dx := p.X - 0.25
		rx := 0.25 + dx*cosT + p.Y*sinT
		ry := -dx*sinT + p.Y*cosT
		return math3d.Vec2{X: dxMM + rx*chordMM, Y: dyMM + ry*chordMM}
	}
	// Selig order: TE -> Upper -> LE -> Lower -> TE (CCW in standard X-right, Y-up airfoil coords!).
	pts := make([]math3d.Vec2, 0, len(af.Upper)+len(af.Lower)-1)
	for i := len(af.Upper) - 1; i >= 0; i-- {
		pts = append(pts, xform(af.Upper[i]))
	}
	for i := 1; i < len(af.Lower); i++ {
		pts = append(pts, xform(af.Lower[i]))
	}
	return pts
}

func offsetOpenSyncPath(pts []math3d.Vec2, halfKerf float64) []math3d.Vec2 {
	n := len(pts)
	if n < 3 || halfKerf <= 1e-6 {
		return cloneVec2Slice(pts)
	}
	// TE -> Upper -> LE -> Lower -> TE is CCW, so outward normal of directed segment (pts[i] -> pts[i+1]) is (ty, -tx).
	out := make([]math3d.Vec2, n)
	for i := range n {
		var t math3d.Vec2
		switch i {
		case 0:
			t = pts[1].Sub(pts[0])
		case n - 1:
			t = pts[n-1].Sub(pts[n-2])
		default:
			t = pts[i+1].Sub(pts[i-1])
		}
		l := t.Norm()
		if l < 1e-9 {
			out[i] = pts[i]
			continue
		}
		tu := t.Scale(1.0 / l)
		outNormal := math3d.Vec2{X: tu.Y, Y: -tu.X}
		out[i] = pts[i].Add(outNormal.Scale(halfKerf))
	}
	return out
}

func formatSeligDAT(header string, pts []math3d.Vec2) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s\n", sanitizeDXFText(header))
	for _, p := range pts {
		fmt.Fprintf(&b, "  %.5f  %.5f\n", p.X, p.Y)
	}
	return b.Bytes()
}
