// Package vector implements Aperture's pure-Go 2D drafting vector IR
// (SheetDocument) and deterministic exporters for ISO 19005-1 PDF/A-1b,
// AutoCAD DXF AC1032 (R2018), and SVG 1.1.
package vector

import (
	"fmt"
	"math"
	"strings"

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
	Filled bool              `json:"filled,omitempty"`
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

// PartHitRegion links a 2D bounding box on a General Arrangement sheet to a
// clickable airframe or hardware component and its dedicated per-part ISO sheet.
type PartHitRegion struct {
	PartID        string `json:"part_id"`
	PartName      string `json:"part_name"`
	PartNumber    string `json:"part_number,omitempty"`
	Category      string `json:"category"`
	TargetSheetID string `json:"target_sheet_id"`
	BoundsMM      BBox2D `json:"bounds_mm"`
}

// SheetDocument is the canonical pure-Go 2D display list shared by PDF/A-1b,
// DXF R2018, SVG 1.1, and the Native Gio Blueprint Studio viewer.
type SheetDocument struct {
	SheetID        string                   `json:"sheet_id"`
	SheetSet       int                      `json:"sheet_set"`
	Spec           standards.SheetSpec      `json:"spec"`
	TitleBlock     standards.TitleBlockData `json:"title_block"`
	Lines          []Line                   `json:"lines,omitempty"`
	Polylines      []Polyline               `json:"polylines,omitempty"`
	Circles        []Circle                 `json:"circles,omitempty"`
	Arcs           []Arc                    `json:"arcs,omitempty"`
	Beziers        []CubicBezier            `json:"beziers,omitempty"`
	Texts          []Text                   `json:"texts,omitempty"`
	DFMAnchors     []DFMAnchor              `json:"dfm_anchors,omitempty"`
	PartHitRegions []PartHitRegion          `json:"part_hit_regions,omitempty"`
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

// AddFilledPolygon adds a closed, filled vector polygon (used for ASME arrowheads,
// CG target quadrants, datum triangles, and alternating graphic scale bars).
func (d *SheetDocument) AddFilledPolygon(layer standards.LayerID, pts []math3d.Vec2) {
	if len(pts) < 3 {
		return
	}
	cp := make([]math3d.Vec2, len(pts))
	copy(cp, pts)
	d.Polylines = append(d.Polylines, Polyline{Layer: layer, Points: cp, Closed: true, Filled: true})
}

// AddFilledRect adds a filled axis-aligned rectangle in sheet millimeters.
func (d *SheetDocument) AddFilledRect(layer standards.LayerID, x, y, w, h float64) {
	if w <= 0 || h <= 0 {
		return
	}
	d.AddFilledPolygon(layer, []math3d.Vec2{
		{X: x, Y: y},
		{X: x + w, Y: y},
		{X: x + w, Y: y + h},
		{X: x, Y: y + h},
	})
}

// AddArrowhead adds a crisp filled triangular ASME Y14.5 arrowhead whose apex is at
// (tipX, tipY) and whose body extends in direction (dirX, dirY) away from the tip.
func (d *SheetDocument) AddArrowhead(layer standards.LayerID, tipX, tipY, dirX, dirY, lengthMM, halfWidthMM float64) {
	mag := math.Hypot(dirX, dirY)
	if mag < 1e-9 || lengthMM <= 0 || halfWidthMM <= 0 {
		return
	}
	ux, uy := dirX/mag, dirY/mag
	nx, ny := -uy*halfWidthMM, ux*halfWidthMM
	bx, by := tipX+ux*lengthMM, tipY+uy*lengthMM
	d.AddFilledPolygon(layer, []math3d.Vec2{
		{X: tipX, Y: tipY},
		{X: bx + nx, Y: by + ny},
		{X: bx - nx, Y: by - ny},
	})
}

// AddHatch45Rect fills an axis-aligned rectangle with ISO 128 45-degree cross-hatching.
func (d *SheetDocument) AddHatch45Rect(layer standards.LayerID, x, y, w, h, spacingMM float64) {
	if w <= 0 || h <= 0 {
		return
	}
	d.AddHatch45Polygon(layer, []math3d.Vec2{
		{X: x, Y: y},
		{X: x + w, Y: y},
		{X: x + w, Y: y + h},
		{X: x, Y: y + h},
	}, spacingMM)
}

// AddHatch45Polygon fills an arbitrary closed 2D polygon with ISO 128 45-degree
// cross-hatching lines (slope +1, y - x = c) clipped exactly to the polygon boundary.
func (d *SheetDocument) AddHatch45Polygon(layer standards.LayerID, poly []math3d.Vec2, spacingMM float64) {
	if len(poly) < 3 {
		return
	}
	if spacingMM < 0.8 {
		spacingMM = 2.0
	}
	cMin, cMax := math.Inf(1), math.Inf(-1)
	for _, p := range poly {
		c := p.Y - p.X
		if c < cMin {
			cMin = c
		}
		if c > cMax {
			cMax = c
		}
	}
	if math.IsInf(cMin, 1) || math.IsInf(cMax, -1) || cMax-cMin < 1e-6 {
		return
	}
	step := spacingMM * math.Sqrt2
	// Cap total lines to keep degenerate huge polygons fast and deterministic.
	if (cMax-cMin)/step > 400 {
		step = (cMax - cMin) / 400
	}
	xs := make([]float64, 0, 16)
	for c := cMin + step*0.5; c < cMax; c += step {
		xs = xs[:0]
		for i := 0; i < len(poly); i++ {
			a := poly[i]
			b := poly[(i+1)%len(poly)]
			da := (a.Y - a.X) - c
			db := (b.Y - b.X) - c
			if (da <= 0 && db > 0) || (db <= 0 && da > 0) {
				t := -da / (db - da)
				xs = append(xs, a.X+t*(b.X-a.X))
			}
		}
		if len(xs) < 2 {
			continue
		}
		// Insertion sort small intersection slice.
		for i := 1; i < len(xs); i++ {
			v := xs[i]
			j := i - 1
			for j >= 0 && xs[j] > v {
				xs[j+1] = xs[j]
				j--
			}
			xs[j+1] = v
		}
		for i := 0; i+1 < len(xs); i += 2 {
			x0, x1 := xs[i], xs[i+1]
			if x1-x0 < 0.15 {
				continue
			}
			d.AddLine(layer, x0, x0+c, x1, x1+c)
		}
	}
}

// AddPartHitRegion registers a clickable part bounding box on the sheet.
func (d *SheetDocument) AddPartHitRegion(r PartHitRegion) {
	if r.PartID == "" || r.TargetSheetID == "" {
		return
	}
	b := r.BoundsMM
	if math.IsNaN(b.MinX) || math.IsNaN(b.MinY) || math.IsNaN(b.MaxX) || math.IsNaN(b.MaxY) ||
		math.IsInf(b.MinX, 0) || math.IsInf(b.MinY, 0) || math.IsInf(b.MaxX, 0) || math.IsInf(b.MaxY, 0) {
		return
	}
	if b.MaxX <= b.MinX || b.MaxY <= b.MinY {
		return
	}
	d.PartHitRegions = append(d.PartHitRegions, r)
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

	leftCellW := tw*0.65 - 5.0
	rightCellW := tw*0.35 - 5.0

	// Row 5 (top): Organization + CAGE | Release Status.
	d.addFittedCellText(tx0+2.5, ty0+rowH*4+3.5, leftCellW, 3.0, 2.0, fmt.Sprintf("%s  [CAGE: %s]", tb.Organization, tb.CageCode))
	d.addFittedCellText(tx0+tw*0.65+2.5, ty0+rowH*4+3.5, rightCellW, 2.5, 1.8, string(tb.ReleaseStatus))

	// Row 4: Drawing Title | DWG No.
	d.addBoundedTitleText(tx0+2.5, ty0+rowH*3, leftCellW, rowH, tb.DrawingTitle)
	d.addFittedCellText(tx0+tw*0.65+2.5, ty0+rowH*3+3.5, rightCellW, 2.6, 1.8, "DWG: "+tb.DrawingNumber)

	// Row 3: Material & Finish | Part No & Rev.
	d.addFittedCellText(tx0+2.5, ty0+rowH*2+5.5, leftCellW, 2.2, 1.7, "MATL: "+tb.MaterialSpec)
	d.addFittedCellText(tx0+2.5, ty0+rowH*2+1.8, leftCellW, 2.0, 1.6, "FINISH: "+tb.FinishSpec)
	d.addFittedCellText(tx0+tw*0.65+2.5, ty0+rowH*2+3.5, rightCellW, 2.4, 1.7, fmt.Sprintf("P/N: %s  REV %s", tb.PartNumber, tb.Revision))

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
	d.addFittedCellText(tx0+tw*0.65+2.5, ty0+3.5, rightCellW, 2.0, 1.6, "DFM: "+tb.DFMSummary)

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

// StampSheetNumber updates SheetSet, TitleBlock sheet numbering, and the rendered
// "SHEET K OF N" title-block text entity in place so every sheet in an assembled
// drawing set or ZIP archive carries a unique sequential sheet number.
func (d *SheetDocument) StampSheetNumber(sheetNum, totalSheets int) {
	if d == nil {
		return
	}
	d.SheetSet = sheetNum
	d.TitleBlock.SheetNumber = sheetNum
	d.TitleBlock.TotalSheets = totalSheets
	wantLabel := fmt.Sprintf("SHEET %d OF %d", sheetNum, totalSheets)
	updated := false
	for i := range d.Texts {
		if d.Texts[i].Layer == standards.LayerTitleBlock &&
			strings.HasPrefix(d.Texts[i].Content, "SHEET ") &&
			strings.Contains(d.Texts[i].Content, " OF ") {
			d.Texts[i].Content = wantLabel
			updated = true
		}
	}
	if !updated {
		s := d.Spec
		bx1, by0 := s.WidthMM-s.MarginRight, s.MarginBot
		tx0 := bx1 - s.TitleBlockW
		rowH := s.TitleBlockH / 5.0
		d.AddText(standards.LayerTitleBlock, tx0+s.TitleBlockW*0.65+2.5, by0+rowH+3.5, 2.4, AlignLeft, wantLabel, true)
	}
}

// addBoundedTitleText renders the drawing title strictly within [x, x+availW] and
// [rowBotY, rowBotY+rowH]. Short titles stay single-line at 3.2mm; medium titles
// shrink slightly to 2.6mm; long titles wrap cleanly across 2 lines (truncating line 2
// with "..." only if needed) so title text never crosses into the DWG: column.
func (d *SheetDocument) addBoundedTitleText(x, rowBotY, availW, rowH float64, title string) {
	title = strings.TrimSpace(title)
	if title == "" || availW <= 0 {
		return
	}
	const charFactor = 0.65
	if float64(len(title))*3.2*charFactor <= availW {
		d.AddText(standards.LayerTitleBlock, x, rowBotY+3.5, 3.2, AlignLeft, title, true)
		return
	}
	if float64(len(title))*2.6*charFactor <= availW {
		d.AddText(standards.LayerTitleBlock, x, rowBotY+3.8, 2.6, AlignLeft, title, true)
		return
	}

	lineH := math.Min(2.3, rowH*0.24)
	maxChars := int(math.Floor(availW / (lineH * charFactor)))
	if maxChars < 8 {
		maxChars = 8
	}
	line1, line2 := wrapTwoLines(title, maxChars)
	if line2 == "" {
		d.AddText(standards.LayerTitleBlock, x, rowBotY+3.8, lineH, AlignLeft, line1, true)
		return
	}
	d.AddText(standards.LayerTitleBlock, x, rowBotY+rowH*0.56, lineH, AlignLeft, line1, true)
	d.AddText(standards.LayerTitleBlock, x, rowBotY+rowH*0.18, lineH, AlignLeft, line2, true)
}

func (d *SheetDocument) addFittedCellText(x, y, availW, maxH, minH float64, content string) {
	if content == "" || availW <= 0 {
		return
	}
	const charFactor = 0.65
	h := maxH
	if estW := float64(len(content)) * h * charFactor; estW > availW {
		h = math.Max(minH, availW/(float64(len(content))*charFactor))
	}
	maxChars := int(math.Floor(availW / (h * charFactor)))
	if maxChars < 4 {
		maxChars = 4
	}
	content = truncateWithEllipsis(content, maxChars)
	d.AddText(standards.LayerTitleBlock, x, y, h, AlignLeft, content, true)
}

func wrapTwoLines(s string, maxChars int) (string, string) {
	if len(s) <= maxChars {
		return s, ""
	}
	// Find best word break at or before maxChars.
	split := -1
	for i := maxChars; i >= maxChars/2; i-- {
		if i < len(s) && s[i] == ' ' {
			split = i
			break
		}
	}
	var l1, rest string
	if split > 0 {
		l1 = strings.TrimSpace(s[:split])
		rest = strings.TrimSpace(s[split+1:])
	} else {
		l1 = strings.TrimSpace(s[:maxChars])
		rest = strings.TrimSpace(s[maxChars:])
	}
	l2 := truncateWithEllipsis(rest, maxChars)
	return l1, l2
}

func truncateWithEllipsis(s string, maxChars int) string {
	if len(s) <= maxChars {
		return s
	}
	if maxChars <= 3 {
		return s[:maxChars]
	}
	return strings.TrimRight(s[:maxChars-3], " ") + "..."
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
