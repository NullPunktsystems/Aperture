package bridge

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/sheets"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/partplans"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// LaserCutPack bundles 1:1 millimeter laser/CNC DXF and SVG cutting sheets
// for all wing ribs and fuselage bulkheads of an AircraftModel.
type LaserCutPack struct {
	DXF           []byte            // Combined 1:1 mm multi-layer DXF of all ribs & bulkheads
	SVG           []byte            // Combined 1:1 mm SVG (1 user unit = 1 mm)
	Files         map[string][]byte // Individual + combined .dxf/.svg files ready for ZIP or disk
	RibCount      int               // Number of sliced wing rib OML contours
	BulkheadCount int               // Number of sliced fuselage bulkhead OML contours
	PartCount     int               // Number of airframe sub-assemblies included
}

// ExportLaserCutRibBulkheadPack generates a 1:1 millimeter laser-cutter DXF and SVG
// pack containing all wing airfoil ribs (with twist jig tabs and control-surface
// hinge terminations) and lofted fuselage bulkheads.
//
// Strictly preserves the C172 Free-Eval gate via evalgate.CheckSTEPOrDXFExport.
func ExportLaserCutRibBulkheadPack(m *model.AircraftModel) (*LaserCutPack, error) {
	if m == nil {
		return nil, errors.New("blueprint/bridge: nil AircraftModel")
	}
	if err := evalgate.CheckSTEPOrDXFExport(m); err != nil {
		return nil, err
	}

	parts := sheets.ExtractLaserCutParts(m)
	if len(parts) == 0 {
		return nil, errors.New("blueprint/bridge: aircraft model has no wing or fuselage geometry to slice")
	}

	files := make(map[string][]byte, len(parts)*2+2)
	var combinedContours []partplans.CuttingContour
	var ribCount, bulkheadCount int
	yOffsetMM := 0.0

	for i, p := range parts {
		slug := sanitizeSlug(p.ID, fmt.Sprintf("part_%02d", i+1))
		prefix := "ribs"
		if p.Category == "FUSELAGE_BULKHEADS" {
			prefix = "bulkheads"
		}
		for _, c := range p.Contours {
			if strings.EqualFold(c.Layer, "OML") || c.Layer == "" {
				if p.Category == "WING_RIBS" {
					ribCount++
				} else {
					bulkheadCount++
				}
			}
		}

		partDXF := evalgate.WatermarkDXF(renderContoursDXF1To1(p.Contours))
		partSVG := evalgate.WatermarkSVG(renderContoursSVG1To1(p.Name, p.Contours))
		files[fmt.Sprintf("%s_%s_1to1.dxf", prefix, slug)] = partDXF
		files[fmt.Sprintf("%s_%s_1to1.svg", prefix, slug)] = partSVG

		minX, minY, _, maxY, ok := contoursBoundsMM(p.Contours)
		if !ok {
			continue
		}
		dx := -minX + 10.0
		dy := yOffsetMM - minY + 10.0
		for _, c := range p.Contours {
			shifted := partplans.CuttingContour{
				Label:  c.Label,
				Layer:  c.Layer,
				Closed: c.Closed,
				Points: make([]math3d.Vec2, 0, len(c.Points)),
			}
			for _, pt := range c.Points {
				if isFiniteLaser(pt.X) && isFiniteLaser(pt.Y) {
					shifted.Points = append(shifted.Points, math3d.Vec2{X: pt.X + dx, Y: pt.Y + dy})
				}
			}
			if len(shifted.Points) >= 2 {
				combinedContours = append(combinedContours, shifted)
			}
		}
		yOffsetMM += math.Max(maxY-minY, 20.0) + 40.0
	}

	title := strings.TrimSpace(m.Meta.Name)
	if title == "" {
		title = strings.TrimSpace(m.Meta.ID)
	}
	if title == "" {
		title = "Aperture 1:1 Laser Pack"
	}

	combinedDXF := evalgate.WatermarkDXF(renderContoursDXF1To1(combinedContours))
	combinedSVG := evalgate.WatermarkSVG(renderContoursSVG1To1(title+" 1:1 Ribs & Bulkheads", combinedContours))
	files["all_ribs_bulkheads_1to1.dxf"] = combinedDXF
	files["all_ribs_bulkheads_1to1.svg"] = combinedSVG

	return &LaserCutPack{
		DXF:           combinedDXF,
		SVG:           combinedSVG,
		Files:         files,
		RibCount:      ribCount,
		BulkheadCount: bulkheadCount,
		PartCount:     len(parts),
	}, nil
}

// ExportModelDXF1To1 returns the combined 1:1 millimeter laser/CNC DXF for all
// wing ribs and fuselage bulkheads of m, preserving the C172 Free-Eval gate.
func ExportModelDXF1To1(m *model.AircraftModel) ([]byte, error) {
	pack, err := ExportLaserCutRibBulkheadPack(m)
	if err != nil {
		return nil, err
	}
	return pack.DXF, nil
}

// ExportLaserCutRibBulkheadZip builds a deterministic ZIP archive containing
// all per-part and combined 1:1 mm DXF and SVG laser-cutter sheets.
func ExportLaserCutRibBulkheadZip(m *model.AircraftModel) ([]byte, error) {
	pack, err := ExportLaserCutRibBulkheadPack(m)
	if err != nil {
		return nil, err
	}
	return buildDeterministicZip(pack.Files)
}

func isFiniteLaser(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func contoursBoundsMM(contours []partplans.CuttingContour) (minX, minY, maxX, maxY float64, ok bool) {
	minX, minY = math.Inf(1), math.Inf(1)
	maxX, maxY = math.Inf(-1), math.Inf(-1)
	for _, c := range contours {
		for _, p := range c.Points {
			if !isFiniteLaser(p.X) || !isFiniteLaser(p.Y) {
				continue
			}
			minX = math.Min(minX, p.X)
			minY = math.Min(minY, p.Y)
			maxX = math.Max(maxX, p.X)
			maxY = math.Max(maxY, p.Y)
			ok = true
		}
	}
	return minX, minY, maxX, maxY, ok
}

func sanitizeDXFLayer(layer string) string {
	s := strings.ToUpper(strings.TrimSpace(layer))
	if s == "" {
		return "OML"
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "OML"
	}
	return b.String()
}

// renderContoursDXF1To1 emits an AutoCAD DXF (R2018 AC1032, INSUNITS=4 mm)
// containing 1:1 millimeter LWPOLYLINE entities on their exact layers.
func renderContoursDXF1To1(contours []partplans.CuttingContour) []byte {
	var b bytes.Buffer
	b.Grow(len(contours)*256 + 512)
	b.WriteString("0\nSECTION\n2\nHEADER\n9\n$ACADVER\n1\nAC1032\n9\n$INSUNITS\n70\n4\n0\nENDSEC\n")
	b.WriteString("0\nSECTION\n2\nENTITIES\n")
	for _, c := range contours {
		pts := make([]math3d.Vec2, 0, len(c.Points))
		for _, p := range c.Points {
			if isFiniteLaser(p.X) && isFiniteLaser(p.Y) {
				pts = append(pts, p)
			}
		}
		if len(pts) < 2 {
			continue
		}
		layer := sanitizeDXFLayer(c.Layer)
		flag := 0
		if c.Closed {
			flag = 1
		}
		fmt.Fprintf(&b, "0\nLWPOLYLINE\n8\n%s\n90\n%d\n70\n%d\n", layer, len(pts), flag)
		for _, p := range pts {
			fmt.Fprintf(&b, "10\n%.4f\n20\n%.4f\n", p.X, p.Y)
		}
	}
	b.WriteString("0\nENDSEC\n0\nEOF\n")
	return b.Bytes()
}

// renderContoursSVG1To1 emits a lossless 1:1 millimeter SVG (1 user unit = 1 mm)
// suitable for laser cutters (LightBurn, Epilog, Trotec) and CNC nesting.
func renderContoursSVG1To1(title string, contours []partplans.CuttingContour) []byte {
	minX, minY, maxX, maxY, ok := contoursBoundsMM(contours)
	if !ok {
		minX, minY, maxX, maxY = 0, 0, 100, 100
	}
	const pad = 10.0
	w := math.Max(10.0, (maxX-minX)+2*pad)
	h := math.Max(10.0, (maxY-minY)+2*pad)

	var b bytes.Buffer
	b.Grow(len(contours)*256 + 512)
	fmt.Fprintf(&b,
		`<?xml version="1.0" encoding="UTF-8"?>`+"\n"+
			`<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.2f %.2f">`+"\n"+
			`<title>%s</title>`+"\n",
		w, h, w, h, html.EscapeString(title),
	)
	for _, c := range contours {
		pts := make([]math3d.Vec2, 0, len(c.Points))
		for _, p := range c.Points {
			if isFiniteLaser(p.X) && isFiniteLaser(p.Y) {
				pts = append(pts, p)
			}
		}
		if len(pts) < 2 {
			continue
		}
		layer := sanitizeDXFLayer(c.Layer)
		stroke := "#000000"
		switch layer {
		case "CUTOUT":
			stroke = "#0055cc"
		case "JIG_TAB":
			stroke = "#cc2200"
		case "BEND":
			stroke = "#008844"
		}
		tag := "polyline"
		if c.Closed {
			tag = "polygon"
		}
		fmt.Fprintf(&b, `<%s data-layer="%s" data-label="%s" fill="none" stroke="%s" stroke-width="0.25" points="`,
			tag, layer, html.EscapeString(c.Label), stroke)
		for i, p := range pts {
			if i > 0 {
				b.WriteByte(' ')
			}
			// Flip Y so +Z / +Y is up in SVG laser sheet coordinates.
			sx := (p.X - minX) + pad
			sy := (maxY - p.Y) + pad
			fmt.Fprintf(&b, "%.3f,%.3f", sx, sy)
		}
		b.WriteString("\"/>\n")
	}
	b.WriteString("</svg>\n")
	return b.Bytes()
}
