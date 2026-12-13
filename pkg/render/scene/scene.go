// Package scene bridges gongjang-core's immutable Structure-of-Arrays (SoA)
// 3D scene graph with Aperture's parametric aircraft, engine, and hardware mesh builders.
package scene

import (
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
	"math"
	"strings"
)

type (
	ScalarChannel  = gjscene.ScalarChannel
	MeshBuffer     = gjscene.MeshBuffer
	AeroOverlay    = gjscene.AeroOverlay
	StreamlineSet  = gjscene.StreamlineSet
	VortexSheet    = gjscene.VortexSheet
	MachCone       = gjscene.MachCone
	MarkerKind     = gjscene.MarkerKind
	Marker         = gjscene.Marker
	GizmoMode      = gjscene.GizmoMode
	GizmoState     = gjscene.GizmoState
	GizmoGeometry  = gjscene.GizmoGeometry
	LineSegment    = gjscene.LineSegment
	GridConfig     = gjscene.GridConfig
	MovingPartMesh = gjscene.MovingPartMesh
	Scene          = gjscene.Scene
)

const (
	ChannelNone      = gjscene.ChannelNone
	ChannelCp        = gjscene.ChannelCp
	ChannelCf        = gjscene.ChannelCf
	ChannelGamma     = gjscene.ChannelGamma
	ChannelMachLocal = gjscene.ChannelMachLocal
	ChannelVorticity = gjscene.ChannelVorticity
	ChannelStressVM  = gjscene.ChannelStressVM
)

const (
	PanelFlagControlSurface  = gjscene.PanelFlagControlSurface
	PanelFlagHingeGroove     = gjscene.PanelFlagHingeGroove
	PanelFlagCockpitInterior = gjscene.PanelFlagCockpitInterior
	PanelSubSurfaceShift     = gjscene.PanelSubSurfaceShift
	PanelSubSurfaceMask      = gjscene.PanelSubSurfaceMask
	PanelFlagSubSelected     = gjscene.PanelFlagSubSelected
)

const (
	MarkerCG           = gjscene.MarkerCG
	MarkerNP           = gjscene.MarkerNP
	MarkerAC           = gjscene.MarkerAC
	MarkerCP           = gjscene.MarkerCP
	MarkerDFMViolation = gjscene.MarkerDFMViolation
)

const (
	GizmoTranslate = gjscene.GizmoTranslate
	GizmoScale     = gjscene.GizmoScale
	GizmoRotate    = gjscene.GizmoRotate
)

// Shared 3D CAD gizmo, triad, grid, wireframe, and mesh-ops builders delegated to Gongjang-core.
var (
	DefaultGridConfig          = gjscene.DefaultGridConfig
	BuildGizmo                 = gjscene.BuildGizmo
	BuildTranslateGizmo        = gjscene.BuildTranslateGizmo
	BuildScaleGizmo            = gjscene.BuildScaleGizmo
	BuildRotateGizmo           = gjscene.BuildRotateGizmo
	BuildOriginTriad           = gjscene.BuildOriginTriad
	BuildCalibratedGrid        = gjscene.BuildCalibratedGrid
	BuildBBoxWireframe         = gjscene.BuildBBoxWireframe
	BuildSectionPlaneWireframe = gjscene.BuildSectionPlaneWireframe
	MergeBuffers               = gjscene.MergeBuffers
	ComputeBounds              = gjscene.ComputeBounds
	TransformBuffer            = gjscene.TransformBuffer
	RecalcSmoothNormals        = gjscene.RecalcSmoothNormals
	SliceMeshByPlane           = gjscene.SliceMeshByPlane
	BuildWireframeEdges        = gjscene.BuildWireframeEdges
)

func SetCustomHardwareMeshOverride(itemID, path string) {
	gjscene.SetCustomHardwareMeshOverride(itemID, path)
}

func GetCustomHardwareMeshOverride(itemID string) string {
	return gjscene.GetCustomHardwareMeshOverride(itemID)
}

func LoadCustomHardwareMesh(path string, targetSize, center math3d.Vec3, compID uint32) (*MeshBuffer, error) {
	return gjscene.LoadCustomHardwareMesh(path, targetSize, center, compID)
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
		} else if strings.EqualFold(strings.TrimSpace(f.Role), "nacelle") &&
			!strings.Contains(strings.ToLower(name), "fuselage") {
			// Blended airframe nacelles inherit primary fuselage livery (e.g. matte Have Glass V RAM)
			// rather than raw shiny Ti-6Al-4V aft-deck chrome across the entire side fairing.
			name = "fuselage_" + name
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
	FlapDeg           float64 // +deg = trailing-edge DOWN (-Z)
	SlatDeg           float64 // +deg = leading-edge droop DOWN (-Z)
	AileronDeg        float64 // +deg = Roll RIGHT (right TE UP +Z, left TE DOWN -Z)
	ElevatorDeg       float64 // +deg = Pitch UP (aft hstab TE UP +Z, canard TE DOWN -Z)
	RudderDeg         float64 // +deg = Yaw RIGHT (vstab / twin vtail TE RIGHT +Y)
	SpeedbrakeDeg     float64 // +deg = speedbrake UP
	SelectedControlID string  // Optional ID of the currently selected control surface
}

// BuildAircraftPreviewMesh constructs a clean, watertight 3D CAD preview mesh
// directly from a pkg/model.AircraftModel (fuselage lofts + multi-section wings
// with physically separated 3D control surfaces ONLY for configured Geometry.Controls).
func BuildAircraftPreviewMesh(m *model.AircraftModel) *MeshBuffer {
	return BuildAircraftPreviewMeshWithControls(m, ControlDeflections{})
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
	return BuildAircraftPreviewMeshWithSkip(m, defl, nil)
}

// BuildAircraftPreviewMeshWithSkip constructs a 3D CAD preview mesh while skipping
// any 1-based ComponentID present in skipCompIDs. ComponentIDs always advance in
// canonical fuselage-then-wing order so hiding/suppressing parts never shifts IDs.
func BuildAircraftPreviewMeshWithSkip(m *model.AircraftModel, defl ControlDeflections, skipCompIDs map[uint32]bool) *MeshBuffer {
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
	var poleRecs []poleFanRecord

	for _, f := range m.Geometry.Fuselages {
		if skipCompIDs == nil || !skipCompIDs[compID] {
			appendOneFuse := func(fs model.FuselageSpec) {
				startTri := mb.TriangleCount()
				startPole := len(poleRecs)
				appendFuselageWithPoleRecs(mb, fs, compID, &panelID, &poleRecs)
				if fs.RotationDeg.X != 0 || fs.RotationDeg.Y != 0 || fs.RotationDeg.Z != 0 {
					pivot := fs.OriginCAD
					if len(fs.Sections) >= 2 {
						cx := 0.5 * (fs.Sections[0].StationX + fs.Sections[len(fs.Sections)-1].StationX)
						cz := 0.5 * (fs.Sections[0].CenterZ + fs.Sections[len(fs.Sections)-1].CenterZ)
						pivot = math3d.Vec3{X: fs.OriginCAD.X + cx, Y: fs.OriginCAD.Y, Z: fs.OriginCAD.Z + cz}
					}
					rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), pivot, fs.RotationDeg, false)
					for r := startPole; r < len(poleRecs); r++ {
						poleRecs[r].axialDir = model.RotatePointEulerDeg(poleRecs[r].axialDir, fs.RotationDeg).Normalized()
					}
				}
			}
			appendOneFuse(f)
			if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
				mir := f
				mir.Symmetric = false
				mir.OriginCAD = math3d.Vec3{X: f.OriginCAD.X, Y: -f.OriginCAD.Y, Z: f.OriginCAD.Z}
				mir.RotationDeg = math3d.Vec3{X: -f.RotationDeg.X, Y: f.RotationDeg.Y, Z: -f.RotationDeg.Z}
				appendOneFuse(mir)
			}
		}
		compID++
	}
	for _, w := range m.Geometry.Wings {
		if skipCompIDs == nil || !skipCompIDs[compID] {
			if w.RadialCount >= 2 {
				wSingle := w
				wSingle.Symmetric = false
				radialPivot := math3d.Vec3{X: w.OriginCAD.X, Y: 0, Z: 0}
				for k := 0; k < w.RadialCount; k++ {
					startTri := mb.TriangleCount()
					appendWingWithControls(mb, wSingle, m.Geometry.Controls, compID, &panelID, defl)
					if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
						rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), w.OriginCAD, w.RotationDeg, false)
					}
					if k > 0 {
						rollDeg := float64(k) * 360.0 / float64(w.RadialCount)
						rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), radialPivot, math3d.Vec3{X: rollDeg}, false)
					}
				}
			} else {
				startTri := mb.TriangleCount()
				appendWingWithControls(mb, w, m.Geometry.Controls, compID, &panelID, defl)
				if w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0 {
					rotateMeshRangeAbout(mb, startTri, mb.TriangleCount(), w.OriginCAD, w.RotationDeg, w.Symmetric)
				}
			}
		}
		compID++
	}
	mb.ComputeBBox()
	gjscene.RecalcSmoothNormals(mb, 0)
	if len(poleRecs) > 0 {
		applyPoleNormalsAndSyncFlat(mb, poleRecs)
	}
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

func applySectionTransformYZ(s model.FuselageSection, y, z float64) (float64, float64) {
	if s.RotateDeg != 0 {
		rad := s.RotateDeg * math.Pi / 180.0
		cr, sr := math.Cos(rad), math.Sin(rad)
		y, z = y*cr-z*sr, y*sr+z*cr
	}
	return y + s.OffsetY, z
}

// EvaluateFuselageSectionPoint computes the local (Y, Z) coordinates on a fuselage
// cross-section contour at polar angle theta (radians, 0 = +Y right, pi/2 = +Z top).
// When s.ContourYZ has at least 3 vertices, it smoothly resamples the normalized
// CCW freeform contour by arc length anchored at top-dead-center (theta = pi/2).
func EvaluateFuselageSectionPoint(s model.FuselageSection, theta float64) (float64, float64) {
	if len(s.ContourYZ) >= 3 {
		y, z := sampleContourYZ(s.ContourYZ, (theta-math.Pi*0.5)/(2.0*math.Pi), true)
		return applySectionTransformYZ(s, y, z)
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
			return applySectionTransformYZ(s, y, -rz*mag)
		}
		return applySectionTransformYZ(s, y, rz*mag)
	}
	inv := 2.0 / exp
	return applySectionTransformYZ(s, rx*signPow(ct, inv), rz*signPow(st, inv))
}

// centripetalCatmullRom2D evaluates a centripetal Catmull-Rom (alpha = 0.5)
// cubic spline segment between p1 and p2 at normalized parameter u in [0, 1]
// using Barry-Goldman recursion. Centripetal knot spacing (dt = sqrt(|dP|))
// mathematically eliminates overshoot loops and cusps on unevenly spaced vertices.
func centripetalCatmullRom2D(p0, p1, p2, p3 [2]float64, u float64) [2]float64 {
	const minDist = 1e-12
	d01 := math.Sqrt(math.Max(math.Hypot(p1[0]-p0[0], p1[1]-p0[1]), minDist))
	d12 := math.Sqrt(math.Max(math.Hypot(p2[0]-p1[0], p2[1]-p1[1]), minDist))
	d23 := math.Sqrt(math.Max(math.Hypot(p3[0]-p2[0], p3[1]-p2[1]), minDist))

	t0 := 0.0
	t1 := t0 + d01
	t2 := t1 + d12
	t3 := t2 + d23
	t := t1 + u*(t2-t1)

	lerp2 := func(a, b [2]float64, ta, tb float64) [2]float64 {
		den := tb - ta
		if math.Abs(den) < 1e-12 {
			return a
		}
		w1 := (tb - t) / den
		w2 := (t - ta) / den
		return [2]float64{w1*a[0] + w2*b[0], w1*a[1] + w2*b[1]}
	}

	a1 := lerp2(p0, p1, t0, t1)
	a2 := lerp2(p1, p2, t1, t2)
	a3 := lerp2(p2, p3, t2, t3)
	b1 := lerp2(a1, a2, t0, t2)
	b2 := lerp2(a2, a3, t1, t3)
	return lerp2(b1, b2, t1, t2)
}

// smoothResampleClosedContourYZ resamples a closed 2D (Y, Z) polygon onto a
// dense smooth curve using corner-preserving centripetal Catmull-Rom (alpha = 0.5)
// interpolation (splitting to linear tangents wherever the exterior turn angle
// exceeds 45 deg so sharp chines/squares remain crisp while uneven control point
// spacing never creates overshoot loops or shading spikes).
func smoothResampleClosedContourYZ(pts [][2]float64, nSeg int) [][2]float64 {
	clean := normalizeClosedContourYZ(pts)
	n := len(clean)
	if n < 3 {
		return clean
	}
	if nSeg < 3 {
		nSeg = n
	}
	if nSeg <= n {
		tbl := newContourArcTable(clean, true)
		out := make([][2]float64, nSeg)
		for k := 0; k < nSeg; k++ {
			y, z := tbl.sample(float64(k) / float64(nSeg))
			out[k] = [2]float64{y, z}
		}
		return out
	}

	const sharpCos = 0.7071067811865476 // cos(45 deg)
	edgeLen := make([]float64, n)
	dirX := make([]float64, n)
	dirY := make([]float64, n)
	for i := 0; i < n; i++ {
		p0 := clean[i]
		p1 := clean[(i+1)%n]
		dx, dy := p1[0]-p0[0], p1[1]-p0[1]
		l := math.Hypot(dx, dy)
		edgeLen[i] = l
		if l > 1e-12 {
			dirX[i] = dx / l
			dirY[i] = dy / l
		}
	}

	sharp := make([]bool, n)
	for i := 0; i < n; i++ {
		prev := (i + n - 1) % n
		dot := dirX[prev]*dirX[i] + dirY[prev]*dirY[i]
		if dot < sharpCos || edgeLen[prev] <= 1e-12 || edgeLen[i] <= 1e-12 {
			sharp[i] = true
		}
	}

	subPerEdge := max(4, (256+n-1)/n)
	dense := make([][2]float64, 0, n*subPerEdge)
	for i := 0; i < n; i++ {
		l := edgeLen[i]
		if l <= 1e-12 {
			continue
		}
		prev := (i + n - 1) % n
		j := (i + 1) % n
		next := (i + 2) % n

		p0 := clean[prev]
		p1 := clean[i]
		p2 := clean[j]
		p3 := clean[next]

		if sharp[i] && sharp[j] {
			for s := 0; s < subPerEdge; s++ {
				u := float64(s) / float64(subPerEdge)
				dense = append(dense, [2]float64{
					p1[0] + u*(p2[0]-p1[0]),
					p1[1] + u*(p2[1]-p1[1]),
				})
			}
			continue
		}
		if sharp[i] {
			p0 = [2]float64{2*p1[0] - p2[0], 2*p1[1] - p2[1]}
		}
		if sharp[j] {
			p3 = [2]float64{2*p2[0] - p1[0], 2*p2[1] - p1[1]}
		}
		for s := 0; s < subPerEdge; s++ {
			u := float64(s) / float64(subPerEdge)
			dense = append(dense, centripetalCatmullRom2D(p0, p1, p2, p3, u))
		}
	}

	tbl := newContourArcTable(dense, true)
	out := make([][2]float64, nSeg)
	for k := 0; k < nSeg; k++ {
		y, z := tbl.sample(float64(k) / float64(nSeg))
		out[k] = [2]float64{y, z}
	}
	return out
}

func evalClosedSectionYZ(s model.FuselageSection, nSeg int, arcLenParam bool) [][2]float64 {
	out := make([][2]float64, nSeg)
	if len(s.ContourYZ) >= 3 {
		pts := smoothResampleClosedContourYZ(s.ContourYZ, nSeg)
		for k := 0; k < nSeg && k < len(pts); k++ {
			y, z := applySectionTransformYZ(s, pts[k][0], pts[k][1])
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
		y, z := sampleContourYZ(s.ContourYZ, frac, !open)
		return applySectionTransformYZ(s, y, z)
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
	hasContour := len(s.ContourYZ) >= 3
	var tbl contourArcTable
	if hasContour {
		tbl = newContourArcTable(s.ContourYZ, !open)
	}

	hasRot := f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0
	pivot := f.OriginCAD
	if hasRot && len(f.Sections) >= 2 {
		cx := 0.5 * (f.Sections[0].StationX + f.Sections[len(f.Sections)-1].StationX)
		cz := 0.5 * (f.Sections[0].CenterZ + f.Sections[len(f.Sections)-1].CenterZ)
		pivot = math3d.Vec3{X: f.OriginCAD.X + cx, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + cz}
	}

	offsetPoint := func(y, z float64) math3d.Vec3 {
		dy := y - s.OffsetY
		rad := math.Hypot(dy, z)
		if rad > 1e-6 {
			scale := (rad + outwardOffsetM) / rad
			y = s.OffsetY + dy*scale
			z *= scale
		}
		w := math3d.Vec3{
			X: f.OriginCAD.X + s.StationX,
			Y: f.OriginCAD.Y + y,
			Z: f.OriginCAD.Z + s.CenterZ + z,
		}
		if hasRot {
			w = model.RotatePointAboutEulerDeg(w, pivot, f.RotationDeg)
		}
		return w
	}

	if open {
		startRad := startDeg * math.Pi / 180.0
		endRad := endDeg * math.Pi / 180.0
		pts := make([]math3d.Vec3, nSeg+1)
		for k := 0; k <= nSeg; k++ {
			frac := float64(k) / float64(nSeg)
			var y, z float64
			if hasContour {
				y, z = tbl.sample(frac)
				y, z = applySectionTransformYZ(s, y, z)
			} else {
				th := startRad + frac*(endRad-startRad)
				y, z = EvaluateFuselageSectionPoint(s, th)
			}
			pts[k] = offsetPoint(y, z)
		}
		return pts
	}

	pts := make([]math3d.Vec3, nSeg)
	for k := 0; k < nSeg; k++ {
		var y, z float64
		if hasContour {
			y, z = tbl.sample(-0.25 + float64(k)/float64(nSeg))
			y, z = applySectionTransformYZ(s, y, z)
		} else {
			th := 2.0 * math.Pi * float64(k) / float64(nSeg)
			y, z = EvaluateFuselageSectionPoint(s, th)
		}
		pts[k] = offsetPoint(y, z)
	}
	return pts
}

// BuildAllFuselageStationLoops builds 3D station polylines for every station of f
// (including mirrored loops when f.Symmetric is active and offset from Y=0).
func BuildAllFuselageStationLoops(f model.FuselageSpec, nSeg int) [][]math3d.Vec3 {
	if len(f.Sections) == 0 {
		return nil
	}
	loops := make([][]math3d.Vec3, 0, len(f.Sections)*2)
	for i := range f.Sections {
		loops = append(loops, BuildFuselageStationLoop(f, i, nSeg))
	}
	if f.Symmetric && math.Abs(f.OriginCAD.Y) > 1e-4 {
		mir := f
		mir.Symmetric = false
		mir.OriginCAD = math3d.Vec3{X: f.OriginCAD.X, Y: -f.OriginCAD.Y, Z: f.OriginCAD.Z}
		mir.RotationDeg = math3d.Vec3{X: -f.RotationDeg.X, Y: f.RotationDeg.Y, Z: -f.RotationDeg.Z}
		for i := range mir.Sections {
			loops = append(loops, BuildFuselageStationLoop(mir, i, nSeg))
		}
	}
	return loops
}

const (
	fuselageClosedSegs  = 96
	fuselageOpenSegs    = 72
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
