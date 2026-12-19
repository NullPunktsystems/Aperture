package panels

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type propTypeOption struct {
	id    string
	label string
}

var propulsionTypeOptions = [5]propTypeOption{
	{id: "electric", label: "Electric+BEMT"},
	{id: "piston_prop", label: "Piston+BEMT"},
	{id: "turboprop", label: "Turboprop"},
	{id: "turbofan", label: "Turbofan/Jet"},
	{id: "rocket", label: "Rocket"},
}

func activePropTypeIndex(pr app.LivePropState) int {
	switch {
	case pr.IsElectric || pr.PropType == "electric":
		return 0
	case pr.IsPiston || pr.PropType == "piston_prop":
		return 1
	case pr.PropType == "turboprop":
		return 2
	case pr.IsRocket || pr.PropType == "rocket":
		return 4
	default:
		return 3
	}
}

func propulsionTypeSelectorToolbar(gtx layout.Context, th *theme.Theme, ctrl *app.Controller, clicks *[5]widget.Clickable, pr app.LivePropState) layout.Dimensions {
	activeIdx := activePropTypeIndex(pr)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return toolbarLabel(gtx, th, "Type")
		}),
	}
	for i := 0; i < len(propulsionTypeOptions); i++ {
		idx := i
		opt := propulsionTypeOptions[idx]
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &clicks[idx], opt.label, activeIdx == idx, func() {
					ctrl.SetPropulsionType(opt.id)
				})
			})
		}))
	}
	return flatToolbar(gtx, th, 26, children...)
}

func propulsionMetricsForState(pr app.LivePropState, m *model.AircraftModel) [][2]string {
	altOpStr := "SL"
	if pr.AltM >= 50 {
		altOpStr = fmt.Sprintf("%.1f km", pr.AltM/1000.0)
	}
	if pr.IsElectric {
		return [][2]string{
			{"Thrust", fmt.Sprintf("%.1f N (%.3f kN)", pr.NetThrustKN*1000.0, pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.2f kW", pr.ShaftPowerKW)},
			{"Prop Efficiency", fmt.Sprintf("%.1f%%", pr.PropEff*100.0)},
			{"Battery Pack", fmt.Sprintf("%.1f V | %.1f A | SoC %.0f%%", pr.BatteryVoltV, pr.BatteryCurrA, pr.BatterySoC*100.0)},
			{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
		}
	}
	if pr.IsRocket {
		return [][2]string{
			{"Thrust", fmt.Sprintf("%.1f N (%.2f kN)", pr.NetThrustKN*1000.0, pr.NetThrustKN)},
			{"Specific Impulse", fmt.Sprintf("%.1f s", pr.RocketIspS)},
			{"Propellant Flow", fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
			{"Est. Burn Time", fmt.Sprintf("%.1f s", pr.RocketBurnS)},
			{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
		}
	}
	if pr.IsPiston {
		return [][2]string{
			{"Thrust", fmt.Sprintf("%.1f N (%.2f kN)", pr.NetThrustKN*1000.0, pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.1f kW", pr.ShaftPowerKW)},
			{"Prop Efficiency", fmt.Sprintf("%.1f%%", pr.PropEff*100.0)},
			{"Fuel Flow / TSFC", fmt.Sprintf("%.4f kg/s (%.1f g/kNs)", pr.FuelFlowKgS, pr.TSFCgPerKNs)},
			{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
		}
	}
	abTag := "DRY"
	if pr.ABActive {
		abTag = "MAX AB"
	}
	bprStr, oprStr, t4Str := "-", "-", "-"
	if m != nil && len(m.Propulsion) > 0 {
		ps := m.Propulsion[0]
		if ps.BypassRatio > 0 {
			bprStr = fmt.Sprintf("%.2f", ps.BypassRatio)
		}
		if ps.OPR > 0 {
			oprStr = fmt.Sprintf("%.1f : 1", ps.OPR)
		}
		if ps.TITMaxK > 0 {
			t4Str = fmt.Sprintf("%.0f K", ps.TITMaxK)
		}
	}
	for _, st := range pr.Stations {
		if st.StationID == "4" || st.StationID == "04" {
			t4Str = fmt.Sprintf("%.0f K", st.Tt)
			break
		}
	}
	return [][2]string{
		{"Thrust", fmt.Sprintf("%.1f kN (%s)", pr.NetThrustKN, abTag)},
		{"TSFC", fmt.Sprintf("%.1f g/kNs (%.3f kg/s)", pr.TSFCgPerKNs, pr.FuelFlowKgS)},
		{"BPR", bprStr},
		{"OPR", oprStr},
		{"T4 (Turbine Inlet)", t4Str},
		{"Operating Point", fmt.Sprintf("M %.2f | %s | %s", pr.Mach, altOpStr, shortEngineLabel(pr.EngineName))},
	}
}

func propulsionSizingRows(th *theme.Theme, ctrl *app.Controller, pr app.LivePropState, m *model.AircraftModel, sliders map[string]*widget.Float, solidClk *widget.Clickable) []layout.Widget {
	getSlider := func(key string) *widget.Float {
		fl, ok := sliders[key]
		if !ok {
			fl = new(widget.Float)
			sliders[key] = fl
		}
		return fl
	}
	var spec model.PropulsionSpec
	if m != nil && len(m.Propulsion) > 0 {
		spec = m.Propulsion[0]
	}
	var rows []layout.Widget
	switch {
	case pr.IsElectric || pr.PropType == "electric":
		pwr := spec.PowerW
		if pwr <= 0 {
			pwr = 1200.0
		}
		diam := spec.PropDiamM
		if diam <= 0 {
			diam = 0.36
		}
		blades := spec.PropBlades
		if blades < 2 {
			blades = 2
		}
		capAh := spec.BatteryCapacityAh
		if capAh <= 0 {
			capAh = 10.0
		}
		cells := spec.BatteryCellsS
		if cells < 3 {
			cells = 6
		}
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_pwr")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Motor Power", fmt.Sprintf("%.0f W", pwr), fl, pwr, 100.0, 25000.0)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PowerW = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_diam")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Prop Diameter", fmt.Sprintf("%.2f m", diam), fl, diam, 0.15, 2.50)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropDiamM = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_blades")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Prop Blades", fmt.Sprintf("%d", blades), fl, float64(blades), 2.0, 6.0)
				if ev.DragEnd {
					v := int(ev.Value + 0.5)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropBlades = v })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_cap")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Battery Capacity", fmt.Sprintf("%.1f Ah", capAh), fl, capAh, 1.0, 100.0)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.BatteryCapacityAh = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_elec_cells")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Battery Cells", fmt.Sprintf("%dS", cells), fl, float64(cells), 3.0, 24.0)
				if ev.DragEnd {
					v := int(ev.Value + 0.5)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.BatteryCellsS = v })
				}
				return d
			},
		)
	case pr.IsPiston || pr.PropType == "piston_prop":
		pwr := spec.PowerW
		if pwr <= 0 {
			pwr = 119312.0
		}
		diam := spec.PropDiamM
		if diam <= 0 {
			diam = 1.90
		}
		blades := spec.PropBlades
		if blades < 2 {
			blades = 2
		}
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_pist_pwr")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rated Power", fmt.Sprintf("%.1f kW", pwr/1000.0), fl, pwr, 5000.0, 400000.0)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PowerW = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_pist_diam")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Prop Diameter", fmt.Sprintf("%.2f m", diam), fl, diam, 0.40, 3.20)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropDiamM = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_pist_blades")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Prop Blades", fmt.Sprintf("%d", blades), fl, float64(blades), 2.0, 6.0)
				if ev.DragEnd {
					v := int(ev.Value + 0.5)
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropBlades = v })
				}
				return d
			},
		)
	case pr.IsRocket || pr.PropType == "rocket":
		isp := spec.IspS
		if isp <= 0 {
			isp = 245.0
		}
		burn := spec.BurnTimeS
		if burn <= 0 {
			burn = 12.0
		}
		pmass := spec.PropMassKg
		if pmass <= 0 {
			pmass = 12.5
		}
		solid := spec.IsSolid
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_rk_isp")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Specific Impulse", fmt.Sprintf("%.0f s", isp), fl, isp, 150.0, 460.0)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.IspS = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_rk_burn")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Burn Time", fmt.Sprintf("%.1f s", burn), fl, burn, 1.0, 180.0)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.BurnTimeS = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				fl := getSlider("prop_rk_mass")
				d, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Propellant Mass", fmt.Sprintf("%.1f kg", pmass), fl, pmass, 0.2, 500.0)
				if ev.DragEnd {
					ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.PropMassKg = ev.Value })
				}
				return d
			},
			func(gtx layout.Context) layout.Dimensions {
				lbl := "Liquid Bipropellant"
				if solid {
					lbl = "Solid Grain"
				}
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, solidClk, "Grain Mode: "+lbl, solid, func() {
						ctrl.UpdatePrimaryPropulsion(func(ps *model.PropulsionSpec) { ps.IsSolid = !ps.IsSolid })
					})
				})
			},
		)
	}
	return rows
}

func (p *IDEPropertyGridPanel) discreteMassItemRows(th *theme.Theme, m *model.AircraftModel) []func(gtx layout.Context) layout.Dimensions {
	c := p.ctrl
	entries := make([]components.DiscreteMassEntry, len(m.MassItems))
	for i, it := range m.MassItems {
		entries[i] = components.DiscreteMassEntry{
			ID:         it.ID,
			Name:       it.Name,
			DryMassKg:  it.MassKg,
			FuelMassKg: it.FuelMassKg,
			CGCAD:      it.CGCAD,
		}
	}
	return components.BuildDiscreteMassRows(th, entries, components.DiscreteMassHooks{
		OnAdd: func() {
			defaultCG := m.Ref.MRCCAD
			if defaultCG.X == 0 && defaultCG.Y == 0 && defaultCG.Z == 0 {
				defaultCG = math3d.Vec3{X: 0.5, Y: 0, Z: 0}
			}
			c.AddMassItem(fmt.Sprintf("Battery / Payload %d", len(m.MassItems)+1), "payload", 1.0, 0.0, defaultCG)
		},
		OnDelete: func(idx int) {
			c.DeleteMassItem(idx)
		},
		OnPreview: func(idx int, next components.DiscreteMassEntry) {
			if idx < 0 || idx >= len(m.MassItems) {
				return
			}
			if preview, err := m.Clone(); err == nil && idx < len(preview.MassItems) {
				preview.MassItems[idx].MassKg = next.DryMassKg
				preview.MassItems[idx].FuelMassKg = next.FuelMassKg
				preview.MassItems[idx].CGCAD = next.CGCAD
				c.SetPreviewModel(preview)
			}
		},
		OnUpdate: func(idx int, next components.DiscreteMassEntry) {
			c.SetPreviewModel(nil)
			if idx < 0 || idx >= len(m.MassItems) {
				return
			}
			updated := m.MassItems[idx]
			updated.MassKg = next.DryMassKg
			updated.FuelMassKg = next.FuelMassKg
			updated.CGCAD = next.CGCAD
			c.UpdateMassItem(idx, updated)
		},
		Click:  p.click,
		Slider: p.slider,
	})
}

// ThrustPointGizmoTarget describes one Propulsion[i].ThrustPointCAD handle so
// Stage 2 can wire propulsion thrust origins directly into B2's 3D viewport
// gizmo drag system (#92).
type ThrustPointGizmoTarget struct {
	Index       int
	ID          string
	Name        string
	Type        string
	PositionCAD math3d.Vec3
}

// ThrustPointGizmoTargets returns all Propulsion[0..N] thrust application
// points in CAD coordinates for 3D viewport gizmo registration (#92).
func ThrustPointGizmoTargets(m *model.AircraftModel) []ThrustPointGizmoTarget {
	if m == nil || len(m.Propulsion) == 0 {
		return nil
	}
	out := make([]ThrustPointGizmoTarget, len(m.Propulsion))
	for i, ps := range m.Propulsion {
		name := strings.TrimSpace(ps.Name)
		if name == "" {
			name = fmt.Sprintf("Propulsion %d", i+1)
		}
		out[i] = ThrustPointGizmoTarget{
			Index:       i,
			ID:          ps.ID,
			Name:        name,
			Type:        ps.Type,
			PositionCAD: ps.ThrustPointCAD,
		}
	}
	return out
}

// ApplyThrustPointDrag commits a new ThrustPointCAD position for
// m.Propulsion[idx] with Undo/Redo support (#92 Stage-2 gizmo drag callback).
func ApplyThrustPointDrag(ctrl *app.Controller, idx int, pos math3d.Vec3) bool {
	if ctrl == nil || idx < 0 {
		return false
	}
	if math.IsNaN(pos.X) || math.IsInf(pos.X, 0) ||
		math.IsNaN(pos.Y) || math.IsInf(pos.Y, 0) ||
		math.IsNaN(pos.Z) || math.IsInf(pos.Z, 0) {
		return false
	}
	return UpdatePropulsionUnit(ctrl, idx, func(ps *model.PropulsionSpec) {
		ps.ThrustPointCAD = pos
	})
}

func defaultUnitSpecForType(propType string, nextOrdinal int) model.PropulsionSpec {
	t := strings.ToLower(strings.TrimSpace(propType))
	id := fmt.Sprintf("prop_unit_%d", nextOrdinal)
	switch t {
	case "electric":
		return model.PropulsionSpec{
			ID:                id,
			Name:              fmt.Sprintf("Electric Motor %d", nextOrdinal),
			Type:              "electric",
			Count:             1,
			MaxThrustN:        25.0,
			PowerW:            600.0,
			PropDiamM:         0.3556,
			PropBlades:        2,
			BatteryCapacityAh: 5.0,
			BatteryCellsS:     6,
		}
	case "piston_prop":
		return model.PropulsionSpec{
			ID:         id,
			Name:       fmt.Sprintf("Piston Engine %d", nextOrdinal),
			Type:       "piston_prop",
			Count:      1,
			MaxThrustN: 2400.0,
			PowerW:     119312.0,
			PropDiamM:  1.90,
			PropBlades: 2,
		}
	case "turboprop":
		return model.PropulsionSpec{
			ID:         id,
			Name:       fmt.Sprintf("Turboprop %d", nextOrdinal),
			Type:       "turboprop",
			Count:      1,
			MaxThrustN: 9000.0,
			PowerW:     650000.0,
			OPR:        14.0,
			TITMaxK:    1350.0,
			PropDiamM:  2.60,
			PropBlades: 4,
		}
	case "rocket":
		return model.PropulsionSpec{
			ID:         id,
			Name:       fmt.Sprintf("Rocket Stage %d", nextOrdinal),
			Type:       "rocket",
			Count:      1,
			MaxThrustN: 3000.0,
			IspS:       245.0,
			BurnTimeS:  10.0,
			PropMassKg: 12.5,
			IsSolid:    true,
		}
	default:
		return model.PropulsionSpec{
			ID:          id,
			Name:        fmt.Sprintf("Turbofan %d", nextOrdinal),
			Type:        "turbofan",
			Count:       1,
			MaxThrustN:  85000.0,
			BypassRatio: 5.0,
			OPR:         32.0,
			TITMaxK:     1600.0,
		}
	}
}

// AddPropulsionUnit appends a new propulsion unit or rocket stage to
// m.Propulsion with full Undo/Redo support (#92).
func AddPropulsionUnit(ctrl *app.Controller, propType string) bool {
	if ctrl == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil {
		return false
	}
	prev := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	spec := defaultUnitSpecForType(propType, len(cur.Propulsion)+1)
	if len(cur.Propulsion) > 0 {
		last := cur.Propulsion[len(cur.Propulsion)-1]
		if spec.Type == "rocket" {
			spec.ThrustPointCAD = math3d.Vec3{X: last.ThrustPointCAD.X + 0.5, Y: 0, Z: 0}
		} else {
			yOff := last.ThrustPointCAD.Y
			if math.Abs(yOff) < 0.05 {
				yOff = 1.5
			} else {
				yOff = -yOff
			}
			spec.ThrustPointCAD = math3d.Vec3{X: last.ThrustPointCAD.X, Y: yOff, Z: last.ThrustPointCAD.Z}
		}
	}
	cmd := &model.FuncCommand{
		CmdID: "add-propulsion-unit",
		Desc:  fmt.Sprintf("Add Propulsion Unit: %s", spec.Name),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append(append([]model.PropulsionSpec(nil), prev...), spec)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append([]model.PropulsionSpec(nil), prev...)
			return nil
		},
	}
	return ctrl.CommitEditInteractive(cmd) == nil
}

// DeletePropulsionUnit removes m.Propulsion[idx] with Undo/Redo support (#92).
func DeletePropulsionUnit(ctrl *app.Controller, idx int) bool {
	if ctrl == nil || idx < 0 {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || idx >= len(cur.Propulsion) {
		return false
	}
	prev := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	removedName := prev[idx].Name
	cmd := &model.FuncCommand{
		CmdID: "delete-propulsion-unit",
		Desc:  fmt.Sprintf("Delete Propulsion Unit: %s", removedName),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			next := make([]model.PropulsionSpec, 0, len(prev)-1)
			next = append(next, prev[:idx]...)
			next = append(next, prev[idx+1:]...)
			m.Propulsion = next
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append([]model.PropulsionSpec(nil), prev...)
			return nil
		},
	}
	return ctrl.CommitEditInteractive(cmd) == nil
}

// ReorderPropulsionUnit moves m.Propulsion[fromIdx] to toIdx with Undo/Redo (#92).
func ReorderPropulsionUnit(ctrl *app.Controller, fromIdx, toIdx int) bool {
	if ctrl == nil || fromIdx == toIdx {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || fromIdx < 0 || fromIdx >= len(cur.Propulsion) || toIdx < 0 || toIdx >= len(cur.Propulsion) {
		return false
	}
	prev := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	cmd := &model.FuncCommand{
		CmdID: "reorder-propulsion-unit",
		Desc:  fmt.Sprintf("Reorder Propulsion %d -> %d", fromIdx+1, toIdx+1),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			next := append([]model.PropulsionSpec(nil), prev...)
			item := next[fromIdx]
			next = append(next[:fromIdx], next[fromIdx+1:]...)
			reordered := make([]model.PropulsionSpec, 0, len(prev))
			reordered = append(reordered, next[:toIdx]...)
			reordered = append(reordered, item)
			reordered = append(reordered, next[toIdx:]...)
			m.Propulsion = reordered
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append([]model.PropulsionSpec(nil), prev...)
			return nil
		},
	}
	return ctrl.CommitEditInteractive(cmd) == nil
}

// UpdatePropulsionUnit mutates m.Propulsion[idx] with Undo/Redo support (#92).
func UpdatePropulsionUnit(ctrl *app.Controller, idx int, mut func(*model.PropulsionSpec)) bool {
	if ctrl == nil || mut == nil || idx < 0 {
		return false
	}
	if idx == 0 {
		return ctrl.UpdatePrimaryPropulsion(mut)
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || idx >= len(cur.Propulsion) {
		return false
	}
	prev := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	nextSpec := cur.Propulsion[idx]
	mut(&nextSpec)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("update-propulsion-%d", idx),
		Desc:  fmt.Sprintf("Update Propulsion %s", nextSpec.Name),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			next := append([]model.PropulsionSpec(nil), prev...)
			if idx < len(next) {
				next[idx] = nextSpec
			}
			m.Propulsion = next
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append([]model.PropulsionSpec(nil), prev...)
			return nil
		},
	}
	return ctrl.CommitEditInteractive(cmd) == nil
}

// PropulsionListState holds retained UI widget state for the multi-engine /
// multi-stage Propulsion[0..N] list and ThrustPointCAD editor (#92).
type PropulsionListState struct {
	inited    bool
	open      bool
	Selected  int
	catClk    widget.Clickable
	addClk    widget.Clickable
	upClk     widget.Clickable
	downClk   widget.Clickable
	delClk    widget.Clickable
	rowClicks []widget.Clickable
	cntMinus  widget.Clickable
	cntPlus   widget.Clickable
	posMinus  [3]widget.Clickable
	posPlus   [3]widget.Clickable
	polarImp  PropPolarImportState
}

// LayoutRows returns the collapsible Propulsion[0..N] list + ThrustPointCAD
// editor rows using Gongjang-core SelectableListRow and PropRowStepperEditable.
func (s *PropulsionListState) LayoutRows(th *theme.Theme, ctrl *app.Controller, pr app.LivePropState, m *model.AircraftModel) []layout.Widget {
	if !s.inited {
		s.open = true
		s.inited = true
	}
	var units []model.PropulsionSpec
	if m != nil {
		units = m.Propulsion
	}
	if s.Selected >= len(units) {
		s.Selected = len(units) - 1
	}
	if s.Selected < 0 {
		s.Selected = 0
	}
	for len(s.rowClicks) < len(units) {
		s.rowClicks = append(s.rowClicks, widget.Clickable{})
	}

	headerTitle := fmt.Sprintf("Multi-Engine / Stages (%d)", len(units))
	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, &s.catClk, headerTitle, s.open, func() {
				s.open = !s.open
			})
		},
	}
	if !s.open {
		return rows
	}

	addType := pr.PropType
	if addType == "" {
		addType = "electric"
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return flatToolbar(gtx, th, 26,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &s.addClk, "+ Add Unit", false, func() {
						if AddPropulsionUnit(ctrl, addType) {
							s.Selected = len(units)
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &s.upClk, "Up", false, func() {
						if s.Selected > 0 && ReorderPropulsionUnit(ctrl, s.Selected, s.Selected-1) {
							s.Selected--
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &s.downClk, "Down", false, func() {
						if s.Selected+1 < len(units) && ReorderPropulsionUnit(ctrl, s.Selected, s.Selected+1) {
							s.Selected++
						}
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &s.delClk, "Delete", false, func() {
					if len(units) > 0 && DeletePropulsionUnit(ctrl, s.Selected) {
						if s.Selected > 0 {
							s.Selected--
						}
					}
				})
			}),
		)
	})

	for i, ps := range units {
		idx := i
		unitSpec := ps
		selected := idx == s.Selected
		label := strings.TrimSpace(unitSpec.Name)
		if label == "" {
			label = fmt.Sprintf("Unit %d (%s)", idx+1, unitSpec.Type)
		}
		cnt := unitSpec.Count
		if cnt <= 0 {
			cnt = 1
		}
		detail := fmt.Sprintf("%dx %s | (%.2f, %.2f, %.2f)m", cnt, unitSpec.Type,
			unitSpec.ThrustPointCAD.X, unitSpec.ThrustPointCAD.Y, unitSpec.ThrustPointCAD.Z)
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			if s.rowClicks[idx].Clicked(gtx) {
				s.Selected = idx
			}
			return components.SelectableTextRow(gtx, th, &s.rowClicks[idx],
				fmt.Sprintf("[%d] %s", idx+1, label), detail, selected)
		})
	}

	if len(units) > 0 && s.Selected >= 0 && s.Selected < len(units) {
		sel := units[s.Selected]
		selIdx := s.Selected
		cnt := sel.Count
		if cnt <= 0 {
			cnt = 1
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepperEditable(
				gtx, th, "Unit Count", fmt.Sprintf("%d", cnt), false,
				&s.cntMinus, &s.cntPlus, float64(cnt), 1, 16, 1, "",
				func() {
					if cnt > 1 {
						UpdatePropulsionUnit(ctrl, selIdx, func(ps *model.PropulsionSpec) { ps.Count = cnt - 1 })
					}
				},
				func() {
					if cnt < 16 {
						UpdatePropulsionUnit(ctrl, selIdx, func(ps *model.PropulsionSpec) { ps.Count = cnt + 1 })
					}
				},
				func(v float64) {
					n := int(clampF(math.Round(v), 1, 16))
					UpdatePropulsionUnit(ctrl, selIdx, func(ps *model.PropulsionSpec) { ps.Count = n })
				},
			)
		})

		axes := [3]struct {
			label string
			val   float64
			set   func(pos math3d.Vec3, v float64) math3d.Vec3
		}{
			{"ThrustPoint X", sel.ThrustPointCAD.X, func(p math3d.Vec3, v float64) math3d.Vec3 { p.X = v; return p }},
			{"ThrustPoint Y", sel.ThrustPointCAD.Y, func(p math3d.Vec3, v float64) math3d.Vec3 { p.Y = v; return p }},
			{"ThrustPoint Z", sel.ThrustPointCAD.Z, func(p math3d.Vec3, v float64) math3d.Vec3 { p.Z = v; return p }},
		}
		for aIdx, ax := range axes {
			axisIdx := aIdx
			axis := ax
			even := axisIdx%2 == 0
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowStepperEditable(
					gtx, th, axis.label, fmt.Sprintf("%.2f m", axis.val), even,
					&s.posMinus[axisIdx], &s.posPlus[axisIdx], axis.val, -60.0, 60.0, 0.0, "m",
					func() {
						ApplyThrustPointDrag(ctrl, selIdx, axis.set(sel.ThrustPointCAD, axis.val-0.10))
					},
					func() {
						ApplyThrustPointDrag(ctrl, selIdx, axis.set(sel.ThrustPointCAD, axis.val+0.10))
					},
					func(v float64) {
						ApplyThrustPointDrag(ctrl, selIdx, axis.set(sel.ThrustPointCAD, clampF(v, -60.0, 60.0)))
					},
				)
			})
		}
		rows = append(rows, s.polarImp.LayoutRows(th, ctrl, selIdx, sel)...)
	}
	return rows
}
