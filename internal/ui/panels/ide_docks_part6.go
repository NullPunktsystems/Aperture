package panels

import (
	"fmt"
	"strings"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func (p *IDEPropertyGridPanel) tooltip(key string) *components.TooltipState {
	if p.tooltips == nil {
		p.tooltips = make(map[string]*components.TooltipState)
	}
	st, ok := p.tooltips[key]
	if !ok {
		st = &components.TooltipState{}
		p.tooltips[key] = st
	}
	return st
}

// engineeringTooltipFor returns a concise domain tooltip for primary geometry,
// aerodynamics, propulsion, and structural inspector parameters.
func engineeringTooltipFor(key, label string) string {
	k := strings.ToLower(strings.TrimSpace(key + " " + label))
	switch {
	case strings.Contains(k, "span"):
		return "Full or semi-span dimension (m). Higher aspect ratio reduces induced drag."
	case strings.Contains(k, "chord"):
		return "Local streamwise airfoil chord length (m); governs Reynolds number and lift distribution."
	case strings.Contains(k, "sweep"):
		return "Leading-edge or quarter-chord sweep angle (deg). Raises critical Mach and shifts aerodynamic center aft."
	case strings.Contains(k, "dihedral"):
		return "Wing dihedral angle (deg). Positive dihedral increases lateral roll stability (Cl_beta)."
	case strings.Contains(k, "twist") || strings.Contains(k, "washout"):
		return "Spanwise aerodynamic twist (deg). Negative tip washout delays tip stall and trims tailless wings."
	case strings.Contains(k, "incidence"):
		return "Root mounting angle relative to fuselage datum (deg). Sets cruise fuselage deck angle."
	case strings.Contains(k, "taper"):
		return "Tip-to-root chord ratio (c_tip / c_root). ~0.45 approaches elliptical lift loading."
	case strings.Contains(k, "mach"):
		return "Freestream Mach number (V / a). Controls compressibility corrections and wave drag."
	case strings.Contains(k, "alt"):
		return "ISA geometric altitude (m). Sets atmospheric density, speed of sound, and Reynolds number."
	case strings.Contains(k, "thrust"):
		return "Installed static or sea-level thrust (N or kN). Governs T/W climb and takeoff performance."
	case strings.Contains(k, "bpr") || strings.Contains(k, "bypass"):
		return "Turbofan bypass ratio. Higher BPR lowers TSFC at subsonic cruise; lower BPR favors supersonic flight."
	case strings.Contains(k, "n_limit") || strings.Contains(k, "load factor") || strings.Contains(k, "safety"):
		return "Limit maneuver load factor (g) and structural safety factor used for V-n spar sizing."
	case strings.Contains(k, "spar"):
		return "Normalized chordwise spar station (0..1) defining the structural torsion box."
	case strings.Contains(k, "length") || strings.Contains(k, "width") || strings.Contains(k, "height"):
		return "Outer mold line dimension (m). Rescales geometry stations proportionally around the datum."
	case strings.Contains(k, "origin") || strings.Contains(k, "offset") || strings.Contains(k, "pos"):
		return "CAD datum coordinate (m): +X aft, +Y starboard, +Z up."
	case strings.Contains(k, "rot") || strings.Contains(k, "pitch") || strings.Contains(k, "roll") || strings.Contains(k, "yaw"):
		return "Euler orientation offset (deg) applied around the component datum."
	case strings.Contains(k, "thick"):
		return "Maximum airfoil thickness-to-chord ratio (t/c %). Thicker sections increase spar depth and critical Mach penalty."
	case strings.Contains(k, "camber"):
		return "Maximum airfoil camber (% chord). Increases zero-alpha lift (CL0) and nose-down pitching moment (Cm0)."
	default:
		if strings.TrimSpace(label) == "" {
			return ""
		}
		return label + " — drag slider to adjust parameter (undoable)."
	}
}

type batchSelectionItem struct {
	key    string
	label  string
	compID uint32
	hwID   string
}

func (p *IDEPropertyGridPanel) selectedBatchItems(m *model.AircraftModel, hw *hardware.HardwareLayout) []batchSelectionItem {
	if p == nil || p.ctrl == nil {
		return nil
	}
	comps, hws := p.ctrl.SelectedSnapshots()
	items := make([]batchSelectionItem, 0, len(comps)+len(hws))
	if m != nil {
		nFus := len(m.Geometry.Fuselages)
		for _, cid := range comps {
			idx := int(cid)
			if idx >= 1 && idx <= nFus {
				f := m.Geometry.Fuselages[idx-1]
				items = append(items, batchSelectionItem{
					key:    fmt.Sprintf("fus:%d", idx-1),
					label:  friendlyAirframeName(f.Name, f.Role, "Fuselage"),
					compID: cid,
				})
			} else if wIdx := idx - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
				w := m.Geometry.Wings[wIdx]
				items = append(items, batchSelectionItem{
					key:    fmt.Sprintf("wing:%d", wIdx),
					label:  friendlyAirframeName(w.Name, w.Role, "Wing"),
					compID: cid,
				})
			}
		}
	}
	for _, id := range hws {
		lbl := id
		if hw != nil {
			if it := hw.Find(id); it != nil && strings.TrimSpace(it.Name) != "" {
				lbl = it.Name
			}
		}
		items = append(items, batchSelectionItem{
			key:   "hw:" + id,
			label: lbl,
			hwID:  id,
		})
	}
	return items
}

// ApplyBatchVisibility sets hidden state on all multi-selected items in a single atomic Undo step.
func (p *IDEPropertyGridPanel) ApplyBatchVisibility(hidden bool) int {
	if p == nil || p.ctrl == nil {
		return 0
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	sel := p.selectedBatchItems(m, hw)
	targets := make([]app.BatchFeatureTarget, len(sel))
	for i, it := range sel {
		targets[i] = app.BatchFeatureTarget{Key: it.key, Label: it.label}
	}
	return p.ctrl.SetBatchFeatureHiddenWithUndo(targets, hidden)
}

// ApplyBatchLock sets lock state on all multi-selected items.
func (p *IDEPropertyGridPanel) ApplyBatchLock(locked bool) int {
	if p == nil || p.ctrl == nil {
		return 0
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	changed := 0
	for _, it := range p.selectedBatchItems(m, hw) {
		if p.ctrl.IsFeatureLocked(it.key) != locked {
			p.ctrl.ToggleFeatureLocked(it.key, it.label)
			changed++
		}
	}
	return changed
}

// ApplyBatchSuppress sets parametric suppression on all multi-selected items in a single atomic Undo step.
func (p *IDEPropertyGridPanel) ApplyBatchSuppress(suppressed bool) int {
	if p == nil || p.ctrl == nil {
		return 0
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	sel := p.selectedBatchItems(m, hw)
	targets := make([]app.BatchFeatureTarget, len(sel))
	for i, it := range sel {
		targets[i] = app.BatchFeatureTarget{Key: it.key, Label: it.label}
	}
	return p.ctrl.SetBatchFeatureSuppressedWithUndo(targets, suppressed)
}

// ApplyBatchMaterial updates the airframe structural material specification in a single Undo command.
func (p *IDEPropertyGridPanel) ApplyBatchMaterial(materialSpec string) error {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil {
		return fmt.Errorf("batch material: controller unavailable")
	}
	spec := strings.TrimSpace(materialSpec)
	if spec == "" {
		return fmt.Errorf("batch material: empty material spec")
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil {
		return fmt.Errorf("batch material: nil model")
	}
	prev := cur.Structure.MaterialSpec
	if prev == spec {
		return nil
	}
	cmd := &model.FuncCommand{
		CmdID: "batch-material-" + spec,
		Desc:  "Batch Set Material (" + spec + ")",
		Paths: []string{"structure.material_spec"},
		DoFn: func(m *model.AircraftModel) error {
			m.Structure.MaterialSpec = spec
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Structure.MaterialSpec = prev
			return nil
		},
	}
	return p.ctrl.CommitEditInteractive(cmd)
}

// ApplyBatchOffsetXYZ translates all multi-selected airframe components and hardware
// items by delta (meters) in a single Undo snapshot.
func (p *IDEPropertyGridPanel) ApplyBatchOffsetXYZ(delta math3d.Vec3) error {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil {
		return fmt.Errorf("batch offset: controller unavailable")
	}
	if !delta.IsFinite() {
		return fmt.Errorf("batch offset: non-finite delta %+v", delta)
	}
	if delta.X == 0 && delta.Y == 0 && delta.Z == 0 {
		return nil
	}
	comps, hws := p.ctrl.SelectedSnapshots()
	if len(comps) == 0 && len(hws) == 0 {
		return nil
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil {
		return fmt.Errorf("batch offset: nil model")
	}
	nFus := len(cur.Geometry.Fuselages)
	var fusIdxs, wingIdxs []int
	for _, cid := range comps {
		idx := int(cid)
		if idx >= 1 && idx <= nFus {
			if !p.ctrl.IsFeatureLocked(fmt.Sprintf("fus:%d", idx-1)) {
				fusIdxs = append(fusIdxs, idx-1)
			}
		} else if wIdx := idx - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
			if !p.ctrl.IsFeatureLocked(fmt.Sprintf("wing:%d", wIdx)) {
				wingIdxs = append(wingIdxs, wIdx)
			}
		}
	}
	var unlockedHW []string
	for _, id := range hws {
		if !p.ctrl.IsFeatureLocked("hw:" + id) {
			unlockedHW = append(unlockedHW, id)
		}
	}
	if len(fusIdxs) == 0 && len(wingIdxs) == 0 && len(unlockedHW) == 0 {
		return nil
	}

	desc := fmt.Sprintf("Batch Offset (%+.2f, %+.2f, %+.2f m)", delta.X, delta.Y, delta.Z)
	cmd := &model.FuncCommand{
		CmdID: "batch-offset-xyz",
		Desc:  desc,
		Paths: []string{"geometry", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			for _, fi := range fusIdxs {
				if fi >= 0 && fi < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fi].OriginCAD = m.Geometry.Fuselages[fi].OriginCAD.Add(delta)
				}
			}
			for _, wi := range wingIdxs {
				if wi >= 0 && wi < len(m.Geometry.Wings) {
					m.Geometry.Wings[wi].OriginCAD = m.Geometry.Wings[wi].OriginCAD.Add(delta)
				}
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			neg := delta.Scale(-1)
			for _, fi := range fusIdxs {
				if fi >= 0 && fi < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fi].OriginCAD = m.Geometry.Fuselages[fi].OriginCAD.Add(neg)
				}
			}
			for _, wi := range wingIdxs {
				if wi >= 0 && wi < len(m.Geometry.Wings) {
					m.Geometry.Wings[wi].OriginCAD = m.Geometry.Wings[wi].OriginCAD.Add(neg)
				}
			}
			app.RecomputeReferenceGeom(m)
			return nil
		},
	}

	if len(unlockedHW) > 0 {
		hwSet := make(map[string]struct{}, len(unlockedHW))
		for _, id := range unlockedHW {
			hwSet[id] = struct{}{}
		}
		return p.ctrl.CommitCombinedEditInteractive(cmd, desc, func(hl *hardware.HardwareLayout) bool {
			if hl == nil {
				return false
			}
			changed := false
			for i := range hl.Items {
				if _, ok := hwSet[hl.Items[i].ID]; ok {
					hl.Items[i].PositionCAD = hl.Items[i].PositionCAD.Add(delta)
					changed = true
				}
			}
			return changed
		})
	}
	return p.ctrl.CommitEditInteractive(cmd)
}

func (p *IDEPropertyGridPanel) layoutBatchInspector(gtx layout.Context, th *theme.Theme, m *model.AircraftModel) layout.Dimensions {
	comps, hws := p.ctrl.SelectedSnapshots()
	total := len(comps) + len(hws)

	batchButtonPair := func(kA, lblA string, fnA func(), kB, lblB string, fnB func()) func(layout.Context) layout.Dimensions {
		return func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, p.click(kA), lblA, components.ButtonSecondary, components.ButtonCompact, false, fnA)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, p.click(kB), lblB, components.ButtonSecondary, components.ButtonCompact, false, fnB)
					}),
				)
			})
		}
	}

	offsetRow := func(axis string, vec func(float64) math3d.Vec3) func(layout.Context) layout.Dimensions {
		stepBtn := func(lbl string, val float64) layout.FlexChild {
			k := fmt.Sprintf("batch_off_%s_%s", axis, lbl)
			return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, p.click(k), lbl, components.ButtonSecondary, components.ButtonCompact, false, func() {
					_ = p.ApplyBatchOffsetXYZ(vec(val))
				})
			})
		}
		return func(gtx layout.Context) layout.Dimensions {
			rowH := gtx.Dp(unit.Dp(28))
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.HRow(gtx, rowH, 0,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						lbl := panelLabel(th, "d"+axis)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextSecondary
						return panelCenteredLabel(gtx, rowH, layout.W, lbl)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					stepBtn("-0.5m", -0.5),
					layout.Rigid(layout.Spacer{Width: unit.Dp(3)}.Layout),
					stepBtn("-0.1m", -0.1),
					layout.Rigid(layout.Spacer{Width: unit.Dp(3)}.Layout),
					stepBtn("+0.1m", +0.1),
					layout.Rigid(layout.Spacer{Width: unit.Dp(3)}.Layout),
					stepBtn("+0.5m", +0.5),
				)
			})
		}
	}

	curMat := ""
	if m != nil {
		curMat = m.Structure.MaterialSpec
	}

	rows := []func(layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, fmt.Sprintf("Batch Selection (%d items)", total), true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(4), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("%d airframe · %d hardware · Material: %s", len(comps), len(hws), curMat))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = th.Pal.TextMuted
				return lbl.Layout(gtx)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Visibility, Lock & Suppress", true, nil)
		},
		batchButtonPair("batch_hide", "Hide All", func() { p.ApplyBatchVisibility(true) }, "batch_show", "Show All", func() { p.ApplyBatchVisibility(false) }),
		batchButtonPair("batch_lock", "Lock All", func() { p.ApplyBatchLock(true) }, "batch_unlock", "Unlock All", func() { p.ApplyBatchLock(false) }),
		batchButtonPair("batch_sup", "Suppress All", func() { p.ApplyBatchSuppress(true) }, "batch_unsup", "Unsuppress", func() { p.ApplyBatchSuppress(false) }),
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Batch Material", true, nil)
		},
		batchButtonPair("batch_mat_cfrp", "Carbon/Epoxy", func() { _ = p.ApplyBatchMaterial("Carbon/Epoxy Prepreg") }, "batch_mat_al", "Al 7075-T6", func() { _ = p.ApplyBatchMaterial("AMS-4045 (7075-T6)") }),
		batchButtonPair("batch_mat_ti", "Ti-6Al-4V", func() { _ = p.ApplyBatchMaterial("AMS-4911 (Ti-6Al-4V)") }, "batch_mat_al2", "Al 2024-T3", func() { _ = p.ApplyBatchMaterial("AMS-4037 (2024-T3)") }),
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Batch XYZ Offset (Undoable)", true, nil)
		},
		offsetRow("X", func(v float64) math3d.Vec3 { return math3d.Vec3{X: v} }),
		offsetRow("Y", func(v float64) math3d.Vec3 { return math3d.Vec3{Y: v} }),
		offsetRow("Z", func(v float64) math3d.Vec3 { return math3d.Vec3{Z: v} }),
	}

	return p.list.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, rows[i])
	})
}
