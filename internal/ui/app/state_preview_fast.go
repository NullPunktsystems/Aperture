package app

import (
	"slices"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type previewHWMatch struct {
	partIdx int
	mirrorY bool
}

// previewDragCache holds drag-session-scoped pre-indexed vertices, hardware
// part indices, and linear CG sensitivity so every Move-Drag frame runs in
// O(movedVerts) with zero AircraftModel.Clone, zero re-loft, and zero full
// mass/inertia recomputation.
type previewDragCache struct {
	baseScene *scene.Scene
	compIDs   []uint32
	hwIDs     []string

	vertIdx   *scene.ComponentVertIndex
	hwMatches []previewHWMatch

	hasLastDelta bool
	lastDelta    math3d.Vec3

	hasMassBaseline bool
	baseHWMass      hardware.BuiltUpMassReport
	baseMass        mass.InertiaState
	cgSens          math3d.Vec3
}

func (d *previewDragCache) matches(base *scene.Scene, compIDs []uint32, hwIDs []string) bool {
	if d == nil || d.baseScene != base {
		return false
	}
	return slices.Equal(d.compIDs, compIDs) && slices.Equal(d.hwIDs, hwIDs)
}

func (c *Controller) buildPreviewDragCache(
	base *scene.Scene,
	cur *model.AircraftModel,
	hwLayout *hardware.HardwareLayout,
	compIDs []uint32,
	hwIDs []string,
) *previewDragCache {
	dc := &previewDragCache{
		baseScene: base,
		compIDs:   append([]uint32(nil), compIDs...),
		hwIDs:     append([]string(nil), hwIDs...),
	}
	if base == nil {
		return dc
	}

	if len(compIDs) > 0 && base.Primary != nil {
		compSet := make(map[uint32]bool, len(compIDs))
		symSet := make(map[uint32]bool, len(compIDs))
		for _, cid := range compIDs {
			if cid > 0 {
				compSet[cid] = true
				if isAirframeCompSymmetric(cur, cid) {
					symSet[cid] = true
				}
			}
		}
		if len(compSet) > 0 {
			dc.vertIdx = scene.BuildComponentVertIndex(base.Primary, compSet, symSet)
		}
	}

	if len(hwIDs) > 0 && len(base.HardwareParts) > 0 {
		hwTargetCompIDs := make(map[uint32]bool, len(hwIDs)*2)
		hwMirrorCompIDs := make(map[uint32]bool, len(hwIDs))
		hwSymByID := make(map[string]bool, len(hwIDs))
		if hwLayout != nil {
			for _, id := range hwIDs {
				if it := hwLayout.Find(id); it != nil {
					hwSymByID[id] = it.Symmetric
				}
				cids := resolveAllCompIDsInHardwareLayout(hwLayout, id)
				for idx, cid := range cids {
					hwTargetCompIDs[cid] = true
					if idx > 0 {
						hwMirrorCompIDs[cid] = true
					}
				}
			}
		}
		for i, mp := range base.HardwareParts {
			if mp.Mesh == nil {
				continue
			}
			matched := false
			mirrorY := false
			for cid := range hwTargetCompIDs {
				if hasMeshCompID(mp.Mesh, cid) {
					matched = true
					if hwMirrorCompIDs[cid] {
						mirrorY = true
					}
					break
				}
			}
			if !matched {
				for _, id := range hwIDs {
					if id != "" && strings.Contains(mp.Role, id) {
						matched = true
						if hwSymByID[id] && mp.Mesh.BBox.Center().Y < -1e-4 {
							mirrorY = true
						}
						break
					}
				}
			}
			if matched {
				dc.hwMatches = append(dc.hwMatches, previewHWMatch{partIdx: i, mirrorY: mirrorY})
			}
		}
	}

	// Calibrate exact linear CG sensitivity once at drag start so every drag tick
	// updates LiveHWMass.CG and LiveMass.CG in O(1) with zero model clones.
	if cur != nil {
		c.calibratePreviewDragMass(dc, cur, hwLayout, compIDs, hwIDs)
	}
	return dc
}

func (c *Controller) calibratePreviewDragMass(
	dc *previewDragCache,
	cur *model.AircraftModel,
	hwLayout *hardware.HardwareLayout,
	compIDs []uint32,
	hwIDs []string,
) {
	if c == nil || dc == nil || cur == nil {
		return
	}
	c.mu.RLock()
	baseHWMass := c.LiveHWMass
	baseMass := c.LiveMass
	matID := ""
	if c.ActiveLivery != nil {
		matID = c.ActiveLivery.ComponentMaterials["fuselage"]
	}
	c.mu.RUnlock()

	suppressed := c.SuppressedFeaturesSnapshot()
	evalCG := func(m *model.AircraftModel, hw *hardware.HardwareLayout) (math3d.Vec3, hardware.BuiltUpMassReport, mass.InertiaState) {
		effM, effHW := FilterSuppressedAircraft(m, hw, suppressed)
		massRep := hardware.ComputeBuiltUpMass(effM, effHW, matID)
		rollup, _ := c.buildLiveMassRollup(effM, effHW, matID)
		if len(effM.MassItems) == 0 && rollup.HasMass {
			syncBuiltUpReportWithRollup(&massRep, rollup)
		}
		return massRep.CG, massRep, rollup.Inertia
	}

	var hwBase *hardware.HardwareLayout
	if hwLayout != nil {
		hwBase = hwLayout.Clone()
	}
	cg0, rep0, mass0 := evalCG(cur, hwBase)

	unitDelta := math3d.Vec3{X: 1, Y: 1, Z: 1}
	shiftedM := cur
	if len(compIDs) > 0 {
		shiftedM = cloneModelWithTranslatedComps(cur, compIDs, unitDelta)
	}
	var shiftedHW *hardware.HardwareLayout
	if hwLayout != nil {
		shiftedHW = hwLayout.Clone()
		for _, id := range hwIDs {
			if it := shiftedHW.Find(id); it != nil {
				it.PositionCAD = it.PositionCAD.Add(unitDelta)
			}
		}
	}
	cg1, _, _ := evalCG(shiftedM, shiftedHW)

	if baseHWMass.TotalMassKg <= 0 {
		baseHWMass = rep0
	}
	if baseMass.MassKg <= 0 {
		baseMass = mass0
	}
	dc.hasMassBaseline = true
	dc.baseHWMass = baseHWMass
	dc.baseMass = baseMass
	dc.cgSens = cg1.Sub(cg0)
}

func (c *Controller) applyPreviewDragMassDelta(dc *previewDragCache, delta math3d.Vec3) {
	if dc == nil || !dc.hasMassBaseline {
		return
	}
	shift := math3d.Vec3{
		X: dc.cgSens.X * delta.X,
		Y: dc.cgSens.Y * delta.Y,
		Z: dc.cgSens.Z * delta.Z,
	}
	c.mu.Lock()
	c.LiveHWMass = dc.baseHWMass
	c.LiveHWMass.CG = dc.baseHWMass.CG.Add(shift)
	c.LiveMass = dc.baseMass
	c.LiveMass.CGCAD = dc.baseMass.CGCAD.Add(shift)
	c.mu.Unlock()
}

// FullRebuildCount returns the number of full primary-mesh OML rebuilds
// executed by RebuildScene (used by tests to prove Move-Drag runs 0 re-lofts).
func (c *Controller) FullRebuildCount() uint64 {
	if c == nil {
		return 0
	}
	return c.fullRebuildCount.Load()
}
