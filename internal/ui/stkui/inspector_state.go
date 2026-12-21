package stkui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

type inspectorPartKind string

const (
	partKindNone      inspectorPartKind = ""
	partKindWing      inspectorPartKind = "wing"
	partKindFuselage  inspectorPartKind = "fuselage"
	partKindNacelle   inspectorPartKind = "nacelle"
	partKindPropeller inspectorPartKind = "propeller"
	partKindHardware  inspectorPartKind = "hardware"
	partKindMassItem  inspectorPartKind = "mass"
)

type treeRowMeta struct {
	Key     string
	Kind    inspectorPartKind
	CompID  uint32
	HWID    string
	MassIdx int
	Label   string
}

type sliderRange struct {
	Min float64
	Max float64
}

type inspectorAdaptiveBounds struct {
	SpanM      sliderRange
	RootChordM sliderRange
	TipChordM  sliderRange
	FusLenM    sliderRange
	CapLenM    sliderRange
	NacLenM    sliderRange
	NacDiaM    sliderRange
	PropPitchM sliderRange
	MassKg     sliderRange
	PosX       sliderRange
	PosY       sliderRange
	PosZ       sliderRange
}

type inspectorTreeState struct {
	mu sync.Mutex

	selectedMassIdx int
	treeRows        []treeRowMeta
	massRowIDs      []int

	renameActive bool
	renameKey    string
	renameDraft  string

	numericFocused bool
	numericField   string
	numericDraft   string
	numericLabel   string

	lastSelKey     string
	boundsAnchored bool
	bounds         inspectorAdaptiveBounds

	capCoalesceAt        time.Time
	capCoalesceRev       model.RevisionID
	capCoalesceUndoDepth int
	capCoalesceFIdx      int
	capCoalesceIsRear    bool
}

var (
	inspectorTreeMu     sync.Mutex
	inspectorTreeStates = make(map[*Shell]*inspectorTreeState)
)

func (s *Shell) inspectorState() *inspectorTreeState {
	if s == nil {
		return nil
	}
	inspectorTreeMu.Lock()
	defer inspectorTreeMu.Unlock()
	st := inspectorTreeStates[s]
	if st == nil {
		st = &inspectorTreeState{
			selectedMassIdx: -1,
			bounds:          defaultAdaptiveBounds(),
		}
		inspectorTreeStates[s] = st
	}
	return st
}

// cleanupInspectorAndTreeState evicts per-*Shell Inspector and Feature Tree sidecar state.
func (s *Shell) cleanupInspectorAndTreeState() {
	if s == nil {
		return
	}
	inspectorTreeMu.Lock()
	delete(inspectorTreeStates, s)
	inspectorTreeMu.Unlock()
}

// isInspectorOrTreeTextFocused reports whether an Inspector numeric input or
// Feature Tree rename input is currently focused, guarding Delete/Backspace.
func (s *Shell) isInspectorOrTreeTextFocused() bool {
	if s == nil {
		return false
	}
	inspectorTreeMu.Lock()
	st := inspectorTreeStates[s]
	inspectorTreeMu.Unlock()
	if st == nil {
		return false
	}
	st.mu.Lock()
	focused := st.renameActive || st.numericFocused
	st.mu.Unlock()
	return focused
}

func defaultAdaptiveBounds() inspectorAdaptiveBounds {
	return inspectorAdaptiveBounds{
		SpanM:      sliderRange{Min: 0.01, Max: 30.0},
		RootChordM: sliderRange{Min: 0.005, Max: 8.0},
		TipChordM:  sliderRange{Min: 0.005, Max: 8.0},
		FusLenM:    sliderRange{Min: 0.02, Max: 30.0},
		CapLenM:    sliderRange{Min: 0.005, Max: 4.0},
		NacLenM:    sliderRange{Min: 0.01, Max: 8.0},
		NacDiaM:    sliderRange{Min: 0.01, Max: 4.0},
		PropPitchM: sliderRange{Min: 0.005, Max: 3.0},
		MassKg:     sliderRange{Min: 0.01, Max: 500.0},
		PosX:       sliderRange{Min: -10.0, Max: 15.0},
		PosY:       sliderRange{Min: -10.0, Max: 10.0},
		PosZ:       sliderRange{Min: -5.0, Max: 5.0},
	}
}

func adaptivePositiveRange(cur, minFloor, maxCeil float64) sliderRange {
	if math.IsNaN(cur) || math.IsInf(cur, 0) || cur < minFloor {
		cur = minFloor
	}
	var lo, hi float64
	switch {
	case cur < 0.25:
		lo = minFloor
		hi = math.Max(cur*4.0, 0.50)
	case cur < 1.5:
		lo = minFloor
		hi = math.Max(cur*3.0, 2.5)
	case cur < 6.0:
		lo = math.Max(minFloor, cur*0.10)
		hi = math.Max(cur*2.5, 10.0)
	case cur < 25.0:
		lo = math.Max(minFloor, cur*0.15)
		hi = math.Max(cur*2.2, 35.0)
	default:
		lo = math.Max(minFloor, cur*0.20)
		hi = math.Max(cur*1.8, 90.0)
	}
	if hi > maxCeil {
		hi = maxCeil
	}
	if hi <= lo {
		hi = lo + math.Max(minFloor, 0.1)
	}
	return sliderRange{Min: lo, Max: hi}
}

func adaptiveAxisRange(cur, scaleM float64) sliderRange {
	if math.IsNaN(cur) || math.IsInf(cur, 0) {
		cur = 0
	}
	half := math.Max(math.Abs(scaleM)*1.5, 0.5)
	if half < 0.5 {
		half = 0.5
	}
	if math.Abs(cur)*1.5 > half {
		half = math.Abs(cur) * 1.5
	}
	return sliderRange{Min: cur - half, Max: cur + half}
}

func ensureAnchoredRange(cur sliderRange, val float64, anchored bool, compute func() sliderRange) sliderRange {
	if !anchored || cur.Max <= cur.Min || val < cur.Min-1e-6 || val > cur.Max+1e-6 {
		return compute()
	}
	return cur
}

func normFromRange(val float64, r sliderRange) int {
	if r.Max <= r.Min {
		return 0
	}
	t := (val - r.Min) / (r.Max - r.Min)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return int(math.Round(t * 1000.0))
}

func valueFromNorm(norm float64, r sliderRange) float64 {
	t := norm / 1000.0
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return r.Min + t*(r.Max-r.Min)
}

func usesImperialLength(sys units.UnitSystem) bool {
	return sys == units.SystemImperial || sys == units.SystemAviation
}

func formatLengthUnit(m float64, sys units.UnitSystem) string {
	if math.IsNaN(m) || math.IsInf(m, 0) {
		m = 0
	}
	if usesImperialLength(sys) {
		ft := units.MetersToFeet(m)
		if math.Abs(ft) < 9.995 {
			return fmt.Sprintf("%.3f ft", ft)
		}
		return fmt.Sprintf("%.2f ft", ft)
	}
	if math.Abs(m) < 1.9995 {
		return fmt.Sprintf("%.3f m", m)
	}
	return fmt.Sprintf("%.2f m", m)
}

func formatLengthNumber(m float64, sys units.UnitSystem) string {
	if math.IsNaN(m) || math.IsInf(m, 0) {
		m = 0
	}
	if usesImperialLength(sys) {
		return fmt.Sprintf("%.3f", units.MetersToFeet(m))
	}
	return fmt.Sprintf("%.3f", m)
}

func formatAreaUnit(m2 float64, sys units.UnitSystem) string {
	if math.IsNaN(m2) || math.IsInf(m2, 0) {
		m2 = 0
	}
	if usesImperialLength(sys) {
		return fmt.Sprintf("%.2f ft2", units.SqMetersToSqFeet(m2))
	}
	return fmt.Sprintf("%.2f m2", m2)
}

func formatMassUnit(kg float64, sys units.UnitSystem) string {
	if math.IsNaN(kg) || math.IsInf(kg, 0) {
		kg = 0
	}
	if usesImperialLength(sys) {
		lb := units.KgToLbm(kg)
		if math.Abs(lb) < 10.0 {
			return fmt.Sprintf("%.2f lb", lb)
		}
		return fmt.Sprintf("%.1f lb", lb)
	}
	if math.Abs(kg) < 10.0 {
		return fmt.Sprintf("%.2f kg", kg)
	}
	return fmt.Sprintf("%.1f kg", kg)
}

func formatMassNumber(kg float64, sys units.UnitSystem) string {
	if math.IsNaN(kg) || math.IsInf(kg, 0) {
		kg = 0
	}
	if usesImperialLength(sys) {
		return fmt.Sprintf("%.3f", units.KgToLbm(kg))
	}
	return fmt.Sprintf("%.3f", kg)
}

func parseLengthToSI(raw string, sys units.UnitSystem) (float64, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, fmt.Errorf("empty length")
	}
	type suffixConv struct {
		suffix string
		toM    func(float64) float64
	}
	suffixes := []suffixConv{
		{"mm", units.MillimetersToMeters},
		{"cm", func(v float64) float64 { return v * 0.01 }},
		{"in", units.InchesToMeters},
		{"ft", units.FeetToMeters},
		{"m", func(v float64) float64 { return v }},
	}
	for _, sc := range suffixes {
		if strings.HasSuffix(s, sc.suffix) {
			numStr := strings.TrimSpace(strings.TrimSuffix(s, sc.suffix))
			v, err := strconv.ParseFloat(numStr, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return 0, fmt.Errorf("invalid length %q", raw)
			}
			return sc.toM(v), nil
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid length %q", raw)
	}
	if usesImperialLength(sys) {
		return units.FeetToMeters(v), nil
	}
	return v, nil
}

func parseMassToSI(raw string, sys units.UnitSystem) (float64, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, fmt.Errorf("empty mass")
	}
	type suffixConv struct {
		suffix string
		toKg   func(float64) float64
	}
	suffixes := []suffixConv{
		{"lbm", units.LbmToKg},
		{"lbs", units.LbmToKg},
		{"lb", units.LbmToKg},
		{"kg", func(v float64) float64 { return v }},
		{"g", func(v float64) float64 { return v * 0.001 }},
	}
	for _, sc := range suffixes {
		if strings.HasSuffix(s, sc.suffix) {
			numStr := strings.TrimSpace(strings.TrimSuffix(s, sc.suffix))
			v, err := strconv.ParseFloat(numStr, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return 0, fmt.Errorf("invalid mass %q", raw)
			}
			return sc.toKg(v), nil
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid mass %q", raw)
	}
	if usesImperialLength(sys) {
		return units.LbmToKg(v), nil
	}
	return v, nil
}

func parseAngleDeg(raw string) (float64, error) {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.TrimSpace(strings.TrimSuffix(s, "deg"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "°"))
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid angle %q", raw)
	}
	return v, nil
}

func (s *Shell) resolveSelectionTarget(ac *model.AircraftModel, hw *hardware.HardwareLayout) (kind inspectorPartKind, idx int, hwItem *hardware.HardwareItem, key string) {
	if s == nil || s.ctrl == nil || ac == nil {
		return partKindNone, -1, nil, ""
	}
	ist := s.inspectorState()
	ist.mu.Lock()
	massIdx := ist.selectedMassIdx
	ist.mu.Unlock()

	if massIdx >= 0 && massIdx < len(ac.MassItems) {
		return partKindMassItem, massIdx, nil, fmt.Sprintf("mass:%d", massIdx)
	}
	if massIdx >= 0 {
		ist.mu.Lock()
		ist.selectedMassIdx = -1
		ist.mu.Unlock()
	}

	compID, hwID := s.ctrl.GetSelection()
	if hwID != "" && hw != nil {
		for i := range hw.Items {
			if hw.Items[i].ID == hwID {
				return partKindHardware, i, &hw.Items[i], "hw:" + hwID
			}
		}
	}
	if compID > 0 {
		sel := int(compID)
		nFus := len(ac.Geometry.Fuselages)
		if sel >= 1 && sel <= nFus {
			return partKindFuselage, sel - 1, nil, fmt.Sprintf("fus:%d", sel-1)
		}
		wIdx := sel - nFus - 1
		if wIdx >= 0 && wIdx < len(ac.Geometry.Wings) {
			return partKindWing, wIdx, nil, fmt.Sprintf("wing:%d", wIdx)
		}
		nIdx := sel - nFus - len(ac.Geometry.Wings) - 1
		if nIdx >= 0 && nIdx < len(ac.Geometry.Nacelles) {
			if component.IsPropellerNacelle(ac.Geometry.Nacelles[nIdx]) {
				return partKindPropeller, nIdx, nil, fmt.Sprintf("nac:%d", nIdx)
			}
			return partKindNacelle, nIdx, nil, fmt.Sprintf("nac:%d", nIdx)
		}
	}
	if len(ac.Geometry.Wings) > 0 {
		return partKindWing, 0, nil, "wing:0"
	}
	if len(ac.Geometry.Fuselages) > 0 {
		return partKindFuselage, 0, nil, "fus:0"
	}
	if len(ac.Geometry.Nacelles) > 0 {
		if component.IsPropellerNacelle(ac.Geometry.Nacelles[0]) {
			return partKindPropeller, 0, nil, "nac:0"
		}
		return partKindNacelle, 0, nil, "nac:0"
	}
	return partKindNone, -1, nil, ""
}

func fuselageLengthM(f model.FuselageSpec) float64 {
	if len(f.Sections) < 2 {
		return 0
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
	return math.Max(0, maxX-minX)
}

func capTypeIndex(capType string) int {
	switch model.NormalizeFuselageCapType(capType) {
	case model.FuselageCapOpen:
		return 0
	case model.FuselageCapFlat:
		return 1
	case model.FuselageCapPoint:
		return 2
	case model.FuselageCapRound:
		return 3
	case model.FuselageCapOgive:
		return 4
	default:
		return 1
	}
}

func capTypeFromIndex(idx int) string {
	switch idx {
	case 0:
		return model.FuselageCapOpen
	case 1:
		return model.FuselageCapFlat
	case 2:
		return model.FuselageCapPoint
	case 3:
		return model.FuselageCapRound
	case 4:
		return model.FuselageCapOgive
	default:
		return model.FuselageCapFlat
	}
}

func propulsionTypeIndex(raw string) int {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "electric":
		return 0
	case "piston", "piston_prop":
		return 1
	case "rocket":
		return 2
	default:
		return 0
	}
}

func propulsionTypeFromIndex(idx int) string {
	switch idx {
	case 0:
		return "electric"
	case 1:
		return "piston_prop"
	case 2:
		return "rocket"
	default:
		return "electric"
	}
}

func (s *Shell) formatTreeRowLabel(key, baseName string, selected bool) string {
	var tags []string
	if s.ctrl != nil {
		if s.ctrl.IsFeatureHidden(key) {
			tags = append(tags, "H")
		}
		if s.ctrl.IsFeatureSuppressed(key) {
			tags = append(tags, "S")
		}
		if s.ctrl.IsFeatureLocked(key) {
			tags = append(tags, "L")
		}
	}
	prefix := ""
	if selected {
		prefix = "> "
	}
	if len(tags) > 0 {
		return fmt.Sprintf("%s%s [%s]", prefix, baseName, strings.Join(tags, ","))
	}
	return prefix + baseName
}

// syncInspectorAndTreeState synchronizes multi-part Inspector properties, unit-honest labels,
// adaptive slider bounds, and full Feature Tree rows/status into s.proj.State().
func (s *Shell) syncInspectorAndTreeState() {
	if s == nil || s.proj == nil || s.ctrl == nil {
		return
	}
	st := s.proj.State()
	if st == nil {
		return
	}
	ist := s.inspectorState()
	ac, hw := s.ctrl.ModelAndHardwareSnapshot()
	if ac == nil {
		return
	}

	// Build unified Feature Tree rows across Fuselages, Wings, Nacelles/Propellers, Hardware, MassItems.
	rows := make([]treeRowMeta, 0, len(ac.Geometry.Fuselages)+len(ac.Geometry.Wings)+len(ac.Geometry.Nacelles)+len(ac.MassItems)+8)
	partLabels := make([]string, 0, len(ac.Geometry.Fuselages)+len(ac.Geometry.Wings)+len(ac.Geometry.Nacelles))
	partIDs := make([]uint32, 0, cap(partLabels))
	var compID uint32 = 1

	for i, f := range ac.Geometry.Fuselages {
		if f.IsCanopy() {
			compID++
			continue
		}
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = fmt.Sprintf("Fuselage %d", i+1)
		}
		key := fmt.Sprintf("fus:%d", i)
		sel := s.ctrl.IsComponentSelected(compID)
		partLabels = append(partLabels, s.formatTreeRowLabel(key, name, sel))
		partIDs = append(partIDs, compID)
		rows = append(rows, treeRowMeta{Key: key, Kind: partKindFuselage, CompID: compID, MassIdx: -1, Label: name})
		compID++
	}
	for i, w := range ac.Geometry.Wings {
		name := strings.TrimSpace(w.Name)
		if name == "" {
			name = fmt.Sprintf("Wing %d", i+1)
		}
		key := fmt.Sprintf("wing:%d", i)
		sel := s.ctrl.IsComponentSelected(compID)
		partLabels = append(partLabels, s.formatTreeRowLabel(key, name, sel))
		partIDs = append(partIDs, compID)
		rows = append(rows, treeRowMeta{Key: key, Kind: partKindWing, CompID: compID, MassIdx: -1, Label: name})
		compID++
	}
	for i, n := range ac.Geometry.Nacelles {
		name := strings.TrimSpace(n.Name)
		kind := partKindNacelle
		if component.IsPropellerNacelle(n) {
			kind = partKindPropeller
		}
		if name == "" {
			if kind == partKindPropeller {
				name = fmt.Sprintf("Propeller %d", i+1)
			} else {
				name = fmt.Sprintf("Nacelle %d", i+1)
			}
		}
		key := fmt.Sprintf("nac:%d", i)
		sel := s.ctrl.IsComponentSelected(compID)
		partLabels = append(partLabels, s.formatTreeRowLabel(key, name, sel))
		partIDs = append(partIDs, compID)
		rows = append(rows, treeRowMeta{Key: key, Kind: kind, CompID: compID, MassIdx: -1, Label: name})
		compID++
	}

	hwLabels := make([]string, 0, 8)
	hwIDs := make([]string, 0, 8)
	if hw != nil {
		for _, it := range hw.Items {
			lbl := strings.TrimSpace(it.Name)
			if lbl == "" {
				lbl = it.CatalogID
			}
			key := "hw:" + it.ID
			sel := s.ctrl.IsHardwareSelected(it.ID)
			hwLabels = append(hwLabels, s.formatTreeRowLabel(key, lbl, sel))
			hwIDs = append(hwIDs, it.ID)
			rows = append(rows, treeRowMeta{Key: key, Kind: partKindHardware, HWID: it.ID, MassIdx: -1, Label: lbl})
		}
	}
	if len(hwLabels) == 0 {
		hwLabels = append(hwLabels, "Add Hardware Packaging...")
		hwIDs = append(hwIDs, "")
	}

	ist.mu.Lock()
	selMassIdx := ist.selectedMassIdx
	ist.mu.Unlock()

	massLabels := make([]string, 0, len(ac.MassItems))
	massRowIDs := make([]int, 0, len(ac.MassItems))
	for i, mi := range ac.MassItems {
		name := strings.TrimSpace(mi.Name)
		if name == "" {
			name = fmt.Sprintf("Mass Item %d", i+1)
		}
		key := fmt.Sprintf("mass:%d", i)
		base := fmt.Sprintf("%s (%s)", name, formatMassUnit(mi.MassKg+mi.FuelMassKg, s.unitSys))
		massLabels = append(massLabels, s.formatTreeRowLabel(key, base, selMassIdx == i))
		massRowIDs = append(massRowIDs, i)
		rows = append(rows, treeRowMeta{Key: key, Kind: partKindMassItem, MassIdx: i, Label: name})
	}

	s.partCompIDs = partIDs
	s.hwIDs = hwIDs
	st["partList"] = partLabels
	st["hardwareList"] = hwLabels
	st["massItemList"] = massLabels
	st["hasMassItems"] = len(ac.MassItems) > 0
	st["partCountLabel"] = fmt.Sprintf("%d items", len(rows))

	kind, idx, hwItem, selKey := s.resolveSelectionTarget(ac, hw)

	ist.mu.Lock()
	ist.treeRows = rows
	ist.massRowIDs = massRowIDs
	selectionChanged := ist.lastSelKey != selKey
	if selectionChanged {
		ist.lastSelKey = selKey
		ist.boundsAnchored = false
		ist.numericFocused = false
		ist.numericField = ""
		ist.numericDraft = ""
	}
	anchored := ist.boundsAnchored
	bounds := ist.bounds
	if !anchored {
		bounds = defaultAdaptiveBounds()
	}
	renameActive := ist.renameActive
	renameDraft := ist.renameDraft
	numericFocused := ist.numericFocused
	numericDraft := ist.numericDraft
	numericLabel := ist.numericLabel
	ist.mu.Unlock()

	st["treeRenameActive"] = renameActive
	st["treeRenameDraft"] = renameDraft
	st["showNumericInput"] = numericFocused
	st["numericDraft"] = numericDraft
	st["numericFieldLabel"] = numericLabel

	st["selHidden"] = selKey != "" && s.ctrl.IsFeatureHidden(selKey)
	st["selSuppressed"] = selKey != "" && s.ctrl.IsFeatureSuppressed(selKey)
	st["selLocked"] = selKey != "" && s.ctrl.IsFeatureLocked(selKey)

	st["isSelWing"] = kind == partKindWing
	st["isSelFuselage"] = kind == partKindFuselage
	st["isSelNacelle"] = kind == partKindNacelle || kind == partKindPropeller
	st["isSelPropeller"] = kind == partKindPropeller
	st["isSelHardware"] = kind == partKindHardware
	st["isSelMassItem"] = kind == partKindMassItem
	st["isSelMassOrHW"] = kind == partKindHardware || kind == partKindMassItem

	if kind == partKindMassItem && idx >= 0 && idx < len(ac.MassItems) {
		st["selectedPartName"] = ac.MassItems[idx].Name
	} else if kind == partKindHardware && hwItem != nil {
		st["selectedPartName"] = hwItem.Name
	}

	var origin math3d.Vec3
	scaleRefM := 2.0

	switch kind {
	case partKindWing:
		if idx >= 0 && idx < len(ac.Geometry.Wings) {
			w := ac.Geometry.Wings[idx]
			origin = w.OriginCAD
			if len(w.Sections) >= 2 {
				span := math.Abs(w.Sections[len(w.Sections)-1].SpanY)
				if w.Symmetric {
					span *= 2
				}
				rootC := w.Sections[0].Chord
				tipC := w.Sections[len(w.Sections)-1].Chord
				scaleRefM = math.Max(span, 0.2)
				bounds.SpanM = ensureAnchoredRange(bounds.SpanM, span, anchored, func() sliderRange { return adaptivePositiveRange(span, 0.01, 120.0) })
				bounds.RootChordM = ensureAnchoredRange(bounds.RootChordM, rootC, anchored, func() sliderRange { return adaptivePositiveRange(rootC, 0.005, 30.0) })
				bounds.TipChordM = ensureAnchoredRange(bounds.TipChordM, tipC, anchored, func() sliderRange { return adaptivePositiveRange(tipC, 0.005, 30.0) })

				st["wingSpanM"] = formatLengthUnit(span, s.unitSys)
				st["rootChordM"] = formatLengthUnit(rootC, s.unitSys)
				st["tipChordM"] = formatLengthUnit(tipC, s.unitSys)
				st["propSpanNorm"] = normFromRange(span, bounds.SpanM)
				st["propRootChordNorm"] = normFromRange(rootC, bounds.RootChordM)
				st["propTipChordNorm"] = normFromRange(tipC, bounds.TipChordM)
				st["propSpanVal"] = int(math.Round(span * 10.0))
				st["propRootChordVal"] = int(math.Round(rootC * 10.0))

				taper := 1.0
				if rootC > 1e-6 {
					taper = tipC / rootC
				}
				st["taperRatio"] = fmt.Sprintf("%.2f", taper)
				st["propTaperPct"] = int(math.Round(taper * 100.0))

				sweepDeg := w.Sections[0].SweepRad * 180.0 / math.Pi
				dihedralDeg := w.Sections[0].Dihedral * 180.0 / math.Pi
				twistDeg := w.Sections[len(w.Sections)-1].TwistRad * 180.0 / math.Pi
				incidenceDeg := w.Incidence * 180.0 / math.Pi
				st["sweepDeg"] = fmt.Sprintf("%.1f deg", sweepDeg)
				st["dihedralDeg"] = fmt.Sprintf("%.1f deg", dihedralDeg)
				st["twistDeg"] = fmt.Sprintf("%.1f deg", twistDeg)
				st["incidenceDeg"] = fmt.Sprintf("%.1f deg", incidenceDeg)
				st["propSweepDeg"] = int(math.Round(sweepDeg))
				st["propDihedralDeg"] = int(math.Round(dihedralDeg))
				st["propTwistDeg"] = int(math.Round(twistDeg))
				st["propIncidenceDeg"] = int(math.Round(incidenceDeg))

				if w.Sections[0].Airfoil.Code != "" {
					st["airfoilName"] = strings.ToUpper(w.Sections[0].Airfoil.Type) + " " + w.Sections[0].Airfoil.Code
				} else if w.Sections[0].Airfoil.Type == "selig_dat" {
					st["airfoilName"] = "Selig .dat (Inline)"
				}
			}

			// Control surfaces attached to this wing
			ctrlLabels := make([]string, 0, 4)
			for _, cs := range ac.Geometry.Controls {
				if cs.ParentID == w.ID {
					ctrlLabels = append(ctrlLabels, fmt.Sprintf("%s (%.0f%%-%.0f%%)", cs.Type, cs.EtaIn*100, cs.EtaOut*100))
				}
			}
			if len(ctrlLabels) == 0 {
				st["wingControlListLabel"] = "None"
			} else {
				st["wingControlListLabel"] = strings.Join(ctrlLabels, ", ")
			}
			st["wingCtrlPitchActive"] = math.Abs(w.ControlResponses.Pitch) > 1e-3
			st["wingCtrlRollActive"] = math.Abs(w.ControlResponses.Roll) > 1e-3
			st["wingCtrlYawActive"] = math.Abs(w.ControlResponses.Yaw) > 1e-3
			st["wingCtrlFlapActive"] = math.Abs(w.ControlResponses.Flap) > 1e-3
		}

	case partKindFuselage:
		if idx >= 0 && idx < len(ac.Geometry.Fuselages) {
			f := ac.Geometry.Fuselages[idx]
			origin = f.OriginCAD
			fLen := fuselageLengthM(f)
			scaleRefM = math.Max(fLen, 0.2)
			bounds.FusLenM = ensureAnchoredRange(bounds.FusLenM, fLen, anchored, func() sliderRange { return adaptivePositiveRange(fLen, 0.02, 120.0) })
			frontCapType := f.EffectiveFrontCapType()
			rearCapType := f.EffectiveRearCapType()
			showFrontCapLen := model.FuselageCapHasLength(frontCapType)
			showRearCapLen := model.FuselageCapHasLength(rearCapType)
			effFrontLen := f.EffectiveFrontCapLenM()
			effRearLen := f.EffectiveRearCapLenM()
			frontRef := effFrontLen
			if frontRef <= 0 {
				frontRef = math.Max(0.02, fLen*0.08)
			}
			rearRef := effRearLen
			if rearRef <= 0 {
				rearRef = math.Max(0.02, fLen*0.08)
			}
			capRef := math.Max(frontRef, rearRef)
			bounds.CapLenM = ensureAnchoredRange(bounds.CapLenM, capRef, anchored, func() sliderRange { return adaptivePositiveRange(capRef, 0.02, math.Max(fLen*0.5, 0.5)) })

			st["fusLengthLabel"] = formatLengthUnit(fLen, s.unitSys)
			st["fusLengthNorm"] = normFromRange(fLen, bounds.FusLenM)
			st["fusStationCount"] = fmt.Sprintf("%d stations", len(f.Sections))
			st["fusFrontCapIdx"] = capTypeIndex(frontCapType)
			st["fusRearCapIdx"] = capTypeIndex(rearCapType)
			st["showFrontCapLen"] = showFrontCapLen
			st["showRearCapLen"] = showRearCapLen
			st["fusFrontCapLenLabel"] = formatLengthUnit(effFrontLen, s.unitSys)
			st["fusRearCapLenLabel"] = formatLengthUnit(effRearLen, s.unitSys)
			st["fusFrontCapLenNorm"] = normFromRange(effFrontLen, bounds.CapLenM)
			st["fusRearCapLenNorm"] = normFromRange(effRearLen, bounds.CapLenM)
			st["fusSkinLabel"] = fmt.Sprintf("%.1f mm", f.EffectiveWallThicknessMM())
		}

	case partKindNacelle, partKindPropeller:
		if idx >= 0 && idx < len(ac.Geometry.Nacelles) {
			n := ac.Geometry.Nacelles[idx]
			origin = n.OriginCAD
			scaleRefM = math.Max(n.Length, 0.1)
			bounds.NacLenM = ensureAnchoredRange(bounds.NacLenM, n.Length, anchored, func() sliderRange { return adaptivePositiveRange(n.Length, 0.01, 25.0) })
			st["nacLengthLabel"] = formatLengthUnit(n.Length, s.unitSys)
			st["nacLengthNorm"] = normFromRange(n.Length, bounds.NacLenM)

			diamM := n.MaxDia
			pitchM := 0.15
			blades := 2
			cfgIdx := 0
			if pspec, ok := component.PropellerSpecFromNacelle(n); ok {
				diamM = pspec.DiameterM
				pitchM = pspec.PitchM
				blades = pspec.Blades
				if pspec.Config == component.PropConfigPusher {
					cfgIdx = 1
				}
			}
			bounds.NacDiaM = ensureAnchoredRange(bounds.NacDiaM, diamM, anchored, func() sliderRange { return adaptivePositiveRange(diamM, 0.01, 10.0) })
			bounds.PropPitchM = ensureAnchoredRange(bounds.PropPitchM, pitchM, anchored, func() sliderRange { return adaptivePositiveRange(pitchM, 0.005, 8.0) })

			st["nacDiaLabel"] = formatLengthUnit(diamM, s.unitSys)
			st["nacDiaNorm"] = normFromRange(diamM, bounds.NacDiaM)
			st["propPitchLabel"] = formatLengthUnit(pitchM, s.unitSys)
			st["propPitchNorm"] = normFromRange(pitchM, bounds.PropPitchM)
			st["propBlades"] = blades
			st["propBladesLabel"] = fmt.Sprintf("%d blades", blades)
			st["propConfigIdx"] = cfgIdx
			propIdx := 0
			if len(ac.Propulsion) > 0 {
				propIdx = propulsionTypeIndex(ac.Propulsion[0].Type)
			}
			st["propTypeIdx"] = propIdx
		}

	case partKindHardware:
		if hwItem != nil {
			origin = hwItem.PositionCAD
			bounds.MassKg = ensureAnchoredRange(bounds.MassKg, hwItem.DryMassKg, anchored, func() sliderRange { return adaptivePositiveRange(hwItem.DryMassKg, 0.005, 5000.0) })
			st["massItemKgLabel"] = formatMassUnit(hwItem.DryMassKg, s.unitSys)
			st["massItemKgNorm"] = normFromRange(hwItem.DryMassKg, bounds.MassKg)
			st["massItemCategory"] = hwItem.Category
		}

	case partKindMassItem:
		if idx >= 0 && idx < len(ac.MassItems) {
			mi := ac.MassItems[idx]
			origin = mi.CGCAD
			bounds.MassKg = ensureAnchoredRange(bounds.MassKg, mi.MassKg, anchored, func() sliderRange { return adaptivePositiveRange(mi.MassKg, 0.005, 5000.0) })
			st["massItemKgLabel"] = formatMassUnit(mi.MassKg, s.unitSys)
			st["massItemKgNorm"] = normFromRange(mi.MassKg, bounds.MassKg)
			st["massItemCategory"] = mi.Category
		}
	}

	bounds.PosX = ensureAnchoredRange(bounds.PosX, origin.X, anchored, func() sliderRange { return adaptiveAxisRange(origin.X, scaleRefM) })
	bounds.PosY = ensureAnchoredRange(bounds.PosY, origin.Y, anchored, func() sliderRange { return adaptiveAxisRange(origin.Y, scaleRefM) })
	bounds.PosZ = ensureAnchoredRange(bounds.PosZ, origin.Z, anchored, func() sliderRange { return adaptiveAxisRange(origin.Z, scaleRefM) })

	ist.mu.Lock()
	ist.bounds = bounds
	ist.boundsAnchored = true
	ist.mu.Unlock()

	st["posXLabel"] = formatLengthUnit(origin.X, s.unitSys)
	st["posYLabel"] = formatLengthUnit(origin.Y, s.unitSys)
	st["posZLabel"] = formatLengthUnit(origin.Z, s.unitSys)
	st["propPosXNorm"] = normFromRange(origin.X, bounds.PosX)
	st["propPosYNorm"] = normFromRange(origin.Y, bounds.PosY)
	st["propPosZNorm"] = normFromRange(origin.Z, bounds.PosZ)
	st["massPosXLabel"] = formatLengthUnit(origin.X, s.unitSys)
	st["massPosYLabel"] = formatLengthUnit(origin.Y, s.unitSys)
	st["massPosZLabel"] = formatLengthUnit(origin.Z, s.unitSys)

	// Unit-honest aero & mass summary labels.
	aeroSt, massSt := s.ctrl.LiveAeroMassSnapshot()
	if aeroSt.SRefM2 > 0 {
		st["wingAreaM2"] = formatAreaUnit(aeroSt.SRefM2, s.unitSys)
	}
	if aeroSt.StaticMarginPct != 0 || aeroSt.XNP != 0 {
		st["npXM"] = formatLengthUnit(aeroSt.XNP, s.unitSys)
	}
	if massSt.MassKg > 0 {
		st["mtowKg"] = formatMassUnit(massSt.MassKg, s.unitSys)
		emptyKg := math.Max(0, massSt.MassKg-massSt.FuelKg-massSt.PayloadKg)
		st["emptyMassKg"] = formatMassUnit(emptyKg, s.unitSys)
		st["cgXM"] = formatLengthUnit(massSt.CGCAD.X, s.unitSys)
	}
}
