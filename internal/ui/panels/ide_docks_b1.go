package panels

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/schema"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// MinInspectorDimM is the 5 mm (0.005 m) sub-meter dimension floor for micro-UAV
// and sub-meter airframe/hardware editing across all Inspector controls.
const MinInspectorDimM = 0.005

// WingRoleOptions lists the canonical aerodynamic lifting-surface roles.
var WingRoleOptions = []string{
	"main_wing",
	"hstab",
	"vstab",
	"canard",
	"vtail",
	"lerx",
	"winglet",
}

// FuselageCapOptions lists the canonical parametric fuselage end-cap laws.
var FuselageCapOptions = []string{
	model.FuselageCapOpen,
	model.FuselageCapFlat,
	model.FuselageCapPoint,
	model.FuselageCapRound,
	model.FuselageCapOgive,
}

func (p *IDEPropertyGridPanel) enumState(key string) *components.PropEnumState {
	if p.enums == nil {
		p.enums = make(map[string]*components.PropEnumState)
	}
	st, ok := p.enums[key]
	if !ok {
		st = &components.PropEnumState{}
		p.enums[key] = st
	}
	return st
}

// ResolveInspectorTarget determines which entity the Property Grid should inspect.
// When nothing is selected (selectedComp == 0 and no hardware selected), it returns
// kind == "aircraft" instead of silently hijacking Wings[0].
func ResolveInspectorTarget(
	m *model.AircraftModel,
	selectedComp uint32,
	selectedHardwareID string,
	hw *hardware.HardwareLayout,
) (kind string, fIdx, wIdx int) {
	if selectedHardwareID != "" && hw != nil && hw.Find(selectedHardwareID) != nil {
		return "hardware", -1, -1
	}
	if m == nil {
		return "aircraft", -1, -1
	}
	sel := int(selectedComp)
	nFus := len(m.Geometry.Fuselages)
	if sel >= 1 && sel <= nFus {
		return "fuselage", sel - 1, -1
	}
	if sel > nFus && sel-nFus-1 < len(m.Geometry.Wings) {
		return "wing", -1, sel - nFus - 1
	}
	return "aircraft", -1, -1
}

// SetWingRole updates WingSpec.Role with single Undo/Redo and refreshes reference geometry.
func SetWingRole(ctrl *app.Controller, wIdx int, role string) bool {
	if ctrl == nil || ctrl.Store == nil {
		return false
	}
	role = strings.TrimSpace(strings.ToLower(role))
	if role == "" {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	origRole := cur.Geometry.Wings[wIdx].Role
	if origRole == role {
		return false
	}
	wingName := cur.Geometry.Wings[wIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-role-%d", wIdx),
		Desc:  fmt.Sprintf("Set %s role to %s", wingName, role),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].Role = role
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].Role = origRole
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	return true
}

// FilterSchemaCategories removes duplicate conflicting Planform Geometry rows when
// dedicated custom sections already own those dimensions (e.g. Fuselage Scale & Dimensions).
func FilterSchemaCategories(kind string, cats []schema.PropCategoryDef) []schema.PropCategoryDef {
	if kind != "fuselage" {
		return cats
	}
	out := make([]schema.PropCategoryDef, 0, len(cats))
	for _, cat := range cats {
		filtered := make([]schema.PropRowDef, 0, len(cat.Rows))
		for _, r := range cat.Rows {
			if r.Key == "fus.length" || r.Key == "fus.max_radius" {
				continue
			}
			filtered = append(filtered, r)
		}
		if len(filtered) == 0 {
			continue
		}
		cp := cat
		cp.Rows = filtered
		out = append(out, cp)
	}
	return out
}

// EffectivePropBounds returns the active [min, max] bounds for a schema property row,
// unlocking the 5 mm (0.005 m) sub-meter floor for linear dimension keys.
func EffectivePropBounds(def schema.PropRowDef) (minV, maxV float64) {
	minV, maxV = def.Min, def.Max
	switch def.Key {
	case "wing.span", "wing.root_chord", "wing.tip_chord", "fus.length", "fus.max_radius":
		if minV > MinInspectorDimM || minV <= 0 {
			minV = MinInspectorDimM
		}
	case "wing.origin_x":
		if minV > -15.0 {
			minV = -15.0
		}
	case "wing.origin_y":
		if minV > -5.0 {
			minV = -5.0
		}
	}
	return minV, maxV
}

// ApplyWingSweepDelta shifts every wing section's SweepRad by the delta between
// targetDeg and the root section's current sweep, preserving multi-section crank variation.
func ApplyWingSweepDelta(ws *model.WingSpec, targetDeg float64) {
	if ws == nil || len(ws.Sections) == 0 || math.IsNaN(targetDeg) || math.IsInf(targetDeg, 0) {
		return
	}
	targetRad := clampF64(targetDeg, -75.0, 75.0) * math.Pi / 180.0
	delta := targetRad - ws.Sections[0].SweepRad
	const maxRad = 75.0 * math.Pi / 180.0
	for i := range ws.Sections {
		ws.Sections[i].SweepRad = clampF64(ws.Sections[i].SweepRad+delta, -maxRad, maxRad)
	}
}

// ApplyWingDihedralDelta shifts every wing section's Dihedral by the delta between
// targetDeg and the tip section's current dihedral, preserving gull/multi-section variation.
func ApplyWingDihedralDelta(ws *model.WingSpec, targetDeg float64) {
	if ws == nil || len(ws.Sections) == 0 || math.IsNaN(targetDeg) || math.IsInf(targetDeg, 0) {
		return
	}
	targetRad := clampF64(targetDeg, -90.0, 90.0) * math.Pi / 180.0
	refIdx := len(ws.Sections) - 1
	delta := targetRad - ws.Sections[refIdx].Dihedral
	const maxRad = 90.0 * math.Pi / 180.0
	for i := range ws.Sections {
		ws.Sections[i].Dihedral = clampF64(ws.Sections[i].Dihedral+delta, -maxRad, maxRad)
	}
}

func applyFuselageAxisDimensionSpec(orig model.FuselageSpec, axis int, targetM float64) (model.FuselageSpec, bool) {
	if axis < 0 || axis > 2 || len(orig.Sections) == 0 || math.IsNaN(targetM) || math.IsInf(targetM, 0) {
		return orig, false
	}
	next := cloneFuselageSpec(orig)
	targetM = math.Max(MinInspectorDimM, targetM)
	switch axis {
	case 0:
		if len(orig.Sections) < 2 {
			return orig, false
		}
		minX, maxX := orig.Sections[0].StationX, orig.Sections[len(orig.Sections)-1].StationX
		cx := 0.5 * (minX + maxX)
		origLen := math.Max(maxX-minX, MinInspectorDimM)
		if math.Abs(targetM-origLen) < 1e-6 {
			return orig, false
		}
		factor := targetM / origLen
		for i := range next.Sections {
			next.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
		}
	case 1:
		maxW := MinInspectorDimM
		for _, s := range orig.Sections {
			if s.Width > maxW {
				maxW = s.Width
			}
		}
		if math.Abs(targetM-maxW) < 1e-6 {
			return orig, false
		}
		factor := targetM / maxW
		for i := range next.Sections {
			minDim := MinInspectorDimM
			if i == 0 || i == len(next.Sections)-1 {
				minDim = app.MinFuselageEndTipDimM
			}
			next.Sections[i].Width = math.Max(minDim, orig.Sections[i].Width*factor)
			for k := range next.Sections[i].ContourYZ {
				next.Sections[i].ContourYZ[k][0] *= factor
			}
		}
	case 2:
		maxH := MinInspectorDimM
		for _, s := range orig.Sections {
			if s.Height > maxH {
				maxH = s.Height
			}
		}
		if math.Abs(targetM-maxH) < 1e-6 {
			return orig, false
		}
		factor := targetM / maxH
		for i := range next.Sections {
			minDim := MinInspectorDimM
			if i == 0 || i == len(next.Sections)-1 {
				minDim = app.MinFuselageEndTipDimM
			}
			next.Sections[i].Height = math.Max(minDim, orig.Sections[i].Height*factor)
			for k := range next.Sections[i].ContourYZ {
				next.Sections[i].ContourYZ[k][1] *= factor
			}
		}
	}
	return next, true
}

// SetFuselageAxisDimensionSubMeter scales fuselage fIdx along axis (0=X, 1=Y, 2=Z)
// down to MinInspectorDimM (5 mm = 0.005 m) with single-Undo support.
func SetFuselageAxisDimensionSubMeter(ctrl *app.Controller, fIdx, axis int, targetM float64) bool {
	if ctrl == nil || ctrl.Store == nil {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	next, ok := applyFuselageAxisDimensionSpec(orig, axis, targetM)
	if !ok {
		return false
	}
	axisLabel := [3]string{"length", "width", "height"}[axis]
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("fus-dim-%d-%s", fIdx, axisLabel),
		Desc:  fmt.Sprintf("Set %s %s to %.3fm", orig.Name, axisLabel, math.Max(MinInspectorDimM, targetM)),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	return true
}

// flyoutSliderRowPreview renders a coalesced slider that pushes transient model/hardware
// previews while dragging (without mutating Store) and commits once on DragEnd.
func (p *IDEPropertyGridPanel) flyoutSliderRowPreview(
	th *theme.Theme,
	key, label, valText string,
	cur, lo, hi float64,
	onPreview func(float64),
	onCommit func(float64),
) func(gtx layout.Context) layout.Dimensions {
	return func(gtx layout.Context) layout.Dimensions {
		fl := p.slider(key)
		d, ev := components.FlyoutSliderRowCoalesced(gtx, th, label, valText, fl, cur, lo, hi)
		if ev.DragEnd {
			if onPreview != nil {
				p.ctrl.SetPreviewModel(nil)
				p.ctrl.SetPreviewHardware(nil)
			}
			if onCommit != nil {
				onCommit(ev.Value)
			}
		} else if ev.Changed && ev.Dragging && onPreview != nil {
			onPreview(ev.Value)
		}
		return d
	}
}

func (p *IDEPropertyGridPanel) previewModelEdit(mut func(*model.AircraftModel)) {
	if p.ctrl == nil || p.ctrl.Store == nil || mut == nil {
		return
	}
	base := p.ctrl.Store.Snapshot()
	if base == nil {
		return
	}
	clone, err := base.Clone()
	if err != nil || clone == nil {
		return
	}
	mut(clone)
	p.ctrl.SetPreviewModel(clone)
}

func (p *IDEPropertyGridPanel) previewHardwareEdit(itemID string, mut func(*hardware.HardwareItem)) {
	if p.ctrl == nil || itemID == "" || mut == nil {
		return
	}
	hw := p.ctrl.ActiveHardwareSnapshot()
	if hw == nil {
		return
	}
	if h := hw.Find(itemID); h != nil {
		mut(h)
		p.ctrl.SetPreviewHardware(hw)
	}
}

func (p *IDEPropertyGridPanel) fuselageCapRows(th *theme.Theme, m *model.AircraftModel, fIdx int) []func(gtx layout.Context) layout.Dimensions {
	if m == nil || fIdx < 0 || fIdx >= len(m.Geometry.Fuselages) {
		return nil
	}
	c := p.ctrl
	f := m.Geometry.Fuselages[fIdx]
	fTag := fmt.Sprintf("fus_%d_%s", fIdx, f.ID)
	frontCap := f.EffectiveFrontCapType()
	rearCap := f.EffectiveRearCapType()
	frontLen := f.FrontCapLenM
	if frontLen <= 0 && len(f.Sections) > 0 {
		frontLen = app.DefaultFuselageCapLength(f.Sections[0])
	}
	rearLen := f.RearCapLenM
	if rearLen <= 0 && len(f.Sections) > 0 {
		rearLen = app.DefaultFuselageCapLength(f.Sections[len(f.Sections)-1])
	}
	fLen := 1.0
	if len(f.Sections) >= 2 {
		fLen = math.Max(0.5, f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX)
	}
	capMax := math.Max(5.0, fLen)

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropEnum(gtx, th, p.enumState("fus_fcap_"+fTag), "Nose Cap Law", frontCap, FuselageCapOptions, false, func(sel string) {
				c.SetFuselageCapType(fIdx, false, sel)
			})
		},
	}
	if model.FuselageCapHasLength(frontCap) {
		rows = append(rows, p.flyoutSliderRowPreview(th, "fus_nose_cap_len_"+fTag, "Nose Cap Length", th.FormatLength(frontLen), frontLen, 0.02, capMax,
			func(v float64) {
				p.previewModelEdit(func(pm *model.AircraftModel) {
					if fIdx < len(pm.Geometry.Fuselages) {
						if updated, ok := app.SetFuselageEndCapSpec(pm.Geometry.Fuselages[fIdx], false, frontCap, v); ok {
							pm.Geometry.Fuselages[fIdx] = updated
						}
					}
				})
			},
			func(v float64) { c.SetFuselageCapLength(fIdx, false, v) },
		))
	}
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropEnum(gtx, th, p.enumState("fus_rcap_"+fTag), "Tail Cap Law", rearCap, FuselageCapOptions, true, func(sel string) {
			c.SetFuselageCapType(fIdx, true, sel)
		})
	})
	if model.FuselageCapHasLength(rearCap) {
		rows = append(rows, p.flyoutSliderRowPreview(th, "fus_tail_cap_len_"+fTag, "Tail Cap Length", th.FormatLength(rearLen), rearLen, 0.02, capMax,
			func(v float64) {
				p.previewModelEdit(func(pm *model.AircraftModel) {
					if fIdx < len(pm.Geometry.Fuselages) {
						if updated, ok := app.SetFuselageEndCapSpec(pm.Geometry.Fuselages[fIdx], true, rearCap, v); ok {
							pm.Geometry.Fuselages[fIdx] = updated
						}
					}
				})
			},
			func(v float64) { c.SetFuselageCapLength(fIdx, true, v) },
		))
	}
	return rows
}

func (p *IDEPropertyGridPanel) aircraftOverviewSummaryRows(th *theme.Theme, m *model.AircraftModel) []func(gtx layout.Context) layout.Dimensions {
	if m == nil {
		return nil
	}
	hwCount := 0
	if hw := p.ctrl.ActiveHardwareSnapshot(); hw != nil {
		hwCount = len(hw.Items)
	}
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Bodies / Fuselages", fmt.Sprintf("%d", len(m.Geometry.Fuselages)), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Lifting Surfaces", fmt.Sprintf("%d", len(m.Geometry.Wings)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Nacelles / Props", fmt.Sprintf("%d", len(m.Geometry.Nacelles)), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Control Surfaces", fmt.Sprintf("%d", len(m.Geometry.Controls)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Hardware Items", fmt.Sprintf("%d", hwCount), false)
		},
	}
}

// GetControlMixerWeight returns the signed mixer gain in [-1, 1] linking ch to surfaceID.
func GetControlMixerWeight(ctrl *app.Controller, surfaceID string, ch kinematics.InputChannel) float64 {
	if ctrl == nil || surfaceID == "" {
		return 0
	}
	mx := ctrl.EnsureControlMixer()
	if mx == nil {
		return 0
	}
	for _, lk := range mx.Links {
		if lk.TargetSurfaceID == surfaceID && lk.Channel == ch {
			g := lk.Gain
			if lk.Invert {
				g = -g
			}
			return clampF64(g, -1.0, 1.0)
		}
	}
	return 0
}

// SetControlMixerWeight sets or removes the ControlMixer link between ch and surfaceID.
func SetControlMixerWeight(ctrl *app.Controller, surfaceID string, ch kinematics.InputChannel, signedGain float64) {
	if ctrl == nil || surfaceID == "" || math.IsNaN(signedGain) || math.IsInf(signedGain, 0) {
		return
	}
	mx := ctrl.EnsureControlMixer()
	if mx == nil {
		return
	}
	signedGain = clampF64(signedGain, -1.0, 1.0)
	found := -1
	for i, lk := range mx.Links {
		if lk.TargetSurfaceID == surfaceID && lk.Channel == ch {
			found = i
			break
		}
	}
	if math.Abs(signedGain) < 0.01 {
		if found >= 0 {
			mx.Links = append(mx.Links[:found], mx.Links[found+1:]...)
		}
	} else {
		link := kinematics.SurfaceLink{
			TargetSurfaceID: surfaceID,
			Channel:         ch,
			Gain:            math.Abs(signedGain),
			Invert:          signedGain < 0,
		}
		if found >= 0 {
			mx.Links[found] = link
		} else {
			mx.Links = append(mx.Links, link)
		}
	}
	ctrl.SyncMixerToRig(nil, 0, false)
	ctrl.RebuildScene()
	ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
}

func (p *IDEPropertyGridPanel) controlSurfaceMixerRows(th *theme.Theme, cs model.ControlSurfaceSpec, csTag string) []func(gtx layout.Context) layout.Dimensions {
	axes := []struct {
		ch    kinematics.InputChannel
		label string
		key   string
	}{
		{kinematics.ChannelPitch, "Mix Pitch", "mix_pitch"},
		{kinematics.ChannelRoll, "Mix Roll", "mix_roll"},
		{kinematics.ChannelYaw, "Mix Yaw", "mix_yaw"},
		{kinematics.ChannelFlaps, "Mix Flap", "mix_flap"},
	}
	rows := make([]func(gtx layout.Context) layout.Dimensions, 0, len(axes))
	for _, ax := range axes {
		a := ax
		cur := GetControlMixerWeight(p.ctrl, cs.ID, a.ch)
		rows = append(rows, p.flyoutSliderRow(th, csTag+"_"+a.key, a.label, fmt.Sprintf("%+.2f", cur), cur, -1.0, 1.0, func(v float64) {
			SetControlMixerWeight(p.ctrl, cs.ID, a.ch, v)
		}))
	}
	return rows
}

// BuildPropulsionPhysicsKPIs returns the propulsion section header and mode-appropriate
// KPI rows for Electric, Rocket, Piston, Unpowered, or Turbine/Turboprop propulsion.
func BuildPropulsionPhysicsKPIs(pr app.LivePropState) (header string, rows [][2]string) {
	formatThrust := func(kN float64) string {
		if math.Abs(kN) < 1.0 && math.Abs(kN) > 0 {
			return fmt.Sprintf("%.1f N", kN*1000.0)
		}
		return fmt.Sprintf("%.2f kN", kN)
	}
	if pr.IsElectric {
		return "Propulsion (Electric + BEMT)", [][2]string{
			{"Net Thrust", formatThrust(pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.2f kW", pr.ShaftPowerKW)},
			{"Prop Efficiency", fmt.Sprintf("%.1f%%", pr.PropEff*100.0)},
			{"Battery Bus", fmt.Sprintf("%.1f V · %.1f A", pr.BatteryVoltV, pr.BatteryCurrA)},
			{"Battery SoC", fmt.Sprintf("%.0f%%", pr.BatterySoC*100.0)},
		}
	}
	if pr.IsRocket {
		return "Propulsion (Rocket)", [][2]string{
			{"Net Thrust", formatThrust(pr.NetThrustKN)},
			{"Specific Impulse", fmt.Sprintf("%.0f s", pr.RocketIspS)},
			{"Burn Time", fmt.Sprintf("%.1f s", pr.RocketBurnS)},
			{"Propellant Flow", fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
		}
	}
	if pr.IsPiston {
		return "Propulsion (Piston + BEMT)", [][2]string{
			{"Net Thrust", formatThrust(pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.1f kW", pr.ShaftPowerKW)},
			{"Prop Efficiency", fmt.Sprintf("%.1f%%", pr.PropEff*100.0)},
			{"Fuel Flow", fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
		}
	}
	if strings.EqualFold(strings.TrimSpace(pr.ArchLabel), "none") || strings.EqualFold(strings.TrimSpace(pr.EngineName), "Unpowered") {
		return "Propulsion (Unpowered)", [][2]string{
			{"Status", "Glider / Unpowered"},
			{"Net Thrust", "0.00 kN"},
		}
	}
	if strings.Contains(strings.ToLower(pr.PropType), "turboprop") || strings.Contains(strings.ToLower(pr.ArchLabel), "turboprop") {
		return "Propulsion (Turboprop)", [][2]string{
			{"Net Thrust", formatThrust(pr.NetThrustKN)},
			{"Shaft Power", fmt.Sprintf("%.1f kW", pr.ShaftPowerKW)},
			{"TSFC", fmt.Sprintf("%.1f g/kN·s", pr.TSFCgPerKNs)},
			{"Fuel Flow", fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
		}
	}
	return "Propulsion (Turbine / Brayton)", [][2]string{
		{"Net Thrust", formatThrust(pr.NetThrustKN)},
		{"TSFC", fmt.Sprintf("%.1f g/kN·s", pr.TSFCgPerKNs)},
		{"Fuel Flow", fmt.Sprintf("%.3f kg/s", pr.FuelFlowKgS)},
		{"Afterburner", fmt.Sprintf("%v", pr.ABActive)},
	}
}

func formatMaterialSpecString(mat materials.Material) string {
	if strings.TrimSpace(mat.Standard) != "" {
		return fmt.Sprintf("%s (%s)", mat.Standard, mat.Name)
	}
	if strings.TrimSpace(mat.Name) != "" {
		return mat.Name
	}
	return mat.ID
}

// ApplyMaterialToAirframe assigns mat as the aircraft's primary structural MaterialSpec
// with single Undo/Redo support and refreshes live structural physics.
func ApplyMaterialToAirframe(ctrl *app.Controller, mat materials.Material) bool {
	if ctrl == nil || ctrl.Store == nil || strings.TrimSpace(mat.ID) == "" {
		return false
	}
	cur := ctrl.Store.Snapshot()
	if cur == nil {
		return false
	}
	origSpec := cur.Structure.MaterialSpec
	nextSpec := formatMaterialSpecString(mat)
	cmd := &model.FuncCommand{
		CmdID: "apply-airframe-mat-" + mat.ID,
		Desc:  "Set airframe material to " + mat.Name,
		Paths: []string{"structure.material_spec"},
		DoFn: func(m *model.AircraftModel) error {
			m.Structure.MaterialSpec = nextSpec
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Structure.MaterialSpec = origSpec
			return nil
		},
	}
	if err := ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	ctrl.RebuildScene()
	ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	return true
}

// ApplyMaterialToSelectedPart applies mat to the currently selected airframe part's
// livery material role (fuselage / wing role) or falls back to the airframe structure
// when nothing specific is selected. Returns the human-readable target label and ok.
func ApplyMaterialToSelectedPart(ctrl *app.Controller, mat materials.Material) (string, bool) {
	if ctrl == nil || ctrl.Store == nil || strings.TrimSpace(mat.ID) == "" {
		return "", false
	}
	m := ctrl.Store.Snapshot()
	if m == nil {
		return "", false
	}
	kind, fIdx, wIdx := ResolveInspectorTarget(m, ctrl.SelectedComp, ctrl.SelectedHardwareID, ctrl.LiveHardware)
	var role, label string
	switch kind {
	case "fuselage":
		role = "fuselage"
		label = shortComponentName(m.Geometry.Fuselages[fIdx].Name)
		if label == "" {
			label = "Fuselage"
		}
	case "wing":
		w := m.Geometry.Wings[wIdx]
		role = strings.TrimSpace(w.Role)
		if role == "" {
			role = "main_wing"
		}
		label = shortComponentName(w.Name)
		if label == "" {
			label = role
		}
	default:
		if ApplyMaterialToAirframe(ctrl, mat) {
			return "Airframe", true
		}
		return "", false
	}

	if ctrl.ActiveLivery == nil {
		liv := livery.DefaultForAircraft(m)
		ctrl.ActiveLivery = &liv
	}
	if ctrl.ActiveLivery.ComponentMaterials == nil {
		ctrl.ActiveLivery.ComponentMaterials = make(map[string]string)
	}
	ctrl.ActiveLivery.ComponentMaterials[role] = mat.ID
	if role == "vstab" {
		ctrl.ActiveLivery.ComponentMaterials["hstab"] = mat.ID
		ctrl.ActiveLivery.ComponentMaterials["vtail"] = mat.ID
	}
	ctrl.RebuildScene()
	ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
	return label, true
}

func layoutActionRowInset(gtx layout.Context, w layout.Widget) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, w)
}
