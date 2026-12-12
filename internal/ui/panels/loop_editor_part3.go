package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"math"
)

func (p *LoopEditorPanel) mergeSelectedVertices(fus model.FuselageSpec, fIdx, sIdx int, sel []int) {
	if len(sel) < 2 {
		return
	}
	p.mutateStation(fIdx, sIdx, "Merge Vertices", func(s *model.FuselageSection) {
		p.ensureContour(s, fus)
		if len(s.ContourYZ) < 3 {
			return
		}
		anchor := s.ContourYZ[sel[0]]
		for _, idx := range sel[1:] {
			if idx >= 0 && idx < len(s.ContourYZ) {
				s.ContourYZ[idx] = anchor
			}
		}
	})
}

func (p *LoopEditorPanel) nudgeSelectedVertices(fus model.FuselageSpec, fIdx, sIdx int, sel []int, dy, dz float64) {
	if len(sel) == 0 {
		return
	}
	p.mutateStation(fIdx, sIdx, "Nudge Vertices", func(s *model.FuselageSection) {
		p.ensureContour(s, fus)
		for _, idx := range sel {
			if idx >= 0 && idx < len(s.ContourYZ) {
				s.ContourYZ[idx][0] += dy
				s.ContourYZ[idx][1] += dz
			}
		}
	})
}

func (p *LoopEditorPanel) applyBlendToStation(fus model.FuselageSpec, fIdx, sIdx int, alpha float64) {
	if alpha <= 0 {
		return
	}
	if alpha > 1 {
		alpha = 1
	}
	p.mutateStation(fIdx, sIdx, "Blend Cross-Section", func(s *model.FuselageSection) {
		p.ensureContour(s, fus)
		n := len(s.ContourYZ)
		if n < 3 {
			return
		}
		targetSec := *s
		targetSec.ContourYZ = nil
		switch p.blendTargetIdx {
		case 0: // Circle
			targetSec.Shape = "ellipse"
			targetSec.ExpTop, targetSec.ExpBot = 2.0, 2.0
		case 1: // Square
			targetSec.Shape = "superellipse"
			targetSec.ExpTop, targetSec.ExpBot = 4.5, 4.5
		case 2: // Chine
			targetSec.Shape = "chine"
			targetSec.ExpTop, targetSec.ExpBot = 2.2, 1.6
		case 3: // Superellipse
			targetSec.Shape = "superellipse"
			targetSec.ExpTop, targetSec.ExpBot = 3.0, 2.6
		case 4: // Clipboard
			if p.hasCopied {
				targetSec = cloneFuselageSection(p.copiedSec)
			}
		}
		for i := 0; i < n; i++ {
			th := math.Pi*0.5 + 2.0*math.Pi*float64(i)/float64(n)
			ty, tz := scene.EvaluateFuselageSectionPoint(targetSec, th)
			s.ContourYZ[i][0] = s.ContourYZ[i][0]*(1-alpha) + ty*alpha
			s.ContourYZ[i][1] = s.ContourYZ[i][1]*(1-alpha) + tz*alpha
		}
	})
}

func (p *LoopEditorPanel) layoutShapeSelector(gtx layout.Context, th *theme.Theme, fIdx, sIdx int, sec model.FuselageSection) layout.Dimensions {
	activeShape := 0
	switch sec.Shape {
	case "chine":
		activeShape = 1
	case "superellipse":
		activeShape = 2
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.FlyoutCategoryHeader(gtx, th, nil, "Cross-Section Shape & Transform", true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControlFull(gtx, th, []string{"Ellipse", "Chine", "Super"}, activeShape, p.shapeClicks[:], func(idx int) {
					shapes := []string{"ellipse", "chine", "superellipse"}
					chosen := shapes[idx]
					p.mutateStation(fIdx, sIdx, "Station Shape", func(s *model.FuselageSection) {
						s.Shape = chosen
						s.ContourYZ = nil
						if chosen == "ellipse" {
							s.ExpTop = 2.0
							s.ExpBot = 2.0
						} else if chosen == "chine" && s.ExpTop < 1.2 {
							s.ExpTop = 2.2
							s.ExpBot = 1.6
						}
					})
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return compactCheckbox(gtx, th, &p.btnOpenLoop, "Open Half-Shell (Cockpit / Cutaway)", sec.OpenLoop, func() {
					p.mutateStation(fIdx, sIdx, "Open Half-Shell", func(s *model.FuselageSection) {
						s.OpenLoop = !s.OpenLoop
						if s.OpenLoop && s.OpenArcStartDeg == 0 && s.OpenArcEndDeg == 0 {
							s.OpenArcStartDeg = 180.0
							s.OpenArcEndDeg = 360.0
						}
						s.ContourYZ = nil
					})
				})
			})
		}),
	)
}

func (p *LoopEditorPanel) layoutStationSliders(gtx layout.Context, th *theme.Theme, fIdx, sIdx int, sec model.FuselageSection) layout.Dimensions {
	expTop := sec.ExpTop
	if expTop <= 0 {
		expTop = 2.0
	}
	expBot := sec.ExpBot
	if expBot <= 0 {
		expBot = 2.0
	}
	arcStart := sec.OpenArcStartDeg
	arcEnd := sec.OpenArcEndDeg
	if sec.OpenLoop && arcStart == 0 && arcEnd == 0 {
		arcStart, arcEnd = 180.0, 360.0
	}
	if arcEnd <= arcStart {
		arcEnd = arcStart + 180.0
	}

	components.SetSliderNorm(&p.slWidth, sec.Width, 0.05, 5.0)
	components.SetSliderNorm(&p.slHeight, sec.Height, 0.05, 4.5)
	components.SetSliderNorm(&p.slStationX, sec.StationX, -2.0, 25.0)
	components.SetSliderNorm(&p.slOffsetY, sec.OffsetY, -2.0, 2.0)
	components.SetSliderNorm(&p.slCenterZ, sec.CenterZ, -1.5, 1.5)
	components.SetSliderNorm(&p.slRotateDeg, sec.RotateDeg, -180.0, 180.0)
	components.SetSliderNorm(&p.slExpTop, expTop, 0.6, 5.0)
	components.SetSliderNorm(&p.slExpBot, expBot, 0.6, 5.0)
	components.SetSliderNorm(&p.slArcStart, arcStart, 0.0, 360.0)
	components.SetSliderNorm(&p.slArcEnd, arcEnd, 15.0, 540.0)

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Scale X (Width)", th.FormatLength(sec.Width), &p.slWidth)
			if ch {
				v := components.SliderValue(&p.slWidth, 0.05, 5.0)
				p.handleSliderChange(&p.slWidth, fIdx, sIdx, sec, "Station Width", func(s *model.FuselageSection) {
					if len(s.ContourYZ) >= 3 && s.Width > 1e-4 {
						scaleY := v / s.Width
						for i := range s.ContourYZ {
							s.ContourYZ[i][0] *= scaleY
						}
					}
					s.Width = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Scale Y (Height)", th.FormatLength(sec.Height), &p.slHeight)
			if ch {
				v := components.SliderValue(&p.slHeight, 0.05, 4.5)
				p.handleSliderChange(&p.slHeight, fIdx, sIdx, sec, "Station Height", func(s *model.FuselageSection) {
					if len(s.ContourYZ) >= 3 && s.Height > 1e-4 {
						scaleZ := v / s.Height
						for i := range s.ContourYZ {
							s.ContourYZ[i][1] *= scaleZ
						}
					}
					s.Height = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset X (Station)", th.FormatLength(sec.StationX), &p.slStationX)
			if ch {
				v := components.SliderValue(&p.slStationX, -2.0, 25.0)
				p.handleSliderChange(&p.slStationX, fIdx, sIdx, sec, "Station X", func(s *model.FuselageSection) { s.StationX = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Y (Lateral)", th.FormatLength(sec.OffsetY), &p.slOffsetY)
			if ch {
				v := components.SliderValue(&p.slOffsetY, -2.0, 2.0)
				p.handleSliderChange(&p.slOffsetY, fIdx, sIdx, sec, "Offset Y", func(s *model.FuselageSection) { s.OffsetY = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Offset Z (Vertical)", th.FormatLength(sec.CenterZ), &p.slCenterZ)
			if ch {
				v := components.SliderValue(&p.slCenterZ, -1.5, 1.5)
				p.handleSliderChange(&p.slCenterZ, fIdx, sIdx, sec, "Station Z", func(s *model.FuselageSection) { s.CenterZ = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Rotate (deg)", fmt.Sprintf("%.0f deg", sec.RotateDeg), &p.slRotateDeg)
			if ch {
				v := components.SliderValue(&p.slRotateDeg, -180.0, 180.0)
				p.handleSliderChange(&p.slRotateDeg, fIdx, sIdx, sec, "Rotate", func(s *model.FuselageSection) { s.RotateDeg = v })
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Upper Chine / Exp", fmt.Sprintf("%.2f", expTop), &p.slExpTop)
			if ch {
				v := components.SliderValue(&p.slExpTop, 0.6, 5.0)
				p.handleSliderChange(&p.slExpTop, fIdx, sIdx, sec, "Upper Exponent", func(s *model.FuselageSection) {
					if s.Shape == "" || s.Shape == "ellipse" {
						s.Shape = "superellipse"
					}
					s.ContourYZ = nil
					s.ExpTop = v
				})
			}
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d, ch := components.FlyoutSliderRow(gtx, th, "Lower Chine / Exp", fmt.Sprintf("%.2f", expBot), &p.slExpBot)
			if ch {
				v := components.SliderValue(&p.slExpBot, 0.6, 5.0)
				p.handleSliderChange(&p.slExpBot, fIdx, sIdx, sec, "Lower Exponent", func(s *model.FuselageSection) {
					if s.Shape == "" || s.Shape == "ellipse" {
						s.Shape = "superellipse"
					}
					s.ContourYZ = nil
					s.ExpBot = v
				})
			}
			return d
		}),
	}
	if sec.OpenLoop {
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d, ch := components.FlyoutSliderRow(gtx, th, "Arc Start (deg)", fmt.Sprintf("%.0f deg", arcStart), &p.slArcStart)
				if ch {
					v := components.SliderValue(&p.slArcStart, 0.0, 360.0)
					p.handleSliderChange(&p.slArcStart, fIdx, sIdx, sec, "Open Arc Start", func(s *model.FuselageSection) {
						s.OpenArcStartDeg = v
						if s.OpenArcEndDeg <= v+15.0 {
							s.OpenArcEndDeg = math.Min(540.0, v+15.0)
						}
						s.ContourYZ = nil
					})
				}
				return d
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d, ch := components.FlyoutSliderRow(gtx, th, "Arc End (deg)", fmt.Sprintf("%.0f deg", arcEnd), &p.slArcEnd)
				if ch {
					v := components.SliderValue(&p.slArcEnd, 15.0, 540.0)
					p.handleSliderChange(&p.slArcEnd, fIdx, sIdx, sec, "Open Arc End", func(s *model.FuselageSection) {
						if v <= s.OpenArcStartDeg+15.0 {
							v = s.OpenArcStartDeg + 15.0
						}
						s.OpenArcEndDeg = v
						s.ContourYZ = nil
					})
				}
				return d
			}),
		)
	}
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	if p.sliderActive != nil && !p.sliderActive.Dragging() {
		p.finishSliderDrag()
	}
	return dims
}

// mutateStation routes all station edits through pendingSec when !autoApply
// and commits immediately (with monotonic StationX sorting) when autoApply is on.
func (p *LoopEditorPanel) mutateStation(fIdx, sIdx int, field string, mut func(*model.FuselageSection)) {
	if !p.autoApply {
		if p.pendingSec == nil {
			cur := p.ctrl.Store.Snapshot()
			if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(cur.Geometry.Fuselages[fIdx].Sections) {
				return
			}
			cp := cloneFuselageSection(cur.Geometry.Fuselages[fIdx].Sections[sIdx])
			p.pendingSec = &cp
		}
		mut(p.pendingSec)
		p.ctrl.MarkDirty(app.DirtyLayout)
		return
	}
	p.pendingSec = nil
	editFuselageStationSorted(p.ctrl, fIdx, sIdx, field, mut)
}

func (p *LoopEditorPanel) applyPending(fIdx int) {
	if p.pendingSec == nil || fIdx < 0 {
		return
	}
	cp := cloneFuselageSection(*p.pendingSec)
	editFuselageStationSorted(p.ctrl, fIdx, p.ctrl.ActiveStation, "Apply Cross-Section", func(s *model.FuselageSection) {
		*s = cloneFuselageSection(cp)
	})
	p.pendingSec = nil
}

func (p *LoopEditorPanel) handleSliderChange(sl *widget.Float, fIdx, sIdx int, sec model.FuselageSection, field string, mut func(*model.FuselageSection)) {
	if !p.autoApply {
		p.mutateStation(fIdx, sIdx, field, mut)
		return
	}
	if sl != nil && sl.Dragging() {
		if p.sliderActive != sl {
			if p.sliderActive != nil {
				p.finishSliderDrag()
			}
			snap := p.ctrl.Store.Snapshot()
			if snap == nil || fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(snap.Geometry.Fuselages[fIdx].Sections) {
				return
			}
			p.sliderActive = sl
			p.sliderField = field
			p.sliderFusIdx = fIdx
			p.sliderStaIdx = sIdx
			p.sliderOrigFus = cloneFuselageSpec(snap.Geometry.Fuselages[fIdx])
			p.sliderCurSec = cloneFuselageSection(sec)
			p.sliderDirty = false
		}
		mut(&p.sliderCurSec)
		p.sliderDirty = true
		p.previewStationSection(p.sliderFusIdx, p.sliderStaIdx, p.sliderCurSec)
		return
	}
	if p.sliderActive == sl {
		mut(&p.sliderCurSec)
		p.sliderDirty = true
		p.finishSliderDrag()
		return
	}
	p.mutateStation(fIdx, sIdx, field, mut)
}

func (p *LoopEditorPanel) finishSliderDrag() {
	if p.sliderActive == nil {
		return
	}
	fIdx := p.sliderFusIdx
	sIdx := p.sliderStaIdx
	field := p.sliderField
	orig := cloneFuselageSpec(p.sliderOrigFus)
	finalSec := cloneFuselageSection(p.sliderCurSec)
	dirty := p.sliderDirty

	p.sliderActive = nil
	p.sliderDirty = false
	p.dragHasPreview = false
	p.ctrl.SetPreviewModel(nil)

	if !dirty || sIdx < 0 || sIdx >= len(orig.Sections) {
		return
	}
	nextFus := cloneFuselageSpec(orig)
	nextFus.Sections[sIdx] = finalSec
	newActive := nextFus.SortSections(sIdx)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-sta-%d-%d-%s", fIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s station %d %s", orig.Name, sIdx+1, field),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nextFus)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := p.ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
		p.ctrl.ActiveStation = newActive
	}
}

func (p *LoopEditorPanel) previewStationSection(fIdx, sIdx int, updated model.FuselageSection) {
	snap := p.ctrl.Store.Snapshot()
	if snap == nil || fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return
	}
	if sIdx < 0 || sIdx >= len(snap.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	preview, err := snap.Clone()
	if err != nil {
		return
	}
	preview.Geometry.Fuselages[fIdx].Sections[sIdx] = cloneFuselageSection(updated)
	p.dragHasPreview = true
	p.ctrl.SetPreviewModel(preview)
}

func (p *LoopEditorPanel) finishDraggedStation(commit bool) {
	hadPreview := p.dragHasPreview
	fIdx := p.dragFusIdx
	sIdx := p.dragStaIdx
	orig := cloneFuselageSpec(p.dragOrigFus)
	finalSec := cloneFuselageSection(p.dragCurSec)
	p.dragHasPreview = false

	if hadPreview {
		p.ctrl.SetPreviewModel(nil)
	}
	if commit && sIdx >= 0 && sIdx < len(orig.Sections) {
		nextFus := cloneFuselageSpec(orig)
		nextFus.Sections[sIdx] = finalSec
		newActive := nextFus.SortSections(sIdx)
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("sculpt-sta-%d-%d", fIdx, sIdx),
			Desc:  fmt.Sprintf("Sculpt %s station %d", orig.Name, sIdx+1),
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nextFus)
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
				}
				return nil
			},
		}
		if err := p.ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
			p.ctrl.ActiveStation = newActive
		}
	}
}

func editFuselageStationSorted(ctrl *app.Controller, fIdx, sIdx int, field string, mut func(*model.FuselageSection)) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(cur.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	mut(&updated.Sections[sIdx])
	newActive := updated.SortSections(sIdx)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-sta-%d-%d-%s", fIdx, sIdx, field),
		Desc:  fmt.Sprintf("Edit %s station %d %s", orig.Name, sIdx+1, field),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
		ctrl.ActiveStation = newActive
	}
}

func cloneFuselageSection(s model.FuselageSection) model.FuselageSection {
	cp := s
	if len(s.ContourYZ) > 0 {
		cp.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	return cp
}

func loopEditorContourPoints(sec model.FuselageSection, open bool, startDeg, endDeg float64) [][2]float64 {
	if len(sec.ContourYZ) >= 3 {
		return sec.ContourYZ
	}
	pts := make([][2]float64, loopEditorVertexCount)
	if open {
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		for i := 0; i < loopEditorVertexCount; i++ {
			frac := float64(i) / float64(loopEditorVertexCount-1)
			th := startRad + frac*(endRad-startRad)
			y, z := scene.EvaluateFuselageSectionPoint(sec, th)
			pts[i] = [2]float64{y, z}
		}
		return pts
	}
	for i := 0; i < loopEditorVertexCount; i++ {
		th := 2.0 * math.Pi * float64(i) / float64(loopEditorVertexCount)
		y, z := scene.EvaluateFuselageSectionPoint(sec, th)
		pts[i] = [2]float64{y, z}
	}
	return pts
}

func nearestLoopVertex(verts []f32.Point, pos f32.Point, maxDistPx float64) int {
	best := -1
	bestD := maxDistPx
	for i, pt := range verts {
		d := math.Hypot(float64(pt.X-pos.X), float64(pt.Y-pos.Y))
		if d <= bestD {
			bestD = d
			best = i
		}
	}
	return best
}

type contourMirrorPartners struct {
	xIdx      int
	yIdx      int
	xyIdx     int
	isCenterY bool
	isCenterZ bool
}

func stationEndLabel(sIdx, nSta int) string {
	if nSta <= 1 || sIdx <= 0 {
		return "NOSE"
	}
	if sIdx >= nSta-1 {
		return "AFT"
	}
	return "MID"
}

func captureContourMirrorPartners(pts [][2]float64, idx int) contourMirrorPartners {
	p := contourMirrorPartners{xIdx: -1, yIdx: -1, xyIdx: -1}
	if idx < 0 || idx >= len(pts) {
		return p
	}
	maxHalf := 0.08
	for _, pt := range pts {
		maxHalf = math.Max(maxHalf, math.Max(math.Abs(pt[0]), math.Abs(pt[1])))
	}
	tol := math.Max(0.15, 0.25*maxHalf)
	origY, origZ := pts[idx][0], pts[idx][1]
	p.isCenterY = math.Abs(origY) <= 1e-3
	p.isCenterZ = math.Abs(origZ) <= 1e-3
	if !p.isCenterY {
		p.xIdx = findMirrorContourIdxTol(pts, idx, -origY, origZ, tol)
	}
	if !p.isCenterZ {
		p.yIdx = findMirrorContourIdxTol(pts, idx, origY, -origZ, tol)
	}
	if !p.isCenterY && !p.isCenterZ {
		xy := findMirrorContourIdxTol(pts, idx, -origY, -origZ, tol)
		if xy >= 0 && xy != p.xIdx && xy != p.yIdx {
			p.xyIdx = xy
		}
	}
	return p
}

// applyFreeformVertexDrag materializes sec.ContourYZ if needed, moves vertex idx
// (and its geometrically matched X/Y mirrored counterparts when enabled), and updates Width/Height bounds.
func applyFreeformVertexDrag(sec model.FuselageSection, open bool, startDeg, endDeg float64, idx int, yM, zM float64, xMirror, yMirror bool) model.FuselageSection {
	return applyFreeformVertexDragWithPartners(sec, open, startDeg, endDeg, idx, yM, zM, xMirror, yMirror, nil)
}

func applyFreeformVertexDragWithPartners(sec model.FuselageSection, open bool, startDeg, endDeg float64, idx int, yM, zM float64, xMirror, yMirror bool, partners *contourMirrorPartners) model.FuselageSection {
	out := cloneFuselageSection(sec)
	if len(out.ContourYZ) < 3 {
		out.ContourYZ = loopEditorContourPoints(sec, open, startDeg, endDeg)
	}
	n := len(out.ContourYZ)
	if idx < 0 || idx >= n {
		return out
	}

	var mp contourMirrorPartners
	if partners != nil {
		mp = *partners
	} else {
		mp = captureContourMirrorPartners(out.ContourYZ, idx)
	}

	yM = clampF64(yM, -2.5, 2.5)
	zM = clampF64(zM, -2.25, 2.25)

	// Keep centerline vertices locked to the symmetry plane only when mirrored.
	if xMirror && mp.isCenterY {
		yM = 0
	}
	if yMirror && mp.isCenterZ {
		zM = 0
	}

	out.ContourYZ[idx] = [2]float64{yM, zM}
	if xMirror && mp.xIdx >= 0 && mp.xIdx < n && mp.xIdx != idx {
		out.ContourYZ[mp.xIdx] = [2]float64{-yM, zM}
	}
	if yMirror && mp.yIdx >= 0 && mp.yIdx < n && mp.yIdx != idx {
		out.ContourYZ[mp.yIdx] = [2]float64{yM, -zM}
	}
	if xMirror && yMirror && mp.xyIdx >= 0 && mp.xyIdx < n && mp.xyIdx != idx && mp.xyIdx != mp.xIdx && mp.xyIdx != mp.yIdx {
		out.ContourYZ[mp.xyIdx] = [2]float64{-yM, -zM}
	}

	minY, maxY := out.ContourYZ[0][0], out.ContourYZ[0][0]
	minZ, maxZ := out.ContourYZ[0][1], out.ContourYZ[0][1]
	for _, pt := range out.ContourYZ[1:] {
		minY = math.Min(minY, pt[0])
		maxY = math.Max(maxY, pt[0])
		minZ = math.Min(minZ, pt[1])
		maxZ = math.Max(maxZ, pt[1])
	}
	out.Width = clampF64(maxY-minY, 0.08, 5.0)
	out.Height = clampF64(maxZ-minZ, 0.08, 4.5)
	return out
}

func findMirrorContourIdx(pts [][2]float64, skipIdx int, targetY, targetZ float64) int {
	return findMirrorContourIdxTol(pts, skipIdx, targetY, targetZ, 0.25)
}

func findMirrorContourIdxTol(pts [][2]float64, skipIdx int, targetY, targetZ, tol float64) int {
	best := -1
	bestD := tol
	for i, pt := range pts {
		if i == skipIdx {
			continue
		}
		d := math.Hypot(pt[0]-targetY, pt[1]-targetZ)
		if d < bestD {
			bestD = d
			best = i
		}
	}
	return best
}

func splitFuselageAtStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) < 2 {
		return
	}
	sIdx = clampInt(sIdx, 0, len(orig.Sections)-1)
	sec := orig.Sections[sIdx]
	updated := cloneFuselageSpec(orig)
	dx := 0.15
	if sIdx+1 < len(orig.Sections) {
		gap := orig.Sections[sIdx+1].StationX - sec.StationX
		if gap < 0.005 {
			return
		}
		dx = math.Min(dx, gap*0.45)
	}
	dup := cloneFuselageSection(sec)
	dup.StationX = sec.StationX + dx
	updated.Sections = append(updated.Sections[:sIdx+1], append([]model.FuselageSection{dup}, updated.Sections[sIdx+1:]...)...)
	newActive := updated.SortSections(sIdx + 1)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("split-fus-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Split fuselage %s at station %d", orig.Name, sIdx+1),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil && newActive >= 0 {
		ctrl.ActiveStation = newActive
	}
}

func extrudeFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return
	}
	updated := cloneFuselageSpec(orig)
	if sIdx == 0 {
		nose := updated.Sections[0]
		ext := cloneFuselageSection(nose)
		ext.StationX = nose.StationX - 0.75
		ext.Width = math.Max(0.12, nose.Width*0.75)
		ext.Height = math.Max(0.12, nose.Height*0.75)
		for i := range ext.ContourYZ {
			ext.ContourYZ[i][0] *= 0.75
			ext.ContourYZ[i][1] *= 0.75
		}
		updated.Sections = append([]model.FuselageSection{ext}, updated.Sections...)
	} else {
		tail := updated.Sections[len(updated.Sections)-1]
		ext := cloneFuselageSection(tail)
		ext.StationX = tail.StationX + 0.85
		ext.Width = math.Max(0.18, tail.Width*0.92)
		ext.Height = math.Max(0.18, tail.Height*0.92)
		for i := range ext.ContourYZ {
			ext.ContourYZ[i][0] *= 0.92
			ext.ContourYZ[i][1] *= 0.92
		}
		updated.Sections = append(updated.Sections, ext)
	}
	nextIdx := len(updated.Sections) - 1
	if sIdx == 0 {
		nextIdx = 0
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("extrude-fus-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Extrude fuselage %s", orig.Name),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err == nil {
		ctrl.ActiveStation = nextIdx
	}
}
