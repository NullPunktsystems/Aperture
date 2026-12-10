// Package vector implements Aperture's pure-Go 2D drafting vector IR
// (SheetDocument) and deterministic exporters for ISO 19005-1 PDF/A-1b,
// AutoCAD DXF AC1032 (R2018), and SVG 1.1.
package vector

import (
	"fmt"
	"math"

	"github.com/cinderflaer/aperture/pkg/blueprint/standards"
	"github.com/cinderflaer/aperture/pkg/math3d"
)

// Line is a straight 2D vector segment in sheet millimeters (origin bottom-left).
type Line struct {
	Layer standards.LayerID `json:"layer"`
	A     math3d.Vec2       `json:"a"`
	B     math3d.Vec2       `json:"b"`
}

// Polyline is an open or closed sequence of 2D vertices in sheet millimeters.
type Polyline struct {
	Layer  standards.LayerID `json:"layer"`
	Points []math3d.Vec2     `json:"points"`
	Closed bool              `json:"closed"`
}

// Circle is a 2D circle in sheet millimeters.
type Circle struct {
	Layer  standards.LayerID `json:"layer"`
	Center math3d.Vec2       `json:"center"`
	Radius float64           `json:"radius"`
}

// Arc is a CCW circular arc from StartRad to EndRad in sheet millimeters.
type Arc struct {
	Layer    standards.LayerID `json:"layer"`
	Center   math3d.Vec2       `json:"center"`
	Radius   float64           `json:"radius"`
	StartRad float64           `json:"start_rad"`
	EndRad   float64           `json:"end_rad"`
}

// CubicBezier is a 2D cubic Bézier curve in sheet millimeters.
type CubicBezier struct {
	Layer standards.LayerID `json:"layer"`
	P0    math3d.Vec2       `json:"p0"`
	P1    math3d.Vec2       `json:"p1"`
	P2    math3d.Vec2       `json:"p2"`
	P3    math3d.Vec2       `json:"p3"`
}

// TextAlign controls horizontal text alignment.
type TextAlign string

const (
	AlignLeft   TextAlign = "LEFT"
	AlignCenter TextAlign = "CENTER"
	AlignRight  TextAlign = "RIGHT"
)

// Text is an ISO-3098 technical lettering annotation in sheet millimeters.
type Text struct {
	Layer    standards.LayerID `json:"layer"`
	Pos      math3d.Vec2       `json:"pos"`
	HeightMM float64           `json:"height_mm"`
	AngleRad float64           `json:"angle_rad,omitempty"`
	Align    TextAlign         `json:"align,omitempty"`
	Content  string            `json:"content"`
	// IsChrome marks title-block/border/table text excluded from view-overlap checks.
	IsChrome bool `json:"is_chrome,omitempty"`
}

// BBox2D is an axis-aligned 2D bounding box in sheet millimeters.
type BBox2D struct {
	MinX, MinY, MaxX, MaxY float64
}

func (b BBox2D) Intersects(o BBox2D) bool {
	return b.MinX < o.MaxX && b.MaxX > o.MinX && b.MinY < o.MaxY && b.MaxY > o.MinY
}

// EstimateTextBBox returns the conservative bounding box of a Text entity in mm.
func EstimateTextBBox(t Text) BBox2D {
	w := float64(len(t.Content)) * t.HeightMM * 0.65
	h := t.HeightMM
	x0 := t.Pos.X
	switch t.Align {
	case AlignCenter:
		x0 -= w * 0.5
	case AlignRight:
		x0 -= w
	}
	return BBox2D{MinX: x0, MinY: t.Pos.Y, MaxX: x0 + w, MaxY: t.Pos.Y + h}
}

// DFMAnchor links a 2D sheet location to a 3D CAD point for Blueprint Studio highlighting.
type DFMAnchor struct {
	RuleID     string      `json:"rule_id"`
	Severity   string      `json:"severity"`
	Message    string      `json:"message"`
	SheetPosMM math3d.Vec2 `json:"sheet_pos_mm"`
	WorldPosM  math3d.Vec3 `json:"world_pos_m"`
}

// SheetDocument is the canonical pure-Go 2D display list shared by PDF/A-1b,
// DXF R2018, SVG 1.1, and the Native Gio Blueprint Studio viewer.
type SheetDocument struct {
	SheetID    string                   `json:"sheet_id"`
	SheetSet   int                      `json:"sheet_set"`
	Spec       standards.SheetSpec      `json:"spec"`
	TitleBlock standards.TitleBlockData `json:"title_block"`
	Lines      []Line                   `json:"lines,omitempty"`
	Polylines  []Polyline               `json:"polylines,omitempty"`
	Circles    []Circle                 `json:"circles,omitempty"`
	Arcs       []Arc                    `json:"arcs,omitempty"`
	Beziers    []CubicBezier            `json:"beziers,omitempty"`
	Texts      []Text                   `json:"texts,omitempty"`
	DFMAnchors []DFMAnchor              `json:"dfm_anchors,omitempty"`
}

// NewSheetDocument creates a sheet pre-populated with border, zone grid, title block, and projection symbol.
func NewSheetDocument(sheetID string, sheetSet int, format standards.SheetFormat, tb standards.TitleBlockData) *SheetDocument {
	spec := standards.GetSheetSpec(format)
	if tb.Projection == "" {
		tb.Projection = spec.DefaultProj
	}
	if tb.Organization == "" {
		tb.Organization = "APERTURE AEROSPACE"
	}
	if tb.CageCode == "" {
		tb.CageCode = "0A3R0"
	}
	if tb.GeneralTolNote == "" {
		tb.GeneralTolNote = "UNLESS OTHERWISE SPECIFIED: .X +/-0.5  .XX +/-0.15  .XXX +/-0.05  ANG +/-0.5 DEG  Ra 1.6 UM"
	}
	doc := &SheetDocument{
		SheetID:    sheetID,
		SheetSet:   sheetSet,
		Spec:       spec,
		TitleBlock: tb,
	}
	doc.BuildChrome()
	return doc
}

func (d *SheetDocument) AddLine(layer standards.LayerID, x1, y1, x2, y2 float64) {
	d.Lines = append(d.Lines, Line{Layer: layer, A: math3d.Vec2{X: x1, Y: y1}, B: math3d.Vec2{X: x2, Y: y2}})
}

func (d *SheetDocument) AddRect(layer standards.LayerID, x, y, w, h float64) {
	d.Polylines = append(d.Polylines, Polyline{
		Layer:  layer,
		Closed: true,
		Points: []math3d.Vec2{
			{X: x, Y: y},
			{X: x + w, Y: y},
			{X: x + w, Y: y + h},
			{X: x, Y: y + h},
		},
	})
}

func (d *SheetDocument) AddPolyline(layer standards.LayerID, pts []math3d.Vec2, closed bool) {
	if len(pts) < 2 {
		return
	}
	cp := make([]math3d.Vec2, len(pts))
	copy(cp, pts)
	d.Polylines = append(d.Polylines, Polyline{Layer: layer, Points: cp, Closed: closed})
}

func (d *SheetDocument) AddCircle(layer standards.LayerID, cx, cy, r float64) {
	if r <= 0 {
		return
	}
	d.Circles = append(d.Circles, Circle{Layer: layer, Center: math3d.Vec2{X: cx, Y: cy}, Radius: r})
}

func (d *SheetDocument) AddArc(layer standards.LayerID, cx, cy, r, startRad, endRad float64) {
	if r <= 0 {
		return
	}
	d.Arcs = append(d.Arcs, Arc{Layer: layer, Center: math3d.Vec2{X: cx, Y: cy}, Radius: r, StartRad: startRad, EndRad: endRad})
}

func (d *SheetDocument) AddText(layer standards.LayerID, x, y, h float64, align TextAlign, content string, isChrome bool) {
	if content == "" {
		return
	}
	d.Texts = append(d.Texts, Text{
		Layer:    layer,
		Pos:      math3d.Vec2{X: x, Y: y},
		HeightMM: h,
		Align:    align,
		Content:  content,
		IsChrome: isChrome,
	})
}

// AddGDTFrame draws a complete ASME Y14.5-2018 Feature Control Frame box at (x, y).
func (d *SheetDocument) AddGDTFrame(x, y float64, fcf standards.FeatureControlFrame) BBox2D {
	h := 6.0
	cells := []string{string(fcf.Symbol)}
	dia := ""
	if fcf.DiameterZone {
		dia = "DIA "
	}
	tolStr := fmt.Sprintf("%s%.2f", dia, fcf.ToleranceMM)
	if fcf.Modifier != standards.ModNone {
		tolStr += " (" + string(fcf.Modifier) + ")"
	}
	cells = append(cells, tolStr)
	for _, dr := range fcf.Datums {
		s := dr.Label
		if dr.Modifier != standards.ModNone {
			s += "(" + string(dr.Modifier) + ")"
		}
		cells = append(cells, s)
	}

	curX := x
	for _, c := range cells {
		cw := math.Max(7.0, float64(len(c))*2.0+3.0)
		d.AddRect(standards.LayerDimGDT, curX, y, cw, h)
		d.AddText(standards.LayerDimGDT, curX+cw*0.5, y+1.6, 2.6, AlignCenter, c, false)
		curX += cw
	}
	return BBox2D{MinX: x, MinY: y, MaxX: curX, MaxY: y + h}
}

// AddDatumSymbol draws an ASME Y14.5 datum feature triangle + boxed letter at (x, y).
func (d *SheetDocument) AddDatumSymbol(x, y float64, label string) {
	d.AddPolyline(standards.LayerDimGDT, []math3d.Vec2{
		{X: x, Y: y},
		{X: x - 2.0, Y: y - 3.5},
		{X: x + 2.0, Y: y - 3.5},
	}, true)
	d.AddLine(standards.LayerDimGDT, x, y-3.5, x, y-7.0)
	d.AddRect(standards.LayerDimGDT, x-3.0, y-13.0, 6.0, 6.0)
	d.AddText(standards.LayerDimGDT, x, y-11.4, 2.8, AlignCenter, label, false)
}

// BuildChrome renders the ISO/ANSI sheet border, zone grid (A-H / 1-12),
// projection symbol, full aerospace title block, revision block, and notes.
func (d *SheetDocument) BuildChrome() {
	s := d.Spec
	tb := d.TitleBlock

	// Outer trim boundary and inner drawing border.
	d.AddRect(standards.LayerTitleBlock, 0, 0, s.WidthMM, s.HeightMM)
	bx0, by0 := s.MarginLeft, s.MarginBot
	bx1, by1 := s.WidthMM-s.MarginRight, s.HeightMM-s.MarginTop
	d.AddRect(standards.LayerTitleBlock, bx0, by0, bx1-bx0, by1-by0)

	// Zone grid ticks & labels (A..H vertical, 1..12 horizontal).
	zoneW := (bx1 - bx0) / float64(s.ZoneCols)
	for c := 0; c < s.ZoneCols; c++ {
		zx := bx0 + float64(c)*zoneW
		if c > 0 {
			d.AddLine(standards.LayerTitleBlock, zx, by0, zx, by0-4.0)
			d.AddLine(standards.LayerTitleBlock, zx, by1, zx, by1+4.0)
		}
		lbl := fmt.Sprintf("%d", c+1)
		d.AddText(standards.LayerTitleBlock, zx+zoneW*0.5, by0-3.5, 2.4, AlignCenter, lbl, true)
		d.AddText(standards.LayerTitleBlock, zx+zoneW*0.5, by1+1.0, 2.4, AlignCenter, lbl, true)
	}
	zoneH := (by1 - by0) / float64(s.ZoneRows)
	for r := 0; r < s.ZoneRows; r++ {
		zy := by0 + float64(r)*zoneH
		if r > 0 {
			d.AddLine(standards.LayerTitleBlock, bx0, zy, bx0-4.0, zy)
			d.AddLine(standards.LayerTitleBlock, bx1, zy, bx1+4.0, zy)
		}
		lbl := string(rune('A' + r))
		d.AddText(standards.LayerTitleBlock, bx0-2.5, zy+zoneH*0.5-1.2, 2.4, AlignCenter, lbl, true)
		d.AddText(standards.LayerTitleBlock, bx1+2.5, zy+zoneH*0.5-1.2, 2.4, AlignCenter, lbl, true)
	}

	// Title block bottom-right.
	tx0 := bx1 - s.TitleBlockW
	ty0 := by0
	tw, th := s.TitleBlockW, s.TitleBlockH
	d.AddRect(standards.LayerTitleBlock, tx0, ty0, tw, th)

	// Horizontal dividers inside title block (5 rows).
	rowH := th / 5.0
	for i := 1; i < 5; i++ {
		ry := ty0 + float64(i)*rowH
		d.AddLine(standards.LayerTitleBlock, tx0, ry, tx0+tw, ry)
	}
	// Vertical column dividers.
	d.AddLine(standards.LayerTitleBlock, tx0+tw*0.65, ty0, tx0+tw*0.65, ty0+th)
	d.AddLine(standards.LayerTitleBlock, tx0+tw*0.35, ty0, tx0+tw*0.35, ty0+rowH*2)

	// Row 5 (top): Organization + CAGE | Release Status.
	d.AddText(standards.LayerTitleBlock, tx0+2.5, ty0+rowH*4+3.5, 3.0, AlignLeft, fmt.Sprintf("%s  [CAGE: %s]", tb.Organization, tb.CageCode), true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.65+2.5, ty0+rowH*4+3.5, 2.5, AlignLeft, string(tb.ReleaseStatus), true)

	// Row 4: Drawing Title | DWG No.
	d.AddText(standards.LayerTitleBlock, tx0+2.5, ty0+rowH*3+3.5, 3.2, AlignLeft, tb.DrawingTitle, true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.65+2.5, ty0+rowH*3+3.5, 2.6, AlignLeft, "DWG: "+tb.DrawingNumber, true)

	// Row 3: Material & Finish | Part No & Rev.
	d.AddText(standards.LayerTitleBlock, tx0+2.5, ty0+rowH*2+5.5, 2.2, AlignLeft, "MATL: "+tb.MaterialSpec, true)
	d.AddText(standards.LayerTitleBlock, tx0+2.5, ty0+rowH*2+1.8, 2.0, AlignLeft, "FINISH: "+tb.FinishSpec, true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.65+2.5, ty0+rowH*2+3.5, 2.4, AlignLeft, fmt.Sprintf("P/N: %s  REV %s", tb.PartNumber, tb.Revision), true)

	// Row 2: Scale / Units | Mass / Projection | Sheet X of Y.
	d.AddText(standards.LayerTitleBlock, tx0+2.5, ty0+rowH+3.5, 2.4, AlignLeft, fmt.Sprintf("SCALE: %s  UNITS: %s", tb.ScaleLabel, tb.Units), true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.35+2.5, ty0+rowH+3.5, 2.4, AlignLeft, fmt.Sprintf("MASS: %.2f KG", tb.MassKg), true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.65+2.5, ty0+rowH+3.5, 2.4, AlignLeft, fmt.Sprintf("SHEET %d OF %d", tb.SheetNumber, tb.TotalSheets), true)

	// Projection symbol in Row 2 middle-right.
	px, py := tx0+tw*0.58, ty0+rowH+rowH*0.5
	d.AddCircle(standards.LayerTitleBlock, px, py, 2.8)
	d.AddCircle(standards.LayerTitleBlock, px, py, 1.4)
	if tb.Projection == standards.ProjectionThirdAngle {
		d.AddPolyline(standards.LayerTitleBlock, []math3d.Vec2{
			{X: px + 4.5, Y: py - 1.4}, {X: px + 9.5, Y: py - 2.8},
			{X: px + 9.5, Y: py + 2.8}, {X: px + 4.5, Y: py + 1.4},
		}, true)
	} else {
		d.AddPolyline(standards.LayerTitleBlock, []math3d.Vec2{
			{X: px + 4.5, Y: py - 2.8}, {X: px + 9.5, Y: py - 1.4},
			{X: px + 9.5, Y: py + 1.4}, {X: px + 4.5, Y: py + 2.8},
		}, true)
	}

	// Row 1 (bottom): Cryptographic Provenance & DFM Gate.
	revShort := tb.RevisionID
	if len(revShort) > 20 {
		revShort = revShort[:20]
	}
	provShort := tb.ProvenanceHash
	if len(provShort) > 22 {
		provShort = provShort[:22]
	}
	d.AddText(standards.LayerTitleBlock, tx0+2.5, ty0+3.5, 2.0, AlignLeft, "REV_ID: "+revShort, true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.35+2.5, ty0+3.5, 2.0, AlignLeft, "PROV: "+provShort, true)
	d.AddText(standards.LayerTitleBlock, tx0+tw*0.65+2.5, ty0+3.5, 2.0, AlignLeft, "DFM: "+tb.DFMSummary, true)

	// General Tolerance banner directly left of title block.
	d.AddText(standards.LayerTitleBlock, bx0+4.0, by0+2.5, 2.2, AlignLeft, tb.GeneralTolNote, true)

	// Revision block top-right.
	rw, rh := 110.0, 14.0
	rx0, ry0 := bx1-rw, by1-rh
	d.AddRect(standards.LayerTitleBlock, rx0, ry0, rw, rh)
	d.AddLine(standards.LayerTitleBlock, rx0, ry0+7.0, rx0+rw, ry0+7.0)
	d.AddText(standards.LayerTitleBlock, rx0+2.0, ry0+8.8, 2.2, AlignLeft, "REV  |  ZONE  |  DESCRIPTION  |  PROVENANCE", true)
	d.AddText(standards.LayerTitleBlock, rx0+2.0, ry0+2.0, 2.0, AlignLeft, fmt.Sprintf("%-4s |  ALL   |  INITIAL RELEASE (%s)", tb.Revision, revShort), true)
}

// CountTextOverlaps returns the number of overlapping non-chrome text pairs (VV-BP-04 invariant).
func (d *SheetDocument) CountTextOverlaps() int {
	var boxes []BBox2D
	for _, t := range d.Texts {
		if t.IsChrome {
			continue
		}
		boxes = append(boxes, EstimateTextBBox(t))
	}
	overlaps := 0
	for i := 0; i < len(boxes); i++ {
		for j := i + 1; j < len(boxes); j++ {
			if boxes[i].Intersects(boxes[j]) {
				overlaps++
			}
		}
	}
	return overlaps
}
