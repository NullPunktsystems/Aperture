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
	oldLen := math.Max(updated.Sections[len(updated.Sections)-1].StationX-x0, 1.0)
	scale := math.Max(2.0, newLen) / oldLen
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
	maxR := 0.2
	for _, s := range updated.Sections {
		if s.Width*0.5 > maxR {
			maxR = s.Width * 0.5
		}
	}
	scale := math.Max(0.2, newR) / maxR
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
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) < 2 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	n := len(updated.Sections)
	if sIdx >= n-1 {
		sIdx = n - 2
	}
	a, b := updated.Sections[sIdx], updated.Sections[sIdx+1]
	mid := model.FuselageSection{
		StationX: 0.5 * (a.StationX + b.StationX),
		CenterZ:  0.5 * (a.CenterZ + b.CenterZ),
		Width:    0.5 * (a.Width + b.Width),
		Height:   0.5 * (a.Height + b.Height),
		Shape:    "superellipse",
		ExpTop:   2.0,
		ExpBot:   2.0,
	}
	updated.Sections = append(updated.Sections[:sIdx+1], append([]model.FuselageSection{mid}, updated.Sections[sIdx+1:]...)...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Add station to %s", orig.Name),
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
		ctrl.ActiveStation = sIdx + 1
	}
}

func deleteFuselageStation(ctrl *app.Controller, fIdx, sIdx int) {
	cur := ctrl.Store.Snapshot()
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || len(cur.Geometry.Fuselages[fIdx].Sections) <= 3 {
		return
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated := cloneFuselageSpec(orig)
	if sIdx <= 0 || sIdx >= len(updated.Sections)-1 {
		return
	}
	updated.Sections = append(updated.Sections[:sIdx], updated.Sections[sIdx+1:]...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("del-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Remove station %d from %s", sIdx+1, orig.Name),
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
		if ctrl.ActiveStation >= len(updated.Sections) {
			ctrl.ActiveStation = len(updated.Sections) - 1
		}
	}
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
