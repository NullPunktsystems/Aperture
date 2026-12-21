package stkui

import (
	"fmt"
	"math"
	"strings"
	"time"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func (s *Shell) setActiveWingTipChordM(chordM float64) bool {
	if math.IsNaN(chordM) || math.IsInf(chordM, 0) {
		return false
	}
	if chordM < 0.005 {
		chordM = 0.005
	} else if chordM > 30.0 {
		chordM = 30.0
	}
	return s.mutateWing("stk_wing_tip_chord", fmt.Sprintf("Set tip chord %.3f m", chordM), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		rootC := w.Sections[0].Chord
		if rootC < 0.005 {
			rootC = chordM
		}
		last := len(w.Sections) - 1
		w.Sections[last].Chord = chordM
		if last > 1 {
			for i := 1; i < last; i++ {
				frac := float64(i) / float64(last)
				w.Sections[i].Chord = math.Max(0.005, rootC+(chordM-rootC)*frac)
			}
		}
		return true
	})
}

func (s *Shell) setActiveWingTwistDeg(deg float64) bool {
	if math.IsNaN(deg) || math.IsInf(deg, 0) {
		return false
	}
	deg = math.Max(-20, math.Min(20, deg))
	rad := deg * math.Pi / 180.0
	return s.mutateWing("stk_wing_twist", fmt.Sprintf("Set wing twist %.1f deg", deg), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		last := len(w.Sections) - 1
		for i := range w.Sections {
			frac := float64(i) / float64(last)
			w.Sections[i].TwistRad = rad * frac
		}
		return true
	})
}

func (s *Shell) setActiveWingIncidenceDeg(deg float64) bool {
	if math.IsNaN(deg) || math.IsInf(deg, 0) {
		return false
	}
	deg = math.Max(-15, math.Min(20, deg))
	rad := deg * math.Pi / 180.0
	return s.mutateWing("stk_wing_incidence", fmt.Sprintf("Set wing incidence %.1f deg", deg), func(w *model.WingSpec) bool {
		w.Incidence = rad
		return true
	})
}

func (s *Shell) toggleActiveWingControlResponse(channel string) bool {
	return s.mutateWing("stk_wing_ctrl_resp_"+channel, "Toggle wing control response "+channel, func(w *model.WingSpec) bool {
		w.ControlResponses.TrailingEdge = true
		switch channel {
		case "pitch":
			if math.Abs(w.ControlResponses.Pitch) > 1e-3 {
				w.ControlResponses.Pitch = 0
			} else {
				w.ControlResponses.Pitch = 1.0
			}
		case "roll":
			if math.Abs(w.ControlResponses.Roll) > 1e-3 {
				w.ControlResponses.Roll = 0
			} else {
				w.ControlResponses.Roll = 1.0
			}
		case "yaw":
			if math.Abs(w.ControlResponses.Yaw) > 1e-3 {
				w.ControlResponses.Yaw = 0
			} else {
				w.ControlResponses.Yaw = 1.0
			}
		case "flap":
			if math.Abs(w.ControlResponses.Flap) > 1e-3 {
				w.ControlResponses.Flap = 0
			} else {
				w.ControlResponses.Flap = 1.0
			}
		default:
			return false
		}
		return true
	})
}

func (s *Shell) activeFuselageIndex(m *model.AircraftModel) int {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return -1
	}
	if s.ctrl != nil && s.ctrl.SelectedComp > 0 {
		sel := int(s.ctrl.SelectedComp)
		if sel >= 1 && sel <= len(m.Geometry.Fuselages) {
			return sel - 1
		}
	}
	return 0
}

func (s *Shell) mutateFuselage(cmdID, desc string, fn func(f *model.FuselageSpec) bool) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	fIdx := s.activeFuselageIndex(snap)
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return false
	}
	prevSnap, err := snap.Clone()
	if err != nil {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: cmdID,
		Desc:  desc,
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx >= len(m.Geometry.Fuselages) {
				return nil
			}
			fn(&m.Geometry.Fuselages[fIdx])
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(prevSnap.Geometry.Fuselages) && fIdx < len(m.Geometry.Fuselages) {
				cp, err := prevSnap.Clone()
				if err != nil {
					return err
				}
				m.Geometry.Fuselages[fIdx] = cp.Geometry.Fuselages[fIdx]
			}
			return nil
		},
	}
	if err := s.ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
	return true
}

func (s *Shell) setActiveFuselageLengthM(lengthM float64) bool {
	if math.IsNaN(lengthM) || math.IsInf(lengthM, 0) {
		return false
	}
	if lengthM < 0.02 {
		lengthM = 0.02
	} else if lengthM > 120.0 {
		lengthM = 120.0
	}
	return s.mutateFuselage("stk_fus_length", fmt.Sprintf("Set fuselage length %.3f m", lengthM), func(f *model.FuselageSpec) bool {
		if len(f.Sections) < 2 {
			return false
		}
		minX := f.Sections[0].StationX
		maxX := minX
		for _, sec := range f.Sections[1:] {
			if sec.StationX < minX {
				minX = sec.StationX
			}
			if sec.StationX > maxX {
				maxX = sec.StationX
			}
		}
		curLen := maxX - minX
		if curLen < 1e-5 {
			for i := range f.Sections {
				frac := float64(i) / float64(len(f.Sections)-1)
				f.Sections[i].StationX = minX + lengthM*frac
			}
			return true
		}
		scale := lengthM / curLen
		for i := range f.Sections {
			f.Sections[i].StationX = minX + (f.Sections[i].StationX-minX)*scale
		}
		return true
	})
}

const capLenCoalesceWindow = 750 * time.Millisecond

func defaultInspectorCapLenM(f model.FuselageSpec, isRear bool) float64 {
	if len(f.Sections) == 0 {
		return 0.05
	}
	endSec := f.Sections[0]
	if isRear {
		endSec = f.Sections[len(f.Sections)-1]
	}
	r := model.FuselageSectionMaxRadius(endSec)
	if math.IsNaN(r) || math.IsInf(r, 0) || r <= 1e-4 {
		return 0.05
	}
	return math.Max(0.02, 0.5*r)
}

func (s *Shell) resetCapLenCoalesce() {
	if s == nil {
		return
	}
	ist := s.inspectorState()
	ist.mu.Lock()
	ist.capCoalesceRev = ""
	ist.capCoalesceUndoDepth = 0
	ist.mu.Unlock()
}

func (s *Shell) setActiveFuselageCapType(isRear bool, capType string) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	fIdx := s.activeFuselageIndex(snap)
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return false
	}
	f := snap.Geometry.Fuselages[fIdx]
	normType := model.NormalizeFuselageCapType(capType)
	if normType == "" {
		return false
	}
	curLen := f.FrontCapLenM
	if isRear {
		curLen = f.RearCapLenM
	}
	nextLen := curLen
	if model.FuselageCapHasLength(normType) && (math.IsNaN(nextLen) || math.IsInf(nextLen, 0) || nextLen <= 0) {
		nextLen = defaultInspectorCapLenM(f, isRear)
	}
	s.resetCapLenCoalesce()
	return s.ctrl.SetFuselageEndCap(fIdx, isRear, normType, nextLen)
}

func (s *Shell) setActiveFuselageCapLength(isRear bool, valM float64, coalesce bool) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	if math.IsNaN(valM) || math.IsInf(valM, 0) {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	fIdx := s.activeFuselageIndex(snap)
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		return false
	}
	f := snap.Geometry.Fuselages[fIdx]
	capType := f.EffectiveFrontCapType()
	curLen := f.FrontCapLenM
	if isRear {
		capType = f.EffectiveRearCapType()
		curLen = f.RearCapLenM
	}
	if !model.FuselageCapHasLength(capType) {
		return false
	}
	clampedVal := valM
	if clampedVal < 0 {
		clampedVal = 0
	} else if clampedVal > 0 {
		if clampedVal < 0.02 {
			clampedVal = 0.02
		} else if clampedVal > 20.0 {
			clampedVal = 20.0
		}
	}
	if math.Abs(clampedVal-curLen) < 1e-6 {
		return false
	}

	now := time.Now()
	ist := s.inspectorState()
	canCoalesce := false
	if coalesce {
		ist.mu.Lock()
		canCoalesce = ist.capCoalesceRev != "" &&
			ist.capCoalesceRev == snap.Revision &&
			ist.capCoalesceFIdx == fIdx &&
			ist.capCoalesceIsRear == isRear &&
			ist.capCoalesceUndoDepth == s.ctrl.UndoDepth() &&
			now.Sub(ist.capCoalesceAt) <= capLenCoalesceWindow
		ist.mu.Unlock()
	}

	if canCoalesce {
		if err := s.ctrl.UndoAny(); err != nil {
			s.resetCapLenCoalesce()
			return false
		}
		if !s.ctrl.SetFuselageEndCap(fIdx, isRear, capType, clampedVal) {
			s.resetCapLenCoalesce()
			return true
		}
	} else {
		if !s.ctrl.SetFuselageCapLength(fIdx, isRear, clampedVal) {
			return false
		}
	}

	if coalesce {
		afterSnap := s.ctrl.Store.Snapshot()
		ist.mu.Lock()
		if afterSnap != nil {
			ist.capCoalesceRev = afterSnap.Revision
		}
		ist.capCoalesceAt = now
		ist.capCoalesceUndoDepth = s.ctrl.UndoDepth()
		ist.capCoalesceFIdx = fIdx
		ist.capCoalesceIsRear = isRear
		ist.mu.Unlock()
	} else {
		s.resetCapLenCoalesce()
	}
	return true
}

func (s *Shell) activeNacelleIndex(m *model.AircraftModel) int {
	if m == nil || len(m.Geometry.Nacelles) == 0 {
		return -1
	}
	if s.ctrl != nil && s.ctrl.SelectedComp > 0 {
		if nIdx, ok := s.ctrl.ResolveNacelleIndex(s.ctrl.SelectedComp); ok {
			return nIdx
		}
	}
	return 0
}

func (s *Shell) mutateNacelle(cmdID, desc string, fn func(n *model.NacelleSpec) bool) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	nIdx := s.activeNacelleIndex(snap)
	if nIdx < 0 || nIdx >= len(snap.Geometry.Nacelles) {
		return false
	}
	prevSnap, err := snap.Clone()
	if err != nil {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: cmdID,
		Desc:  desc,
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx >= len(m.Geometry.Nacelles) {
				return nil
			}
			fn(&m.Geometry.Nacelles[nIdx])
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(prevSnap.Geometry.Nacelles) && nIdx < len(m.Geometry.Nacelles) {
				cp, err := prevSnap.Clone()
				if err != nil {
					return err
				}
				m.Geometry.Nacelles[nIdx] = cp.Geometry.Nacelles[nIdx]
			}
			return nil
		},
	}
	if err := s.ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
	return true
}

func (s *Shell) setActiveNacelleLengthM(lengthM float64) bool {
	if math.IsNaN(lengthM) || math.IsInf(lengthM, 0) {
		return false
	}
	if lengthM < 0.01 {
		lengthM = 0.01
	} else if lengthM > 30.0 {
		lengthM = 30.0
	}
	return s.mutateNacelle("stk_nac_length", fmt.Sprintf("Set nacelle length %.3f m", lengthM), func(n *model.NacelleSpec) bool {
		n.Length = lengthM
		return true
	})
}

func currentPropellerParams(nac model.NacelleSpec) (diamM, pitchM float64, blades int, spinDiaM float64, cfg string) {
	diamM = math.Max(0.01, nac.MaxDia)
	pitchM = math.Max(0.005, 0.60*diamM)
	blades = 2
	spinDiaM = math.Max(0.001, nac.InletDia)
	cfg = component.PropConfigTractor
	if strings.EqualFold(strings.TrimSpace(nac.InletType), component.PropConfigPusher) {
		cfg = component.PropConfigPusher
	}
	if pspec, ok := component.PropellerSpecFromNacelle(nac); ok {
		diamM = pspec.DiameterM
		pitchM = pspec.PitchM
		blades = pspec.Blades
		if pspec.SpinnerDiaM > 0 {
			spinDiaM = pspec.SpinnerDiaM
		}
		if pspec.Config != "" {
			cfg = pspec.Config
		}
	}
	return diamM, pitchM, blades, spinDiaM, cfg
}

func (s *Shell) setActiveNacelleDiameterM(diamM float64) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil || math.IsNaN(diamM) || math.IsInf(diamM, 0) {
		return false
	}
	if diamM < 0.01 {
		diamM = 0.01
	} else if diamM > 15.0 {
		diamM = 15.0
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	nIdx := s.activeNacelleIndex(snap)
	if nIdx < 0 || nIdx >= len(snap.Geometry.Nacelles) {
		return false
	}
	nac := snap.Geometry.Nacelles[nIdx]
	if component.IsPropellerNacelle(nac) {
		_, pitchM, blades, _, cfg := currentPropellerParams(nac)
		spinDia := math.Max(0.001, 0.16*diamM)
		if pitchM < 0.005 {
			pitchM = math.Max(0.005, 0.60*diamM)
		}
		return s.ctrl.UpdatePropellerParams(nIdx, diamM, pitchM, blades, spinDia, cfg)
	}
	return s.mutateNacelle("stk_nac_dia", fmt.Sprintf("Set nacelle diameter %.3f m", diamM), func(n *model.NacelleSpec) bool {
		oldMax := n.MaxDia
		if oldMax < 1e-4 {
			n.MaxDia = diamM
			n.InletDia = diamM * 0.85
			n.ExitDia = diamM * 0.80
			return true
		}
		scale := diamM / oldMax
		n.MaxDia = diamM
		n.InletDia = math.Max(0.005, n.InletDia*scale)
		n.ExitDia = math.Max(0.005, n.ExitDia*scale)
		return true
	})
}

func (s *Shell) setActivePropPitchM(pitchM float64) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil || math.IsNaN(pitchM) || math.IsInf(pitchM, 0) {
		return false
	}
	if pitchM < 0.005 {
		pitchM = 0.005
	} else if pitchM > 10.0 {
		pitchM = 10.0
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	nIdx := s.activeNacelleIndex(snap)
	if nIdx < 0 || nIdx >= len(snap.Geometry.Nacelles) {
		return false
	}
	nac := snap.Geometry.Nacelles[nIdx]
	diamM, _, blades, spinDia, cfg := currentPropellerParams(nac)
	if diamM < 0.01 {
		diamM = 0.01
	}
	return s.ctrl.UpdatePropellerParams(nIdx, diamM, pitchM, blades, spinDia, cfg)
}

func (s *Shell) setActivePropBlades(blades int) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	if blades < 2 {
		blades = 2
	} else if blades > 8 {
		blades = 8
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	nIdx := s.activeNacelleIndex(snap)
	if nIdx < 0 || nIdx >= len(snap.Geometry.Nacelles) {
		return false
	}
	nac := snap.Geometry.Nacelles[nIdx]
	diamM, pitchM, _, spinDia, cfg := currentPropellerParams(nac)
	return s.ctrl.UpdatePropellerParams(nIdx, diamM, pitchM, blades, spinDia, cfg)
}

func (s *Shell) setActivePropConfig(cfg string) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	nIdx := s.activeNacelleIndex(snap)
	if nIdx < 0 || nIdx >= len(snap.Geometry.Nacelles) {
		return false
	}
	nac := snap.Geometry.Nacelles[nIdx]
	diamM, pitchM, blades, spinDia, _ := currentPropellerParams(nac)
	return s.ctrl.UpdatePropellerParams(nIdx, diamM, pitchM, blades, spinDia, cfg)
}

func (s *Shell) setActiveMassKg(kg float64) bool {
	if s == nil || s.ctrl == nil || math.IsNaN(kg) || math.IsInf(kg, 0) {
		return false
	}
	if kg < 0 {
		kg = 0
	}
	ac, hw := s.ctrl.ModelAndHardwareSnapshot()
	kind, idx, hwItem, _ := s.resolveSelectionTarget(ac, hw)
	switch kind {
	case partKindMassItem:
		if idx >= 0 && idx < len(ac.MassItems) {
			next := ac.MassItems[idx]
			next.MassKg = kg
			return s.ctrl.UpdateMassItem(idx, next)
		}
	case partKindHardware:
		if hwItem != nil {
			return s.ctrl.SetHardwareDryMass(hwItem.ID, kg)
		}
	}
	return false
}

func (s *Shell) setActiveMassOrHWPosAxis(axis int, valM float64) bool {
	if s == nil || s.ctrl == nil || math.IsNaN(valM) || math.IsInf(valM, 0) {
		return false
	}
	ac, hw := s.ctrl.ModelAndHardwareSnapshot()
	kind, idx, hwItem, _ := s.resolveSelectionTarget(ac, hw)
	setAxis := func(v *math3d.Vec3) {
		switch axis {
		case 0:
			v.X = valM
		case 1:
			v.Y = valM
		case 2:
			v.Z = valM
		}
	}
	switch kind {
	case partKindMassItem:
		if idx >= 0 && idx < len(ac.MassItems) {
			next := ac.MassItems[idx]
			setAxis(&next.CGCAD)
			return s.ctrl.UpdateMassItem(idx, next)
		}
	case partKindHardware:
		if hwItem != nil {
			targetID := hwItem.ID
			desc := fmt.Sprintf("Set %s position axis %d to %.3f m", hwItem.Name, axis, valM)
			return s.ctrl.CommitCombinedEditInteractive(nil, desc, func(layout *hardware.HardwareLayout) bool {
				for i := range layout.Items {
					if layout.Items[i].ID == targetID {
						setAxis(&layout.Items[i].PositionCAD)
						return true
					}
				}
				return false
			}) == nil
		}
	}
	return s.setSelectedPosAxis(axis, valM)
}

func (s *Shell) commitNumericField(field, raw string) bool {
	field = strings.ToLower(strings.TrimSpace(field))
	raw = strings.TrimSpace(raw)
	if field == "" || raw == "" {
		return false
	}
	switch field {
	case "span":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveWingSpanM(v)
	case "root_chord":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveWingRootChordM(v)
	case "tip_chord":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveWingTipChordM(v)
	case "sweep":
		v, err := parseAngleDeg(raw)
		if err != nil {
			return false
		}
		return s.setActiveWingSweepDeg(v)
	case "dihedral":
		v, err := parseAngleDeg(raw)
		if err != nil {
			return false
		}
		return s.setActiveWingDihedralDeg(v)
	case "twist":
		v, err := parseAngleDeg(raw)
		if err != nil {
			return false
		}
		return s.setActiveWingTwistDeg(v)
	case "incidence":
		v, err := parseAngleDeg(raw)
		if err != nil {
			return false
		}
		return s.setActiveWingIncidenceDeg(v)
	case "pos_x", "mass_pos_x":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveMassOrHWPosAxis(0, v)
	case "pos_y", "mass_pos_y":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveMassOrHWPosAxis(1, v)
	case "pos_z", "mass_pos_z":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveMassOrHWPosAxis(2, v)
	case "fus_length":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveFuselageLengthM(v)
	case "fus_front_cap_len":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveFuselageCapLength(false, v, false)
	case "fus_rear_cap_len":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveFuselageCapLength(true, v, false)
	case "nac_length":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveNacelleLengthM(v)
	case "nac_diameter":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveNacelleDiameterM(v)
	case "nac_pitch":
		v, err := parseLengthToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActivePropPitchM(v)
	case "mass_kg":
		v, err := parseMassToSI(raw, s.unitSys)
		if err != nil {
			return false
		}
		return s.setActiveMassKg(v)
	default:
		return false
	}
}
