package charts

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/plot"
)

const (
	pinUnpinRadiusPx  = 14.0
	scatterSnapDistPx = 14.0
	maxTooltipSeries  = 6
)

// SnappedPoint is one finite data sample matched to a hover cursor or pin.
type SnappedPoint struct {
	SeriesIdx  int
	PointIdx   int
	SeriesName string
	Color      color.NRGBA
	X          float64
	Y          float64
	ScreenX    float32
	ScreenY    float32
}

// SnapResult holds all snapped samples for a cursor or pinned reference.
type SnapResult struct {
	Valid     bool
	Monotonic bool
	AnchorX   float64
	AnchorY   float64
	ScreenX   float32
	ScreenY   float32
	Points    []SnappedPoint
}

// DeltaMeasurement holds the delta between a hovered point and a pinned reference.
type DeltaMeasurement struct {
	Valid     bool
	DX        float64
	DY        float64
	Slope     float64
	HasSlope  bool
	PinX      float64
	PinY      float64
	HoverX    float64
	HoverY    float64
}

// State retains hover and click-to-pin interaction state for a single chart.
// Store State directly on the owning panel struct; its zero value is ready to use.
type State struct {
	mu sync.Mutex

	hovering  bool
	hoverPos  f32.Point
	hoverSnap SnapResult

	pinned       bool
	pinX         float64
	pinY         float64
	pinSeriesIdx int
	pinMonotonic bool
	pinSnap      SnapResult
}

// Snapshot returns a race-safe copy of the current hover and pin state.
func (s *State) Snapshot() (hovering bool, hover SnapResult, pinned bool, pin SnapResult) {
	if s == nil {
		return false, SnapResult{}, false, SnapResult{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hovering, cloneSnap(s.hoverSnap), s.pinned, cloneSnap(s.pinSnap)
}

// SetHover sets the hover position in chart-local pixel coordinates (useful for tests).
func (s *State) SetHover(pos f32.Point) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.hovering = true
	s.hoverPos = pos
	s.mu.Unlock()
}

// ClearHover clears active hover state without affecting any pinned point.
func (s *State) ClearHover() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.hovering = false
	s.hoverSnap = SnapResult{}
	s.mu.Unlock()
}

// PinAt pins the chart reference in data coordinates (resolved on next LayoutInteractive).
func (s *State) PinAt(x, y float64, seriesIdx int, monotonic bool) {
	if s == nil || !isFinite(x) || !isFinite(y) {
		return
	}
	s.mu.Lock()
	s.pinned = true
	s.pinX = x
	s.pinY = y
	s.pinSeriesIdx = seriesIdx
	s.pinMonotonic = monotonic
	s.mu.Unlock()
}

// ClearPin clears any pinned reference point.
func (s *State) ClearPin() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.pinned = false
	s.pinSnap = SnapResult{}
	s.mu.Unlock()
}

func cloneSnap(sr SnapResult) SnapResult {
	if len(sr.Points) == 0 {
		return sr
	}
	pts := make([]SnappedPoint, len(sr.Points))
	copy(pts, sr.Points)
	sr.Points = pts
	return sr
}

func chartPointerFilter(target event.Tag) pointer.Filter {
	return pointer.Filter{
		Target: target,
		Kinds:  pointer.Enter | pointer.Move | pointer.Drag | pointer.Leave | pointer.Press | pointer.Release | pointer.Cancel,
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// isMonotonicChart reports whether spec should use shared-X vertical snapping
// rather than 2D Euclidean screen-space snapping.
func isMonotonicChart(spec plot.PlotSpec) bool {
	switch spec.Kind {
	case plot.KindSPlane, plot.KindVn, plot.KindPareto:
		return false
	}

	lineSeriesCount := 0
	for _, s := range spec.Series {
		n := min(len(s.X), len(s.Y))
		if n < 2 || s.Points {
			continue
		}
		lineSeriesCount++
		dir := 0 // +1 non-decreasing, -1 non-increasing
		hasPrev := false
		var prevX float64
		for i := 0; i < n; i++ {
			if !isFinite(s.X[i]) || !isFinite(s.Y[i]) {
				continue
			}
			if !hasPrev {
				prevX = s.X[i]
				hasPrev = true
				continue
			}
			dx := s.X[i] - prevX
			if dx > 1e-12 {
				if dir < 0 {
					return false
				}
				dir = 1
			} else if dx < -1e-12 {
				if dir > 0 {
					return false
				}
				dir = -1
			}
			prevX = s.X[i]
		}
		// Vertical or degenerate series (all X identical) should use 2D snap.
		if dir == 0 {
			return false
		}
	}
	return lineSeriesCount > 0
}

// snapToData finds the closest finite data point(s) to cursorPos (in chart-local pixels).
func snapToData(
	spec plot.PlotSpec,
	lay plot.ComputedLayout,
	headerH int,
	palette []color.NRGBA,
	cursorPos f32.Point,
) SnapResult {
	if len(spec.Series) == 0 {
		return SnapResult{}
	}
	mapY := func(v float64) float32 {
		return float32(lay.MapY(v, spec.YAxis) + float64(headerH))
	}
	mapX := func(v float64) float32 {
		return float32(lay.MapX(v, spec.XAxis))
	}

	if isMonotonicChart(spec) {
		return snapMonotonic(spec, mapX, mapY, palette, cursorPos)
	}
	return snapEuclidean(spec, mapX, mapY, palette, cursorPos)
}

func snapMonotonic(
	spec plot.PlotSpec,
	mapX func(float64) float32,
	mapY func(float64) float32,
	palette []color.NRGBA,
	cursorPos f32.Point,
) SnapResult {
	// Pass 1: find anchor X from the closest point in screen-X across line series.
	bestDistX := math.Inf(1)
	var anchorX float64
	var anchorSX float32
	found := false

	for _, s := range spec.Series {
		n := min(len(s.X), len(s.Y))
		if n == 0 || s.Points {
			continue
		}
		for i := 0; i < n; i++ {
			if !isFinite(s.X[i]) || !isFinite(s.Y[i]) {
				continue
			}
			sx := mapX(s.X[i])
			dx := math.Abs(float64(sx - cursorPos.X))
			if dx < bestDistX {
				bestDistX = dx
				anchorX = s.X[i]
				anchorSX = sx
				found = true
			}
		}
	}
	if !found {
		return snapEuclidean(spec, mapX, mapY, palette, cursorPos)
	}

	return snapMonotonicAtX(spec, mapX, mapY, palette, anchorX, anchorSX, cursorPos.Y, -1)
}

func snapMonotonicAtX(
	spec plot.PlotSpec,
	mapX func(float64) float32,
	mapY func(float64) float32,
	palette []color.NRGBA,
	anchorX float64,
	anchorSX float32,
	targetScreenY float32,
	preferredSeries int,
) SnapResult {
	points := make([]SnappedPoint, 0, len(spec.Series))
	for si, s := range spec.Series {
		n := min(len(s.X), len(s.Y))
		if n == 0 {
			continue
		}
		bestIdx := -1
		bestDX := math.Inf(1)
		for i := 0; i < n; i++ {
			if !isFinite(s.X[i]) || !isFinite(s.Y[i]) {
				continue
			}
			dx := math.Abs(s.X[i] - anchorX)
			if dx < bestDX {
				bestDX = dx
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			continue
		}
		sx := mapX(s.X[bestIdx])
		sy := mapY(s.Y[bestIdx])
		// Single-point scatter markers overlaid on monotonic curves (e.g. Constraint Sizing
		// active operating point) only join the tooltip when the cursor is near their X.
		if s.Points && math.Abs(float64(sx-anchorSX)) > scatterSnapDistPx {
			continue
		}
		points = append(points, SnappedPoint{
			SeriesIdx:  si,
			PointIdx:   bestIdx,
			SeriesName: seriesDisplayName(s, si),
			Color:      seriesColor(s, si, palette),
			X:          s.X[bestIdx],
			Y:          s.Y[bestIdx],
			ScreenX:    sx,
			ScreenY:    sy,
		})
	}
	if len(points) == 0 {
		return SnapResult{}
	}

	primary := points[0]
	if preferredSeries >= 0 {
		for _, pt := range points {
			if pt.SeriesIdx == preferredSeries {
				primary = pt
				break
			}
		}
	} else {
		bestDY := math.Abs(float64(primary.ScreenY - targetScreenY))
		for _, pt := range points[1:] {
			dy := math.Abs(float64(pt.ScreenY - targetScreenY))
			if dy < bestDY {
				bestDY = dy
				primary = pt
			}
		}
	}

	return SnapResult{
		Valid:     true,
		Monotonic: true,
		AnchorX:   primary.X,
		AnchorY:   primary.Y,
		ScreenX:   primary.ScreenX,
		ScreenY:   primary.ScreenY,
		Points:    points,
	}
}

func snapEuclidean(
	spec plot.PlotSpec,
	mapX func(float64) float32,
	mapY func(float64) float32,
	palette []color.NRGBA,
	cursorPos f32.Point,
) SnapResult {
	bestDist2 := math.Inf(1)
	var best SnappedPoint
	found := false

	for si, s := range spec.Series {
		n := min(len(s.X), len(s.Y))
		for i := 0; i < n; i++ {
			if !isFinite(s.X[i]) || !isFinite(s.Y[i]) {
				continue
			}
			sx := mapX(s.X[i])
			sy := mapY(s.Y[i])
			dx := float64(sx - cursorPos.X)
			dy := float64(sy - cursorPos.Y)
			d2 := dx*dx + dy*dy
			if d2 < bestDist2 {
				bestDist2 = d2
				best = SnappedPoint{
					SeriesIdx:  si,
					PointIdx:   i,
					SeriesName: seriesDisplayName(s, si),
					Color:      seriesColor(s, si, palette),
					X:          s.X[i],
					Y:          s.Y[i],
					ScreenX:    sx,
					ScreenY:    sy,
				}
				found = true
			}
		}
	}
	if !found {
		return SnapResult{}
	}
	return SnapResult{
		Valid:     true,
		Monotonic: false,
		AnchorX:   best.X,
		AnchorY:   best.Y,
		ScreenX:   best.ScreenX,
		ScreenY:   best.ScreenY,
		Points:    []SnappedPoint{best},
	}
}

func resolvePinnedSnap(
	pinX, pinY float64,
	pinSeriesIdx int,
	pinMonotonic bool,
	spec plot.PlotSpec,
	lay plot.ComputedLayout,
	headerH int,
	palette []color.NRGBA,
) SnapResult {
	if len(spec.Series) == 0 || !isFinite(pinX) || !isFinite(pinY) {
		return SnapResult{}
	}
	mapY := func(v float64) float32 {
		return float32(lay.MapY(v, spec.YAxis) + float64(headerH))
	}
	mapX := func(v float64) float32 {
		return float32(lay.MapX(v, spec.XAxis))
	}

	pinSX := mapX(pinX)
	pinSY := mapY(pinY)
	if pinMonotonic && isMonotonicChart(spec) {
		return snapMonotonicAtX(spec, mapX, mapY, palette, pinX, pinSX, pinSY, pinSeriesIdx)
	}
	return snapEuclidean(spec, mapX, mapY, palette, f32.Pt(pinSX, pinSY))
}

// computeDelta returns ΔX, ΔY, and ΔY/ΔX between a pinned reference and hovered snap.
func computeDelta(pin, hover SnapResult) DeltaMeasurement {
	if !pin.Valid || !hover.Valid {
		return DeltaMeasurement{}
	}
	if !isFinite(pin.AnchorX) || !isFinite(pin.AnchorY) || !isFinite(hover.AnchorX) || !isFinite(hover.AnchorY) {
		return DeltaMeasurement{}
	}
	dx := hover.AnchorX - pin.AnchorX
	dy := hover.AnchorY - pin.AnchorY
	dm := DeltaMeasurement{
		Valid:  true,
		DX:     dx,
		DY:     dy,
		PinX:   pin.AnchorX,
		PinY:   pin.AnchorY,
		HoverX: hover.AnchorX,
		HoverY: hover.AnchorY,
	}
	if math.Abs(dx) > 1e-9 && isFinite(dy/dx) {
		dm.Slope = dy / dx
		dm.HasSlope = true
	}
	return dm
}

// clampTooltipRect positions a tooltip of tipSize near anchor while keeping it
// strictly inside bounds, flipping horizontally/vertically as needed.
func clampTooltipRect(anchor, tipSize image.Point, bounds image.Rectangle) image.Rectangle {
	const (
		margin = 4
		gap    = 12
	)
	w := tipSize.X
	h := tipSize.Y
	if w <= 0 || h <= 0 || bounds.Empty() {
		return image.Rectangle{}
	}

	x := anchor.X + gap
	if x+w > bounds.Max.X-margin {
		x = anchor.X - gap - w
	}
	y := anchor.Y - h/2
	if y+h > bounds.Max.Y-margin {
		y = anchor.Y - gap - h
	}
	if y < bounds.Min.Y+margin {
		y = anchor.Y + gap
	}

	minX := bounds.Min.X + margin
	maxX := bounds.Max.X - margin - w
	if maxX < minX {
		x = bounds.Min.X
	} else {
		x = clampInt(x, minX, maxX)
	}

	minY := bounds.Min.Y + margin
	maxY := bounds.Max.Y - margin - h
	if maxY < minY {
		y = bounds.Min.Y
	} else {
		y = clampInt(y, minY, maxY)
	}

	return image.Rect(x, y, x+w, y+h)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func seriesDisplayName(s plot.SeriesData, idx int) string {
	if s.Name != "" {
		return s.Name
	}
	return fmt.Sprintf("Series %d", idx+1)
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(r[:maxRunes-1]) + "…"
}

func formatValue(v float64) string {
	if !isFinite(v) {
		return "—"
	}
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	av := math.Abs(v)
	if av >= 1e5 || av < 1e-3 {
		return fmt.Sprintf("%.3e", v)
	}
	return fmt.Sprintf("%.4g", v)
}

func formatDelta(v float64) string {
	if !isFinite(v) {
		return "—"
	}
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	av := math.Abs(v)
	if av >= 1e5 || av < 1e-3 {
		return fmt.Sprintf("%+.3e", v)
	}
	return fmt.Sprintf("%+.4g", v)
}

func formatAxisValue(v float64, ax plot.AxisSpec) string {
	if len(ax.TickLabels) > 0 && isFinite(v) {
		idx := int(math.Round(v))
		if idx >= 0 && idx < len(ax.TickLabels) && math.Abs(v-float64(idx)) < 1e-3 {
			return ax.TickLabels[idx]
		}
	}
	s := formatValue(v)
	if ax.Unit != "" && s != "—" {
		return s + " " + ax.Unit
	}
	return s
}

func formatSeriesY(v float64, seriesName string, yAxis plot.AxisSpec) string {
	s := formatValue(v)
	if yAxis.Unit == "" || s == "—" {
		return s
	}
	// Avoid duplicating unit when series name already ends with "(unit)".
	if strings.Contains(seriesName, "("+yAxis.Unit+")") {
		return s
	}
	return s + " " + yAxis.Unit
}

// processChartPointerEvents registers the plotBox pointer hit area, drains pointer
// events for state, and returns the resolved hover & pin snaps for this frame.
func processChartPointerEvents(
	gtx layout.Context,
	state *State,
	spec plot.PlotSpec,
	lay plot.ComputedLayout,
	headerH int,
	plotBox image.Rectangle,
	palette []color.NRGBA,
) (hoverSnap, pinSnap SnapResult, hovering, pinned bool) {
	if state == nil {
		return SnapResult{}, SnapResult{}, false, false
	}

	// Register hit area strictly inside plotBox so headers/toolbars remain unaffected.
	off := op.Offset(plotBox.Min).Push(gtx.Ops)
	area := clip.Rect{Max: plotBox.Size()}.Push(gtx.Ops)
	event.Op(gtx.Ops, state)
	pointer.CursorCrosshair.Add(gtx.Ops)

	// Drain all pending pointer events before acquiring state.mu.
	var events []pointer.Event
	for {
		ev, ok := gtx.Event(chartPointerFilter(state))
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			events = append(events, pe)
		}
	}
	area.Pop()
	off.Pop()

	state.mu.Lock()
	defer state.mu.Unlock()

	for _, pe := range events {
		chartPos := f32.Pt(pe.Position.X+float32(plotBox.Min.X), pe.Position.Y+float32(plotBox.Min.Y))
		switch pe.Kind {
		case pointer.Enter, pointer.Move, pointer.Drag:
			state.hovering = true
			state.hoverPos = chartPos
		case pointer.Leave, pointer.Cancel:
			state.hovering = false
			state.hoverSnap = SnapResult{}
		case pointer.Press:
			if pe.Buttons.Contain(pointer.ButtonSecondary) {
				state.pinned = false
				state.pinSnap = SnapResult{}
				continue
			}
			if pe.Buttons.Contain(pointer.ButtonPrimary) {
				clickSnap := snapToData(spec, lay, headerH, palette, chartPos)
				if !clickSnap.Valid {
					continue
				}
				if state.pinned {
					curPin := resolvePinnedSnap(
						state.pinX, state.pinY, state.pinSeriesIdx, state.pinMonotonic,
						spec, lay, headerH, palette,
					)
					if curPin.Valid {
						dist := math.Hypot(float64(chartPos.X-curPin.ScreenX), float64(chartPos.Y-curPin.ScreenY))
						sameMonotonic := clickSnap.Monotonic && curPin.Monotonic && math.Abs(clickSnap.AnchorX-curPin.AnchorX) <= 1e-9
						if dist <= pinUnpinRadiusPx || (sameMonotonic && dist <= pinUnpinRadiusPx*1.5) {
							state.pinned = false
							state.pinSnap = SnapResult{}
							continue
						}
					}
				}
				primaryIdx := 0
				if len(clickSnap.Points) > 0 {
					primaryIdx = clickSnap.Points[0].SeriesIdx
					for _, pt := range clickSnap.Points {
						if pt.ScreenX == clickSnap.ScreenX && pt.ScreenY == clickSnap.ScreenY {
							primaryIdx = pt.SeriesIdx
							break
						}
					}
				}
				state.pinned = true
				state.pinX = clickSnap.AnchorX
				state.pinY = clickSnap.AnchorY
				state.pinSeriesIdx = primaryIdx
				state.pinMonotonic = clickSnap.Monotonic
				state.pinSnap = clickSnap
			}
		}
	}

	if state.pinned {
		state.pinSnap = resolvePinnedSnap(
			state.pinX, state.pinY, state.pinSeriesIdx, state.pinMonotonic,
			spec, lay, headerH, palette,
		)
	} else {
		state.pinSnap = SnapResult{}
	}

	if state.hovering {
		state.hoverSnap = snapToData(spec, lay, headerH, palette, state.hoverPos)
	} else {
		state.hoverSnap = SnapResult{}
	}

	return cloneSnap(state.hoverSnap), cloneSnap(state.pinSnap), state.hovering && state.hoverSnap.Valid, state.pinned && state.pinSnap.Valid
}

// drawInteractiveOverlay paints crosshairs, snapped markers, pin reticle,
// delta connector, and edge-clamped tooltip card.
func drawInteractiveOverlay(
	gtx layout.Context,
	th *theme.Theme,
	spec plot.PlotSpec,
	plotBox image.Rectangle,
	hoverSnap, pinSnap SnapResult,
	hovering, pinned bool,
) {
	if !hovering && !pinned {
		return
	}

	pinAccent := th.Pal.SelectionCAD
	crosshairCol := th.Pal.TextMuted
	crosshairCol.A = 0x99
	pinLineCol := pinAccent
	pinLineCol.A = 0xAA

	// Clipped inside plotBox: crosshairs, connector, markers, pin reticle.
	plotClip := clip.Rect(plotBox).Push(gtx.Ops)

	if pinned && pinSnap.Valid {
		px := int(math.Round(float64(pinSnap.ScreenX)))
		py := int(math.Round(float64(pinSnap.ScreenY)))
		if px >= plotBox.Min.X && px <= plotBox.Max.X {
			paint.FillShape(gtx.Ops, pinLineCol, clip.Rect{
				Min: image.Pt(px, plotBox.Min.Y), Max: image.Pt(px+1, plotBox.Max.Y),
			}.Op())
		}
		if py >= plotBox.Min.Y && py <= plotBox.Max.Y {
			paint.FillShape(gtx.Ops, pinLineCol, clip.Rect{
				Min: image.Pt(plotBox.Min.X, py), Max: image.Pt(plotBox.Max.X, py+1),
			}.Op())
		}
	}

	if hovering && hoverSnap.Valid {
		hx := int(math.Round(float64(hoverSnap.ScreenX)))
		hy := int(math.Round(float64(hoverSnap.ScreenY)))
		if hx >= plotBox.Min.X && hx <= plotBox.Max.X {
			paint.FillShape(gtx.Ops, crosshairCol, clip.Rect{
				Min: image.Pt(hx, plotBox.Min.Y), Max: image.Pt(hx+1, plotBox.Max.Y),
			}.Op())
		}
		if hy >= plotBox.Min.Y && hy <= plotBox.Max.Y {
			paint.FillShape(gtx.Ops, crosshairCol, clip.Rect{
				Min: image.Pt(plotBox.Min.X, hy), Max: image.Pt(plotBox.Max.X, hy+1),
			}.Op())
		}
	}

	// Draw subtle connecting vector from pin to hover when measuring delta.
	if pinned && hovering && pinSnap.Valid && hoverSnap.Valid {
		connCol := pinAccent
		connCol.A = 0x88
		var cp clip.Path
		cp.Begin(gtx.Ops)
		cp.MoveTo(f32.Pt(pinSnap.ScreenX, pinSnap.ScreenY))
		cp.LineTo(f32.Pt(hoverSnap.ScreenX, hoverSnap.ScreenY))
		paint.FillShape(gtx.Ops, connCol, clip.Stroke{Path: cp.End(), Width: 1.2}.Op())
	}

	// Highlighted ring + center dot on every hovered snapped point.
	if hovering && hoverSnap.Valid {
		for _, pt := range hoverSnap.Points {
			drawSnappedRing(gtx.Ops, pt.ScreenX, pt.ScreenY, pt.Color, th.Pal.BgCanvas)
		}
	}

	// Solid diamond pin reticle on pinned point.
	if pinned && pinSnap.Valid {
		drawPinReticle(gtx.Ops, pinSnap.ScreenX, pinSnap.ScreenY, pinAccent, th.Pal.BgCanvas)
	}

	plotClip.Pop()

	// Floating edge-clamped tooltip card.
	if hovering && hoverSnap.Valid {
		var delta DeltaMeasurement
		if pinned && pinSnap.Valid {
			delta = computeDelta(pinSnap, hoverSnap)
		}
		drawTooltipCard(gtx, th, spec, plotBox, hoverSnap, false, delta)
	} else if pinned && pinSnap.Valid {
		drawTooltipCard(gtx, th, spec, plotBox, pinSnap, true, DeltaMeasurement{})
	}
}

func drawSnappedRing(ops *op.Ops, cx, cy float32, ringCol, fillCol color.NRGBA) {
	ix, iy := int(math.Round(float64(cx))), int(math.Round(float64(cy)))
	const rOuter = 5
	const rInner = 3
	paint.FillShape(ops, ringCol, clip.Ellipse{
		Min: image.Pt(ix-rOuter, iy-rOuter),
		Max: image.Pt(ix+rOuter, iy+rOuter),
	}.Op(ops))
	paint.FillShape(ops, fillCol, clip.Ellipse{
		Min: image.Pt(ix-rInner, iy-rInner),
		Max: image.Pt(ix+rInner, iy+rInner),
	}.Op(ops))
}

func drawPinReticle(ops *op.Ops, cx, cy float32, accent, bg color.NRGBA) {
	const r = float32(6.0)
	var fill clip.Path
	fill.Begin(ops)
	fill.MoveTo(f32.Pt(cx, cy-r))
	fill.LineTo(f32.Pt(cx+r, cy))
	fill.LineTo(f32.Pt(cx, cy+r))
	fill.LineTo(f32.Pt(cx-r, cy))
	fill.Close()
	paint.FillShape(ops, accent, clip.Outline{Path: fill.End()}.Op())

	const rIn = float32(2.4)
	var center clip.Path
	center.Begin(ops)
	center.MoveTo(f32.Pt(cx, cy-rIn))
	center.LineTo(f32.Pt(cx+rIn, cy))
	center.LineTo(f32.Pt(cx, cy+rIn))
	center.LineTo(f32.Pt(cx-rIn, cy))
	center.Close()
	paint.FillShape(ops, bg, clip.Outline{Path: center.End()}.Op())
}

func drawTooltipCard(
	gtx layout.Context,
	th *theme.Theme,
	spec plot.PlotSpec,
	plotBox image.Rectangle,
	snap SnapResult,
	isPinOnly bool,
	delta DeltaMeasurement,
) {
	if !snap.Valid || len(snap.Points) == 0 {
		return
	}

	xLabel := spec.XAxis.Label
	if xLabel == "" {
		xLabel = "X"
	}
	headerTxt := fmt.Sprintf("%s: %s", xLabel, formatAxisValue(snap.AnchorX, spec.XAxis))
	if isPinOnly {
		headerTxt = "PIN · " + headerTxt
	}

	type rowItem struct {
		col   color.NRGBA
		label string
		val   string
	}
	visibleCount := min(len(snap.Points), maxTooltipSeries)
	rows := make([]rowItem, 0, visibleCount)
	for i := 0; i < visibleCount; i++ {
		pt := snap.Points[i]
		rows = append(rows, rowItem{
			col:   pt.Color,
			label: truncateRunes(pt.SeriesName, 20),
			val:   formatSeriesY(pt.Y, pt.SeriesName, spec.YAxis),
		})
	}
	overflowTxt := ""
	if len(snap.Points) > maxTooltipSeries {
		overflowTxt = fmt.Sprintf("+%d more", len(snap.Points)-maxTooltipSeries)
	}

	deltaLine1 := ""
	deltaLine2 := ""
	if delta.Valid {
		dxUnit := ""
		if spec.XAxis.Unit != "" {
			dxUnit = " " + spec.XAxis.Unit
		}
		dyUnit := ""
		if spec.YAxis.Unit != "" {
			dyUnit = " " + spec.YAxis.Unit
		}
		deltaLine1 = fmt.Sprintf("ΔX %s%s  ΔY %s%s", formatDelta(delta.DX), dxUnit, formatDelta(delta.DY), dyUnit)
		if delta.HasSlope {
			deltaLine2 = fmt.Sprintf("Slope ΔY/ΔX: %s", formatDelta(delta.Slope))
		}
	}

	padX := gtx.Dp(unit.Dp(8))
	padY := gtx.Dp(unit.Dp(6))
	rowH := gtx.Dp(unit.Dp(14))
	headerH := gtx.Dp(unit.Dp(15))
	swatchW := gtx.Dp(unit.Dp(10))
	colGap := gtx.Dp(unit.Dp(10))

	contentW := measureTextWidth(gtx, th, headerTxt, unit.Sp(9.5))
	for _, r := range rows {
		lw := measureTextWidth(gtx, th, r.label, unit.Sp(9))
		vw := measureTextWidth(gtx, th, r.val, unit.Sp(9))
		w := swatchW + lw + colGap + vw
		if w > contentW {
			contentW = w
		}
	}
	if overflowTxt != "" {
		if w := measureTextWidth(gtx, th, overflowTxt, unit.Sp(8.5)); w > contentW {
			contentW = w
		}
	}
	if deltaLine1 != "" {
		if w := measureTextWidth(gtx, th, deltaLine1, unit.Sp(8.5)); w > contentW {
			contentW = w
		}
	}
	if deltaLine2 != "" {
		if w := measureTextWidth(gtx, th, deltaLine2, unit.Sp(8.5)); w > contentW {
			contentW = w
		}
	}

	availW := plotBox.Dx() - 8
	availH := plotBox.Dy() - 8
	if availW < 40 || availH < 24 {
		return
	}

	tipW := contentW + padX*2
	if tipW > availW {
		tipW = availW
	}

	tipH := padY*2 + headerH + len(rows)*rowH
	if overflowTxt != "" {
		tipH += rowH
	}
	if deltaLine1 != "" {
		tipH += gtx.Dp(unit.Dp(6)) + rowH
		if deltaLine2 != "" {
			tipH += rowH
		}
	}
	if tipH > availH {
		tipH = availH
	}

	anchorPt := image.Pt(int(math.Round(float64(snap.ScreenX))), int(math.Round(float64(snap.ScreenY))))
	rect := clampTooltipRect(anchorPt, image.Pt(tipW, tipH), plotBox)
	if rect.Empty() {
		return
	}

	// Tooltip surface with crisp border and subtle rounded corners.
	bgCol := th.Pal.BgElevated
	bgCol.A = 0xF5
	borderCol := th.Pal.BorderStrong
	if isPinOnly {
		borderCol = th.Pal.SelectionCAD
	}
	rad := gtx.Dp(unit.Dp(3))
	rr := clip.RRect{Rect: rect, NE: rad, NW: rad, SE: rad, SW: rad}
	paint.FillShape(gtx.Ops, bgCol, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1.0}.Op())

	// Accent left edge when pinned or showing delta, clipped strictly inside rounded card.
	if isPinOnly || delta.Valid {
		rrClip := rr.Push(gtx.Ops)
		accentBar := image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+2, rect.Max.Y)
		if accentBar.Dy() > 0 {
			paint.FillShape(gtx.Ops, th.Pal.SelectionCAD, clip.Rect(accentBar).Op())
		}
		rrClip.Pop()
	}

	// Clip tooltip text strictly inside card rect.
	cardClip := clip.Rect(rect).Push(gtx.Ops)
	curY := rect.Min.Y + padY
	xLeft := rect.Min.X + padX
	xRight := rect.Max.X - padX

	// Header
	headerCol := th.Pal.TextPrimary
	if isPinOnly {
		headerCol = th.Pal.SelectionCAD
	}
	drawTextAt(gtx, th, headerTxt, xLeft, curY, unit.Sp(9.5), headerCol)
	curY += headerH

	// Series rows
	for _, r := range rows {
		swSize := gtx.Dp(unit.Dp(6))
		swY := curY + max(1, (rowH-swSize)/2-1)
		paint.FillShape(gtx.Ops, r.col, clip.Rect{
			Min: image.Pt(xLeft, swY),
			Max: image.Pt(xLeft+swSize, swY+swSize),
		}.Op())
		vw := measureTextWidth(gtx, th, r.val, unit.Sp(9))
		valX := max(xLeft+swatchW+4, xRight-vw)
		labelMaxX := max(xLeft+swatchW, valX-4)
		if labelMaxX > xLeft+swatchW {
			lblClip := clip.Rect{
				Min: image.Pt(xLeft+swatchW, curY),
				Max: image.Pt(labelMaxX, curY+rowH),
			}.Push(gtx.Ops)
			drawTextAt(gtx, th, r.label, xLeft+swatchW, curY, unit.Sp(9), th.Pal.TextSecondary)
			lblClip.Pop()
		}
		drawTextAt(gtx, th, r.val, valX, curY, unit.Sp(9), th.Pal.TextPrimary)
		curY += rowH
	}
	if overflowTxt != "" {
		drawTextAt(gtx, th, overflowTxt, xLeft, curY, unit.Sp(8.5), th.Pal.TextMuted)
		curY += rowH
	}

	// Delta section
	if deltaLine1 != "" {
		divY := curY + gtx.Dp(unit.Dp(2))
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
			Min: image.Pt(xLeft, divY), Max: image.Pt(xRight, divY+1),
		}.Op())
		curY += gtx.Dp(unit.Dp(6))
		drawTextAt(gtx, th, deltaLine1, xLeft, curY, unit.Sp(8.5), th.Pal.TextPrimary)
		curY += rowH
		if deltaLine2 != "" {
			drawTextAt(gtx, th, deltaLine2, xLeft, curY, unit.Sp(8.5), th.Pal.TextSecondary)
		}
	}

	cardClip.Pop()
}

func measureTextWidth(gtx layout.Context, th *theme.Theme, s string, size unit.Sp) int {
	mGtx := gtx
	mGtx.Constraints.Min = image.Point{}
	mGtx.Constraints.Max = image.Pt(600, 24)
	rec := op.Record(mGtx.Ops)
	lbl := material.Body2(th.Mat, s)
	lbl.TextSize = size
	lbl.MaxLines = 1
	dims := lbl.Layout(mGtx)
	_ = rec.Stop()
	return dims.Size.X
}
