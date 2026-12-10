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

// ExportSVG renders a SheetDocument to a millimeter-scaled layered SVG 1.1 document
// grouped into top-level semantic groups (outline, stations, dimensions, titleblock)
// with canonical engineering layers nested inside each group.
func ExportSVG(doc *SheetDocument) ([]byte, error) {
	if doc == nil {
		return nil, fmt.Errorf("vector: nil SheetDocument")
	}
	w, h := doc.Spec.WidthMM, doc.Spec.HeightMM
	var b bytes.Buffer
	fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?>`+"\n")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.3f %.3f" shape-rendering="geometricPrecision" text-rendering="geometricPrecision">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, `<metadata><aperture sheet="%s" rev="%s" prov="%s"/></metadata>`+"\n",
		xmlEscape(doc.SheetID), xmlEscape(doc.TitleBlock.RevisionID), xmlEscape(doc.TitleBlock.ProvenanceHash))
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%.3f" height="%.3f" fill="#FFFFFF"/>`+"\n", w, h)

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
				hr.BoundsMM.MinX, h-hr.BoundsMM.MaxY, rw, rh)
			b.WriteString("  </g>\n")
		}
		b.WriteString("</g>\n")
	}

	b.WriteString("</svg>\n")
	return b.Bytes(), nil
}

// svgLayerStroke returns the ASME Y14.5 / ISO 128 line weight (mm) and dash array
// for lossless SVG output, giving unmistakable visual hierarchy across layers.
func svgLayerStroke(st standards.LayerStyle) (float64, []float64) {
	switch st.ID {
	case standards.LayerOMLVisible:
		return 0.70, nil
	case standards.LayerIMLVisible:
		return 0.35, nil
	case standards.LayerHidden:
		return 0.20, []float64{3.0, 1.5}
	case standards.LayerCenterline:
		return 0.18, []float64{10.0, 1.5, 2.0, 1.5}
	case standards.LayerSectionCut:
		return 0.45, []float64{12.0, 2.0, 2.0, 2.0}
	case standards.LayerDimGDT:
		return 0.22, nil
	case standards.LayerHatch:
		return 0.18, nil
	case standards.LayerTitleBlock:
		return 0.35, nil
	default:
		return st.WidthMM, st.DashMM
	}
}

func writeSVGLayer(b *bytes.Buffer, doc *SheetDocument, st standards.LayerStyle, h float64) {
	widthMM, dashMM := svgLayerStroke(st)
	dashAttr := ""
	if len(dashMM) > 0 {
		var ds bytes.Buffer
		for i, v := range dashMM {
			if i > 0 {
				ds.WriteByte(',')
			}
			fmt.Fprintf(&ds, "%.2f", v)
		}
		dashAttr = fmt.Sprintf(` stroke-dasharray="%s"`, ds.String())
	}
	fmt.Fprintf(b, `  <g id="layer_%s" fill="none" stroke="%s" stroke-width="%.3f" stroke-linecap="round" stroke-linejoin="round"%s>`+"\n",
		string(st.ID), st.PrintHex, widthMM, dashAttr)

	for _, ln := range doc.Lines {
		if ln.Layer != st.ID {
			continue
		}
		fmt.Fprintf(b, `    <line x1="%.3f" y1="%.3f" x2="%.3f" y2="%.3f"/>`+"\n",
			ln.A.X, h-ln.A.Y, ln.B.X, h-ln.B.Y)
	}
	for _, pl := range doc.Polylines {
		if pl.Layer != st.ID || len(pl.Points) < 2 {
			continue
		}
		b.WriteString(`    <path d="`)
		for i, p := range pl.Points {
			if i == 0 {
				fmt.Fprintf(b, "M%.3f %.3f", p.X, h-p.Y)
			} else {
				fmt.Fprintf(b, " L%.3f %.3f", p.X, h-p.Y)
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
		fmt.Fprintf(b, `    <circle cx="%.3f" cy="%.3f" r="%.3f"/>`+"\n", c.Center.X, h-c.Center.Y, c.Radius)
	}
	for _, a := range doc.Arcs {
		if a.Layer != st.ID || a.Radius <= 0 {
			continue
		}
		x1 := a.Center.X + a.Radius*math.Cos(a.StartRad)
		y1 := h - (a.Center.Y + a.Radius*math.Sin(a.StartRad))
		x2 := a.Center.X + a.Radius*math.Cos(a.EndRad)
		y2 := h - (a.Center.Y + a.Radius*math.Sin(a.EndRad))
		delta := a.EndRad - a.StartRad
		for delta < 0 {
			delta += 2 * math.Pi
		}
		largeArc := 0
		if delta > math.Pi {
			largeArc = 1
		}
		fmt.Fprintf(b, `    <path d="M%.3f %.3f A%.3f %.3f 0 %d 0 %.3f %.3f"/>`+"\n",
			x1, y1, a.Radius, a.Radius, largeArc, x2, y2)
	}
	for _, bz := range doc.Beziers {
		if bz.Layer != st.ID {
			continue
		}
		fmt.Fprintf(b, `    <path d="M%.3f %.3f C%.3f %.3f %.3f %.3f %.3f %.3f"/>`+"\n",
			bz.P0.X, h-bz.P0.Y, bz.P1.X, h-bz.P1.Y, bz.P2.X, h-bz.P2.Y, bz.P3.X, h-bz.P3.Y)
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
		tx, ty := t.Pos.X, h-t.Pos.Y
		rotDeg := t.AngleRad * 180.0 / math.Pi
		transformAttr := ""
		if math.Abs(rotDeg) > 1e-6 {
			transformAttr = fmt.Sprintf(` transform="rotate(%.2f %.3f %.3f)"`, -rotDeg, tx, ty)
		}
		fmt.Fprintf(b, `    <text x="%.3f" y="%.3f"%s font-family="'JetBrains Mono', 'DejaVu Sans Mono', 'Liberation Mono', monospace" font-weight="500" font-size="%.2f" fill="%s" stroke="none" text-anchor="%s" text-rendering="geometricPrecision">%s</text>`+"\n",
			tx, ty, transformAttr, t.HeightMM, st.PrintHex, anchor, xmlEscape(t.Content))
	}
	b.WriteString("  </g>\n")
}
