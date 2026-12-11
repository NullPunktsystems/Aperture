// Package scene defines the immutable Structure-of-Arrays (SoA) 3D scene graph
// shared between GPU renderers, the deterministic pure-Go software rasterizer,
// aerodynamic overlays, and the Native Gio IDE.
package scene

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
)

// ScalarChannel identifies an aerodynamic or structural scalar field overlay.
type ScalarChannel uint8

const (
	ChannelNone ScalarChannel = iota
	ChannelCp
	ChannelCf
	ChannelGamma
	ChannelMachLocal
	ChannelVorticity
	ChannelStressVM
)

// MeshBuffer holds watertight CAD surface or VLM camber geometry in CAD meters
// (+X aft, +Y right, +Z up) using flat SoA slices for zero-copy GPU upload.
type MeshBuffer struct {
	RevisionID    string
	Positions     []float32    // 3*N: [x0,y0,z0, ...]
	Normals       []float32    // 3*N: outward unit normals
	SmoothNormals [][3]float32 // 3*T: auto-smooth area-weighted vertex normals (3 per triangle)
	Indices       []uint32     // 3*T: CCW triangle indices
	ComponentID   []uint32     // T: per-triangle component ID for picking
	PanelID       []uint32     // T: per-triangle aero panel ID
	BBox          math3d.BBox3
}

const defaultSmoothCreaseAngleDeg = 42.0

// High-bit panel flags stored in MeshBuffer.PanelID (bits 0..15 remain the
// 16-bit pick panel index masked by pick.EncodePickID).
const (
	PanelFlagControlSurface uint32 = 1 << 30
	PanelFlagHingeGroove    uint32 = 1 << 31
)

// TriangleCount returns the number of triangles in the mesh.
func (m *MeshBuffer) TriangleCount() int {
	if m == nil {
		return 0
	}
	return len(m.Indices) / 3
}

// ComputeBBox recomputes the axis-aligned bounding box from Positions.
func (m *MeshBuffer) ComputeBBox() {
	b := math3d.EmptyBBox3()
	for i := 0; i+2 < len(m.Positions); i += 3 {
		b.Expand(math3d.Vec3{
			X: float64(m.Positions[i]),
			Y: float64(m.Positions[i+1]),
			Z: float64(m.Positions[i+2]),
		})
	}
	m.BBox = b
}

type smoothVertKey32 struct {
	comp    uint32
	x, y, z int32
}

type smoothVertSlot struct {
	key     smoothVertKey32
	idPlus1 uint32 // 0 = empty, otherwise vertex ID + 1
}

type smoothVertTable struct {
	slots []smoothVertSlot
	head  []int32
	mask  uint64
}

func nextSmoothPow2(n int) int {
	p := 64
	for p < n {
		p <<= 1
	}
	return p
}

func newSmoothVertTable(triCount int) smoothVertTable {
	// Closed meshes have ~triCount/2 unique welded vertices; size to nextPow2(triCount*2)
	// for ~0.25 load factor so linear probing averages ~1.1 steps.
	sz := nextSmoothPow2(triCount * 2)
	return smoothVertTable{
		slots: make([]smoothVertSlot, sz),
		head:  make([]int32, 0, triCount/2+64),
		mask:  uint64(sz - 1),
	}
}

func hashSmoothKey32(k smoothVertKey32) uint64 {
	h := uint64(k.comp)*0x9E3779B185EBCA87 ^
		uint64(uint32(k.x))*0xC2B2AE3D27D4EB4F ^
		uint64(uint32(k.y))*0x165667B19E3779F9 ^
		uint64(uint32(k.z))*0x85EBCA77C2B2AE63
	return h ^ (h >> 32)
}

func (t *smoothVertTable) grow() {
	old := t.slots
	newSz := len(old) * 2
	slots := make([]smoothVertSlot, newSz)
	mask := uint64(newSz - 1)
	for i := range old {
		s := old[i]
		if s.idPlus1 == 0 {
			continue
		}
		p := hashSmoothKey32(s.key) & mask
		for slots[p].idPlus1 != 0 {
			p = (p + 1) & mask
		}
		slots[p] = s
	}
	t.slots = slots
	t.mask = mask
}

func (t *smoothVertTable) intern(k smoothVertKey32) uint32 {
	slots := t.slots
	mask := t.mask
	p := hashSmoothKey32(k) & mask
	for {
		s := &slots[p]
		if s.idPlus1 == 0 {
			id := uint32(len(t.head))
			s.key = k
			s.idPlus1 = id + 1
			t.head = append(t.head, 0)
			if len(t.head)*10 >= len(slots)*7 {
				t.grow()
			}
			return id
		}
		if s.key == k {
			return s.idPlus1 - 1
		}
		p = (p + 1) & mask
	}
}

func quantizeCoord32(v float32) int32 {
	f := float64(v)
	if !(f > -2e5 && f < 2e5) {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0
		}
		if f >= 2e5 {
			return math.MaxInt32
		}
		return math.MinInt32
	}
	return int32(math.Round(f * 1e4))
}

func fallbackTriNormal(m *MeshBuffer, vIdx uint32) [3]float64 {
	base := int(vIdx) * 3
	if base >= 0 && base+2 < len(m.Normals) {
		nx, ny, nz := float64(m.Normals[base]), float64(m.Normals[base+1]), float64(m.Normals[base+2])
		l := math.Sqrt(nx*nx + ny*ny + nz*nz)
		if l > 1e-12 && !math.IsNaN(l) && !math.IsInf(l, 0) {
			return [3]float64{nx / l, ny / l, nz / l}
		}
	}
	return [3]float64{0, 0, 1}
}

// ComputeSmoothNormals computes area-weighted auto-smooth vertex normals with
// crease splitting at creaseAngleDeg (typically 42 deg). Incident triangles on
// the same ComponentID whose face normals have dot >= cos(creaseAngleDeg) are
// averaged by face area; sharper edges remain crisp. Results are stored in
// SmoothNormals (3 unit normals per triangle) and also mirrored into Normals
// when vertices are not shared across triangles.
func (m *MeshBuffer) ComputeSmoothNormals(creaseAngleDeg float64) {
	if m == nil {
		return
	}
	triCount := m.TriangleCount()
	if triCount == 0 {
		m.SmoothNormals = nil
		return
	}

	if math.IsNaN(creaseAngleDeg) || creaseAngleDeg < 0 {
		creaseAngleDeg = 0
	} else if creaseAngleDeg > 180 {
		creaseAngleDeg = 180
	}
	cosCrease := math.Cos(creaseAngleDeg * math.Pi / 180.0)

	pos := m.Positions
	indices := m.Indices
	compIDs := m.ComponentID
	normals := m.Normals
	nPos := len(pos)
	nVerts := nPos / 3
	canUpdateFlat := len(normals) == nPos && nVerts > 0
	var seenVert []bool
	if canUpdateFlat {
		seenVert = make([]bool, nVerts)
	}

	nCorners := triCount * 3
	triUnitN := make([][3]float64, triCount)
	triWeightedN := make([][3]float64, triCount)
	cornerVID := make([]uint32, nCorners)
	next := make([]int32, nCorners)
	vt := newSmoothVertTable(triCount)

	for t := 0; t < triCount; t++ {
		t3 := t * 3
		i0, i1, i2 := indices[t3], indices[t3+1], indices[t3+2]
		var comp uint32
		if t < len(compIDs) {
			comp = compIDs[t]
		}

		if canUpdateFlat {
			if int(i0) >= nVerts || seenVert[i0] {
				canUpdateFlat = false
			} else {
				seenVert[i0] = true
				if int(i1) >= nVerts || seenVert[i1] {
					canUpdateFlat = false
				} else {
					seenVert[i1] = true
					if int(i2) >= nVerts || seenVert[i2] {
						canUpdateFlat = false
					} else {
						seenVert[i2] = true
					}
				}
			}
		}

		b0, b1, b2 := int(i0)*3, int(i1)*3, int(i2)*3
		if b0+2 >= nPos || b1+2 >= nPos || b2+2 >= nPos {
			triUnitN[t] = fallbackTriNormal(m, i0)
			continue
		}

		p0x, p0y, p0z := float64(pos[b0]), float64(pos[b0+1]), float64(pos[b0+2])
		e1x, e1y, e1z := float64(pos[b1])-p0x, float64(pos[b1+1])-p0y, float64(pos[b1+2])-p0z
		e2x, e2y, e2z := float64(pos[b2])-p0x, float64(pos[b2+1])-p0y, float64(pos[b2+2])-p0z

		cx := e1y*e2z - e1z*e2y
		cy := e1z*e2x - e1x*e2z
		cz := e1x*e2y - e1y*e2x
		cLen := math.Sqrt(cx*cx + cy*cy + cz*cz)
		if cLen > 1e-12 && !math.IsInf(cLen, 0) {
			invLen := 1.0 / cLen
			triUnitN[t] = [3]float64{cx * invLen, cy * invLen, cz * invLen}
			triWeightedN[t] = [3]float64{cx, cy, cz}
		} else {
			triUnitN[t] = fallbackTriNormal(m, i0)
		}

		vid0 := vt.intern(smoothVertKey32{
			comp: comp,
			x:    quantizeCoord32(pos[b0]),
			y:    quantizeCoord32(pos[b0+1]),
			z:    quantizeCoord32(pos[b0+2]),
		})
		cornerVID[t3] = vid0
		next[t3] = vt.head[vid0]
		vt.head[vid0] = int32(t3 + 1)

		vid1 := vt.intern(smoothVertKey32{
			comp: comp,
			x:    quantizeCoord32(pos[b1]),
			y:    quantizeCoord32(pos[b1+1]),
			z:    quantizeCoord32(pos[b1+2]),
		})
		cornerVID[t3+1] = vid1
		next[t3+1] = vt.head[vid1]
		vt.head[vid1] = int32(t3 + 2)

		vid2 := vt.intern(smoothVertKey32{
			comp: comp,
			x:    quantizeCoord32(pos[b2]),
			y:    quantizeCoord32(pos[b2+1]),
			z:    quantizeCoord32(pos[b2+2]),
		})
		cornerVID[t3+2] = vid2
		next[t3+2] = vt.head[vid2]
		vt.head[vid2] = int32(t3 + 3)
	}

	if cap(m.SmoothNormals) >= nCorners {
		m.SmoothNormals = m.SmoothNormals[:nCorners]
	} else {
		m.SmoothNormals = make([][3]float32, nCorners)
	}
	smoothNormals := m.SmoothNormals
	head := vt.head

	for t := 0; t < triCount; t++ {
		uN := triUnitN[t]
		t3 := t * 3
		for k := 0; k < 3; k++ {
			cIdx := t3 + k
			var accX, accY, accZ float64
			for e := head[cornerVID[cIdx]]; e != 0; e = next[e-1] {
				nt := (e - 1) / 3
				nU := triUnitN[nt]
				if uN[0]*nU[0]+uN[1]*nU[1]+uN[2]*nU[2] >= cosCrease {
					wN := triWeightedN[nt]
					accX += wN[0]
					accY += wN[1]
					accZ += wN[2]
				}
			}

			accLen := math.Sqrt(accX*accX + accY*accY + accZ*accZ)
			var out [3]float32
			if accLen > 1e-12 && !math.IsInf(accLen, 0) {
				invAcc := 1.0 / accLen
				out = [3]float32{float32(accX * invAcc), float32(accY * invAcc), float32(accZ * invAcc)}
			} else {
				out = [3]float32{float32(uN[0]), float32(uN[1]), float32(uN[2])}
			}
			smoothNormals[cIdx] = out
			if canUpdateFlat {
				vb := indices[cIdx] * 3
				normals[vb] = out[0]
				normals[vb+1] = out[1]
				normals[vb+2] = out[2]
			}
		}
	}
}

// AeroOverlay holds per-vertex or per-panel scalar values mapped via a colormap.
type AeroOverlay struct {
	ProvenanceHash string
	Channel        ScalarChannel
	Values         []float32 // len == N (vertex) or T (triangle)
	PerPanel       bool
	MinVal, MaxVal float32
	VulkanSSBO     uintptr // Optional zero-readback GPU compute SSBO handle
}

// StreamlineSet stores 3D streamlines or vortex wake filaments in CSR layout.
type StreamlineSet struct {
	Points  []float32 // 3*P
	Scalars []float32 // P
	Offsets []uint32  // L+1
}

// VortexSheet stores trailing wake quads and 3D spanwise lift curtains.
type VortexSheet struct {
	Positions []float32 // 3*N
	Gamma     []float32 // N
	Quads     []uint32  // 4*Q
}

// MachCone represents an analytical supersonic Mach cone (mu = asin(1/M)).
type MachCone struct {
	Apex      [3]float32 // CAD frame meters
	Axis      [3]float32 // Unit downstream direction (+X aft in zero-alpha cruise)
	HalfAngle float32    // radians: asin(1/M)
	Length    float32    // meters
}

// MarkerKind classifies engineering reference markers rendered in the 3D viewport.
type MarkerKind uint8

const (
	MarkerCG MarkerKind = iota
	MarkerNP
	MarkerAC
	MarkerCP
	MarkerDFMViolation
)

// Marker represents an annotated 3D aerospace reference point (CG, NP, AC, DFM).
type Marker struct {
	Kind     MarkerKind
	Label    string
	Position math3d.Vec3
	Color    color.RGBA
}

// GizmoMode selects the active 3D manipulator tool (translate vs scale).
type GizmoMode uint8

const (
	GizmoTranslate GizmoMode = iota
	GizmoScale
)

// GizmoState configures an interactive 3D XYZ gizmo rendered on top
// of the scene for direct CAD component manipulation.
type GizmoState struct {
	Visible    bool
	Origin     math3d.Vec3
	Scale      float64 // Axis length in CAD meters (auto-scaled if <= 0)
	ActiveAxis int     // -1 = none, 0 = X, 1 = Y, 2 = Z
	Mode       GizmoMode
}

// MovingPartMesh represents an articulated aircraft sub-assembly (landing gear,
// flaps, ailerons, rudder, canopy, TVC nozzle, speedbrake) or internal/external
// hardware subsystem rendered with role-aware industrial shading.
type MovingPartMesh struct {
	Mesh      *MeshBuffer
	Role      string
	Deflected bool
	Color     color.RGBA
	External  bool // True for external hardware stores/pylons/nacelles visible outside X-Ray mode
}

// Scene is an immutable snapshot passed to any 3D renderer backend.
type Scene struct {
	Primary             *MeshBuffer
	Ghost               *MeshBuffer // Optional AI-proposed revision overlay
	MovingParts         []MovingPartMesh
	HardwareParts       []MovingPartMesh // Internal & external 3D hardware cutaway assemblies
	Gizmo               *GizmoState
	StationLoops        [][]math3d.Vec3 // All station cross-section loops of selected fuselage (subtle purple)
	ActiveLoop          []math3d.Vec3   // Selected fuselage cross-section loop highlighted in 3D (bright magenta)
	ControlPoints       []math3d.Vec3   // Active wing LE/TE root & tip handle points
	Aero                *AeroOverlay
	Streamlines         *StreamlineSet
	VortexSheet         *VortexSheet
	MachCones           []MachCone
	Markers             []Marker
	SelectedComp        uint32
	FocusCompID         uint32             // Active 1-based component (or >=1000 hardware) ID isolated by Part Focus
	FocusSymCompID      uint32             // Optional symmetric twin hardware component ID when focusing symmetric hardware
	FocusHardwareID     string             // Active hardware item ID isolated by Part Focus
	FocusDimAlpha       float32            // Non-focused ghost opacity (1.0 = normal, 0.08 = softly ghosted)
	Livery              *livery.LiverySpec // Optional exterior materials, paint scheme & decals
	CompNames           map[uint32]string  // Optional componentID -> role/name map for livery lookup
	FailingComponentIDs []string           // Optional buildability-failing component IDs to tint crimson (#DC2626)
	FailingComps        map[uint32]bool    // Optional pre-resolved 1-based ComponentID set for failing parts
}

// BuildFailingCompMap resolves string component IDs (from dfm.BuildabilityReport.FailingComponentIDs)
// to 1-based scene MeshBuffer ComponentIDs matching BuildAircraftPreviewMesh / BuildLiveGeomMesh.
func BuildFailingCompMap(m *model.AircraftModel, failingIDs []string) map[uint32]bool {
	if m == nil || len(failingIDs) == 0 {
		return nil
	}
	want := make(map[string]struct{}, len(failingIDs))
	for _, id := range failingIDs {
		norm := strings.ToLower(strings.TrimSpace(id))
		if norm != "" {
			want[norm] = struct{}{}
		}
	}
	if len(want) == 0 {
		return nil
	}
	out := make(map[uint32]bool)
	compID := uint32(1)
	for i, f := range m.Geometry.Fuselages {
		fid := strings.ToLower(strings.TrimSpace(f.ID))
		fallback := fmt.Sprintf("fuselage_%d", i)
		if _, ok := want[fid]; ok && fid != "" {
			out[compID] = true
		} else if _, ok := want[fallback]; ok {
			out[compID] = true
		} else if i == 0 {
			if _, ok := want["fuselage"]; ok {
				out[compID] = true
			}
		}
		compID++
	}
	for i, w := range m.Geometry.Wings {
		wid := strings.ToLower(strings.TrimSpace(w.ID))
		role := strings.ToLower(strings.TrimSpace(w.Role))
		fallback := fmt.Sprintf("wing_%d", i)
		if _, ok := want[wid]; ok && wid != "" {
			out[compID] = true
		} else if _, ok := want[role]; ok && role != "" {
			out[compID] = true
		} else if _, ok := want[fallback]; ok {
			out[compID] = true
		}
		compID++
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ResolvedFailingComps returns the 1-based ComponentID set that should receive
// the buildability crimson warning tint (#DC2626), combining pre-resolved
// FailingComps with FailingComponentIDs matched against CompNames.
func (s *Scene) ResolvedFailingComps() map[uint32]bool {
	if s == nil || (len(s.FailingComps) == 0 && len(s.FailingComponentIDs) == 0) {
		return nil
	}
	out := make(map[uint32]bool, len(s.FailingComps)+len(s.FailingComponentIDs))
	for id, ok := range s.FailingComps {
		if ok {
			out[id] = true
		}
	}
	if len(s.FailingComponentIDs) > 0 && len(s.CompNames) > 0 {
		want := make(map[string]struct{}, len(s.FailingComponentIDs))
		for _, id := range s.FailingComponentIDs {
			norm := strings.ToLower(strings.TrimSpace(id))
			if norm != "" {
				want[norm] = struct{}{}
			}
		}
		for compID, name := range s.CompNames {
			norm := strings.ToLower(strings.TrimSpace(name))
			if _, ok := want[norm]; ok {
				out[compID] = true
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// BuildComponentNames returns the componentID -> role/name mapping matching
// BuildAircraftPreviewMesh so swrast can resolve per-component materials & decals.
func BuildComponentNames(m *model.AircraftModel) map[uint32]string {
	out := make(map[uint32]string)
	if m == nil {
		return out
	}
	compID := uint32(1)
	for _, f := range m.Geometry.Fuselages {
		name := f.ID
		if name == "" {
			name = "fuselage"
		}
		if f.IsCanopy() && !strings.Contains(strings.ToLower(name), "canopy") {
			name = "canopy"
		}
		out[compID] = name
		compID++
	}
	for _, w := range m.Geometry.Wings {
		name := w.Role
		if name == "" {
			name = w.ID
		}
		if name == "" {
			name = "main_wing"
		}
		out[compID] = name
		compID++
	}
	return out
}

// ControlDeflections specifies live or parked aerodynamic control-surface
// deflection angles (in degrees) applied to physically separated 3D wing/tail
// control surfaces during mesh construction.
type ControlDeflections struct {
	FlapDeg       float64 // +deg = trailing-edge DOWN (-Z)
	SlatDeg       float64 // +deg = leading-edge droop DOWN (-Z)
	AileronDeg    float64 // +deg = Roll RIGHT (right TE UP +Z, left TE DOWN -Z)
	ElevatorDeg   float64 // +deg = Pitch UP (aft hstab TE UP +Z, canard TE DOWN -Z)
	RudderDeg     float64 // +deg = Yaw RIGHT (vstab / twin vtail TE RIGHT +Y)
	SpeedbrakeDeg float64 // +deg = speedbrake UP
}

// BuildAircraftPreviewMesh constructs a clean, watertight 3D CAD preview mesh
// directly from a pkg/model.AircraftModel (fuselage lofts + multi-section wings
// with physically separated 3D control surfaces in parked hydraulic droop)
// so the Native UI, MCP render_viewport, and V&V tests work immediately.
func BuildAircraftPreviewMesh(m *model.AircraftModel) *MeshBuffer {
	return BuildAircraftPreviewMeshWithControls(m, ControlDeflections{
		FlapDeg: 3.0,
		SlatDeg: 1.5,
	})
}

func estimatePreviewMeshTriangles(m *model.AircraftModel) int {
	if m == nil {
		return 0
	}
	est := 0
	for _, f := range m.Geometry.Fuselages {
		nSec := len(f.Sections)
		if nSec < 2 {
			continue
		}
		if f.IsCanopy() || f.OpenLoop {
			est += (nSec-1)*6*fuselageOpenSegs*4 + fuselageOpenSegs*8
		} else {
			est += (nSec-1)*6*fuselageClosedSegs*2 + fuselageClosedSegs*16
		}
	}
	for _, w := range m.Geometry.Wings {
		nSec := len(w.Sections)
		if nSec < 2 {
			continue
		}
		sides := 1
		if w.Symmetric {
			sides = 2
		}
		// Fixed wingbox + control surfaces + clevis brackets + fairings.
		est += sides * ((nSec*wingSpanSubdivs+8)*wingAirfoilChordPts*4 + 2400)
	}
	return est
}

// BuildAircraftPreviewMeshWithControls constructs a watertight 3D CAD preview
// mesh with live or parked control-surface deflections rotated around each
// physically separated control surface's exact swept 3D hinge line.
func BuildAircraftPreviewMeshWithControls(m *model.AircraftModel, defl ControlDeflections) *MeshBuffer {
	if m == nil {
		return &MeshBuffer{BBox: math3d.EmptyBBox3()}
	}
	estTris := estimatePreviewMeshTriangles(m)
	mb := &MeshBuffer{
		RevisionID:  string(m.Revision),
		Positions:   make([]float32, 0, estTris*9),
		Normals:     make([]float32, 0, estTris*9),
		Indices:     make([]uint32, 0, estTris*3),
		ComponentID: make([]uint32, 0, estTris),
		PanelID:     make([]uint32, 0, estTris),
		BBox:        math3d.EmptyBBox3(),
	}
	compID := uint32(1)
	panelID := uint32(1)

	for _, f := range m.Geometry.Fuselages {
		startTri := mb.TriangleCount()
		appendFuselage(mb, f, compID, &panelID)
		if f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0 {
			pivot := f.OriginCAD
			if len(f.Sections) >= 2 {
				cx := 0.5 * (f.Sections[0].StationX + f.Sections[len(f.Sections)-1].StationX)
				cz := 0.5 * (f.Sections[0].CenterZ + f.Sections[len(f.Sections)-1].CenterZ)
				pivot = math3d.Vec3{X: f.OriginCAD.X + cx, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + cz}
			}
			rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), pivot, f.RotationDeg, false)
		}
		compID++
	}
	for _, w := range m.Geometry.Wings {
		startTri := mb.TriangleCount()
		appendWingWithControls(mb, w, compID, &panelID, defl)
		if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
			rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), w.OriginCAD, w.RotationDeg, w.Symmetric)
		}
		compID++
	}
	mb.ComputeBBox()
	mb.ComputeSmoothNormals(defaultSmoothCreaseAngleDeg)
	return mb
}

func rotateMeshBufferAbout(mb *MeshBuffer, pivot, rotDeg math3d.Vec3) {
	if mb == nil || (rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0) {
		return
	}
	rotateMeshRangeAbout(mb, 0, mb.TriangleCount(), pivot, rotDeg, false)
	mb.ComputeBBox()
}

func rotateMeshRangeAbout(mb *MeshBuffer, startTri, endTri int, pivot, rotDeg math3d.Vec3, symmetric bool) {
	if mb == nil || endTri <= startTri || (rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0) {
		return
	}
	nVerts := len(mb.Positions) / 3
	visited := make([]bool, nVerts)
	for t := startTri; t < endTri && t*3+2 < len(mb.Indices); t++ {
		usePivot := pivot
		useRot := rotDeg
		if symmetric {
			var sumY float64
			for k := 0; k < 3; k++ {
				vi := int(mb.Indices[t*3+k])
				if vi >= 0 && vi < nVerts {
					sumY += float64(mb.Positions[vi*3+1])
				}
			}
			if sumY < -1e-6 {
				usePivot.Y = -usePivot.Y
				useRot = math3d.Vec3{X: -useRot.X, Y: useRot.Y, Z: -useRot.Z}
			}
		}
		for k := 0; k < 3; k++ {
			vi := int(mb.Indices[t*3+k])
			if vi >= 0 && vi < nVerts && !visited[vi] {
				visited[vi] = true
				p := math3d.Vec3{
					X: float64(mb.Positions[vi*3]),
					Y: float64(mb.Positions[vi*3+1]),
					Z: float64(mb.Positions[vi*3+2]),
				}
				rp := model.RotatePointAboutEulerDeg(p, usePivot, useRot)
				mb.Positions[vi*3] = float32(rp.X)
				mb.Positions[vi*3+1] = float32(rp.Y)
				mb.Positions[vi*3+2] = float32(rp.Z)
				if vi*3+2 < len(mb.Normals) {
					n := math3d.Vec3{
						X: float64(mb.Normals[vi*3]),
						Y: float64(mb.Normals[vi*3+1]),
						Z: float64(mb.Normals[vi*3+2]),
					}
					rn := model.RotatePointEulerDeg(n, useRot)
					mb.Normals[vi*3] = float32(rn.X)
					mb.Normals[vi*3+1] = float32(rn.Y)
					mb.Normals[vi*3+2] = float32(rn.Z)
				}
			}
			snIdx := t*3 + k
			if snIdx < len(mb.SmoothNormals) {
				sn := math3d.Vec3{
					X: float64(mb.SmoothNormals[snIdx][0]),
					Y: float64(mb.SmoothNormals[snIdx][1]),
					Z: float64(mb.SmoothNormals[snIdx][2]),
				}
				rsn := model.RotatePointEulerDeg(sn, useRot)
				mb.SmoothNormals[snIdx] = [3]float32{float32(rsn.X), float32(rsn.Y), float32(rsn.Z)}
			}
		}
	}
}

func appendTri(mb *MeshBuffer, p0, p1, p2 math3d.Vec3, compID, panelID uint32) {
	e1x, e1y, e1z := p1.X-p0.X, p1.Y-p0.Y, p1.Z-p0.Z
	e2x, e2y, e2z := p2.X-p0.X, p2.Y-p0.Y, p2.Z-p0.Z
	nx := e1y*e2z - e1z*e2y
	ny := e1z*e2x - e1x*e2z
	nz := e1x*e2y - e1y*e2x
	var fnx, fny, fnz float32
	if l := math.Sqrt(nx*nx + ny*ny + nz*nz); l > 1e-12 {
		invL := 1.0 / l
		fnx, fny, fnz = float32(nx*invL), float32(ny*invL), float32(nz*invL)
	}
	base := uint32(len(mb.Positions) / 3)
	mb.Positions = append(mb.Positions,
		float32(p0.X), float32(p0.Y), float32(p0.Z),
		float32(p1.X), float32(p1.Y), float32(p1.Z),
		float32(p2.X), float32(p2.Y), float32(p2.Z),
	)
	mb.Normals = append(mb.Normals,
		fnx, fny, fnz,
		fnx, fny, fnz,
		fnx, fny, fnz,
	)
	mb.Indices = append(mb.Indices, base, base+1, base+2)
	mb.ComponentID = append(mb.ComponentID, compID)
	mb.PanelID = append(mb.PanelID, panelID)
}

func appendQuad(mb *MeshBuffer, p0, p1, p2, p3 math3d.Vec3, compID uint32, panelID *uint32) {
	pid := *panelID
	appendTri(mb, p0, p1, p2, compID, pid)
	appendTri(mb, p0, p2, p3, compID, pid)
	*panelID++
}

func appendQuadTagged(mb *MeshBuffer, p0, p1, p2, p3 math3d.Vec3, compID uint32, panelID *uint32, flags uint32) {
	pid := (*panelID & 0xFFFF) | flags
	appendTri(mb, p0, p1, p2, compID, pid)
	appendTri(mb, p0, p2, p3, compID, pid)
	*panelID++
}

func signPow(x, p float64) float64 {
	if x < 0 {
		return -math.Pow(-x, p)
	}
	return math.Pow(x, p)
}

type contourArcTable struct {
	pts    [][2]float64
	cum    []float64
	total  float64
	closed bool
}

func cleanContourPoints(pts [][2]float64, closed bool) [][2]float64 {
	clean := make([][2]float64, 0, len(pts))
	for _, pt := range pts {
		if math.IsNaN(pt[0]) || math.IsInf(pt[0], 0) || math.IsNaN(pt[1]) || math.IsInf(pt[1], 0) {
			continue
		}
		if len(clean) > 0 {
			prev := clean[len(clean)-1]
			if math.Hypot(pt[0]-prev[0], pt[1]-prev[1]) <= 1e-9 {
				continue
			}
		}
		clean = append(clean, pt)
	}
	if closed && len(clean) > 1 {
		first := clean[0]
		last := clean[len(clean)-1]
		if math.Hypot(last[0]-first[0], last[1]-first[1]) <= 1e-9 {
			clean = clean[:len(clean)-1]
		}
	}
	return clean
}

// normalizeClosedContourYZ sanitizes a closed 2D (Y, Z) contour so it has CCW
// winding (positive signed area, matching +Y -> +Z -> -Y -> -Z) and starts
// deterministically at top-dead-center (upper Y=0 crossing, or upper centroid Y
// crossing if offset from Y=0).
func normalizeClosedContourYZ(pts [][2]float64) [][2]float64 {
	clean := cleanContourPoints(pts, true)
	n := len(clean)
	if n < 3 {
		return clean
	}

	var area2 float64
	minY, maxY := clean[0][0], clean[0][0]
	for i := 0; i < n; i++ {
		p0 := clean[i]
		p1 := clean[(i+1)%n]
		area2 += p0[0]*p1[1] - p1[0]*p0[1]
		if p0[0] < minY {
			minY = p0[0]
		}
		if p0[0] > maxY {
			maxY = p0[0]
		}
	}
	if area2 < 0 {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			clean[i], clean[j] = clean[j], clean[i]
		}
	}

	yTarget := 0.0
	if minY > 1e-9 || maxY < -1e-9 {
		yTarget = 0.5 * (minY + maxY)
	}

	foundCross := false
	bestEdge := 0
	bestT := 0.0
	bestZ := math.Inf(-1)
	for i := 0; i < n; i++ {
		p0 := clean[i]
		p1 := clean[(i+1)%n]
		d0 := p0[0] - yTarget
		d1 := p1[0] - yTarget
		if math.Abs(d0) <= 1e-9 {
			if !foundCross || p0[1] > bestZ {
				foundCross = true
				bestEdge = i
				bestT = 0.0
				bestZ = p0[1]
			}
			continue
		}
		if d0*d1 < 0 {
			t := -d0 / (p1[0] - p0[0])
			zCross := p0[1] + t*(p1[1]-p0[1])
			if !foundCross || zCross > bestZ {
				foundCross = true
				bestEdge = i
				bestT = t
				bestZ = zCross
			}
		}
	}
	if !foundCross {
		bestDist := math.Inf(1)
		for i, p := range clean {
			dist := math.Abs(p[0] - yTarget)
			if p[1] > bestZ+1e-9 || (math.Abs(p[1]-bestZ) <= 1e-9 && dist < bestDist) {
				bestEdge = i
				bestT = 0.0
				bestZ = p[1]
				bestDist = dist
			}
		}
	}

	if bestT <= 1e-6 || bestT >= 1.0-1e-6 {
		startIdx := bestEdge
		if bestT >= 1.0-1e-6 {
			startIdx = (bestEdge + 1) % n
		}
		if startIdx == 0 {
			return clean
		}
		rot := make([][2]float64, n)
		copy(rot, clean[startIdx:])
		copy(rot[n-startIdx:], clean[:startIdx])
		return rot
	}

	rot := make([][2]float64, 0, n+1)
	rot = append(rot, [2]float64{yTarget, bestZ})
	rot = append(rot, clean[bestEdge+1:]...)
	rot = append(rot, clean[:bestEdge+1]...)
	return rot
}

func newContourArcTable(pts [][2]float64, closed bool) contourArcTable {
	var clean [][2]float64
	if closed {
		clean = normalizeClosedContourYZ(pts)
	} else {
		clean = cleanContourPoints(pts, false)
	}
	n := len(clean)
	if n < 2 {
		return contourArcTable{pts: clean, closed: closed}
	}
	nSegs := n - 1
	if closed {
		nSegs = n
	}
	cum := make([]float64, nSegs+1)
	for i := 0; i < nSegs; i++ {
		p0 := clean[i]
		p1 := clean[(i+1)%n]
		cum[i+1] = cum[i] + math.Hypot(p1[0]-p0[0], p1[1]-p0[1])
	}
	return contourArcTable{
		pts:    clean,
		cum:    cum,
		total:  cum[nSegs],
		closed: closed,
	}
}

func (ct contourArcTable) sample(frac float64) (float64, float64) {
	n := len(ct.pts)
	if n == 0 {
		return 0, 0
	}
	if n == 1 || ct.total <= 1e-12 {
		return ct.pts[0][0], ct.pts[0][1]
	}
	var u float64
	if ct.closed {
		u = math.Mod(frac, 1.0)
		if u < 0 {
			u += 1.0
		}
	} else {
		if frac <= 0 {
			return ct.pts[0][0], ct.pts[0][1]
		}
		if frac >= 1 {
			return ct.pts[n-1][0], ct.pts[n-1][1]
		}
		u = frac
	}

	target := u * ct.total
	nSegs := len(ct.cum) - 1
	lo, hi := 0, nSegs-1
	for lo < hi {
		mid := lo + (hi-lo)/2
		if ct.cum[mid+1] < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	segLen := ct.cum[lo+1] - ct.cum[lo]
	p0 := ct.pts[lo]
	p1 := ct.pts[(lo+1)%n]
	if segLen <= 1e-12 {
		return p0[0], p0[1]
	}
	t := (target - ct.cum[lo]) / segLen
	return p0[0] + t*(p1[0]-p0[0]), p0[1] + t*(p1[1]-p0[1])
}

func sampleContourYZ(pts [][2]float64, frac float64, closed bool) (float64, float64) {
	return newContourArcTable(pts, closed).sample(frac)
}

// EvaluateFuselageSectionPoint computes the local (Y, Z) coordinates on a fuselage
// cross-section contour at polar angle theta (radians, 0 = +Y right, pi/2 = +Z top).
// When s.ContourYZ has at least 3 vertices, it smoothly resamples the normalized
// CCW freeform contour by arc length anchored at top-dead-center (theta = pi/2).
func EvaluateFuselageSectionPoint(s model.FuselageSection, theta float64) (float64, float64) {
	if len(s.ContourYZ) >= 3 {
		return sampleContourYZ(s.ContourYZ, (theta-math.Pi*0.5)/(2.0*math.Pi), true)
	}
	rx := math.Max(s.Width*0.5, 0.005)
	rz := math.Max(s.Height*0.5, 0.005)
	ct, st := math.Cos(theta), math.Sin(theta)
	exp := s.ExpTop
	if st < 0 {
		exp = s.ExpBot
	}
	if exp <= 0 {
		exp = 2.0
	}
	if s.Shape == "chine" {
		exp = math.Max(1.0, exp)
		y := rx * ct
		mag := math.Max(0, 1.0-math.Pow(math.Abs(ct), exp))
		if st < 0 {
			return y, -rz * mag
		}
		return y, rz * mag
	}
	inv := 2.0 / exp
	return rx * signPow(ct, inv), rz * signPow(st, inv)
}

func evalClosedSectionYZ(s model.FuselageSection, nSeg int, arcLenParam bool) [][2]float64 {
	out := make([][2]float64, nSeg)
	if len(s.ContourYZ) >= 3 {
		tbl := newContourArcTable(s.ContourYZ, true)
		for k := 0; k < nSeg; k++ {
			y, z := tbl.sample(float64(k) / float64(nSeg))
			out[k] = [2]float64{y, z}
		}
		return out
	}
	if arcLenParam && s.Shape != "point" && s.Width > 0.02 && s.Height > 0.02 {
		const denseSegs = 256
		dense := make([][2]float64, denseSegs)
		for k := 0; k < denseSegs; k++ {
			th := math.Pi*0.5 + 2.0*math.Pi*float64(k)/float64(denseSegs)
			y, z := EvaluateFuselageSectionPoint(s, th)
			dense[k] = [2]float64{y, z}
		}
		tbl := newContourArcTable(dense, true)
		for k := 0; k < nSeg; k++ {
			y, z := tbl.sample(float64(k) / float64(nSeg))
			out[k] = [2]float64{y, z}
		}
		return out
	}
	for k := 0; k < nSeg; k++ {
		th := math.Pi*0.5 + 2.0*math.Pi*float64(k)/float64(nSeg)
		y, z := EvaluateFuselageSectionPoint(s, th)
		out[k] = [2]float64{y, z}
	}
	return out
}

func evaluateSectionArcPoint(s model.FuselageSection, frac, startRad, endRad float64, open bool) (float64, float64) {
	if len(s.ContourYZ) >= 3 {
		return sampleContourYZ(s.ContourYZ, frac, !open)
	}
	th := startRad + frac*(endRad-startRad)
	return EvaluateFuselageSectionPoint(s, th)
}

// BuildFuselageStationLoop builds a 3D polyline around the specified fuselage
// station index with a small outward offset so the station highlight ring renders
// crisply over the fuselage skin without z-fighting.
func BuildFuselageStationLoop(f model.FuselageSpec, stationIdx, nSeg int) []math3d.Vec3 {
	if len(f.Sections) == 0 {
		return nil
	}
	if stationIdx < 0 {
		stationIdx = 0
	} else if stationIdx >= len(f.Sections) {
		stationIdx = len(f.Sections) - 1
	}
	if nSeg < 8 {
		nSeg = 32
	}
	s := f.Sections[stationIdx]
	const outwardOffsetM = 0.014
	open, startDeg, endDeg := f.EffectiveOpenArc(s)
	if !open && f.IsCanopy() {
		open, startDeg, endDeg = true, 0.0, 180.0
	}

	if open {
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		pts := make([]math3d.Vec3, nSeg+1)
		for k := 0; k <= nSeg; k++ {
			frac := float64(k) / float64(nSeg)
			y, z := evaluateSectionArcPoint(s, frac, startRad, endRad, true)
			rad := math.Hypot(y, z)
			if rad > 1e-6 {
				scale := (rad + outwardOffsetM) / rad
				y *= scale
				z *= scale
			}
			pts[k] = math3d.Vec3{
				X: f.OriginCAD.X + s.StationX,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
		}
		return pts
	}

	pts := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		th := 2.0 * math.Pi * float64(k) / float64(nSeg)
		y, z := EvaluateFuselageSectionPoint(s, th)
		rad := math.Hypot(y, z)
		if rad > 1e-6 {
			scale := (rad + outwardOffsetM) / rad
			y *= scale
			z *= scale
		}
		pts[k] = math3d.Vec3{
			X: f.OriginCAD.X + s.StationX,
			Y: f.OriginCAD.Y + y,
			Z: f.OriginCAD.Z + s.CenterZ + z,
		}
	}
	return pts
}

// BuildAllFuselageStationLoops builds 3D station polylines for every station of f.
func BuildAllFuselageStationLoops(f model.FuselageSpec, nSeg int) [][]math3d.Vec3 {
	if len(f.Sections) == 0 {
		return nil
	}
	loops := make([][]math3d.Vec3, len(f.Sections))
	for i := range f.Sections {
		loops[i] = BuildFuselageStationLoop(f, i, nSeg)
	}
	return loops
}

const (
	fuselageClosedSegs  = 64
	fuselageOpenSegs    = 48
	wingAirfoilChordPts = 40
	wingSpanSubdivs     = 4
)

// monoCubicSpline is a Fritsch-Carlson monotone cubic Hermite spline.
// Every bay stays strictly bounded by its endpoint values (zero overshoot/ringing).
type monoCubicSpline struct {
	x []float64
	y []float64
	m []float64
}

func newMonoCubicSpline(x, y []float64) monoCubicSpline {
	n := len(x)
	if n < 2 || len(y) != n {
		return monoCubicSpline{x: x, y: y}
	}
	m := make([]float64, n)
	if n == 2 {
		h := x[1] - x[0]
		if h > 1e-9 {
			slope := (y[1] - y[0]) / h
			m[0], m[1] = slope, slope
		}
		return monoCubicSpline{x: x, y: y, m: m}
	}

	h := make([]float64, n-1)
	delta := make([]float64, n-1)
	for i := 0; i < n-1; i++ {
		h[i] = x[i+1] - x[i]
		if h[i] > 1e-9 {
			delta[i] = (y[i+1] - y[i]) / h[i]
		}
	}

	// Interior tangents via weighted harmonic mean (Brodlie / Fritsch-Butland).
	for i := 1; i < n-1; i++ {
		if h[i-1] <= 1e-9 || h[i] <= 1e-9 || delta[i-1]*delta[i] <= 0 {
			m[i] = 0
			continue
		}
		w1 := 2*h[i] + h[i-1]
		w2 := h[i] + 2*h[i-1]
		m[i] = (w1 + w2) / (w1/delta[i-1] + w2/delta[i])
	}

	// One-sided non-overshooting endpoint tangents.
	if h[0] > 1e-9 && h[1] > 1e-9 {
		m0 := ((2*h[0]+h[1])*delta[0] - h[0]*delta[1]) / (h[0] + h[1])
		if m0*delta[0] <= 0 {
			m0 = 0
		} else if delta[0]*delta[1] <= 0 && math.Abs(m0) > 3*math.Abs(delta[0]) {
			m0 = 3 * delta[0]
		}
		m[0] = m0
	} else if h[0] > 1e-9 {
		m[0] = delta[0]
	}

	last := n - 1
	if h[last-1] > 1e-9 && h[last-2] > 1e-9 {
		mn := ((2*h[last-1]+h[last-2])*delta[last-1] - h[last-1]*delta[last-2]) / (h[last-1] + h[last-2])
		if mn*delta[last-1] <= 0 {
			mn = 0
		} else if delta[last-1]*delta[last-2] <= 0 && math.Abs(mn) > 3*math.Abs(delta[last-1]) {
			mn = 3 * delta[last-1]
		}
		m[last] = mn
	} else if h[last-1] > 1e-9 {
		m[last] = delta[last-1]
	}

	// Fritsch-Carlson monotonicity clamp on every bay.
	for i := 0; i < n-1; i++ {
		if h[i] <= 1e-9 || math.Abs(delta[i]) < 1e-12 {
			m[i] = 0
			m[i+1] = 0
			continue
		}
		alpha := m[i] / delta[i]
		beta := m[i+1] / delta[i]
		if alpha < 0 {
			alpha = 0
			m[i] = 0
		}
		if beta < 0 {
			beta = 0
			m[i+1] = 0
		}
		if s2 := alpha*alpha + beta*beta; s2 > 9.0 {
			tau := 3.0 / math.Sqrt(s2)
			m[i] = tau * alpha * delta[i]
			m[i+1] = tau * beta * delta[i]
		}
	}

	return monoCubicSpline{x: x, y: y, m: m}
}

func (s monoCubicSpline) evalBay(i int, t float64) float64 {
	if t <= 0 {
		return s.y[i]
	}
	if t >= 1 {
		return s.y[i+1]
	}
	h := s.x[i+1] - s.x[i]
	if h <= 1e-9 {
		return s.y[i] + t*(s.y[i+1]-s.y[i])
	}
	t2 := t * t
	t3 := t2 * t
	h00 := 2*t3 - 3*t2 + 1
	h10 := t3 - 2*t2 + t
	h01 := -2*t3 + 3*t2
	h11 := t3 - t2
	return h00*s.y[i] + h10*h*s.m[i] + h01*s.y[i+1] + h11*h*s.m[i+1]
}

func baySubdivisions(f model.FuselageSpec, s0, s1 model.FuselageSection, globalBayIdx int) int {
	if math.Abs(s1.StationX-s0.StationX) <= 1e-4 {
		return 1
	}
	maxW := math.Max(s0.Width, s1.Width)
	maxH := math.Max(s0.Height, s1.Height)
	rapidTaper := (maxW > 1e-4 && math.Abs(s1.Width-s0.Width)/maxW > 0.35) ||
		(maxH > 1e-4 && math.Abs(s1.Height-s0.Height)/maxH > 0.35)
	if f.IsCanopy() || globalBayIdx <= 1 || rapidTaper {
		return 6
	}
	return 5
}

func lerpExp(e0, e1, t float64) float64 {
	if e0 <= 0 {
		e0 = 2.0
	}
	if e1 <= 0 {
		e1 = 2.0
	}
	return e0 + t*(e1-e0)
}

type fuselageRunSplines struct {
	secs       []model.FuselageSection
	xs         []float64
	wSpline    monoCubicSpline
	hSpline    monoCubicSpline
	czSpline   monoCubicSpline
	anyContour bool
	ySplines   []monoCubicSpline
	zSplines   []monoCubicSpline
}

func newClosedRunSplines(secs []model.FuselageSection, nSeg int) fuselageRunSplines {
	n := len(secs)
	xs := make([]float64, n)
	ws := make([]float64, n)
	hs := make([]float64, n)
	czs := make([]float64, n)
	anyContour := false
	for i, s := range secs {
		xs[i] = s.StationX
		ws[i] = math.Max(0, s.Width)
		hs[i] = math.Max(0, s.Height)
		czs[i] = s.CenterZ
		if len(s.ContourYZ) >= 3 {
			anyContour = true
		}
	}
	rs := fuselageRunSplines{
		secs:       secs,
		xs:         xs,
		wSpline:    newMonoCubicSpline(xs, ws),
		hSpline:    newMonoCubicSpline(xs, hs),
		czSpline:   newMonoCubicSpline(xs, czs),
		anyContour: anyContour,
	}
	if anyContour {
		secRings := make([][][2]float64, n)
		for i, s := range secs {
			secRings[i] = evalClosedSectionYZ(s, nSeg, true)
		}
		rs.ySplines = make([]monoCubicSpline, nSeg)
		rs.zSplines = make([]monoCubicSpline, nSeg)
		ys := make([]float64, n)
		zs := make([]float64, n)
		for k := 0; k < nSeg; k++ {
			for i := range secs {
				ys[i] = secRings[i][k][0]
				zs[i] = secRings[i][k][1]
			}
			yCopy := append([]float64(nil), ys...)
			zCopy := append([]float64(nil), zs...)
			rs.ySplines[k] = newMonoCubicSpline(xs, yCopy)
			rs.zSplines[k] = newMonoCubicSpline(xs, zCopy)
		}
	}
	return rs
}

func (rs *fuselageRunSplines) evalClosedRing(origin math3d.Vec3, bay int, t float64, nSeg int) []math3d.Vec3 {
	pts := make([]math3d.Vec3, nSeg)
	rs.evalClosedRingInto(origin, bay, t, nSeg, pts)
	return pts
}

func (rs *fuselageRunSplines) evalClosedRingInto(origin math3d.Vec3, bay int, t float64, nSeg int, pts []math3d.Vec3) {
	s0, s1 := rs.secs[bay], rs.secs[bay+1]
	x := rs.xs[bay] + t*(rs.xs[bay+1]-rs.xs[bay])
	cz := rs.czSpline.evalBay(bay, t)

	if rs.anyContour {
		for k := 0; k < nSeg; k++ {
			y := rs.ySplines[k].evalBay(bay, t)
			z := rs.zSplines[k].evalBay(bay, t)
			pts[k] = math3d.Vec3{
				X: origin.X + x,
				Y: origin.Y + y,
				Z: origin.Z + cz + z,
			}
		}
		return
	}

	w := math.Max(0, rs.wSpline.evalBay(bay, t))
	h := math.Max(0, rs.hSpline.evalBay(bay, t))
	expTop := lerpExp(s0.ExpTop, s1.ExpTop, t)
	expBot := lerpExp(s0.ExpBot, s1.ExpBot, t)
	sec0 := model.FuselageSection{
		StationX: x,
		CenterZ:  cz,
		Width:    w,
		Height:   h,
		Shape:    s0.Shape,
		ExpTop:   expTop,
		ExpBot:   expBot,
	}
	blendShape := s0.Shape != s1.Shape && t > 0 && t < 1
	var sec1 model.FuselageSection
	if blendShape {
		sec1 = sec0
		sec1.Shape = s1.Shape
	} else if t >= 1 {
		sec0.Shape = s1.Shape
	}

	for k := 0; k < nSeg; k++ {
		th := math.Pi*0.5 + 2.0*math.Pi*float64(k)/float64(nSeg)
		y, z := EvaluateFuselageSectionPoint(sec0, th)
		if blendShape {
			y1, z1 := EvaluateFuselageSectionPoint(sec1, th)
			y += t * (y1 - y)
			z += t * (z1 - z)
		}
		pts[k] = math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + y,
			Z: origin.Z + cz + z,
		}
	}
}

func newOpenRunSplines(
	secs []model.FuselageSection,
	startDegs, endDegs []float64,
	nArc int,
) fuselageRunSplines {
	n := len(secs)
	xs := make([]float64, n)
	ws := make([]float64, n)
	hs := make([]float64, n)
	czs := make([]float64, n)
	anyContour := false
	for i, s := range secs {
		xs[i] = s.StationX
		ws[i] = math.Max(0, s.Width)
		hs[i] = math.Max(0, s.Height)
		czs[i] = s.CenterZ
		if len(s.ContourYZ) >= 3 {
			anyContour = true
		}
	}
	rs := fuselageRunSplines{
		secs:       secs,
		xs:         xs,
		wSpline:    newMonoCubicSpline(xs, ws),
		hSpline:    newMonoCubicSpline(xs, hs),
		czSpline:   newMonoCubicSpline(xs, czs),
		anyContour: anyContour,
	}
	if anyContour {
		nPts := nArc + 1
		rs.ySplines = make([]monoCubicSpline, nPts)
		rs.zSplines = make([]monoCubicSpline, nPts)
		ys := make([]float64, n)
		zs := make([]float64, n)
		for k := 0; k <= nArc; k++ {
			frac := float64(k) / float64(nArc)
			for i, s := range secs {
				stRad := startDegs[i] * math.Pi / 180.0
				enRad := endDegs[i] * math.Pi / 180.0
				ys[i], zs[i] = evaluateSectionArcPoint(s, frac, stRad, enRad, true)
			}
			yCopy := append([]float64(nil), ys...)
			zCopy := append([]float64(nil), zs...)
			rs.ySplines[k] = newMonoCubicSpline(xs, yCopy)
			rs.zSplines[k] = newMonoCubicSpline(xs, zCopy)
		}
	}
	return rs
}

func (rs *fuselageRunSplines) evalOpenArcPair(
	origin math3d.Vec3,
	bay int,
	t float64,
	startDeg, endDeg, thickness float64,
	nArc int,
) (outer, inner []math3d.Vec3) {
	s0, s1 := rs.secs[bay], rs.secs[bay+1]
	x := rs.xs[bay] + t*(rs.xs[bay+1]-rs.xs[bay])
	cz := rs.czSpline.evalBay(bay, t)

	outer = make([]math3d.Vec3, nArc+1)
	inner = make([]math3d.Vec3, nArc+1)

	var sec0, sec1 model.FuselageSection
	var blendShape bool
	startRad := startDeg * math.Pi / 180.0
	endRad := endDeg * math.Pi / 180.0
	if !rs.anyContour {
		w := math.Max(0, rs.wSpline.evalBay(bay, t))
		h := math.Max(0, rs.hSpline.evalBay(bay, t))
		sec0 = model.FuselageSection{
			StationX: x,
			CenterZ:  cz,
			Width:    w,
			Height:   h,
			Shape:    s0.Shape,
			ExpTop:   lerpExp(s0.ExpTop, s1.ExpTop, t),
			ExpBot:   lerpExp(s0.ExpBot, s1.ExpBot, t),
		}
		blendShape = s0.Shape != s1.Shape && t > 0 && t < 1
		if blendShape {
			sec1 = sec0
			sec1.Shape = s1.Shape
		} else if t >= 1 {
			sec0.Shape = s1.Shape
		}
	}

	for k := 0; k <= nArc; k++ {
		var y, z float64
		if rs.anyContour {
			y = rs.ySplines[k].evalBay(bay, t)
			z = rs.zSplines[k].evalBay(bay, t)
		} else {
			frac := float64(k) / float64(nArc)
			y, z = evaluateSectionArcPoint(sec0, frac, startRad, endRad, true)
			if blendShape {
				y1, z1 := evaluateSectionArcPoint(sec1, frac, startRad, endRad, true)
				y += t * (y1 - y)
				z += t * (z1 - z)
			}
		}
		outer[k] = math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + y,
			Z: origin.Z + cz + z,
		}
		rad := math.Hypot(y, z)
		inset := math.Min(thickness, rad*0.45)
		iy, iz := y, z
		if rad > 1e-6 {
			scale := (rad - inset) / rad
			iy *= scale
			iz *= scale
		}
		inner[k] = math3d.Vec3{
			X: origin.X + x,
			Y: origin.Y + iy,
			Z: origin.Z + cz + iz,
		}
	}
	return outer, inner
}

func appendOpenShellLoft(
	mb *MeshBuffer,
	f model.FuselageSpec,
	nSeg int,
	defaultStartDeg, defaultEndDeg float64,
	compID uint32,
	panelID *uint32,
) {
	if len(f.Sections) < 2 {
		return
	}
	thickness := f.ShellThicknessM
	if thickness <= 0 {
		thickness = 0.035
	}

	n := len(f.Sections)
	startDegs := make([]float64, n)
	endDegs := make([]float64, n)
	for i, s := range f.Sections {
		open, st, en := f.EffectiveOpenArc(s)
		if !open {
			st, en = defaultStartDeg, defaultEndDeg
		}
		startDegs[i], endDegs[i] = st, en
	}
	rs := newOpenRunSplines(f.Sections, startDegs, endDegs, nSeg)

	prevOut, prevIn := rs.evalOpenArcPair(f.OriginCAD, 0, 0.0, startDegs[0], endDegs[0], thickness, nSeg)
	// Front end-cap rim
	for k := 0; k < nSeg; k++ {
		appendQuad(mb, prevIn[k], prevIn[k+1], prevOut[k+1], prevOut[k], compID, panelID)
	}
	for i := 0; i < n-1; i++ {
		subs := baySubdivisions(f, f.Sections[i], f.Sections[i+1], i)
		for sub := 1; sub <= subs; sub++ {
			t := float64(sub) / float64(subs)
			stDeg := startDegs[i] + t*(startDegs[i+1]-startDegs[i])
			enDeg := endDegs[i] + t*(endDegs[i+1]-endDegs[i])
			curOut, curIn := rs.evalOpenArcPair(f.OriginCAD, i, t, stDeg, enDeg, thickness, nSeg)
			for k := 0; k < nSeg; k++ {
				// Outer skin (outward CCW)
				appendQuad(mb, prevOut[k], prevOut[k+1], curOut[k+1], curOut[k], compID, panelID)
				// Inner shell (inward CCW)
				appendQuad(mb, prevIn[k+1], prevIn[k], curIn[k], curIn[k+1], compID, panelID)
			}
			// Longitudinal rim caps along the two open edges
			appendQuad(mb, prevIn[0], prevOut[0], curOut[0], curIn[0], compID, panelID)
			appendQuad(mb, prevOut[nSeg], prevIn[nSeg], curIn[nSeg], curOut[nSeg], compID, panelID)
			prevOut, prevIn = curOut, curIn
		}
	}
	// Aft end-cap rim
	for k := 0; k < nSeg; k++ {
		appendQuad(mb, prevOut[k], prevOut[k+1], prevIn[k+1], prevIn[k], compID, panelID)
	}
}

func appendCanopyBox(mb *MeshBuffer, center, size math3d.Vec3, compID uint32, panelID *uint32) {
	hx, hy, hz := size.X*0.5, size.Y*0.5, size.Z*0.5
	v000 := math3d.Vec3{X: center.X - hx, Y: center.Y - hy, Z: center.Z - hz}
	v100 := math3d.Vec3{X: center.X + hx, Y: center.Y - hy, Z: center.Z - hz}
	v110 := math3d.Vec3{X: center.X + hx, Y: center.Y + hy, Z: center.Z - hz}
	v010 := math3d.Vec3{X: center.X - hx, Y: center.Y + hy, Z: center.Z - hz}
	v001 := math3d.Vec3{X: center.X - hx, Y: center.Y - hy, Z: center.Z + hz}
	v101 := math3d.Vec3{X: center.X + hx, Y: center.Y - hy, Z: center.Z + hz}
	v111 := math3d.Vec3{X: center.X + hx, Y: center.Y + hy, Z: center.Z + hz}
	v011 := math3d.Vec3{X: center.X - hx, Y: center.Y + hy, Z: center.Z + hz}

	appendQuad(mb, v001, v101, v111, v011, compID, panelID) // +Z top
	appendQuad(mb, v000, v010, v110, v100, compID, panelID) // -Z bottom
	appendQuad(mb, v100, v110, v111, v101, compID, panelID) // +X aft
	appendQuad(mb, v010, v000, v001, v011, compID, panelID) // -X front
	appendQuad(mb, v010, v011, v111, v110, compID, panelID) // +Y right
	appendQuad(mb, v000, v100, v101, v001, compID, panelID) // -Y left
}

func appendCanopyFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	// Pure hollow open-bottom optical glass arch shell (0..180 deg top arch, 48 segments).
	// Real cockpit interior geometry (ACES II ejection seat, consoles, HUD, dark tub)
	// comes from the recessed OpenLoop fuselage bay and installed cockpit hardware
	// so there are no duplicate translucent boxes or oversized hardcoded bows clipping the glass.
	canopyShell := f
	if canopyShell.ShellThicknessM <= 0 {
		canopyShell.ShellThicknessM = 0.022
	}
	appendOpenShellLoft(mb, canopyShell, fuselageOpenSegs, 0.0, 180.0, compID, panelID)
}

// AppendFuselageMesh appends a single fuselage (closed, open-shell, mixed closed +
// open-arc cockpit bay, open aft exhaust shroud, or open nose intake shroud) to mb.
func AppendFuselageMesh(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	appendFuselage(mb, f, compID, panelID)
}

func appendFuselage(mb *MeshBuffer, f model.FuselageSpec, compID uint32, panelID *uint32) {
	if len(f.Sections) < 2 {
		return
	}
	if f.IsCanopy() {
		appendCanopyFuselage(mb, f, compID, panelID)
		return
	}

	if f.OpenLoop {
		appendOpenShellLoft(mb, f, fuselageOpenSegs, 180.0, 360.0, compID, panelID)
		return
	}

	anySectionOpen := false
	for _, s := range f.Sections {
		if s.OpenLoop {
			anySectionOpen = true
			break
		}
	}

	const nSeg = fuselageClosedSegs
	if !anySectionOpen {
		rs := newClosedRunSplines(f.Sections, nSeg)
		prev := make([]math3d.Vec3, nSeg)
		cur := make([]math3d.Vec3, nSeg)
		rs.evalClosedRingInto(f.OriginCAD, 0, 0.0, nSeg, prev)
		for i := 0; i < len(f.Sections)-1; i++ {
			subs := baySubdivisions(f, f.Sections[i], f.Sections[i+1], i)
			for sub := 1; sub <= subs; sub++ {
				t := float64(sub) / float64(subs)
				rs.evalClosedRingInto(f.OriginCAD, i, t, nSeg, cur)
				for k := 0; k < nSeg; k++ {
					kn := (k + 1) % nSeg
					appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
				}
				prev, cur = cur, prev
			}
		}
		if f.OpenNose {
			appendFuselageEndShroud(mb, f, f.Sections[0], nSeg, false, compID, panelID)
		} else {
			appendClosedCap(mb, f, f.Sections[0], nSeg, false, compID, panelID)
		}
		if f.OpenAft {
			appendFuselageEndShroud(mb, f, f.Sections[len(f.Sections)-1], nSeg, true, compID, panelID)
		} else {
			appendClosedCap(mb, f, f.Sections[len(f.Sections)-1], nSeg, true, compID, panelID)
		}
		return
	}

	appendMixedOpenClosedFuselage(mb, f, nSeg, compID, panelID)
}

func appendMixedOpenClosedFuselage(
	mb *MeshBuffer,
	f model.FuselageSpec,
	nSeg int,
	compID uint32,
	panelID *uint32,
) {
	thickness := f.ShellThicknessM
	if thickness <= 0 {
		thickness = 0.035
	}
	const nArc = fuselageOpenSegs
	resolveArc := func(s model.FuselageSection) (float64, float64) {
		if open, st, en := f.EffectiveOpenArc(s); open {
			return st, en
		}
		return 180.0, 360.0
	}
	appendBulkhead := func(s model.FuselageSection, inner []math3d.Vec3, faceAft bool) {
		center := math3d.Vec3{
			X: f.OriginCAD.X + s.StationX,
			Y: f.OriginCAD.Y,
			Z: f.OriginCAD.Z + s.CenterZ,
		}
		pid := *panelID
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendTri(mb, center, inner[k], inner[k+1], compID, pid)
			} else {
				appendTri(mb, center, inner[k+1], inner[k], compID, pid)
			}
		}
		*panelID++
	}
	appendCoamingTransition := func(
		s model.FuselageSection,
		startDeg, endDeg, openRunLen float64,
		outer, inner []math3d.Vec3,
		faceAft bool,
	) {
		complementSpanDeg := (startDeg + 360.0) - endDeg
		if complementSpanDeg <= 1.0 || complementSpanDeg >= 359.0 {
			appendBulkhead(s, inner, faceAft)
			return
		}
		recessDist := math.Min(0.12, openRunLen*0.18)
		recessSign := 1.0
		if !faceAft {
			recessSign = -1.0
		}

		xB := f.OriginCAD.X + s.StationX
		upperOut := make([]math3d.Vec3, nArc+1)
		bevelMid := make([]math3d.Vec3, nArc+1)
		sillIn := make([]math3d.Vec3, nArc+1)

		upperOut[0] = outer[nArc]
		upperOut[nArc] = outer[0]
		for k := 1; k < nArc; k++ {
			u := float64(k) / float64(nArc)
			th := (endDeg + u*complementSpanDeg) * math.Pi / 180.0
			y, z := EvaluateFuselageSectionPoint(s, th)
			upperOut[k] = math3d.Vec3{
				X: xB,
				Y: f.OriginCAD.Y + y,
				Z: f.OriginCAD.Z + s.CenterZ + z,
			}
		}

		for k := 0; k <= nArc; k++ {
			u := float64(k) / float64(nArc)
			sinU := math.Sin(math.Pi * u)
			sillY := inner[nArc].Y + u*(inner[0].Y-inner[nArc].Y)
			sillZ := inner[nArc].Z + u*(inner[0].Z-inner[nArc].Z)
			sillIn[k] = math3d.Vec3{
				X: xB + recessSign*recessDist*sinU,
				Y: sillY,
				Z: sillZ,
			}
			bevelMid[k] = math3d.Vec3{
				X: xB + recessSign*recessDist*0.45*sinU,
				Y: 0.5 * (upperOut[k].Y + sillIn[k].Y),
				Z: sillIn[k].Z + 0.62*(upperOut[k].Z-sillIn[k].Z),
			}
		}

		// 2-step sloped/beveled coaming collar sealing the exposed closed upper arch
		// cleanly down to the recessed inner cockpit sill.
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendQuad(mb, upperOut[k], upperOut[k+1], bevelMid[k+1], bevelMid[k], compID, panelID)
				appendQuad(mb, bevelMid[k], bevelMid[k+1], sillIn[k+1], sillIn[k], compID, panelID)
			} else {
				appendQuad(mb, upperOut[k], bevelMid[k], bevelMid[k+1], upperOut[k+1], compID, panelID)
				appendQuad(mb, bevelMid[k], sillIn[k], sillIn[k+1], bevelMid[k+1], compID, panelID)
			}
		}

		// Flush lower bulkhead below the coaming sill + underside of the recessed glare-shield lip.
		bulkheadCenter := math3d.Vec3{
			X: xB,
			Y: f.OriginCAD.Y,
			Z: f.OriginCAD.Z + s.CenterZ,
		}
		pid := *panelID
		for k := 0; k < nArc; k++ {
			if faceAft {
				appendTri(mb, bulkheadCenter, sillIn[k], sillIn[k+1], compID, pid)
				appendTri(mb, bulkheadCenter, inner[k], inner[k+1], compID, pid)
			} else {
				appendTri(mb, bulkheadCenter, sillIn[k+1], sillIn[k], compID, pid)
				appendTri(mb, bulkheadCenter, inner[k+1], inner[k], compID, pid)
			}
		}
		*panelID++
	}
	flangeW := math.Min(thickness*0.45, 0.018)
	flangeDrop := math.Min(thickness*0.40, 0.016)
	coamingFlangePts := func(inPt math3d.Vec3, inwardSign float64) (flange, ret math3d.Vec3) {
		flange = math3d.Vec3{
			X: inPt.X,
			Y: inPt.Y + inwardSign*flangeW,
			Z: inPt.Z - flangeDrop*0.25,
		}
		ret = math3d.Vec3{
			X: inPt.X,
			Y: inPt.Y,
			Z: inPt.Z - flangeDrop,
		}
		return flange, ret
	}

	n := len(f.Sections)
	spanOpen := make([]bool, n-1)
	for i := 0; i < n-1; i++ {
		if f.Sections[i].OpenLoop && f.Sections[i+1].OpenLoop {
			spanOpen[i] = true
		}
	}
	// If only isolated single stations have OpenLoop, open their trailing span so the cutout renders.
	anySpanOpen := false
	for _, op := range spanOpen {
		if op {
			anySpanOpen = true
			break
		}
	}
	if !anySpanOpen {
		for i := 0; i < n-1; i++ {
			if f.Sections[i].OpenLoop || f.Sections[i+1].OpenLoop {
				spanOpen[i] = true
			}
		}
	}

	// Partition bays into maximal contiguous runs of identical open/closed state so
	// cubic axial splines never smear across cockpit bulkhead boundaries.
	for runStart := 0; runStart < n-1; {
		isOpen := spanOpen[runStart]
		runEnd := runStart
		for runEnd+1 < n-1 && spanOpen[runEnd+1] == isOpen {
			runEnd++
		}
		runSecs := f.Sections[runStart : runEnd+2]

		if !isOpen {
			rs := newClosedRunSplines(runSecs, nSeg)
			prev := make([]math3d.Vec3, nSeg)
			cur := make([]math3d.Vec3, nSeg)
			rs.evalClosedRingInto(f.OriginCAD, 0, 0.0, nSeg, prev)
			for b := 0; b <= runEnd-runStart; b++ {
				subs := baySubdivisions(f, runSecs[b], runSecs[b+1], runStart+b)
				for sub := 1; sub <= subs; sub++ {
					t := float64(sub) / float64(subs)
					rs.evalClosedRingInto(f.OriginCAD, b, t, nSeg, cur)
					for k := 0; k < nSeg; k++ {
						kn := (k + 1) % nSeg
						appendQuad(mb, prev[k], prev[kn], cur[kn], cur[k], compID, panelID)
					}
					prev, cur = cur, prev
				}
			}
			runStart = runEnd + 1
			continue
		}

		// Open run: resolve arc angles across every station in the run.
		m := len(runSecs)
		startDegs := make([]float64, m)
		endDegs := make([]float64, m)
		for j, s := range runSecs {
			startDegs[j], endDegs[j] = resolveArc(s)
		}
		for j := 0; j < m-1; j++ {
			if !runSecs[j].OpenLoop && runSecs[j+1].OpenLoop {
				startDegs[j], endDegs[j] = startDegs[j+1], endDegs[j+1]
			} else if runSecs[j].OpenLoop && !runSecs[j+1].OpenLoop {
				startDegs[j+1], endDegs[j+1] = startDegs[j], endDegs[j]
			}
		}

		rs := newOpenRunSplines(runSecs, startDegs, endDegs, nArc)
		prevOut, prevIn := rs.evalOpenArcPair(f.OriginCAD, 0, 0.0, startDegs[0], endDegs[0], thickness, nArc)
		openRunLen := math.Abs(runSecs[m-1].StationX - runSecs[0].StationX)

		// Forward transition: seamless sloped coaming collar when preceded by a closed run,
		// or simple end-cap bulkhead when the fuselage begins open.
		if runStart > 0 {
			appendCoamingTransition(
				runSecs[0],
				startDegs[0],
				endDegs[0],
				openRunLen,
				prevOut,
				prevIn,
				true,
			)
		} else {
			appendBulkhead(runSecs[0], prevIn, true)
			for k := 0; k < nArc; k++ {
				appendQuad(mb, prevIn[k], prevIn[k+1], prevOut[k+1], prevOut[k], compID, panelID)
			}
		}

		// Close front triangular ends of the longitudinal coaming trim flanges.
		pLFlange, pLRet := coamingFlangePts(prevIn[0], 1.0)
		pRFlange, pRRet := coamingFlangePts(prevIn[nArc], -1.0)
		pidFlange := *panelID
		appendTri(mb, prevIn[0], pLRet, pLFlange, compID, pidFlange)
		appendTri(mb, prevIn[nArc], pRFlange, pRRet, compID, pidFlange)
		*panelID++

		kL := nArc / 4
		kR := nArc - kL
		for b := 0; b <= runEnd-runStart; b++ {
			subs := baySubdivisions(f, runSecs[b], runSecs[b+1], runStart+b)
			for sub := 1; sub <= subs; sub++ {
				t := float64(sub) / float64(subs)
				stDeg := startDegs[b] + t*(startDegs[b+1]-startDegs[b])
				enDeg := endDegs[b] + t*(endDegs[b+1]-endDegs[b])
				curOut, curIn := rs.evalOpenArcPair(f.OriginCAD, b, t, stDeg, enDeg, thickness, nArc)
				for k := 0; k < nArc; k++ {
					// Outer skin (outward CCW)
					appendQuad(mb, prevOut[k], prevOut[k+1], curOut[k+1], curOut[k], compID, panelID)
					// Inner cockpit wall (inward CCW)
					appendQuad(mb, prevIn[k+1], prevIn[k], curIn[k], curIn[k+1], compID, panelID)
				}
				// Longitudinal cockpit coaming rim caps + subtle inward trim flanges sealed to inner wall
				appendQuad(mb, prevIn[0], prevOut[0], curOut[0], curIn[0], compID, panelID)
				appendQuad(mb, prevOut[nArc], prevIn[nArc], curIn[nArc], curOut[nArc], compID, panelID)

				cLFlange, cLRet := coamingFlangePts(curIn[0], 1.0)
				appendQuad(mb, pLFlange, prevIn[0], curIn[0], cLFlange, compID, panelID)
				appendQuad(mb, pLRet, pLFlange, cLFlange, cLRet, compID, panelID)

				cRFlange, cRRet := coamingFlangePts(curIn[nArc], -1.0)
				appendQuad(mb, prevIn[nArc], pRFlange, cRFlange, curIn[nArc], compID, panelID)
				appendQuad(mb, pRFlange, pRRet, cRRet, cRFlange, compID, panelID)

				// Recessed inner cockpit tub floor spanning lower quarter points
				if kR > kL {
					appendQuad(mb, prevIn[kL], curIn[kL], curIn[kR], prevIn[kR], compID, panelID)
				}
				prevOut, prevIn = curOut, curIn
				pLFlange, pLRet = cLFlange, cLRet
				pRFlange, pRRet = cRFlange, cRRet
			}
		}

		// Close aft triangular ends of the longitudinal coaming trim flanges.
		pidFlange = *panelID
		appendTri(mb, prevIn[0], pLFlange, pLRet, compID, pidFlange)
		appendTri(mb, prevIn[nArc], pRRet, pRFlange, compID, pidFlange)
		*panelID++

		// Aft transition: seamless sloped coaming collar when followed by a closed run,
		// or simple end-cap bulkhead when the fuselage ends open.
		if runEnd < n-2 {
			appendCoamingTransition(
				runSecs[m-1],
				startDegs[m-1],
				endDegs[m-1],
				openRunLen,
				prevOut,
				prevIn,
				false,
			)
		} else {
			appendBulkhead(runSecs[m-1], prevIn, false)
			for k := 0; k < nArc; k++ {
				appendQuad(mb, prevOut[k], prevOut[k+1], prevIn[k+1], prevIn[k], compID, panelID)
			}
		}

		runStart = runEnd + 1
	}

	if !spanOpen[0] {
		if f.OpenNose {
			appendFuselageEndShroud(mb, f, f.Sections[0], nSeg, false, compID, panelID)
		} else {
			appendClosedCap(mb, f, f.Sections[0], nSeg, false, compID, panelID)
		}
	}
	if !spanOpen[n-2] {
		if f.OpenAft {
			appendFuselageEndShroud(mb, f, f.Sections[n-1], nSeg, true, compID, panelID)
		} else {
			appendClosedCap(mb, f, f.Sections[n-1], nSeg, true, compID, panelID)
		}
	}
}

func fuselageHasContour(f model.FuselageSpec) bool {
	for _, s := range f.Sections {
		if len(s.ContourYZ) >= 3 {
			return true
		}
	}
	return false
}

// appendClosedCap closes a closed fuselage nose (-X) or aft (+X) station ring
// with an outward-CCW triangle fan to the section centerline.
func appendClosedCap(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	compID uint32,
	panelID *uint32,
) {
	if nSeg < 3 || (len(s.ContourYZ) < 3 && (s.Width <= 1e-4 || s.Height <= 1e-4)) {
		return
	}
	x := f.OriginCAD.X + s.StationX
	center := math3d.Vec3{
		X: x,
		Y: f.OriginCAD.Y,
		Z: f.OriginCAD.Z + s.CenterZ,
	}
	yz := evalClosedSectionYZ(s, nSeg, fuselageHasContour(f))
	ring := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		ring[k] = math3d.Vec3{
			X: x,
			Y: f.OriginCAD.Y + yz[k][0],
			Z: f.OriginCAD.Z + s.CenterZ + yz[k][1],
		}
	}
	pid := *panelID
	for k := 0; k < nSeg; k++ {
		kn := (k + 1) % nSeg
		if isAft {
			appendTri(mb, center, ring[k], ring[kn], compID, pid)
		} else {
			appendTri(mb, center, ring[kn], ring[k], compID, pid)
		}
	}
	*panelID++
}

// appendFuselageEndShroud lofts an aerodynamic multi-step lip (smooth rounded
// intake cowl on OpenNose, crisp machined bevel on OpenAft) transitioning into
// a recessed internal shroud tunnel (omitting any flat disc cap).
func appendFuselageEndShroud(
	mb *MeshBuffer,
	f model.FuselageSpec,
	s model.FuselageSection,
	nSeg int,
	isAft bool,
	compID uint32,
	panelID *uint32,
) {
	if nSeg < 3 || (len(s.ContourYZ) < 3 && (s.Width <= 0.02 || s.Height <= 0.02)) {
		return
	}
	fusLen := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
	depth := 0.35
	if !isAft {
		depth = 0.30
	}
	if fusLen > 0 && depth > fusLen*0.40 {
		depth = fusLen * 0.40
	}
	if depth < 0.04 {
		return
	}
	thick := f.ShellThicknessM
	if thick <= 0 {
		thick = 0.035
	}
	lipLen := math.Min(thick*1.10, depth*0.30)

	xEnd := f.OriginCAD.X + s.StationX
	xDeep := xEnd - depth
	if !isAft {
		xDeep = xEnd + depth
	}

	type lipProfileRing struct {
		x         float64
		insetFrac float64
		useDeep   bool
	}
	var profile []lipProfileRing
	if isAft {
		// Crisp 2-step beveled nozzle lip: outer 45-deg chamfer -> flat trailing rim -> inner bevel -> shroud tunnel
		profile = []lipProfileRing{
			{x: xEnd, insetFrac: 0.0},
			{x: xEnd + lipLen*0.42, insetFrac: 0.42},
			{x: xEnd + lipLen*0.42, insetFrac: 0.78},
			{x: xEnd + lipLen*0.08, insetFrac: 1.00},
			{x: xDeep, insetFrac: 1.00, useDeep: true},
		}
	} else {
		// Smooth rounded aerodynamic intake cowl edge curving cleanly into the intake throat
		xThroat := math.Min(xEnd+lipLen*0.35, xDeep-1e-3)
		profile = []lipProfileRing{
			{x: xEnd, insetFrac: 0.0},
			{x: xEnd - lipLen*0.32, insetFrac: 0.18},
			{x: xEnd - lipLen*0.38, insetFrac: 0.58},
			{x: xEnd - lipLen*0.16, insetFrac: 0.92},
			{x: xThroat, insetFrac: 1.00},
			{x: xDeep, insetFrac: 1.00, useDeep: true},
		}
	}

	yz := evalClosedSectionYZ(s, nSeg, fuselageHasContour(f))
	rings := make([][]math3d.Vec3, len(profile))
	for r := range profile {
		rings[r] = make([]math3d.Vec3, nSeg)
	}
	for k := 0; k < nSeg; k++ {
		y, z := yz[k][0], yz[k][1]
		rad := math.Hypot(y, z)
		insetLip := math.Min(thick, rad*0.35)
		insetDeep := math.Min(thick*1.20, rad*0.42)
		for r, pr := range profile {
			inset := insetLip * pr.insetFrac
			if pr.useDeep {
				inset = insetDeep
			}
			yr, zr := y, z
			if rad > 1e-6 && inset > 0 {
				sc := (rad - inset) / rad
				yr, zr = y*sc, z*sc
			}
			rings[r][k] = math3d.Vec3{
				X: pr.x,
				Y: f.OriginCAD.Y + yr,
				Z: f.OriginCAD.Z + s.CenterZ + zr,
			}
		}
	}

	for r := 0; r < len(rings)-1; r++ {
		a, b := rings[r], rings[r+1]
		for k := 0; k < nSeg; k++ {
			kn := (k + 1) % nSeg
			if isAft {
				appendQuad(mb, a[k], a[kn], b[kn], b[k], compID, panelID)
			} else {
				appendQuad(mb, a[kn], a[k], b[k], b[kn], compID, panelID)
			}
		}
	}
}

func effectiveWingDihedrals(w model.WingSpec) []float64 {
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if w.Role == "vtail" && w.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

func evalAirfoilProfile(spec model.AirfoilSpec, chord float64, us []float64) (zUpper, zLower []float64) {
	n := len(us)
	zUpper = make([]float64, n)
	zLower = make([]float64, n)
	evalAirfoilProfileInto(spec, chord, us, zUpper, zLower)
	return zUpper, zLower
}

func evalAirfoilProfileInto(spec model.AirfoilSpec, chord float64, us, zUpper, zLower []float64) {
	n := len(us)
	if n == 0 {
		return
	}

	tc := 0.10
	var maxCamber, camberPos float64
	if spec.ThickMax > 0.01 && spec.ThickMax < 0.40 {
		tc = spec.ThickMax
	} else if len(spec.Code) == 4 && (spec.Type == "naca4" || spec.Type == "") {
		d0, d1, d2, d3 := spec.Code[0]-'0', spec.Code[1]-'0', spec.Code[2]-'0', spec.Code[3]-'0'
		if d0 <= 9 && d1 <= 9 && d2 <= 9 && d3 <= 9 {
			tCode := float64(int(d2)*10+int(d3)) / 100.0
			if tCode > 0.01 && tCode < 0.40 {
				tc = tCode
			}
			maxCamber = float64(d0) / 100.0
			camberPos = float64(d1) / 10.0
		}
	}

	thick := math.Max(chord*tc, 0.04)
	kind := strings.ToLower(strings.TrimSpace(spec.Type))

	for j, u := range us {
		var yt float64
		switch kind {
		case "diamond":
			if u <= 0.5 {
				yt = thick * u
			} else {
				yt = thick * (1.0 - u)
			}
		case "biconvex":
			yt = 2.0 * thick * u * (1.0 - u)
		default:
			// Closed-TE NACA 4-digit thickness distribution (smooth circular LE via sqrt(u)).
			u2 := u * u
			u3 := u2 * u
			u4 := u2 * u2
			yt = 5.0 * thick * (0.2969*math.Sqrt(u) - 0.1260*u - 0.3516*u2 + 0.2843*u3 - 0.1036*u4)
			if yt < 0 {
				yt = 0
			}
		}

		var yc float64
		if maxCamber > 0 && camberPos > 0.05 && camberPos < 0.95 {
			if u < camberPos {
				yc = chord * (maxCamber / (camberPos * camberPos)) * (2.0*camberPos*u - u*u)
			} else {
				om := 1.0 - camberPos
				yc = chord * (maxCamber / (om * om)) * ((1.0 - 2.0*camberPos) + 2.0*camberPos*u - u*u)
			}
		}

		zUpper[j] = yc + yt
		zLower[j] = yc - yt
	}
	zUpper[0], zLower[0] = 0, 0
	zUpper[n-1], zLower[n-1] = 0, 0
}

var wingChordBaseU = func() []float64 {
	raw := make([]float64, wingAirfoilChordPts)
	for j := 0; j < wingAirfoilChordPts; j++ {
		theta := math.Pi * float64(j) / float64(wingAirfoilChordPts-1)
		raw[j] = 0.5 * (1.0 - math.Cos(theta))
	}
	raw[0] = 0.0
	raw[wingAirfoilChordPts-1] = 1.0
	return raw
}()

func sortedUniqueFracs(vals []float64, minGap float64) []float64 {
	// Insertion sort (tiny slice <= 64 elements).
	for i := 1; i < len(vals); i++ {
		v := vals[i]
		j := i - 1
		for j >= 0 && vals[j] > v {
			vals[j+1] = vals[j]
			j--
		}
		vals[j+1] = v
	}
	out := make([]float64, 0, len(vals))
	for _, v := range vals {
		if v < 0 {
			v = 0
		}
		if v > 1 {
			v = 1
		}
		if len(out) == 0 || v-out[len(out)-1] >= minGap {
			out = append(out, v)
		}
	}
	if len(out) > 0 && out[len(out)-1] < 1.0 {
		if 1.0-out[len(out)-1] < minGap {
			out[len(out)-1] = 1.0
		} else {
			out = append(out, 1.0)
		}
	}
	return out
}

type wingControlLayout struct {
	isMainWing bool
	isVTail    bool
	isVStab    bool
	isHTail    bool
	isCanard   bool
	isTail     bool
}

func resolveWingControlLayout(role string) wingControlLayout {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "main_wing":
		return wingControlLayout{isMainWing: true}
	case "vtail":
		return wingControlLayout{isVTail: true, isTail: true}
	case "vstab":
		return wingControlLayout{isVStab: true, isVTail: true, isTail: true}
	case "hstab", "htail":
		return wingControlLayout{isHTail: true, isTail: true}
	case "canard":
		return wingControlLayout{isCanard: true, isHTail: true, isTail: true}
	default:
		return wingControlLayout{}
	}
}

type controlSurfaceKind uint8

const (
	ctrlFlap controlSurfaceKind = iota
	ctrlAileron
	ctrlSlat
	ctrlRuddervator
	ctrlRudder
	ctrlElevator
	ctrlCanard
)

type wingControlSurfaceSpec struct {
	kind       controlSurfaceKind
	sStart     float64
	sEnd       float64
	isLE       bool
	uHinge     float64
	deflectDeg float64 // +deg: TE down (-N) or LE droop down (-N)
	hingeFracs []float64
}

type resolvedControlSurface struct {
	wingControlSurfaceSpec
	uCove      float64 // fixed wingbox termination chord fraction
	uMoveEdge  float64 // movable body facing edge (uFlapLE for TE, uSlatTE for LE)
	sMoveStart float64 // movable body inboard span fraction (inset by ~18mm air slot)
	sMoveEnd   float64 // movable body outboard span fraction (inset by ~18mm air slot)
}

func clampDeflectionDeg(deg float64) float64 {
	if math.IsNaN(deg) || math.IsInf(deg, 0) {
		return 0
	}
	return math.Max(-45.0, math.Min(45.0, deg))
}

// resolveSurfaceDeflectionDeg maps live ControlDeflections onto the local
// airfoil-plane deflection angle (+deg = TE in -N, or LE droop in -N for slats)
// honoring aerodynamic right-hand-rule signs on both starboard (+1) and port (-1).
func resolveSurfaceDeflectionDeg(kind controlSurfaceKind, defl ControlDeflections, sign float64) float64 {
	switch kind {
	case ctrlFlap:
		return clampDeflectionDeg(defl.FlapDeg)
	case ctrlSlat:
		return clampDeflectionDeg(defl.SlatDeg)
	case ctrlAileron:
		// Roll RIGHT (+AileronDeg): starboard (sign>0) TE UP (+Z => -deg), port (sign<0) TE DOWN (-Z => +deg).
		return clampDeflectionDeg(-sign * defl.AileronDeg)
	case ctrlElevator:
		// Pitch UP (+ElevatorDeg): aft hstab TE UP (+Z => -deg).
		return clampDeflectionDeg(-defl.ElevatorDeg)
	case ctrlCanard:
		// Pitch UP (+ElevatorDeg): forward canard TE DOWN (-Z => +deg).
		return clampDeflectionDeg(defl.ElevatorDeg)
	case ctrlRudder:
		// Yaw RIGHT (+RudderDeg): single vstab rudder TE RIGHT (+Y => +sign*deg since ny = -sign*sinD).
		return clampDeflectionDeg(sign * defl.RudderDeg)
	case ctrlRuddervator:
		// Twin V-tail ruddervators: Pitch UP lifts both TE (+Z => -ElevatorDeg);
		// Yaw RIGHT deflects BOTH port & starboard TE RIGHT (+Y => +sign*RudderDeg).
		return clampDeflectionDeg(sign*defl.RudderDeg - defl.ElevatorDeg)
	default:
		return 0
	}
}

func (cl wingControlLayout) surfaceSpecs() []wingControlSurfaceSpec {
	if cl.isMainWing {
		return []wingControlSurfaceSpec{
			{
				kind: ctrlFlap, sStart: 0.16, sEnd: 0.54, isLE: false, uHinge: 0.72,
				hingeFracs: []float64{0.22, 0.35, 0.48},
			},
			{
				kind: ctrlAileron, sStart: 0.56, sEnd: 0.91, isLE: false, uHinge: 0.72,
				hingeFracs: []float64{0.63, 0.76, 0.86},
			},
			{
				kind: ctrlSlat, sStart: 0.18, sEnd: 0.88, isLE: true, uHinge: 0.14,
				hingeFracs: []float64{0.28, 0.52, 0.76},
			},
		}
	}
	if cl.isVStab {
		return []wingControlSurfaceSpec{
			{
				kind: ctrlRudder, sStart: 0.12, sEnd: 0.90, isLE: false, uHinge: 0.70,
				hingeFracs: []float64{0.26, 0.51, 0.76},
			},
		}
	}
	if cl.isVTail {
		return []wingControlSurfaceSpec{
			{
				kind: ctrlRuddervator, sStart: 0.12, sEnd: 0.90, isLE: false, uHinge: 0.70,
				hingeFracs: []float64{0.26, 0.51, 0.76},
			},
		}
	}
	if cl.isCanard {
		return []wingControlSurfaceSpec{
			{
				kind: ctrlCanard, sStart: 0.14, sEnd: 0.88, isLE: false, uHinge: 0.70,
				hingeFracs: []float64{0.28, 0.51, 0.74},
			},
		}
	}
	if cl.isHTail {
		return []wingControlSurfaceSpec{
			{
				kind: ctrlElevator, sStart: 0.14, sEnd: 0.88, isLE: false, uHinge: 0.70,
				hingeFracs: []float64{0.28, 0.51, 0.74},
			},
		}
	}
	return nil
}

type wingSectionAnchor struct {
	spanY   float64
	sFrac   float64
	x, y, z float64
	chord   float64
	ny, nz  float64
	airfoil model.AirfoilSpec
}

type wingStationSample struct {
	xs, ys, zs float64
	chord      float64
	ny, nz     float64
	bayIdx     int
	bayV       float64
}

func buildWingAnchors(w model.WingSpec, dihedrals []float64, sign float64) ([]wingSectionAnchor, float64) {
	nSec := len(w.Sections)
	anchors := make([]wingSectionAnchor, nSec)
	spanStart := w.Sections[0].SpanY
	totalSpan := w.Sections[nSec-1].SpanY - spanStart

	sinD0, cosD0 := math.Sincos(dihedrals[0])
	xLE := w.OriginCAD.X
	yLE := sign * (w.OriginCAD.Y + w.Sections[0].SpanY*cosD0)
	zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0

	for i := 0; i < nSec; i++ {
		sec := w.Sections[i]
		if i > 0 {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sweep := sec.SweepRad
			if math.Abs(sweep) < 1e-12 && math.Abs(prev.SweepRad) >= 1e-12 {
				sweep = prev.SweepRad
			}
			const maxSweepRad = 88.0 * math.Pi / 180.0
			sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
			dx := ds*math.Tan(sweep) + sec.SweepFrac*(prev.Chord-sec.Chord)
			sinD, cosD := math.Sincos(dihedrals[i])
			xLE += dx
			yLE += sign * (ds * cosD)
			zLE += ds * sinD
		}
		sinN, cosN := math.Sincos(dihedrals[i])
		var sFrac float64
		if totalSpan > 1e-6 {
			sFrac = (sec.SpanY - spanStart) / totalSpan
		}
		anchors[i] = wingSectionAnchor{
			spanY:   sec.SpanY,
			sFrac:   sFrac,
			x:       xLE + sec.OffsetCAD.X,
			y:       yLE + sign*sec.OffsetCAD.Y,
			z:       zLE + sec.OffsetCAD.Z,
			chord:   sec.Chord,
			ny:      -sign * sinN,
			nz:      cosN,
			airfoil: sec.Airfoil,
		}
	}
	return anchors, totalSpan
}

func evalWingStationAtS(anchors []wingSectionAnchor, sFrac float64) wingStationSample {
	if sFrac < 0 {
		sFrac = 0
	} else if sFrac > 1 {
		sFrac = 1
	}
	bay := len(anchors) - 2
	for i := 0; i < len(anchors)-1; i++ {
		if sFrac <= anchors[i+1].sFrac+1e-9 || i == len(anchors)-2 {
			bay = i
			break
		}
	}
	a0, a1 := anchors[bay], anchors[bay+1]
	ds := a1.sFrac - a0.sFrac
	v := 0.0
	if ds > 1e-9 {
		v = (sFrac - a0.sFrac) / ds
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
	}
	ny := a0.ny + v*(a1.ny-a0.ny)
	nz := a0.nz + v*(a1.nz-a0.nz)
	if nLen := math.Hypot(ny, nz); nLen > 1e-9 {
		ny /= nLen
		nz /= nLen
	}
	return wingStationSample{
		xs:     a0.x + v*(a1.x-a0.x),
		ys:     a0.y + v*(a1.y-a0.y),
		zs:     a0.z + v*(a1.z-a0.z),
		chord:  a0.chord + v*(a1.chord-a0.chord),
		ny:     ny,
		nz:     nz,
		bayIdx: bay,
		bayV:   v,
	}
}

func evalStationAirfoil(anchors []wingSectionAnchor, st wingStationSample, us []float64) ([]float64, []float64) {
	a0, a1 := anchors[st.bayIdx], anchors[st.bayIdx+1]
	zu0, zl0 := evalAirfoilProfile(a0.airfoil, a0.chord, us)
	zu1, zl1 := evalAirfoilProfile(a1.airfoil, a1.chord, us)
	zu := make([]float64, len(us))
	zl := make([]float64, len(us))
	for j := range us {
		zu[j] = zu0[j] + st.bayV*(zu1[j]-zu0[j])
		zl[j] = zl0[j] + st.bayV*(zl1[j]-zl0[j])
	}
	return zu, zl
}

func evalStationPoints(anchors []wingSectionAnchor, st wingStationSample, us []float64) (uPts, lPts []math3d.Vec3) {
	zu, zl := evalStationAirfoil(anchors, st, us)
	uPts = make([]math3d.Vec3, len(us))
	lPts = make([]math3d.Vec3, len(us))
	for j, u := range us {
		px := st.xs + u*st.chord
		uPts[j] = math3d.Vec3{X: px, Y: st.ys + st.ny*zu[j], Z: st.zs + st.nz*zu[j]}
		lPts[j] = math3d.Vec3{X: px, Y: st.ys + st.ny*zl[j], Z: st.zs + st.nz*zl[j]}
	}
	return uPts, lPts
}

// appendAirfoilCap seals a spanwise airfoil section slice (upperPts[0..m-1], lowerPts[0..m-1])
// with strictly outward CCW normals facing outboard (faceOutboard=true) or inboard (false).
func appendAirfoilCap(
	mb *MeshBuffer,
	uPts, lPts []math3d.Vec3,
	faceOutboard bool,
	sign float64,
	compID uint32,
	panelID *uint32,
	flags uint32,
) {
	m := len(uPts)
	if m < 2 || len(lPts) != m {
		return
	}
	posOrder := (sign > 0) == faceOutboard
	pid := (*panelID & 0xFFFF) | flags
	for j := 0; j < m-1; j++ {
		d0 := uPts[j].Sub(lPts[j]).Norm()
		d1 := uPts[j+1].Sub(lPts[j+1]).Norm()
		switch {
		case d0 <= 1e-6 && d1 <= 1e-6:
			continue
		case d0 <= 1e-6:
			if posOrder {
				appendTri(mb, uPts[j], uPts[j+1], lPts[j+1], compID, pid)
			} else {
				appendTri(mb, uPts[j], lPts[j+1], uPts[j+1], compID, pid)
			}
		case d1 <= 1e-6:
			if posOrder {
				appendTri(mb, uPts[j], uPts[j+1], lPts[j], compID, pid)
			} else {
				appendTri(mb, lPts[j], uPts[j+1], uPts[j], compID, pid)
			}
		default:
			if posOrder {
				appendQuadTagged(mb, uPts[j], uPts[j+1], lPts[j+1], lPts[j], compID, panelID, flags)
			} else {
				appendQuadTagged(mb, lPts[j], lPts[j+1], uPts[j+1], uPts[j], compID, panelID, flags)
			}
		}
	}
	*panelID++
}

// appendOrientedBox emits a closed 6-face 3D box in an explicit right-handed frame
// (ex, ey, ez where ex x ey = ez) centered at center with half-extents (hx, hy, hz).
func appendOrientedBox(
	mb *MeshBuffer,
	center, ex, ey, ez math3d.Vec3,
	hx, hy, hz float64,
	compID uint32,
	panelID *uint32,
	flags uint32,
) {
	pt := func(sx, sy, sz float64) math3d.Vec3 {
		return center.Add(ex.Scale(sx * hx)).Add(ey.Scale(sy * hy)).Add(ez.Scale(sz * hz))
	}
	p000, p100 := pt(-1, -1, -1), pt(1, -1, -1)
	p010, p110 := pt(-1, 1, -1), pt(1, 1, -1)
	p001, p101 := pt(-1, -1, 1), pt(1, -1, 1)
	p011, p111 := pt(-1, 1, 1), pt(1, 1, 1)

	appendQuadTagged(mb, p100, p110, p111, p101, compID, panelID, flags) // +ex
	appendQuadTagged(mb, p010, p000, p001, p011, compID, panelID, flags) // -ex
	appendQuadTagged(mb, p010, p011, p111, p110, compID, panelID, flags) // +ey
	appendQuadTagged(mb, p000, p100, p101, p001, compID, panelID, flags) // -ey
	appendQuadTagged(mb, p001, p101, p111, p011, compID, panelID, flags) // +ez
	appendQuadTagged(mb, p000, p010, p110, p100, compID, panelID, flags) // -ez
}

// appendHingeClevisBracket emits a solid 3D metallic clevis hinge bracket physically
// bridging the open air slot between the fixed wingbox cove and the movable control surface.
func appendHingeClevisBracket(
	mb *MeshBuffer,
	anchors []wingSectionAnchor,
	cs resolvedControlSurface,
	sFrac, sign float64,
	compID uint32,
	panelID *uint32,
) {
	st := evalWingStationAtS(anchors, sFrac)
	if st.chord <= 1e-4 {
		return
	}
	uProbe := []float64{cs.uHinge}
	zu, zl := evalStationAirfoil(anchors, st, uProbe)
	zc := 0.5 * (zu[0] + zl[0])
	halfT := math.Max(0.008, 0.5*(zu[0]-zl[0]))

	var uMin, uMax float64
	if cs.isLE {
		uMin = math.Max(0.02, cs.uMoveEdge-0.018)
		uMax = math.Min(0.45, cs.uCove+0.018)
	} else {
		uMin = math.Max(0.45, cs.uCove-0.018)
		uMax = math.Min(0.96, cs.uMoveEdge+0.022)
	}
	xMid := st.xs + 0.5*(uMin+uMax)*st.chord
	hx := 0.5 * (uMax - uMin) * st.chord
	hy := math.Max(0.009, math.Min(0.016, st.chord*0.0045))
	hz := math.Max(0.006, math.Min(0.024, halfT*0.46))

	ex := math3d.Vec3{X: 1, Y: 0, Z: 0}
	ez := math3d.Vec3{X: 0, Y: st.ny, Z: st.nz}.Normalized()
	ey := ez.Cross(ex).Normalized() // ex x ey = ez (right-handed)
	center := math3d.Vec3{X: xMid, Y: st.ys + st.ny*zc, Z: st.zs + st.nz*zc}
	appendOrientedBox(mb, center, ex, ey, ez, hx, hy, hz, compID, panelID, PanelFlagHingeGroove)
}

// appendControlSurfaceBody emits an independent, watertight, closed 3D movable control
// surface (TE flap/aileron/ruddervator/elevator with cylindrical rounded torque-tube nose,
// or LE slat with sealed aft cove wall), rotated about its hinge axis by cs.deflectDeg.
func appendControlSurfaceBody(
	mb *MeshBuffer,
	anchors []wingSectionAnchor,
	cs resolvedControlSurface,
	sign float64,
	compID uint32,
	panelID *uint32,
) {
	if cs.sMoveEnd <= cs.sMoveStart+1e-4 {
		return
	}
	const nCtrlSpan = 8
	sStops := make([]float64, 0, nCtrlSpan+len(anchors)+2)
	for k := 0; k <= nCtrlSpan; k++ {
		sStops = append(sStops, cs.sMoveStart+(cs.sMoveEnd-cs.sMoveStart)*float64(k)/float64(nCtrlSpan))
	}
	for _, a := range anchors {
		if a.sFrac > cs.sMoveStart+1e-4 && a.sFrac < cs.sMoveEnd-1e-4 {
			sStops = append(sStops, a.sFrac)
		}
	}
	sStops = sortedUniqueFracs(sStops, 0.001)
	if len(sStops) < 2 {
		return
	}

	// Rotation angle in local (X, N) airfoil plane:
	// TE surface: +deflectDeg drops TE in -N direction.
	// LE slat:    +deflectDeg droops LE (dx < 0) in -N direction => negate angle.
	theta := cs.deflectDeg * math.Pi / 180.0
	if cs.isLE {
		theta = -theta
	}
	sinT, cosT := math.Sincos(theta)

	const nNose = 5
	const nSkin = 8

	evalSection := func(sFrac float64) (uPts, lPts []math3d.Vec3) {
		st := evalWingStationAtS(anchors, sFrac)
		uHingeProbe := []float64{cs.uHinge}
		zuH, zlH := evalStationAirfoil(anchors, st, uHingeProbe)
		xHinge := st.xs + cs.uHinge*st.chord
		nHinge := 0.5 * (zuH[0] + zlH[0])

		rotPt := func(xLocal, nLocal float64) math3d.Vec3 {
			dx := xLocal - xHinge
			dn := nLocal - nHinge
			rx := dx*cosT + dn*sinT
			rn := -dx*sinT + dn*cosT
			return math3d.Vec3{
				X: xHinge + rx,
				Y: st.ys + st.ny*(nHinge+rn),
				Z: st.zs + st.nz*(nHinge+rn),
			}
		}

		if !cs.isLE {
			// Trailing-edge control surface: cylindrical rounded torque-tube nose facing into cove,
			// followed by clean upper/lower airfoil skins tapering to the trailing edge.
			uProbe := []float64{cs.uMoveEdge}
			zuLE, zlLE := evalStationAirfoil(anchors, st, uProbe)
			zcLE := 0.5 * (zuLE[0] + zlLE[0])
			rLE := math.Max(0.004, 0.5*(zuLE[0]-zlLE[0]))
			maxR := 0.25 * (1.0 - cs.uMoveEdge) * st.chord
			if rLE > maxR {
				rLE = math.Max(0.003, maxR)
			}
			xCenter := st.xs + cs.uMoveEdge*st.chord + rLE
			uSkinStart := cs.uMoveEdge + rLE/math.Max(st.chord, 1e-4)
			if uSkinStart > 0.96 {
				uSkinStart = 0.96
			}

			skinU := make([]float64, nSkin)
			for k := 0; k < nSkin; k++ {
				t := float64(k+1) / float64(nSkin)
				skinU[k] = uSkinStart + t*(1.0-uSkinStart)
			}
			zuSkin, zlSkin := evalStationAirfoil(anchors, st, skinU)

			totalPts := (nNose + 1) + nSkin
			uPts = make([]math3d.Vec3, 0, totalPts)
			lPts = make([]math3d.Vec3, 0, totalPts)
			// Rounded cylindrical torque-tube nose from apex (ang=0) to tangency (ang=pi/2).
			for k := 0; k <= nNose; k++ {
				ang := 0.5 * math.Pi * float64(k) / float64(nNose)
				xn := xCenter - rLE*math.Cos(ang)
				sn := rLE * math.Sin(ang)
				uPts = append(uPts, rotPt(xn, zcLE+sn))
				lPts = append(lPts, rotPt(xn, zcLE-sn))
			}
			for k, u := range skinU {
				x := st.xs + u*st.chord
				uPts = append(uPts, rotPt(x, zuSkin[k]))
				lPts = append(lPts, rotPt(x, zlSkin[k]))
			}
			return uPts, lPts
		}

		// Leading-edge maneuver slat: smooth airfoil LE from u=0 to closed aft wall at uMoveEdge.
		slatU := make([]float64, nSkin+1)
		for k := 0; k <= nSkin; k++ {
			thetaC := 0.5 * math.Pi * float64(k) / float64(nSkin)
			slatU[k] = cs.uMoveEdge * (1.0 - math.Cos(thetaC))
		}
		slatU[0] = 0.0
		slatU[nSkin] = cs.uMoveEdge
		zuS, zlS := evalStationAirfoil(anchors, st, slatU)
		uPts = make([]math3d.Vec3, len(slatU))
		lPts = make([]math3d.Vec3, len(slatU))
		for k, u := range slatU {
			x := st.xs + u*st.chord
			uPts[k] = rotPt(x, zuS[k])
			lPts[k] = rotPt(x, zlS[k])
		}
		return uPts, lPts
	}

	prevU, prevL := evalSection(sStops[0])
	// Close inboard end-cap (facing inboard).
	appendAirfoilCap(mb, prevU, prevL, false, sign, compID, panelID, PanelFlagControlSurface)

	for si := 1; si < len(sStops); si++ {
		curU, curL := evalSection(sStops[si])
		nPts := len(curU)
		for j := 0; j < nPts-1; j++ {
			if sign > 0 {
				appendQuadTagged(mb, prevU[j], prevU[j+1], curU[j+1], curU[j], compID, panelID, PanelFlagControlSurface)
				appendQuadTagged(mb, curL[j], curL[j+1], prevL[j+1], prevL[j], compID, panelID, PanelFlagControlSurface)
			} else {
				appendQuadTagged(mb, curU[j], curU[j+1], prevU[j+1], prevU[j], compID, panelID, PanelFlagControlSurface)
				appendQuadTagged(mb, prevL[j], prevL[j+1], curL[j+1], curL[j], compID, panelID, PanelFlagControlSurface)
			}
		}
		// For LE slat, close the aft cove wall facing +X into the open slat air gap.
		if cs.isLE {
			last := nPts - 1
			if sign > 0 {
				appendQuadTagged(mb, prevU[last], prevL[last], curL[last], curU[last], compID, panelID, PanelFlagControlSurface)
			} else {
				appendQuadTagged(mb, curU[last], curL[last], prevL[last], prevU[last], compID, panelID, PanelFlagControlSurface)
			}
		}
		prevU, prevL = curU, curL
	}
	// Close outboard end-cap (facing outboard).
	appendAirfoilCap(mb, prevU, prevL, true, sign, compID, panelID, PanelFlagControlSurface)
}

// appendFlapTrackFairing emits a sleek 3D teardrop actuator canoe fairing on the
// lower surface straddling the main-wing flap hinge line (strictly outward CCW normals).
func appendFlapTrackFairing(
	mb *MeshBuffer,
	xRoot, yRoot, zRoot, chord, ny, nz, sign float64,
	compID uint32,
	panelID *uint32,
) {
	fairLen := math.Max(0.28, math.Min(0.85, chord*0.26))
	halfW := math.Max(0.018, math.Min(0.055, chord*0.014))
	depth := math.Max(0.028, math.Min(0.085, chord*0.022))

	// Local frame: +X aft along chord, +L outward along lower-surface normal (-ny, -nz),
	// +S spanwise orthogonal to X and L.
	ly, lz := -ny, -nz
	sy, sz := nz, -ny
	if sign < 0 {
		sy, sz = -sy, -sz
	}

	xStart := xRoot + chord*0.62
	const nAx = 6
	const nCirc = 8
	rings := make([][]math3d.Vec3, nAx+1)
	for a := 0; a <= nAx; a++ {
		t := float64(a) / float64(nAx)
		// Teardrop profile: blunt nose, smooth taper to sharp aft point.
		prof := math.Sin(math.Pi*math.Pow(t, 0.72)) * (1.0 - 0.18*t)
		if a == 0 || a == nAx {
			prof = 0.04
		}
		rx := halfW * prof
		rd := depth * prof
		xa := xStart + t*fairLen
		ring := make([]math3d.Vec3, nCirc)
		for k := 0; k < nCirc; k++ {
			th := 2.0 * math.Pi * float64(k) / float64(nCirc)
			// Center tucked slightly into lower skin so fairing embeds cleanly without gaps.
			offS := rx * math.Cos(th)
			offL := rd * (0.45 + 0.55*math.Sin(th))
			ring[k] = math3d.Vec3{
				X: xa,
				Y: yRoot + sy*offS + ly*offL,
				Z: zRoot + sz*offS + lz*offL,
			}
		}
		rings[a] = ring
	}
	for a := 0; a < nAx; a++ {
		r0, r1 := rings[a], rings[a+1]
		for k := 0; k < nCirc; k++ {
			kn := (k + 1) % nCirc
			if sign > 0 {
				appendQuadTagged(mb, r0[k], r1[k], r1[kn], r0[kn], compID, panelID, PanelFlagControlSurface)
			} else {
				appendQuadTagged(mb, r0[kn], r1[kn], r1[k], r0[k], compID, panelID, PanelFlagControlSurface)
			}
		}
	}
}

// appendActuatorBlisterFairing emits a sleek low-drag 3D semi-elliptical dome
// hinge actuator blister straddling the control-surface hinge line (u=0.63..0.83)
// flush against the local airfoil skin with strictly outward CCW normals.
func appendActuatorBlisterFairing(
	mb *MeshBuffer,
	xRoot, yRoot, zRoot, chord, ny, nz, surfOffset, outSign, halfW, height float64,
	compID uint32,
	panelID *uint32,
) {
	// Unit outward surface normal uOut = outSign * (0, ny, nz).
	// Right-handed basis: uAx=(1,0,0), uSpan = uOut x uAx = (0, outZ, -outY), so uAx x uSpan = +uOut.
	outY, outZ := outSign*ny, outSign*nz
	spanY, spanZ := outZ, -outY

	xStart := xRoot + chord*0.63
	fairLen := math.Max(0.16, math.Min(0.62, chord*0.20))

	const nAx = 6
	const nDome = 6
	rings := make([][]math3d.Vec3, nAx+1)
	for a := 0; a <= nAx; a++ {
		t := float64(a) / float64(nAx)
		prof := math.Sin(math.Pi*math.Pow(t, 0.68)) * (1.0 - 0.14*t)
		if a == 0 || a == nAx {
			prof = 0.02
		}
		rx := halfW * prof
		rd := height * prof
		xa := xStart + t*fairLen
		// Slight taper of local airfoil thickness along chord from u=0.63 to u=0.83.
		baseOff := surfOffset * (1.0 - 0.42*t)
		ring := make([]math3d.Vec3, nDome+1)
		for k := 0; k <= nDome; k++ {
			th := math.Pi * float64(k) / float64(nDome)
			offS := -rx * math.Cos(th)
			offOut := baseOff + rd*math.Sin(th)
			ring[k] = math3d.Vec3{
				X: xa,
				Y: yRoot + spanY*offS + outY*offOut,
				Z: zRoot + spanZ*offS + outZ*offOut,
			}
		}
		rings[a] = ring
	}
	for a := 0; a < nAx; a++ {
		r0, r1 := rings[a], rings[a+1]
		for k := 0; k < nDome; k++ {
			// (+uAx) x (+uSpan) = +uOut (always strictly outward CCW on both port and starboard).
			appendQuadTagged(mb, r0[k], r1[k], r1[k+1], r0[k+1], compID, panelID, PanelFlagControlSurface)
		}
	}
}

func appendWing(mb *MeshBuffer, w model.WingSpec, compID uint32, panelID *uint32) {
	appendWingWithControls(mb, w, compID, panelID, ControlDeflections{FlapDeg: 3.0, SlatDeg: 1.5})
}

func appendWingWithControls(mb *MeshBuffer, w model.WingSpec, compID uint32, panelID *uint32, defl ControlDeflections) {
	if len(w.Sections) < 2 {
		return
	}
	dihedrals := effectiveWingDihedrals(w)
	sides := []float64{1.0}
	if w.Symmetric {
		sides = []float64{1.0, -1.0}
	}
	ctrlLayout := resolveWingControlLayout(w.Role)
	mainLowerFairingFracs := []float64{0.22, 0.36, 0.50, 0.68}
	mainUpperBlisterFracs := []float64{0.22, 0.50, 0.74}
	vtailBlisterFracs := []float64{0.34, 0.66}
	htailLowerBlisterFracs := []float64{0.32, 0.64}
	htailUpperBlisterFracs := []float64{0.48}

	for _, sign := range sides {
		anchors, totalSpan := buildWingAnchors(w, dihedrals, sign)

		// Resolve physically separated control surfaces (22-28 mm chordwise cove gap, ~18 mm spanwise slot).
		var surfaces []resolvedControlSurface
		if totalSpan > 0.15 {
			specs := ctrlLayout.surfaceSpecs()
			surfaces = make([]resolvedControlSurface, 0, len(specs))
			for _, sp := range specs {
				sMid := 0.5 * (sp.sStart + sp.sEnd)
				meanChord := math.Max(0.25, evalWingStationAtS(anchors, sMid).chord)
				chordGapFrac := math.Max(0.006, math.Min(0.028, 0.025/meanChord))
				sGapFrac := math.Max(0.002, math.Min(0.014, 0.018/totalSpan))
				if maxSGap := 0.12 * (sp.sEnd - sp.sStart); sGapFrac > maxSGap {
					sGapFrac = maxSGap
				}
				sp.deflectDeg = resolveSurfaceDeflectionDeg(sp.kind, defl, sign)
				rc := resolvedControlSurface{
					wingControlSurfaceSpec: sp,
					sMoveStart:             sp.sStart + sGapFrac,
					sMoveEnd:               sp.sEnd - sGapFrac,
				}
				if sp.isLE {
					rc.uCove = sp.uHinge + 0.004
					rc.uMoveEdge = math.Max(0.06, rc.uCove-chordGapFrac)
				} else {
					rc.uMoveEdge = sp.uHinge + 0.004
					rc.uCove = math.Min(0.92, rc.uMoveEdge-chordGapFrac)
				}
				surfaces = append(surfaces, rc)
			}
		}

		// Build chord grid including exact cove termination stations so fixed wingbox cuts cleanly.
		rawU := make([]float64, 0, len(wingChordBaseU)+len(surfaces))
		rawU = append(rawU, wingChordBaseU...)
		for _, cs := range surfaces {
			rawU = append(rawU, cs.uCove)
		}
		us := sortedUniqueFracs(rawU, 0.001)
		nChord := len(us)

		findUIdx := func(target float64) int {
			best := 0
			bestD := math.Abs(us[0] - target)
			for j := 1; j < nChord; j++ {
				if d := math.Abs(us[j] - target); d < bestD {
					best = j
					bestD = d
				}
			}
			return best
		}

		// Build span stops merging section breakpoints, uniform subdivisions, and exact control cutout boundaries.
		sStops := make([]float64, 0, wingSpanSubdivs*len(w.Sections)+len(surfaces)*2+4)
		for i := 0; i < len(anchors)-1; i++ {
			a0, a1 := anchors[i].sFrac, anchors[i+1].sFrac
			for sub := 0; sub <= wingSpanSubdivs; sub++ {
				sStops = append(sStops, a0+(a1-a0)*float64(sub)/float64(wingSpanSubdivs))
			}
		}
		for _, cs := range surfaces {
			sStops = append(sStops, cs.sStart, cs.sEnd)
		}
		sStops = sortedUniqueFracs(sStops, 0.0005)

		// 1. Emit fixed wingbox skin with physical cutouts & sealed cove bulkhead walls.
		// Reuse airfoil profile scratch slices across subdivisions within each bay.
		zu0 := make([]float64, nChord)
		zl0 := make([]float64, nChord)
		zu1 := make([]float64, nChord)
		zl1 := make([]float64, nChord)
		cachedBay := -1
		evalStationPointsInto := func(st wingStationSample, uPts, lPts []math3d.Vec3) {
			if st.bayIdx != cachedBay {
				a0, a1 := anchors[st.bayIdx], anchors[st.bayIdx+1]
				evalAirfoilProfileInto(a0.airfoil, a0.chord, us, zu0, zl0)
				evalAirfoilProfileInto(a1.airfoil, a1.chord, us, zu1, zl1)
				cachedBay = st.bayIdx
			}
			for j, u := range us {
				zu := zu0[j] + st.bayV*(zu1[j]-zu0[j])
				zl := zl0[j] + st.bayV*(zl1[j]-zl0[j])
				px := st.xs + u*st.chord
				uPts[j] = math3d.Vec3{X: px, Y: st.ys + st.ny*zu, Z: st.zs + st.nz*zu}
				lPts[j] = math3d.Vec3{X: px, Y: st.ys + st.ny*zl, Z: st.zs + st.nz*zl}
			}
		}

		prevU := make([]math3d.Vec3, nChord)
		prevL := make([]math3d.Vec3, nChord)
		curU := make([]math3d.Vec3, nChord)
		curL := make([]math3d.Vec3, nChord)
		prevSt := evalWingStationAtS(anchors, sStops[0])
		evalStationPointsInto(prevSt, prevU, prevL)
		for si := 1; si < len(sStops); si++ {
			sMid := 0.5 * (sStops[si-1] + sStops[si])
			curSt := evalWingStationAtS(anchors, sStops[si])
			evalStationPointsInto(curSt, curU, curL)

			jMin, jMax := 0, nChord-1
			var hasLECut, hasTECut bool
			for _, cs := range surfaces {
				if sMid > cs.sStart && sMid < cs.sEnd {
					idx := findUIdx(cs.uCove)
					if cs.isLE {
						if idx > jMin {
							jMin = idx
						}
						hasLECut = true
					} else {
						if idx < jMax {
							jMax = idx
						}
						hasTECut = true
					}
				}
			}

			for j := jMin; j < jMax; j++ {
				if sign > 0 {
					appendQuadTagged(mb, prevU[j], prevU[j+1], curU[j+1], curU[j], compID, panelID, 0)
					appendQuadTagged(mb, curL[j], curL[j+1], prevL[j+1], prevL[j], compID, panelID, 0)
				} else {
					appendQuadTagged(mb, curU[j], curU[j+1], prevU[j+1], prevU[j], compID, panelID, 0)
					appendQuadTagged(mb, prevL[j], prevL[j+1], curL[j+1], curL[j], compID, panelID, 0)
				}
			}
			// Sealed TE cove bulkhead wall facing +X (aft) into the open physical hinge gap.
			if hasTECut {
				if sign > 0 {
					appendQuadTagged(mb, prevU[jMax], prevL[jMax], curL[jMax], curU[jMax], compID, panelID, PanelFlagHingeGroove)
				} else {
					appendQuadTagged(mb, curU[jMax], curL[jMax], prevL[jMax], prevU[jMax], compID, panelID, PanelFlagHingeGroove)
				}
			}
			// Sealed LE cove bulkhead wall facing -X (forward) into the open slat air gap.
			if hasLECut {
				if sign > 0 {
					appendQuadTagged(mb, curU[jMin], curL[jMin], prevL[jMin], prevU[jMin], compID, panelID, PanelFlagHingeGroove)
				} else {
					appendQuadTagged(mb, prevU[jMin], prevL[jMin], curL[jMin], curU[jMin], compID, panelID, PanelFlagHingeGroove)
				}
			}
			prevU, curU = curU, prevU
			prevL, curL = curL, prevL
		}

		// Close outboard wingtip cap.
		appendAirfoilCap(mb, prevU, prevL, true, sign, compID, panelID, 0)

		// 2. Seal fixed-wingbox spanwise cutout ribs, emit independent closed 3D control surfaces,
		//    and bridge each open hinge gap with 3D metallic clevis hinge brackets.
		for _, cs := range surfaces {
			idx := findUIdx(cs.uCove)
			stStart := evalWingStationAtS(anchors, cs.sStart)
			uS, lS := evalStationPoints(anchors, stStart, us)
			stEnd := evalWingStationAtS(anchors, cs.sEnd)
			uE, lE := evalStationPoints(anchors, stEnd, us)
			if cs.isLE {
				appendAirfoilCap(mb, uS[:idx+1], lS[:idx+1], true, sign, compID, panelID, PanelFlagHingeGroove)
				appendAirfoilCap(mb, uE[:idx+1], lE[:idx+1], false, sign, compID, panelID, PanelFlagHingeGroove)
			} else {
				appendAirfoilCap(mb, uS[idx:], lS[idx:], true, sign, compID, panelID, PanelFlagHingeGroove)
				appendAirfoilCap(mb, uE[idx:], lE[idx:], false, sign, compID, panelID, PanelFlagHingeGroove)
			}

			appendControlSurfaceBody(mb, anchors, cs, sign, compID, panelID)

			for _, ff := range cs.hingeFracs {
				if ff > cs.sMoveStart && ff < cs.sMoveEnd {
					appendHingeClevisBracket(mb, anchors, cs, ff, sign, compID, panelID)
				}
			}
		}

		// 3. Emit 3D aerodynamic actuator fairing canoes & hinge blisters across the hinge line.
		if (ctrlLayout.isMainWing || ctrlLayout.isTail) && totalSpan > 1e-6 {
			evalFairing := func(ff float64) (st wingStationSample, zuH, zlH float64) {
				st = evalWingStationAtS(anchors, ff)
				zu, zl := evalStationAirfoil(anchors, st, []float64{0.70})
				return st, zu[0], zl[0]
			}
			if ctrlLayout.isMainWing {
				for _, ff := range mainLowerFairingFracs {
					st, _, zlH := evalFairing(ff)
					appendFlapTrackFairing(mb, st.xs, st.ys+st.ny*zlH, st.zs+st.nz*zlH, st.chord, st.ny, st.nz, sign, compID, panelID)
				}
				for _, ff := range mainUpperBlisterFracs {
					st, zuH, _ := evalFairing(ff)
					hw := math.Max(0.016, math.Min(0.042, st.chord*0.012))
					appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, zuH, 1.0, hw, hw*0.54, compID, panelID)
				}
			} else if ctrlLayout.isVTail {
				for _, ff := range vtailBlisterFracs {
					st, zuH, zlH := evalFairing(ff)
					hw := math.Max(0.020, math.Min(0.048, st.chord*0.016))
					appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, -zlH, -1.0, hw, hw*0.56, compID, panelID)
					appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, zuH, 1.0, hw*0.85, hw*0.44, compID, panelID)
				}
			} else if ctrlLayout.isHTail {
				for _, ff := range htailLowerBlisterFracs {
					st, _, zlH := evalFairing(ff)
					hw := math.Max(0.018, math.Min(0.044, st.chord*0.015))
					appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, -zlH, -1.0, hw, hw*0.58, compID, panelID)
				}
				for _, ff := range htailUpperBlisterFracs {
					st, zuH, _ := evalFairing(ff)
					hw := math.Max(0.015, math.Min(0.036, st.chord*0.012))
					appendActuatorBlisterFairing(mb, st.xs, st.ys, st.zs, st.chord, st.ny, st.nz, zuH, 1.0, hw, hw*0.48, compID, panelID)
				}
			}
		}
	}
}
