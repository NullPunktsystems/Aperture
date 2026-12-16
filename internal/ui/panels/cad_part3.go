package panels

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"math"
	"strings"
)

func (p *PropertyInspectorPanel) setFuselageLength(fIdx int, newLen float64) {
	cur := p.ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) < 2 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	x0 := updated.Sections[0].StationX
	oldLen := math.Max(updated.Sections[len(updated.Sections)-1].StationX-x0, MinInspectorDimM)
	scale := math.Max(MinInspectorDimM, newLen) / oldLen
	for i := range updated.Sections {
		updated.Sections[i].StationX = x0 + (updated.Sections[i].StationX-x0)*scale
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-fus-len-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s length to %.2fm", orig.Name, newLen),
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

func (p *PropertyInspectorPanel) setFuselageRadius(fIdx int, newR float64) {
	cur := p.ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	maxR := MinInspectorDimM
	for _, s := range updated.Sections {
		if s.Width*0.5 > maxR {
			maxR = s.Width * 0.5
		}
	}
	scale := math.Max(MinInspectorDimM, newR) / maxR
	for i := range updated.Sections {
		updated.Sections[i].Width *= scale
		updated.Sections[i].Height *= scale
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-fus-rad-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s radius to %.2fm", orig.Name, newR),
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

func editFuselageStation(ctrl *app.Controller, fIdx, sIdx int, field string, mut func(*model.FuselageSection)) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || sIdx < 0 || sIdx >= len(cur.Geometry.Fuselages[fIdx].Sections) {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	mut(&updated.Sections[sIdx])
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
	_ = ctrl.CommitEditInteractive(cmd)
}

func addFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	if ctrl == nil {
		return
	}
	ctrl.SplitFuselageAtStation(fIdx, sIdx)
}

func deleteFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	if ctrl == nil {
		return
	}
	ctrl.DeleteFuselageStation(fIdx, sIdx)
}

func cloneWingSpec(w model.WingSpec) model.WingSpec {
	cp := w
	cp.Sections = append([]model.WingSection(nil), w.Sections...)
	return cp
}

func cloneFuselageSpec(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	cp.Sections = make([]model.FuselageSection, len(f.Sections))
	for i, sec := range f.Sections {
		cp.Sections[i] = cloneFuselageSection(sec)
	}
	return cp
}

func computeQuickReqSummary(ctrl *app.Controller) (passed, total int) {
	rep := evaluateLivePLM(ctrl)
	return rep.PassedCount, rep.TotalCount
}

func shortComponentName(name string) string {
	s := strings.TrimSpace(name)
	if idx := strings.Index(s, " ("); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if len(s) > 24 {
		s = strings.TrimSpace(s[:22]) + "…"
	}
	return s
}
