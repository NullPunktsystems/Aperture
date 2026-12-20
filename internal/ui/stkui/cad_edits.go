package stkui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/cad"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func eventFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return 0, false
		}
		return float64(x), true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, false
		}
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

// activeWingIndex returns the index of the currently selected wing, or 0 (main wing)
// if a fuselage/nothing is selected and at least one wing exists.
func (s *Shell) activeWingIndex(m *model.AircraftModel) int {
	if m == nil || len(m.Geometry.Wings) == 0 {
		return -1
	}
	if s.ctrl != nil && s.ctrl.SelectedComp > 0 {
		nFus := len(m.Geometry.Fuselages)
		idx := int(s.ctrl.SelectedComp) - nFus - 1
		if idx >= 0 && idx < len(m.Geometry.Wings) {
			return idx
		}
	}
	return 0
}

func (s *Shell) mutateWing(cmdID, desc string, fn func(w *model.WingSpec) bool) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	wIdx := s.activeWingIndex(snap)
	if wIdx < 0 || wIdx >= len(snap.Geometry.Wings) {
		return false
	}
	prevSnap, err := snap.Clone()
	if err != nil {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: cmdID,
		Desc:  desc,
		DoFn: func(m *model.AircraftModel) error {
			if wIdx >= len(m.Geometry.Wings) {
				return nil
			}
			fn(&m.Geometry.Wings[wIdx])
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(prevSnap.Geometry.Wings) && wIdx < len(m.Geometry.Wings) {
				cp, err := prevSnap.Clone()
				if err != nil {
					return err
				}
				m.Geometry.Wings[wIdx] = cp.Geometry.Wings[wIdx]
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

func (s *Shell) setActiveWingSpanM(spanM float64) bool {
	if math.IsNaN(spanM) || math.IsInf(spanM, 0) {
		return false
	}
	if spanM < 0.01 {
		spanM = 0.01
	} else if spanM > 120.0 {
		spanM = 120.0
	}
	return s.mutateWing("stk_wing_span", fmt.Sprintf("Set wingspan %.3f m", spanM), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		targetHalf := spanM
		if w.Symmetric {
			targetHalf = spanM * 0.5
		}
		curHalf := math.Abs(w.Sections[len(w.Sections)-1].SpanY)
		if curHalf < 1e-5 {
			curHalf = 1.0
		}
		scale := targetHalf / curHalf
		for i := range w.Sections {
			if i == 0 && w.Sections[i].SpanY == 0 {
				continue
			}
			w.Sections[i].SpanY *= scale
		}
		return true
	})
}

func (s *Shell) setActiveWingRootChordM(chordM float64) bool {
	if math.IsNaN(chordM) || math.IsInf(chordM, 0) {
		return false
	}
	if chordM < 0.005 {
		chordM = 0.005
	} else if chordM > 30.0 {
		chordM = 30.0
	}
	return s.mutateWing("stk_wing_root_chord", fmt.Sprintf("Set root chord %.3f m", chordM), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		oldRoot := w.Sections[0].Chord
		if oldRoot < 1e-5 {
			oldRoot = 1.0
		}
		taper := w.Sections[len(w.Sections)-1].Chord / oldRoot
		w.Sections[0].Chord = chordM
		if len(w.Sections) > 2 {
			for i := 1; i < len(w.Sections)-1; i++ {
				frac := float64(i) / float64(len(w.Sections)-1)
				w.Sections[i].Chord = math.Max(0.005, chordM*(1.0-frac*(1.0-taper)))
			}
		}
		w.Sections[len(w.Sections)-1].Chord = math.Max(0.005, chordM*taper)
		return true
	})
}

func (s *Shell) setActiveWingTaperPct(taperPct float64) bool {
	taper := math.Max(0.05, math.Min(1.5, taperPct/100.0))
	return s.mutateWing("stk_wing_taper", fmt.Sprintf("Set taper ratio %.2f", taper), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		rootC := w.Sections[0].Chord
		if rootC < 0.005 {
			rootC = 0.1
		}
		for i := 1; i < len(w.Sections); i++ {
			frac := float64(i) / float64(len(w.Sections)-1)
			w.Sections[i].Chord = math.Max(0.005, rootC*(1.0-frac*(1.0-taper)))
		}
		return true
	})
}

func (s *Shell) setActiveWingSweepDeg(deg float64) bool {
	deg = math.Max(-20, math.Min(65, deg))
	rad := deg * math.Pi / 180.0
	return s.mutateWing("stk_wing_sweep", fmt.Sprintf("Set LE sweep %.1f deg", deg), func(w *model.WingSpec) bool {
		for i := range w.Sections {
			w.Sections[i].SweepRad = rad
		}
		return true
	})
}

func (s *Shell) setActiveWingDihedralDeg(deg float64) bool {
	deg = math.Max(-15, math.Min(25, deg))
	rad := deg * math.Pi / 180.0
	return s.mutateWing("stk_wing_dihedral", fmt.Sprintf("Set dihedral %.1f deg", deg), func(w *model.WingSpec) bool {
		for i := range w.Sections {
			w.Sections[i].Dihedral = rad
		}
		return true
	})
}

func (s *Shell) setSelectedPosAxis(axis int, valM float64) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	prevSnap, err := snap.Clone()
	if err != nil {
		return false
	}
	sel := int(s.ctrl.SelectedComp)
	nFus := len(snap.Geometry.Fuselages)
	nWing := len(snap.Geometry.Wings)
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
	cmd := &model.FuncCommand{
		CmdID: "stk_set_pos",
		Desc:  fmt.Sprintf("Set position axis %d to %.2f m", axis, valM),
		DoFn: func(m *model.AircraftModel) error {
			if sel >= 1 && sel <= nFus && sel-1 < len(m.Geometry.Fuselages) {
				setAxis(&m.Geometry.Fuselages[sel-1].OriginCAD)
				return nil
			}
			wIdx := sel - nFus - 1
			if sel > nFus && wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
				setAxis(&m.Geometry.Wings[wIdx].OriginCAD)
				return nil
			}
			nIdx := sel - nFus - nWing - 1
			if sel > nFus+nWing && nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
				setAxis(&m.Geometry.Nacelles[nIdx].OriginCAD)
				return nil
			}
			if len(m.Geometry.Wings) > 0 {
				setAxis(&m.Geometry.Wings[0].OriginCAD)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			cp, err := prevSnap.Clone()
			if err != nil {
				return err
			}
			m.Geometry = cp.Geometry
			return nil
		},
	}
	if err := s.ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
	return true
}

func (s *Shell) setActiveWingAirfoil(afType, code string, thickMax, _ float64) bool {
	return s.mutateWing("stk_wing_airfoil", "Set airfoil "+strings.ToUpper(afType)+" "+code, func(w *model.WingSpec) bool {
		for i := range w.Sections {
			w.Sections[i].Airfoil.Type = afType
			w.Sections[i].Airfoil.Code = code
			if thickMax > 0 {
				w.Sections[i].Airfoil.ThickMax = thickMax
			}
		}
		return true
	})
}

func (s *Shell) setActiveWingAirfoilThicknessPct(pct float64) bool {
	t := math.Max(0.04, math.Min(0.24, pct/100.0))
	tInt := int(math.Round(t * 100.0))
	return s.mutateWing("stk_airfoil_thick", fmt.Sprintf("Set airfoil thickness %d%%", tInt), func(w *model.WingSpec) bool {
		for i := range w.Sections {
			w.Sections[i].Airfoil.ThickMax = t
			if w.Sections[i].Airfoil.Type == "naca4" && len(w.Sections[i].Airfoil.Code) == 4 {
				w.Sections[i].Airfoil.Code = w.Sections[i].Airfoil.Code[:2] + fmt.Sprintf("%02d", tInt)
			}
		}
		return true
	})
}

func (s *Shell) setActiveWingAirfoilCamberPct(pct float64) bool {
	cDigit := int(math.Round(math.Max(0, math.Min(8, pct))))
	return s.mutateWing("stk_airfoil_camber", fmt.Sprintf("Set airfoil camber %d%%", cDigit), func(w *model.WingSpec) bool {
		for i := range w.Sections {
			tInt := int(math.Round(w.Sections[i].Airfoil.ThickMax * 100.0))
			if tInt < 4 || tInt > 24 {
				tInt = 12
			}
			w.Sections[i].Airfoil.Type = "naca4"
			w.Sections[i].Airfoil.Code = fmt.Sprintf("%d4%02d", cDigit, tInt)
		}
		return true
	})
}

func (s *Shell) setAircraftFCSArchitecture(arch, desc string) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	prevArch := snap.FCS.Architecture
	if prevArch == arch {
		return true
	}
	cmd := &model.FuncCommand{
		CmdID: "stk_set_fcs_arch",
		Desc:  desc,
		DoFn: func(m *model.AircraftModel) error {
			m.FCS.Architecture = arch
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.FCS.Architecture = prevArch
			return nil
		},
	}
	return s.ctrl.CommitEditInteractive(cmd) == nil
}

func (s *Shell) applyPaintSwatch(name, matID string, accent color.RGBA) {
	if s == nil || s.ctrl == nil {
		return
	}
	s.ctrl.ApplyLiveryWithUndo("Paint: "+name, func(dst *livery.LiverySpec) {
		if dst.Name == "" {
			def := livery.DefaultForAircraft(s.ctrl.ActiveModelSnapshot())
			*dst = def.Clone()
		}
		dst.Name = name
		dst.AccentColor = accent
		if dst.ComponentMaterials == nil {
			dst.ComponentMaterials = make(map[string]string)
		}
		if matID != "" {
			dst.ComponentMaterials["fuselage"] = matID
			dst.ComponentMaterials["main_wing"] = matID
		}
	})
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
	s.statusHint = "Paint: " + name
}

func (s *Shell) commitGizmoTransform(mode string, axis int, delta float64) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil || math.Abs(delta) < 1e-6 {
		return false
	}
	snap := s.ctrl.Store.Snapshot()
	if snap == nil {
		return false
	}
	comps, hws := s.ctrl.SelectedSnapshots()
	if len(comps) == 0 && len(hws) == 0 {
		return false
	}
	hwSet := make(map[string]bool, len(hws))
	for _, id := range hws {
		if id != "" {
			hwSet[id] = true
		}
	}
	nFus := len(snap.Geometry.Fuselages)
	nWing := len(snap.Geometry.Wings)

	var (
		cmd   model.Command
		hwMut func(*hardware.HardwareLayout) bool
		desc  string
	)

	switch mode {
	case "rotate":
		var rotDelta math3d.Vec3
		switch axis {
		case 0:
			rotDelta.X = delta
		case 1:
			rotDelta.Y = delta
		case 2:
			rotDelta.Z = delta
		}
		desc = fmt.Sprintf("Rotate selected (%.1f, %.1f, %.1f) deg", rotDelta.X, rotDelta.Y, rotDelta.Z)
		if len(comps) > 0 {
			prevSnap, err := snap.Clone()
			if err != nil {
				return false
			}
			cmd = &model.FuncCommand{
				CmdID: "stk_gizmo_rotate",
				Desc:  desc,
				DoFn: func(m *model.AircraftModel) error {
					for _, cid := range comps {
						sel := int(cid)
						if sel >= 1 && sel <= nFus && sel-1 < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[sel-1].RotationDeg = m.Geometry.Fuselages[sel-1].RotationDeg.Add(rotDelta)
						} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
							m.Geometry.Wings[wIdx].RotationDeg = m.Geometry.Wings[wIdx].RotationDeg.Add(rotDelta)
						} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
							m.Geometry.Nacelles[nIdx].RotationDeg = m.Geometry.Nacelles[nIdx].RotationDeg.Add(rotDelta)
						}
					}
					return nil
				},
				UndoFn: func(m *model.AircraftModel) error {
					cp, err := prevSnap.Clone()
					if err != nil {
						return err
					}
					m.Geometry = cp.Geometry
					return nil
				},
			}
		}
		if len(hwSet) > 0 {
			hwMut = func(layout *hardware.HardwareLayout) bool {
				changed := false
				for i := range layout.Items {
					if hwSet[layout.Items[i].ID] {
						layout.Items[i].RotationDeg = layout.Items[i].RotationDeg.Add(rotDelta)
						changed = true
					}
				}
				return changed
			}
		}

	case "scale":
		factor := math.Max(0.25, math.Min(4.0, 1.0+delta))
		desc = fmt.Sprintf("Scale selected %.2fx", factor)
		if len(comps) > 0 {
			prevSnap, err := snap.Clone()
			if err != nil {
				return false
			}
			cmd = &model.FuncCommand{
				CmdID: "stk_gizmo_scale",
				Desc:  desc,
				DoFn: func(m *model.AircraftModel) error {
					for _, cid := range comps {
						sel := int(cid)
						if sel >= 1 && sel <= nFus && sel-1 < len(m.Geometry.Fuselages) {
							f := &m.Geometry.Fuselages[sel-1]
							for i := range f.Sections {
								switch axis {
								case 0:
									f.Sections[i].StationX *= factor
								case 1:
									f.Sections[i].Width = math.Max(0.08, f.Sections[i].Width*factor)
								case 2:
									f.Sections[i].Height = math.Max(0.08, f.Sections[i].Height*factor)
								}
							}
						} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
							w := &m.Geometry.Wings[wIdx]
							for i := range w.Sections {
								switch axis {
								case 0:
									w.Sections[i].Chord = math.Max(0.08, w.Sections[i].Chord*factor)
								case 1:
									w.Sections[i].SpanY *= factor
								case 2:
									w.Sections[i].Airfoil.ThickMax = math.Max(0.03, math.Min(0.30, w.Sections[i].Airfoil.ThickMax*factor))
								}
							}
						} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
							n := &m.Geometry.Nacelles[nIdx]
							switch axis {
							case 0:
								n.Length = math.Max(0.05, n.Length*factor)
							default:
								n.InletDia = math.Max(0.03, n.InletDia*factor)
								n.MaxDia = math.Max(0.04, n.MaxDia*factor)
								n.ExitDia = math.Max(0.03, n.ExitDia*factor)
							}
						}
					}
					return nil
				},
				UndoFn: func(m *model.AircraftModel) error {
					cp, err := prevSnap.Clone()
					if err != nil {
						return err
					}
					m.Geometry = cp.Geometry
					return nil
				},
			}
		}
		if len(hwSet) > 0 {
			hwMut = func(layout *hardware.HardwareLayout) bool {
				changed := false
				for i := range layout.Items {
					if hwSet[layout.Items[i].ID] {
						switch axis {
						case 0:
							layout.Items[i].LengthM = math.Max(0.02, layout.Items[i].LengthM*factor)
						case 1:
							layout.Items[i].WidthM = math.Max(0.02, layout.Items[i].WidthM*factor)
						case 2:
							layout.Items[i].HeightM = math.Max(0.02, layout.Items[i].HeightM*factor)
						}
						changed = true
					}
				}
				return changed
			}
		}

	default: // "move"
		var vec math3d.Vec3
		switch axis {
		case 0:
			vec.X = delta
		case 1:
			vec.Y = delta
		case 2:
			vec.Z = delta
		}
		desc = fmt.Sprintf("Move selected (%.2f, %.2f, %.2f) m", vec.X, vec.Y, vec.Z)
		if len(comps) > 0 {
			prevSnap, err := snap.Clone()
			if err != nil {
				return false
			}
			cmd = &model.FuncCommand{
				CmdID: "stk_gizmo_move",
				Desc:  desc,
				DoFn: func(m *model.AircraftModel) error {
					for _, cid := range comps {
						sel := int(cid)
						if sel >= 1 && sel <= nFus && sel-1 < len(m.Geometry.Fuselages) {
							m.Geometry.Fuselages[sel-1].OriginCAD = m.Geometry.Fuselages[sel-1].OriginCAD.Add(vec)
						} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
							m.Geometry.Wings[wIdx].OriginCAD = m.Geometry.Wings[wIdx].OriginCAD.Add(vec)
						} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
							m.Geometry.Nacelles[nIdx].OriginCAD = m.Geometry.Nacelles[nIdx].OriginCAD.Add(vec)
						}
					}
					return nil
				},
				UndoFn: func(m *model.AircraftModel) error {
					cp, err := prevSnap.Clone()
					if err != nil {
						return err
					}
					m.Geometry = cp.Geometry
					return nil
				},
			}
		}
		if len(hwSet) > 0 {
			hwMut = func(layout *hardware.HardwareLayout) bool {
				changed := false
				for i := range layout.Items {
					if hwSet[layout.Items[i].ID] {
						layout.Items[i].PositionCAD = layout.Items[i].PositionCAD.Add(vec)
						changed = true
					}
				}
				return changed
			}
		}
	}

	s.ctrl.ClearPreview()
	if err := s.ctrl.CommitCombinedEditInteractive(cmd, desc, hwMut); err != nil {
		return false
	}
	s.ctrl.MarkDirty(uiapp.DirtyCamera)
	return true
}

func (s *Shell) exportSTEPNow() {
	if s == nil || s.ctrl == nil {
		return
	}
	outDir := filepath.Join(os.TempDir(), "aperture-exports")
	_ = os.MkdirAll(outDir, 0o750)
	name := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s.ctrl.ActiveAircraftShortName())), " ", "_")
	if name == "" {
		name = "aircraft"
	}
	outPath := filepath.Join(outDir, name+".step")
	s.statusHint = "Exporting STEP..."
	s.ctrl.ExportSTEPExtendedAsync(context.Background(), outPath, cad.STEPExportOptions{}, true, func(err error) {
		if err != nil {
			s.setAsyncStatusHint("STEP export failed")
		} else {
			s.setAsyncStatusHint("Exported " + filepath.Base(outPath))
		}
	})
}

func (s *Shell) setAsyncStatusHint(msg string) {
	if s == nil {
		return
	}
	s.asyncHintMu.Lock()
	s.pendingHint = msg
	s.hasPendingHint = true
	s.asyncHintMu.Unlock()
	if app := s.liveApp.Load(); app != nil {
		app.Invalidate()
	}
}

func (s *Shell) needsContinuousRedraw() bool {
	if s == nil {
		return false
	}
	s.asyncHintMu.Lock()
	hasHint := s.hasPendingHint
	s.asyncHintMu.Unlock()
	if hasHint {
		return true
	}
	if s.ctrl != nil {
		if s.ctrl.LiveFlyActive {
			return true
		}
		if s.ctrl.EvoSnapshot().Running {
			return true
		}
	}
	return false
}
