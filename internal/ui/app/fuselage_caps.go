package app

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// DefaultFuselageCapLength returns the default smooth cap length (0.75 * endRadius).
func DefaultFuselageCapLength(sec model.FuselageSection) float64 {
	r := model.FuselageSectionMaxRadius(sec)
	if r < 0.02 {
		r = 0.25
	}
	return math.Max(0.05, 0.75*r)
}

// SetFuselageEndCapSpec returns an updated fuselage spec with its front (!isRear)
// or rear (isRear) end-cap type and axial length updated without adding any
// extra sections to f.Sections.
func SetFuselageEndCapSpec(orig model.FuselageSpec, isRear bool, capType string, capLenM float64) (model.FuselageSpec, bool) {
	if math.IsNaN(capLenM) || math.IsInf(capLenM, 0) {
		return orig, false
	}
	normType := model.NormalizeFuselageCapType(capType)
	if capType != "" && normType == "" {
		return orig, false
	}
	nextLen := capLenM
	if nextLen < 0 {
		nextLen = 0
	} else if nextLen > 0 {
		if nextLen < 0.02 {
			nextLen = 0.02
		} else if nextLen > 20.0 {
			nextLen = 20.0
		}
	}

	var origType string
	var origLen float64
	var origOpen bool
	if isRear {
		origType = orig.RearCapType
		origLen = orig.RearCapLenM
		origOpen = orig.OpenAft
	} else {
		origType = orig.FrontCapType
		origLen = orig.FrontCapLenM
		origOpen = orig.OpenNose
	}

	nextOpen := origOpen
	if normType != "" {
		nextOpen = normType == model.FuselageCapOpen
	}
	if normType == origType && math.Abs(nextLen-origLen) < 1e-6 && nextOpen == origOpen {
		return orig, false
	}

	updated := cloneFuselageSpec(orig)
	if isRear {
		updated.RearCapType = normType
		updated.RearCapLenM = nextLen
		updated.OpenAft = nextOpen
	} else {
		updated.FrontCapType = normType
		updated.FrontCapLenM = nextLen
		updated.OpenNose = nextOpen
	}
	return updated, true
}

// SetFuselageEndCap updates a fuselage's front or rear end-cap type and axial
// length with a single reversible Undo/Redo entry and live geometry refresh.
func (c *Controller) SetFuselageEndCap(fIdx int, isRear bool, capType string, capLenM float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cur.Geometry.Fuselages[fIdx]
	updated, ok := SetFuselageEndCapSpec(orig, isRear, capType, capLenM)
	if !ok {
		return false
	}

	origType, origLen, origOpen := orig.FrontCapType, orig.FrontCapLenM, orig.OpenNose
	nextType, nextLen, nextOpen := updated.FrontCapType, updated.FrontCapLenM, updated.OpenNose
	endTag := "front"
	if isRear {
		origType, origLen, origOpen = orig.RearCapType, orig.RearCapLenM, orig.OpenAft
		nextType, nextLen, nextOpen = updated.RearCapType, updated.RearCapLenM, updated.OpenAft
		endTag = "rear"
	}
	descType := nextType
	if descType == "" {
		descType = "default"
	}
	name := orig.Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("fus-cap-%s-%d", endTag, fIdx),
		Desc:  fmt.Sprintf("Set %s %s cap to %s", name, endTag, descType),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				if isRear {
					m.Geometry.Fuselages[fIdx].RearCapType = nextType
					m.Geometry.Fuselages[fIdx].RearCapLenM = nextLen
					m.Geometry.Fuselages[fIdx].OpenAft = nextOpen
				} else {
					m.Geometry.Fuselages[fIdx].FrontCapType = nextType
					m.Geometry.Fuselages[fIdx].FrontCapLenM = nextLen
					m.Geometry.Fuselages[fIdx].OpenNose = nextOpen
				}
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				if isRear {
					m.Geometry.Fuselages[fIdx].RearCapType = origType
					m.Geometry.Fuselages[fIdx].RearCapLenM = origLen
					m.Geometry.Fuselages[fIdx].OpenAft = origOpen
				} else {
					m.Geometry.Fuselages[fIdx].FrontCapType = origType
					m.Geometry.Fuselages[fIdx].FrontCapLenM = origLen
					m.Geometry.Fuselages[fIdx].OpenNose = origOpen
				}
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetFuselageCapType changes a fuselage's front or rear end-cap type while
// preserving its configured axial cap length.
func (c *Controller) SetFuselageCapType(fIdx int, isRear bool, capType string) bool {
	if c == nil || c.Store == nil {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	origLen := cur.Geometry.Fuselages[fIdx].FrontCapLenM
	if isRear {
		origLen = cur.Geometry.Fuselages[fIdx].RearCapLenM
	}
	return c.SetFuselageEndCap(fIdx, isRear, capType, origLen)
}

// SetFuselageCapLength updates the axial length (m) of a profile-bearing front
// or rear fuselage end cap (point, round, or ogive) with Undo/Redo support.
func (c *Controller) SetFuselageCapLength(fIdx int, isRear bool, capLenM float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	f := cur.Geometry.Fuselages[fIdx]
	capType := f.EffectiveFrontCapType()
	if isRear {
		capType = f.EffectiveRearCapType()
	}
	if !model.FuselageCapHasLength(capType) {
		return false
	}
	return c.SetFuselageEndCap(fIdx, isRear, capType, capLenM)
}

// BuildSpherePodFuselageSpec builds a clean, smooth, closed 11-station spherical
// fuselage primitive centered at (0, 0, 0) with true smooth front & rear poles,
// zero flat cylinder waist, and zero tip plugs.
func BuildSpherePodFuselageSpec(id, name string, radiusM float64) model.FuselageSpec {
	if math.IsNaN(radiusM) || math.IsInf(radiusM, 0) || radiusM < 0.05 {
		radiusM = 0.6
	}
	const numStations = 11
	secs := make([]model.FuselageSection, numStations)
	for i := 0; i < numStations; i++ {
		phi := -math.Pi*0.5 + math.Pi*float64(i)/float64(numStations-1)
		x := radiusM * math.Sin(phi)
		dia := 2.0 * radiusM * math.Cos(phi)
		shape := "ellipse"
		if i == 0 || i == numStations-1 {
			dia = MinFuselageEndTipDimM
			shape = "point"
		}
		secs[i] = model.FuselageSection{
			StationX: x,
			CenterZ:  0.0,
			Width:    dia,
			Height:   dia,
			Shape:    shape,
			ExpTop:   2.0,
			ExpBot:   2.0,
		}
	}
	return model.FuselageSpec{
		ID:              id,
		Name:            name,
		Role:            "fuselage",
		ShellThicknessM: 0.03,
		SkinThicknessMM: 30.0,
		Sections:        secs,
	}
}

// AddSpherePodPrimitive appends a clean 11-station spherical fuselage/pod
// centered at (0, 0, 0) ready to scale or sculpt directly into domes, pods,
// or teardrop fuselages.
func (c *Controller) AddSpherePodPrimitive() {
	if c == nil || c.Store == nil {
		return
	}
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := BuildSpherePodFuselageSpec(
		fmt.Sprintf("pod-%d", idx),
		fmt.Sprintf("Sphere / Pod %d", idx),
		0.6,
	)
	c.commitNewFuselage(newFus, fmt.Sprintf("add-sphere-pod-%d", idx))
}

// MoveFuselageStationSpec shifts station sIdx by (dX, dZ) in local fuselage
// coordinates, strictly clamping StationX between neighboring stations so
// sections can never invert.
func MoveFuselageStationSpec(orig model.FuselageSpec, sIdx int, dX, dZ float64) (model.FuselageSpec, bool) {
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return orig, false
	}
	if math.IsNaN(dX) || math.IsInf(dX, 0) {
		dX = 0
	}
	if math.IsNaN(dZ) || math.IsInf(dZ, 0) {
		dZ = 0
	}
	newX := orig.Sections[sIdx].StationX + dX
	if sIdx > 0 {
		minX := orig.Sections[sIdx-1].StationX + MinFuselageStationGapM
		if newX < minX {
			newX = minX
		}
	}
	if sIdx < len(orig.Sections)-1 {
		maxX := orig.Sections[sIdx+1].StationX - MinFuselageStationGapM
		if newX > maxX {
			newX = maxX
		}
	}
	newZ := orig.Sections[sIdx].CenterZ + dZ
	if math.Abs(newX-orig.Sections[sIdx].StationX) < 1e-9 && math.Abs(newZ-orig.Sections[sIdx].CenterZ) < 1e-9 {
		return orig, false
	}
	updated := cloneFuselageSpec(orig)
	updated.Sections[sIdx].StationX = newX
	updated.Sections[sIdx].CenterZ = newZ
	return updated, true
}

// MoveFuselageStation commits a 3D centerline station drag (StationX + CenterZ)
// as a single Undo/Redo command.
func (c *Controller) MoveFuselageStation(fIdx, sIdx int, dX, dZ float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := MoveFuselageStationSpec(orig, sIdx, dX, dZ)
	if !ok {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("move-fus-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Move %s station %d", orig.Name, sIdx+1),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	c.ActiveStation = sIdx
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return true
}

// FuselageSectionEffectiveDims returns the effective (width, height) in meters
// of a fuselage section, derived from ContourYZ bounds when present or Width/Height otherwise.
func FuselageSectionEffectiveDims(sec model.FuselageSection) (width, height float64) {
	if len(sec.ContourYZ) >= 3 {
		minY, maxY := sec.ContourYZ[0][0], sec.ContourYZ[0][0]
		minZ, maxZ := sec.ContourYZ[0][1], sec.ContourYZ[0][1]
		for _, pt := range sec.ContourYZ[1:] {
			if pt[0] < minY {
				minY = pt[0]
			}
			if pt[0] > maxY {
				maxY = pt[0]
			}
			if pt[1] < minZ {
				minZ = pt[1]
			}
			if pt[1] > maxZ {
				maxZ = pt[1]
			}
		}
		return math.Max(MinFuselageEndTipDimM, maxY-minY), math.Max(MinFuselageEndTipDimM, maxZ-minZ)
	}
	return math.Max(MinFuselageEndTipDimM, sec.Width), math.Max(MinFuselageEndTipDimM, sec.Height)
}

// FuselageSectionBoundsZ returns the fuselage-local (bottomZ, topZ) bounds of
// sec, accounting for ContourYZ when present or CenterZ +/- 0.5*Height otherwise.
func FuselageSectionBoundsZ(sec model.FuselageSection) (botZ, topZ float64) {
	if len(sec.ContourYZ) >= 3 {
		minZ, maxZ := sec.ContourYZ[0][1], sec.ContourYZ[0][1]
		for _, pt := range sec.ContourYZ[1:] {
			if pt[1] < minZ {
				minZ = pt[1]
			}
			if pt[1] > maxZ {
				maxZ = pt[1]
			}
		}
		return sec.CenterZ + minZ, sec.CenterZ + maxZ
	}
	h := math.Max(MinFuselageEndTipDimM, sec.Height)
	return sec.CenterZ - 0.5*h, sec.CenterZ + 0.5*h
}

// ResizeFuselageStationSpec resizes station sIdx to (newWidth, newHeight) in meters,
// clamping both dimensions >= MinFuselageStationDimM (0.002 m) and scaling custom
// ContourYZ vertices proportionally about the contour center.
func ResizeFuselageStationSpec(orig model.FuselageSpec, sIdx int, newWidth, newHeight float64) (model.FuselageSpec, bool) {
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return orig, false
	}
	if math.IsNaN(newWidth) || math.IsInf(newWidth, 0) || math.IsNaN(newHeight) || math.IsInf(newHeight, 0) {
		return orig, false
	}
	const maxStationDimM = 50.0
	if newWidth < MinFuselageStationDimM {
		newWidth = MinFuselageStationDimM
	} else if newWidth > maxStationDimM {
		newWidth = maxStationDimM
	}
	if newHeight < MinFuselageStationDimM {
		newHeight = MinFuselageStationDimM
	} else if newHeight > maxStationDimM {
		newHeight = maxStationDimM
	}

	origW, origH := FuselageSectionEffectiveDims(orig.Sections[sIdx])
	if math.Abs(newWidth-origW) < 1e-7 && math.Abs(newHeight-origH) < 1e-7 {
		return orig, false
	}

	updated := cloneFuselageSpec(orig)
	sec := &updated.Sections[sIdx]
	sec.Width = newWidth
	sec.Height = newHeight
	if sec.Shape == "point" && (newWidth > MinFuselageStationDimM+1e-6 || newHeight > MinFuselageStationDimM+1e-6) {
		sec.Shape = "ellipse"
	}
	if len(sec.ContourYZ) >= 3 {
		minY, maxY := sec.ContourYZ[0][0], sec.ContourYZ[0][0]
		minZ, maxZ := sec.ContourYZ[0][1], sec.ContourYZ[0][1]
		for _, pt := range sec.ContourYZ[1:] {
			if pt[0] < minY {
				minY = pt[0]
			}
			if pt[0] > maxY {
				maxY = pt[0]
			}
			if pt[1] < minZ {
				minZ = pt[1]
			}
			if pt[1] > maxZ {
				maxZ = pt[1]
			}
		}
		cy := 0.5 * (minY + maxY)
		cz := 0.5 * (minZ + maxZ)
		curW := maxY - minY
		curH := maxZ - minZ
		scaleY := 1.0
		if curW > 1e-9 {
			scaleY = newWidth / curW
		}
		scaleZ := 1.0
		if curH > 1e-9 {
			scaleZ = newHeight / curH
		}
		for i := range sec.ContourYZ {
			sec.ContourYZ[i][0] = cy + (sec.ContourYZ[i][0]-cy)*scaleY
			sec.ContourYZ[i][1] = cz + (sec.ContourYZ[i][1]-cz)*scaleZ
		}
	}
	return updated, true
}

func resizeFuselageStationVerticalBoundSpec(orig model.FuselageSpec, sIdx int, moveTop bool, deltaZ float64) (model.FuselageSpec, bool) {
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return orig, false
	}
	if math.IsNaN(deltaZ) || math.IsInf(deltaZ, 0) {
		return orig, false
	}
	const maxStationDimM = 50.0
	botZ, topZ := FuselageSectionBoundsZ(orig.Sections[sIdx])
	newBotZ, newTopZ := botZ, topZ
	if moveTop {
		newTopZ = topZ + deltaZ
		newH := newTopZ - botZ
		if newH < MinFuselageStationDimM {
			newH = MinFuselageStationDimM
		} else if newH > maxStationDimM {
			newH = maxStationDimM
		}
		newTopZ = botZ + newH
		if math.Abs(newTopZ-topZ) < 1e-7 {
			return orig, false
		}
	} else {
		newBotZ = botZ + deltaZ
		newH := topZ - newBotZ
		if newH < MinFuselageStationDimM {
			newH = MinFuselageStationDimM
		} else if newH > maxStationDimM {
			newH = maxStationDimM
		}
		newBotZ = topZ - newH
		if math.Abs(newBotZ-botZ) < 1e-7 {
			return orig, false
		}
	}

	newH := newTopZ - newBotZ
	newCenterZ := 0.5 * (newBotZ + newTopZ)

	updated := cloneFuselageSpec(orig)
	sec := &updated.Sections[sIdx]
	if len(sec.ContourYZ) >= 3 {
		minZ, maxZ := sec.ContourYZ[0][1], sec.ContourYZ[0][1]
		for _, pt := range sec.ContourYZ[1:] {
			if pt[1] < minZ {
				minZ = pt[1]
			}
			if pt[1] > maxZ {
				maxZ = pt[1]
			}
		}
		curH := maxZ - minZ
		for i := range sec.ContourYZ {
			frac := 0.5
			if curH > 1e-9 {
				frac = (sec.ContourYZ[i][1] - minZ) / curH
			}
			sec.ContourYZ[i][1] = -0.5*newH + frac*newH
		}
	}
	sec.Height = newH
	sec.CenterZ = newCenterZ
	if sec.Shape == "point" && newH > MinFuselageStationDimM+1e-6 {
		sec.Shape = "ellipse"
	}
	return updated, true
}

// ResizeFuselageStationTopSpec moves the top (+Z) perimeter of station sIdx by
// dTop while keeping the bottom (-Z) perimeter fixed, updating Height, CenterZ,
// and ContourYZ (when present).
func ResizeFuselageStationTopSpec(orig model.FuselageSpec, sIdx int, dTop float64) (model.FuselageSpec, bool) {
	return resizeFuselageStationVerticalBoundSpec(orig, sIdx, true, dTop)
}

// ResizeFuselageStationBottomSpec moves the bottom (-Z) perimeter of station sIdx
// by dBot while keeping the top (+Z) perimeter fixed, updating Height, CenterZ,
// and ContourYZ (when present).
func ResizeFuselageStationBottomSpec(orig model.FuselageSpec, sIdx int, dBot float64) (model.FuselageSpec, bool) {
	return resizeFuselageStationVerticalBoundSpec(orig, sIdx, false, dBot)
}

func (c *Controller) commitFuselageStationUpdate(fIdx, sIdx int, cmdID, desc string, orig, updated model.FuselageSpec) bool {
	cmd := &model.FuncCommand{
		CmdID: cmdID,
		Desc:  desc,
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	c.ActiveStation = sIdx
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return true
}

// ResizeFuselageStation commits a 3D ring-perimeter width/height resize on station
// sIdx of fuselage fIdx as a single Undo/Redo command.
func (c *Controller) ResizeFuselageStation(fIdx, sIdx int, newWidth, newHeight float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := ResizeFuselageStationSpec(orig, sIdx, newWidth, newHeight)
	if !ok {
		return false
	}
	return c.commitFuselageStationUpdate(
		fIdx, sIdx,
		fmt.Sprintf("resize-fus-sta-%d-%d", fIdx, sIdx),
		fmt.Sprintf("Resize %s station %d", orig.Name, sIdx+1),
		orig, updated,
	)
}

// ResizeFuselageStationTop commits an independent +Z roof resize on station sIdx
// (keeping the belly fixed) as a single Undo/Redo command.
func (c *Controller) ResizeFuselageStationTop(fIdx, sIdx int, dTop float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := ResizeFuselageStationTopSpec(orig, sIdx, dTop)
	if !ok {
		return false
	}
	return c.commitFuselageStationUpdate(
		fIdx, sIdx,
		fmt.Sprintf("resize-fus-top-%d-%d", fIdx, sIdx),
		fmt.Sprintf("Resize %s station %d top", orig.Name, sIdx+1),
		orig, updated,
	)
}

// ResizeFuselageStationBottom commits an independent -Z belly resize on station sIdx
// (keeping the roof fixed) as a single Undo/Redo command.
func (c *Controller) ResizeFuselageStationBottom(fIdx, sIdx int, dBot float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := ResizeFuselageStationBottomSpec(orig, sIdx, dBot)
	if !ok {
		return false
	}
	return c.commitFuselageStationUpdate(
		fIdx, sIdx,
		fmt.Sprintf("resize-fus-bot-%d-%d", fIdx, sIdx),
		fmt.Sprintf("Resize %s station %d bottom", orig.Name, sIdx+1),
		orig, updated,
	)
}

// MoveFuselageStationXYZSpec shifts station sIdx by (dX, dY, dZ) in local fuselage
// coordinates, clamping StationX between neighboring stations so loops never invert.
func MoveFuselageStationXYZSpec(orig model.FuselageSpec, sIdx int, dX, dY, dZ float64) (model.FuselageSpec, bool) {
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return orig, false
	}
	if math.IsNaN(dX) || math.IsInf(dX, 0) {
		dX = 0
	}
	if math.IsNaN(dY) || math.IsInf(dY, 0) {
		dY = 0
	}
	if math.IsNaN(dZ) || math.IsInf(dZ, 0) {
		dZ = 0
	}
	newX := orig.Sections[sIdx].StationX + dX
	if sIdx > 0 {
		minX := orig.Sections[sIdx-1].StationX + MinFuselageStationGapM
		if newX < minX {
			newX = minX
		}
	}
	if sIdx < len(orig.Sections)-1 {
		maxX := orig.Sections[sIdx+1].StationX - MinFuselageStationGapM
		if newX > maxX {
			newX = maxX
		}
	}
	newY := orig.Sections[sIdx].OffsetY + dY
	newZ := orig.Sections[sIdx].CenterZ + dZ
	if math.Abs(newX-orig.Sections[sIdx].StationX) < 1e-9 &&
		math.Abs(newY-orig.Sections[sIdx].OffsetY) < 1e-9 &&
		math.Abs(newZ-orig.Sections[sIdx].CenterZ) < 1e-9 {
		return orig, false
	}
	updated := cloneFuselageSpec(orig)
	updated.Sections[sIdx].StationX = newX
	updated.Sections[sIdx].OffsetY = newY
	updated.Sections[sIdx].CenterZ = newZ
	return updated, true
}

// MoveFuselageStationXYZ commits a 3D XYZ station loop translation as a single Undo/Redo command.
func (c *Controller) MoveFuselageStationXYZ(fIdx, sIdx int, dX, dY, dZ float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := MoveFuselageStationXYZSpec(orig, sIdx, dX, dY, dZ)
	if !ok {
		return false
	}
	return c.commitFuselageStationUpdate(
		fIdx, sIdx,
		fmt.Sprintf("move-fus-sta-xyz-%d-%d", fIdx, sIdx),
		fmt.Sprintf("Move %s station %d (XYZ)", orig.Name, sIdx+1),
		orig, updated,
	)
}

// ScaleFuselageStationSpec scales station sIdx width by scaleY and height by scaleZ.
func ScaleFuselageStationSpec(orig model.FuselageSpec, sIdx int, scaleY, scaleZ float64) (model.FuselageSpec, bool) {
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return orig, false
	}
	if math.IsNaN(scaleY) || math.IsInf(scaleY, 0) || math.IsNaN(scaleZ) || math.IsInf(scaleZ, 0) {
		return orig, false
	}
	if scaleY <= 0 {
		scaleY = 0.01
	}
	if scaleZ <= 0 {
		scaleZ = 0.01
	}
	origW, origH := FuselageSectionEffectiveDims(orig.Sections[sIdx])
	return ResizeFuselageStationSpec(orig, sIdx, origW*scaleY, origH*scaleZ)
}

// ScaleFuselageStation commits a 3D station loop scale as a single Undo/Redo command.
func (c *Controller) ScaleFuselageStation(fIdx, sIdx int, scaleY, scaleZ float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := ScaleFuselageStationSpec(orig, sIdx, scaleY, scaleZ)
	if !ok {
		return false
	}
	return c.commitFuselageStationUpdate(
		fIdx, sIdx,
		fmt.Sprintf("scale-fus-sta-%d-%d", fIdx, sIdx),
		fmt.Sprintf("Scale %s station %d", orig.Name, sIdx+1),
		orig, updated,
	)
}

// RotateFuselageStationSpec rotates station sIdx cross-section roll (RotateDeg) by dDeg.
func RotateFuselageStationSpec(orig model.FuselageSpec, sIdx int, dDeg float64) (model.FuselageSpec, bool) {
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return orig, false
	}
	if math.IsNaN(dDeg) || math.IsInf(dDeg, 0) || math.Abs(dDeg) < 1e-6 {
		return orig, false
	}
	nextDeg := orig.Sections[sIdx].RotateDeg + dDeg
	for nextDeg > 180.0 {
		nextDeg -= 360.0
	}
	for nextDeg < -180.0 {
		nextDeg += 360.0
	}
	if math.Abs(nextDeg-orig.Sections[sIdx].RotateDeg) < 1e-6 {
		return orig, false
	}
	updated := cloneFuselageSpec(orig)
	updated.Sections[sIdx].RotateDeg = nextDeg
	return updated, true
}

// RotateFuselageStation commits a 3D station loop rotation as a single Undo/Redo command.
func (c *Controller) RotateFuselageStation(fIdx, sIdx int, dDeg float64) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	updated, ok := RotateFuselageStationSpec(orig, sIdx, dDeg)
	if !ok {
		return false
	}
	return c.commitFuselageStationUpdate(
		fIdx, sIdx,
		fmt.Sprintf("rot-fus-sta-%d-%d", fIdx, sIdx),
		fmt.Sprintf("Rotate %s station %d", orig.Name, sIdx+1),
		orig, updated,
	)
}
