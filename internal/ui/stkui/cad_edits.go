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
	if err := s.ctrl.CommitEdit(cmd); err != nil {
		return false
	}
	s.ctrl.RebuildScene()
	s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtySceneAero | uiapp.DirtyCamera | uiapp.DirtyLayout)
	return true
}

func (s *Shell) setActiveWingSpanM(spanM float64) bool {
	if spanM < 1.0 {
		spanM = 1.0
	} else if spanM > 80.0 {
		spanM = 80.0
	}
	return s.mutateWing("stk_wing_span", fmt.Sprintf("Set wingspan %.2f m", spanM), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		targetHalf := spanM
		if w.Symmetric {
			targetHalf = spanM * 0.5
		}
		curHalf := math.Abs(w.Sections[len(w.Sections)-1].SpanY)
		if curHalf < 1e-4 {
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
	if chordM < 0.2 {
		chordM = 0.2
	} else if chordM > 15.0 {
		chordM = 15.0
	}
	return s.mutateWing("stk_wing_root_chord", fmt.Sprintf("Set root chord %.2f m", chordM), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		oldRoot := w.Sections[0].Chord
		if oldRoot < 1e-4 {
			oldRoot = 1.0
		}
		taper := w.Sections[len(w.Sections)-1].Chord / oldRoot
		w.Sections[0].Chord = chordM
		if len(w.Sections) > 2 {
			for i := 1; i < len(w.Sections)-1; i++ {
				frac := float64(i) / float64(len(w.Sections)-1)
				w.Sections[i].Chord = chordM * (1.0 - frac*(1.0-taper))
			}
		}
		w.Sections[len(w.Sections)-1].Chord = math.Max(0.1, chordM*taper)
		return true
	})
}

func (s *Shell) setActiveWingTaperPct(taperPct float64) bool {
	taper := math.Max(0.10, math.Min(1.0, taperPct/100.0))
	return s.mutateWing("stk_wing_taper", fmt.Sprintf("Set taper ratio %.2f", taper), func(w *model.WingSpec) bool {
		if len(w.Sections) < 2 {
			return false
		}
		rootC := w.Sections[0].Chord
		if rootC < 0.1 {
			rootC = 1.0
		}
		for i := 1; i < len(w.Sections); i++ {
			frac := float64(i) / float64(len(w.Sections)-1)
			w.Sections[i].Chord = math.Max(0.1, rootC*(1.0-frac*(1.0-taper)))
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
	if err := s.ctrl.CommitEdit(cmd); err != nil {
		return false
	}
	s.ctrl.RebuildScene()
	s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera | uiapp.DirtyLayout)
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

func (s *Shell) applyPaintSwatch(name, matID string, accent color.RGBA) {
	if s == nil || s.ctrl == nil {
		return
	}
	if s.ctrl.ActiveLivery == nil {
		liv := livery.DefaultForAircraft(s.ctrl.ActiveModelSnapshot())
		s.ctrl.ActiveLivery = &liv
	}
	cp := s.ctrl.ActiveLivery.Clone()
	cp.Name = name
	cp.AccentColor = accent
	if cp.ComponentMaterials == nil {
		cp.ComponentMaterials = make(map[string]string)
	}
	if matID != "" {
		cp.ComponentMaterials["fuselage"] = matID
		cp.ComponentMaterials["main_wing"] = matID
	}
	s.ctrl.ActiveLivery = &cp
	s.ctrl.RebuildScene()
	s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera | uiapp.DirtyLayout)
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
		nFus := len(snap.Geometry.Fuselages)
		nWing := len(snap.Geometry.Wings)
		changed := false
		for _, cid := range comps {
			sel := int(cid)
			if sel >= 1 && sel <= nFus {
				cur := snap.Geometry.Fuselages[sel-1].RotationDeg
				if s.ctrl.SetFuselageRotation(sel-1, cur.Add(rotDelta)) {
					changed = true
				}
			} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
				cur := snap.Geometry.Wings[wIdx].RotationDeg
				if s.ctrl.SetWingRotation(wIdx, cur.Add(rotDelta)) {
					changed = true
				}
			} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < len(snap.Geometry.Nacelles) {
				cur := snap.Geometry.Nacelles[nIdx].RotationDeg
				if s.ctrl.SetNacelleRotation(nIdx, cur.Add(rotDelta)) {
					changed = true
				}
			}
		}
		return changed

	case "scale":
		factor := math.Max(0.25, math.Min(4.0, 1.0+delta))
		prevSnap, err := snap.Clone()
		if err != nil {
			return false
		}
		nFus := len(snap.Geometry.Fuselages)
		cmd := &model.FuncCommand{
			CmdID: "stk_gizmo_scale",
			Desc:  fmt.Sprintf("Scale selected %.2fx", factor),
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
		if err := s.ctrl.CommitEdit(cmd); err != nil {
			return false
		}
		s.ctrl.RebuildScene()
		s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera | uiapp.DirtyLayout)
		return true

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
		prevSnap, err := snap.Clone()
		if err != nil {
			return false
		}
		nFus := len(snap.Geometry.Fuselages)
		nWing := len(snap.Geometry.Wings)
		cmd := &model.FuncCommand{
			CmdID: "stk_gizmo_move",
			Desc:  fmt.Sprintf("Move selected (%.2f, %.2f, %.2f) m", vec.X, vec.Y, vec.Z),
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
		s.ctrl.ClearPreview()
		if err := s.ctrl.CommitEdit(cmd); err != nil {
			return false
		}
		s.ctrl.RebuildScene()
		s.ctrl.MarkDirty(uiapp.DirtySceneGeom | uiapp.DirtyCamera | uiapp.DirtyLayout)
		return true
	}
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
			s.statusHint = "STEP export failed"
		} else {
			s.statusHint = "Exported " + filepath.Base(outPath)
		}
		s.syncState()
	})
}
