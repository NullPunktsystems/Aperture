package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/cse"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const loopEditorVertexCount = cse.DefaultVertexCount

// LoopEditorPanel implements Aperture's interactive 2D Cross-Section Loop Editor
// backed by Gongjang-core/pkg/ui/cse.Editor.
type LoopEditorPanel struct {
	ctrl              *app.Controller
	editor            *cse.Editor
	lastRev           model.RevisionID
	lastFus           int
	lastSceneVer      uint64
	lastHadPreview    bool
	previewingFromCSE bool

	numExpanded   bool
	numHdrClk     widget.Clickable
	scaleXMinus   widget.Clickable
	scaleXPlus    widget.Clickable
	scaleYMinus   widget.Clickable
	scaleYPlus    widget.Clickable
	offXMinus     widget.Clickable
	offXPlus      widget.Clickable
	offYMinus     widget.Clickable
	offYPlus      widget.Clickable
	offZMinus     widget.Clickable
	offZPlus      widget.Clickable
	rotXMinus     widget.Clickable
	rotXPlus      widget.Clickable
	rotYMinus     widget.Clickable
	rotYPlus      widget.Clickable
	rotZMinus     widget.Clickable
	rotZPlus      widget.Clickable
	btnCanopyArch widget.Clickable
}

// NewLoopEditorPanel constructs an interactive 2D Cross-Section Loop Editor panel.
func NewLoopEditorPanel(ctrl *app.Controller) *LoopEditorPanel {
	p := &LoopEditorPanel{ctrl: ctrl, lastFus: -1, numExpanded: true}
	p.editor = cse.NewEditor(cse.Config{
		Title:               "Cross-section Editor",
		EmptyMessage:        "No fuselage in model. Use + Add Part -> Fuselage / Body to sculpt cross-section loops.",
		StationEndLabels:    [3]string{"FWD", "MID", "AFT"},
		VertexCount:         loopEditorVertexCount,
		ShowClose:           true,
		ShowTopologyActions: true,
	}, cse.Callbacks{
		OnClose: func() {
			if p.ctrl != nil {
				p.ctrl.SetLoopEditorOpen(false)
			}
		},
		OnStationChange: func(stationIdx int) {
			if p.ctrl != nil {
				p.ctrl.SetActiveStation(stationIdx)
			}
		},
		OnPreview: func(stationIdx int, sec cse.Section) {
			p.previewSection(stationIdx, sec)
		},
		OnCancelPreview: func() {
			p.previewingFromCSE = false
			if p.ctrl != nil {
				p.ctrl.SetPreviewModel(nil)
			}
		},
		OnCommit: func(stationIdx int, sec cse.Section, desc string) {
			p.commitSection(stationIdx, sec, desc)
		},
		OnAddStation: func(stationIdx int) {
			p.addStation(stationIdx)
		},
		OnDeleteStation: func(stationIdx int) {
			p.deleteStation(stationIdx)
		},
		OnSplitStation: func(stationIdx int) {
			if p.ctrl == nil {
				return
			}
			m := p.ctrl.Store.Snapshot()
			fIdx := p.ctrl.ActiveFuselageIndex(m)
			splitFuselageAtStation(p.ctrl, fIdx, stationIdx)
		},
		OnExtrudeStation: func(stationIdx int) {
			if p.ctrl == nil {
				return
			}
			m := p.ctrl.Store.Snapshot()
			fIdx := p.ctrl.ActiveFuselageIndex(m)
			extrudeFuselageStation(p.ctrl, fIdx, stationIdx)
		},
		OnVertexFocus: func(activeVert, hoverVert int) {
			if p.ctrl != nil && (p.ctrl.ActiveCSEVert != activeVert || p.ctrl.HoverCSEVert != hoverVert) {
				p.ctrl.ActiveCSEVert = activeVert
				p.ctrl.HoverCSEVert = hoverVert
				p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
			}
		},
		OnFocusChange: func(focused bool) {
			if p.ctrl != nil {
				p.ctrl.SetCSEFocused(focused)
			}
		},
	})
	return p
}

func (p *LoopEditorPanel) ID() dock.PanelID { return "loop_editor" }
func (p *LoopEditorPanel) Title() string    { return "Cross-section Editor" }

// HasSelectedVertices reports whether the embedded CSE has one or more selected vertices.
func (p *LoopEditorPanel) HasSelectedVertices() bool {
	return p != nil && p.editor != nil && p.editor.HasSelectedVertices()
}

// DeleteSelectedVertices deletes currently selected CSE vertices.
func (p *LoopEditorPanel) DeleteSelectedVertices() bool {
	if p == nil || p.editor == nil {
		return false
	}
	return p.editor.DeleteSelectedVertices()
}

// ClearVertexSelection clears the CSE vertex selection without closing the dock.
func (p *LoopEditorPanel) ClearVertexSelection() {
	if p != nil && p.editor != nil {
		p.editor.ClearSelection()
	}
}

// SetSelectedVertices sets the selected CSE vertex indices (used by UI and tests).
func (p *LoopEditorPanel) SetSelectedVertices(indices []int) {
	if p != nil && p.editor != nil {
		p.editor.SetSelectedVertices(indices)
	}
}

// Layout synchronizes the active fuselage stations into the shared CSE widget and renders it.
func (p *LoopEditorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	var activeFus model.FuselageSpec
	activeFusIdx := -1
	activeStaIdx := 0
	if p.ctrl != nil && p.ctrl.Store != nil {
		hasPreview := p.ctrl.HasPreviewModel()
		sceneVer := p.ctrl.SceneVersion()
		m := p.ctrl.Store.Snapshot()
		if hasPreview && !p.previewingFromCSE {
			if pm := p.ctrl.ActiveModelSnapshot(); pm != nil {
				m = pm
			}
		}
		if m == nil {
			p.editor.SetSections(nil, 0)
			p.lastRev = ""
			p.lastFus = -1
			p.lastSceneVer = sceneVer
			p.lastHadPreview = hasPreview
			return p.editor.Layout(gtx, th)
		}
		fIdx := p.ctrl.ActiveFuselageIndex(m)
		if fIdx < 0 || len(m.Geometry.Fuselages[fIdx].Sections) == 0 {
			p.editor.SetSections(nil, 0)
			p.lastRev = m.Revision
			p.lastFus = -1
			p.lastSceneVer = sceneVer
			p.lastHadPreview = hasPreview
		} else {
			fus := m.Geometry.Fuselages[fIdx]
			activeFus = fus
			activeFusIdx = fIdx
			needsSync := m.Revision != p.lastRev || fIdx != p.lastFus ||
				(hasPreview && !p.previewingFromCSE && sceneVer != p.lastSceneVer) ||
				(!hasPreview && p.lastHadPreview)
			if needsSync {
				secs := make([]cse.Section, len(fus.Sections))
				for i, s := range fus.Sections {
					secs[i] = fuselageSectionToCSEForFuselage(fus, s)
				}
				if p.ctrl.ActiveStation < 0 || p.ctrl.ActiveStation >= len(secs) {
					p.ctrl.ActiveStation = len(secs) / 2
				}
				p.editor.SetSections(secs, p.ctrl.ActiveStation)
				p.lastRev = m.Revision
				p.lastFus = fIdx
				p.lastSceneVer = sceneVer
				p.lastHadPreview = hasPreview
			} else if p.editor.ActiveStation() != p.ctrl.ActiveStation {
				p.editor.SetActiveStation(p.ctrl.ActiveStation)
			}
			activeStaIdx = clampInt(p.ctrl.ActiveStation, 0, len(fus.Sections)-1)
		}
	}
	if activeFusIdx < 0 {
		return p.editor.Layout(gtx, th)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.editor.Layout(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutNumericTransformStrip(gtx, th, activeFusIdx, activeStaIdx, activeFus)
		}),
	)
}

func (p *LoopEditorPanel) layoutNumericTransformStrip(
	gtx layout.Context,
	th *theme.Theme,
	fIdx, sIdx int,
	fus model.FuselageSpec,
) layout.Dimensions {
	if sIdx < 0 || sIdx >= len(fus.Sections) {
		return layout.Dimensions{}
	}
	sec := fus.Sections[sIdx]
	effW, effH := app.FuselageSectionEffectiveDims(sec)
	open, startDeg, endDeg := fus.EffectiveOpenArc(sec)
	isCanopyArch := open && math.Abs(startDeg-0.0) < 5.0 && math.Abs(endDeg-180.0) < 5.0

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, &p.numHdrClk, "Loop Transform (3D Synced)", p.numExpanded, func() {
				p.numExpanded = !p.numExpanded
			})
		}),
	}
	if p.numExpanded {
		const stepM = 0.05
		const stepDeg = 5.0
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Scale X (Width)", th.FormatLength(effW), false, &p.scaleXMinus, &p.scaleXPlus,
					func() { p.ctrl.ResizeFuselageStation(fIdx, sIdx, effW-stepM, effH) },
					func() { p.ctrl.ResizeFuselageStation(fIdx, sIdx, effW+stepM, effH) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Scale Y (Height)", th.FormatLength(effH), true, &p.scaleYMinus, &p.scaleYPlus,
					func() { p.ctrl.ResizeFuselageStation(fIdx, sIdx, effW, effH-stepM) },
					func() { p.ctrl.ResizeFuselageStation(fIdx, sIdx, effW, effH+stepM) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Offset X (Sta)", th.FormatLength(sec.StationX), false, &p.offXMinus, &p.offXPlus,
					func() { p.ctrl.MoveFuselageStationXYZ(fIdx, sIdx, -stepM, 0, 0) },
					func() { p.ctrl.MoveFuselageStationXYZ(fIdx, sIdx, +stepM, 0, 0) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Offset Y (Lat)", th.FormatLength(sec.OffsetY), true, &p.offYMinus, &p.offYPlus,
					func() { p.ctrl.MoveFuselageStationXYZ(fIdx, sIdx, 0, -stepM, 0) },
					func() { p.ctrl.MoveFuselageStationXYZ(fIdx, sIdx, 0, +stepM, 0) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Offset Z (Vert)", th.FormatLength(sec.CenterZ), false, &p.offZMinus, &p.offZPlus,
					func() { p.ctrl.MoveFuselageStationXYZ(fIdx, sIdx, 0, 0, -stepM) },
					func() { p.ctrl.MoveFuselageStationXYZ(fIdx, sIdx, 0, 0, +stepM) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Rot X (Loop)", fmt.Sprintf("%.1f deg", sec.RotateDeg), true, &p.rotXMinus, &p.rotXPlus,
					func() { p.ctrl.RotateFuselageStation(fIdx, sIdx, -stepDeg) },
					func() { p.ctrl.RotateFuselageStation(fIdx, sIdx, +stepDeg) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Rot Y (Pitch)", fmt.Sprintf("%.1f deg", fus.RotationDeg.Y), false, &p.rotYMinus, &p.rotYPlus,
					func() { p.stepFuselageAxisRotation(fIdx, 1, -stepDeg) },
					func() { p.stepFuselageAxisRotation(fIdx, 1, +stepDeg) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepper(gtx, th, "Rot Z (Yaw)", fmt.Sprintf("%.1f deg", fus.RotationDeg.Z), true, &p.rotZMinus, &p.rotZPlus,
					func() { p.stepFuselageAxisRotation(fIdx, 2, -stepDeg) },
					func() { p.stepFuselageAxisRotation(fIdx, 2, +stepDeg) },
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					lbl := "Open Canopy Arch (0-180 deg)"
					if isCanopyArch {
						lbl = "Close Canopy Loop (360 deg)"
					}
					return components.Button(gtx, th, &p.btnCanopyArch, lbl, components.ButtonSecondary, components.ButtonCompact, isCanopyArch, func() {
						editFuselageStationSorted(p.ctrl, fIdx, sIdx, "canopy-arch", func(dst *model.FuselageSection) {
							if isCanopyArch {
								dst.OpenLoop = false
								dst.OpenArcStartDeg = 0
								dst.OpenArcEndDeg = 0
							} else {
								dst.OpenLoop = true
								dst.OpenArcStartDeg = 0
								dst.OpenArcEndDeg = 180
							}
						})
					})
				})
			}),
		)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (p *LoopEditorPanel) stepFuselageAxisRotation(fIdx, axis int, dDeg float64) {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil {
		return
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	switch axis {
	case 0:
		updated.RotationDeg.X += dDeg
	case 1:
		updated.RotationDeg.Y += dDeg
	case 2:
		updated.RotationDeg.Z += dDeg
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("loop-fus-rot-%d-%d", fIdx, axis),
		Desc:  fmt.Sprintf("Rotate %s", orig.Name),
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
	_ = p.ctrl.CommitEditInteractive(cmd)
}

func (p *LoopEditorPanel) previewSection(sIdx int, sec cse.Section) {
	if p.ctrl == nil {
		return
	}
	p.previewingFromCSE = true
	snap := p.ctrl.Store.Snapshot()
	fIdx := p.ctrl.ActiveFuselageIndex(snap)
	if fIdx < 0 || sIdx < 0 || sIdx >= len(snap.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	preview, err := snap.Clone()
	if err != nil {
		return
	}
	preview.Geometry.Fuselages[fIdx].Sections[sIdx] = cseSectionToFuselage(sec)
	p.ctrl.SetPreviewModel(preview)
}

func (p *LoopEditorPanel) commitSection(sIdx int, sec cse.Section, desc string) {
	if p.ctrl == nil {
		return
	}
	p.previewingFromCSE = false
	p.ctrl.SetPreviewModel(nil)
	snap := p.ctrl.Store.Snapshot()
	fIdx := p.ctrl.ActiveFuselageIndex(snap)
	if fIdx < 0 || sIdx < 0 || sIdx >= len(snap.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	if desc == "" {
		desc = "Edit Cross-Section"
	}
	editFuselageStationSorted(p.ctrl, fIdx, sIdx, desc, func(dst *model.FuselageSection) {
		*dst = cseSectionToFuselage(sec)
	})
}

func (p *LoopEditorPanel) addStation(sIdx int) {
	if p.ctrl == nil {
		return
	}
	snap := p.ctrl.Store.Snapshot()
	fIdx := p.ctrl.ActiveFuselageIndex(snap)
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return
	}
	splitFuselageAtStation(p.ctrl, fIdx, sIdx)
}

func (p *LoopEditorPanel) deleteStation(sIdx int) {
	if p.ctrl == nil {
		return
	}
	cur := p.ctrl.Store.Snapshot()
	fIdx := p.ctrl.ActiveFuselageIndex(cur)
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	p.ctrl.DeleteFuselageStation(fIdx, sIdx)
}

func fuselageSectionToCSEForFuselage(f model.FuselageSpec, s model.FuselageSection) cse.Section {
	out := fuselageSectionToCSE(s)
	if open, startDeg, endDeg := f.EffectiveOpenArc(s); open {
		out.OpenLoop = true
		out.OpenArcStartDeg = startDeg
		out.OpenArcEndDeg = endDeg
	}
	return out
}

func fuselageSectionToCSE(s model.FuselageSection) cse.Section {
	out := cse.Section{
		StationX:        s.StationX,
		Width:           s.Width,
		Height:          s.Height,
		OffsetY:         s.OffsetY,
		CenterZ:         s.CenterZ,
		RotateDeg:       s.RotateDeg,
		Shape:           s.Shape,
		ExpTop:          s.ExpTop,
		ExpBot:          s.ExpBot,
		OpenLoop:        s.OpenLoop,
		OpenArcStartDeg: s.OpenArcStartDeg,
		OpenArcEndDeg:   s.OpenArcEndDeg,
		PanelMaterial:   s.PanelMaterial,
	}
	if len(s.ContourYZ) > 0 {
		out.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	return out
}

func cseSectionToFuselage(s cse.Section) model.FuselageSection {
	out := model.FuselageSection{
		StationX:        s.StationX,
		Width:           s.Width,
		Height:          s.Height,
		OffsetY:         s.OffsetY,
		CenterZ:         s.CenterZ,
		RotateDeg:       s.RotateDeg,
		Shape:           s.Shape,
		ExpTop:          s.ExpTop,
		ExpBot:          s.ExpBot,
		OpenLoop:        s.OpenLoop,
		OpenArcStartDeg: s.OpenArcStartDeg,
		OpenArcEndDeg:   s.OpenArcEndDeg,
		PanelMaterial:   s.PanelMaterial,
	}
	if len(s.ContourYZ) > 0 {
		out.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	return out
}

func loopEditorContourPoints(sec model.FuselageSection, open bool, startDeg, endDeg float64) [][2]float64 {
	cs := fuselageSectionToCSE(sec)
	cs.OpenLoop = open
	cs.OpenArcStartDeg = startDeg
	cs.OpenArcEndDeg = endDeg
	return cse.ContourPoints(cs, loopEditorVertexCount)
}

func applyFreeformVertexDrag(sec model.FuselageSection, open bool, startDeg, endDeg float64, idx int, yM, zM float64, xMirror, yMirror bool) model.FuselageSection {
	cs := fuselageSectionToCSE(sec)
	cs.OpenLoop = open
	cs.OpenArcStartDeg = startDeg
	cs.OpenArcEndDeg = endDeg
	pts := cse.ContourPoints(cs, loopEditorVertexCount)
	partners := cse.CaptureMirrorPartners(pts, idx)
	updated := cse.ApplyVertexDrag(cs, idx, yM, zM, xMirror, yMirror, &partners)
	return cseSectionToFuselage(updated)
}

func stationEndLabel(idx, total int) string {
	switch {
	case idx <= 0:
		return "FWD"
	case idx >= total-1:
		return "AFT"
	default:
		return "MID"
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

func insertFuselageStationAtBayMidpoint(ctrl *app.Controller, fIdx, bayIdx int) {
	if ctrl == nil {
		return
	}
	ctrl.InsertFuselageStationAtBayMidpoint(fIdx, bayIdx)
}

func splitFuselageAtStation(ctrl *app.Controller, fIdx, sIdx int) {
	if ctrl == nil {
		return
	}
	ctrl.SplitFuselageAtStation(fIdx, sIdx)
}

func extrudeFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	if ctrl == nil {
		return
	}
	ctrl.ExtrudeFuselageStation(fIdx, sIdx)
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
