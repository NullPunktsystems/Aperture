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
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.3f %.3f">`+"\n", w, h, w, h)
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

	b.WriteString("</svg>\n")
	return b.Bytes(), nil
}

func writeSVGLayer(b *bytes.Buffer, doc *SheetDocument, st standards.LayerStyle, h float64) {
	dashAttr := ""
	if len(st.DashMM) > 0 {
		var ds bytes.Buffer
		for i, v := range st.DashMM {
			if i > 0 {
				ds.WriteByte(',')
			}
			fmt.Fprintf(&ds, "%.2f", v)
		}
		dashAttr = fmt.Sprintf(` stroke-dasharray="%s"`, ds.String())
	}
	fmt.Fprintf(b, `  <g id="layer_%s" fill="none" stroke="%s" stroke-width="%.3f" stroke-linecap="round" stroke-linejoin="round"%s>`+"\n",
		string(st.ID), st.PrintHex, st.WidthMM, dashAttr)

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
		b.WriteString(`"/>` + "\n")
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
		fmt.Fprintf(b, `    <text x="%.3f" y="%.3f"%s font-family="monospace" font-size="%.2f" fill="%s" stroke="none" text-anchor="%s">%s</text>`+"\n",
			tx, ty, transformAttr, t.HeightMM, st.PrintHex, anchor, xmlEscape(t.Content))
	}
	b.WriteString("  </g>\n")
}
