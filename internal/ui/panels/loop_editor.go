package panels

import (
	"fmt"
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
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

	btnCanopyArch widget.Clickable
	btnUnderlay   widget.Clickable
}

// NewLoopEditorPanel constructs an interactive 2D Cross-Section Loop Editor panel.
func NewLoopEditorPanel(ctrl *app.Controller) *LoopEditorPanel {
	p := &LoopEditorPanel{ctrl: ctrl, lastFus: -1}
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
		OnUnderlayChange: func(cfg cse.UnderlayConfig) {
			p.persistUnderlayConfig(cfg)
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

// SetCSEUnderlayEnabled toggles the calibrated 3-view reference underlay inside CSE (#89).
func (p *LoopEditorPanel) SetCSEUnderlayEnabled(enabled bool) {
	if p == nil || p.ctrl == nil {
		return
	}
	SetCSEUnderlayEnabled(p.ctrl, enabled)
}

// CSEUnderlayEnabled reports whether the calibrated 3-view underlay is enabled (#89).
func (p *LoopEditorPanel) CSEUnderlayEnabled() bool {
	if p == nil || p.ctrl == nil {
		return false
	}
	return GetCSEUnderlayEnabled(p.ctrl)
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
	p.syncCSEUnderlay()
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return p.editor.Layout(gtx, th)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutLoopActionStrip(gtx, th, activeFusIdx, activeStaIdx, activeFus)
		}),
	)
}

func (p *LoopEditorPanel) syncCSEUnderlay() {
	if p == nil || p.ctrl == nil || p.editor == nil {
		return
	}
	tv := GetThreeViewState(p.ctrl)
	ax := tv.CSEUnderlayAxis
	if ax < RefPlaneTop || ax > RefPlaneFront {
		ax = RefPlaneFront
	}
	pl := tv.Planes[ax]
	if pl.Image == nil {
		if p.editor.HasUnderlayImage() {
			p.editor.ClearUnderlay()
		}
		return
	}
	wM, hM, ok := pl.WorldDimensions()
	cfg := cse.DefaultUnderlayConfig()
	cfg.Enabled = tv.CSEUnderlayEnabled
	cfg.ImagePath = pl.Path
	cfg.Opacity = float64(tv.CSEUnderlayOpacity)
	if ok {
		cfg.WorldWidthM = wM
		cfg.WorldHeightM = hM
	}
	cfg.CenterYM = pl.Origin.Y
	cfg.CenterZM = pl.Origin.Z
	if m := p.ctrl.ActiveModelSnapshot(); m != nil && m.Geometry.CSEUnderlay != nil {
		persisted := m.Geometry.CSEUnderlay
		if persisted.Opacity > 0 {
			cfg.Opacity = persisted.Opacity
		}
		if persisted.Scale > 0 {
			cfg.Scale = persisted.Scale
		}
		if persisted.WorldWidthM > 0 {
			cfg.WorldWidthM = persisted.WorldWidthM
		}
		if persisted.WorldHeightM > 0 {
			cfg.WorldHeightM = persisted.WorldHeightM
		}
		cfg.FlipH = persisted.FlipH
		cfg.FlipV = persisted.FlipV
	}
	p.editor.SetUnderlay(pl.Image, cfg)
}

func (p *LoopEditorPanel) persistUnderlayConfig(cfg cse.UnderlayConfig) {
	if p == nil || p.ctrl == nil {
		return
	}
	tv := GetThreeViewState(p.ctrl)
	tv.CSEUnderlayEnabled = cfg.Enabled
	if cfg.Opacity > 0 && cfg.Opacity <= 1 {
		tv.CSEUnderlayOpacity = float32(cfg.Opacity)
	}
	SetThreeViewState(p.ctrl, tv)

	if p.ctrl.Store == nil {
		return
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil {
		return
	}
	var prevCopy *model.CSEUnderlaySpec
	if cur.Geometry.CSEUnderlay != nil {
		cp := *cur.Geometry.CSEUnderlay
		prevCopy = &cp
	}
	nextSpec := model.CSEUnderlaySpec{
		Enabled:      cfg.Enabled,
		ImagePath:    cfg.ImagePath,
		WorldWidthM:  cfg.WorldWidthM,
		WorldHeightM: cfg.WorldHeightM,
		CenterYM:     cfg.CenterYM,
		CenterZM:     cfg.CenterZM,
		Opacity:      cfg.Opacity,
		Scale:        cfg.Scale,
		FlipH:        cfg.FlipH,
		FlipV:        cfg.FlipV,
	}
	cmd := &model.FuncCommand{
		CmdID: "edit-cse-underlay",
		Desc:  "Update CSE Underlay",
		Paths: []string{"geometry.cse_underlay"},
		DoFn: func(m *model.AircraftModel) error {
			cp := nextSpec
			m.Geometry.CSEUnderlay = &cp
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if prevCopy == nil {
				m.Geometry.CSEUnderlay = nil
			} else {
				cp := *prevCopy
				m.Geometry.CSEUnderlay = &cp
			}
			return nil
		},
	}
	_ = p.ctrl.CommitEditInteractive(cmd)
}

// layoutLoopActionStrip renders only non-duplicate station actions (Canopy Arch toggle
// and Calibrated 3-View Underlay toggle) after deleting the contradictory Loop Transform
// Scale X/Y strip (#58, #89).
func (p *LoopEditorPanel) layoutLoopActionStrip(
	gtx layout.Context,
	th *theme.Theme,
	fIdx, sIdx int,
	fus model.FuselageSpec,
) layout.Dimensions {
	if sIdx < 0 || sIdx >= len(fus.Sections) {
		return layout.Dimensions{}
	}
	sec := fus.Sections[sIdx]
	open, startDeg, endDeg := fus.EffectiveOpenArc(sec)
	isCanopyArch := open && math.Abs(startDeg-0.0) < 5.0 && math.Abs(endDeg-180.0) < 5.0
	underlayOn := p.CSEUnderlayEnabled()

	var onTpl func()
	var tplClick *widget.Clickable
	if h := getLPTplHooks(p); h != nil {
		h.mu.Lock()
		onTpl = h.onLoopTpl
		h.mu.Unlock()
		tplClick = &h.loopClick
	}

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := "Canopy Arch"
				if isCanopyArch {
					lbl = "Close Canopy"
				}
				return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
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
					}, components.ButtonOpts{Machined: true})
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				rightPad := unit.Dp(0)
				if onTpl != nil {
					rightPad = unit.Dp(3)
				}
				return layout.Inset{Left: unit.Dp(3), Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return components.Button(gtx, th, &p.btnUnderlay, "3-View Underlay", components.ButtonSecondary, components.ButtonCompact, underlayOn, func() {
						p.SetCSEUnderlayEnabled(!underlayOn)
					}, components.ButtonOpts{Machined: true})
				})
			}),
		}
		if onTpl != nil && tplClick != nil {
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return components.Button(gtx, th, tplClick, "Templates", components.ButtonSecondary, components.ButtonCompact, false, onTpl, components.ButtonOpts{Machined: true})
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
	call := macro.Stop()

	footerW := max(dims.Size.X, gtx.Constraints.Max.X)
	if footerW > 0 && dims.Size.Y > 0 {
		paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(footerW, dims.Size.Y)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(footerW, 1)}.Op())
	}
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: image.Pt(footerW, dims.Size.Y)}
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
		SmoothContour:   s.SmoothContour,
		PanelMaterial:   s.PanelMaterial,
	}
	if len(s.ContourYZ) > 0 {
		out.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	if len(s.VertexMeta) > 0 {
		out.VertexMeta = make([]cse.ContourVertexMeta, len(s.VertexMeta))
		for i, vm := range s.VertexMeta {
			out.VertexMeta[i] = cse.ContourVertexMeta{
				HardCorner:    vm.HardCorner,
				HasInTangent:  vm.HasInTangent,
				HasOutTangent: vm.HasOutTangent,
				TangentIn:     vm.TangentIn,
				TangentOut:    vm.TangentOut,
			}
		}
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
		SmoothContour:   s.SmoothContour,
		PanelMaterial:   s.PanelMaterial,
	}
	if len(s.ContourYZ) > 0 {
		out.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
	}
	if len(s.VertexMeta) > 0 {
		out.VertexMeta = make([]model.ContourVertexMeta, len(s.VertexMeta))
		for i, vm := range s.VertexMeta {
			out.VertexMeta[i] = model.ContourVertexMeta{
				HardCorner:    vm.HardCorner,
				HasInTangent:  vm.HasInTangent,
				HasOutTangent: vm.HasOutTangent,
				TangentIn:     vm.TangentIn,
				TangentOut:    vm.TangentOut,
			}
		}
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
	if len(s.VertexMeta) > 0 {
		cp.VertexMeta = append([]model.ContourVertexMeta(nil), s.VertexMeta...)
	}
	return cp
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
