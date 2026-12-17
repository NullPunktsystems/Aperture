package scene

import (
	"image/color"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/wake"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/controlmesh"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

const (
	wave56CompIDBase uint32 = 8000
	fovMaxDisplayM          = 8.0
	fovMinDisplayM          = 1.5
	fovConeSegments         = 24
)

// Wave56OverlayToggles controls which Wave 5-6 3D Vulkan geometry/overlay
// buffers and Stage 2 extension overlays are active in the viewport.
// All fields default to false so inactive overlays emit 0 triangles and
// never clutter the 3D CAD canvas.
type Wave56OverlayToggles struct {
	ShowWakeStreamlines bool // #143 WakeBuffers streamlines + Trefftz vortex sheet
	ShowControlMesh     bool // #163 controlmesh deflected flaps/slats/spoilers
	ShowKinematics      bool // #164-#167 live kinematic articulation (joints, fold, tilt/TVC)
	ShowLandingGear     bool // #171 gear.BuildGearMesh 3D landing gear
	ShowIntakes         bool // #172 intake / S-duct / nozzle lofts
	ShowWingboxTanks    bool // #174 tanks.BuildWingboxTank / conformal tanks
	ShowFOVCones        bool // #180 cockpit & sensor/gimbal FOV cones
	ShowEnvelopes       bool // #120 Keep-In / Keep-Out reference envelopes

	// Stage 2 extension slots (W8-2, W8-4):
	ShowKarmanFairing bool // #130 Karman fairing mesh (W8-2)
	ShowL3CpOverlay   bool // #124 L3 surface Cp contour overlay (W8-2)
	ShowDiffGhost     bool // #152 Revision Diff 3D ghost mesh (W8-4)
}

// AnyActive reports whether at least one Wave 5-6 or extension overlay toggle is enabled.
func (t Wave56OverlayToggles) AnyActive() bool {
	return t.ShowWakeStreamlines ||
		t.ShowControlMesh ||
		t.ShowKinematics ||
		t.ShowLandingGear ||
		t.ShowIntakes ||
		t.ShowWingboxTanks ||
		t.ShowFOVCones ||
		t.ShowEnvelopes ||
		t.ShowKarmanFairing ||
		t.ShowL3CpOverlay ||
		t.ShowDiffGhost
}

// ActiveCount returns the number of enabled overlay toggles.
func (t Wave56OverlayToggles) ActiveCount() int {
	n := 0
	for _, on := range [11]bool{
		t.ShowWakeStreamlines,
		t.ShowControlMesh,
		t.ShowKinematics,
		t.ShowLandingGear,
		t.ShowIntakes,
		t.ShowWingboxTanks,
		t.ShowFOVCones,
		t.ShowEnvelopes,
		t.ShowKarmanFairing,
		t.ShowL3CpOverlay,
		t.ShowDiffGhost,
	} {
		if on {
			n++
		}
	}
	return n
}

// Wave56OverlayInput carries domain geometry and solver snapshots consumed by
// BuildWave56SceneOverlays to emit deterministic Vulkan scene buffers.
type Wave56OverlayInput struct {
	Toggles Wave56OverlayToggles

	// #143 Wake streamlines & Trefftz vortex sheet
	WakeBuffers *wake.VulkanStreamlineBuffers
	VortexSheet *VortexSheet

	// #163 controlmesh deflected flaps/slats/spoilers
	DeflectedSurfaces []*controlmesh.DeflectedSurface
	HighLiftDevices   []highlift.DeviceSpec
	Aircraft          *model.AircraftModel

	// #164-#167 Live kinematic articulation
	Mechanism      *geomkin.MechanismState
	TiltWrench     *geomkin.PropulsorWrench
	TiltPropulsors []geomkin.VectoringPropulsor

	// #171 Landing gear
	GearConfig     *gear.GearSystemConfig
	GearDeployFrac float64
	GearDeploySet  bool

	// #172 Air intakes, S-ducts & nozzles
	Intakes []intake.IntakeSpec
	SDucts  []intake.SDuctSpec
	Nozzles []intake.NozzleSpec

	// #174 Conformal wingbox & fuselage tanks
	WingboxTanks  []tanks.WingboxTankSpec
	FuselageTanks []tanks.FuselageTankSpec
	PrebuiltTanks []*tanks.VolumetricTank

	// #180 Cockpit & sensor/gimbal FOV cones
	CockpitFOV *fov.CockpitConfig
	SensorFOVs []fov.SensorFOVConfig

	// #120 Keep-In / Keep-Out reference envelopes
	Envelopes []*cadimport.ReferenceEnvelope

	// Stage 2 extension slots (W8-2, W8-4):
	KarmanFairingMesh *MeshBuffer          // #130 W8-2
	KarmanPanelMesh   *coremesh.PanelMesh  // #130 W8-2
	L3CpOverlay       *AeroOverlay         // #124 W8-2
	DiffGhostMesh     *MeshBuffer          // #152 W8-4
	DiffGhostModel    *model.AircraftModel // #152 W8-4
}

// Wave56OverlayOutput holds the deterministic Vulkan scene buffers generated
// from Wave56OverlayInput.
type Wave56OverlayOutput struct {
	MovingParts []MovingPartMesh
	Streamlines *StreamlineSet
	VortexSheet *VortexSheet
	Ghost       *MeshBuffer
	Aero        *AeroOverlay
}

// IsEmpty reports whether no overlay geometry or scalar data was produced.
func (o Wave56OverlayOutput) IsEmpty() bool {
	return len(o.MovingParts) == 0 &&
		o.Streamlines == nil &&
		o.VortexSheet == nil &&
		o.Ghost == nil &&
		o.Aero == nil
}

// TotalTriangles returns the total triangle count across MovingParts and Ghost.
func (o Wave56OverlayOutput) TotalTriangles() int {
	total := 0
	for _, mp := range o.MovingParts {
		if mp.Mesh != nil {
			total += mp.Mesh.TriangleCount()
		}
	}
	if o.Ghost != nil {
		total += o.Ghost.TriangleCount()
	}
	return total
}

// BuildWave56SceneOverlays builds deterministic Vulkan scene buffers for all
// enabled Wave 5-6 overlays and Stage 2 extension slots. When no toggle is
// active, it returns an empty output with zero allocations.
func BuildWave56SceneOverlays(in Wave56OverlayInput) Wave56OverlayOutput {
	if !in.Toggles.AnyActive() {
		return Wave56OverlayOutput{}
	}

	var out Wave56OverlayOutput
	compID := wave56CompIDBase

	if in.Toggles.ShowWakeStreamlines {
		sl, vs, ribbons := buildWakeOverlayParts(in.WakeBuffers, in.VortexSheet, &compID)
		out.Streamlines = sl
		out.VortexSheet = vs
		out.MovingParts = append(out.MovingParts, ribbons...)
	}
	if in.Toggles.ShowControlMesh {
		out.MovingParts = append(out.MovingParts, buildControlMeshParts(in.DeflectedSurfaces, in.HighLiftDevices, in.Aircraft, &compID)...)
	}
	if in.Toggles.ShowKinematics {
		out.MovingParts = append(out.MovingParts, buildKinematicsParts(in.Mechanism, in.TiltWrench, in.TiltPropulsors, &compID)...)
	}
	if in.Toggles.ShowLandingGear && in.GearConfig != nil {
		deploy := 1.0
		if in.GearDeploySet {
			deploy = clampUnit(in.GearDeployFrac)
		} else if in.GearDeployFrac > 0 {
			deploy = clampUnit(in.GearDeployFrac)
		}
		if mp, ok := buildLandingGearPart(*in.GearConfig, deploy, &compID); ok {
			out.MovingParts = append(out.MovingParts, mp)
		}
	}
	if in.Toggles.ShowIntakes {
		out.MovingParts = append(out.MovingParts, buildIntakeParts(in.Intakes, in.SDucts, in.Nozzles, &compID)...)
	}
	if in.Toggles.ShowWingboxTanks {
		out.MovingParts = append(out.MovingParts, buildTankParts(in.PrebuiltTanks, in.WingboxTanks, in.FuselageTanks, in.Aircraft, &compID)...)
	}
	if in.Toggles.ShowFOVCones {
		out.MovingParts = append(out.MovingParts, buildFOVParts(in.CockpitFOV, in.SensorFOVs, &compID)...)
	}
	if in.Toggles.ShowEnvelopes {
		out.MovingParts = append(out.MovingParts, buildEnvelopeParts(in.Envelopes, &compID)...)
	}

	if in.Toggles.ShowKarmanFairing {
		if mb := resolveKarmanFairingMesh(in.KarmanFairingMesh, in.KarmanPanelMesh, &compID); mb != nil {
			out.MovingParts = append(out.MovingParts, MovingPartMesh{
				Mesh:     mb,
				Role:     "w8_karman_fairing",
				Color:    color.RGBA{R: 176, G: 184, B: 196, A: 255},
				External: true,
			})
		}
	}
	if in.Toggles.ShowL3CpOverlay && in.L3CpOverlay != nil {
		out.Aero = in.L3CpOverlay
	}
	if in.Toggles.ShowDiffGhost {
		if in.DiffGhostMesh != nil && in.DiffGhostMesh.TriangleCount() > 0 {
			out.Ghost = in.DiffGhostMesh
		} else if in.DiffGhostModel != nil {
			if gm := BuildAircraftPreviewMesh(in.DiffGhostModel); gm != nil && gm.TriangleCount() > 0 {
				out.Ghost = gm
			}
		}
	}

	return out
}

// ApplyWave56Overlays composes ov onto base without mutating base.
// When ov is empty, base is returned unchanged with zero allocations.
func ApplyWave56Overlays(base *Scene, ov Wave56OverlayOutput) *Scene {
	if base == nil || ov.IsEmpty() {
		return base
	}
	cp := *base
	if len(ov.MovingParts) > 0 {
		combined := make([]MovingPartMesh, 0, len(base.MovingParts)+len(ov.MovingParts))
		combined = append(combined, base.MovingParts...)
		combined = append(combined, ov.MovingParts...)
		cp.MovingParts = combined
	}
	if ov.Streamlines != nil {
		cp.Streamlines = ov.Streamlines
	}
	if ov.VortexSheet != nil {
		cp.VortexSheet = ov.VortexSheet
	}
	if ov.Ghost != nil {
		cp.Ghost = ov.Ghost
	}
	if ov.Aero != nil {
		cp.Aero = ov.Aero
	}
	return &cp
}

// PanelMeshToMeshBuffer converts a coremesh.PanelMesh (tri/quad outward CCW)
// into a deterministic scene.MeshBuffer with smooth normals and bounding box.
func PanelMeshToMeshBuffer(pm *coremesh.PanelMesh, compID uint32) *MeshBuffer {
	if pm == nil || len(pm.Vertices) == 0 || len(pm.Faces) == 0 {
		return nil
	}
	mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
	panelID := uint32(1)
	nVerts := uint32(len(pm.Vertices))
	for i, f := range pm.Faces {
		isTri := i < len(pm.FaceIsTri) && pm.FaceIsTri[i]
		if f[0] >= nVerts || f[1] >= nVerts || f[2] >= nVerts {
			continue
		}
		v0, v1, v2 := pm.Vertices[f[0]], pm.Vertices[f[1]], pm.Vertices[f[2]]
		if !vec3Finite(v0) || !vec3Finite(v1) || !vec3Finite(v2) {
			continue
		}
		if isTri || f[3] == f[2] {
			appendTriWave56(mb, v0, v1, v2, compID, panelID)
			panelID++
			continue
		}
		if f[3] >= nVerts {
			continue
		}
		v3 := pm.Vertices[f[3]]
		if !vec3Finite(v3) {
			continue
		}
		appendTriWave56(mb, v0, v1, v2, compID, panelID)
		appendTriWave56(mb, v0, v2, v3, compID, panelID)
		panelID++
	}
	if mb.TriangleCount() == 0 {
		return nil
	}
	mb.ComputeBBox()
	gjscene.RecalcSmoothNormals(mb, 0)
	return mb
}

func buildWakeOverlayParts(wb *wake.VulkanStreamlineBuffers, vs *VortexSheet, compID *uint32) (*StreamlineSet, *VortexSheet, []MovingPartMesh) {
	var sl *StreamlineSet
	var ribbons []MovingPartMesh
	if wb != nil {
		if wb.SceneStreamline != nil && len(wb.SceneStreamline.Offsets) >= 2 && len(wb.SceneStreamline.Points) >= 6 {
			sl = wb.SceneStreamline
		} else if len(wb.Vertices) >= 2 && len(wb.PolylineIndices) >= 2 {
			sl = streamlineSetFromVulkanBuffers(wb)
		}
		if wb.SceneMesh != nil && wb.SceneMesh.TriangleCount() > 0 {
			ribbons = append(ribbons, MovingPartMesh{
				Mesh:     wb.SceneMesh,
				Role:     "w8_wake_ribbon",
				Color:    color.RGBA{R: 56, G: 189, B: 248, A: 132},
				External: true,
			})
			*compID++
		}
	}
	var outVS *VortexSheet
	if vs != nil && len(vs.Quads) >= 4 {
		outVS = vs
	}
	return sl, outVS, ribbons
}

func streamlineSetFromVulkanBuffers(wb *wake.VulkanStreamlineBuffers) *StreamlineSet {
	nSeg := len(wb.PolylineIndices) / 2
	if nSeg == 0 {
		return nil
	}
	pts := make([]float32, 0, nSeg*6)
	scalars := make([]float32, 0, nSeg*2)
	offsets := make([]uint32, 0, nSeg+1)
	offsets = append(offsets, 0)
	vCount := uint32(len(wb.Vertices))
	for i := 0; i < nSeg; i++ {
		i0 := wb.PolylineIndices[2*i]
		i1 := wb.PolylineIndices[2*i+1]
		if i0 >= vCount || i1 >= vCount {
			continue
		}
		a := wb.Vertices[i0]
		b := wb.Vertices[i1]
		pts = append(pts, a.Position[0], a.Position[1], a.Position[2], b.Position[0], b.Position[1], b.Position[2])
		scalars = append(scalars, a.Scalar, b.Scalar)
		offsets = append(offsets, uint32(len(scalars)))
	}
	if len(offsets) < 2 {
		return nil
	}
	return &StreamlineSet{Points: pts, Scalars: scalars, Offsets: offsets}
}

func buildControlMeshParts(
	surfaces []*controlmesh.DeflectedSurface,
	devices []highlift.DeviceSpec,
	ac *model.AircraftModel,
	compID *uint32,
) []MovingPartMesh {
	list := surfaces
	if len(list) == 0 && len(devices) > 0 && ac != nil && len(ac.Geometry.Wings) > 0 {
		if ew, err := component.EvaluateWing(ac.Geometry.Wings[0], 0); err == nil && ew != nil {
			for idx, dev := range devices {
				kind := controlSurfaceKindFromDevice(dev.Kind)
				spec := controlmesh.ControlSurfaceSpec3D{
					ID:                   dev.ID,
					Name:                 dev.Name,
					Kind:                 kind,
					Side:                 controlmesh.SideRight,
					EtaIn:                dev.EtaIn,
					EtaOut:               dev.EtaOut,
					ChordRatio:           dev.ChordRatio,
					DeflectionDeg:        dev.DeflectionDeg,
					FowlerExtensionRatio: dev.ChordExtensionRatio,
				}
				if spec.ID == "" {
					spec.ID = "hl_" + string(kind)
				}
				cid := *compID + uint32(idx*2)
				if dev.SingleSide {
					if ds, err := controlmesh.BuildWingControlSurface(ew, spec, cid); err == nil && ds != nil {
						list = append(list, ds)
					}
				} else {
					if pair, err := controlmesh.BuildWingControlPair(ew, spec, dev.DeflectionDeg, dev.DeflectionDeg, cid); err == nil {
						list = append(list, pair...)
					}
				}
			}
		}
	}
	if len(list) == 0 {
		return nil
	}
	out := make([]MovingPartMesh, 0, len(list))
	for _, ds := range list {
		if ds == nil {
			continue
		}
		pm := ds.DeflectedMesh
		if pm == nil {
			pm = ds.NeutralMesh
		}
		mb := PanelMeshToMeshBuffer(pm, *compID)
		if mb == nil {
			continue
		}
		*compID++
		out = append(out, MovingPartMesh{
			Mesh:      mb,
			Role:      "w8_controlmesh_" + string(ds.Kind),
			Deflected: true,
			Color:     controlMeshColor(ds.Kind),
			External:  true,
		})
	}
	return out
}

func controlSurfaceKindFromDevice(k highlift.DeviceKind) controlmesh.SurfaceKind {
	if k.IsLeadingEdge() {
		return controlmesh.SurfaceSlat
	}
	return controlmesh.SurfaceFlap
}

func controlMeshColor(k controlmesh.SurfaceKind) color.RGBA {
	switch k {
	case controlmesh.SurfaceSlat:
		return color.RGBA{R: 245, G: 158, B: 11, A: 255}
	case controlmesh.SurfaceSpoiler:
		return color.RGBA{R: 234, G: 88, B: 12, A: 255}
	default:
		return color.RGBA{R: 249, G: 115, B: 22, A: 255}
	}
}

func appendTriWave56(mb *MeshBuffer, a, b, c math3d.Vec3, compID, panelID uint32) {
	n := b.Sub(a).Cross(c.Sub(a))
	if n.Norm() < 1e-12 {
		return
	}
	n = n.Normalized()
	base := uint32(len(mb.Positions) / 3)
	mb.Positions = append(mb.Positions,
		float32(a.X), float32(a.Y), float32(a.Z),
		float32(b.X), float32(b.Y), float32(b.Z),
		float32(c.X), float32(c.Y), float32(c.Z),
	)
	mb.Normals = append(mb.Normals,
		float32(n.X), float32(n.Y), float32(n.Z),
		float32(n.X), float32(n.Y), float32(n.Z),
		float32(n.X), float32(n.Y), float32(n.Z),
	)
	mb.Indices = append(mb.Indices, base, base+1, base+2)
	mb.PanelID = append(mb.PanelID, panelID)
	mb.ComponentID = append(mb.ComponentID, compID)
}

func vec3Finite(v math3d.Vec3) bool {
	return !math.IsNaN(v.X) && !math.IsInf(v.X, 0) &&
		!math.IsNaN(v.Y) && !math.IsInf(v.Y, 0) &&
		!math.IsNaN(v.Z) && !math.IsInf(v.Z, 0)
}

func clampUnit(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
