package app

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// SetFuselageEndCap updates a fuselage's front or rear end-cap type and axial
// length with a single reversible Undo/Redo entry and live geometry refresh.
func (c *Controller) SetFuselageEndCap(fIdx int, isRear bool, capType string, capLenM float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	if math.IsNaN(capLenM) || math.IsInf(capLenM, 0) {
		return false
	}
	normType := model.NormalizeFuselageCapType(capType)
	if capType != "" && normType == "" {
		return false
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

	f := cur.Geometry.Fuselages[fIdx]
	var origType string
	var origLen float64
	var origOpen bool
	if isRear {
		origType = f.RearCapType
		origLen = f.RearCapLenM
		origOpen = f.OpenAft
	} else {
		origType = f.FrontCapType
		origLen = f.FrontCapLenM
		origOpen = f.OpenNose
	}

	nextOpen := origOpen
	if normType != "" {
		nextOpen = normType == model.FuselageCapOpen
	}
	if normType == origType && math.Abs(nextLen-origLen) < 1e-6 && nextOpen == origOpen {
		return false
	}

	endTag := "front"
	endTitle := "front"
	if isRear {
		endTag = "rear"
		endTitle = "rear"
	}
	descType := normType
	if descType == "" {
		descType = "default"
	}
	name := f.Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("fus-cap-%s-%d", endTag, fIdx),
		Desc:  fmt.Sprintf("Set %s %s cap to %s", name, endTitle, descType),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				if isRear {
					m.Geometry.Fuselages[fIdx].RearCapType = normType
					m.Geometry.Fuselages[fIdx].RearCapLenM = nextLen
					m.Geometry.Fuselages[fIdx].OpenAft = nextOpen
				} else {
					m.Geometry.Fuselages[fIdx].FrontCapType = normType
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

// DefaultFuselageCapLength returns the default smooth rounded cap length
// (0.75 * endRadius, floored so 3 extruded stations remain strictly monotonic).
func DefaultFuselageCapLength(sec model.FuselageSection) float64 {
	r := model.FuselageSectionMaxRadius(sec)
	if r < 0.02 {
		r = 0.25
	}
	return math.Max(3.0*MinFuselageStationGapM+0.01, 0.75*r)
}

func contourCentroidYZApp(pts [][2]float64) (float64, float64) {
	var sumY, sumZ float64
	var count int
	for _, pt := range pts {
		if math.IsNaN(pt[0]) || math.IsInf(pt[0], 0) || math.IsNaN(pt[1]) || math.IsInf(pt[1], 0) {
			continue
		}
		sumY += pt[0]
		sumZ += pt[1]
		count++
	}
	if count == 0 {
		return 0, 0
	}
	inv := 1.0 / float64(count)
	return sumY * inv, sumZ * inv
}

// BuildExtrudedFuselageCapSpec extrudes 3 real, editable cosine-spaced
// hemispherical/elliptical FuselageSections ahead of Sections[0] (!isRear) or
// behind Sections[last] (isRear) converging to a watertight closed tip
// (<= 0.002 m), with optional smooth CenterZ droop. Legacy synthetic cap fields
// on the extruded end are cleared so the mesh never double-caps.
func BuildExtrudedFuselageCapSpec(orig model.FuselageSpec, isRear bool, capLenM, droopZ float64) (model.FuselageSpec, int, bool) {
	if len(orig.Sections) == 0 || math.IsNaN(capLenM) || math.IsInf(capLenM, 0) || capLenM <= 1e-4 {
		return orig, -1, false
	}
	if math.IsNaN(droopZ) || math.IsInf(droopZ, 0) {
		droopZ = 0
	}
	const numCapSections = 3
	minLen := float64(numCapSections)*MinFuselageStationGapM + 0.005
	if capLenM < minLen {
		capLenM = minLen
	}

	endIdx := 0
	if isRear {
		endIdx = len(orig.Sections) - 1
	}
	endSec := orig.Sections[endIdx]

	var cy, cz, contourMaxR float64
	hasContour := len(endSec.ContourYZ) >= 3
	if hasContour {
		cy, cz = contourCentroidYZApp(endSec.ContourYZ)
		for _, pt := range endSec.ContourYZ {
			if d := math.Hypot(pt[0]-cy, pt[1]-cz); d > contourMaxR {
				contourMaxR = d
			}
		}
	}

	capSecs := make([]model.FuselageSection, numCapSections)
	for k := 1; k <= numCapSections; k++ {
		t := 1.0
		if k < numCapSections {
			t = math.Sin(float64(k) * math.Pi / (2.0 * float64(numCapSections)))
		}
		r := math.Sqrt(math.Max(0, 1.0-t*t))
		droopFrac := 1.0 - r

		sec := cloneFuselageSectionApp(endSec)
		sec.OpenLoop = false
		if isRear {
			sec.StationX = endSec.StationX + t*capLenM
		} else {
			sec.StationX = endSec.StationX - t*capLenM
		}
		sec.CenterZ = endSec.CenterZ + droopZ*droopFrac
		sec.Width = math.Max(MinFuselageEndTipDimM, endSec.Width*r)
		sec.Height = math.Max(MinFuselageEndTipDimM, endSec.Height*r)
		if k == numCapSections {
			sec.Width = MinFuselageEndTipDimM
			sec.Height = MinFuselageEndTipDimM
		}
		if hasContour {
			cScale := r
			if k == numCapSections {
				if contourMaxR > 1e-9 {
					cScale = (0.5 * MinFuselageEndTipDimM) / contourMaxR
				} else {
					cScale = 0
				}
			}
			scaled := make([][2]float64, len(endSec.ContourYZ))
			for i, pt := range endSec.ContourYZ {
				scaled[i] = [2]float64{
					cy + cScale*(pt[0]-cy),
					cz + cScale*(pt[1]-cz),
				}
			}
			sec.ContourYZ = scaled
		}
		capSecs[k-1] = sec
	}

	updated := cloneFuselageSpec(orig)
	nextSecs := make([]model.FuselageSection, 0, len(orig.Sections)+numCapSections)
	tipIdx := 0
	if isRear {
		nextSecs = append(nextSecs, updated.Sections...)
		nextSecs = append(nextSecs, capSecs...)
		updated.RearCapType = ""
		updated.RearCapLenM = 0
		updated.OpenAft = false
		updated.Sections = nextSecs
		EnsureMonotonicFuselageStations(&updated, -1)
		tipIdx = len(updated.Sections) - 1
	} else {
		for k := numCapSections - 1; k >= 0; k-- {
			nextSecs = append(nextSecs, capSecs[k])
		}
		nextSecs = append(nextSecs, updated.Sections...)
		updated.FrontCapType = ""
		updated.FrontCapLenM = 0
		updated.OpenNose = false
		updated.Sections = nextSecs
		EnsureMonotonicFuselageStations(&updated, +1)
		tipIdx = 0
	}
	return updated, tipIdx, true
}

// ExtrudeFuselageCap commits 3 real, editable cosine-tapered rounding sections
// onto the front (!isRear) or rear (isRear) of fuselage fIdx as a single
// Undo/Redo command. Passing capLenM <= 0 uses DefaultFuselageCapLength.
func (c *Controller) ExtrudeFuselageCap(fIdx int, isRear bool, capLenM, droopZ float64) bool {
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
	if len(orig.Sections) == 0 {
		return false
	}
	if capLenM <= 0 {
		endIdx := 0
		if isRear {
			endIdx = len(orig.Sections) - 1
		}
		capLenM = DefaultFuselageCapLength(orig.Sections[endIdx])
	}
	updated, tipIdx, ok := BuildExtrudedFuselageCapSpec(orig, isRear, capLenM, droopZ)
	if !ok {
		return false
	}
	endTag := "front"
	if isRear {
		endTag = "rear"
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("extrude-fus-cap-%s-%d-%d", endTag, fIdx, len(updated.Sections)),
		Desc:  fmt.Sprintf("Round %s %s cap (3 stations)", orig.Name, endTag),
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
	if tipIdx >= 0 {
		c.ActiveStation = tipIdx
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return true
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
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("resize-fus-sta-%d-%d", fIdx, sIdx),
		Desc:  fmt.Sprintf("Resize %s station %d", orig.Name, sIdx+1),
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
