package main

import (
	"fmt"
	"math"
	"sync"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type componentClipboard struct {
	mu         sync.Mutex
	fuselages  []model.FuselageSpec
	wings      []model.WingSpec
	nacelles   []model.NacelleSpec
	hardware   []hardware.HardwareItem
	pasteCount int
}

func cloneFuselageDeep(src model.FuselageSpec) model.FuselageSpec {
	dst := src
	if len(src.Sections) > 0 {
		dst.Sections = make([]model.FuselageSection, len(src.Sections))
		for i, sec := range src.Sections {
			sCopy := sec
			if len(sec.ContourYZ) > 0 {
				sCopy.ContourYZ = append([][2]float64(nil), sec.ContourYZ...)
			}
			if len(sec.VertexMeta) > 0 {
				sCopy.VertexMeta = append([]model.ContourVertexMeta(nil), sec.VertexMeta...)
			}
			dst.Sections[i] = sCopy
		}
	}
	return dst
}

func cloneWingDeep(src model.WingSpec) model.WingSpec {
	dst := src
	if len(src.Sections) > 0 {
		dst.Sections = make([]model.WingSection, len(src.Sections))
		for i, sec := range src.Sections {
			sCopy := sec
			if len(sec.Airfoil.UpperCST) > 0 {
				sCopy.Airfoil.UpperCST = append([]float64(nil), sec.Airfoil.UpperCST...)
			}
			if len(sec.Airfoil.LowerCST) > 0 {
				sCopy.Airfoil.LowerCST = append([]float64(nil), sec.Airfoil.LowerCST...)
			}
			dst.Sections[i] = sCopy
		}
	}
	return dst
}

// CopySelectedToClipboard snapshots all selected fuselages, wings, nacelles, and
// hardware items into the shell clipboard.
func (s *ideShell) CopySelectedToClipboard() bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	comps, hws := s.ctrl.SelectedSnapshots()
	if len(comps) == 0 && len(hws) == 0 {
		s.ctrl.LogConsole("EDIT", "Copy: select one or more components or hardware items first")
		return false
	}
	m, hw := s.ctrl.ModelAndHardwareSnapshot()

	var fCopied []model.FuselageSpec
	var wCopied []model.WingSpec
	var nCopied []model.NacelleSpec
	var hwCopied []hardware.HardwareItem

	if m != nil {
		nFus := len(m.Geometry.Fuselages)
		nWings := len(m.Geometry.Wings)
		for _, cid := range comps {
			idx := int(cid)
			if idx >= 1 && idx <= nFus {
				fCopied = append(fCopied, cloneFuselageDeep(m.Geometry.Fuselages[idx-1]))
			} else if wIdx := idx - nFus - 1; wIdx >= 0 && wIdx < nWings {
				wCopied = append(wCopied, cloneWingDeep(m.Geometry.Wings[wIdx]))
			} else if nIdx := idx - nFus - nWings - 1; nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
				nCopied = append(nCopied, m.Geometry.Nacelles[nIdx])
			}
		}
	}
	if hw != nil {
		for _, id := range hws {
			if it := hw.Find(id); it != nil {
				hwCopied = append(hwCopied, *it)
			}
		}
	}

	total := len(fCopied) + len(wCopied) + len(nCopied) + len(hwCopied)
	if total == 0 {
		return false
	}

	s.clipboard.mu.Lock()
	s.clipboard.fuselages = fCopied
	s.clipboard.wings = wCopied
	s.clipboard.nacelles = nCopied
	s.clipboard.hardware = hwCopied
	s.clipboard.pasteCount = 0
	s.clipboard.mu.Unlock()

	s.ctrl.LogConsole("EDIT", "Copied %d item(s) to clipboard", total)
	return true
}

// PasteFromClipboard pastes copied components and hardware items with smart
// positional offsets and unique IDs/names in a single Undo-safe transaction.
func (s *ideShell) PasteFromClipboard() bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	s.clipboard.mu.Lock()
	if len(s.clipboard.fuselages) == 0 && len(s.clipboard.wings) == 0 && len(s.clipboard.nacelles) == 0 && len(s.clipboard.hardware) == 0 {
		s.clipboard.mu.Unlock()
		s.ctrl.LogConsole("EDIT", "Paste: clipboard is empty")
		return false
	}
	s.clipboard.pasteCount++
	pasteNum := s.clipboard.pasteCount
	fSrc := make([]model.FuselageSpec, len(s.clipboard.fuselages))
	for i, f := range s.clipboard.fuselages {
		fSrc[i] = cloneFuselageDeep(f)
	}
	wSrc := make([]model.WingSpec, len(s.clipboard.wings))
	for i, w := range s.clipboard.wings {
		wSrc[i] = cloneWingDeep(w)
	}
	nSrc := append([]model.NacelleSpec(nil), s.clipboard.nacelles...)
	hwSrc := append([]hardware.HardwareItem(nil), s.clipboard.hardware...)
	s.clipboard.mu.Unlock()

	cur, curHW := s.ctrl.ModelAndHardwareSnapshot()
	if cur == nil {
		return false
	}

	offset := math3d.Vec3{X: 0.5 * float64(pasteNum)}
	usedFusIDs := make(map[string]struct{}, len(cur.Geometry.Fuselages))
	for _, f := range cur.Geometry.Fuselages {
		usedFusIDs[f.ID] = struct{}{}
	}
	usedWingIDs := make(map[string]struct{}, len(cur.Geometry.Wings))
	for _, w := range cur.Geometry.Wings {
		usedWingIDs[w.ID] = struct{}{}
	}
	usedNacIDs := make(map[string]struct{}, len(cur.Geometry.Nacelles))
	for _, n := range cur.Geometry.Nacelles {
		usedNacIDs[n.ID] = struct{}{}
	}
	usedHWIDs := make(map[string]struct{})
	if curHW != nil {
		for _, it := range curHW.Items {
			usedHWIDs[it.ID] = struct{}{}
		}
	}

	uniqueID := func(used map[string]struct{}, base string) string {
		if base == "" {
			base = "item"
		}
		for n := pasteNum; ; n++ {
			cand := fmt.Sprintf("%s_copy_%d", base, n)
			if _, exists := used[cand]; !exists {
				used[cand] = struct{}{}
				return cand
			}
		}
	}

	newFus := make([]model.FuselageSpec, 0, len(fSrc))
	for _, f := range fSrc {
		f.ID = uniqueID(usedFusIDs, f.ID)
		f.Name = fmt.Sprintf("%s Copy %d", f.Name, pasteNum)
		f.OriginCAD = f.OriginCAD.Add(offset)
		newFus = append(newFus, f)
	}
	newWings := make([]model.WingSpec, 0, len(wSrc))
	for _, w := range wSrc {
		w.ID = uniqueID(usedWingIDs, w.ID)
		w.Name = fmt.Sprintf("%s Copy %d", w.Name, pasteNum)
		w.OriginCAD = w.OriginCAD.Add(offset)
		newWings = append(newWings, w)
	}
	newNacs := make([]model.NacelleSpec, 0, len(nSrc))
	for _, n := range nSrc {
		n.ID = uniqueID(usedNacIDs, n.ID)
		n.Name = fmt.Sprintf("%s Copy %d", n.Name, pasteNum)
		n.OriginCAD = n.OriginCAD.Add(offset)
		newNacs = append(newNacs, n)
	}
	newHW := make([]hardware.HardwareItem, 0, len(hwSrc))
	newHWIDs := make([]string, 0, len(hwSrc))
	for _, it := range hwSrc {
		it.ID = uniqueID(usedHWIDs, it.ID)
		it.Name = fmt.Sprintf("%s Copy %d", it.Name, pasteNum)
		it.PositionCAD = it.PositionCAD.Add(offset)
		newHW = append(newHW, it)
		newHWIDs = append(newHWIDs, it.ID)
	}

	prevFusLen := len(cur.Geometry.Fuselages)
	prevWingLen := len(cur.Geometry.Wings)
	prevNacLen := len(cur.Geometry.Nacelles)
	total := len(newFus) + len(newWings) + len(newNacs) + len(newHW)
	desc := fmt.Sprintf("Paste %d item(s)", total)

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("paste-clipboard-%d", pasteNum),
		Desc:  desc,
		Paths: []string{"geometry", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			for _, f := range newFus {
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageDeep(f))
			}
			for _, w := range newWings {
				m.Geometry.Wings = append(m.Geometry.Wings, cloneWingDeep(w))
			}
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, newNacs...)
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if prevFusLen <= len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:prevFusLen]
			}
			if prevWingLen <= len(m.Geometry.Wings) {
				m.Geometry.Wings = m.Geometry.Wings[:prevWingLen]
			}
			if prevNacLen <= len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles = m.Geometry.Nacelles[:prevNacLen]
			}
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
	}

	var err error
	if len(newHW) > 0 {
		err = s.ctrl.CommitCombinedEditInteractive(cmd, desc, func(hl *hardware.HardwareLayout) bool {
			if hl == nil {
				return false
			}
			hl.Items = append(hl.Items, newHW...)
			return true
		})
	} else {
		err = s.ctrl.CommitEditInteractive(cmd)
	}
	if err != nil {
		return false
	}

	after := s.ctrl.Store.Snapshot()
	var newCompIDs []uint32
	if after != nil {
		for i := prevFusLen; i < len(after.Geometry.Fuselages); i++ {
			newCompIDs = append(newCompIDs, uint32(i+1))
		}
		nFusAfter := len(after.Geometry.Fuselages)
		for i := prevWingLen; i < len(after.Geometry.Wings); i++ {
			newCompIDs = append(newCompIDs, uint32(nFusAfter+i+1))
		}
		nWingsAfter := len(after.Geometry.Wings)
		for i := prevNacLen; i < len(after.Geometry.Nacelles); i++ {
			newCompIDs = append(newCompIDs, uint32(nFusAfter+nWingsAfter+i+1))
		}
	}
	if len(newCompIDs)+len(newHWIDs) > 1 {
		s.ctrl.SetMultiSelection(newCompIDs, newHWIDs, false, true)
	} else if len(newCompIDs) == 1 {
		s.ctrl.SetSelection(newCompIDs[0], "", true)
	} else if len(newHWIDs) == 1 {
		s.ctrl.SetSelection(0, newHWIDs[0], true)
	}

	s.ctrl.LogConsole("EDIT", "Pasted %d item(s)", total)
	return true
}

// addMultiBodyPreset inserts one of the Wave 15 multi-body airframe presets
// ("pylon", "pod", "twin_boom", "biplane", "tandem_wing") as a single Undo edit.
func (s *ideShell) addMultiBodyPreset(kind string) bool {
	if s == nil || s.ctrl == nil || s.ctrl.Store == nil {
		return false
	}
	cur := s.ctrl.Store.Snapshot()
	if cur == nil {
		return false
	}
	prevFus := len(cur.Geometry.Fuselages)
	prevWings := len(cur.Geometry.Wings)

	var addFus []model.FuselageSpec
	var addWings []model.WingSpec
	var desc string

	afSym := model.AirfoilSpec{Type: "naca4", Code: "0012"}
	afLift := model.AirfoilSpec{Type: "naca4", Code: "2412"}

	switch kind {
	case "pylon":
		desc = "Add Under-Wing Pylon"
		addWings = []model.WingSpec{{
			ID:        fmt.Sprintf("pylon_%d", prevWings+1),
			Name:      "Under-Wing Pylon",
			Role:      "pylon",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 1.2, Y: 1.1, Z: -0.05},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.55, Dihedral: -math.Pi / 2, Airfoil: afSym},
				{SpanY: 0.32, Chord: 0.42, SweepRad: 12.0 * math.Pi / 180.0, Dihedral: -math.Pi / 2, Airfoil: afSym},
			},
		}}
	case "pod":
		desc = "Add External Sensor Pod"
		addFus = []model.FuselageSpec{{
			ID:        fmt.Sprintf("pod_%d", prevFus+1),
			Name:      "External Equipment Pod",
			Role:      "nacelle",
			OriginCAD: math3d.Vec3{X: 1.0, Y: 1.1, Z: -0.42},
			Sections: []model.FuselageSection{
				{StationX: 0.00, Width: 0.02, Height: 0.02, Shape: "ellipse"},
				{StationX: 0.18, Width: 0.24, Height: 0.24, Shape: "ellipse"},
				{StationX: 1.10, Width: 0.24, Height: 0.24, Shape: "ellipse"},
				{StationX: 1.45, Width: 0.04, Height: 0.04, Shape: "ellipse"},
			},
		}}
	case "twin_boom":
		desc = "Add Twin-Boom Tail Assembly"
		boomSecs := []model.FuselageSection{
			{StationX: 0.00, Width: 0.08, Height: 0.08, Shape: "ellipse"},
			{StationX: 1.60, Width: 0.06, Height: 0.06, Shape: "ellipse"},
		}
		addFus = []model.FuselageSpec{
			{
				ID:        fmt.Sprintf("boom_port_%d", prevFus+1),
				Name:      "Port Tail Boom",
				Role:      "boom",
				OriginCAD: math3d.Vec3{X: 0.65, Y: -0.75, Z: 0.02},
				Sections:  append([]model.FuselageSection(nil), boomSecs...),
			},
			{
				ID:        fmt.Sprintf("boom_stbd_%d", prevFus+2),
				Name:      "Starboard Tail Boom",
				Role:      "boom",
				OriginCAD: math3d.Vec3{X: 0.65, Y: 0.75, Z: 0.02},
				Sections:  append([]model.FuselageSection(nil), boomSecs...),
			},
		}
		addWings = []model.WingSpec{{
			ID:        fmt.Sprintf("boom_hstab_%d", prevWings+1),
			Name:      "Twin-Boom Horizontal Tail",
			Role:      "hstab",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 2.05, Y: 0, Z: 0.26},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.24, Airfoil: afSym},
				{SpanY: 0.75, Chord: 0.24, Airfoil: afSym},
			},
		}}
	case "biplane":
		desc = "Add Biplane Upper Wing"
		addWings = []model.WingSpec{{
			ID:        fmt.Sprintf("biplane_upper_%d", prevWings+1),
			Name:      "Biplane Upper Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.45, Y: 0, Z: 0.58},
			Incidence: 2.0 * math.Pi / 180.0,
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.42, Airfoil: afLift},
				{SpanY: 1.80, Chord: 0.34, Dihedral: 2.0 * math.Pi / 180.0, TwistRad: -1.5 * math.Pi / 180.0, Airfoil: afLift},
			},
		}}
	case "tandem_wing":
		desc = "Add Tandem Aft Wing"
		addWings = []model.WingSpec{{
			ID:        fmt.Sprintf("tandem_aft_%d", prevWings+1),
			Name:      "Tandem Aft Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 1.85, Y: 0, Z: 0.22},
			Incidence: 0.5 * math.Pi / 180.0,
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.36, Airfoil: afLift},
				{SpanY: 1.55, Chord: 0.24, SweepRad: 6.0 * math.Pi / 180.0, Dihedral: 3.0 * math.Pi / 180.0, Airfoil: afLift},
			},
		}}
	default:
		return false
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-preset-%s-%d", kind, prevFus+prevWings),
		Desc:  desc,
		Paths: []string{"geometry", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			for _, f := range addFus {
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageDeep(f))
			}
			for _, w := range addWings {
				m.Geometry.Wings = append(m.Geometry.Wings, cloneWingDeep(w))
			}
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if prevFus <= len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:prevFus]
			}
			if prevWings <= len(m.Geometry.Wings) {
				m.Geometry.Wings = m.Geometry.Wings[:prevWings]
			}
			uiapp.RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := s.ctrl.CommitEditInteractive(cmd); err != nil {
		return false
	}
	s.ctrl.LogConsole("CAD", "%s", desc)
	return true
}
