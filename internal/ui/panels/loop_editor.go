package panels

import (
	"fmt"
	"math"

	"gioui.org/layout"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/cse"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const loopEditorVertexCount = cse.DefaultVertexCount

// LoopEditorPanel implements Aperture's interactive 2D Cross-Section Loop Editor
// backed by Gongjang-core/pkg/ui/cse.Editor.
type LoopEditorPanel struct {
	ctrl    *app.Controller
	editor  *cse.Editor
	lastRev model.RevisionID
	lastFus int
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

// Layout synchronizes the active fuselage stations into the shared CSE widget and renders it.
func (p *LoopEditorPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ctrl != nil && p.ctrl.Store != nil {
		m := p.ctrl.Store.Snapshot()
		if m == nil {
			p.editor.SetSections(nil, 0)
			p.lastRev = ""
			p.lastFus = -1
			return p.editor.Layout(gtx, th)
		}
		fIdx := p.ctrl.ActiveFuselageIndex(m)
		if fIdx < 0 || len(m.Geometry.Fuselages[fIdx].Sections) == 0 {
			p.editor.SetSections(nil, 0)
			p.lastRev = m.Revision
			p.lastFus = -1
		} else if m.Revision != p.lastRev || fIdx != p.lastFus {
			fus := m.Geometry.Fuselages[fIdx]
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
		} else if p.editor.ActiveStation() != p.ctrl.ActiveStation {
			p.editor.SetActiveStation(p.ctrl.ActiveStation)
		}
	}
	return p.editor.Layout(gtx, th)
}

func (p *LoopEditorPanel) previewSection(sIdx int, sec cse.Section) {
	if p.ctrl == nil {
		return
	}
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
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) <= 2 || sIdx < 0 || sIdx >= len(orig.Sections) {
		return
	}
	updated := cloneFuselageSpec(orig)
	updated.Sections = append(updated.Sections[:sIdx], updated.Sections[sIdx+1:]...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("del-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Delete %s station %d", orig.Name, sIdx+1),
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
	if err := p.ctrl.CommitEditInteractive(cmd); err == nil {
		p.ctrl.ActiveStation = clampInt(sIdx, 0, len(updated.Sections)-1)
	}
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

func interpolateFuselageSection(a, b model.FuselageSection, t float64) model.FuselageSection {
	out := cloneFuselageSection(a)
	out.StationX = a.StationX + t*(b.StationX-a.StationX)
	out.CenterZ = a.CenterZ + t*(b.CenterZ-a.CenterZ)
	out.OffsetY = a.OffsetY + t*(b.OffsetY-a.OffsetY)
	out.Width = a.Width + t*(b.Width-a.Width)
	out.Height = a.Height + t*(b.Height-a.Height)
	out.RotateDeg = a.RotateDeg + t*(b.RotateDeg-a.RotateDeg)
	if a.ExpTop > 0 && b.ExpTop > 0 {
		out.ExpTop = a.ExpTop + t*(b.ExpTop-a.ExpTop)
	}
	if a.ExpBot > 0 && b.ExpBot > 0 {
		out.ExpBot = a.ExpBot + t*(b.ExpBot-a.ExpBot)
	}
	if len(a.ContourYZ) >= 3 && len(a.ContourYZ) == len(b.ContourYZ) {
		out.ContourYZ = make([][2]float64, len(a.ContourYZ))
		for i := range a.ContourYZ {
			out.ContourYZ[i][0] = a.ContourYZ[i][0] + t*(b.ContourYZ[i][0]-a.ContourYZ[i][0])
			out.ContourYZ[i][1] = a.ContourYZ[i][1] + t*(b.ContourYZ[i][1]-a.ContourYZ[i][1])
		}
	}
	return out
}

func insertFuselageStationAtBayMidpoint(ctrl *app.Controller, fIdx, bayIdx int) {
	if ctrl == nil {
		return
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) < 2 {
		return
	}
	bayIdx = clampInt(bayIdx, 0, len(orig.Sections)-2)
	a := orig.Sections[bayIdx]
	b := orig.Sections[bayIdx+1]
	if math.Abs(b.StationX-a.StationX) < 0.005 {
		return
	}
	mid := interpolateFuselageSection(a, b, 0.5)
	updated := cloneFuselageSpec(orig)
	updated.Sections = append(updated.Sections[:bayIdx+1], append([]model.FuselageSection{mid}, updated.Sections[bayIdx+1:]...)...)
	newActive := updated.SortSections(bayIdx + 1)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("split-fus-%d-%d", fIdx, bayIdx),
		Desc:  fmt.Sprintf("Split fuselage %s between stations %d-%d", orig.Name, bayIdx+1, bayIdx+2),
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
		ctrl.RebuildScene()
		ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	}
}

func splitFuselageAtStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) < 2 {
		return
	}
	sIdx = clampInt(sIdx, 0, len(orig.Sections)-1)
	if sIdx+1 < len(orig.Sections) {
		insertFuselageStationAtBayMidpoint(ctrl, fIdx, sIdx)
		return
	}
	insertFuselageStationAtBayMidpoint(ctrl, fIdx, sIdx-1)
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

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
