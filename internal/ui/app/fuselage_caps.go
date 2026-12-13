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

const (
	// ExtrudedFuselageCapSections is the number of real cosine-spaced editable
	// FuselageSections extruded per front/rear cap for ripple-free Class-A lofts.
	ExtrudedFuselageCapSections = 6
	// DefaultFuselageCapSharpness is the default hemispherical/elliptical dome
	// sharpness parameter (0.50 = Round dome, 0.75 = Tangent Ogive, 1.00 = Sharp Point).
	DefaultFuselageCapSharpness = 0.5
	// MinFuselageCapSharpness is the blunt hemispherical dome bound.
	MinFuselageCapSharpness = 0.5
	// MaxFuselageCapSharpness is the linear sharp-cone point bound.
	MaxFuselageCapSharpness = 1.0
	// FuselageCapPoleMaxDimM is the max end width/height treated as a closed pole.
	FuselageCapPoleMaxDimM = 0.005
)

// ClampFuselageCapSharpness clamps sharpness s into [0.5, 1.0].
func ClampFuselageCapSharpness(s float64) float64 {
	if math.IsNaN(s) || math.IsInf(s, 0) {
		return DefaultFuselageCapSharpness
	}
	if s < MinFuselageCapSharpness {
		return MinFuselageCapSharpness
	}
	if s > MaxFuselageCapSharpness {
		return MaxFuselageCapSharpness
	}
	return s
}

// FuselageCapSharpnessProfile evaluates the continuous cap radial profile
// r(t) = (1 - t^p)^(1/q) for normalized axial distance t in [0, 1] (0=shoulder,
// 1=pole) and sharpness s in [0.5, 1.0]:
//   - s = 0.50 -> p=2, q=2 -> r(t) = sqrt(1 - t^2)   (hemispherical dome / round)
//   - s = 0.75 -> p=2, q=1 -> r(t) = 1 - t^2         (tangent ogive)
//   - s = 1.00 -> p=1, q=1 -> r(t) = 1 - t           (sharp linear cone / point)
func FuselageCapSharpnessProfile(t, sharpness float64) float64 {
	if math.IsNaN(t) || t <= 0 {
		return 1.0
	}
	if t >= 1 {
		return 0.0
	}
	s := ClampFuselageCapSharpness(sharpness)
	var p, q float64
	if s <= 0.75 {
		w := (s - 0.5) / 0.25
		p = 2.0
		q = 2.0 - w // 2.0 -> 1.0
	} else {
		w := (s - 0.75) / 0.25
		p = 2.0 - w // 2.0 -> 1.0
		q = 1.0
	}
	base := 1.0 - math.Pow(t, p)
	if base <= 0 {
		return 0.0
	}
	return math.Pow(base, 1.0/q)
}

// FuselageCapSharpnessLabel formats a concise HUD readout for cap sharpness.
func FuselageCapSharpnessLabel(sharpness float64) string {
	s := ClampFuselageCapSharpness(sharpness)
	switch {
	case s <= 0.55:
		return fmt.Sprintf("ROUND (%.2f)", s)
	case s >= 0.95:
		return fmt.Sprintf("POINT (%.2f)", s)
	default:
		return fmt.Sprintf("OGIVE (%.2f)", s)
	}
}

func fuselageCapSampleT(k, count int, sharpness float64) float64 {
	if count <= 1 || k >= count {
		return 1.0
	}
	if k <= 0 {
		return 0.0
	}
	tCos := math.Sin(float64(k) * math.Pi / (2.0 * float64(count)))
	tLin := float64(k) / float64(count)
	u := (ClampFuselageCapSharpness(sharpness) - MinFuselageCapSharpness) / (MaxFuselageCapSharpness - MinFuselageCapSharpness)
	return tCos + u*(tLin-tCos)
}

// DefaultFuselageCapLength returns the default smooth rounded cap length
// (0.75 * endRadius, floored so 6 extruded stations remain strictly monotonic).
func DefaultFuselageCapLength(sec model.FuselageSection) float64 {
	r := model.FuselageSectionMaxRadius(sec)
	if r < 0.02 {
		r = 0.25
	}
	return math.Max(float64(ExtrudedFuselageCapSections)*MinFuselageStationGapM+0.01, 0.75*r)
}

func isCapPoleSectionApp(sec model.FuselageSection) bool {
	if sec.Shape == "point" {
		return true
	}
	if len(sec.ContourYZ) >= 3 {
		return 2.0*model.FuselageSectionMaxRadius(sec) <= FuselageCapPoleMaxDimM
	}
	return math.Max(sec.Width, sec.Height) <= FuselageCapPoleMaxDimM
}

// DetectFuselageEndCapRange detects whether the front (!isRear) or rear (isRear)
// end of fuselage f already terminates in a contiguous monotonic taper cap
// ending at a closed pole (e.g., an extruded cap or Sphere/Pod hemisphere).
func DetectFuselageEndCapRange(f model.FuselageSpec, isRear bool) (shoulderIdx, capCount int, origLen, origDroopZ, estSharpness float64, ok bool) {
	n := len(f.Sections)
	if n < 3 {
		return -1, 0, 0, 0, DefaultFuselageCapSharpness, false
	}
	tipIdx := 0
	step := 1
	if isRear {
		tipIdx = n - 1
		step = -1
	}
	if !isCapPoleSectionApp(f.Sections[tipIdx]) {
		return -1, 0, 0, 0, DefaultFuselageCapSharpness, false
	}

	idx := tipIdx
	prevR := model.FuselageSectionMaxRadius(f.Sections[idx])
	for {
		next := idx + step
		if next < 0 || next >= n {
			break
		}
		nextR := model.FuselageSectionMaxRadius(f.Sections[next])
		if nextR <= prevR+1e-4 {
			break
		}
		idx = next
		prevR = nextR
	}
	shoulderIdx = idx
	if isRear {
		capCount = tipIdx - shoulderIdx
	} else {
		capCount = shoulderIdx - tipIdx
	}
	if capCount < 1 || prevR <= 0.01 {
		return -1, 0, 0, 0, DefaultFuselageCapSharpness, false
	}
	origLen = math.Abs(f.Sections[tipIdx].StationX - f.Sections[shoulderIdx].StationX)
	if origLen <= 1e-4 {
		return -1, 0, 0, 0, DefaultFuselageCapSharpness, false
	}
	origDroopZ = f.Sections[tipIdx].CenterZ - f.Sections[shoulderIdx].CenterZ

	estSharpness = DefaultFuselageCapSharpness
	if capCount >= 2 {
		midStep := capCount / 2
		midIdx := shoulderIdx - step*midStep
		tMid := math.Abs(f.Sections[midIdx].StationX-f.Sections[shoulderIdx].StationX) / origLen
		rMid := model.FuselageSectionMaxRadius(f.Sections[midIdx]) / prevR
		if tMid > 0.05 && tMid < 0.95 {
			lo, hi := MinFuselageCapSharpness, MaxFuselageCapSharpness
			for iter := 0; iter < 20; iter++ {
				mid := 0.5 * (lo + hi)
				if FuselageCapSharpnessProfile(tMid, mid) > rMid {
					lo = mid
				} else {
					hi = mid
				}
			}
			estSharpness = 0.5 * (lo + hi)
		}
	}
	return shoulderIdx, capCount, origLen, origDroopZ, estSharpness, true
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

func buildFuselageCapRingSections(
	shoulderSec model.FuselageSection,
	isRear bool,
	numCapSections int,
	capLenM, droopZ, sharpness float64,
) []model.FuselageSection {
	var cy, cz, contourMaxR float64
	hasContour := len(shoulderSec.ContourYZ) >= 3
	if hasContour {
		cy, cz = contourCentroidYZApp(shoulderSec.ContourYZ)
		for _, pt := range shoulderSec.ContourYZ {
			if d := math.Hypot(pt[0]-cy, pt[1]-cz); d > contourMaxR {
				contourMaxR = d
			}
		}
	}
	sharp := ClampFuselageCapSharpness(sharpness)
	capSecs := make([]model.FuselageSection, numCapSections)
	for k := 1; k <= numCapSections; k++ {
		t := fuselageCapSampleT(k, numCapSections, sharp)
		r := FuselageCapSharpnessProfile(t, sharp)
		droopFrac := 1.0 - r

		sec := cloneFuselageSectionApp(shoulderSec)
		sec.OpenLoop = false
		if isRear {
			sec.StationX = shoulderSec.StationX + t*capLenM
		} else {
			sec.StationX = shoulderSec.StationX - t*capLenM
		}
		sec.CenterZ = shoulderSec.CenterZ + droopZ*droopFrac
		sec.Width = math.Max(MinFuselageEndTipDimM, shoulderSec.Width*r)
		sec.Height = math.Max(MinFuselageEndTipDimM, shoulderSec.Height*r)
		if k == numCapSections {
			sec.Width = MinFuselageEndTipDimM
			sec.Height = MinFuselageEndTipDimM
			if !hasContour {
				sec.Shape = "point"
			}
		} else if sec.Shape == "point" {
			sec.Shape = "ellipse"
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
			scaled := make([][2]float64, len(shoulderSec.ContourYZ))
			for i, pt := range shoulderSec.ContourYZ {
				scaled[i] = [2]float64{
					cy + cScale*(pt[0]-cy),
					cz + cScale*(pt[1]-cz),
				}
			}
			sec.ContourYZ = scaled
		}
		capSecs[k-1] = sec
	}
	return capSecs
}

// BuildExtrudedFuselageCapSpec extrudes 6 real, editable cosine-spaced
// hemispherical/elliptical FuselageSections ahead of Sections[0] (!isRear) or
// behind Sections[last] (isRear) converging to a watertight closed pole,
// with optional smooth CenterZ droop.
func BuildExtrudedFuselageCapSpec(orig model.FuselageSpec, isRear bool, capLenM, droopZ float64) (model.FuselageSpec, int, bool) {
	return BuildExtrudedFuselageCapSpecWithSharpness(orig, isRear, capLenM, droopZ, DefaultFuselageCapSharpness)
}

// BuildExtrudedFuselageCapSpecWithSharpness extrudes 6 real, editable cap
// FuselageSections shaped by r(t) = (1 - t^p)^(1/q) for sharpness in [0.5, 1.0].
func BuildExtrudedFuselageCapSpecWithSharpness(orig model.FuselageSpec, isRear bool, capLenM, droopZ, sharpness float64) (model.FuselageSpec, int, bool) {
	if len(orig.Sections) == 0 || math.IsNaN(capLenM) || math.IsInf(capLenM, 0) || capLenM <= 1e-4 {
		return orig, -1, false
	}
	if math.IsNaN(droopZ) || math.IsInf(droopZ, 0) {
		droopZ = 0
	}
	const numCapSections = ExtrudedFuselageCapSections
	minLen := float64(numCapSections)*MinFuselageStationGapM + 0.005
	if capLenM < minLen {
		capLenM = minLen
	}

	endIdx := 0
	if isRear {
		endIdx = len(orig.Sections) - 1
	}
	endSec := orig.Sections[endIdx]
	capSecs := buildFuselageCapRingSections(endSec, isRear, numCapSections, capLenM, droopZ, sharpness)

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

// ReshapeFuselageCapSpec proportionally stretches/compresses all detected cap
// rings on the front (!isRear) or rear (isRear) end of orig as one smooth unit
// without pulling a nipple step. When applySharpness is true, it also morphs
// the cap's radial profile continuously along r(t) = (1 - t^p)^(1/q) for
// sharpness in [0.5, 1.0].
func ReshapeFuselageCapSpec(orig model.FuselageSpec, isRear bool, targetLenM, targetDroopZ, sharpness float64, applySharpness bool) (model.FuselageSpec, int, bool) {
	if math.IsNaN(targetLenM) || math.IsInf(targetLenM, 0) {
		return orig, -1, false
	}
	if math.IsNaN(targetDroopZ) || math.IsInf(targetDroopZ, 0) {
		targetDroopZ = 0
	}
	shoulderIdx, capCount, origLen, origDroopZ, _, ok := DetectFuselageEndCapRange(orig, isRear)
	if !ok || capCount < 1 {
		return orig, -1, false
	}
	minLen := float64(capCount)*MinFuselageStationGapM + 0.005
	if targetLenM < minLen {
		targetLenM = minLen
	}
	updated := cloneFuselageSpec(orig)
	shoulder := updated.Sections[shoulderIdx]
	tipIdx := 0
	if isRear {
		tipIdx = len(updated.Sections) - 1
	}

	if applySharpness {
		capSecs := buildFuselageCapRingSections(shoulder, isRear, capCount, targetLenM, targetDroopZ, sharpness)
		if isRear {
			for k := 0; k < capCount; k++ {
				updated.Sections[shoulderIdx+1+k] = capSecs[k]
			}
			EnsureMonotonicFuselageStations(&updated, -1)
		} else {
			for k := 0; k < capCount; k++ {
				updated.Sections[shoulderIdx-1-k] = capSecs[k]
			}
			EnsureMonotonicFuselageStations(&updated, +1)
		}
		return updated, tipIdx, true
	}

	// Pure proportional stretch/compress + droop shift preserving any custom per-ring edits.
	shoulderR := model.FuselageSectionMaxRadius(shoulder)
	droopDelta := targetDroopZ - origDroopZ
	for k := 1; k <= capCount; k++ {
		sIdx := shoulderIdx - k
		if isRear {
			sIdx = shoulderIdx + k
		}
		sec := &updated.Sections[sIdx]
		t := math.Abs(orig.Sections[sIdx].StationX-shoulder.StationX) / origLen
		if k == capCount {
			t = 1.0
		}
		if isRear {
			sec.StationX = shoulder.StationX + t*targetLenM
		} else {
			sec.StationX = shoulder.StationX - t*targetLenM
		}
		rFrac := 0.0
		if shoulderR > 1e-9 && k < capCount {
			rFrac = math.Min(1.0, math.Max(0.0, model.FuselageSectionMaxRadius(orig.Sections[sIdx])/shoulderR))
		}
		sec.CenterZ = orig.Sections[sIdx].CenterZ + droopDelta*(1.0-rFrac)
	}
	if isRear {
		EnsureMonotonicFuselageStations(&updated, -1)
	} else {
		EnsureMonotonicFuselageStations(&updated, +1)
	}
	return updated, tipIdx, true
}

// ExtrudeFuselageCap commits 6 real, editable cosine-tapered rounding sections
// onto the front (!isRear) or rear (isRear) of fuselage fIdx as a single
// Undo/Redo command. Passing capLenM <= 0 uses DefaultFuselageCapLength.
func (c *Controller) ExtrudeFuselageCap(fIdx int, isRear bool, capLenM, droopZ float64) bool {
	return c.ExtrudeFuselageCapWithSharpness(fIdx, isRear, capLenM, droopZ, DefaultFuselageCapSharpness)
}

// ExtrudeFuselageCapWithSharpness commits 6 real, editable cap sections with
// sharpness in [0.5, 1.0] as a single Undo/Redo command.
func (c *Controller) ExtrudeFuselageCapWithSharpness(fIdx int, isRear bool, capLenM, droopZ, sharpness float64) bool {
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
	updated, tipIdx, ok := BuildExtrudedFuselageCapSpecWithSharpness(orig, isRear, capLenM, droopZ, sharpness)
	if !ok {
		return false
	}
	endTag := "front"
	if isRear {
		endTag = "rear"
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("extrude-fus-cap-%s-%d-%d", endTag, fIdx, len(updated.Sections)),
		Desc:  fmt.Sprintf("Round %s %s cap (%d stations)", orig.Name, endTag, ExtrudedFuselageCapSections),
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

// ReshapeFuselageCap commits a proportional whole-cap length/droop/sharpness
// sculpt on an existing front or rear cap as a single Undo/Redo command.
func (c *Controller) ReshapeFuselageCap(fIdx int, isRear bool, targetLenM, targetDroopZ, sharpness float64, applySharpness bool) bool {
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
	updated, tipIdx, ok := ReshapeFuselageCapSpec(orig, isRear, targetLenM, targetDroopZ, sharpness, applySharpness)
	if !ok {
		return false
	}
	endTag := "front"
	if isRear {
		endTag = "rear"
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("reshape-fus-cap-%s-%d", endTag, fIdx),
		Desc:  fmt.Sprintf("Sculpt %s %s cap", orig.Name, endTag),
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
