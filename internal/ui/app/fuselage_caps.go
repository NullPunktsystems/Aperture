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
