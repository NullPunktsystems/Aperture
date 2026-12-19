package panels

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l3"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// L3CpOverlayData carries the 3D thick-body panel mesh and per-face surface Cp
// values from the latest async L3 Morino solve for Stage 2 Vulkan overlay wiring.
type L3CpOverlayData struct {
	Enabled  bool
	Mesh     *mesh.PanelMesh
	Cp       []float64
	CpMin    float64
	CpMax    float64
	Mach     float64
	AlphaDeg float64
}

type idePropertyW8State struct {
	mu           sync.RWMutex
	onSceneDirty func()

	// #116 Component Parenting & Snap
	snapTargetIdx int
	parentStatus  string

	// #130 Parametric Karman Fairings
	fairingWingIdx    int
	fairingFuseIdx    int
	fairingSpec       compgeom.FairingSpec
	fairingSyncedKey  string
	showKarmanFairing bool
	fairingResults    []*compgeom.FairingResult
	fairingMeshes     []*mesh.PanelMesh
	fairingStatus     string

	// #124 Interactive L3 3D Morino Panel & Surface Cp Overlay
	l3Initialized   bool
	l3Mach          float64
	l3AlphaDeg      float64
	l3AltM          float64
	l3IncludeTails  bool
	l3ExcludeFuse   bool
	showL3CpOverlay bool
}

func (p *IDEPropertyGridPanel) initW8Defaults() {
	p.w8.mu.Lock()
	defer p.w8.mu.Unlock()
	if !p.w8.l3Initialized {
		p.w8.l3Initialized = true
		p.w8.l3Mach = 0.25
		p.w8.l3AlphaDeg = 4.0
		p.w8.l3AltM = 1500.0
		p.w8.l3IncludeTails = true
		p.w8.showKarmanFairing = true
	}
}

// SetOnSceneDirty registers a Stage 2 callback invoked whenever Karman fairing
// meshes or L3 surface Cp overlay state changes and requires a 3D scene rebuild.
func (p *IDEPropertyGridPanel) SetOnSceneDirty(fn func()) {
	if p == nil {
		return
	}
	p.w8.mu.Lock()
	p.w8.onSceneDirty = fn
	p.w8.mu.Unlock()
}

func (p *IDEPropertyGridPanel) notifySceneDirty() {
	if p == nil {
		return
	}
	p.w8.mu.RLock()
	fn := p.w8.onSceneDirty
	p.w8.mu.RUnlock()
	if fn != nil {
		fn()
	}
	if p.ctrl != nil {
		p.ctrl.RebuildScene()
	}
}

// SetShowKarmanFairings toggles 3D Karman fairing mesh visibility and marks the scene dirty.
func (p *IDEPropertyGridPanel) SetShowKarmanFairings(show bool) {
	if p == nil {
		return
	}
	p.w8.mu.Lock()
	p.w8.showKarmanFairing = show
	p.w8.mu.Unlock()
	p.notifySceneDirty()
}

// KarmanFairingMesh returns the active 3D Karman fairing PanelMeshes for Stage 2
// Vulkan scene rendering, or nil when hidden or no fairings are defined.
func (p *IDEPropertyGridPanel) KarmanFairingMesh() []*mesh.PanelMesh {
	if p == nil {
		return nil
	}
	p.w8.mu.RLock()
	show := p.w8.showKarmanFairing
	cached := p.w8.fairingMeshes
	p.w8.mu.RUnlock()
	if !show {
		return nil
	}
	if len(cached) > 0 {
		out := make([]*mesh.PanelMesh, len(cached))
		copy(out, cached)
		return out
	}
	if p.ctrl == nil {
		return nil
	}
	specs := p.ctrl.Wave4Fairings()
	if len(specs) == 0 {
		return nil
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil {
		m = p.ctrl.Store.Snapshot()
	}
	res, meshes, _ := compgeom.BuildAllKarmanFairings(m, specs)
	p.w8.mu.Lock()
	p.w8.fairingResults = res
	p.w8.fairingMeshes = meshes
	p.w8.mu.Unlock()
	out := make([]*mesh.PanelMesh, len(meshes))
	copy(out, meshes)
	return out
}

// KarmanFairingResults returns the latest evaluated Karman fairing results.
func (p *IDEPropertyGridPanel) KarmanFairingResults() []*compgeom.FairingResult {
	if p == nil {
		return nil
	}
	p.w8.mu.RLock()
	defer p.w8.mu.RUnlock()
	out := make([]*compgeom.FairingResult, len(p.w8.fairingResults))
	copy(out, p.w8.fairingResults)
	return out
}

// ApplyKarmanFairing builds a parametric Karman wing-body fairing, persists it in
// Controller.SetWave4Fairings, refreshes the cached 3D meshes, and marks the scene dirty.
func (p *IDEPropertyGridPanel) ApplyKarmanFairing(m *model.AircraftModel, spec compgeom.FairingSpec) (*compgeom.FairingResult, error) {
	if p == nil || p.ctrl == nil {
		return nil, errors.New("fairing: nil panel or controller")
	}
	if m == nil {
		m = p.ctrl.ActiveModelSnapshot()
	}
	if m == nil {
		m = p.ctrl.Store.Snapshot()
	}
	res, err := compgeom.BuildKarmanFairing(m, spec)
	if err != nil {
		p.w8.mu.Lock()
		p.w8.fairingStatus = "Error: " + err.Error()
		p.w8.mu.Unlock()
		return nil, err
	}
	existing := p.ctrl.Wave4Fairings()
	updated := make([]compgeom.FairingSpec, 0, len(existing)+1)
	for _, ex := range existing {
		if ex.WingID == spec.WingID && ex.FuselageID == spec.FuselageID {
			continue
		}
		updated = append(updated, ex)
	}
	updated = append(updated, spec)
	p.ctrl.SetWave4Fairings(updated)

	allRes, allMeshes, _ := compgeom.BuildAllKarmanFairings(m, updated)
	p.w8.mu.Lock()
	p.w8.fairingSpec = spec
	p.w8.showKarmanFairing = true
	p.w8.fairingResults = allRes
	p.w8.fairingMeshes = allMeshes
	p.w8.fairingStatus = fmt.Sprintf("Wet %.2f m² · Vol %.3f m³ · dSlope %.3f", res.WetAreaM2, res.VolumeM3, res.MaxSlopeDelta)
	p.w8.mu.Unlock()
	p.notifySceneDirty()
	return res, nil
}

// SetShowL3CpOverlay toggles the 3D L3 surface Cp contour overlay hook and marks the scene dirty.
func (p *IDEPropertyGridPanel) SetShowL3CpOverlay(show bool) {
	if p == nil {
		return
	}
	p.w8.mu.Lock()
	p.w8.showL3CpOverlay = show
	p.w8.mu.Unlock()
	p.notifySceneDirty()
}

// ShowKarmanFairings reports whether Karman fairing 3D meshes are enabled and populated (zero allocations).
func (p *IDEPropertyGridPanel) ShowKarmanFairings() bool {
	if p == nil {
		return false
	}
	p.w8.mu.RLock()
	on := p.w8.showKarmanFairing && len(p.w8.fairingMeshes) > 0
	p.w8.mu.RUnlock()
	return on
}

// ShowL3CpOverlay reports whether the 3D L3 surface Cp contour overlay (#124)
// is toggled on and has a solved Cp field ready to render, with zero allocations.
func (p *IDEPropertyGridPanel) ShowL3CpOverlay() bool {
	if p == nil || p.ctrl == nil {
		return false
	}
	p.w8.mu.RLock()
	show := p.w8.showL3CpOverlay
	p.w8.mu.RUnlock()
	if !show {
		return false
	}
	snap := p.ctrl.L3PanelSnapshot()
	return snap.Result != nil && snap.Result.Mesh != nil && snap.Result.Solution != nil && len(snap.Result.Solution.Cp) > 0
}

// L3CpUpdatedAt returns the latest L3 panel solve timestamp in Unix nanoseconds
// for zero-allocation viewport overlay cache invalidation.
func (p *IDEPropertyGridPanel) L3CpUpdatedAt() int64 {
	if p == nil || p.ctrl == nil {
		return 0
	}
	return p.ctrl.L3PanelSnapshot().UpdatedAt.UnixNano()
}

// L3CpOverlay returns the 3D surface Cp mesh and scalar pressure coefficients from
// the latest async L3 panel solve for Stage 2 Vulkan viewport contour rendering.
func (p *IDEPropertyGridPanel) L3CpOverlay() *L3CpOverlayData {
	if p == nil || p.ctrl == nil {
		return nil
	}
	p.w8.mu.RLock()
	show := p.w8.showL3CpOverlay
	mach := p.w8.l3Mach
	alphaDeg := p.w8.l3AlphaDeg
	p.w8.mu.RUnlock()
	if !show {
		return nil
	}
	snap := p.ctrl.L3PanelSnapshot()
	if snap.Result == nil || snap.Result.Mesh == nil || snap.Result.Solution == nil || len(snap.Result.Solution.Cp) == 0 {
		return nil
	}
	cpCopy := make([]float64, len(snap.Result.Solution.Cp))
	copy(cpCopy, snap.Result.Solution.Cp)
	return &L3CpOverlayData{
		Enabled:  true,
		Mesh:     snap.Result.Mesh,
		Cp:       cpCopy,
		CpMin:    snap.Result.Interference.CpMin,
		CpMax:    snap.Result.Interference.CpMax,
		Mach:     mach,
		AlphaDeg: alphaDeg,
	}
}

// StartInteractiveL3Panel updates the interactive L3 panel parameters and launches
// the L3 3D Morino panel solver asynchronously off the Gio UI thread.
func (p *IDEPropertyGridPanel) StartInteractiveL3Panel(mach, alphaDeg, altM float64, includeTails, excludeFuse bool) {
	if p == nil || p.ctrl == nil {
		return
	}
	if math.IsNaN(mach) || math.IsInf(mach, 0) {
		mach = 0.25
	}
	if mach < 0.05 {
		mach = 0.05
	} else if mach > 0.85 {
		mach = 0.85
	}
	if math.IsNaN(alphaDeg) || math.IsInf(alphaDeg, 0) {
		alphaDeg = 4.0
	}
	if alphaDeg < -15.0 {
		alphaDeg = -15.0
	} else if alphaDeg > 25.0 {
		alphaDeg = 25.0
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) || altM < 0 {
		altM = 0
	}
	p.w8.mu.Lock()
	p.w8.l3Initialized = true
	p.w8.l3Mach = mach
	p.w8.l3AlphaDeg = alphaDeg
	p.w8.l3AltM = altM
	p.w8.l3IncludeTails = includeTails
	p.w8.l3ExcludeFuse = excludeFuse
	p.w8.mu.Unlock()

	p.ctrl.StartL3PanelAnalysis(l3.PanelRunConfig{
		Mach:            mach,
		AlphaRad:        alphaDeg * math.Pi / 180.0,
		AltitudeM:       altM,
		IncludeTails:    includeTails,
		ExcludeFuselage: excludeFuse,
	})
}

// ApplySelectedParentingSnap attaches childID to target via ApplySnapNodeParenting
// (preserving Undo via CommitEditInteractive) and records user-facing status.
func (p *IDEPropertyGridPanel) ApplySelectedParentingSnap(childID string, target parenting.SnapNode) error {
	if p == nil || p.ctrl == nil {
		return errors.New("parenting: nil panel or controller")
	}
	_, err := ApplySnapNodeParenting(p.ctrl, childID, target)
	p.w8.mu.Lock()
	if err != nil {
		p.w8.parentStatus = "Error: " + err.Error()
	} else {
		p.w8.parentStatus = fmt.Sprintf("Attached -> %s (%s)", target.Label, target.AttachMode)
	}
	p.w8.mu.Unlock()
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyLayout)
	}
	return err
}

func (p *IDEPropertyGridPanel) resolveSelectedChildID(m *model.AircraftModel, kind string, fIdx, wIdx int) (string, string) {
	if m == nil {
		return "", ""
	}
	switch kind {
	case "fuselage":
		if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
			f := m.Geometry.Fuselages[fIdx]
			return f.ID, shortComponentName(f.Name)
		}
	case "wing":
		if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
			w := m.Geometry.Wings[wIdx]
			return w.ID, shortComponentName(w.Name)
		}
	default:
		if nIdx, ok := p.ctrl.ResolveNacelleIndex(p.ctrl.SelectedComp); ok && nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
			n := m.Geometry.Nacelles[nIdx]
			return n.ID, shortComponentName(n.Name)
		}
	}
	return "", ""
}

func (p *IDEPropertyGridPanel) parentingSnapRows(th *theme.Theme, m *model.AircraftModel, childID, childName string) []func(gtx layout.Context) layout.Dimensions {
	if childID == "" || m == nil {
		return nil
	}
	allNodes := parenting.GenerateSnapNodes(m)
	candidates := make([]parenting.SnapNode, 0, len(allNodes))
	for _, n := range allNodes {
		if n.ComponentID != childID {
			candidates = append(candidates, n)
		}
	}
	if len(candidates) == 0 {
		return []func(gtx layout.Context) layout.Dimensions{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Snap Targets", "Add another part first", false)
			},
		}
	}

	p.w8.mu.Lock()
	if p.w8.snapTargetIdx < 0 || p.w8.snapTargetIdx >= len(candidates) {
		p.w8.snapTargetIdx = 0
	}
	targetIdx := p.w8.snapTargetIdx
	status := p.w8.parentStatus
	p.w8.mu.Unlock()

	curSpec := "None (Root)"
	hasParent := false
	for _, sp := range p.ctrl.Wave4ParentingSpecs() {
		if sp.ChildID == childID {
			curSpec = fmt.Sprintf("%s (%s U:%.2f)", sp.ParentID, sp.Mode, sp.U)
			hasParent = true
			break
		}
	}
	target := candidates[targetIdx]
	tag := "par_" + childID

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Child Part", childName, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Current Parent", curSpec, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "3D Snap Nodes", p.ctrl.Viewport.AttachSnapNodes, false, p.click(tag+"_nodes"), func() {
				p.ctrl.Viewport.AttachSnapNodes = !p.ctrl.Viewport.AttachSnapNodes
				p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Target Node", target.Label, true,
				p.click(tag+"_prev"), p.click(tag+"_next"),
				func() {
					p.w8.mu.Lock()
					p.w8.snapTargetIdx = (targetIdx + len(candidates) - 1) % len(candidates)
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
				func() {
					p.w8.mu.Lock()
					p.w8.snapTargetIdx = (targetIdx + 1) % len(candidates)
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, p.click(tag+"_apply"), "Attach to Snap Node", components.ButtonPrimary, components.ButtonCompact, false, func() {
							_ = p.ApplySelectedParentingSnap(childID, target)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !hasParent {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, p.click(tag+"_detach"), "Detach", components.ButtonSecondary, components.ButtonCompact, false, func() {
								existing := p.ctrl.Wave4ParentingSpecs()
								kept := make([]parenting.AttachmentSpec, 0, len(existing))
								for _, sp := range existing {
									if sp.ChildID != childID {
										kept = append(kept, sp)
									}
								}
								p.ctrl.SetWave4ParentingSpecs(kept)
								p.w8.mu.Lock()
								p.w8.parentStatus = "Detached " + childName
								p.w8.mu.Unlock()
								p.ctrl.MarkDirty(app.DirtyLayout)
							})
						})
					}),
				)
			})
		},
	}
	if status != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Status", status, false)
		})
	}
	return rows
}

func (p *IDEPropertyGridPanel) compGeomRows(th *theme.Theme) []func(gtx layout.Context) layout.Dimensions {
	cg := p.ctrl.CompGeomSnapshot()
	wetStr := "Pending..."
	volStr := "Pending..."
	grossStr := "N/A"
	buriedStr := "N/A"
	footStr := "N/A"
	compCount := "0"
	if cg != nil {
		wetStr = fmt.Sprintf("%.2f m²", p.ctrl.HonestWettedAreaM2())
		volStr = fmt.Sprintf("%.3f m³", p.ctrl.HonestInternalVolumeM3())
		grossStr = fmt.Sprintf("%.2f m²", cg.TotalGrossWetAreaM2)
		buriedStr = fmt.Sprintf("%.2f m²", cg.TotalBuriedWetAreaM2)
		footStr = fmt.Sprintf("%.2f m²", cg.WingBodyFootprintAreaM2)
		compCount = fmt.Sprintf("%d parts", len(cg.Components))
	}
	return []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Honest Wet Area", wetStr, false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Honest Volume", volStr, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Gross / Buried", fmt.Sprintf("%s / -%s", grossStr, buriedStr), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Wing-Body Foot", footStr+" · "+compCount, true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return components.Button(gtx, th, p.click("w8_compgeom_refresh"), "Recompute CompGeom OML", components.ButtonSecondary, components.ButtonCompact, false, func() {
					p.ctrl.RefreshCompGeomAsync()
				})
			})
		},
	}
}

func (p *IDEPropertyGridPanel) syncKarmanFairingSpecLocked(m *model.AircraftModel) {
	if m == nil || len(m.Geometry.Wings) == 0 || len(m.Geometry.Fuselages) == 0 {
		return
	}
	if p.w8.fairingWingIdx < 0 || p.w8.fairingWingIdx >= len(m.Geometry.Wings) {
		p.w8.fairingWingIdx = 0
	}
	if p.w8.fairingFuseIdx < 0 || p.w8.fairingFuseIdx >= len(m.Geometry.Fuselages) {
		p.w8.fairingFuseIdx = 0
	}
	w := m.Geometry.Wings[p.w8.fairingWingIdx]
	f := m.Geometry.Fuselages[p.w8.fairingFuseIdx]
	key := w.ID + "|" + f.ID
	if p.w8.fairingSyncedKey == key {
		return
	}
	p.w8.fairingSyncedKey = key
	spec := compgeom.DefaultFairingSpec(w, f)
	for _, ex := range p.ctrl.Wave4Fairings() {
		if ex.WingID == w.ID && ex.FuselageID == f.ID {
			spec = ex
			break
		}
	}
	p.w8.fairingSpec = spec
}

func (p *IDEPropertyGridPanel) karmanFairingRows(th *theme.Theme, m *model.AircraftModel) []func(gtx layout.Context) layout.Dimensions {
	if m == nil || len(m.Geometry.Wings) == 0 || len(m.Geometry.Fuselages) == 0 {
		return []func(gtx layout.Context) layout.Dimensions{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Karman Fairing", "Requires wing + fuselage", false)
			},
		}
	}
	p.w8.mu.Lock()
	p.syncKarmanFairingSpecLocked(m)
	wIdx := p.w8.fairingWingIdx
	fIdx := p.w8.fairingFuseIdx
	spec := p.w8.fairingSpec
	show3D := p.w8.showKarmanFairing
	status := p.w8.fairingStatus
	p.w8.mu.Unlock()

	wName := shortComponentName(m.Geometry.Wings[wIdx].Name)
	fName := shortComponentName(m.Geometry.Fuselages[fIdx].Name)
	savedCount := len(p.ctrl.Wave4Fairings())

	rows := []func(gtx layout.Context) layout.Dimensions{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Fairing Wing", wName, false,
				p.click("kf_w_prev"), p.click("kf_w_next"),
				func() {
					p.w8.mu.Lock()
					p.w8.fairingWingIdx = (wIdx + len(m.Geometry.Wings) - 1) % len(m.Geometry.Wings)
					p.w8.fairingSyncedKey = ""
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
				func() {
					p.w8.mu.Lock()
					p.w8.fairingWingIdx = (wIdx + 1) % len(m.Geometry.Wings)
					p.w8.fairingSyncedKey = ""
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
			)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowStepper(gtx, th, "Fairing Body", fName, true,
				p.click("kf_f_prev"), p.click("kf_f_next"),
				func() {
					p.w8.mu.Lock()
					p.w8.fairingFuseIdx = (fIdx + len(m.Geometry.Fuselages) - 1) % len(m.Geometry.Fuselages)
					p.w8.fairingSyncedKey = ""
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
				func() {
					p.w8.mu.Lock()
					p.w8.fairingFuseIdx = (fIdx + 1) % len(m.Geometry.Fuselages)
					p.w8.fairingSyncedKey = ""
					p.w8.mu.Unlock()
					p.ctrl.MarkDirty(app.DirtyLayout)
				},
			)
		},
		p.flyoutSliderRow(th, "kf_fwd", "Forward Ext (m)", fmt.Sprintf("%.2f m", spec.ForwardExtensionM), spec.ForwardExtensionM, 0.05, 4.0, func(v float64) {
			p.w8.mu.Lock()
			p.w8.fairingSpec.ForwardExtensionM = v
			p.w8.mu.Unlock()
		}),
		p.flyoutSliderRow(th, "kf_aft", "Aft Ext (m)", fmt.Sprintf("%.2f m", spec.AftExtensionM), spec.AftExtensionM, 0.05, 4.0, func(v float64) {
			p.w8.mu.Lock()
			p.w8.fairingSpec.AftExtensionM = v
			p.w8.mu.Unlock()
		}),
		p.flyoutSliderRow(th, "kf_rad", "Fillet Radius (m)", fmt.Sprintf("%.2f m", spec.FilletRadiusM), spec.FilletRadiusM, 0.02, 2.0, func(v float64) {
			p.w8.mu.Lock()
			p.w8.fairingSpec.FilletRadiusM = v
			p.w8.mu.Unlock()
		}),
		p.flyoutSliderRow(th, "kf_vert", "Vertical Blend (m)", fmt.Sprintf("%.2f m", spec.VerticalBlendM), spec.VerticalBlendM, 0.02, 1.5, func(v float64) {
			p.w8.mu.Lock()
			p.w8.fairingSpec.VerticalBlendM = v
			p.w8.mu.Unlock()
		}),
		p.flyoutSliderRow(th, "kf_pow", "Blend Power", fmt.Sprintf("%.2f", spec.BlendPower), spec.BlendPower, 1.0, 4.0, func(v float64) {
			p.w8.mu.Lock()
			p.w8.fairingSpec.BlendPower = v
			p.w8.mu.Unlock()
		}),
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Show Fairing in 3D", show3D, false, p.click("kf_show3d"), func() {
				p.SetShowKarmanFairings(!show3D)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, p.click("kf_apply"), "Build Karman Fairing", components.ButtonPrimary, components.ButtonCompact, false, func() {
							p.w8.mu.RLock()
							curSpec := p.w8.fairingSpec
							p.w8.mu.RUnlock()
							_, _ = p.ApplyKarmanFairing(m, curSpec)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if savedCount == 0 {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.Button(gtx, th, p.click("kf_clear"), "Clear", components.ButtonSecondary, components.ButtonCompact, false, func() {
								p.ctrl.SetWave4Fairings(nil)
								p.w8.mu.Lock()
								p.w8.fairingResults = nil
								p.w8.fairingMeshes = nil
								p.w8.fairingStatus = "Fairings cleared"
								p.w8.mu.Unlock()
								p.notifySceneDirty()
							})
						})
					}),
				)
			})
		},
	}
	if status != "" {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Fairing Metrics", status, true)
		})
	}
	return rows
}

func (p *IDEPropertyGridPanel) l3PanelControlRows(th *theme.Theme) []func(gtx layout.Context) layout.Dimensions {
	p.initW8Defaults()
	p.w8.mu.RLock()
	mach := p.w8.l3Mach
	alphaDeg := p.w8.l3AlphaDeg
	altM := p.w8.l3AltM
	incTails := p.w8.l3IncludeTails
	excFuse := p.w8.l3ExcludeFuse
	showCp := p.w8.showL3CpOverlay
	p.w8.mu.RUnlock()

	snap := p.ctrl.L3PanelSnapshot()
	statusStr := "Idle"
	if snap.Running {
		statusStr = "Solving L3 Morino..."
	} else if snap.Err != "" {
		statusStr = "Error: " + strings.TrimSpace(snap.Err)
	} else if snap.Result != nil {
		if snap.Result.Interference.Converged {
			statusStr = fmt.Sprintf("Converged (%d faces)", snap.Result.Interference.TotalFaces)
		} else {
			statusStr = fmt.Sprintf("Done (%d faces)", snap.Result.Interference.TotalFaces)
		}
	}

	rows := []func(gtx layout.Context) layout.Dimensions{
		p.flyoutSliderRow(th, "l3_mach", "L3 Mach", fmt.Sprintf("M %.2f", mach), mach, 0.05, 0.85, func(v float64) {
			p.w8.mu.Lock()
			p.w8.l3Mach = v
			p.w8.mu.Unlock()
		}),
		p.flyoutSliderRow(th, "l3_alpha", "L3 Alpha (deg)", fmt.Sprintf("%+.1f°", alphaDeg), alphaDeg, -10.0, 20.0, func(v float64) {
			p.w8.mu.Lock()
			p.w8.l3AlphaDeg = v
			p.w8.mu.Unlock()
		}),
		p.flyoutSliderRow(th, "l3_alt", "Altitude (m)", fmt.Sprintf("%.0f m", altM), altM, 0.0, 15000.0, func(v float64) {
			p.w8.mu.Lock()
			p.w8.l3AltM = v
			p.w8.mu.Unlock()
		}),
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Include Tails", incTails, false, p.click("l3_tails"), func() {
				p.w8.mu.Lock()
				p.w8.l3IncludeTails = !incTails
				p.w8.mu.Unlock()
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "Wings Only", excFuse, true, p.click("l3_nofuse"), func() {
				p.w8.mu.Lock()
				p.w8.l3ExcludeFuse = !excFuse
				p.w8.mu.Unlock()
				p.ctrl.MarkDirty(app.DirtyLayout)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, "3D Surface Cp Overlay", showCp, false, p.click("l3_cp_ov"), func() {
				p.SetShowL3CpOverlay(!showCp)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if snap.Running {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return components.Button(gtx, th, p.click("l3_cancel"), "Cancel L3 Solve", components.ButtonDanger, components.ButtonCompact, false, func() {
						p.ctrl.CancelL3PanelAnalysis()
					})
				}
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return components.Button(gtx, th, p.click("l3_run"), "Run L3 Panel Solver", components.ButtonPrimary, components.ButtonCompact, false, func() {
					p.w8.mu.RLock()
					mVal, aVal, hVal := p.w8.l3Mach, p.w8.l3AlphaDeg, p.w8.l3AltM
					tVal, fVal := p.w8.l3IncludeTails, p.w8.l3ExcludeFuse
					p.w8.mu.RUnlock()
					p.StartInteractiveL3Panel(mVal, aVal, hVal, tVal, fVal)
				})
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "L3 Status", statusStr, true)
		},
	}

	if snap.Result != nil {
		inf := snap.Result.Interference
		rows = append(rows,
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Wing / Fuse CL", fmt.Sprintf("%.3f / %.3f", inf.WingCL, inf.FuselageCL), false)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Interference ΔCL", fmt.Sprintf("%+.4f", inf.InterferenceDeltaCL), true)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Surface Cp Range", fmt.Sprintf("[%.2f, %.2f]", inf.CpMin, inf.CpMax), false)
			},
		)
	}
	return rows
}
