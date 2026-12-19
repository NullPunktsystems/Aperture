package app

import (
	"context"
	"image/color"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

type compCenterCacheKey struct {
	compID   uint32
	sideSign int8
}

const (
	sceneFNVOffset64 uint64 = 14695981039346656037
	sceneFNVPrime64  uint64 = 1099511628211
)

func sceneHashU64(h, v uint64) uint64 {
	for i := 0; i < 8; i++ {
		h ^= (v >> (i * 8)) & 0xff
		h *= sceneFNVPrime64
	}
	return h
}

func sceneHashF64(h uint64, v float64) uint64 {
	return sceneHashU64(h, math.Float64bits(v))
}

func sceneHashBool(h uint64, b bool) uint64 {
	if b {
		h ^= 1
	}
	return h * sceneFNVPrime64
}

func sceneHashStr(h uint64, s string) uint64 {
	h = sceneHashU64(h, uint64(len(s)))
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= sceneFNVPrime64
	}
	return h
}

func movingPartsCacheKey(m *model.AircraftModel, rig *kinematics.RigState, wingAlbedo color.RGBA, activeRef string) uint64 {
	h := sceneFNVOffset64
	if m != nil {
		h = sceneHashStr(h, string(m.Revision))
	}
	h = sceneHashStr(h, activeRef)
	h = sceneHashU64(h, uint64(wingAlbedo.R)|uint64(wingAlbedo.G)<<8|uint64(wingAlbedo.B)<<16|uint64(wingAlbedo.A)<<24)
	if rig == nil {
		return sceneHashBool(h, false)
	}
	h = sceneHashBool(h, true)
	h = sceneHashU64(h, uint64(len(rig.Parts)))
	for _, p := range rig.Parts {
		h = sceneHashStr(h, p.ID)
		h = sceneHashStr(h, string(p.Kind))
		h = sceneHashF64(h, rig.EffectiveAngleDeg(p))
		h = sceneHashF64(h, p.DefaultDeg)
	}
	return h
}

func aeroOverlayCacheKey(m *model.AircraftModel, aero LiveAeroState) uint64 {
	h := sceneFNVOffset64
	if m != nil {
		h = sceneHashStr(h, string(m.Revision))
	}
	h = sceneHashF64(h, aero.Mach)
	h = sceneHashF64(h, aero.CruiseCL)
	h = sceneHashU64(h, uint64(aero.PanelSpanN))
	h = sceneHashU64(h, uint64(aero.PanelChordN))
	h = sceneHashU64(h, uint64(len(aero.PanelDCp)))
	for _, v := range aero.PanelDCp {
		h = sceneHashF64(h, v)
	}
	return h
}

func primaryMeshCacheKey(m *model.AircraftModel, defl scene.ControlDeflections, skipComps map[uint32]bool, isPreview bool) (uint64, bool) {
	if isPreview || m == nil || m.Revision == "" {
		return 0, false
	}
	h := sceneFNVOffset64
	h = sceneHashStr(h, string(m.Revision))
	h = sceneHashF64(h, defl.FlapDeg)
	h = sceneHashF64(h, defl.SlatDeg)
	h = sceneHashF64(h, defl.AileronDeg)
	h = sceneHashF64(h, defl.ElevatorDeg)
	h = sceneHashF64(h, defl.RudderDeg)
	h = sceneHashF64(h, defl.SpeedbrakeDeg)
	h = sceneHashStr(h, defl.SelectedControlID)
	if len(skipComps) > 0 {
		var xorAcc, sumAcc uint64
		for cid, skip := range skipComps {
			if skip {
				v := uint64(cid) + 1
				xorAcc ^= v * 0x9e3779b97f4a7c15
				sumAcc += v
			}
		}
		h = sceneHashU64(h, xorAcc)
		h = sceneHashU64(h, sumAcc)
	}
	return h, true
}

func hardwareCacheKey(layout *hardware.HardwareLayout, clashSet, skipHW map[string]bool) uint64 {
	h := sceneFNVOffset64
	if layout == nil {
		return sceneHashBool(h, false)
	}
	h = sceneHashBool(h, true)
	h = sceneHashF64(h, layout.FuelFraction)
	h = sceneHashU64(h, uint64(len(layout.Items)))
	for _, it := range layout.Items {
		h = sceneHashStr(h, it.ID)
		h = sceneHashStr(h, it.CatalogID)
		h = sceneHashStr(h, string(it.Category))
		h = sceneHashStr(h, string(it.Mount))
		h = sceneHashBool(h, it.Symmetric)
		h = sceneHashF64(h, it.PositionCAD.X)
		h = sceneHashF64(h, it.PositionCAD.Y)
		h = sceneHashF64(h, it.PositionCAD.Z)
		h = sceneHashF64(h, it.RotationDeg.X)
		h = sceneHashF64(h, it.RotationDeg.Y)
		h = sceneHashF64(h, it.RotationDeg.Z)
		h = sceneHashF64(h, it.LengthM)
		h = sceneHashF64(h, it.WidthM)
		h = sceneHashF64(h, it.HeightM)
		h = sceneHashF64(h, it.DryMassKg)
		h = sceneHashF64(h, it.FuelCapacityKg)
		h = sceneHashF64(h, it.FuelFraction)
		h = sceneHashF64(h, it.ThrustSLkN)
		h = sceneHashF64(h, it.PowerGenKW)
		h = sceneHashF64(h, it.PowerDrawKW)
		h = sceneHashF64(h, it.HeatRejectKW)
		h = sceneHashF64(h, it.CoolingCapKW)
		h = sceneHashF64(h, it.DragAreaM2)
		h = sceneHashF64(h, it.RCSBoostDBsm)
		h = sceneHashF64(h, it.CaptureAreaM2)
		h = sceneHashF64(h, it.DuctBendDeg)
		h = sceneHashBool(h, clashSet != nil && clashSet[it.ID])
		h = sceneHashBool(h, skipHW != nil && skipHW[it.ID])
		h = sceneHashStr(h, scene.GetCustomHardwareMeshOverride(it.ID))
	}
	return h
}

func (c *Controller) cachedComponentWorldCenter(meshBuf *scene.MeshBuffer, compID uint32, filterSideY float64) (math3d.Vec3, bool) {
	if meshBuf == nil || compID == 0 {
		return math3d.Vec3{}, false
	}
	var sign int8
	if filterSideY > 0 {
		sign = 1
	} else if filterSideY < 0 {
		sign = -1
	}
	key := compCenterCacheKey{compID: compID, sideSign: sign}
	c.mu.RLock()
	if c.cachedPrimaryMesh == meshBuf && c.cachedCompCenters != nil {
		if ctr, ok := c.cachedCompCenters[key]; ok {
			c.mu.RUnlock()
			return ctr, true
		}
	}
	c.mu.RUnlock()

	worldBasis := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
	center, _, ok := ComponentOrientedBounds(meshBuf, compID, worldBasis, filterSideY)
	if !ok {
		return math3d.Vec3{}, false
	}
	c.mu.Lock()
	if c.cachedPrimaryMesh == meshBuf {
		if c.cachedCompCenters == nil {
			c.cachedCompCenters = make(map[compCenterCacheKey]math3d.Vec3, 16)
		}
		c.cachedCompCenters[key] = center
	}
	c.mu.Unlock()
	return center, true
}

func (c *Controller) tryFastSelectionSceneUpdate() bool {
	prev := c.sceneSnap.Load()
	if prev == nil || prev.Primary == nil {
		return false
	}
	c.mu.RLock()
	if c.previewModel != nil || c.previewHardware != nil || c.Animating ||
		!c.cachedPrimaryValid || !c.cachedHWValid || prev.Primary != c.cachedPrimaryMesh {
		c.mu.RUnlock()
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || cur.Revision == "" || cur.Revision != c.cachedPrimaryRev || c.SelectedControlID != c.cachedSelectedControlID {
		c.mu.RUnlock()
		return false
	}
	sel := c.SelectedComp
	selHWID := c.SelectedHardwareID
	selComps, selHWIDs := c.selectedSnapshotsLocked()
	gizmoMode := c.GizmoMode
	mode := c.Mode
	showLoopEditor := c.ShowLoopEditor
	activeStation := c.ActiveStation
	activeGizmoAxis := c.activeGizmoAxis
	hwLayout := c.LiveHardware
	sceneSel := sel
	if sel == 0 && selHWID != "" && hwLayout != nil {
		if cid := resolveCompIDInHardwareLayout(hwLayout, selHWID); cid != 0 {
			sceneSel = cid
		}
	}
	var sceneSelComps map[uint32]bool
	if len(selComps)+len(selHWIDs) > 0 {
		sceneSelComps = make(map[uint32]bool, len(selComps)+len(selHWIDs)*2)
		for _, cid := range selComps {
			if cid > 0 {
				sceneSelComps[cid] = true
			}
		}
		if hwLayout != nil {
			for _, id := range selHWIDs {
				for _, cid := range resolveAllCompIDsInHardwareLayout(hwLayout, id) {
					sceneSelComps[cid] = true
				}
			}
		}
	}
	var precomputedGizmoOrigin math3d.Vec3
	hasPrecomputedGizmo := false
	if workspaceForMode(mode) == WorkspaceModel && !c.IsSelectionLocked() {
		if len(selComps)+len(selHWIDs) > 1 {
			if centroid, ok := computeSelectionCentroid(selComps, selHWIDs, cur, hwLayout, prev.Primary); ok {
				precomputedGizmoOrigin = centroid
				hasPrecomputedGizmo = true
			}
		} else if sel == 0 && selHWID != "" && hwLayout != nil {
			if it := hwLayout.Find(selHWID); it != nil {
				precomputedGizmoOrigin = it.PositionCAD
				hasPrecomputedGizmo = true
			}
		}
	}
	c.mu.RUnlock()

	var gizmo *scene.GizmoState
	var stationLoops [][]math3d.Vec3
	var activeLoop []math3d.Vec3
	var ctrlPts []math3d.Vec3
	if workspaceForMode(mode) == WorkspaceModel && !c.IsSelectionLocked() {
		if hasPrecomputedGizmo {
			gizmo = &scene.GizmoState{
				Visible:    true,
				Origin:     precomputedGizmoOrigin,
				ActiveAxis: activeGizmoAxis,
				Mode:       gizmoMode,
			}
		} else {
			gizmo, stationLoops, activeLoop, ctrlPts = c.buildAirframeSelectionOverlays(
				cur, prev.Primary, sel, showLoopEditor, activeStation, activeGizmoAxis, gizmoMode,
			)
		}
	}

	sc := *prev
	sc.Gizmo = gizmo
	sc.StationLoops = stationLoops
	sc.ActiveLoop = activeLoop
	sc.ControlPoints = ctrlPts
	sc.SelectedComp = sceneSel
	sc.SelectedComps = sceneSelComps

	c.sceneSnap.Store(&sc)
	c.sceneVersion.Add(1)
	if c.geomVersion.Load() == 0 {
		c.geomVersion.Add(1)
	}
	c.MarkDirty(DirtySceneGeom | DirtySceneAero)
	return true
}

func (c *Controller) buildAirframeSelectionOverlays(
	cur *model.AircraftModel,
	meshBuf *scene.MeshBuffer,
	sel uint32,
	showLoopEditor bool,
	activeStation int,
	activeGizmoAxis int,
	gizmoMode scene.GizmoMode,
) (*scene.GizmoState, [][]math3d.Vec3, []math3d.Vec3, []math3d.Vec3) {
	var gizmo *scene.GizmoState
	var stationLoops [][]math3d.Vec3
	var activeLoop []math3d.Vec3
	var ctrlPts []math3d.Vec3
	nFus := len(cur.Geometry.Fuselages)
	if showLoopEditor && nFus > 0 {
		fIdx := activeFuselageIndexFor(cur, sel)
		f := cur.Geometry.Fuselages[fIdx]
		if len(f.Sections) > 0 {
			sIdx := activeStation
			if sIdx < 0 || sIdx >= len(f.Sections) {
				sIdx = len(f.Sections) / 2
			}
			gizmo = &scene.GizmoState{
				Visible:    true,
				Origin:     FuselageStationCenterWorld(f, sIdx),
				ActiveAxis: activeGizmoAxis,
				Mode:       gizmoMode,
			}
			stationLoops = scene.BuildAllFuselageStationLoops(f, 32)
			activeLoop = scene.BuildFuselageStationLoop(f, sIdx, 36)
		}
		return gizmo, stationLoops, activeLoop, ctrlPts
	}
	if sel == 0 {
		return nil, nil, nil, nil
	}
	if int(sel) <= nFus {
		f := cur.Geometry.Fuselages[sel-1]
		origin := FuselageRotationPivot(f)
		filterSideY := 0.0
		if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
			filterSideY = f.OriginCAD.Y
		}
		if center, ok := c.cachedComponentWorldCenter(meshBuf, sel, filterSideY); ok {
			origin = center
		}
		gizmo = &scene.GizmoState{
			Visible:    true,
			Origin:     origin,
			ActiveAxis: activeGizmoAxis,
			Mode:       gizmoMode,
		}
		if len(f.Sections) > 0 {
			sIdx := activeStation
			if sIdx < 0 || sIdx >= len(f.Sections) {
				sIdx = len(f.Sections) / 2
			}
			stationLoops = scene.BuildAllFuselageStationLoops(f, 32)
			activeLoop = scene.BuildFuselageStationLoop(f, sIdx, 36)
		}
	} else if wIdx := int(sel) - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
		w := cur.Geometry.Wings[wIdx]
		origin := w.OriginCAD
		if center, ok := c.cachedComponentWorldCenter(meshBuf, sel, 0); ok {
			origin = center
		}
		gizmo = &scene.GizmoState{
			Visible:    true,
			Origin:     origin,
			ActiveAxis: activeGizmoAxis,
			Mode:       gizmoMode,
		}
		if len(w.Sections) >= 2 {
			const maxSweepRad = 88.0 * math.Pi / 180.0
			dih0 := w.Sections[0].Dihedral
			if math.Abs(dih0) < 1e-9 && math.Abs(w.Sections[1].Dihedral) >= 1e-9 {
				dih0 = w.Sections[1].Dihedral
			}
			if math.Abs(dih0) < 1e-9 && (w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric)) {
				dih0 = math.Pi * 0.5
			}
			sinD0, cosD0 := math.Sincos(dih0)
			xLE := w.OriginCAD.X
			yLE := w.OriginCAD.Y + w.Sections[0].SpanY*cosD0
			zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
			ctrlPts = make([]math3d.Vec3, 0, len(w.Sections)*2)
			p0 := math3d.Vec3{
				X: xLE + w.Sections[0].OffsetCAD.X,
				Y: yLE + w.Sections[0].OffsetCAD.Y,
				Z: zLE + w.Sections[0].OffsetCAD.Z,
			}
			ctrlPts = append(ctrlPts, p0, math3d.Vec3{X: p0.X + w.Sections[0].Chord, Y: p0.Y, Z: p0.Z})
			for i := 0; i < len(w.Sections)-1; i++ {
				s0, s1 := w.Sections[i], w.Sections[i+1]
				ds := s1.SpanY - s0.SpanY
				sweep := s1.SweepRad
				if math.Abs(sweep) < 1e-12 && math.Abs(s0.SweepRad) >= 1e-12 {
					sweep = s0.SweepRad
				}
				sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
				dx := ds*math.Tan(sweep) + s1.SweepFrac*(s0.Chord-s1.Chord)
				dih := s1.Dihedral
				if math.Abs(dih) < 1e-9 {
					dih = dih0
				}
				sinD, cosD := math.Sincos(dih)
				xLE += dx
				yLE += ds * cosD
				zLE += ds * sinD
				p := math3d.Vec3{
					X: xLE + s1.OffsetCAD.X,
					Y: yLE + s1.OffsetCAD.Y,
					Z: zLE + s1.OffsetCAD.Z,
				}
				ctrlPts = append(ctrlPts, p, math3d.Vec3{X: p.X + s1.Chord, Y: p.Y, Z: p.Z})
			}
		}
	}
	return gizmo, stationLoops, activeLoop, ctrlPts
}

type staticPhysicsCache struct {
	m               *model.AircraftModel
	effM            *model.AircraftModel
	hwSnap          *hardware.HardwareLayout
	hwPack          hardware.PackagingReport
	hwMass          hardware.BuiltUpMassReport
	rollup          mass.UnifiedMassRollup
	hwIncluded      bool
	usedUnified     bool
	structRep       *structbridge.AircraftStructuresReport
	structErr       string
	flightRes       LiveFlightState
	initTelem       TelemetryFrame
	bpRes           LiveBlueprintState
	baseDFMFindings []DFMFinding
	buildabilityRes dfm.BuildabilityReport
	obsRes          any
	obsDeltaRCSdB   float64
}

func staticPhysicsCacheKey(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	matID, refID string,
	suppressed map[string]bool,
) (uint64, bool) {
	if m == nil || m.Revision == "" || hw == nil {
		return 0, false
	}
	h := sceneFNVOffset64
	h = sceneHashStr(h, string(m.Revision))
	h = sceneHashStr(h, matID)
	h = sceneHashStr(h, refID)
	h = sceneHashU64(h, hardwareCacheKey(hw, nil, nil))
	if len(suppressed) > 0 {
		var xorAcc, sumAcc uint64
		for k, v := range suppressed {
			if v {
				kh := sceneHashStr(sceneFNVOffset64, k)
				xorAcc ^= kh
				sumAcc += kh
			}
		}
		h = sceneHashU64(h, xorAcc)
		h = sceneHashU64(h, sumAcc)
	}
	return h, true
}

func (c *Controller) evalDynamicPhysicsFromStaticCache(
	ctx context.Context,
	hit *staticPhysicsCache,
	refID string,
	mach, aeroAltM, altM, pla float64,
	baseCGX float64,
	baseCGValid bool,
) (hardware.CoupledAeroPropDeltas, LiveAeroState, LivePropState, any, float64, bool) {
	hwDeltas := hardware.ComputeCoupledDeltas(hit.m, hit.hwSnap, mach)
	if !baseCGValid && hit.hwMass.TotalMassKg > 1.0 {
		baseCGX = hit.hwMass.CG.X
		baseCGValid = true
	}
	cgShiftX := 0.0
	if baseCGValid && hit.hwMass.TotalMassKg > 1.0 {
		cgShiftX = hit.hwMass.CG.X - baseCGX
	}
	aeroCGShiftX := cgShiftX
	if hit.usedUnified && hit.hwIncluded {
		aeroCGShiftX = 0
	}
	massSt := hit.rollup.Inertia

	var (
		aeroRes LiveAeroState
		propRes LivePropState
		obsRes  any
		wgDyn   sync.WaitGroup
	)
	needObs := math.Abs(hwDeltas.DeltaRCSdB-hit.obsDeltaRCSdB) > 1e-9
	wgDyn.Add(2)
	go func() {
		defer wgDyn.Done()
		aeroRes = computeLiveAero(ctx, hit.effM, mach, aeroAltM, hwDeltas, aeroCGShiftX, massSt.CGCAD, massSt.MassKg > 0)
	}()
	go func() {
		defer wgDyn.Done()
		propRes = computeLiveProp(hit.effM, refID, hit.hwSnap, mach, altM, pla)
	}()
	if needObs {
		wgDyn.Add(1)
		go func() {
			defer wgDyn.Done()
			obsRes = c.computeObservablesSnapshot(ctx, hit.effM, refID, hwDeltas.DeltaRCSdB)
		}()
	} else {
		obsRes = hit.obsRes
	}
	wgDyn.Wait()
	return hwDeltas, aeroRes, propRes, obsRes, baseCGX, baseCGValid
}

func (c *Controller) storeStaticPhysicsCacheLocked(
	m, effM *model.AircraftModel,
	hwSnap *hardware.HardwareLayout,
	matID, refID string,
	suppressed map[string]bool,
	hwPack hardware.PackagingReport,
	hwMass hardware.BuiltUpMassReport,
	rollup mass.UnifiedMassRollup,
	hwIncluded, usedUnified bool,
	structRep *structbridge.AircraftStructuresReport,
	structErr string,
	flightRes LiveFlightState,
	initTelem TelemetryFrame,
	bpRes LiveBlueprintState,
	baseDFMFindings []DFMFinding,
	buildabilityRes dfm.BuildabilityReport,
	obsRes any,
	obsDeltaRCSdB float64,
) {
	if m == nil || m.Revision == "" || c.LiveHardware == nil {
		return
	}
	if storeKey, ok := staticPhysicsCacheKey(m, c.LiveHardware, matID, refID, suppressed); ok {
		c.cachedStaticPhys = &staticPhysicsCache{
			m:               m,
			effM:            effM,
			hwSnap:          hwSnap,
			hwPack:          hwPack,
			hwMass:          hwMass,
			rollup:          rollup,
			hwIncluded:      hwIncluded,
			usedUnified:     usedUnified,
			structRep:       structRep,
			structErr:       structErr,
			flightRes:       flightRes,
			initTelem:       initTelem,
			bpRes:           bpRes,
			baseDFMFindings: baseDFMFindings,
			buildabilityRes: buildabilityRes,
			obsRes:          obsRes,
			obsDeltaRCSdB:   obsDeltaRCSdB,
		}
		c.cachedStaticPhysKey = storeKey
		c.cachedStaticPhysValid = true
	}
}

// CloneLiveHardware returns a concurrency-safe deep clone of Controller.LiveHardware.
func (c *Controller) CloneLiveHardware() *hardware.HardwareLayout {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.LiveHardware == nil {
		return nil
	}
	return c.LiveHardware.Clone()
}
