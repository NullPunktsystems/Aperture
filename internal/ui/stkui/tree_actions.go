package stkui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (s *Shell) resolveTreeRow(ev stk.Event) (treeRowMeta, bool) {
	if s == nil || s.ctrl == nil {
		return treeRowMeta{}, false
	}
	ist := s.inspectorState()
	ist.mu.Lock()
	rows := append([]treeRowMeta(nil), ist.treeRows...)
	ist.mu.Unlock()

	if keyStr, ok := ev.Value.(string); ok && strings.TrimSpace(keyStr) != "" {
		want := strings.TrimSpace(keyStr)
		for _, r := range rows {
			if r.Key == want {
				return r, true
			}
		}
		// Rebuild rows if cache is stale.
		s.syncInspectorAndTreeState()
		ist.mu.Lock()
		rows = append([]treeRowMeta(nil), ist.treeRows...)
		ist.mu.Unlock()
		for _, r := range rows {
			if r.Key == want {
				return r, true
			}
		}
		return treeRowMeta{}, false
	}
	if ev.Index >= 0 && ev.Index < len(rows) {
		return rows[ev.Index], true
	}
	return treeRowMeta{}, false
}

func (s *Shell) currentSelectedFeatureKey() (key, label string, ok bool) {
	if s == nil || s.ctrl == nil {
		return "", "", false
	}
	ac, hw := s.ctrl.ModelAndHardwareSnapshot()
	if ac == nil {
		return "", "", false
	}
	kind, idx, hwItem, k := s.resolveSelectionTarget(ac, hw)
	if k == "" {
		return "", "", false
	}
	switch kind {
	case partKindFuselage:
		if idx >= 0 && idx < len(ac.Geometry.Fuselages) {
			return k, ac.Geometry.Fuselages[idx].Name, true
		}
	case partKindWing:
		if idx >= 0 && idx < len(ac.Geometry.Wings) {
			return k, ac.Geometry.Wings[idx].Name, true
		}
	case partKindNacelle, partKindPropeller:
		if idx >= 0 && idx < len(ac.Geometry.Nacelles) {
			return k, ac.Geometry.Nacelles[idx].Name, true
		}
	case partKindHardware:
		if hwItem != nil {
			return k, hwItem.Name, true
		}
	case partKindMassItem:
		if idx >= 0 && idx < len(ac.MassItems) {
			return k, ac.MassItems[idx].Name, true
		}
	}
	return k, k, true
}

func (s *Shell) renameFeatureAny(key, newName string) bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	trimmed := strings.TrimSpace(newName)
	if trimmed == "" || key == "" {
		return false
	}
	if s.ctrl.IsFeatureLocked(key) {
		s.statusHint = "Part is locked - unlock to rename"
		return false
	}
	if strings.HasPrefix(key, "fus:") || strings.HasPrefix(key, "wing:") || strings.HasPrefix(key, "hw:") {
		return s.ctrl.RenameFeature(key, trimmed)
	}
	if strings.HasPrefix(key, "nac:") {
		idx, err := strconv.Atoi(strings.TrimPrefix(key, "nac:"))
		if err != nil || idx < 0 {
			return false
		}
		snap := s.ctrl.Store.Snapshot()
		if snap == nil || idx >= len(snap.Geometry.Nacelles) {
			return false
		}
		oldName := snap.Geometry.Nacelles[idx].Name
		if oldName == trimmed {
			return false
		}
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("rename-nac-%d", idx),
			Desc:  fmt.Sprintf("Rename %s -> %s", oldName, trimmed),
			Paths: []string{"geometry.nacelles"},
			DoFn: func(m *model.AircraftModel) error {
				if idx < len(m.Geometry.Nacelles) {
					m.Geometry.Nacelles[idx].Name = trimmed
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if idx < len(m.Geometry.Nacelles) {
					m.Geometry.Nacelles[idx].Name = oldName
				}
				return nil
			},
		}
		return s.ctrl.CommitEditInteractive(cmd) == nil
	}
	if strings.HasPrefix(key, "mass:") {
		idx, err := strconv.Atoi(strings.TrimPrefix(key, "mass:"))
		if err != nil || idx < 0 {
			return false
		}
		snap := s.ctrl.Store.Snapshot()
		if snap == nil || idx >= len(snap.MassItems) {
			return false
		}
		next := snap.MassItems[idx]
		if next.Name == trimmed {
			return false
		}
		next.Name = trimmed
		return s.ctrl.UpdateMassItem(idx, next)
	}
	return false
}

func (s *Shell) openNumericPrompt(field, label, draft string) {
	ist := s.inspectorState()
	ist.mu.Lock()
	ist.numericFocused = true
	ist.numericField = field
	ist.numericLabel = label
	ist.numericDraft = draft
	ist.mu.Unlock()
	s.statusHint = "Type " + label + " (" + s.unitSys.String() + ")"
}

func (s *Shell) sliderOrDirectValue(ev stk.Event, normBind string, r sliderRange, directScale float64) (float64, bool) {
	v, ok := eventFloat(ev.Value)
	if !ok {
		return 0, false
	}
	if ev.Bind == normBind {
		return valueFromNorm(v, r), true
	}
	if directScale != 0 {
		return v / directScale, true
	}
	return v, true
}

func (s *Shell) registerTreeAndInspectorActions(a stk.Actions) {
	// Override legacy select_part / select_hw to clear selectedMassIdx cleanly.
	prevSelectPart := a["select_part"]
	a["select_part"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		ist.selectedMassIdx = -1
		ist.mu.Unlock()
		if prevSelectPart != nil {
			prevSelectPart(ev)
		}
		s.syncInspectorAndTreeState()
	}
	prevSelectHW := a["select_hw"]
	a["select_hw"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		ist.selectedMassIdx = -1
		ist.mu.Unlock()
		if prevSelectHW != nil {
			prevSelectHW(ev)
		}
		s.syncInspectorAndTreeState()
	}

	// Contract C1: Selection & Feature Tree actions
	a["tree_select_part"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		row, ok := s.resolveTreeRow(ev)
		if !ok {
			return
		}
		ist := s.inspectorState()
		if row.Kind == partKindMassItem {
			ist.mu.Lock()
			ist.selectedMassIdx = row.MassIdx
			ist.mu.Unlock()
			s.ctrl.SetMultiSelection(nil, nil, false, true)
			s.statusHint = "Selected " + row.Label
			s.syncInspectorAndTreeState()
			return
		}
		ist.mu.Lock()
		ist.selectedMassIdx = -1
		ist.mu.Unlock()
		if row.Kind == partKindHardware {
			if s.vp != nil && s.vp.isShiftHeld() {
				s.ctrl.ToggleSelection(0, row.HWID, true)
			} else {
				s.ctrl.SetMultiSelection(nil, []string{row.HWID}, false, true)
			}
		} else if row.CompID > 0 {
			if s.vp != nil && s.vp.isShiftHeld() {
				s.ctrl.ToggleSelection(row.CompID, "", true)
			} else {
				s.ctrl.SetMultiSelection([]uint32{row.CompID}, nil, false, true)
			}
		}
		s.ctrl.MarkDirty(uiapp.DirtyLayout | uiapp.DirtyCamera)
		if s.ctrl.HasMultiSelection() {
			s.statusHint = fmt.Sprintf("Selected %d parts", s.ctrl.SelectionCount())
		} else {
			s.statusHint = "Selected " + row.Label
		}
		s.syncInspectorAndTreeState()
	}

	a["tree_select_mass"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		ist := s.inspectorState()
		ist.mu.Lock()
		ids := append([]int(nil), ist.massRowIDs...)
		ist.mu.Unlock()
		if ev.Index >= 0 && ev.Index < len(ids) {
			ist.mu.Lock()
			ist.selectedMassIdx = ids[ev.Index]
			ist.mu.Unlock()
			s.ctrl.SetMultiSelection(nil, nil, false, true)
			s.statusHint = "Selected mass item"
			s.syncInspectorAndTreeState()
		}
	}

	a["tree_toggle_vis"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		var key, lbl string
		if row, ok := s.resolveTreeRow(ev); ok && (ev.Value != nil || ev.Index > 0) {
			key, lbl = row.Key, row.Label
		} else if k, l, ok := s.currentSelectedFeatureKey(); ok {
			key, lbl = k, l
		}
		if key == "" {
			return
		}
		hidden := s.ctrl.ToggleFeatureHiddenWithUndo(key, lbl)
		if hidden {
			s.statusHint = "Hidden: " + lbl
		} else {
			s.statusHint = "Visible: " + lbl
		}
		s.syncInspectorAndTreeState()
	}

	a["tree_toggle_suppress"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		var key, lbl string
		if row, ok := s.resolveTreeRow(ev); ok && (ev.Value != nil || ev.Index > 0) {
			key, lbl = row.Key, row.Label
		} else if k, l, ok := s.currentSelectedFeatureKey(); ok {
			key, lbl = k, l
		}
		if key == "" {
			return
		}
		sup := s.ctrl.ToggleFeatureSuppressedWithUndo(key, lbl)
		if sup {
			s.statusHint = "Suppressed: " + lbl
		} else {
			s.statusHint = "Unsuppressed: " + lbl
		}
		s.syncInspectorAndTreeState()
	}

	a["tree_toggle_lock"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		var key, lbl string
		if row, ok := s.resolveTreeRow(ev); ok && (ev.Value != nil || ev.Index > 0) {
			key, lbl = row.Key, row.Label
		} else if k, l, ok := s.currentSelectedFeatureKey(); ok {
			key, lbl = k, l
		}
		if key == "" {
			return
		}
		locked := s.ctrl.ToggleFeatureLocked(key, lbl)
		if locked {
			s.statusHint = "Locked: " + lbl
		} else {
			s.statusHint = "Unlocked: " + lbl
		}
		s.syncInspectorAndTreeState()
	}

	a["tree_rename_start"] = func(ev stk.Event) {
		var key, lbl string
		if row, ok := s.resolveTreeRow(ev); ok && (ev.Value != nil || ev.Index > 0) {
			key, lbl = row.Key, row.Label
		} else if k, l, ok := s.currentSelectedFeatureKey(); ok {
			key, lbl = k, l
		}
		if key == "" {
			return
		}
		ist := s.inspectorState()
		ist.mu.Lock()
		ist.renameActive = true
		ist.renameKey = key
		ist.renameDraft = lbl
		ist.mu.Unlock()
		s.statusHint = "Renaming " + lbl
		s.syncInspectorAndTreeState()
	}

	a["tree_rename_draft"] = func(ev stk.Event) {
		if str, ok := ev.Value.(string); ok {
			ist := s.inspectorState()
			ist.mu.Lock()
			ist.renameDraft = str
			ist.mu.Unlock()
		}
	}

	a["tree_rename_commit"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		key := ist.renameKey
		draft := ist.renameDraft
		ist.renameActive = false
		ist.mu.Unlock()
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			draft = str
		}
		if key == "" {
			if k, _, ok := s.currentSelectedFeatureKey(); ok {
				key = k
			}
		}
		if s.renameFeatureAny(key, draft) {
			s.statusHint = "Renamed to " + strings.TrimSpace(draft)
		}
		s.syncInspectorAndTreeState()
	}

	a["tree_rename_cancel"] = func(stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		ist.renameActive = false
		ist.renameDraft = ""
		ist.mu.Unlock()
		s.syncInspectorAndTreeState()
	}

	a["tree_delete_selected"] = func(stk.Event) {
		if s.ctrl == nil || s.isInspectorOrTreeTextFocused() {
			return
		}
		ist := s.inspectorState()
		ist.mu.Lock()
		massIdx := ist.selectedMassIdx
		ist.mu.Unlock()
		if massIdx >= 0 {
			key := fmt.Sprintf("mass:%d", massIdx)
			if s.ctrl.IsFeatureLocked(key) {
				s.statusHint = "Mass item is locked"
				return
			}
			if s.ctrl.DeleteMassItem(massIdx) {
				ist.mu.Lock()
				ist.selectedMassIdx = -1
				ist.mu.Unlock()
				s.statusHint = "Deleted mass item"
				s.syncInspectorAndTreeState()
			}
			return
		}
		if s.ctrl.DeleteSelectedIfUnlocked() {
			s.statusHint = "Deleted selected component"
			s.syncInspectorAndTreeState()
		}
	}

	a["tree_add_mass_item"] = func(stk.Event) {
		if s.ctrl == nil {
			return
		}
		if s.ctrl.AddMassItem("Battery Pack", "payload", 0.50, 0, math3d.Vec3{X: 0.2, Y: 0, Z: 0}) {
			snap := s.ctrl.Store.Snapshot()
			ist := s.inspectorState()
			ist.mu.Lock()
			if snap != nil && len(snap.MassItems) > 0 {
				ist.selectedMassIdx = len(snap.MassItems) - 1
			}
			ist.mu.Unlock()
			s.ctrl.SetMultiSelection(nil, nil, false, true)
			s.statusHint = "Added Mass Item"
			s.syncInspectorAndTreeState()
		}
	}

	a["tree_add_nacelle"] = func(stk.Event) {
		if s.ctrl != nil && s.ctrl.AddNacellePrimitive() {
			ist := s.inspectorState()
			ist.mu.Lock()
			ist.selectedMassIdx = -1
			ist.mu.Unlock()
			s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
			s.statusHint = "Added Nacelle"
			s.syncInspectorAndTreeState()
		}
	}

	a["tree_add_propeller"] = func(stk.Event) {
		if s.ctrl != nil && s.ctrl.AddPropellerPrimitive() {
			ist := s.inspectorState()
			ist.mu.Lock()
			ist.selectedMassIdx = -1
			ist.mu.Unlock()
			s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
			s.statusHint = "Added Propeller"
			s.syncInspectorAndTreeState()
		}
	}

	a["tree_add_fuselage"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.AddFuselagePrimitive()
			ist := s.inspectorState()
			ist.mu.Lock()
			ist.selectedMassIdx = -1
			ist.mu.Unlock()
			s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
			s.statusHint = "Added Fuselage"
			s.syncInspectorAndTreeState()
		}
	}

	a["tree_add_wing"] = func(stk.Event) {
		if s.ctrl != nil {
			s.ctrl.AddNeutralWingPrimitive()
			ist := s.inspectorState()
			ist.mu.Lock()
			ist.selectedMassIdx = -1
			ist.mu.Unlock()
			s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera)
			s.statusHint = "Added Wing"
			s.syncInspectorAndTreeState()
		}
	}

	// Contract C1: Wing[i] edits (unit-honest + adaptive bounds + backward-compatible decimeter direct calls)
	a["prop_set_span"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.SpanM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propSpanNorm", r, 10.0); ok {
			if s.setActiveWingSpanM(valM) {
				s.statusHint = "Wingspan " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_root_chord"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.RootChordM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propRootChordNorm", r, 10.0); ok {
			if s.setActiveWingRootChordM(valM) {
				s.statusHint = "Root Chord " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_tip_chord"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.TipChordM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propTipChordNorm", r, 10.0); ok {
			if s.setActiveWingTipChordM(valM) {
				s.statusHint = "Tip Chord " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_twist"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingTwistDeg(v) {
				s.statusHint = fmt.Sprintf("Twist %.1f deg", v)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_incidence"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			if s.setActiveWingIncidenceDeg(v) {
				s.statusHint = fmt.Sprintf("Incidence %.1f deg", v)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_pos_x"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PosX
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPosXNorm", r, 10.0); ok {
			if s.setActiveMassOrHWPosAxis(0, valM) {
				s.statusHint = "Pos X " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_pos_y"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PosY
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPosYNorm", r, 10.0); ok {
			if s.setActiveMassOrHWPosAxis(1, valM) {
				s.statusHint = "Pos Y " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["prop_set_pos_z"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PosZ
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPosZNorm", r, 10.0); ok {
			if s.setActiveMassOrHWPosAxis(2, valM) {
				s.statusHint = "Pos Z " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}

	addWingCtrl := func(surfType string) {
		if s.ctrl == nil || s.ctrl.Store == nil {
			return
		}
		wIdx := s.activeWingIndex(s.ctrl.Store.Snapshot())
		if wIdx < 0 {
			return
		}
		if id, ok := s.ctrl.AddWingControlSurface(wIdx, surfType); ok {
			s.statusHint = fmt.Sprintf("Added %s (%s)", surfType, id)
			s.syncInspectorAndTreeState()
		}
	}
	a["wing_add_control_surface"] = func(ev stk.Event) {
		surfType := "aileron"
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			surfType = strings.TrimSpace(str)
		}
		addWingCtrl(surfType)
	}
	a["wing_add_aileron"] = func(stk.Event) { addWingCtrl("aileron") }
	a["wing_add_elevator"] = func(stk.Event) { addWingCtrl("elevator") }
	a["wing_add_rudder"] = func(stk.Event) { addWingCtrl("rudder") }
	a["wing_add_flap"] = func(stk.Event) { addWingCtrl("flap") }
	a["wing_add_elevon"] = func(stk.Event) { addWingCtrl("elevon") }
	a["wing_toggle_ctrl_pitch"] = func(stk.Event) { s.toggleActiveWingControlResponse("pitch"); s.syncInspectorAndTreeState() }
	a["wing_toggle_ctrl_roll"] = func(stk.Event) { s.toggleActiveWingControlResponse("roll"); s.syncInspectorAndTreeState() }
	a["wing_toggle_ctrl_yaw"] = func(stk.Event) { s.toggleActiveWingControlResponse("yaw"); s.syncInspectorAndTreeState() }
	a["wing_toggle_ctrl_flap"] = func(stk.Event) { s.toggleActiveWingControlResponse("flap"); s.syncInspectorAndTreeState() }

	a["wing_import_selig_dat"] = func(ev stk.Event) {
		if path, ok := ev.Value.(string); ok && strings.TrimSpace(path) != "" {
			if err := s.importSeligDatForSelectedWing(strings.TrimSpace(path)); err != nil {
				s.statusHint = "Airfoil import failed: " + err.Error()
			} else {
				s.statusHint = "Imported Selig .dat airfoil"
			}
			s.syncInspectorAndTreeState()
			return
		}
		s.dispatch("wing_import_selig_dat")
	}

	// Contract C1: Fuselage[i] edits
	a["fus_set_length"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.FusLenM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "fusLengthNorm", r, 0); ok {
			if s.setActiveFuselageLengthM(valM) {
				s.statusHint = "Fuselage Length " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["fus_set_front_cap"] = func(ev stk.Event) {
		if s.ctrl == nil || s.ctrl.Store == nil {
			return
		}
		fIdx := s.activeFuselageIndex(s.ctrl.Store.Snapshot())
		capType := capTypeFromIndex(ev.Index)
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			capType = model.NormalizeFuselageCapType(str)
		}
		if s.ctrl.SetFuselageCapType(fIdx, false, capType) {
			s.statusHint = "Front cap: " + capType
			s.syncInspectorAndTreeState()
		}
	}
	a["fus_set_rear_cap"] = func(ev stk.Event) {
		if s.ctrl == nil || s.ctrl.Store == nil {
			return
		}
		fIdx := s.activeFuselageIndex(s.ctrl.Store.Snapshot())
		capType := capTypeFromIndex(ev.Index)
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			capType = model.NormalizeFuselageCapType(str)
		}
		if s.ctrl.SetFuselageCapType(fIdx, true, capType) {
			s.statusHint = "Rear cap: " + capType
			s.syncInspectorAndTreeState()
		}
	}
	a["fus_set_front_cap_len"] = func(ev stk.Event) {
		if s.ctrl == nil || s.ctrl.Store == nil {
			return
		}
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.CapLenM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "fusFrontCapLenNorm", r, 0); ok {
			fIdx := s.activeFuselageIndex(s.ctrl.Store.Snapshot())
			if s.ctrl.SetFuselageCapLength(fIdx, false, valM) {
				s.statusHint = "Front cap len " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["fus_set_rear_cap_len"] = func(ev stk.Event) {
		if s.ctrl == nil || s.ctrl.Store == nil {
			return
		}
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.CapLenM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "fusRearCapLenNorm", r, 0); ok {
			fIdx := s.activeFuselageIndex(s.ctrl.Store.Snapshot())
			if s.ctrl.SetFuselageCapLength(fIdx, true, valM) {
				s.statusHint = "Rear cap len " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["fus_open_cse"] = func(ev stk.Event) {
		if fn, ok := s.actions["cse_open"]; ok && fn != nil {
			fn(ev)
			return
		}
		if s.ctrl != nil {
			s.ctrl.SetLoopEditorOpen(true)
			s.statusHint = "Opened 2D Cross-Section Editor"
		}
	}
	a["fus_toggle_shape_mode"] = func(ev stk.Event) {
		if fn, ok := s.actions["shape_toggle_fuselage"]; ok && fn != nil {
			fn(ev)
			return
		}
		if s.ctrl != nil {
			active := s.ctrl.ToggleFuselageShapeMode()
			if active {
				s.statusHint = "3D Fuselage Shape Mode ON"
			} else {
				s.statusHint = "3D Fuselage Shape Mode OFF"
			}
		}
	}

	// Contract C1: Nacelle/Propeller[i] edits
	a["nac_set_length"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.NacLenM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "nacLengthNorm", r, 0); ok {
			if s.setActiveNacelleLengthM(valM) {
				s.statusHint = "Nacelle Length " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["nac_set_diameter"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.NacDiaM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "nacDiaNorm", r, 0); ok {
			if s.setActiveNacelleDiameterM(valM) {
				s.statusHint = "Diameter " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["nac_set_pitch"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PropPitchM
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPitchNorm", r, 0); ok {
			if s.setActivePropPitchM(valM) {
				s.statusHint = "Prop Pitch " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["nac_set_blades"] = func(ev stk.Event) {
		if v, ok := eventFloat(ev.Value); ok {
			blades := int(math.Round(v))
			if s.setActivePropBlades(blades) {
				s.statusHint = fmt.Sprintf("Prop Blades: %d", blades)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["nac_set_config"] = func(ev stk.Event) {
		cfg := component.PropConfigTractor
		if ev.Index == 1 {
			cfg = component.PropConfigPusher
		}
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			cfg = strings.ToLower(strings.TrimSpace(str))
		}
		if s.setActivePropConfig(cfg) {
			s.statusHint = "Prop Config: " + cfg
			s.syncInspectorAndTreeState()
		}
	}
	a["nac_set_propulsion_type"] = func(ev stk.Event) {
		if s.ctrl == nil {
			return
		}
		pType := propulsionTypeFromIndex(ev.Index)
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			pType = strings.ToLower(strings.TrimSpace(str))
		}
		if s.ctrl.SetPropulsionType(pType) {
			s.statusHint = "Propulsion: " + pType
			s.syncInspectorAndTreeState()
		}
	}

	// Contract C1: MassItem / Hardware edits
	a["mass_set_kg"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.MassKg
		ist.mu.Unlock()
		if kg, ok := s.sliderOrDirectValue(ev, "massItemKgNorm", r, 0); ok {
			if s.setActiveMassKg(kg) {
				s.statusHint = "Mass " + formatMassUnit(kg, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["mass_set_pos_x"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PosX
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPosXNorm", r, 0); ok {
			if s.setActiveMassOrHWPosAxis(0, valM) {
				s.statusHint = "Mass X " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["mass_set_pos_y"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PosY
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPosYNorm", r, 0); ok {
			if s.setActiveMassOrHWPosAxis(1, valM) {
				s.statusHint = "Mass Y " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}
	a["mass_set_pos_z"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		r := ist.bounds.PosZ
		ist.mu.Unlock()
		if valM, ok := s.sliderOrDirectValue(ev, "propPosZNorm", r, 0); ok {
			if s.setActiveMassOrHWPosAxis(2, valM) {
				s.statusHint = "Mass Z " + formatLengthUnit(valM, s.unitSys)
				s.syncInspectorAndTreeState()
			}
		}
	}

	// Contract C1: Click-to-type numeric entry (unit-honest parse/commit)
	a["prop_numeric_focus"] = func(ev stk.Event) {
		field := "span"
		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			field = strings.TrimSpace(str)
		}
		s.openNumericPrompt(field, field, "")
		s.syncInspectorAndTreeState()
	}
	a["edit_span"] = func(stk.Event) {
		s.openNumericPrompt("span", "Wingspan", "")
		s.syncInspectorAndTreeState()
	}
	a["edit_root_chord"] = func(stk.Event) {
		s.openNumericPrompt("root_chord", "Root Chord", "")
		s.syncInspectorAndTreeState()
	}
	a["edit_tip_chord"] = func(stk.Event) {
		s.openNumericPrompt("tip_chord", "Tip Chord", "")
		s.syncInspectorAndTreeState()
	}
	a["edit_fus_length"] = func(stk.Event) {
		s.openNumericPrompt("fus_length", "Fuselage Length", "")
		s.syncInspectorAndTreeState()
	}
	a["edit_nac_dia"] = func(stk.Event) {
		s.openNumericPrompt("nac_diameter", "Diameter", "")
		s.syncInspectorAndTreeState()
	}
	a["edit_prop_pitch"] = func(stk.Event) {
		s.openNumericPrompt("nac_pitch", "Prop Pitch", "")
		s.syncInspectorAndTreeState()
	}
	a["edit_mass_kg"] = func(stk.Event) {
		s.openNumericPrompt("mass_kg", "Mass", "")
		s.syncInspectorAndTreeState()
	}
	a["prop_numeric_draft"] = func(ev stk.Event) {
		if str, ok := ev.Value.(string); ok {
			ist := s.inspectorState()
			ist.mu.Lock()
			ist.numericDraft = str
			ist.mu.Unlock()
		}
	}
	a["prop_numeric_cancel"] = func(stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		ist.numericFocused = false
		ist.numericField = ""
		ist.numericDraft = ""
		ist.mu.Unlock()
		s.syncInspectorAndTreeState()
	}
	a["prop_commit_numeric"] = func(ev stk.Event) {
		ist := s.inspectorState()
		ist.mu.Lock()
		field := ist.numericField
		draft := ist.numericDraft
		ist.numericFocused = false
		ist.numericField = ""
		ist.numericDraft = ""
		ist.mu.Unlock()

		if str, ok := ev.Value.(string); ok && strings.TrimSpace(str) != "" {
			raw := strings.TrimSpace(str)
			if k, v, hasEq := strings.Cut(raw, "="); hasEq {
				field = strings.TrimSpace(k)
				draft = strings.TrimSpace(v)
			} else {
				draft = raw
			}
		}
		if field == "" && ev.Bind != "" {
			field = ev.Bind
		}
		if s.commitNumericField(field, draft) {
			s.statusHint = fmt.Sprintf("Set %s = %s", field, draft)
		} else {
			s.statusHint = "Invalid numeric value"
		}
		s.syncInspectorAndTreeState()
	}
}
