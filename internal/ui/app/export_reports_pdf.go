package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/standards"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BuildAeroStabilityReportMarkdown generates a deterministic Markdown summary
// report combining 3-view dimensions, SAWE mass/CG table, aero polars, trim,
// stability derivatives, and flight/structural margins.
func (c *Controller) BuildAeroStabilityReportMarkdown() ([]byte, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return nil, err
	}
	pol := c.BuildAeroPolarsExport()
	stab := c.BuildStabilityExport()
	sawe := c.BuildSAWEMassExport()

	var m *model.AircraftModel
	if c != nil && c.Store != nil {
		m = c.Store.Snapshot()
	}
	var vnMax, vnMin, minMoS, wingboxKg, vfMS, qdKPa float64
	var vnStd string
	if c != nil {
		c.mu.RLock()
		vnStd = string(c.LiveVn.Standard)
		vnMax = finiteOrZero(c.LiveVn.NMax)
		vnMin = finiteOrZero(c.LiveVn.NMin)
		if c.LiveStruct != nil {
			minMoS = finiteOrZero(c.LiveStruct.Sizing.MinOverallMoS)
			wingboxKg = finiteOrZero(c.LiveStruct.Sizing.WingboxMassKg)
			vfMS = finiteOrZero(c.LiveStruct.Flutter.FlutterSpeedMS)
			qdKPa = finiteOrZero(c.LiveStruct.StaticAero.QDivergencePa / 1000.0)
		}
		c.mu.RUnlock()
	}

	lengthM, spanM, heightM := computeAircraftExtents(m)
	var sb strings.Builder
	title := stab.ModelName
	if title == "" {
		title = "Untitled Aircraft"
	}
	fmt.Fprintf(&sb, "# Aperture Aero & Stability Summary Report: %s\n\n", title)
	fmt.Fprintf(&sb, "- Revision: `%s`\n", stab.RevisionID)
	fmt.Fprintf(&sb, "- Condition: Mach %.2f | Alt %.0f m | TAS %.1f m/s | Re %.2e\n\n",
		stab.Mach, stab.AltM, stab.VelocityMS, stab.Reynolds)

	sb.WriteString("## 1. 3-View Principal Dimensions\n\n")
	sb.WriteString("| Dimension | Value |\n| :--- | ---: |\n")
	fmt.Fprintf(&sb, "| Overall Length (X) | %.3f m |\n", lengthM)
	fmt.Fprintf(&sb, "| Overall Span (Y) | %.3f m |\n", spanM)
	fmt.Fprintf(&sb, "| Overall Height (Z) | %.3f m |\n", heightM)
	fmt.Fprintf(&sb, "| Reference Area (SRef) | %.3f m2 |\n", stab.SRefM2)
	fmt.Fprintf(&sb, "| Mean Aerodynamic Chord (MAC) | %.3f m |\n\n", stab.MAC)

	sb.WriteString("## 2. Mass, CG & SAWE RP-8A Inertia Breakdown\n\n")
	fmt.Fprintf(&sb, "- Total Mass: **%.2f kg** (Fuel: %.2f kg, Payload: %.2f kg)\n", sawe.TotalMassKg, sawe.FuelKg, sawe.PayloadKg)
	fmt.Fprintf(&sb, "- Composite CG (CAD): `(%.3f, %.3f, %.3f) m` (%.1f%% MAC)\n", sawe.CGCAD[0], sawe.CGCAD[1], sawe.CGCAD[2], sawe.CGPctMAC)
	fmt.Fprintf(&sb, "- Inertia Tensor: `Ixx=%.1f`, `Iyy=%.1f`, `Izz=%.1f`, `Ixz=%.1f` kg*m2\n\n", sawe.Ixx, sawe.Iyy, sawe.Izz, sawe.Ixz)
	if len(sawe.Items) > 0 {
		sb.WriteString("| Item | Category | Mass (kg) | % MTOW | X (m) | Y (m) | Z (m) |\n")
		sb.WriteString("| :--- | :--- | ---: | ---: | ---: | ---: | ---: |\n")
		for _, it := range sawe.Items {
			fmt.Fprintf(&sb, "| %s | %s | %.2f | %.1f%% | %.3f | %.3f | %.3f |\n",
				it.Name, it.Category, it.MassKg, it.PctMTOW, it.Xm, it.Ym, it.Zm)
		}
		sb.WriteString("\n")
	}

	sb.WriteString("## 3. Aerodynamic Polars\n\n")
	fmt.Fprintf(&sb, "- `(L/D)_max = %.2f`, `CD0 = %.4f`, `CD_wave = %.4f`, `Oswald e = %.3f`, `M_dd = %.3f`\n\n",
		pol.LDMax, pol.CD0Total, pol.CDWave, pol.OswaldE, stab.Mdd)
	sb.WriteString("| Alpha (deg) | CL | CD_total | CD_i | L/D |\n| ---: | ---: | ---: | ---: | ---: |\n")
	for _, pt := range pol.Points {
		fmt.Fprintf(&sb, "| %.2f | %.4f | %.5f | %.5f | %.2f |\n",
			pt.AlphaDeg, pt.CL, pt.CDTotal, pt.CDi, pt.LOverD)
	}
	sb.WriteString("\n")

	sb.WriteString("## 4. Stability Derivatives & Trim\n\n")
	sb.WriteString("| Metric | Value |\n| :--- | ---: |\n")
	fmt.Fprintf(&sb, "| X_CG / X_NP | %.3f m / %.3f m |\n", stab.XCG, stab.XNP)
	fmt.Fprintf(&sb, "| Static Margin | %.2f%% MAC |\n", stab.StaticMarginPct)
	fmt.Fprintf(&sb, "| CL_alpha | %.4f /rad |\n", stab.CLAlpha)
	fmt.Fprintf(&sb, "| Cm0 / Cm_alpha | %+.4f / %+.4f /rad |\n", stab.Cm0, stab.CmAlpha)
	fmt.Fprintf(&sb, "| Cn_beta / Cl_beta | %+.4f / %+.4f /rad |\n", stab.CnBeta, stab.ClBeta)
	fmt.Fprintf(&sb, "| Trim Alpha / Deflection | %.2f deg / %+.2f deg (%s, converged=%v) |\n",
		stab.TrimAlphaDeg, stab.TrimDeflDeg, stab.TrimSlotName, stab.TrimConverged)
	fmt.Fprintf(&sb, "| Trim CL / CD | %.4f / %.5f |\n\n", stab.TrimCL, stab.TrimCD)

	sb.WriteString("## 5. Flight Control & Structural Margins\n\n")
	sb.WriteString("| Margin | Value |\n| :--- | ---: |\n")
	fmt.Fprintf(&sb, "| FBW Gain / Phase Margin | %.2f dB / %.1f deg (MIL-9490=%v) |\n",
		stab.GainMarginDB, stab.PhaseMarginDeg, stab.MIL9490Pass)
	fmt.Fprintf(&sb, "| Structural Min Overall MoS | %+.2f |\n", minMoS)
	fmt.Fprintf(&sb, "| Wingbox Mass | %.1f kg |\n", wingboxKg)
	fmt.Fprintf(&sb, "| Flutter Speed Vf / Divergence qD | %.1f m/s / %.1f kPa |\n", vfMS, qdKPa)
	fmt.Fprintf(&sb, "| V-n Envelope (%s) | +%.1fg / %.1fg |\n", vnStd, vnMax, vnMin)

	return []byte(sb.String()), nil
}

// BuildAeroStabilityReportPDF generates a deterministic ISO 19005-1 PDF/A-1b
// Aero & Stability Summary Report sheet combining a 3-view orthographic drawing,
// polar plots, SAWE mass/CG table, stability derivatives, trim, and margins.
func (c *Controller) BuildAeroStabilityReportPDF() ([]byte, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureAeroReport); err != nil {
		return nil, err
	}
	pol := c.BuildAeroPolarsExport()
	stab := c.BuildStabilityExport()
	sawe := c.BuildSAWEMassExport()

	var m *model.AircraftModel
	if c != nil && c.Store != nil {
		m = c.Store.Snapshot()
	}
	var vnMax, vnMin, minMoS, wingboxKg, vfMS, qdKPa float64
	if c != nil {
		c.mu.RLock()
		vnMax = finiteOrZero(c.LiveVn.NMax)
		vnMin = finiteOrZero(c.LiveVn.NMin)
		if c.LiveStruct != nil {
			minMoS = finiteOrZero(c.LiveStruct.Sizing.MinOverallMoS)
			wingboxKg = finiteOrZero(c.LiveStruct.Sizing.WingboxMassKg)
			vfMS = finiteOrZero(c.LiveStruct.Flutter.FlutterSpeedMS)
			qdKPa = finiteOrZero(c.LiveStruct.StaticAero.QDivergencePa / 1000.0)
		}
		c.mu.RUnlock()
	}

	title := stab.ModelName
	if title == "" {
		title = "APERTURE AIRCRAFT"
	}
	tb := standards.TitleBlockData{
		DrawingNumber: "RPT-AERO-001",
		DrawingTitle:  "AERO & STABILITY SUMMARY: " + strings.ToUpper(title),
		Revision:      "A",
		ScaleLabel:    "NTS",
		SheetNumber:   1,
		TotalSheets:   1,
		Projection:    standards.ProjectionThirdAngle,
		Units:         standards.UnitsMM,
		ReleaseStatus: standards.ReleaseProduction,
		DesignedBy:    "Aperture IDE",
		ReleaseDate:   time.Now().UTC().Format("2006-01-02"),
		MassKg:        sawe.TotalMassKg,
		RevisionID:    stab.RevisionID,
	}
	doc := vector.NewSheetDocument("RPT-AERO-001", 1, standards.FormatISOA3, tb)
	doc.BuildChrome()

	// Top-Left: 3-View Orthographic Drawing (x=18..205, y=155..278)
	drawReportBox(doc, 18, 155, 187, 123, "1. 3-VIEW ORTHOGRAPHIC GEOMETRY")
	drawReport3View(doc, m, 22, 160, 179, 108)

	// Top-Right: Aero Polars (CL vs Alpha and CL vs CD) (x=212..402, y=155..278)
	drawReportBox(doc, 212, 155, 190, 123, fmt.Sprintf("2. AERO POLARS (M=%.2f, L/D=%.1f, CD0=%.4f)", pol.Mach, pol.LDMax, pol.CD0Total))
	drawReportMiniPlot(doc, 222, 166, 80, 98, "CL vs Alpha (deg)", pol.Points, false)
	drawReportMiniPlot(doc, 314, 166, 80, 98, "Drag Polar (CL vs CD)", pol.Points, true)

	// Bottom-Left: SAWE RP-8A Mass, CG & Inertia Table (x=18..205, y=20..148)
	drawReportBox(doc, 18, 20, 187, 128, "3. MASS, CG & SAWE RP-8A INERTIA")
	massLines := []string{
		fmt.Sprintf("TOTAL MASS: %.1f kg   FUEL: %.1f kg   PAYLOAD: %.1f kg", sawe.TotalMassKg, sawe.FuelKg, sawe.PayloadKg),
		fmt.Sprintf("CG (CAD): X=%.3f  Y=%.3f  Z=%.3f m  (%.1f%% MAC)", sawe.CGCAD[0], sawe.CGCAD[1], sawe.CGCAD[2], sawe.CGPctMAC),
		fmt.Sprintf("INERTIA: Ixx=%.0f  Iyy=%.0f  Izz=%.0f  Ixz=%.0f kg*m2", sawe.Ixx, sawe.Iyy, sawe.Izz, sawe.Ixz),
		"ITEM                 CAT        MASS(kg)  %MTOW   X(m)",
	}
	maxItems := len(sawe.Items)
	if maxItems > 10 {
		maxItems = 10
	}
	for i := 0; i < maxItems; i++ {
		it := sawe.Items[i]
		name := it.Name
		if len(name) > 19 {
			name = name[:19]
		}
		cat := it.Category
		if len(cat) > 9 {
			cat = cat[:9]
		}
		massLines = append(massLines, fmt.Sprintf("%-19s  %-9s  %8.1f  %5.1f  %6.2f", name, cat, it.MassKg, it.PctMTOW, it.Xm))
	}
	drawReportLines(doc, 22, 134, 7.2, 2.8, massLines)

	// Bottom-Right: Stability Derivatives, Trim & Margins (above title block, x=212..402, y=72..148)
	drawReportBox(doc, 212, 72, 190, 76, "4. STABILITY, TRIM & MARGINS")
	stabLines := []string{
		fmt.Sprintf("COND: M=%.2f  ALT=%.0fm  TAS=%.1fm/s  Re=%.2e", stab.Mach, stab.AltM, stab.VelocityMS, stab.Reynolds),
		fmt.Sprintf("X_CG=%.3fm  X_NP=%.3fm  SM=%.1f%% MAC  SRef=%.2fm2", stab.XCG, stab.XNP, stab.StaticMarginPct, stab.SRefM2),
		fmt.Sprintf("CLa=%.3f/rad  Cm0=%+.4f  Cma=%+.4f  Cnb=%+.4f  Clb=%+.4f", stab.CLAlpha, stab.Cm0, stab.CmAlpha, stab.CnBeta, stab.ClBeta),
		fmt.Sprintf("TRIM: a=%.2f deg  de=%+.2f deg (%s)  CL=%.3f  conv=%v", stab.TrimAlphaDeg, stab.TrimDeflDeg, stab.TrimSlotName, stab.TrimCL, stab.TrimConverged),
		fmt.Sprintf("FBW: GM=%.1fdB  PM=%.1fdeg  MIL-9490=%v  HQ=L%d", stab.GainMarginDB, stab.PhaseMarginDeg, stab.MIL9490Pass, stab.HQLevel),
		fmt.Sprintf("STRUCT: MoS=%+.2f  WB=%.0fkg  Vf=%.0fm/s  qD=%.1fkPa  Vn=+%.1f/%.1fg", minMoS, wingboxKg, vfMS, qdKPa, vnMax, vnMin),
	}
	drawReportLines(doc, 216, 134, 9.5, 2.8, stabLines)

	return vector.ExportPDFA(doc)
}

func drawReportBox(doc *vector.SheetDocument, x, y, w, h float64, header string) {
	doc.AddRect(standards.LayerTitleBlock, x, y, w, h)
	doc.AddLine(standards.LayerTitleBlock, x, y+h-8, x+w, y+h-8)
	doc.AddText(standards.LayerTitleBlock, x+3, y+h-5.8, 3.0, vector.AlignLeft, header, false)
}

func drawReportLines(doc *vector.SheetDocument, x, startY, stepY, textH float64, lines []string) {
	y := startY
	for _, ln := range lines {
		doc.AddText(standards.LayerDimGDT, x, y, textH, vector.AlignLeft, ln, false)
		y -= stepY
	}
}

func computeAircraftExtents(m *model.AircraftModel) (lengthM, spanM, heightM float64) {
	if m == nil {
		return 0, 0, 0
	}
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	minZ, maxZ := math.Inf(1), math.Inf(-1)
	expand := func(x, y, z float64) {
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
		if z < minZ {
			minZ = z
		}
		if z > maxZ {
			maxZ = z
		}
	}
	for _, f := range m.Geometry.Fuselages {
		for _, s := range f.Sections {
			x := f.OriginCAD.X + s.StationX
			y := f.OriginCAD.Y + s.OffsetY
			z := f.OriginCAD.Z + s.CenterZ
			hw := s.Width * 0.5
			hh := s.Height * 0.5
			expand(x, y-hw, z-hh)
			expand(x, y+hw, z+hh)
		}
	}
	for _, w := range m.Geometry.Wings {
		xLE := w.OriginCAD.X
		yCur := w.OriginCAD.Y
		zCur := w.OriginCAD.Z
		for i, s := range w.Sections {
			if i > 0 {
				dy := s.SpanY - w.Sections[i-1].SpanY
				xLE += dy * math.Tan(w.Sections[i-1].SweepRad)
				zCur += dy * math.Tan(w.Sections[i-1].Dihedral)
			}
			y := yCur + s.SpanY
			expand(xLE, y, zCur)
			expand(xLE+s.Chord, y, zCur)
			if w.Symmetric {
				expand(xLE, -y, zCur)
				expand(xLE+s.Chord, -y, zCur)
			}
		}
	}
	if math.IsInf(minX, 0) {
		return 0, 0, 0
	}
	return finiteOrZero(maxX - minX), finiteOrZero(maxY - minY), finiteOrZero(maxZ - minZ)
}

func drawReport3View(doc *vector.SheetDocument, m *model.AircraftModel, x, y, w, h float64) {
	if m == nil || (len(m.Geometry.Fuselages) == 0 && len(m.Geometry.Wings) == 0) {
		doc.AddText(standards.LayerDimGDT, x+4, y+h*0.5, 3.0, vector.AlignLeft, "NO GEOMETRY PRESENT", false)
		return
	}
	lenM, spanM, heightM := computeAircraftExtents(m)
	maxDim := math.Max(lenM, math.Max(spanM, heightM))
	if maxDim < 1e-3 {
		maxDim = 1.0
	}
	topCX, topCY := x+w*0.28, y+h*0.52
	sideCX, sideCY := x+w*0.76, y+h*0.72
	frontCX, frontCY := x+w*0.76, y+h*0.26
	scaleTop := math.Min((w*0.48)/maxDim, (h*0.82)/maxDim)
	scaleSub := math.Min((w*0.40)/maxDim, (h*0.38)/maxDim)

	doc.AddText(standards.LayerDimGDT, x+3, y+h-4, 2.5, vector.AlignLeft, "TOP VIEW", false)
	doc.AddText(standards.LayerDimGDT, x+w*0.54, y+h-4, 2.5, vector.AlignLeft, "SIDE VIEW", false)
	doc.AddText(standards.LayerDimGDT, x+w*0.54, y+h*0.45, 2.5, vector.AlignLeft, "FRONT VIEW", false)

	midX := lenM * 0.5
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) < 2 {
			continue
		}
		var topPos, topNeg, sideTop, sideBot []math3d.Vec2
		for _, s := range f.Sections {
			sx := f.OriginCAD.X + s.StationX - midX
			sy := f.OriginCAD.Y + s.OffsetY
			sz := f.OriginCAD.Z + s.CenterZ
			topPos = append(topPos, math3d.Vec2{X: topCX + sx*scaleTop, Y: topCY + (sy+s.Width*0.5)*scaleTop})
			topNeg = append(topNeg, math3d.Vec2{X: topCX + sx*scaleTop, Y: topCY + (sy-s.Width*0.5)*scaleTop})
			sideTop = append(sideTop, math3d.Vec2{X: sideCX + sx*scaleSub, Y: sideCY + (sz+s.Height*0.5)*scaleSub})
			sideBot = append(sideBot, math3d.Vec2{X: sideCX + sx*scaleSub, Y: sideCY + (sz-s.Height*0.5)*scaleSub})
		}
		doc.AddPolyline(standards.LayerOMLVisible, topPos, false)
		doc.AddPolyline(standards.LayerOMLVisible, topNeg, false)
		doc.AddPolyline(standards.LayerOMLVisible, sideTop, false)
		doc.AddPolyline(standards.LayerOMLVisible, sideBot, false)
		maxR := 0.0
		for _, s := range f.Sections {
			r := 0.25 * (s.Width + s.Height)
			if r > maxR {
				maxR = r
			}
		}
		if maxR > 1e-3 {
			doc.AddCircle(standards.LayerOMLVisible, frontCX+f.OriginCAD.Y*scaleSub, frontCY+f.OriginCAD.Z*scaleSub, maxR*scaleSub)
		}
	}

	for _, wg := range m.Geometry.Wings {
		if len(wg.Sections) < 2 {
			continue
		}
		sides := []float64{1.0}
		if wg.Symmetric {
			sides = append(sides, -1.0)
		}
		for _, sign := range sides {
			var lePts, tePts, frontPts []math3d.Vec2
			xLE := wg.OriginCAD.X
			zCur := wg.OriginCAD.Z
			for i, s := range wg.Sections {
				if i > 0 {
					dy := s.SpanY - wg.Sections[i-1].SpanY
					xLE += dy * math.Tan(wg.Sections[i-1].SweepRad)
					zCur += dy * math.Tan(wg.Sections[i-1].Dihedral)
				}
				yAbs := sign * (wg.OriginCAD.Y + s.SpanY)
				lePts = append(lePts, math3d.Vec2{X: topCX + (xLE-midX)*scaleTop, Y: topCY + yAbs*scaleTop})
				tePts = append(tePts, math3d.Vec2{X: topCX + (xLE+s.Chord-midX)*scaleTop, Y: topCY + yAbs*scaleTop})
				frontPts = append(frontPts, math3d.Vec2{X: frontCX + yAbs*scaleSub, Y: frontCY + zCur*scaleSub})
			}
			var poly []math3d.Vec2
			poly = append(poly, lePts...)
			for i := len(tePts) - 1; i >= 0; i-- {
				poly = append(poly, tePts[i])
			}
			doc.AddPolyline(standards.LayerOMLVisible, poly, true)
			doc.AddPolyline(standards.LayerOMLVisible, frontPts, false)
		}
	}
}

func drawReportMiniPlot(doc *vector.SheetDocument, x, y, w, h float64, title string, pts []PolarPointRow, dragPolar bool) {
	doc.AddRect(standards.LayerCenterline, x, y, w, h)
	doc.AddText(standards.LayerDimGDT, x+2, y+h+2.2, 2.5, vector.AlignLeft, title, false)
	if len(pts) < 2 {
		doc.AddText(standards.LayerDimGDT, x+4, y+h*0.5, 2.5, vector.AlignLeft, "NO POLAR DATA", false)
		return
	}
	xs := make([]float64, len(pts))
	ys := make([]float64, len(pts))
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for i, p := range pts {
		xv, yv := p.AlphaDeg, p.CL
		if dragPolar {
			xv, yv = p.CDTotal, p.CL
		}
		xs[i], ys[i] = xv, yv
		if xv < minX {
			minX = xv
		}
		if xv > maxX {
			maxX = xv
		}
		if yv < minY {
			minY = yv
		}
		if yv > maxY {
			maxY = yv
		}
	}
	if maxX-minX < 1e-6 {
		maxX = minX + 1.0
	}
	if maxY-minY < 1e-6 {
		maxY = minY + 1.0
	}
	pad := 5.0
	pw, ph := w-2*pad, h-2*pad
	curve := make([]math3d.Vec2, len(pts))
	for i := range pts {
		u := (xs[i] - minX) / (maxX - minX)
		v := (ys[i] - minY) / (maxY - minY)
		curve[i] = math3d.Vec2{X: x + pad + u*pw, Y: y + pad + v*ph}
	}
	doc.AddPolyline(standards.LayerOMLVisible, curve, false)
	doc.AddText(standards.LayerDimGDT, x+1, y-3.8, 2.2, vector.AlignLeft, fmt.Sprintf("%.2f", minX), false)
	doc.AddText(standards.LayerDimGDT, x+w-1, y-3.8, 2.2, vector.AlignRight, fmt.Sprintf("%.2f", maxX), false)
}
