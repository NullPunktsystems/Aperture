package vector

import (
	"bytes"
	"fmt"
	"math"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
)

type svgSemanticGroup struct {
	id     string
	layers []standards.LayerStyle
}

func semanticGroupID(id standards.LayerID) string {
	switch id {
	case standards.LayerCenterline, standards.LayerDatumGrid, standards.LayerSectionCut, standards.LayerHatch:
		return "stations"
	case standards.LayerDimGDT, standards.LayerFastenerCallout, standards.LayerDFMFlag:
		return "dimensions"
	case standards.LayerTitleBlock:
		return "titleblock"
	default:
		return "outline"
	}
}

// svgUnitsPerMM scales SVG user-space coordinates by 10x (0.1 mm per user unit)
// while keeping physical width/height in millimeters. This avoids browser
// minimum-font-size clamping (< 6px) and FreeType sub-6px glyph collapse.
const svgUnitsPerMM = 10.0

// ExportSVG renders a SheetDocument to a millimeter-scaled layered SVG 1.1 document
// grouped into top-level semantic groups (outline, stations, dimensions, titleblock)
// with canonical engineering layers nested inside each group.
func ExportSVG(doc *SheetDocument) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("vector: nil SheetDocument")
	}
	w, h := doc.Spec.WidthMM, doc.Spec.HeightMM
	uw, uh := w*svgUnitsPerMM, h*svgUnitsPerMM
	var b bytes.Buffer
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>`+"\n")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.3f %.3f" shape-rendering="geometricPrecision" text-rendering="geometricPrecision">`+"\n", w, h, uw, uh)
	fmt.Fprintf(&b, `<metadata><aperture sheet="%s" rev="%s" prov="%s"/></metadata>`+"\n",
		xmlEscape(doc.SheetID), xmlEscape(doc.TitleBlock.RevisionID), xmlEscape(doc.TitleBlock.ProvenanceHash))
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%.3f" height="%.3f" fill="#FFFFFF"/>`+"\n", uw, uh)

	groups := []svgSemanticGroup{
		{id: "outline"},
		{id: "stations"},
		{id: "dimensions"},
		{id: "titleblock"},
	}
	groupIdx := map[string]int{
		"outline":    0,
		"stations":   1,
		"dimensions": 2,
		"titleblock": 3,
	}
	for _, st := range standards.CanonicalLayers() {
		idx := groupIdx[semanticGroupID(st.ID)]
		groups[idx].layers = append(groups[idx].layers, st)
	}

	// Flip Y axis so drafting bottom-left origin maps to SVG top-left origin.
	for _, grp := range groups {
		fmt.Fprintf(&b, `<g id="%s">`+"\n", grp.id)
		for _, st := range grp.layers {
			writeSVGLayer(&b, doc, st, h)
		}
		b.WriteString("</g>\n")
	}

	if len(doc.PartHitRegions) > 0 {
		b.WriteString(`<g id="part_hit_regions">` + "\n")
		for _, hr := range doc.PartHitRegions {
			rw := hr.BoundsMM.MaxX - hr.BoundsMM.MinX
			rh := hr.BoundsMM.MaxY - hr.BoundsMM.MinY
			if rw <= 0 || rh <= 0 {
				continue
			}
			fmt.Fprintf(&b, `  <g class="part-hit" data-part-id="%s" data-part-name="%s" data-part-number="%s" data-category="%s" data-target-sheet="%s">`+"\n",
				xmlEscape(hr.PartID), xmlEscape(hr.PartName), xmlEscape(hr.PartNumber), xmlEscape(hr.Category), xmlEscape(hr.TargetSheetID))
			fmt.Fprintf(&b, `    <rect x="%.3f" y="%.3f" width="%.3f" height="%.3f" fill="transparent" stroke="none"/>`+"\n",
				hr.BoundsMM.MinX*svgUnitsPerMM, (h-hr.BoundsMM.MaxY)*svgUnitsPerMM, rw*svgUnitsPerMM, rh*svgUnitsPerMM)
			b.WriteString("  </g>\n")
		}
		b.WriteString("</g>\n")
	}

	b.WriteString("</svg>\n")
	return b.Bytes(), nil
}

// svgLayerStroke returns the ASME Y14.5 / ISO 128-20 line weight (mm) and dash array
// for lossless SVG output, giving unmistakable visual hierarchy across layers.
func svgLayerStroke(st standards.LayerStyle) (float64, []float64) {
	switch st.ID {
	case standards.LayerOMLVisible:
		return 0.60, nil
	case standards.LayerSectionCut:
		return 0.60, []float64{14.0, 2.0, 2.0, 2.0, 2.0, 2.0}
	case standards.LayerTitleBlock:
		return 0.38, nil
	case standards.LayerIMLVisible:
		return 0.28, nil
	case standards.LayerHidden:
		return 0.25, []float64{3.5, 1.5}
	case standards.LayerCenterline, standards.LayerDatumGrid:
		return 0.20, []float64{12.0, 1.8, 2.2, 1.8}
	case standards.LayerDimGDT, standards.LayerFastenerCallout:
		return 0.20, nil
	case standards.LayerHatch:
		return 0.18, nil
	default:
		return st.WidthMM, st.DashMM
	}
}

func writeSVGLayer(b *bytes.Buffer, doc *SheetDocument, st standards.LayerStyle, h float64) {
	const s = svgUnitsPerMM
	widthMM, dashMM := svgLayerStroke(st)
	dashAttr := ""
	if len(dashMM) > 0 {
		var ds bytes.Buffer
		for i, v := range dashMM {
			if i > 0 {
				ds.WriteByte(',')
			}
			fmt.Fprintf(&ds, "%.2f", v*s)
		}
		dashAttr = fmt.Sprintf(` stroke-dasharray="%s"`, ds.String())
	}
	fmt.Fprintf(b, `  <g id="layer_%s" fill="none" stroke="%s" stroke-width="%.3f" stroke-linecap="round" stroke-linejoin="round"%s>`+"\n",
		string(st.ID), st.PrintHex, widthMM*s, dashAttr)

	for _, ln := range doc.Lines {
		if ln.Layer != st.ID {
			continue
		}
		fmt.Fprintf(b, `    <line x1="%.3f" y1="%.3f" x2="%.3f" y2="%.3f"/>`+"\n",
			ln.A.X*s, (h-ln.A.Y)*s, ln.B.X*s, (h-ln.B.Y)*s)
	}
	for _, pl := range doc.Polylines {
		if pl.Layer != st.ID || len(pl.Points) < 2 {
			continue
		}
		b.WriteString(`    <path d="`)
		for i, p := range pl.Points {
			if i == 0 {
				fmt.Fprintf(b, "M%.3f %.3f", p.X*s, (h-p.Y)*s)
			} else {
				fmt.Fprintf(b, " L%.3f %.3f", p.X*s, (h-p.Y)*s)
			}
		}
		if pl.Closed {
			b.WriteString(" Z")
		}
		if pl.Filled {
			fmt.Fprintf(b, `" fill="%s" stroke="none"/>`+"\n", st.PrintHex)
		} else {
			b.WriteString(`"/>` + "\n")
		}
	}
	for _, c := range doc.Circles {
		if c.Layer != st.ID {
			continue
		}
		fmt.Fprintf(b, `    <circle cx="%.3f" cy="%.3f" r="%.3f"/>`+"\n", c.Center.X*s, (h-c.Center.Y)*s, c.Radius*s)
	}
	for _, a := range doc.Arcs {
		if a.Layer != st.ID || a.Radius <= 0 {
			continue
		}
		x1 := (a.Center.X + a.Radius*math.Cos(a.StartRad)) * s
		y1 := (h - (a.Center.Y + a.Radius*math.Sin(a.StartRad))) * s
		x2 := (a.Center.X + a.Radius*math.Cos(a.EndRad)) * s
		y2 := (h - (a.Center.Y + a.Radius*math.Sin(a.EndRad))) * s
		delta := a.EndRad - a.StartRad
		for delta < 0 {
			delta += 2 * math.Pi
		}
		largeArc := 0
		if delta > math.Pi {
			largeArc = 1
		}
		rU := a.Radius * s
		fmt.Fprintf(b, `    <path d="M%.3f %.3f A%.3f %.3f 0 %d 0 %.3f %.3f"/>`+"\n",
			x1, y1, rU, rU, largeArc, x2, y2)
	}
	for _, bz := range doc.Beziers {
		if bz.Layer != st.ID {
			continue
		}
		fmt.Fprintf(b, `    <path d="M%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f"/>`+"\n",
			bz.P0.X*s, (h-bz.P0.Y)*s, bz.P1.X*s, (h-bz.P1.Y)*s, bz.P2.X*s, (h-bz.P2.Y)*s, bz.P3.X*s, (h-bz.P3.Y)*s)
	}
	for _, t := range doc.Texts {
		if t.Layer != st.ID {
			continue
		}
		anchor := "start"
		if t.Align == AlignCenter {
			anchor = "middle"
		} else if t.Align == AlignRight {
			anchor = "end"
		}
		tx, ty := t.Pos.X*s, (h-t.Pos.Y)*s
		rotDeg := t.AngleRad * 180.0 / math.Pi
		transformAttr := ""
		if math.Abs(rotDeg) > 1e-6 {
			transformAttr = fmt.Sprintf(` transform="rotate(%.2f %.3f %.3f)"`, -rotDeg, tx, ty)
		}
		weight := "500"
		if t.HeightMM >= 3.6 || st.ID == standards.LayerSectionCut {
			weight = "600"
		}
		fmt.Fprintf(b, `    <text x="%.3f" y="%.3f"%s font-family="'osifont', 'ISOCTEUR', 'DIN Alternate', 'TeX Gyre Heros Cn', 'DejaVu Sans Condensed', 'Liberation Sans', sans-serif" font-weight="%s" font-size="%.2f" letter-spacing="0.02em" fill="%s" stroke="none" text-anchor="%s" text-rendering="geometricPrecision">%s</text>`+"\n",
			tx, ty, transformAttr, weight, t.HeightMM*s, st.PrintHex, anchor, xmlEscape(t.Content))
	}
	b.WriteString("  </g>\n")
}
